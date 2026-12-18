# Plan: deterministic probe planning

Spec: `docs/specs/probe-planning.md`.

## Tranche 1 — plan state package

Files: `internal/plan/plan.go`, `internal/plan/plan_test.go`.

APIs:

- `type State struct { mu sync.Mutex; owner map[string]string }`
- `func NewState() *State`
- `func (s *State) Claim(key, page string) (owner string, first bool)`
- `func LinkKey(template, fingerprint, target string) string` returns
  `template + "|" + fingerprint + "|" + target`.

Algorithm: `Claim` locks, returns the existing owner if the key is present,
otherwise stores `page` and reports first. Nil state is not allowed; callers
construct it in `New`.

Tests: same key claims once; a different target is a different key; the owner
is stable under concurrent claims (run with `-race`).

DoD: `go test ./internal/plan` passes.

## Tranche 2 — runner wiring

Files: `internal/run/runner.go`, `internal/run/probe.go`,
`internal/config/config.go`, `internal/model/model.go`,
`internal/run/summary.go`, `internal/run/plan_test.go`.

APIs and behavior:

- `Runner.plan *plan.State`, in `New`.
- `stats.linkChecks`, `stats.deduped`.
- `Config.Run.DedupeLinks` default true; `--no-dedupe-links` sets false.
- `Summary.ProbesDeduped`, `Summary.LinkChecks`.
- In `probeControls`, split guarded (destructive) controls as today, call
  `r.planControls(ordered)` on the rest, then append guarded.
- `planControls`:
  - keep non-links, invisible/disabled, empty href, off-scope links;
  - keep destructive;
  - for an in-scope link, claim `plan.LinkKey(discover.Template(page), el.Fingerprint, target)`;
  - first claim: keep;
  - repeat with no budget: keep;
  - repeat: HTTP GET with session headers, 5s timeout, then HEAD if GET is
    refused;
    - transport error or >=400: keep and bump `equivalent link promoted`;
    - else bump `equivalent link verified: <target>`, increment deduped, drop.
- `httpCheck(target string) (status int, err error)` reads and closes the body,
  never follows off-origin (target already in scope).
- Counters land in `summary()`.

Tests:
- two pages with the same nav link: the second page probes no duplicate and
  records the reason;
- a 404 duplicate is promoted;
- `--no-dedupe-links` equivalent config keeps both;
- race test.

DoD: targeted tests pass.

## Tranche 3 — docs and gates

Files: `README.md`, `docs/user-guide.md`, `docs/ci.md`,
`docs/architecture.md`, spec status.

Content: `dedupe_links`, the `--no-dedupe-links` toggle, counters, and the
equivalence rule.

DoD: `llocal-ci --tier default --trust` and `make canary` pass; the canary probe
count is recorded.

## Plan reviews

### Review 1

- Planning runs before dispatch, so serial and parallel share one decision.
- HTTP checks run on the caller goroutine; they are cheap and keep output
  ordering deterministic.
- Budget exhaustion falls back to probing, never to an unverified skip.

### Review 3 (implementation feedback)

- Changed `LinkKey` to `(fingerprint, target)` after the first runner test
  proved a template-scoped key misses shared nav links.
- Added the failing-repeat promotion test and the toggle test.

### Review 2

- Used GET rather than HEAD first: fixture servers and many frameworks answer
  HEAD with 405, and the body is not needed for the status decision.
- Kept destructive controls out of planning entirely.
- Added a race test for concurrent page workers claiming the same key.
- Did not change form probing in this tranche; it is a separate measured win.
