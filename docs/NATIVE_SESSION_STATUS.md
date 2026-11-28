# Native session status and Clippings

These commands use iTerm2's native built-ins over the authenticated API. The
running app must support the function and every option passed to it. The Go CLI
can be kept on PATH alongside iTerm2's bundled CLI.

```sh
it2 set-status --session="$TERM_SESSION_ID" --status=working --detail="Running tests"
it2 session set-status --session="$TERM_SESSION_ID" --status=error --detail="Tests failed"
it2 session get-status --session="$TERM_SESSION_ID"
it2 session get-background-tasks --session="$TERM_SESSION_ID"
it2 session add-clipping --session="$TERM_SESSION_ID" "Code Review Comment" "Title" "Detail"
it2 session archive-clippings --session="$TERM_SESSION_ID"
```

`set-status` and `session set-status` accept the same options. Omitted status,
color, and detail options leave those fields unchanged; explicit empty strings
clear them. Use `--detail=-text` for a value beginning with a dash, or `--` before
positional clipping text beginning with a dash. Session targets accept UUIDs,
`wNtNpN:UUID`, unique prefixes of at least four characters, and explicit `active`.
These commands reject `all`. With no target, they use `ITERM_SESSION_ID`, then
`TERM_SESSION_ID`; missing identity is an error.

On newer apps, `--background-tasks-delta=-1` adjusts the task count atomically.
It cannot be combined with `--background-tasks`. `--turn-open true|false` records
whether a turn is open; `--if-turn-open true|false` and `--if-background-tasks N`
apply preconditions on the server. A turn flag never set matches neither boolean.
`--expires-on=progress-end` expires a status when the operation reported through
OSC 9;4 ends. Optional `--then-status`, `--then-detail`, `--then-dot-color`, and
`--then-text-color` provide its replacement fields.

`get-status` prints the raw status object as JSON. `set-status --json` (or
`--format=json`) prints the status returned by the update, including the
background count and turn flag. A failed precondition returns the unchanged
status. The CLI does not infer whether the update applied from that result.
If an older setter returns no status, JSON mode reports that the update may
have applied but its result is unknown; it does not retry. Raw `done` and `error`
remain distinct. Neither `idle` nor a task count alone proves successful work
or safe input delivery.

For a local tmux control-mode pane, status commands accept:

```sh
it2 set-status --tmux="$TMUX" --tmux-pane="$TMUX_PANE" --status=working
```

The server resolves the socket path, server PID, and pane number. An explicit
`--session` takes precedence, but malformed tmux options still fail. No matching
pane is an error; `--quiet-if-unresolved` suppresses only an empty lookup result.
Transport and API failures remain errors. There is no gateway or focused-session
fallback. Inside tmux, commands without tmux options need an explicit session
rather than using inherited terminal IDs.

SSH integration's `IT2_SOCK` transport and connection-origin addressing require
[iTerm2's bundled native CLI](https://iterm2.com/claude-code-integration.html).
These status and Clippings commands reject `IT2_SOCK` and remote tmux addressing
rather than assigning a remote socket address to a local connection.

Clippings are stored and archived by iTerm2. The server routes a code-review
Workgroup peer's calls to its leader; there is no separate Go clipping store.
See [Clippings](https://iterm2.com/documentation-clippings.html) and
[Workgroups](https://iterm2.com/documentation-workgroups.html).

The original contract baseline was iTerm2 commit
`f5147e4aa9e17c015d7cd6d26022e962a8c6c486`. On 2026-10-17, the relevant source
contracts were unchanged in the current local upstream checkout at
`1d6910c542eba5ce3ab159e1ac86065f5d32d7b1`. This checks local source consistency;
it does not establish that the checkout is the latest remote revision.

The installed app bundle still reports iTerm2 3.7.4 and native CLI 1.0.0.
The live results below are from 2026-10-10, when the connected app reported API
protocol 1.18. Those mutations used a disposable session that was then closed.
No live API calls were repeated during the 2026-10-17 reconciliation.

| Capability | Local implementation | Native validation |
| --- | --- | --- |
| Basic status, colors, detail, task assignment | Native session-context setter; omitted and cleared fields preserved | Accepted on 3.7.4 in the earlier disposable-session check |
| Background task count | Native session-context read | Earlier live count matched assignment |
| Raw status JSON | App-context read; raw done/error retained | Earlier app rejected get-status; newer live gate open |
| Delta, turn flag, conditional updates | Passed in one server mutation; no read-modify-write or reduced-signature retry | Earlier combined signature rejected; native atomic/concurrent behavior unqualified |
| Progress-end expiration and fallback | Passed to the server with explicit field presence | Host contract tests; native expiration unqualified |
| Add/archive Clippings | Native session-context calls and positional arguments | Earlier app accepted both; UI and Workgroup leader routing unqualified |
| Local control-mode tmux target | Server lookup with local origin; no gateway/focus fallback | Host contract tests; native pane lookup unqualified |
| SSH connection-origin targeting | Rejected with an actionable error | Deferred; requires bundled native transport |
| Session Notes | Partial JSON property updates; minimum protocol 1.20 checked before send | Earlier 1.18 connection rejected locally; newer native notes unqualified |
| Hidden-peer inventory, native status watchers, OSC 7501 emitter | Deferred | No new enumeration, readiness, or delivery claims |

Full host tests, focused race tests, build, vet, and `make check-docs` passed in
the reconciliation. These checks do not qualify the newer native APIs. The
combined lint runner still crashes in SA4023. Standalone Staticcheck 2026.2.1
completed with the same 43 findings on this change set and on the untouched
Go baseline `32e17fd7729f6e1d12bd8cbb1d21bf36bd8d9a2f`; no rules were disabled.

Session Notes use the existing property commands on API protocol 1.20 or later:

```sh
it2 session get-property "$ITERM_SESSION_ID" session_note --json
it2 session set-property "$ITERM_SESSION_ID" session_note '{"text":"Review pending","visible":true}'
it2 session set-property "$ITERM_SESSION_ID" session_note '{"text":""}'
```

Updates pass a partial object to the server; omitted fields retain their values.
The Go client rejects unknown or older protocol versions before sending a note
request. Live note behavior on a newer app remains unqualified.
