package client

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// ProtocolVersion is the iTerm2 API protocol version, as reported by the
// X-iTerm2-Protocol-Version header in the WebSocket handshake response.
//
// The zero value means the version is unknown: iTerm2 has sent the header
// since 3.3.12, so an unknown version implies a server older than that, or
// one that closed the handshake before we read it.
type ProtocolVersion struct {
	Major int
	Minor int
}

// parseProtocolVersion parses a "major.minor" header value such as "1.18".
// It returns the zero value if h is missing or malformed.
func parseProtocolVersion(h http.Header) ProtocolVersion {
	value := h.Get("X-iTerm2-Protocol-Version")
	major, minor, ok := strings.Cut(value, ".")
	if !ok {
		return ProtocolVersion{}
	}
	maj, err := strconv.Atoi(major)
	if err != nil {
		return ProtocolVersion{}
	}
	min, err := strconv.Atoi(minor)
	if err != nil {
		return ProtocolVersion{}
	}
	return ProtocolVersion{Major: maj, Minor: min}
}

// Known reports whether the version was learned from the server.
func (v ProtocolVersion) Known() bool {
	return v != ProtocolVersion{}
}

// AtLeast reports whether v is w or newer. An unknown version is never
// at least anything: callers must decide what to do without the answer.
func (v ProtocolVersion) AtLeast(w ProtocolVersion) bool {
	if !v.Known() {
		return false
	}
	if v.Major != w.Major {
		return v.Major > w.Major
	}
	return v.Minor >= w.Minor
}

func (v ProtocolVersion) String() string {
	if !v.Known() {
		return "unknown"
	}
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// A Feature is a protocol capability that iTerm2 gained in a known release.
// Requests using one against an older iTerm2 are silently ignored rather than
// rejected, so it2 checks before sending instead of after.
type Feature struct {
	name  string
	since ProtocolVersion
}

// Features it2 uses conditionally, with the protocol version that introduced
// each. See the X-iTerm2-Protocol-Version history in iTermWebSocketConnection.m.
var (
	// Session Notes use the existing property messages, starting in 1.20.
	featureSessionNote = Feature{"session notes", ProtocolVersion{1, 20}}

	// FeatureExcludedSubranges is GetPromptResponse.excluded_subranges.
	FeatureExcludedSubranges = Feature{"prompt excluded subranges", ProtocolVersion{1, 15}}

	// FeatureBackgroundTab is CreateTabRequest.select_tab.
	//
	// It shipped mid-1.16 without a protocol bump, so some 1.16 servers honor
	// it and others ignore it. 1.16 is the floor that can possibly work; 1.17
	// is the floor that is guaranteed to.
	FeatureBackgroundTab = Feature{"background tab creation", ProtocolVersion{1, 16}}

	// FeatureScreenshot is ScreenshotRequest.
	FeatureScreenshot = Feature{"session screenshot", ProtocolVersion{1, 17}}

	// FeatureActiveSession is ListSessionsResponse selected_tab_id and
	// active_session_id.
	FeatureActiveSession = Feature{"selected tab and active session", ProtocolVersion{1, 18}}
)

// ProtocolVersion returns the version reported by the connected iTerm2,
// or the zero value if it is not known.
func (c *Client) ProtocolVersion() ProtocolVersion {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.protocolVersion
}

// Supports reports whether the connected iTerm2 is new enough for f.
func (c *Client) Supports(f Feature) bool {
	return c.ProtocolVersion().AtLeast(f.since)
}

// RequireFeature returns an error describing what to upgrade if the connected
// iTerm2 is too old for f, and nil otherwise.
func (c *Client) RequireFeature(f Feature) error {
	if c.Supports(f) {
		return nil
	}
	have := c.ProtocolVersion()
	if !have.Known() {
		return fmt.Errorf("%s needs iTerm2 API protocol %s or later; the connected iTerm2 does not report a version, so it predates 3.3.12", f.name, f.since)
	}
	return fmt.Errorf("%s needs iTerm2 API protocol %s or later; the connected iTerm2 reports %s", f.name, f.since, have)
}

// noteHandshake records what the WebSocket handshake response told us about
// the server. resp is nil for transports that do not expose it.
func (c *Client) noteHandshake(resp *http.Response) {
	if resp == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.protocolVersion = parseProtocolVersion(resp.Header)
}
