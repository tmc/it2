package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/tmc/it2/internal/client"
	pb "github.com/tmc/it2/proto"
)

func TestMonitorEventTypes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		events []string
		follow bool
		want   []string
		fail   bool
	}{
		{"default", nil, false, []string{"prompt", "screen"}, false},
		{"follow", nil, true, []string{"prompt"}, false},
		{"deduplicate", []string{"screen", "screen", "keystroke"}, false, []string{"screen", "keystroke"}, false},
		{"all", []string{"all"}, false, client.NotificationEventTypesAll(), false},
		{"invalid", []string{"made-up"}, false, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := monitorEventTypes(tt.events, tt.follow)
			if (err != nil) != tt.fail {
				t.Errorf("error = %v, want failure %v", err, tt.fail)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("events = %v, want %v", got, tt.want)
			}
		})
	}
}

var monitorFixtures = []struct {
	event        string
	notification *pb.Notification
}{
	{"prompt", &pb.Notification{PromptNotification: &pb.PromptNotification{}}},
	{"screen", &pb.Notification{ScreenUpdateNotification: &pb.ScreenUpdateNotification{}}},
	{"keystroke", &pb.Notification{KeystrokeNotification: &pb.KeystrokeNotification{}}},
	{"variable", &pb.Notification{VariableChangedNotification: &pb.VariableChangedNotification{}}},
	{"escape", &pb.Notification{CustomEscapeSequenceNotification: &pb.CustomEscapeSequenceNotification{}}},
	{"new-session", &pb.Notification{NewSessionNotification: &pb.NewSessionNotification{}}},
	{"terminate-session", &pb.Notification{TerminateSessionNotification: &pb.TerminateSessionNotification{}}},
	{"layout-change", &pb.Notification{LayoutChangedNotification: &pb.LayoutChangedNotification{}}},
	{"focus-change", &pb.Notification{FocusChangedNotification: &pb.FocusChangedNotification{}}},
	{"server-rpc", &pb.Notification{ServerOriginatedRpcNotification: &pb.ServerOriginatedRPCNotification{}}},
	{"broadcast-change", &pb.Notification{BroadcastDomainsChanged: &pb.BroadcastDomainsChangedNotification{}}},
	{"profile-change", &pb.Notification{ProfileChangedNotification: &pb.ProfileChangedNotification{}}},
}

type monitorStub struct {
	requests      []*pb.NotificationRequest
	notifications []*pb.Notification
	fail          bool
}

func (c *monitorStub) SendRequest(_ context.Context, msg *pb.ClientOriginatedMessage) (*pb.ServerOriginatedMessage, error) {
	c.requests = append(c.requests, msg.GetNotificationRequest())
	if c.fail {
		return nil, errors.New("subscription failed")
	}
	status := pb.NotificationResponse_OK
	return &pb.ServerOriginatedMessage{Submessage: &pb.ServerOriginatedMessage_NotificationResponse{NotificationResponse: &pb.NotificationResponse{Status: &status}}}, nil
}

func (c *monitorStub) ReadNotification(ctx context.Context) (*pb.ServerOriginatedMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(c.notifications) == 0 {
		return nil, io.EOF
	}
	n := c.notifications[0]
	c.notifications = c.notifications[1:]
	return &pb.ServerOriginatedMessage{Submessage: &pb.ServerOriginatedMessage_Notification{Notification: n}}, nil
}

func TestMonitorNotifications(t *testing.T) {
	for _, fixture := range monitorFixtures {
		t.Run(fixture.event, func(t *testing.T) {
			c := &monitorStub{notifications: []*pb.Notification{fixture.notification}}
			emitted := 0
			err := monitorNotifications(context.Background(), c, "session", []string{fixture.event}, func(event string, n *pb.Notification) error {
				emitted++
				if event != fixture.event || n != fixture.notification {
					t.Errorf("incorrect notification emitted")
				}
				var output bytes.Buffer
				if err := writeMonitorNotification(&output, event, n, true); err != nil {
					return err
				}
				var got struct {
					Type      string
					Timestamp string
					Event     json.RawMessage
				}
				if err := json.Unmarshal(output.Bytes(), &got); err != nil {
					return err
				}
				if got.Type != fixture.event || got.Timestamp == "" || len(got.Event) == 0 {
					t.Errorf("invalid event: %s", output.Bytes())
				}
				return nil
			})
			if !errors.Is(err, io.EOF) {
				t.Errorf("error = %v, want stream end", err)
			}
			if emitted != 1 {
				t.Errorf("emitted = %d, want 1", emitted)
			}
			if len(c.requests) != 1 {
				t.Fatalf("requests = %d", len(c.requests))
			}
			req := c.requests[0]
			if !req.GetSubscribe() {
				t.Error("not subscribed")
			}
			if fixture.event == "variable" {
				if req.GetVariableMonitorRequest().GetIdentifier() != "session" {
					t.Error("missing variable scope")
				}
			}
			for _, global := range client.NotificationEventTypesGlobal() {
				if fixture.event == global && req.Session != nil {
					t.Error("global subscription has session field")
				}
			}
		})
	}
}

func TestMonitorStreamFilteringAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		fail, canceled, emitError bool
		want                      int
	}{
		{"filter", false, false, false, 1},
		{"subscription fails", true, false, false, 0},
		{"canceled", false, true, false, 0},
		{"writer fails", false, false, true, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.canceled {
				cancel()
			}
			c := &monitorStub{fail: tt.fail, notifications: []*pb.Notification{
				{KeystrokeNotification: &pb.KeystrokeNotification{}},
				{ScreenUpdateNotification: &pb.ScreenUpdateNotification{}},
			}}
			emitted := 0
			err := monitorNotifications(ctx, c, "session", []string{"screen"}, func(string, *pb.Notification) error {
				emitted++
				if tt.emitError {
					return io.ErrClosedPipe
				}
				return nil
			})
			if emitted != tt.want {
				t.Errorf("emitted = %d, want %d", emitted, tt.want)
			}
			if tt.canceled && err != nil {
				t.Errorf("cancellation error: %v", err)
			}
			if !tt.canceled && err == nil {
				t.Error("missing terminal error")
			}
			if tt.emitError && !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("writer error = %v", err)
			}
		})
	}
}

func TestMonitorAllMixedStream(t *testing.T) {
	c := &monitorStub{}
	for _, fixture := range monitorFixtures {
		c.notifications = append(c.notifications, fixture.notification)
	}
	events, err := monitorEventTypes([]string{"all"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	err = monitorNotifications(context.Background(), c, "session", events, func(event string, _ *pb.Notification) error {
		got = append(got, event)
		return nil
	})
	if !errors.Is(err, io.EOF) {
		t.Fatalf("error = %v", err)
	}
	var want []string
	for _, fixture := range monitorFixtures {
		want = append(want, fixture.event)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("emitted = %v, want %v", got, want)
	}
	if len(c.requests) != len(events) {
		t.Errorf("requests = %d, want %d", len(c.requests), len(events))
	}
}
