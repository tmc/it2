package session

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tmc/it2/internal/client"
	pb "github.com/tmc/it2/proto"
)

func TestMakeScreenCapture(t *testing.T) {
	now := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	width, height := int32(80), int32(24)
	for _, tt := range []struct {
		name   string
		screen *pb.GetBufferResponse
		size   *pb.Size
		fail   bool
	}{
		{"wrapped", &pb.GetBufferResponse{Contents: []*pb.LineContents{
			{Text: strPtr("https://example.test/long"), Continuation: pb.LineContents_CONTINUATION_SOFT_EOL.Enum()},
			{Text: strPtr("url"), Continuation: pb.LineContents_CONTINUATION_HARD_EOL.Enum()},
		}, Cursor: &pb.Coord{}}, &pb.Size{Width: &width, Height: &height}, false},
		{"missing geometry", &pb.GetBufferResponse{}, nil, false},
		{"missing response", nil, nil, true},
		{"invalid response", &pb.GetBufferResponse{Status: pb.GetBufferResponse_SESSION_NOT_FOUND.Enum()}, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := makeScreenCapture("id", tt.screen, tt.size, now, now.Add(-time.Second))
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v, want failure %v", err, tt.fail)
			}
			if tt.fail {
				return
			}
			if got.SessionID != "id" || got.CapturedAt != now || got.Revision != screenRevision(tt.screen) {
				t.Errorf("capture = %#v", got)
			}
			if tt.size == nil {
				if got.Rows != nil || got.Cols != nil {
					t.Error("invented missing geometry")
				}
			} else if got.Rows == nil || got.Cols == nil || *got.Rows != 24 || *got.Cols != 80 {
				t.Error("incorrect geometry")
			}
			data, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if !json.Valid(data) {
				t.Fatalf("invalid JSON: %s", data)
			}
			if tt.name == "wrapped" {
				want := []screenLine{{Text: "https://example.test/long", SoftWrap: true}, {Text: "url", SoftWrap: false}}
				if !reflect.DeepEqual(got.Lines, want) {
					t.Errorf("lines = %#v, want %#v", got.Lines, want)
				}
			}
		})
	}
}

func TestCaptureSession(t *testing.T) {
	sessions := []*client.SessionInfo{{SessionID: "AAAA1111-1111-1111-1111-111111111111"}, {SessionID: "AAAA2222-2222-2222-2222-222222222222"}}
	for _, tt := range []struct {
		raw, want string
		fail      bool
	}{
		{"aaaa1111", sessions[0].SessionID, false},
		{"w0t1p0:" + sessions[1].SessionID, sessions[1].SessionID, false},
		{"AAAA", "", true}, {"AAA", "", true}, {"missing", "", true},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := captureSession(tt.raw, sessions)
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v, want failure %v", err, tt.fail)
			}
			if !tt.fail && got.SessionID != tt.want {
				t.Errorf("session = %q, want %q", got.SessionID, tt.want)
			}
		})
	}
}

func TestCaptureScreensOrderAndFailure(t *testing.T) {
	sessions := []*client.SessionInfo{{SessionID: "AAAA1111"}, {SessionID: "BBBB2222"}}
	for _, tt := range []struct {
		name, source        string
		allowSelf, failRead bool
		fail                bool
	}{
		{"ordered concurrent reads", "", false, false, false},
		{"self blocked", "AAAA1111", false, false, true},
		{"self allowed", "AAAA1111", true, false, false},
		{"read failure", "", false, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			secondStarted := make(chan struct{})
			var calls atomic.Int32
			failure := errors.New("screen failed")
			got, err := captureScreens(context.Background(), sessions, time.Now(), []string{"AAAA", "BBBB"}, tt.source, tt.allowSelf, func(_ context.Context, id string) (*pb.GetBufferResponse, error) {
				calls.Add(1)
				if strings.HasPrefix(id, "AAAA") {
					<-secondStarted
				} else {
					close(secondStarted)
				}
				if tt.failRead && strings.HasPrefix(id, "BBBB") {
					return nil, failure
				}
				return &pb.GetBufferResponse{Contents: []*pb.LineContents{{Text: strPtr(id)}}}, nil
			})
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v, want failure %v", err, tt.fail)
			}
			if tt.name == "self blocked" && calls.Load() != 0 {
				t.Error("read screen before rejecting self")
			}
			if tt.failRead {
				if !errors.Is(err, failure) {
					t.Errorf("error = %v, want read failure", err)
				}
				if got != nil {
					t.Error("returned incomplete batch")
				}
			}
			if !tt.fail {
				if len(got) != 2 || got[0].SessionID != "AAAA1111" || got[1].SessionID != "BBBB2222" {
					t.Errorf("captures = %#v", got)
				}
				if calls.Load() != 2 {
					t.Errorf("read calls = %d, want 2", calls.Load())
				}
			}
		})
	}
}
