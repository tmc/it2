package session

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	pb "github.com/tmc/it2/proto"
)

type deliveryStub struct {
	screens          []string
	reads            int
	sends            []string
	readErr, sendErr error
	stall            bool
}

func (c *deliveryStub) GetScreenContents(ctx context.Context, _ string) (*pb.GetBufferResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.readErr != nil {
		return nil, c.readErr
	}
	if c.stall && c.reads == 1 {
		c.reads++
		<-ctx.Done()
		return nil, ctx.Err()
	}
	i := c.reads
	c.reads++
	if i >= len(c.screens) {
		i = len(c.screens) - 1
	}
	return &pb.GetBufferResponse{Contents: []*pb.LineContents{{Text: strPtr(c.screens[i])}}}, nil
}

func (c *deliveryStub) SendText(_ context.Context, _, text string) error {
	c.sends = append(c.sends, text)
	return c.sendErr
}

func TestConfirmTextDelivery(t *testing.T) {
	for _, tt := range []struct {
		name            string
		screens         []string
		submit          string
		retries         int
		seen, submitted bool
		exit            int
	}{
		{"immediate", []string{"❯ ", "❯ hello"}, "if-seen", 0, true, true, 0},
		{"delayed", []string{"❯ ", "❯ ", "❯ ", "❯ hello"}, "if-seen", 0, true, true, 0},
		{"unconfirmed retries", []string{"❯ ", "❯ "}, "if-seen", 2, false, false, 3},
		{"always submits", []string{"❯ ", "❯ "}, "always", 0, false, true, 3},
		{"stale between redraws", []string{"top old\nhello\nbottom old\n❯ ", "top new\nhello\nbottom new\n❯ "}, "if-seen", 0, false, false, 3},
		{"stale transcript", []string{"hello\nstatus old\n❯ ", "hello\nstatus new\n❯ "}, "if-seen", 0, false, false, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &deliveryStub{screens: tt.screens}
			got, err := confirmTextDelivery(context.Background(), c, "id", "hello", confirmationOptions{
				submit: tt.submit, maxRetries: tt.retries, terminator: "\r",
				confirmationTimeout: 20 * time.Millisecond, delayBeforeCheck: time.Millisecond,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !got.Typed || got.Seen != tt.seen || got.Submitted != tt.submitted || got.ExitCode != tt.exit {
				t.Errorf("verdict = %#v", got)
			}
			wantSends := []string{"hello"}
			if tt.submitted {
				wantSends = append(wantSends, "\r")
			}
			if !reflect.DeepEqual(c.sends, wantSends) {
				t.Errorf("sends = %q, want %q", c.sends, wantSends)
			}
			if got.Composer == nil {
				t.Error("composer missing")
			}
			if tt.name == "delayed" && c.reads < 4 {
				t.Errorf("reads = %d, want >= 4", c.reads)
			}
		})
	}
}

func TestConfirmationRetrySubmitsOnlyTerminator(t *testing.T) {
	c := &deliveryStub{screens: []string{"❯ ", "❯ ", "❯ hello"}, stall: true}
	got, err := confirmTextDelivery(context.Background(), c, "id", "hello", confirmationOptions{
		submit: "if-seen", maxRetries: 1, terminator: "\r", confirmationTimeout: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Seen || !got.Submitted {
		t.Errorf("verdict = %#v", got)
	}
	if want := []string{"hello", "\r"}; !reflect.DeepEqual(c.sends, want) {
		t.Errorf("sends = %q, want %q", c.sends, want)
	}
}

func TestDeliveryErrors(t *testing.T) {
	failure := errors.New("connection failed")
	for _, tt := range []struct {
		name             string
		readErr, sendErr error
		stall            bool
		canceled         bool
	}{
		{name: "read", readErr: failure},
		{name: "send", sendErr: failure},
		{name: "canceled", canceled: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.canceled {
				cancel()
			}
			c := &deliveryStub{screens: []string{"❯ "}, readErr: tt.readErr, sendErr: tt.sendErr}
			_, err := confirmTextDelivery(ctx, c, "id", "hello", confirmationOptions{})
			if err == nil {
				t.Fatal("expected error")
			}
			if tt.canceled && len(c.sends) != 0 {
				t.Errorf("sent after cancellation: %q", c.sends)
			}
		})
	}
}

func TestChangedScreenText(t *testing.T) {
	for _, tt := range []struct{ before, after, want string }{
		{"history\n❯ \nfooter", "history\n❯ hello\nfooter", "hello"},
		{"same", "same", ""},
		{"hello\nold", "hello\nnew", "new"},
		{"", "hello", "hello"},
	} {
		if got := changedScreenText(tt.before, tt.after); got != tt.want {
			t.Errorf("changedScreenText(%q, %q) = %q, want %q", tt.before, tt.after, got, tt.want)
		}
	}
}

func TestSubmitPolicySettings(t *testing.T) {
	for _, tt := range []struct {
		policy string
		fail   bool
	}{
		{"if-seen", false}, {"always", false}, {"unknown", true},
	} {
		t.Run(tt.policy, func(t *testing.T) {
			cmd := newSendTextCommand()
			if err := cmd.Flags().Set("submit", tt.policy); err != nil {
				t.Fatal(err)
			}
			_, err := gatherSendTextSettings(cmd)
			if (err != nil) != tt.fail {
				t.Errorf("error = %v, want failure %v", err, tt.fail)
			}
		})
	}
}
