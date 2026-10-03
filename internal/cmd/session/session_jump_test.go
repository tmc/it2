package session

import (
	"sort"
	"strings"
	"testing"
)

func TestJumpQuery(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "it2", "it2"},
		{"trims", "  it2 \n", "it2"},
		{"first non-empty line", "\n\n  make test\nsecond\n", "make test"},
		{"empty", "  \n\t\n", ""},
	}
	for _, tt := range tests {
		if got := jumpQuery(tt.in); got != tt.want {
			t.Errorf("%s: jumpQuery(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
}

func TestMatchName(t *testing.T) {
	tests := []struct {
		name  string
		title string
		query string
		want  int
	}{
		{"exact", "it2", "it2", 3},
		{"exact ignores case", "IT2", "it2", 3},
		{"exact ignores surrounding space", " it2 ", "it2", 3},
		{"prefix", "it2 + cc", "it2", 2},
		{"substring", "build it2 now", "it2", 1},
		{"no match", "md2html", "it2", 0},
		{"badge line is exact", "CB4852D4\nhardware-drift", "hardware-drift", 3},
		{"badge line is a prefix", "CB4852D4\nhardware-drift gate", "hardware", 2},
		{"either badge line can be exact", "CB4852D4\nhardware-drift", "cb4852d4", 3},
		{"whole badge matches too", "CB4852D4\nhardware-drift", "CB4852D4\nhardware-drift", 3},
		{"empty title", "", "it2", 0},
		{"empty query", "it2", "", 0},
		{"jump command title", "it2 jump boom", "boom", 0},
		{"session jump command title", "/usr/local/bin/it2 session jump boom", "boom", 0},
		{"badge keeps other lines", "it2 jump boom\nboom", "boom", 3},
	}
	for _, tt := range tests {
		if got := matchName(tt.title, tt.query); got != tt.want {
			t.Errorf("%s: matchName(%q, %q) = %d, want %d", tt.name, tt.title, tt.query, got, tt.want)
		}
	}
}

func TestMatchDirectory(t *testing.T) {
	const repo = "/src/github.com/tmc/it2"
	tests := []struct {
		name  string
		dir   string
		query string
		want  bool
	}{
		{"substring", repo, "github.com/tmc/it2", true},
		{"basename", repo, "it2", true},
		{"exact", repo, repo, true},
		{"pane below the query", repo + "/internal/cmd", repo, true},
		{"query below the pane", repo, repo + "/internal", false},
		{"a longer name still matches as a substring", repo + "2", repo, true},
		{"unrelated path", "/tmp/other", "/tmp/x", false},
		{"root is no signal", "/", "/", false},
		{"unset", "", "it2", false},
	}
	for _, tt := range tests {
		if got := matchDirectory(tt.dir, tt.query); got != tt.want {
			t.Errorf("%s: matchDirectory(%q, %q) = %v, want %v", tt.name, tt.dir, tt.query, got, tt.want)
		}
	}
}

func TestScanLines(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		query string
		want  int
		ok    bool
	}{
		{"last line", []string{"a", "boom"}, "boom", 0, true},
		{"one line back", []string{"boom", "a"}, "boom", 1, true},
		{"blank tail does not age a match", []string{"boom", "", "  "}, "boom", 0, true},
		{"latest of several wins", []string{"boom", "x", "boom", "y"}, "boom", 1, true},
		{"case insensitive", []string{"BOOM"}, "boom", 0, true},
		{"no match", []string{"a", "b"}, "boom", 0, false},
		{"empty pane", nil, "boom", 0, false},
		{"jump command", []string{`$ it2 jump boom`}, "boom", 0, false},
		{"session jump command", []string{`$ it2 session jump boom`}, "boom", 0, false},
		{"command path", []string{`user@host % /usr/local/bin/it2 jump "boom" --all`}, "boom", 0, false},
		{"command tabs", []string{"$ it2\tjump\tboom"}, "boom", 0, false},
		{"real output before command", []string{"boom", "$ it2 jump boom"}, "boom", 1, true},
		{"real output after command", []string{"$ it2 jump boom", "boom"}, "boom", 0, true},
		{"different command", []string{"$ it2 session send-text boom"}, "boom", 0, true},
		{"similar command name", []string{"$ myit2 jump boom"}, "boom", 0, true},
		{"similar subcommand", []string{"$ it2 jumping boom"}, "boom", 0, true},
	}
	for _, tt := range tests {
		got, ok := scanLines(tt.lines, tt.query)
		if got != tt.want || ok != tt.ok {
			t.Errorf("%s: scanLines(%q, %q) = %d, %v; want %d, %v", tt.name, tt.lines, tt.query, got, ok, tt.want, tt.ok)
		}
	}
}

func TestJumpCandidateOrder(t *testing.T) {
	// Deliberately out of order; sorting must produce the documented ranking.
	candidates := []jumpCandidate{
		{SessionID: "buffer", tier: tierBuffer},
		{SessionID: "screen-old", tier: tierScreen, linesSince: 40},
		{SessionID: "name-substring", tier: tierName, nameRank: 1},
		{SessionID: "place", tier: tierPlace},
		{SessionID: "screen-new", tier: tierScreen, linesSince: 2},
		{SessionID: "name-exact", tier: tierName, nameRank: 3},
		{SessionID: "name-prefix", tier: tierName, nameRank: 2},
	}
	want := []string{"name-exact", "name-prefix", "name-substring", "screen-new", "screen-old", "place", "buffer"}

	sort.Slice(candidates, func(i, j int) bool { return candidates[i].better(candidates[j]) })
	for i, w := range want {
		if candidates[i].SessionID != w {
			t.Errorf("position %d = %s, want %s", i, candidates[i].SessionID, w)
		}
	}
}

func TestJumpCandidateOrderPrefersTabsCurrentPane(t *testing.T) {
	candidates := []jumpCandidate{
		{SessionID: "hidden", tier: tierName, nameRank: 3},
		{SessionID: "showing", tier: tierName, nameRank: 3, tabCurrent: true},
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].better(candidates[j]) })
	if candidates[0].SessionID != "showing" {
		t.Errorf("first = %s, want showing", candidates[0].SessionID)
	}
}

