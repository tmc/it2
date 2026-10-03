package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/sessionid"
	"github.com/tmc/it2/internal/sessionvars"
)

// NewJumpCommand creates the jump command. It is registered both under
// 'session' and at the top level, so a fresh command is built per call.
func NewJumpCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "jump [<text>]",
		Short: "Jump to the pane that best matches some text",
		Long: `Jump to the pane that best matches some text.

With no argument the text comes from the clipboard, so copying a directory, a
tab name, an error message or a command and running 'it2 jump' goes to the pane
it came from.

Panes are ranked in tiers, best first:

  id      the text is a session id, or the leading characters of one
  name    a badge, tab title or session title matches, exact before prefix
          before substring; those are deliberate labels, so they outrank text
          that merely happens to be on screen
  screen  the text is on the pane's screen right now
  place   the text matches the working directory or the running process
  buffer  the text is in the pane's scrollback but has scrolled off

Within a tier the most recent match wins: the pane with the least output
printed after the match. The scrollback sweep is the expensive one, so it runs
only when nothing else matched, or with --deep.

The pane you run this from is excluded, since the text you are searching for is
usually on its screen already. Pass --include-self to keep it.`,
		Example: cmdutil.Doc(`
			# Jump to whatever the clipboard came from
			$ it2 jump

			# Jump to the tab named it2
			$ it2 jump it2

			# Jump to a session by id, in full or abbreviated
			$ it2 jump D304

			# Jump to a session you badged
			$ it2 session set-badge $SID "reviewer"
			$ it2 jump reviewer

			# Jump to the pane working in a directory
			$ it2 jump /src/github.com/tmc/it2

			# Jump to the pane that printed an error
			$ it2 jump "connection refused"

			# Show the ranking instead of jumping
			$ it2 jump md2html --all

			# Print the winning session id without jumping
			$ it2 jump md2html -n

			# Search deeper into scrollback
			$ it2 jump "connection refused" --deep --lines 2000
		`),
		Args: cobra.RangeArgs(0, 1),
		RunE: runJump,
	}

	cmd.Flags().BoolP("dry-run", "n", false, "Print the winning session ID instead of jumping")
	cmd.Flags().Bool("all", false, "Print every matching pane, best first, without jumping")
	cmd.Flags().Bool("deep", false, "Always sweep scrollback, not only when nothing else matched")
	cmd.Flags().Int32("lines", 200, "Scrollback lines per pane to sweep")
	cmd.Flags().Bool("include-self", false, "Consider the pane this command runs in")
	cmd.Flags().Int("concurrency", jumpConcurrency, "Requests in flight at once")

	return cmd
}

// jumpConcurrency bounds in-flight screen and variable requests. The API
// multiplexes over one connection; a few hundred panes answer in about a
// second at this width.
const jumpConcurrency = 64

// A jumpTier is why a pane matched. Higher tiers win outright.
type jumpTier int

const (
	tierNone jumpTier = iota
	tierBuffer
	tierPlace
	tierScreen
	tierName
	tierID
)

func (t jumpTier) String() string {
	switch t {
	case tierID:
		return "id"
	case tierName:
		return "name"
	case tierScreen:
		return "screen"
	case tierPlace:
		return "place"
	case tierBuffer:
		return "buffer"
	}
	return "none"
}

// A jumpCandidate is one pane scored against the query.
type jumpCandidate struct {
	SessionID    string `json:"session_id"`
	WindowID     string `json:"-"`
	TabID        string `json:"-"`
	WindowNumber int32  `json:"window_number"`
	Badge        string `json:"badge,omitempty"`
	TabTitle     string `json:"tab_title,omitempty"`
	Name         string `json:"name,omitempty"`
	Directory    string `json:"directory,omitempty"`
	Process      string `json:"process,omitempty"`
	Tier         string `json:"tier"`
	Reason       string `json:"reason"`

	tier jumpTier
	// nameRank orders label matches: exact, then prefix, then substring.
	nameRank int
	// linesSince counts the lines printed after the match. Fewer means the
	// match is closer to what the pane is doing now.
	linesSince int
	// tabCurrent reports whether this pane is the one its tab is showing.
	tabCurrent bool
}

