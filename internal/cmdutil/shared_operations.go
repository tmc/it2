package cmdutil

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tmc/it2/internal/agentbind"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/panesize"
	"github.com/tmc/it2/internal/plugins"
	"github.com/tmc/it2/internal/scope"
	"github.com/tmc/it2/internal/sessionvars"
	pb "github.com/tmc/it2/proto"
)

// SharedListOptions contains common options for list operations
type SharedListOptions struct {
	WindowID      string
	TabID         string
	SessionID     string
	Filter        string
	ScopeFlag     string
	Format        string
	Columns       []string
	SortBy        string
	SortReverse   bool
	Quiet         bool
	Wide          bool
	NoHyperlinks  bool
	PluginPattern *regexp.Regexp
	SkipPlugins   bool
	IncludeBuried bool

	// Vars names session variables to fetch and show alongside each session.
	// An empty name list with WithVars set fetches every variable.
	Vars     []string
	WithVars bool

	// ShowUsable adds a judgement of whether each pane is big enough to
	// drive; OnlyUnusable keeps just the ones that are not.
	ShowUsable   bool
	OnlyUnusable bool
	MinRows      int
	MinCols      int
}

// SharedListOperations provides shared listing functionality for both flat and hierarchical commands
type SharedListOperations struct {
	client *client.Client
	ctx    context.Context
}

// NewSharedListOperations creates a new instance with client and context
func NewSharedListOperations(client *client.Client, ctx context.Context) *SharedListOperations {
	return &SharedListOperations{
		client: client,
		ctx:    ctx,
	}
}

