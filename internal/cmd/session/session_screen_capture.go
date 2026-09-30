package session

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/registry"
	"github.com/tmc/it2/internal/sessionid"
	pb "github.com/tmc/it2/proto"
)

type screenLine struct {
	Text     string `json:"text"`
	SoftWrap bool   `json:"soft_wrap"`
}

type screenCapture struct {
	SessionID          string       `json:"session_id"`
	Rows               *int32       `json:"rows"`
	Cols               *int32       `json:"cols"`
	Cursor             *pb.Coord    `json:"cursor"`
	CapturedAt         time.Time    `json:"captured_at"`
	GeometryCapturedAt time.Time    `json:"geometry_captured_at"`
	Revision           string       `json:"revision"`
	Lines              []screenLine `json:"lines"`
}

func makeScreenCapture(id string, screen *pb.GetBufferResponse, size *pb.Size, capturedAt, geometryAt time.Time) (screenCapture, error) {
	if screen == nil {
		return screenCapture{}, fmt.Errorf("empty screen response")
	}
	if screen.GetStatus() != pb.GetBufferResponse_OK {
		return screenCapture{}, fmt.Errorf("screen response: %s", screen.GetStatus())
	}
	capture := screenCapture{SessionID: id, Cursor: screen.GetCursor(), CapturedAt: capturedAt, GeometryCapturedAt: geometryAt, Revision: screenRevision(screen), Lines: []screenLine{}}
	if size != nil {
		rows, cols := size.GetHeight(), size.GetWidth()
		capture.Rows, capture.Cols = &rows, &cols
	}
	for _, line := range screen.GetContents() {
		capture.Lines = append(capture.Lines, screenLine{Text: formatting.ExpandLineText(line), SoftWrap: line.GetContinuation() == pb.LineContents_CONTINUATION_SOFT_EOL})
	}
	return capture, nil
}

func captureSession(raw string, sessions []*client.SessionInfo) (*client.SessionInfo, error) {
	if raw == "" {
		raw = os.Getenv("ITERM_SESSION_ID")
	}
	if registry.IsAlias(raw) {
		alias, ok, err := registry.LookupAlias(raw)
		if err != nil {
			return nil, fmt.Errorf("read session alias: %w", err)
		}
		if !ok {
			return nil, fmt.Errorf("unknown session alias %q", raw)
		}
		raw = alias.SessionID
	}
	raw = sessionid.Normalize(raw)
	if len(raw) < 4 {
		return nil, fmt.Errorf("session id requires at least 4 characters")
	}
	var match *client.SessionInfo
	for _, info := range sessions {
		if !strings.HasPrefix(strings.ToUpper(info.SessionID), strings.ToUpper(raw)) {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("ambiguous session id %q", raw)
		}
		match = info
	}
	if match == nil {
		return nil, fmt.Errorf("session %q not found", raw)
	}
	return match, nil
}

func captureScreens(ctx context.Context, sessions []*client.SessionInfo, geometryAt time.Time, rawIDs []string, sourceID string, allowSelf bool, read func(context.Context, string) (*pb.GetBufferResponse, error)) ([]screenCapture, error) {
	resolved := make([]*client.SessionInfo, len(rawIDs))
	for i, raw := range rawIDs {
		info, err := captureSession(strings.TrimSpace(raw), sessions)
		if err != nil {
			return nil, err
		}
		if !allowSelf && sourceID != "" && strings.EqualFold(sourceID, info.SessionID) {
			return nil, fmt.Errorf("refusing to read own screen; use --allow-self to override")
		}
		resolved[i] = info
	}
	captures := make([]screenCapture, len(resolved))
	failures := make([]error, len(resolved))
	// Each worker owns one result slot at a time. Preserve caller order,
	// and fail the command rather than output an incomplete batch.
	jobs := make(chan int)
	var workers sync.WaitGroup
	count := len(resolved)
	if count > 8 {
		count = 8
	}
	for worker := 0; worker < count; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				info := resolved[i]
				screen, err := read(ctx, info.SessionID)
				capturedAt := time.Now().UTC()
				if err == nil {
					captures[i], err = makeScreenCapture(info.SessionID, screen, info.GridSize, capturedAt, geometryAt)
				}
				if err != nil {
					failures[i] = fmt.Errorf("capture %s: %w", info.SessionID, err)
				}
			}
		}()
	}
	for i := range resolved {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	for _, err := range failures {
		if err != nil {
			return nil, err
		}
	}
	return captures, nil
}
