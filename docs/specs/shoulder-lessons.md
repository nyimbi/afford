# Spec: shoulder lessons for afford

Status: final, reviewed twice.
Source: `https://github.com/boldsoftware/shoulder` (README, `main.go`, `server.go`,
`browser.go`, `share.go`).
Relationship: supersedes the narrower `agent-observation-api.md` as the full
inventory. The narrow spec remains the implementation spec for the read-only
observation server.

## 1. Goal

Turn the useful parts of shoulder's session-sharing model into afford
capabilities, without weakening afford's deterministic evidence, safety grants,
or CI contract.

The central lesson is not "share a browser". It is:

> Make the observation surface a small, self-describing, offset-based,
> long-pollable API that a human deliberately shares.

## 2. Non-goals

- Replacing Playwright with a human browser for CI.
- A general-purpose remote shell.
- Multi-user accounts, RBAC, sessions, or OAuth.
- Allowing an agent to mutate a run or browser without an explicit capability.
- Making shoulder's "vibe-coded" single-package style part of afford.
- Sharing a user's full terminal: afford is a web verifier, not tmux.

## 3. Lesson inventory

| ID | Lesson from shoulder | Afford requirement | Priority | Status |
|---|---|---|---|---|
| L1 | Agent API is plain HTTP/curl with a root guide | Add self-describing read-only HTTP API over runs | P0 | implemented in `internal/observe` |
| L2 | `wait` long-poll beats agent sleep/poll loops | Add `wait?since=&pattern=&timeout=` with explicit reason | P0 | implemented |
| L3 | Offsets into bounded output | Add byte-offset event reads with `X-Offset`; never return a partial line | P0 | implemented |
| L4 | Read-only and read-write are distinct capabilities | Observation server is read-only by construction; mutation stays in MCP/CLI grants | P0 | implemented |
| L5 | Short codes plus lockout are enough for a trusted network | Generated token, 403 on mismatch, 10 wrong/10 min -> 429 | P0 | implemented |
| L6 | Loopback default; network exposure is a decision | `--listen` default loopback; non-loopback needs `--allow-remote`; warning | P0 | implemented |
| L7 | Human chooses what is shared, with paste-ready text | Run writes `agent.md`; server prints paste-ready tokenized URL | P0 | implemented |
| L8 | Activity feed shows what the agent did | In-memory activity endpoint; token redacted | P1 | implemented |
| L9 | Single binary, no daemon | `afford serve` is a subcommand; session state is the artifact tree | P0 | implemented |
| L10 | Test safety as behavior | Tests: bad token, traversal, non-PNG, event offsets, wait reasons | P0 | implemented |
| L11 | Transports are choices with different risk | Unix/localhost default; LAN/tailscale only explicit and warned | P1 | implemented: loopback TCP, Unix socket, explicit --listen with warning |
| L12 | Agent can own only tabs it opened | Any live-browser mode must enforce tab ownership | P1 | implemented: afford closes only pages it opened |
| L13 | Real, signed-in browser can replace credential plumbing | Optional CDP attach mode for staging, read-only first | P2 | implemented and exercised against a real CDP endpoint by `TestAttachedContextAndBrowserSurviveRun` |
| L14 | Bounded buffers with truncation disclosure | Event reads are bounded; add explicit truncation marker later | P1 | implemented: stale offsets disclose truncation |
| L15 | Server status and run listing | `status`, `runs`, `runs/<id>` | P0 | implemented |
| L16 | Human-readable wait and session status | Wait reasons; run summary; timestamps/offsets | P0 | implemented |
| L17 | Platform/browser-specific behavior must be stated | Separate Chrome/Safari capability matrix if live attach lands | P2 | spec only |
| L18 | No silent mutation | No mutating HTTP route; MCP remains explicit and host-allowlisted | P0 | implemented |

## 4. Functional requirements

### 4.1 Read-only observation API

Already implemented by `internal/observe`:

- `GET /` — generic root, no token.
- `GET /<token>/` — Markdown guide.
- `GET /<token>/status` — service, version, output root, read-only, run count.
- `GET /<token>/runs` — recent runs.
- `GET /<token>/runs/<id>` — summary/pages/findings/links, `limit`.
- `GET /<token>/runs/<id>/summary` — summary JSON.
- `GET /<token>/runs/<id>/events?since=&limit=` — raw JSONL + `X-Offset`.
- `GET /<token>/runs/<id>/wait?since=&timeout=&pattern=` — reasons:
  `[matched: …]`, `[events]`, `[finished]`, `[timeout …]`.
- `GET /<token>/runs/<id>/screenshot?path=` — PNG inside run directory.
- `GET /<token>/activity?limit=` — recent reads.

Required additions:

- FR-A1: `events` and `wait` must disclose when the requested offset predates
  available data. No silent gap.
- FR-A2: `wait` must accept `idle=1` for "no new line for N seconds".
- FR-A3: `runs` must be available from the artifact tree even if
  `history.jsonl` is missing.
- FR-A4: a `GET /<token>/guide` alias is optional; root token guide suffices.

### 4.2 Capability model

- `afford serve` exposes only read operations.
- Read-only token is the only token the observation server accepts.
- Mutation remains in `afford run` and `afford mcp`.
- If a future HTTP mutation mode is added:
  - separate write token;
  - write routes never share the read-only token;
  - destructive grants remain CLI/server-startup decisions;
  - no token in argv, artifacts, activity, or logs;
  - lockout applies independently to both tokens.

