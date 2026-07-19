package client

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	pb "github.com/tmc/it2/proto"
)

// setVariableScope sets the scope oneof on a VariableRequest. Session ids are
// normalized so callers may pass a bare UUID or the $ITERM_SESSION_ID form.
func setVariableScope(req *pb.VariableRequest, scope, id string) error {
	switch scope {
	case "session":
		req.Scope = &pb.VariableRequest_SessionId{SessionId: NormalizeSessionID(id)}
	case "tab":
		req.Scope = &pb.VariableRequest_TabId{TabId: id}
	case "window":
		req.Scope = &pb.VariableRequest_WindowId{WindowId: id}
	case "app":
		req.Scope = &pb.VariableRequest_App{App: true}
	default:
		return fmt.Errorf("invalid scope: %s (must be session, tab, window, or app)", scope)
	}
	return nil
}

// formatVariableError converts VariableResponse_Status to a descriptive error
func formatVariableError(status pb.VariableResponse_Status) error {
	switch status {
	case pb.VariableResponse_OK:
		return nil
	case pb.VariableResponse_SESSION_NOT_FOUND:
		return fmt.Errorf("session not found")
	case pb.VariableResponse_INVALID_NAME:
		return fmt.Errorf("invalid variable name (user-defined variables must begin with 'user.')")
	case pb.VariableResponse_MISSING_SCOPE:
		return fmt.Errorf("missing scope in request")
	case pb.VariableResponse_TAB_NOT_FOUND:
		return fmt.Errorf("tab not found")
	case pb.VariableResponse_MULTI_GET_DISALLOWED:
		return fmt.Errorf("multiple variable get requests not allowed")
	case pb.VariableResponse_WINDOW_NOT_FOUND:
		return fmt.Errorf("window not found")
	default:
		return fmt.Errorf("variable operation failed with status: %v", status)
	}
}

// GetVariableWithScope gets a variable value with explicit scope control
func (c *Client) GetVariableWithScope(ctx context.Context, scope string, id string, name string) (string, error) {
	req := &pb.VariableRequest{
		Get: []string{name},
	}
	if err := setVariableScope(req, scope, id); err != nil {
		return "", err
	}

	msg := &pb.ClientOriginatedMessage{
		Submessage: &pb.ClientOriginatedMessage_VariableRequest{
			VariableRequest: req,
		},
	}

	response, err := c.SendRequest(ctx, msg)
	if err != nil {
		return "", err
	}

	if varResponse := response.GetVariableResponse(); varResponse != nil {
		// Check response status first
		if varResponse.GetStatus() != pb.VariableResponse_OK {
			return "", formatVariableError(varResponse.GetStatus())
		}

		if varResponse.GetValues() != nil && len(varResponse.GetValues()) > 0 {
			return varResponse.GetValues()[0], nil
		}
		return "", fmt.Errorf("variable not found")
	}

	return "", fmt.Errorf("unexpected response type")
}

// GetMultipleVariablesWithScope gets multiple variable values in a single API call.
// Returns a map of variable name to value. Variables that don't exist are omitted.
func (c *Client) GetMultipleVariablesWithScope(ctx context.Context, scope string, id string, names []string) (map[string]string, error) {
	req := &pb.VariableRequest{
		Get: names,
	}
	if err := setVariableScope(req, scope, id); err != nil {
		return nil, err
	}

	msg := &pb.ClientOriginatedMessage{
		Submessage: &pb.ClientOriginatedMessage_VariableRequest{
			VariableRequest: req,
		},
	}

	response, err := c.SendRequest(ctx, msg)
	if err != nil {
		return nil, err
	}

	if varResponse := response.GetVariableResponse(); varResponse != nil {
		// Check response status first
		if varResponse.GetStatus() != pb.VariableResponse_OK {
			return nil, formatVariableError(varResponse.GetStatus())
		}

		result := make(map[string]string)
		values := varResponse.GetValues()
		for i, name := range names {
			if i < len(values) && values[i] != "" {
				result[name] = values[i]
			}
		}
		return result, nil
	}

	return nil, fmt.Errorf("unexpected response type")
}

// SetVariableWithScope sets a variable value with explicit scope control
func (c *Client) SetVariableWithScope(ctx context.Context, scope string, id string, name string, value string) error {
	req := &pb.VariableRequest{
		Set: []*pb.VariableRequest_Set{
			{
				Name:  &name,
				Value: &value,
			},
		},
	}
	if err := setVariableScope(req, scope, id); err != nil {
		return err
	}

	msg := &pb.ClientOriginatedMessage{
		Submessage: &pb.ClientOriginatedMessage_VariableRequest{
			VariableRequest: req,
		},
	}

	response, err := c.SendRequest(ctx, msg)
	if err != nil {
		return err
	}

	// Check response status
	if varResponse := response.GetVariableResponse(); varResponse != nil {
		if varResponse.GetStatus() != pb.VariableResponse_OK {
			return formatVariableError(varResponse.GetStatus())
		}
	}

	return nil
}

// GetVariable gets the value of a variable (backward compatibility)
// Deprecated: Use GetVariableWithScope instead
func (c *Client) GetVariable(ctx context.Context, sessionID, name string) (string, error) {
	if sessionID != "" {
		return c.GetVariableWithScope(ctx, "session", sessionID, name)
	}
	return c.GetVariableWithScope(ctx, "app", "", name)
}

// SetVariable sets the value of a variable (backward compatibility)
// Deprecated: Use SetVariableWithScope instead
func (c *Client) SetVariable(ctx context.Context, sessionID, name, value string) error {
	if sessionID != "" {
		return c.SetVariableWithScope(ctx, "session", sessionID, name, value)
	}
	return c.SetVariableWithScope(ctx, "app", "", name, value)
}

