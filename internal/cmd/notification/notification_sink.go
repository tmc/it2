package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	pb "github.com/tmc/it2/proto"
)

// sinkDefaultTypes are the pane-lifecycle events, which is what a sink is
// usually for: what happened to the pane, as opposed to what the agent inside
// it did.
var sinkDefaultTypes = []string{"session", "terminate", "layout"}

func newSinkCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sink",
		Short: "Append notifications to a file for later reconstruction",
		Long: `Append notifications to a file, one JSON object per line.

'notification monitor' shows events to a foreground process and forgets them.
That leaves the pane's own history unrecorded: pane closed, pane moved to
another tab, window restored are all invisible afterwards, and they are the
half of the picture only iTerm2 has. An agent's event stream records what the
agent did and nothing about what happened to the pane it lived in.

A sink is a durable version of the same subscription. It is a long-running
process — the exception to it2 being a set of one-shot commands — so run it
deliberately, under whatever supervision you already have.

Default types are the pane-lifecycle ones: session, terminate, layout.`,
		Example: cmdutil.Doc(`
			# Record pane lifecycle events
			$ it2 notification sink --out ~/.it2/events/panes.ndjson

			# Record focus changes too
			$ it2 notification sink --type session,terminate,layout,focus --out ~/.it2/events/panes.ndjson

			# Record one session's prompts
			$ it2 notification sink --type prompt --session 7AA9 --out /tmp/prompts.ndjson

			# Follow along while recording
			$ it2 notification sink --out ~/.it2/events/panes.ndjson --echo

			# Read it back
			$ tail -f ~/.it2/events/panes.ndjson | jq -c '{at, type}'
		`),
		Args: cobra.NoArgs,
		RunE: runSinkCommand,
	}

	cmd.Flags().StringP("type", "t", "", "Notification types to record (comma-separated; default: session,terminate,layout)")
	cmd.Flags().StringP("session", "s", "", "Record events for one session only")
	cmd.Flags().StringP("out", "o", "", "File to append to (required)")
	cmd.Flags().Bool("echo", false, "Also print each event to stdout")
	cmd.MarkFlagRequired("out")

	return cmd
}

// A sinkEvent is one recorded notification. The shape matches the agent event
// streams: one JSON object per line, with the time and kind at the front.
type sinkEvent struct {
	At           time.Time       `json:"at"`
	Type         string          `json:"type"`
	SessionID    string          `json:"session_id,omitempty"`
	Notification json.RawMessage `json:"notification"`
}

func runSinkCommand(cmd *cobra.Command, args []string) error {
	typeFilter, _ := cmd.Flags().GetString("type")
	sessionFilter, _ := cmd.Flags().GetString("session")
	out, _ := cmd.Flags().GetString("out")
	echo, _ := cmd.Flags().GetBool("echo")

	types := sinkDefaultTypes
	if typeFilter != "" {
		types = nil
		for _, name := range strings.Split(typeFilter, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if err := validateNotificationType(name); err != nil {
				return err
			}
			types = append(types, name)
		}
	}
	if len(types) == 0 {
		return fmt.Errorf("no notification types to record")
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return fmt.Errorf("create directory for %s: %w", out, err)
	}
	f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", out, err)
	}
	defer f.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigChan
		cancel()
	}()

	c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer c.Close()

	if sessionFilter != "" {
		sessionFilter, err = c.ResolveSessionID(ctx, sessionFilter)
		if err != nil {
			return fmt.Errorf("failed to resolve session ID: %w", err)
		}
	}

	events := make(chan sinkEvent, 100)
	var wg sync.WaitGroup
	subscribed := 0

	for _, notifType := range types {
		ch, err := c.SubscribeToGenericNotifications(ctx, notifType, sessionFilter)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to subscribe to %s notifications: %v\n", notifType, err)
			continue
		}
		subscribed++

		wg.Add(1)
		go func(notifType string, ch <-chan *pb.Notification) {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case notification, ok := <-ch:
					if !ok {
						return
					}
					raw, err := json.Marshal(notification)
					if err != nil {
						raw = []byte("null")
					}
					select {
					case events <- sinkEvent{
						At:           time.Now(),
						Type:         notifType,
						SessionID:    sessionFilter,
						Notification: raw,
					}:
					case <-ctx.Done():
						return
					}
				}
			}
		}(notifType, ch)
	}

	if subscribed == 0 {
		return fmt.Errorf("failed to subscribe to any notification types")
	}

	go func() {
		wg.Wait()
		close(events)
	}()

	fmt.Fprintf(os.Stderr, "Recording %s to %s. Press Ctrl+C to stop.\n", strings.Join(types, ", "), out)

	written := 0
	for {
		select {
		case <-ctx.Done():
			fmt.Fprintf(os.Stderr, "\nRecorded %d event(s) to %s\n", written, out)
			return nil
		case event, ok := <-events:
			if !ok {
				fmt.Fprintf(os.Stderr, "\nRecorded %d event(s) to %s\n", written, out)
				return nil
			}

			line, err := json.Marshal(event)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: failed to encode a %s event: %v\n", event.Type, err)
				continue
			}
			// Each line is flushed as it arrives: a sink that loses its tail
			// when the process is killed records exactly the events its reader
			// most wants.
			if _, err := f.Write(append(line, '\n')); err != nil {
				return fmt.Errorf("write %s: %w", out, err)
			}
			written++

			if echo {
				fmt.Println(string(line))
			}
		}
	}
}
