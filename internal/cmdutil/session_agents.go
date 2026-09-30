package cmdutil

import (
	"fmt"
	"strings"

	"github.com/tmc/it2/internal/agentbind"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/destination"
	"github.com/tmc/it2/internal/panesize"
)

func enrichAgentFields(sessions []*client.SessionInfo, minRows, minCols int, binding func(string) (*agentbind.Binding, error)) error {
	for _, session := range sessions {
		session.Harness = destination.Harness(session.ProcessName)
		session.IsAgent = session.Harness != ""
		session.AgentState = "unknown"
		session.ConversationID, session.ConversationAt = "", nil
		rows, cols := 0, 0
		if session.GridSize != nil {
			rows, cols = int(session.GridSize.GetHeight()), int(session.GridSize.GetWidth())
		}
		session.Usable, _ = panesize.Usable(rows, cols, minRows, minCols)
		if !session.IsAgent {
			continue
		}
		switch {
		case strings.ContainsAny(session.SessionName, "◐◑"):
			session.AgentState = "working"
		case strings.Contains(session.SessionName, "✳"):
			session.AgentState = "idle"
		}
		latest, err := binding(session.SessionID)
		if err != nil {
			return fmt.Errorf("read agent binding for %s: %w", session.SessionID, err)
		}
		if latest != nil {
			session.ConversationID = latest.ConversationID
			session.ConversationAt = &latest.At
		}
	}
	return nil
}