// ListVariableMapWithScope returns all variables in a scope as a name->value map
// in a single request. Getting the special name "*" makes iTerm2 return one JSON
// dictionary of every variable, so this decodes that dictionary directly rather
// than issuing a follow-up Get per name.
func (c *Client) ListVariableMapWithScope(ctx context.Context, scope string, id string) (map[string]string, error) {
	req := &pb.VariableRequest{
		Get: []string{"*"}, // "*" returns all variables as one JSON dictionary
	}
	if err := setVariableScope(req, scope, id); err != nil {
		return nil, err
	}

	msg := &pb.ClientOriginatedMessage{
		Submessage: &pb.ClientOriginatedMessage_VariableRequest{
			VariableRequest: req,
		},
	}

	response, err := c.SendRequest(ctx, msg)
	if err != nil {
		return nil, err
	}

	varResponse := response.GetVariableResponse()
	if varResponse == nil {
		return nil, fmt.Errorf("unexpected response type")
	}
	if varResponse.GetStatus() != pb.VariableResponse_OK {
		return nil, formatVariableError(varResponse.GetStatus())
	}

	values := varResponse.GetValues()
	if len(values) == 0 {
		return map[string]string{}, nil
	}

	// The single value is a JSON object mapping name -> JSON-encoded value.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(values[0]), &raw); err != nil {
		return nil, fmt.Errorf("decode variable dictionary: %w", err)
	}
	result := make(map[string]string, len(raw))
	for name, v := range raw {
		result[name] = string(v)
	}
	return result, nil
}

// ListVariablesWithScope lists the names of all variables in a specific scope.
func (c *Client) ListVariablesWithScope(ctx context.Context, scope string, id string) ([]string, error) {
	m, err := c.ListVariableMapWithScope(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// DeleteVariableWithScope deletes/unsets a variable with explicit scope control
func (c *Client) DeleteVariableWithScope(ctx context.Context, scope string, id string, name string) error {
	// To delete a variable, we set it to null (JSON)
	// This causes iTerm2 to unset the variable and fall back to default values
	return c.SetVariableWithScope(ctx, scope, id, name, "null")
}

// VariableInfo represents variable information for listing
type VariableInfo struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Scope string `json:"scope"`
	ID    string `json:"id,omitempty"`
}

// GetAllVariables gets all variables from all scopes (requires session/tab/window IDs).
// Each scope is fetched in a single request via the "*" wildcard.
func (c *Client) GetAllVariables(ctx context.Context, sessionID, tabID, windowID string) ([]*VariableInfo, error) {
	var allVars []*VariableInfo

	collect := func(scope, id string) {
		m, err := c.ListVariableMapWithScope(ctx, scope, id)
		if err != nil {
			return
		}
		names := make([]string, 0, len(m))
		for name := range m {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			allVars = append(allVars, &VariableInfo{
				Name:  name,
				Value: m[name],
				Scope: scope,
				ID:    id,
			})
		}
	}

	collect("app", "")
	if sessionID != "" {
		collect("session", NormalizeSessionID(sessionID))
	}
	if tabID != "" {
		collect("tab", tabID)
	}
	if windowID != "" {
		collect("window", windowID)
	}

	return allVars, nil
}

// MonitorVariable starts monitoring a variable for changes using VariableMonitorRequest
func (c *Client) MonitorVariable(ctx context.Context, scope, identifier, name string) (<-chan string, error) {
	ch := make(chan string, 100)

	// Convert scope string to VariableScope enum
	var varScope pb.VariableScope
	var monitorID string
	switch scope {
	case "session":
		varScope = pb.VariableScope_SESSION
		monitorID = NormalizeSessionID(identifier)
	case "tab":
		varScope = pb.VariableScope_TAB
		monitorID = identifier
	case "window":
		varScope = pb.VariableScope_WINDOW
		monitorID = identifier
	case "app":
		varScope = pb.VariableScope_APP
		monitorID = ""
	default:
		return nil, fmt.Errorf("invalid scope: %s (must be session, tab, window, or app)", scope)
	}

	// Create VariableMonitorRequest
	varMonitorReq := &pb.VariableMonitorRequest{
		Name:       &name,
		Scope:      &varScope,
		Identifier: &monitorID,
	}

	// Subscribe to variable notifications using VariableMonitorRequest
	subscribe := true
	notifType := pb.NotificationType_NOTIFY_ON_VARIABLE_CHANGE
	msg := &pb.ClientOriginatedMessage{
		Submessage: &pb.ClientOriginatedMessage_NotificationRequest{
			NotificationRequest: &pb.NotificationRequest{
				Subscribe:        &subscribe,
				NotificationType: &notifType,
				Arguments: &pb.NotificationRequest_VariableMonitorRequest{
					VariableMonitorRequest: varMonitorReq,
				},
			},
		},
	}

	// Send subscription request
	response, err := c.SendRequest(ctx, msg)
	if err != nil {
		return nil, fmt.Errorf("failed to subscribe to variable notifications: %w", err)
	}

	// Check response
	if resp := response.GetNotificationResponse(); resp != nil {
		if resp.GetStatus() != pb.NotificationResponse_OK {
			return nil, fmt.Errorf("variable monitoring subscription failed: %v", resp.GetStatus())
		}
	}

	// Start goroutine to monitor variable changes
	go func() {
		defer close(ch)
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.messages:
				if !ok {
					return
				}
				// Check if it's a variable notification
				if notification := msg.GetNotification(); notification != nil {
					if varNotif := notification.GetVariableChangedNotification(); varNotif != nil {
						if varNotif.GetName() == name {
							ch <- varNotif.GetJsonNewValue()
						}
					}
				}
			}
		}
	}()

	return ch, nil
}
