# Spec: agent observation API for afford

Status: final, reviewed twice.
Owner: afford.
Source: lessons from boldsoftware/shoulder.

## 1. Goal

Give an agent a small, self-describing, read-only HTTP surface over a completed
or running afford run, so it can watch progress and read evidence with curl
instead of parsing a TUI, holding an MCP session, or sleeping in a poll loop.

The surface must preserve afford's existing safety posture: no mutation, no
arbitrary file reads, no tokens in reports or logs, and an explicit decision
before a network listener leaves loopback.

## 2. Non-goals

- Starting, cancelling, or mutating runs over HTTP. `afford mcp` already owns the
  mutating tool surface; the observation server is read-only by design.
- Sharing a user's live terminal or browser. Afford audits a browser it owns.
- Replacing `afford mcp`; this is a second read-only entry point over the same
  artifacts.
- A database. The append-only run directory is the source of truth.
- Multi-user authentication or accounts. A short capability token is the whole
  access model, matching the small trusted network the server is meant for.

## 3. Functional requirements

### FR1 — `afford serve`

`afford serve` starts an HTTP server over `[run] out` (default `.afford`).

Flags:
- `--out DIR` artifact root.
- `--listen ADDR` default `127.0.0.1:0`.
- `--token CODE` optional; generated when empty.
- `--allow-remote` explicit permission to bind a non-loopback address.
- `--quiet` suppress the startup banner.

Startup prints one paste-ready line containing the base URL and tokenized guide
URL. The token must never be printed in a per-request log or written into a run
artifact.

### FR2 — Self-describing root

`GET /` returns plain text explaining that the URL must contain a token and
pointing at the printed guide URL. It does not disclose a token or run data.

`GET /<token>/` returns a Markdown guide listing every endpoint, the read-only
scope, offset semantics, wait semantics, and safety boundaries.

### FR3 — Read-only resources

With a valid token:

- `GET /<token>/status` -> JSON server status and run count.
- `GET /<token>/runs` -> JSON run list, newest first, `limit` query.
- `GET /<token>/runs/<id>` -> JSON `{summary, findings, omitted}` for one run.
- `GET /<token>/runs/<id>/summary` -> `summary.json` bytes.
- `GET /<token>/runs/<id>/events?since=N&limit=M` -> complete `run.jsonl` lines
  from byte offset N, at most M lines, with `X-Offset` set to the next offset.
- `GET /<token>/runs/<id>/wait?since=N&timeout=SECONDS&pattern=REGEX` -> holds
  until new events match the pattern, new events exist, the run is finished, or
  the timeout expires; returns a reason line, the events after N, and a final
  offset line.
- `GET /<token>/runs/<id>/screenshot?path=...` -> PNG only, inside the run
  directory.
- `GET /<token>/activity?limit=N` -> recent reads as JSON, newest last.

### FR4 — Offsets

An offset is a byte position in `run.jsonl`. The server never returns an offset
inside a partially written line. A client that passes an offset inside a line is
advanced to the next newline. `X-Offset` is always the offset to pass next.

### FR5 — Wait reasons

Wait returns exactly one of:
- `[matched: <line>]`
- `[events]`
- `[finished]`
- `[timeout after <duration>]`
- an empty body if the client disconnected.

### FR6 — Run identity

Run ids are restricted to `^[0-9A-Za-z_-]+$`. A run is found under
`<out>/runs/<id>` or `<out>/mcp/runs/<id>`. Screenshot paths must resolve inside
the selected run directory after symlink resolution.

### FR7 — Agent card

Every run writes `agent.md` beside `report.json`. It contains:
- run id and base URL
- the read-only observation commands (`afford serve`)
- the MCP alternative
- explicit statement that the file/API is read-only
- the report and summary paths

## 4. Security requirements

- Default bind is loopback; a non-loopback bind requires `--allow-remote`.
- A non-loopback bind prints a warning in the startup banner.
- Token mismatch returns 403 without disclosing whether a path or token failed.
- More than 10 wrong tokens in 10 minutes locks the server's token check for 10
  minutes and returns 429.
- Activity entries never contain the token.
- Screenshot serving rejects traversal and non-PNG files.
- No endpoint mutates a run, starts a browser, or reads outside `out`.

## 5. Non-functional requirements

- stdlib only; no new dependency.
- One binary; no daemon, database, or background service.
- Handler is testable with `httptest`.
- Long-poll wakes at 250 ms intervals; timeout is capped at 10 minutes.
- The server remains useful on a completed run and while a run is still writing.

## 6. Acceptance criteria

1. `afford serve --out <tmp>` prints a tokenized URL and serves the guide.
2. `GET /<token>/events?since=0` returns complete lines and `X-Offset`.
3. A second request from that offset returns only new lines.
4. `wait` returns `[events]` for appended lines, `[matched: ...]` for a matching
   line, `[finished]` when `summary.json` exists, and `[timeout ...]` otherwise.
5. Unknown token returns 403; traversal returns 400/404; non-PNG returns 400.
6. A run writes `agent.md`.
7. Unit/handler tests cover all of the above.
8. `llocal-ci --tier default --trust` and `make canary` stay green.

## 7. Spec reviews

### Review 1 — completeness and correctness

Changes:
- Added byte-offset semantics and the mid-line rule; the first draft said
  "event index", which would force clients to rescan and would not survive
  partial writes.
- Added `[finished]` detection from `summary.json`; without it a wait could run
  to timeout after the run had already completed.
- Added run lookup under both `runs/` and `mcp/runs/`; MCP crawls already write
  the latter.
- Added explicit no-mutation non-goal; otherwise the "read-write token" idea
  from shoulder would creep in without a job model.

### Review 2 — scope, safety, quality

Changes:
- Made token lockout global and simple; per-IP state is more machinery than this
  local tool needs.
- Added `--allow-remote` instead of warning-only binding; a network listener is
  a decision, not a default.
- Capped wait timeout and fixed polling interval to avoid an accidental
  indefinite request.
- Made the agent card part of every run, not a separate command; an agent that
  finds the run directory should find its own instructions.
- Added `X-Offset` and a final offset line to wait output, so a caller can
  resume without guessing.
- Rejected a JSON wrapper around events: raw JSONL preserves the existing
  append-only contract and streams naturally.