// ListSessions lists sessions with optional filtering by window and tab
func (s *SharedListOperations) ListSessions(opts SharedListOptions) error {
	// Get raw response for tree format (need the full split tree structure)
	var rawResp interface{}
	if opts.Format == "tree" {
		resp, err := s.client.ListSessionsRaw(s.ctx)
		if err != nil {
			return fmt.Errorf("failed to list sessions: %w", err)
		}
		rawResp = resp
	}

	var sessions []*client.SessionInfo
	var err error
	sessions, err = s.client.ListSessionsWithOptions(s.ctx, client.ListSessionsOptions{IncludeBuried: opts.IncludeBuried, IncludeJobInfo: true})
	if err != nil {
		return fmt.Errorf("failed to list sessions: %w", err)
	}

	// Apply scope filtering first
	scopedSessions := scope.Filter(sessions, opts.ScopeFlag)

	// Filter sessions based on options
	var filteredSessions []*client.SessionInfo
	for _, session := range scopedSessions {
		// Apply window filter if specified
		if opts.WindowID != "" && session.WindowID != opts.WindowID {
			continue
		}
		// Apply tab filter if specified
		if opts.TabID != "" && session.TabID != opts.TabID {
			continue
		}
		// Apply session filter if specified
		if opts.SessionID != "" && session.SessionID != opts.SessionID {
			continue
		}
		// Apply name/title filter if specified
		if opts.Filter != "" {
			filterLower := strings.ToLower(opts.Filter)
			sessionNameLower := strings.ToLower(session.SessionName)
			tabTitleLower := strings.ToLower(session.TabTitle)
			windowTitleLower := strings.ToLower(session.WindowTitle)
			if !strings.Contains(sessionNameLower, filterLower) &&
				!strings.Contains(tabTitleLower, filterLower) &&
				!strings.Contains(windowTitleLower, filterLower) {
				continue
			}
		}
		filteredSessions = append(filteredSessions, session)
	}

	// Judge pane usability. A pane at 80x1 hosts a live agent that cannot
	// render a TUI and cannot be sent text, and no listing said so.
	if opts.ShowUsable {
		var usable []*client.SessionInfo
		for _, session := range filteredSessions {
			rows, cols := 0, 0
			if size := session.GridSize; size != nil {
				rows, cols = int(size.GetHeight()), int(size.GetWidth())
			}
			ok, reason := panesize.Usable(rows, cols, opts.MinRows, opts.MinCols)
			if opts.OnlyUnusable && ok {
				continue
			}
			if session.PluginData == nil {
				session.PluginData = map[string]interface{}{}
			}
			session.PluginData["usable"] = reason
			if !ok {
				session.PluginData["usable"] = "NO: " + reason
			}
			usable = append(usable, session)
		}
		filteredSessions = usable
	}

	// Attach session variables, which ride the plugin-data channel so they
	// appear as columns in tables and as fields in JSON without a second
	// output path.
	if opts.WithVars {
		ids := make([]string, len(filteredSessions))
		for i, session := range filteredSessions {
			ids[i] = session.SessionID
		}
		values := sessionvars.Fetch(s.ctx, s.client, ids, opts.Vars, sessionvars.DefaultConcurrency)
		for _, session := range filteredSessions {
			for name, value := range values[session.SessionID] {
				if session.PluginData == nil {
					session.PluginData = map[string]interface{}{}
				}
				session.PluginData[name] = value
			}
		}
	}

	// Apply plugin enrichment - only if enabled and columns require it
	if !opts.SkipPlugins && plugins.ShouldRunPlugins(opts.Columns) {
		registry := plugins.NewRegistry()
		if err := registry.DiscoverAndRegister(); err == nil {
			enrichers := registry.GetEnrichers()
			if opts.PluginPattern != nil {
				enrichers = plugins.FilterEnrichersByPattern(enrichers, opts.PluginPattern)
			}
			activeEnrichers := plugins.FilterEnrichers(enrichers, opts.Columns)

			if len(activeEnrichers) > 0 {
				plugins.EnrichSessionsParallel(s.ctx, filteredSessions, activeEnrichers)

				// Save metrics after enrichment
				plugins.GetMetricsStore().Save()
			}
		}
	}

	if err := enrichAgentFields(filteredSessions, opts.MinRows, opts.MinCols, agentbind.Latest); err != nil {
		return err
	}

	// Format and output
	// Disable hyperlinks by default
	enableHyperlinks := false
	formatter := formatting.NewWithHyperlinks(opts.Format, opts.Columns, opts.SortBy, opts.SortReverse, opts.Quiet, enableHyperlinks)
	formatter.SetWide(opts.Wide)

	// Use raw tree structure for tree format
	if opts.Format == "tree" && rawResp != nil {
		if pbResp, ok := rawResp.(*pb.ListSessionsResponse); ok {
			return formatter.FormatSessionsWithRawTree(pbResp, filteredSessions)
		}
	}

	return formatter.FormatSessions(filteredSessions)
}

// ListTabs lists tabs with optional filtering by window
func (s *SharedListOperations) ListTabs(opts SharedListOptions) error {
	// Get sessions to build tab information
	sessions, err := s.client.ListSessions(s.ctx)
	if err != nil {
		return fmt.Errorf("failed to list sessions: %w", err)
	}

	// Get the currently selected tab to mark it as active
	selectedTabID := ""
	if focusInfo, err := s.client.GetFocus(s.ctx); err == nil {
		selectedTabID = focusInfo.TabId
	}

	// Build tab info from sessions
	tabInfos := s.buildTabInfoFromSessions(sessions, opts.WindowID, selectedTabID)

	// Apply plugin enrichment unless disabled
	if !opts.SkipPlugins {
		registry := plugins.NewRegistry()
		if err := registry.DiscoverAndRegister(); err == nil {
			enrichers := registry.GetTabEnrichers()
			plugins.EnrichTabs(s.ctx, tabInfos, enrichers)
		}
	}

	// Format and output
	// Disable hyperlinks by default
	enableHyperlinks := false
	formatter := formatting.NewWithHyperlinks(opts.Format, opts.Columns, opts.SortBy, opts.SortReverse, opts.Quiet, enableHyperlinks)
	return formatter.FormatTabs(tabInfos)
}

