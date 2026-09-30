package session

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tmc/it2/internal/client"
	pb "github.com/tmc/it2/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

func monitorEventTypes(events []string, followPrompts bool) ([]string, error) {
	if len(events) == 0 {
		if followPrompts {
			return []string{"prompt"}, nil
		}
		return []string{"prompt", "screen"}, nil
	}
	var result []string
	seen := make(map[string]bool)
	for _, event := range events {
		expanded := []string{event}
		if event == "all" {
			expanded = client.NotificationEventTypesAll()
		}
		for _, name := range expanded {
			if _, err := client.NotificationTypeFromString(name); err != nil {
				return nil, err
			}
			if !seen[name] {
				result = append(result, name)
				seen[name] = true
			}
		}
	}
	return result, nil
}

type monitorClient interface {
	SendRequest(context.Context, *pb.ClientOriginatedMessage) (*pb.ServerOriginatedMessage, error)
	ReadNotification(context.Context) (*pb.ServerOriginatedMessage, error)
}

func monitorSubscription(event, id string) (*pb.NotificationRequest, error) {
	kind, err := client.NotificationTypeFromString(event)
	if err != nil {
		return nil, err
	}
	subscribe := true
	req := &pb.NotificationRequest{Subscribe: &subscribe, NotificationType: &kind}
	for _, global := range client.NotificationEventTypesGlobal() {
		if event == global {
			return req, nil
		}
	}
	if event == "variable" {
		name := "*"
		scope := pb.VariableScope_SESSION
		req.Arguments = &pb.NotificationRequest_VariableMonitorRequest{VariableMonitorRequest: &pb.VariableMonitorRequest{Name: &name, Scope: &scope, Identifier: &id}}
	} else {
		req.Session = &id
	}
	return req, nil
}

func monitorNotifications(ctx context.Context, c monitorClient, id string, events []string, emit func(string, *pb.Notification) error) error {
	selected := make(map[string]bool)
	for _, event := range events {
		req, err := monitorSubscription(event, id)
		if err != nil {
			return err
		}
		response, err := c.SendRequest(ctx, &pb.ClientOriginatedMessage{Submessage: &pb.ClientOriginatedMessage_NotificationRequest{NotificationRequest: req}})
		if err != nil {
			return fmt.Errorf("subscribe to %s: %w", event, err)
		}
		if response.GetNotificationResponse() == nil || response.GetNotificationResponse().GetStatus() != pb.NotificationResponse_OK {
			return fmt.Errorf("subscribe to %s: invalid subscription response", event)
		}
		selected[event] = true
	}
	for {
		msg, err := c.ReadNotification(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("read notification: %w", err)
		}
		notification := msg.GetNotification()
		if notification == nil {
			continue
		}
		event := monitorNotificationType(notification)
		if !selected[event] {
			continue
		}
		if err := emit(event, notification); err != nil {
			return fmt.Errorf("emit %s notification: %w", event, err)
		}
	}
}

func monitorNotificationType(n *pb.Notification) string {
	switch {
	case n.GetPromptNotification() != nil:
		return "prompt"
	case n.GetKeystrokeNotification() != nil:
		return "keystroke"
	case n.GetScreenUpdateNotification() != nil:
		return "screen"
	case n.GetVariableChangedNotification() != nil:
		return "variable"
	case n.GetCustomEscapeSequenceNotification() != nil:
		return "escape"
	case n.GetNewSessionNotification() != nil:
		return "new-session"
	case n.GetTerminateSessionNotification() != nil:
		return "terminate-session"
	case n.GetLayoutChangedNotification() != nil:
		return "layout-change"
	case n.GetFocusChangedNotification() != nil:
		return "focus-change"
	case n.GetServerOriginatedRpcNotification() != nil:
		return "server-rpc"
	case n.GetBroadcastDomainsChanged() != nil:
		return "broadcast-change"
	case n.GetProfileChangedNotification() != nil:
		return "profile-change"
	}
	return ""
}

func writeMonitorNotification(w io.Writer, event string, n *pb.Notification, jsonOutput bool) error {
	raw, err := protojson.Marshal(n)
	if err != nil {
		return err
	}
	if !jsonOutput {
		_, err := fmt.Fprintf(w, "[%s] %s %s\n", time.Now().Format("15:04:05"), event, strings.TrimSpace(string(raw)))
		return err
	}
	return json.NewEncoder(w).Encode(struct {
		Type      string          `json:"type"`
		Timestamp string          `json:"timestamp"`
		Event     json.RawMessage `json:"event"`
	}{event, time.Now().Format(time.RFC3339Nano), raw})
}
