# Plan: agent observation API for afford

Spec: `docs/specs/agent-observation-api.md`.

## Tranche 1 — artifact/event reader

Files:
- `internal/observe/runfiles.go`
- `internal/observe/runfiles_test.go`

APIs:
- `type RunStore struct { Out string }`
- `func (s RunStore) Resolve(id string) (runDir string, err error)` checks the
  id regex and tries `out/runs/id`, then `out/mcp/runs/id`.
- `type EventPage struct { Data []byte; Next int64; Truncated bool; Complete bool }`
- `func ReadEvents(dir string, since int64, limit int) (EventPage, error)`
  - clamp since to file size
  - advance through a partial line
  - read at most `limit` complete lines
  - Next is the byte offset after the last returned newline
- `func RunSummary(dir string) (model.Summary, error)`
- `func RunPayload(dir string, findingLimit int) (report.Payload, int, error)`
- `func RunFinished(dir string) bool` (`summary.json` exists)
- `func SafeScreenshot(runDir, raw string) (path string, err error)`

Algorithm for `ReadEvents`: open, stat, `io.NewSectionReader`, bufio.Reader,
accumulate lines until limit; if the final line lacks `\n`, exclude it and stop;
set Next to start plus bytes consumed. Do not return a partial JSON line.

Tests: exact offsets, second-page continuation, partial final line excluded,
mid-line `since` advanced, invalid run id refused.

Definition of done: `go test ./internal/observe` passes.

## Tranche 2 — HTTP handler and tokens

Files:
- `internal/observe/server.go`
- `internal/observe/guide.go`
- `internal/observe/server_test.go`

APIs:
- `type Config { Out, Token, Version string; Now func() time.Time }`
- `func NewHandler(cfg Config) http.Handler`
- routes:
  - `GET /`
  - `GET /{token}/`
  - `GET /{token}/status`
  - `GET /{token}/runs`
  - `GET /{token}/runs/{id}`
  - `GET /{token}/runs/{id}/summary`
  - `GET /{token}/runs/{id}/events`
  - `GET /{token}/runs/{id}/wait`
  - `GET /{token}/runs/{id}/screenshot`
  - `GET /{token}/activity`
- token check with 10 failures/10 min -> 429.
- activity ring capped at 200 entries, token redacted.
- wait loop: 250 ms ticker; pattern compiled once; read events from `since`;
  returns `[matched: <line>]` / `[events]` / `[finished]` / `[timeout ...]`.

Tests use `httptest` and a temp run with `run.jsonl`, `summary.json`,
`report.json`, and a PNG. Cover guide, status, runs, summary, events offsets,
wait append/match/finish/timeout, bad token, bad run id, traversal, non-PNG,
activity redaction.

Definition of done: `go test ./internal/observe` and `go test ./...` pass.

## Tranche 3 — CLI `afford serve`

Files:
- `cmd/afford/serve.go`
- `cmd/afford/main.go` (dispatch/usage)
- `cmd/afford/serve_test.go`

Behavior:
- flags `--out`, `--listen`, `--token`, `--allow-remote`, `--quiet`
- generate an 8-character token when empty
- refuse non-loopback listen without `--allow-remote` (exit 2)
- print:
  `afford serve: <base>/<token>/`
  plus a warning for non-loopback
- `http.Server` with `ReadHeaderTimeout`, signal-aware `Shutdown`
- tests use `httptest` for the handler; CLI helper tests token generation and
  loopback validation without binding.

Definition of done: `afford serve --listen 127.0.0.1:0` starts and prints a URL.

## Tranche 4 — agent card

Files:
- `internal/report/agent.go`
- `internal/report/agent_test.go`
- `internal/report/report.go` (call from `Write`)

Behavior:
- `writeAgentCard(baseDir, summary)` writes `agent.md` idempotently.
- Contents: run id, base URL, read-only notice, `afford serve --out <out>`,
  `afford mcp --config`, `report.json`, `summary.json`, findings counts.

Definition of done: a run writes `agent.md`, and the report test asserts it.

## Tranche 5 — docs and gate

Files:
- `README.md`, `docs/ci.md`, `docs/user-guide.md`, `docs/architecture.md`
- `ci.toml` mcp-smoke description/proof if needed
- `scripts/mcp_smoke.sh` (serve smoke optional; use Go tests)

Definition of done:
- docs describe `afford serve`, the read-only scope, offsets, wait, agent card,
  and the loopback/`--allow-remote` boundary.
- `make test`, `llocal-ci --tier default --trust`, `make canary` pass.

## Plan reviews

### Review 1 — correctness and coverage

- `ReadEvents` originally returned a partial line; fixed to exclude it.
- `wait` originally compared file size only; fixed to require a complete line and
  to check `summary.json` for `[finished]`.
- Screenshot path handling now resolves symlinks and checks the relative path.
- Added a lockout test and an activity-token-redaction test.
- Added `resolve` support for `mcp/runs` because MCP crawls already use it.

### Review 2 — optimality and robustness

- Chose `io.SectionReader` + `bufio.Reader` over reading the whole file; events
  are streamed and bounded by `limit`.
- Wait polls at 250 ms, not a busy loop; timeout capped at 10 minutes.
- Token is checked before path resolution so a wrong token never reveals run
  existence.
- Activity recording happens after a successful token check only.
- `serve` stays read-only; no `POST` route, so there is no mutation path to
  secure.
- Agent card is generated by `report.Write`, which already runs after every
  successful or partial report write.

## Rollback

Revert `cmd/afford/serve.go`, `internal/observe`, the agent-card call, and the
docs. No existing artifact schema changes except an extra `agent.md` file.