func TestJumpCandidateSetKeepsStrongest(t *testing.T) {
	var c jumpCandidate
	c.set(tierBuffer, 0, 3, "in scrollback")
	c.set(tierName, 1, 0, "tab title")
	c.set(tierPlace, 0, 0, "working directory")
	if c.tier != tierName || c.Reason != "tab title" {
		t.Errorf("tier = %v, reason = %q; want name, \"tab title\"", c.tier, c.Reason)
	}
	c.set(tierName, 3, 0, "session title")
	if c.nameRank != 3 || c.Reason != "session title" {
		t.Errorf("nameRank = %d, reason = %q; want 3, \"session title\"", c.nameRank, c.Reason)
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"it2", 10, "it2"},
		{"  it2  ", 10, "it2"},
		{"abcdefghij", 5, "abcd…"},
		{"✳ Claude Code", 4, "✳ C…"},
	}
	for _, tt := range tests {
		if got := clip(tt.in, tt.n); got != tt.want {
			t.Errorf("clip(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
		}
	}
}

func TestJumpSessionIDs(t *testing.T) {
	ids := []string{
		"D3041B2E-1111-2222-3333-444444444444",
		"D3049999-5555-6666-7777-888888888888",
		"AD29C291-17CE-486B-86F2-A20ACA2872E4",
	}
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{"full id", ids[2], []string{ids[2]}},
		{"prefix", "D3041", []string{ids[0]}},
		{"prefix ignores case", "ad29c291", []string{ids[2]}},
		{"ambiguous prefix returns both", "D304", []string{ids[0], ids[1]}},
		{"environment form", "w6t12p3:AD29C291-17CE-486B-86F2-A20ACA2872E4", []string{ids[2]}},
		{"too short to be an id", "D30", nil},
		{"a word is not an id", "it2", nil},
		{"a hex-looking word that names nothing", "beef", nil},
		{"empty", "", nil},
		{"quoted", `"AD29C291"`, []string{ids[2]}},
		{"punctuated", "AD29C291:", []string{ids[2]}},
		{"parenthesized", "(ad29c291),", []string{ids[2]}},
		{"a word in front of it", "session AD29C291", []string{ids[2]}},
		{"hex on both sides of debris is not an id", "AD29/C291", nil},
		{"inside a sentence the floor is six", "pane D304 is stuck", nil},
		{"six is enough inside a sentence", "pane D3041B is stuck", []string{ids[0]}},
		{"prose that names nothing", "the deadbeef cafe is closed", nil},
		{"one id reported once", "AD29C291 AD29C291-17CE", []string{ids[2]}},
	}
	for _, tt := range tests {
		got := jumpSessionIDs(ids, tt.query)
		if len(got) != len(tt.want) {
			t.Errorf("%s: jumpSessionIDs(%q) = %v, want %v", tt.name, tt.query, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("%s: jumpSessionIDs(%q) = %v, want %v", tt.name, tt.query, got, tt.want)
				break
			}
		}
	}
}

func TestJumpCandidateOrderIDWinsOutright(t *testing.T) {
	candidates := []jumpCandidate{
		{SessionID: "name", tier: tierName, nameRank: 3},
		{SessionID: "id", tier: tierID},
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].better(candidates[j]) })
	if candidates[0].SessionID != "id" {
		t.Errorf("first = %s, want id", candidates[0].SessionID)
	}
}

func TestQuoteLabel(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "it2", `"it2"`},
		{"badge lines are flattened", "CB4852D4\nhardware-drift", `"CB4852D4 hardware-drift"`},
		{"long titles are clipped", strings.Repeat("x", 80), `"` + strings.Repeat("x", 59) + "\u2026" + `"`},
	}
	for _, tt := range tests {
		if got := quoteLabel(tt.in); got != tt.want {
			t.Errorf("%s: quoteLabel(...) = %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestCustomBadge(t *testing.T) {
	const id = "CB4852D4-1111-2222-3333-444444444444"
	tests := []struct {
		name  string
		badge string
		want  string
	}{
		{"a chosen label", "hardware-drift", "hardware-drift"},
		{"the convention: id then label", "CB4852D4\nhardware-drift", "CB4852D4\nhardware-drift"},
		{"the stock profile badge is not a label", id, ""},
		{"nor its short form", "cb4852d4", ""},
		{"unbadged", "", ""},
	}
	for _, tt := range tests {
		if got := customBadge(tt.badge, id); got != tt.want {
			t.Errorf("%s: customBadge(%q, id) = %q, want %q", tt.name, tt.badge, got, tt.want)
		}
	}
}