// ListWindows lists all windows
func (s *SharedListOperations) ListWindows(opts SharedListOptions) error {
	windows, err := s.client.ListWindows(s.ctx)
	if err != nil {
		return fmt.Errorf("failed to list windows: %w", err)
	}

	// Get sessions to calculate session counts per window
	sessions, err := s.client.ListSessions(s.ctx)
	if err == nil {
		// Count sessions per window
		sessionCounts := make(map[string]int)
		for _, session := range sessions {
			sessionCounts[session.WindowID]++
		}
		// Update window session counts
		for _, window := range windows {
			window.SessionCount = sessionCounts[window.WindowID]
		}
	}

	// Apply plugins to windows unless disabled
	if !opts.SkipPlugins {
		registry := plugins.NewRegistry()
		if err := registry.DiscoverAndRegister(); err == nil {
			windowEnrichers := registry.GetWindowEnrichers()
			plugins.EnrichWindows(s.ctx, windows, windowEnrichers)
		}
	}

	// Disable hyperlinks by default
	enableHyperlinks := false
	formatter := formatting.NewWithHyperlinks(opts.Format, opts.Columns, opts.SortBy, opts.SortReverse, opts.Quiet, enableHyperlinks)
	return formatter.FormatClientWindows(windows)
}

// buildTabInfoFromSessions builds tab information from session data
func (s *SharedListOperations) buildTabInfoFromSessions(sessions []*client.SessionInfo, windowID string, selectedTabID string) []*formatting.TabInfo {
	tabMap := make(map[string]*formatting.TabInfo)

	for _, session := range sessions {
		// Filter by window if specified
		if windowID != "" && session.WindowID != windowID {
			continue
		}

		// Create or update tab info
		key := session.WindowID + ":" + session.TabID
		if tab, exists := tabMap[key]; !exists {
			// Use TabTitle if available, otherwise use first session's name
			title := session.TabTitle
			if title == "" && session.SessionName != "" {
				title = session.SessionName
			}
			// Check if this tab is the selected one
			isActive := (session.TabID == selectedTabID)
			tabMap[key] = &formatting.TabInfo{
				WindowID:     session.WindowID,
				WindowNumber: int(session.WindowNumber),
				TabID:        session.TabID,
				Title:        title,
				Position:     0,        // Position needs to be determined differently
				Active:       isActive, // Set based on selected tab
				Sessions:     []*client.SessionInfo{session},
			}
		} else {
			// Add session to existing tab
			tab.Sessions = append(tab.Sessions, session)
			// Update title preference: TabTitle > first SessionName
			if tab.Title == "" {
				if session.TabTitle != "" {
					tab.Title = session.TabTitle
				} else if session.SessionName != "" {
					tab.Title = session.SessionName
				}
			}
		}
	}

	// Convert map to slice
	var result []*formatting.TabInfo
	for _, tabInfo := range tabMap {
		result = append(result, tabInfo)
	}

	return result
}

// ResolveWindowID converts a window index (like "0", "1") to the actual window UUID
// Returns the input unchanged if it's already a UUID or if resolution fails
func (s *SharedListOperations) ResolveWindowID(windowIDOrIndex string) (string, error) {
	// If it already looks like a UUID, return as-is
	if strings.HasPrefix(windowIDOrIndex, "pty-") && len(windowIDOrIndex) > 4 {
		return windowIDOrIndex, nil
	}

	// Try to parse as index
	index, err := strconv.Atoi(windowIDOrIndex)
	if err != nil {
		// Not a number, return as-is (might be a custom ID format)
		return windowIDOrIndex, nil
	}

	// Get all sessions to build window mapping
	sessions, err := s.client.ListSessions(s.ctx)
	if err != nil {
		return windowIDOrIndex, fmt.Errorf("failed to list sessions for window resolution: %w", err)
	}

	// Build index to UUID mapping
	windowIndexMap := make(map[int]string)
	for _, session := range sessions {
		windowIndexMap[int(session.WindowNumber)] = session.WindowID
	}

	// Look up the UUID for this index
	if uuid, exists := windowIndexMap[index]; exists {
		return uuid, nil
	}

	// Index not found, return original (might be valid in some contexts)
	return windowIDOrIndex, nil
}
