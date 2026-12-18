# Plan: shoulder lessons for afford

Spec: `docs/specs/shoulder-lessons.md`.
Status: final, reviewed twice, APIs validated against the tree.

## Decisions

- The existing CI-plan work and the first observation-server tranche are
  committed first as a baseline so later tranches have clean diffs.
- This execution completes Phases 1 and 2 of the spec.
- Phase 3 (live browser attach) and Phase 4 (write API) are deliberately not
  executed here; the spec requires a separate safety pass for them. Their APIs
  are validated but not built.
- `afford serve` remains read-only. No write token is added.

## Tranche 0 — baseline commit

Commit the existing CI-pipeline implementation and the first observation
server. This is a reconciliation commit, not a new feature.

Files: all current modified/untracked files except `/tmp` fixtures.

DoD: `git status` is clean after the commit; `go test ./...` passes.

## Tranche 1 — observation hardening

Files:
- `internal/observe/runfiles.go`
- `internal/observe/runfiles_test.go`
- `internal/observe/server.go`
- `internal/observe/server_test.go`
- `internal/observe/guide.go`

APIs and algorithms:

1. `ReadEvents(runDir string, since int64, limit int) (EventPage, error)`
   - add `Truncated bool` to `EventPage`.
   - `Truncated` is true when `since < fileStartOffset` after clamping; file start
     is always 0 today, so also true when the caller passes an offset before the
     oldest retained data if a ring buffer is introduced.
   - response header `X-Truncated: 1`.

2. `wait` supports `idle=SECONDS`:
   - if `idle > 0`, return `[idle <duration>]` when no complete new line has
     appeared for that long, after at least one line or a finished run.
   - capped by the wait timeout.

3. `runs` fallback:
   - if `history.jsonl` is missing or empty, scan `out/runs` and `out/mcp/runs`
     for `summary.json`, build entries via `history.Build` from the stored
     `summary.json` and any pages in `report.json`.
   - newest first.

4. Tests (handler-level, `httptest`):
   - root has no token; token guide has endpoints.
   - bad token 403; 10 failures -> 429.
   - status, runs fallback, run payload, summary.
   - events first page/second page/partial line/mid-line/truncation header.
   - wait `[events]`, `[matched]`, `[finished]`, `[timeout]`, `[idle]`.
   - activity redacts token.
   - screenshot traversal, outside run, non-PNG.

DoD: `go test ./internal/observe` passes; race test passes.

## Tranche 2 — Unix socket transport

Files:
- `cmd/afford/serve.go`
- `cmd/afford/serve_test.go`
- `internal/observe/server_test.go` (no change expected)

Behavior:
- add `--socket PATH` alongside `--listen`; mutually exclusive.
- Unix socket file mode `0600`; remove stale socket before bind; remove on exit.
- default remains loopback TCP.
- `--socket` is the safest local transport and does not require
  `--allow-remote`.
- startup banner prints `http://unix` plus the socket path, plus the tokenized
  guide path.

Tests:
- `newServeToken` length/charset.
- `loopbackListen` accepts localhost/127/::1, rejects empty/0.0.0.0/LAN.
- `socket` flag validation: cannot combine `--socket` and `--listen`.
- Unix-socket integration: `net.Listen("unix")` + `httptest`-style handler via
  `http.Client` with a Unix dialer; GET guide and reject bad token.

DoD: `afford serve --socket /tmp/afford.sock` serves a guide and cleans up.

## Tranche 3 — docs, agent card, gate

Files:
- `README.md`
- `docs/ci.md`
- `docs/user-guide.md`
- `docs/architecture.md`
- `docs/mcp.md`
- `docs/specs/shoulder-lessons.md` status table
- `internal/report/agent_test.go`

Content:
- `afford serve` usage, read-only scope, token, offsets, wait, Unix socket.
- `agent.md` artifact in every run.
- Security: loopback default, `--allow-remote`, lockout, no mutation route.
- Architecture: observation server component, event offsets, activity.
- Status table flips Phase 1/2 to implemented; Phase 3/4 stay spec-only.

Tests:
- agent card contains run id, read-only, `afford serve`, no token.
- docs links are not required to be machine-tested; manual review.

DoD: `llocal-ci --tier default --trust` and `make canary` pass.

## Deferred tranche 4 — live Chrome CDP attach

Not executed. Design constraints already validated:
- `playwright.BrowserType.ConnectOverCDP(endpointURL)` exists in
  `playwright-go v0.6401.0` (`browser_type.go:288`).
- Needs `internal/browser` host mode that attaches instead of launches.
- Must be read-only by default; mutation stays with existing grants.
- Must track agent-opened tabs and close only those.
- Must refuse `file:`, `chrome:`, `devtools:` URLs.
- Needs its own spec review and safety tests before implementation.

## Reuse map

- `internal/observe` reuses `report.Payload`, `model.Summary`, `history.Entry`,
  `history.Build`.
- `afford serve` reuses the existing binary/version and `net/http`.
- `agent.md` reuses `report.Write`.
- No new dependencies.

## Rollback

Revert the tranche commit(s). `agent.md` is additive; observation server is a
new package and subcommand; no run artifact schema is changed.

## Verification matrix

| Requirement | Test/command |
|---|---|
| root no token | `TestRootHasNoToken` |
| token guide | `TestGuideRequiresToken` |
| lockout | `TestWrongTokenLockout` |
| offsets/partial | `TestReadEventsOffsetsAndPartialLines` |
| wait reasons | `TestWaitEventsMatchFinishedTimeoutIdle` |
| traversal | `TestSafeScreenshotRejectsTraversalAndNonPNG` |
| runs fallback | `TestRunsFallbackFromArtifacts` |
| Unix socket | `TestServeUnixSocket` |
| agent card | `TestAgentCard` |
| full gates | `go test ./...`, `go test -race ./internal/run`, `llocal-ci --tier default --trust`, `make canary` |

## Plan reviews

### Review 1 — correctness and coverage

Changes:
- Added `Truncated` to the event page; the spec requires gap disclosure.
- Added `--socket` without `--listen` ambiguity: mutually exclusive, default TCP.
- Added activity redaction test; otherwise the token could leak through a
  request path.
- Added runs fallback from artifact directories; `history.jsonl` is not always
  present for old or copied runs.
- Kept write API out; a write capability without a job model would be a false
  promise.

### Review 2 — robustness, security, optimality

Changes:
- Unix socket mode 0600 and stale-socket removal; a leftover socket is a
  common local failure.
- Lockout checked before path parsing, so wrong tokens cannot probe for run
  existence.
- Wait uses one read per tick; no full-file scans.
- `idle` is bounded by the outer timeout, not independent.
- The deferral of CDP attach is explicit and tied to a separate safety spec,
  not silently dropped.
- Added rollback and a requirement-to-test matrix so completion is auditable.