### 4.3 Agent card

Every run writes `agent.md` containing:

- run id, base URL;
- read-only statement;
- `afford serve --out <out>` and the tokenized URL shape;
- `afford mcp --config afford.toml`;
- artifact list;
- severity counts.

It must not contain a token, credentials, or a live bearer secret.

### 4.4 Activity and provenance

- Activity records time, path, and scope. It never records the token.
- A future agent action log should record `origin: cli|mcp|http`, run id, action,
  and timestamp, not typed payloads.
- Activity is for human trust and debugging, not an audit trail of the app.

### 4.5 Transports

- P0: loopback TCP.
- P1: Unix socket, matching shoulder's safest default; suitable for a local
  agent.
- P1: explicit LAN/tailscale bind with warning and the same token lockout.
- P2: encrypted relay transport only if a real cross-network need appears; do
  not add a dependency without a threat model.

### 4.6 Live-browser attach (spec only)

A future optional mode:

```sh
afford browser --attach cdp --read-only
```

Requirements:

- Attach to an already-running Chrome DevTools endpoint, not start one.
- Read-only by default: capture, screenshots, console, network, DOM read.
- Mutation requires explicit `--allow-side-effects` / `--allow-delete`.
- Agent may close only tabs it opened.
- The host allowlist and `[scope]` still apply.
- The run records `origin=browser-attach` and the tab identity.
- No credentials; the browser's existing session is the session.
- Refuse file:, chrome:, devtools:, and non-http(s) URLs.
- Never read browser profile files or cookies directly.
- Platform limitations are documented: Safari has synthetic input, no alert
  handling, window-chrome screenshots, Screen Recording permission.

This mode is not a CI replacement. It exists for authenticated staging
exploration where credential plumbing is the blocker.

### 4.7 Operational UX

- `afford serve --quiet` suppresses the banner; otherwise print one paste-ready
  URL plus read-only notice.
- Non-loopback binds print a warning.
- `Ctrl-C` shuts the server down gracefully.
- The server is one binary, no daemon, no database.
- Run artifacts are the only state.

### 4.8 Testing

Required tests already in place or to add:

- root guide does not contain the token;
- valid token reaches guide/status;
- wrong token -> 403; 10 wrong -> 429;
- run id traversal refused;
- screenshot traversal and non-PNG refused;
- event offsets: exact continuation, partial-line exclusion, mid-line advance;
- wait: events, matched, finished, timeout, client cancel;
- activity redacts token;
- agent card exists and contains run id / read-only text / serve command;
- CDP attach: the user's page, context and browser are still usable after the run;
- loopback validation and `--allow-remote`;
- canary/default tier remain green.

## 5. Security model and threat boundaries

Assets: run evidence, screenshots, app session cookies (not served), token,
output directory.

Threats:

- token guessing: short code + lockout;
- path traversal: regex run ids + symlink-resolved screenshot containment;
- SSRF: observation server never opens URLs;
- secret leakage: token never in artifacts/activity; credentials never in argv;
- network exposure: loopback default; explicit remote permission;
- agent overreach: read-only server; mutations only through existing grants.

Non-threats: multi-tenant isolation, public internet hardening, DDoS defense.

## 6. Acceptance criteria

1. `afford serve` starts, prints a tokenized URL, and serves the guide.
2. Root `/` contains no token.
3. `events` returns complete lines and `X-Offset`; subsequent reads continue.
4. `wait` returns the four defined reasons and includes a final offset.
5. Wrong token 403, repeated wrong token 429.
6. Traversal and non-PNG screenshots refused.
7. Activity redacts the token.
8. Every run writes `agent.md` with read-only instructions.
9. `go test ./...`, `go test -race ./internal/run`, `llocal-ci --tier default
   --trust`, and `make canary` pass.
10. Any live-browser mode remains out of scope until its own spec and safety
    tests exist.

## 7. Rollout phases

- Phase 1 (implemented): read-only HTTP observation, wait, offsets, agent card,
  activity, token/lockout, loopback-only.
- Phase 2: Unix-socket transport, truncation disclosure, optional `idle` wait.
- Phase 3: live Chrome CDP attach, read-only, tab ownership; separate spec.
- Phase 4 (closed by decision): MCP already exposes `start_crawl`, `get_job`
  and `cancel_job`, so an HTTP write token would duplicate a surface that is
  already tested and safety-gated. No write API is added to `afford serve`.

## 8. Spec reviews

### Review 1 — completeness

Changes:
- Added L11–L14 and L17; the first draft stopped at read-only HTTP and missed
  transports, agent tab ownership, live-browser attach, and truncation.
- Split "implemented" from "spec only" so future work cannot be mistaken for
  present behavior.
- Added activity/provenance and the no-token-in-artifacts rule.
- Added the full security boundary table instead of a short safety checklist.

### Review 2 — correctness and scope

Changes:
- Read-only HTTP has no write token at all; a write token without write routes
  would be security theater.
- Live attach is explicitly not a CI replacement and must be CDP-only; Safari is
  a separate capability matrix because synthetic input and screenshots differ.
- `wait` returns a final offset even on timeout/finish, so a caller never guesses.
- Event reads must disclose gaps; silent truncation is a correctness bug.
- Agent card is generated by every report write, not by a separate command.
- The spec keeps MCP as the mutation surface; HTTP observation stays read-only.