// better reports whether a sorts ahead of b.
func (a jumpCandidate) better(b jumpCandidate) bool {
	if a.tier != b.tier {
		return a.tier > b.tier
	}
	if a.nameRank != b.nameRank {
		return a.nameRank > b.nameRank
	}
	if a.linesSince != b.linesSince {
		return a.linesSince < b.linesSince
	}
	if a.tabCurrent != b.tabCurrent {
		return a.tabCurrent
	}
	if a.WindowNumber != b.WindowNumber {
		return a.WindowNumber < b.WindowNumber
	}
	return a.SessionID < b.SessionID
}

// jumpQuery reduces raw text to something a single line can match. A clipboard
// holding several lines is almost always a paste of one interesting line plus
// context, so the first non-empty line is what gets searched.
func jumpQuery(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// clipboardText returns the current clipboard contents.
func clipboardText() (string, error) {
	out, err := exec.Command("pbpaste").Output()
	if err != nil {
		return "", fmt.Errorf("read clipboard: %w", err)
	}
	return string(out), nil
}

// jumpSessionIDs returns the live session ids the query names, whether written
// in full or as the leading characters people actually type.
//
// Ids are rarely copied alone. They come quoted, punctuated, or with a word in
// front of them, so each word of the query is considered, stripped of whatever
// wraps it. A word counts only when it is hex digits and dashes matching the
// front of a real id: a query that names a live pane is about that pane, however
// it was written.
//
// A lone word needs four such characters, the floor the rest of the CLI uses for
// prefix matching, which also keeps a word like "it2" from being read as an id.
// Inside a longer query the floor is six, because a short hex word there is more
// often a coincidence than an id.
func jumpSessionIDs(ids []string, query string) []string {
	words := strings.Fields(query)
	least := 4
	if len(words) > 1 {
		least = 6
	}
	var matched []string
	seen := make(map[string]bool)
	for _, word := range words {
		word = idWord(word)
		if len(word) < least {
			continue
		}
		for _, id := range ids {
			if !strings.HasPrefix(strings.ToUpper(id), word) || seen[id] {
				continue
			}
			seen[id] = true
			matched = append(matched, id)
		}
	}
	return matched
}

// idWord returns word uppercased and stripped of anything an id cannot contain,
// so that "(df6906f6)," and `"DF6906F6"` both read as the id they carry. The
// trailing debris goes first, because the environment form w6t12p3:UUID keeps
// its id after a colon and dropping a trailing one would take the id with it. A
// word with hex on both sides of the debris, such as "ab/cd", is not an id and
// comes back empty.
func idWord(word string) string {
	isIDChar := func(r rune) bool {
		return r >= '0' && r <= '9' || r >= 'A' && r <= 'F' || r == '-'
	}
	notIDChar := func(r rune) bool { return !isIDChar(r) }

	word = strings.ToUpper(strings.TrimRightFunc(word, notIDChar))
	word = strings.TrimLeftFunc(sessionid.Normalize(word), notIDChar)
	if strings.IndexFunc(word, notIDChar) >= 0 {
		return ""
	}
	return word
}

// customBadge returns the badge only when somebody chose it. The stock profile
// badge is the template \(id), which renders as the pane's own session id: it
// says nothing the id tier does not already say, and left in it would make any
// four hex digits match hundreds of panes.
func customBadge(badge, sessionID string) string {
	if strings.EqualFold(badge, sessionID) || strings.EqualFold(badge, shortID(sessionID)) {
		return ""
	}
	return badge
}

// matchName scores a label against the query: 3 for an exact match, 2 for a
// prefix, 1 for a substring, 0 for no match.
//
// A label is scored whole and line by line, best line winning. Badges are
// written across several lines, so "reviewer" should count as an exact match
// against a badge whose second line is exactly that.
func matchName(label, query string) int {
	best := matchLine(label, query)
	if !strings.Contains(label, "\n") {
		return best
	}
	for _, line := range strings.Split(label, "\n") {
		if rank := matchLine(line, query); rank > best {
			best = rank
		}
	}
	return best
}

func matchLine(label, query string) int {
	if jumpCommandLine.MatchString(label) {
		return 0
	}
	label, query = strings.ToLower(strings.TrimSpace(label)), strings.ToLower(query)
	switch {
	case label == "" || query == "":
		return 0
	case label == query:
		return 3
	case strings.HasPrefix(label, query):
		return 2
	case strings.Contains(label, query):
		return 1
	}
	return 0
}

// matchDirectory reports whether a pane sitting in dir should count as a match
// for the query. A directory matches if it contains the query, and also if the
// query is an ancestor of it: copying a repository root should find the pane
// working inside it.
func matchDirectory(dir, query string) bool {
	if dir == "" || dir == "/" || query == "" {
		return false
	}
	if strings.Contains(strings.ToLower(dir), strings.ToLower(query)) {
		return true
	}
	if !strings.HasPrefix(query, "/") {
		return false
	}
	ancestor := path.Clean(query)
	return dir == ancestor || strings.HasPrefix(dir, ancestor+"/")
}

// jumpCommandLine recognizes both spellings, including commands shown after a
// shell prompt or invoked by path. Their arguments are search history, not
// evidence that a pane is working on the query.
var jumpCommandLine = regexp.MustCompile(`(?:^|[\s/;|&()])it2\s+(?:session\s+)?jump(?:\s|$)`)

// lastMatch returns the index of the last line containing the query outside a
// jump command, and whether there was one.
func lastMatch(lines []string, query string) (int, bool) {
	query = strings.ToLower(query)
	for i := len(lines) - 1; i >= 0; i-- {
		if !jumpCommandLine.MatchString(lines[i]) && strings.Contains(strings.ToLower(lines[i]), query) {
			return i, true
		}
	}
	return 0, false
}

// trimBlankTail drops the empty lines below the last written line, so the
// distance from a match to the end measures output, not unused grid.
func trimBlankTail(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// scanLines scores a pane's text: how far above the end the last match sits.
func scanLines(lines []string, query string) (linesSince int, ok bool) {
	lines = trimBlankTail(lines)
	i, ok := lastMatch(lines, query)
	if !ok {
		return 0, false
	}
	return len(lines) - 1 - i, true
}

func runJump(cmd *cobra.Command, args []string) error {
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	all, _ := cmd.Flags().GetBool("all")
	deep, _ := cmd.Flags().GetBool("deep")
	lines, _ := cmd.Flags().GetInt32("lines")
	includeSelf, _ := cmd.Flags().GetBool("include-self")
	concurrency, _ := cmd.Flags().GetInt("concurrency")
	format, _ := cmd.Flags().GetString("format")

	text := strings.Join(args, " ")
	fromClipboard := len(args) == 0
	if fromClipboard {
		var err error
		if text, err = clipboardText(); err != nil {
			return err
		}
	}
	query := jumpQuery(text)
	if query == "" {
		if fromClipboard {
			return fmt.Errorf("nothing to jump to: the clipboard is empty, pass the text as an argument")
		}
		return fmt.Errorf("nothing to jump to: the text is empty")
	}

	ctx, cancel := cmdcore.CreateContext(cmdcore.GetTimeout(cmd))
	defer cancel()

	c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer c.Close()

	// Job info costs three API calls per pane, which is minutes across a few
	// hundred; the variable sweep below reads the same facts in one.
	sessions, err := c.ListSessionsWithOptions(ctx, client.ListSessionsOptions{})
	if err != nil {
		return fmt.Errorf("failed to list sessions: %w", err)
	}

	self := sessionid.Normalize(os.Getenv("ITERM_SESSION_ID"))
	var panes []*client.SessionInfo
	for _, s := range sessions {
		if !includeSelf && s.SessionID == self {
			continue
		}
		panes = append(panes, s)
	}
	if len(panes) == 0 {
		return fmt.Errorf("no other panes to jump to")
	}

	ids := make([]string, 0, len(panes))
	for _, s := range panes {
		ids = append(ids, s.SessionID)
	}

	// An id names one pane outright, so nothing below has to be searched: drop
	// every other pane and let the top tier settle it.
	byID := jumpSessionIDs(ids, query)
	if len(byID) > 0 {
		live := make(map[string]bool, len(byID))
		for _, id := range byID {
			live[id] = true
		}
		ids = byID
		kept := panes[:0]
		for _, s := range panes {
			if live[s.SessionID] {
				kept = append(kept, s)
			}
		}
		panes = kept
	}

	// One batched variable call per pane answers the name and place tiers.
	const (
		varBadge      = "badge"
		varTabTitle   = "tab.title"
		varTabCurrent = "tab.currentSession.id"
		varName       = "autoName"
		varPath       = "path"
		varJob        = "jobName"
	)
	vars := sessionvars.Fetch(ctx, c, ids, []string{varBadge, varTabTitle, varTabCurrent, varName, varPath, varJob}, concurrency)

	candidates := make(map[string]*jumpCandidate, len(panes))
	order := make([]string, 0, len(panes))
	for _, s := range panes {
		v := vars[s.SessionID]
		name := v[varName]
		if name == "" {
			name = s.SessionName
		}
		cand := &jumpCandidate{
			SessionID:    s.SessionID,
			WindowID:     s.WindowID,
			TabID:        s.TabID,
			WindowNumber: s.WindowNumber,
			Badge:        v[varBadge],
			TabTitle:     v[varTabTitle],
			Name:         name,
			Directory:    v[varPath],
			Process:      v[varJob],
			tabCurrent:   v[varTabCurrent] == s.SessionID,
		}
		candidates[s.SessionID] = cand
		order = append(order, s.SessionID)

		if len(byID) > 0 {
			cand.set(tierID, 0, 0, "session id "+shortID(s.SessionID))
		}
		if rank := matchName(customBadge(cand.Badge, s.SessionID), query); rank > 0 {
			cand.set(tierName, rank, 0, "badge "+quoteLabel(cand.Badge))
		}
		if rank := matchName(cand.TabTitle, query); rank > 0 {
			cand.set(tierName, rank, 0, "tab title "+quoteLabel(cand.TabTitle))
		}
		if rank := matchName(cand.Name, query); rank > 0 {
			cand.set(tierName, rank, 0, "session title "+quoteLabel(cand.Name))
		}
		if matchDirectory(cand.Directory, query) {
			cand.set(tierPlace, 0, 0, "working directory "+cand.Directory)
		}
		if matchName(cand.Process, query) > 0 {
			cand.set(tierPlace, 0, 0, "running "+cand.Process)
		}
	}

	// An id or a title beats anything on a screen, so skip the screen sweep
	// once one has matched, unless the full ranking was asked for.
	best := bestTier(candidates)
	if best < tierName || all || deep {
		sweep(ctx, c, ids, concurrency, func(id string) ([]string, error) {
			return paneLines(ctx, c, id, 0)
		}, func(id string, lines []string) {
			if since, ok := scanLines(lines, query); ok {
				candidates[id].set(tierScreen, 0, since, "on screen")
			}
		})
		best = bestTier(candidates)
	}

	// Scrollback is the expensive sweep: a few hundred panes at a few hundred
	// lines each is seconds, not milliseconds. Earn it.
	if best == tierNone || all || deep {
		if best == tierNone && !all && !deep {
			fmt.Fprintf(os.Stderr, "Nothing on screen; searching %d lines of scrollback in %d panes...\n", lines, len(ids))
		}
		sweep(ctx, c, ids, concurrency, func(id string) ([]string, error) {
			return paneLines(ctx, c, id, lines)
		}, func(id string, buffer []string) {
			if since, ok := scanLines(buffer, query); ok {
				candidates[id].set(tierBuffer, 0, since, fmt.Sprintf("in scrollback, %d lines back", since))
			}
		})
	}

	var matched []jumpCandidate
	for _, id := range order {
		if cand := candidates[id]; cand.tier != tierNone {
			cand.Tier = cand.tier.String()
			matched = append(matched, *cand)
		}
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].better(matched[j]) })

	if len(matched) == 0 {
		return fmt.Errorf("no pane matched %q", query)
	}

	result := map[string]any{"query": query, "matches": matched}
	winner := matched[0]
	switch {
	case all:
		// The ranking was what was asked for; do not move the user.
	case dryRun:
		result["session_id"] = winner.SessionID
	default:
		if err := jumpTo(ctx, c, winner); err != nil {
			return err
		}
		result["session_id"] = winner.SessionID
		result["jumped"] = true
	}

	if format == "json" {
		return formatting.PrintJSON(result)
	}

	if all {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "SESSION\tWINDOW\tTAB\tNAME\tTIER\tWHY")
		for _, m := range matched {
			fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\t%s\n", shortID(m.SessionID), m.WindowNumber, clip(m.TabTitle, 30), clip(m.Name, 40), m.Tier, m.Reason)
		}
		return w.Flush()
	}

	if dryRun {
		fmt.Println(winner.SessionID)
		return nil
	}

	fmt.Fprintf(os.Stderr, "Jumped to %s (%s): %s\n", shortID(winner.SessionID), clip(winner.Name, 60), winner.Reason)
	if n := len(matched) - 1; n > 0 {
		fmt.Fprintf(os.Stderr, "%d other pane(s) matched; --all to see them.\n", n)
	}
	return nil
}

// set records a match, keeping the strongest one a pane has: a higher tier, or
// a better title rank within the name tier.
func (c *jumpCandidate) set(tier jumpTier, nameRank, linesSince int, reason string) {
	if c.Reason != "" && (tier < c.tier || (tier == c.tier && nameRank <= c.nameRank)) {
		return
	}
	c.tier, c.nameRank, c.linesSince, c.Reason = tier, nameRank, linesSince, reason
}

func bestTier(candidates map[string]*jumpCandidate) jumpTier {
	best := tierNone
	for _, c := range candidates {
		if c.tier > best {
			best = c.tier
		}
	}
	return best
}

// sweep runs fetch across every pane concurrently and hands each result to
// score, which is called from one goroutine at a time. A pane that fails to
// answer is skipped: panes die between the listing and the query, and one dead
// pane should not fail a survey of four hundred.
func sweep(ctx context.Context, c *client.Client, ids []string, concurrency int, fetch func(string) ([]string, error), score func(string, []string)) {
	if concurrency <= 0 {
		concurrency = jumpConcurrency
	}
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		sem = make(chan struct{}, concurrency)
	)
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			lines, err := fetch(id)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			score(id, lines)
		}(id)
	}
	wg.Wait()
}

// paneLines returns a pane's text, oldest line first. With lines <= 0 it
// returns the visible screen; otherwise that many trailing lines of scrollback.
func paneLines(ctx context.Context, c *client.Client, sessionID string, lines int32) ([]string, error) {
	resp, err := c.GetBufferWithStyles(ctx, sessionID, lines, false)
	if err != nil {
		return nil, err
	}
	contents := resp.GetContents()
	out := make([]string, 0, len(contents))
	for _, line := range contents {
		out = append(out, formatting.ExpandLineText(line))
	}
	return out, nil
}

// jumpTo brings a pane to the front: its window, then its tab, then the pane.
func jumpTo(ctx context.Context, c *client.Client, cand jumpCandidate) error {
	if cand.WindowID != "" {
		if _, err := c.ActivateWindow(ctx, cand.WindowID, true); err != nil {
			return fmt.Errorf("activate window: %w", err)
		}
	}
	if cand.TabID != "" {
		if _, err := c.ActivateTab(ctx, cand.TabID, true); err != nil {
			return fmt.Errorf("activate tab: %w", err)
		}
	}
	if _, err := c.ActivateSessionWithOptions(ctx, cand.SessionID, true, true, true); err != nil {
		return fmt.Errorf("activate session: %w", err)
	}
	return nil
}

// quoteLabel renders a label for a one-line reason. Badges are written across
// several lines, and a pane with no title of its own reports a computed one
// hundreds of characters long, so labels are flattened onto one line and
// clipped before they reach the output.
func quoteLabel(s string) string {
	return "\"" + clip(strings.Join(strings.Fields(s), " "), 60) + "\""
}

// clip shortens s to n runes, marking what it dropped. It counts runes, not
// bytes: pane titles are full of emoji.
func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n-1])) + "\u2026"
}
