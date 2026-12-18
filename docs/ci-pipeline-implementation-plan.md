# afford CI Pipeline Implementation Plan

This plan fully addresses every issue in `docs/ci-pipeline-issues.md`. It is written so a junior engineer can implement it without making technical, product, or architecture decisions.

## 0. Global Rules (apply to every step)

### 0.1 Non-negotiable invariants

- Do not break the finding catalogue rule: every finding code is declared once in `internal/model`; only oracles produce findings; `model.NewFinding` panics on unknown code.
- Do not weaken safety: no prompt in MCP, no host-allowlist bypass by default, no destructive action without existing grants, credentials never in argv/report/log.
- Keep `internal/pass` as the shared page-level capture/control path for `internal/run` and `internal/check`. Any new page/control check goes in `internal/pass` or below it, not duplicated in run/check.
- `Collector.Reset()` remains at the top of every probe. Action observations start from post-load baseline.
- Every screenshot goes through `config.ScreenshotMasks()`.
- `Finding.Key()` must include any detail that distinguishes two findings.
- Artifacts are written before exit code is decided, including partial/timeout runs.
- Exit code contract remains: `0` clean, `1` findings at/above fail-on, `2` usage/config, `3` run could not complete.
- Backward compatibility: existing config keys/CLI flags keep working with same meaning. New behavior defaults preserve current behavior unless a step explicitly states a profile value.

### 0.2 Required commands for every code change

Run from repo root:

```sh
gofmt -w ./cmd ./internal
go test ./...
go vet ./...
go build ./...
make mcp-smoke   # when MCP, check, run, config, or CLI changes
make canary      # required before merge for behavior changes covered by canary; see P0.6 for fast/full split
```

### 0.3 Definition of Done (global)

A step is done only when:

1. Code/config/docs/tests named in the step exist.
2. Unit tests named in the step pass.
3. `go test ./...` passes.
4. `go vet ./...` and `go build ./...` pass.
5. Behavior matches the step's “Expected behavior” exactly.
6. The step's own DoD checklist is fully checked.

---

## 1. Issue Coverage Matrix

| Issue (from `docs/ci-pipeline-issues.md`) | Plan steps |
|---|---|
| Perf: sequential probe model | P0.4, P1.1, P1.2, P2.1 |
| Perf: settle wait-heavy | P0.4, P1.3 |
| Perf: capture pass expensive | P0.4, P1.4, P1.5 |
| Perf: keyboard/axe scale | P0.4, P1.5 |
| Perf: limited parallelism / wave barrier | P1.2, P2.1 |
| Perf: context-per-visit / docs mismatch | P1.1 |
| Perf: duplicate expensive work | P1.6 |
| Perf: no incremental/cached run | P2.2, P2.3 |
| Perf: canary too slow | P0.6 |
| Func: timeout not interrupting in-flight work | P0.3 |
| Func: auth refresh coarse | P1.7 |
| Func: summary counters misleading | P0.5 |
| Func: popup capture best-effort | P1.8 |
| Func: keyboard audit heuristic limits | P1.9 |
| Func: axe version/profile control | P1.10 |
| Func: link checking observational | P1.11 |
| Func: form/upload coverage heuristic | P2.4 |
| Func: visual environment-sensitive | P1.12 |
| Func: partial-run ambiguous | P0.3 |
| Cap: no app-readiness/retry gate | P0.2 |
| Cap: no CI profiles/presets | P0.4 |
| Cap: no sharding/distributed mode | P2.5 |
| Cap: no resume/checkpoint | P2.3 |
| Cap: no diff-targeted scan | P2.2 |
| Cap: no modern auth bootstrap helpers | P2.6 |
| Cap: no network control | P2.7 |
| Cap: limited CI reporting integrations | P0.7, P1.13 |
| Cap: no config lint/dry-run | P0.8 |
| Cap: MCP not CI-oriented | P2.8 |
| Design: runner owns too much | P1.14 |
| Design: untyped observation side-channel | P1.15 |
| Design: duplicate orchestration in run/check | P1.16 |
| Design: CLI monolith | P1.17 |
| Design: defaults optimized for thoroughness | P0.4 |
| Design: no first-class observability | P1.18 |
| Arch: browser lifecycle not pooled | P1.1 |
| Arch: event collector/listener lifecycle | P1.8 |
| Arch: scan/locate expensive/stringly | P1.6 |
| Arch: linear in-memory store/report | P2.9 |
| Arch: gate/report coupling full snapshot | P2.9 |
| Arch: policy/safety surface split | P1.19 |
| Arch: platform dependency for visual/a11y/browser | P0.9, P1.12, P1.10 |

---

## 2. P0 — Blockers for Practical CI

## P0.1 Add a machine-readable run summary and stable artifact pointer

**Purpose:** make CI able to consume results without scraping HTML/Markdown.

**Files:**
- `internal/model/model.go` (or summary type location)
- `internal/run/runner.go`
- `internal/report/report.go` (or report package files)
- `cmd/afford/main.go`
- `internal/report/*_test.go`
- `docs/ci.md`, `docs/user-guide.md`

**Exact changes:**
1. Add fields to `model.Summary` (JSON names):
   - `Partial bool \`json:"partial"\``
   - `PartialReason string \`json:"partial_reason,omitempty"\``
   - `Profile string \`json:"profile,omitempty"\``
   - `WaitedMS int64 \`json:"waited_ms,omitempty"\``
   - `DeadlineReached bool \`json:"deadline_reached,omitempty"\``
   - `Incomplete bool \`json:"incomplete,omitempty"\``
   - `CoverageWarnings []string \`json:"coverage_warnings,omitempty"\``
2. In report writer, always write `summary.json` next to `report.json` containing only the summary object.
3. In report writer, create/update a stable pointer directory/file:
   - create `<out>/latest` as a symlink to the run directory when symlinks are supported;
   - always write `<out>/latest.json` containing `{"run_id":"...","run_dir":"...","report_json":"...","report_html":"...","summary_json":"...","junit":"...","sarif":"..."}` with paths relative to `<out>`.
4. If symlink creation fails (e.g., Windows), do not fail the run; write `latest.json` and add `not_tested`/warning `latest symlink unavailable (<error>)`.
5. `cmdRun` prints `summary: <path>` and `run: <run_dir>` on stdout unless `--quiet`.

**Tests:**
- Report test: run writer creates `summary.json` and `latest.json` with expected keys.
- Report test: missing symlink permission/error path does not fail report writing.
- CLI test: `--quiet` suppresses summary line; non-quiet prints it.

**DoD:**
- [ ] `summary.json` exists for every run.
- [ ] `latest.json` exists for every run.
- [ ] Symlink failure does not change exit code.
- [ ] Docs list the new artifacts.

## P0.2 Add app-readiness wait before auth/crawl

**Purpose:** fix “No app-readiness / retry gate”.

**Files:**
- `internal/config/config.go`
- `cmd/afford/main.go`
- `internal/run/wait.go` (new)
- `internal/run/wait_test.go` (new)
- `internal/check` not required (MCP check remains single request), but MCP may reuse helper only if no prompt/side effects.
- `docs/ci.md`, `docs/user-guide.md`

**Exact changes:**
1. Add config fields under `run`:
   - `WaitForURL string \`toml:"wait_for_url"\`` default `""` (means base URL).
   - `WaitTimeoutSecs int \`toml:"wait_timeout_secs"\`` default `0` (disabled).
   - `WaitIntervalMS int \`toml:"wait_interval_ms"\`` default `1000`.
2. Add CLI flags:
   - `--wait-for-url` (string)
   - `--wait-timeout` (seconds, int)
   - `--wait-interval-ms` (int)
3. Validation:
   - `wait_timeout_secs >= 0`
   - `wait_interval_ms > 0` when wait enabled
   - if `wait_for_url` is set, it must be absolute http(s) and pass the same origin/allowlist rule as base URL unless explicitly equal to base URL.
4. Implement `run.WaitForReady(ctx, cfg, client)`:
   - if `WaitTimeoutSecs == 0`, return immediately.
   - target = `WaitForURL` or `BaseURL`.
   - poll with HTTP GET until status is >=200 and <500, or timeout.
   - treat connection errors/5xx/429 as retryable until timeout.
   - sleep `WaitIntervalMS` between attempts.
   - return elapsed duration and last error/status.
5. `cmdRun` calls wait after config validation and before browser/auth. On timeout/failure return exit 3 and print actionable stderr: `afford: app not ready after <n>s: <last error/status> (url=<target>)`.
6. Do not use this in `afford mcp` startup; MCP remains lazy.

**Tests:**
- `wait_test.go`: ready immediately.
- `wait_test.go`: retry on connection error then success.
- `wait_test.go`: retry on 503 then 200.
- `wait_test.go`: timeout returns last status/error.
- config validation tests for invalid interval/url.

**DoD:**
- [ ] `afford run --wait-timeout 30` waits for base URL.
- [ ] Failure exits 3 before browser starts.
- [ ] No MCP startup behavior change.
- [ ] Docs include CI example with wait.

## P0.3 Make timeout/incomplete handling explicit and interrupt in-flight work

**Purpose:** fix “Global timeout does not interrupt in-flight page work” and “Partial-run behavior is ambiguous”.

**Files:**
- `internal/config/config.go`
- `cmd/afford/main.go`
- `internal/run/runner.go`
- `internal/run/extras.go`
- `internal/probe/probe.go`
- `internal/pass/pass.go`
- `internal/browser/browser.go` (only if needed for context cancellation)
- `internal/model/model.go`
- `internal/report/*_test.go`
- `internal/run/*_test.go`
- `docs/ci.md`, `docs/user-guide.md`

**Exact changes:**
1. Add config field:
   - `Run.FailOnIncomplete bool \`toml:"fail_on_incomplete"\`` default `false`.
2. Add CLI flag:
   - `--fail-on-incomplete` (bool). Also support `--no-fail-on-incomplete` not required; default false.
3. Add summary fields (from P0.1): `Partial`, `PartialReason`, `DeadlineReached`, `Incomplete`.
4. Add runner fields:
   - `deadlineReached bool`
   - `partialReason string`
5. In `Runner.Run`/`crawl`, when `r.ctx.Err() != nil`:
   - set `deadlineReached=true`, `partialReason="run deadline reached"`, `notTested["run deadline reached"] += remaining`.
6. Add `func (r *Runner) stop() bool { return r.ctx.Err() != nil }`.
7. Check `r.stop()` before each new page visit, before each control probe iteration, before each sweep, before each form, before each viewport page, before each role page, and before orphan-route crawl.
8. When stopped mid-page, increment `notTested["stopped after deadline"]` once per skipped unit (control/form/page) as appropriate and break loops.
9. Thread `context.Context` into probe APIs that currently lack it:
   - `probe.Reset*` keeps Playwright timeout but returns early if ctx done.
   - Add `ProbeControlCtx`, `SweepInputsCtx`, `ProbeFormCtx` wrappers or replace signatures; keep old signatures only if needed internally but prefer one signature.
   - The loops must check `ctx.Done()` between payloads/actions.
10. In `pass.Control`, check ctx before reprobe.
11. In `finish()/summary()` set:
   - `DeadlineReached = r.deadlineReached`
   - `Partial = len(r.notTested) > 0 && (r.deadlineReached || r.cfg.Run.FailOnIncomplete)`? No. Use exact rule:
   - `Partial = r.deadlineReached || r.wasBudgetLimited() || r.wasIncompleteByCoverage()`
   - `PartialReason = r.partialReason` (first reason priority: deadline, then budget, then coverage).
   - `Incomplete = Partial`.
12. Define “budget limited” as any `notTested` key containing `budget`, `max depth`, or `stopped after deadline`.
13. CLI exit behavior:
   - if run completed but `summary.Incomplete` is true and `cfg.Run.FailOnIncomplete` is true, exit 3 after writing artifacts.
   - if timeout happened, exit 3 after writing artifacts even when some findings were collected (timeout is run incompletion; artifacts still written). Existing docs say exit 1 means findings; timeout is not a clean or findings-only result. This is the explicit decision.
14. Update docs and `docs/ci.md` exit table text:
   - exit 3 includes timeout/incomplete when `--fail-on-incomplete` or deadline reached.

**Tests:**
- Runner test: deadline reached before probing stops control loop and marks `deadline_reached`/`partial`.
- Runner test: deadline reached returns summary incomplete and cmdRun exits 3.
- Runner test: budget-limited run sets partial/incomplete.
- Report test: `summary.json` contains partial fields.

**DoD:**
- [ ] A run with `--timeout 1` stops promptly (no full control sweep after deadline).
- [ ] Partial/incomplete fields appear in `report.json` and `summary.json`.
- [ ] Deadline causes exit 3 after artifacts are written.
- [ ] `--fail-on-incomplete` causes exit 3 for budget-limited/partial runs.

## P0.4 Add CI profiles/presets

**Purpose:** fix “No CI profiles/presets” and “Defaults optimized for thoroughness”, and provide the performance fast path.

**Files:**
- `internal/config/config.go`
- `cmd/afford/main.go`
- `internal/config/config_test.go`
- `docs/ci.md`, `docs/user-guide.md`, `README.md`

**Exact changes:**
1. Add `Run.Profile string \`toml:"profile"\`` default `"thorough"`.
2. Allowed profiles: `thorough`, `ci-standard`, `ci-smoke`.
3. Add `func (c *Config) ApplyProfile(profile string) error`.
4. Profile values (exact):

   `thorough`: no changes to defaults.

   `ci-standard`:
   - `Run.Depth = "standard"`
   - `Run.Confirm = true`
   - `Run.ScrollSteps = 2`
   - `Run.A11y = true`
   - `Run.Keyboard = true`
   - `Run.TimeoutSecs = 900`
   - `Run.FailOnIncomplete = false`
   - `Limits.MaxPages = 100`
   - `Limits.MaxDepth = 3`
   - `Limits.MaxControlsPerPage = 50`
   - `Limits.MaxFormsPerPage = 5`
   - `Limits.Concurrency = 6`
   - `Limits.SettleMS = 800`
   - `Limits.QuietMS = 200`
   - `Limits.NavigationTimeoutMS = 12000`
   - `Limits.ProbeTimeoutMS = 6000`

   `ci-smoke`:
   - `Run.Depth = "smoke"`
   - `Run.Confirm = false`
   - `Run.ScrollSteps = 0`
   - `Run.A11y = false`
   - `Run.Keyboard = false`
   - `Run.TimeoutSecs = 300`
   - `Run.FailOnIncomplete = true`
   - `Limits.MaxPages = 25`
   - `Limits.MaxDepth = 2`
   - `Limits.MaxControlsPerPage = 25`
   - `Limits.MaxFormsPerPage = 3`
   - `Limits.Concurrency = 6`
   - `Limits.SettleMS = 500`
   - `Limits.QuietMS = 100`
   - `Limits.NavigationTimeoutMS = 10000`
   - `Limits.ProbeTimeoutMS = 5000`

5. CLI `--profile` flag sets `cfg.Run.Profile`.
6. Application order in `cmdRun` and `cmdMCP`:
   - `cfg := config.Load(configPath)` (defaults + TOML + Validate)
   - if profile flag/config set, call `cfg.ApplyProfile(cfg.Run.Profile)`
   - reapply explicit CLI overrides after profile using `flag.Visit` tracking (so CLI wins)
   - call `cfg.Validate()`
7. Implementation detail for CLI precedence (decision): parse flags first into a struct, record visited flags via `fs.Visit(func(f *flag.Flag){ seen[f.Name]=true })`, load config, apply profile, then apply only visited CLI values. Do not re-parse.
8. `afford init` writes `profile = "thorough"` commented example and comments for ci profiles.
9. Summary includes `profile`.

**Tests:**
- Config tests for each profile value set.
- Config test: unknown profile errors.
- CLI test: `--profile ci-smoke` sets expected effective config.
- CLI test: explicit `--max-pages` overrides profile.
- CLI test: config file profile + CLI override works.

**DoD:**
- [ ] `afford run --profile ci-smoke` runs with smoke settings.
- [ ] Explicit CLI flags override profile.
- [ ] Invalid profile exits 2 with clear error.
- [ ] Docs show CI smoke command.

## P0.5 Fix summary counters and add accounting tests

**Purpose:** fix “Summary counters are partly misleading”.

**Files:**
- `internal/run/runner.go`
- `internal/model/model.go` (if fields added)
- `internal/run/runner_test.go` (new or existing)
- `docs/user-guide.md`

**Exact changes:**
1. Define counters (document in code comment above `stats`):
   - `ControlsTotal`: visible controls considered by probe loop before budget/skip decisions.
   - `ControlsProbed`: controls actually acted on (probe attempted).
   - `ControlsSkipped`: controls intentionally not acted on (disabled/hidden/submit/text-like/off-scope/destructive).
   - `FormsTotal`: forms seen up to max forms limit.
   - `FormsProbed`: forms actually submitted in at least one mode.
2. In `probeControls()`, increment `controlsSkipped` when skipping for: disabled/hidden, off-scope link, destructive not permitted. Do not count submit/text-like as skipped controls; count them as `notTested["submit exercised by form probe"]` or `notTested["text-like input exercised by validation sweep"]` as already/explicitly appropriate. Decision: add not_tested reason `handled by form/validation pass (<n>)` only once per category per page? No, keep simple: do not increment skipped; increment notTested counters:
   - `submit control handled by form probe`
   - `text-like input handled by validation sweep`
3. In `probeForms()`, when submit disabled by safety, increment `forms skipped by safety` notTested and do not increment controlsSkipped.
4. Add summary fields:
   - `Reprobes int \`json:"reprobes"\``
   - `ConfirmedFindings int \`json:"confirmed_findings"\``
   - `UnconfirmedFindings int \`json:"unconfirmed_findings"\`` (already may exist; keep name)
5. Count reprobes when `pass.Control` performs a second probe (return value or counter hook). Decision: change `pass.Control` to return `(Observation, []Finding, reprobed bool)` and update callers.
6. Ensure `PagesFailed` is incremented only when initial capture load fails.

**Tests:**
- Unit test: disabled control increments controls_skipped.
- Unit test: submit control does not increment controls_skipped but increments not_tested reason.
- Unit test: destructive skipped increments controls_skipped.
- Unit test: reprobe increments reprobes.
- Existing canary remains green.

**DoD:**
- [ ] `controls_skipped` in summary is non-zero when controls are skipped.
- [ ] Counters match definitions in tests.
- [ ] No double-counting of submit/text-like controls.

## P0.6 Split fast canary from full canary

**Purpose:** fix “Canary proves the slowness” / make PR CI practical.

**Files:**
- `scripts/canary_smoke.sh` (new)
- `scripts/canary.sh` (keep full)
- `Makefile`
- `ci.toml`
- `docs/ci.md`
- `README.md`

**Exact changes:**
1. Keep `scripts/canary.sh` as full canary.
2. Create `scripts/canary_smoke.sh` that:
   - starts same fixture app.
   - runs `afford run` with `--profile ci-smoke --no-baseline --no-prompt --quiet --fail-on never --max-pages 12 --max-depth 2 --timeout 300`.
   - asserts a required core subset of defects (fast, deterministic):
     `E_DEAD_CONTROL`, `E_EMPTY_HREF`, `E_UNCAUGHT`, `E_HTTP_4XX`, `E_500_ON_VALID`, `E_VALIDATION_NOT_ENFORCED`, `E_DEAD_LINK`, `E_UUID_EXPOSED`, `E_EMPTY_SELECT`, `E_DESCTRUCTIVE_SKIPPED`? No typo: use actual codes `E_DESTRUCTIVE_SKIPPED`.
   - asserts report files exist (`report.json`, `summary.json`, `junit.xml`, `results.sarif`).
   - exits nonzero on missing expected code.
3. Makefile targets:
   - `canary-smoke: build` -> `./scripts/canary_smoke.sh`
   - `canary: build` -> `./scripts/canary.sh` (full)
4. `ci.toml`:
   - add gate `canary-smoke` in `fast` or `default` with timeout 600s, proves core defects and artifact contract.
   - keep `canary` (full) but move to `tier = "nightly"` (or keep default but document). Decision: set full canary to `tier = "nightly"` and add `canary-smoke` to `tier = "default"`.
5. Docs: PR gate uses `canary-smoke`; nightly/release uses full canary.

**Tests:**
- Run `make canary-smoke` locally.
- Run `make canary` before release/when touching probe/oracles.

**DoD:**
- [ ] `make canary-smoke` completes under 10 minutes on dev machine.
- [ ] Full canary still exists unchanged in coverage except profile-related allowances.
- [ ] `ci.toml` default tier no longer requires 48-minute canary.

## P0.7 CI reporting integrations (minimum)

**Purpose:** fix “Limited CI reporting integrations”.

**Files:**
- `internal/report/*`
- `cmd/afford/main.go`
- `docs/ci.md`

**Exact changes:**
1. Add `--output json` flag? No, avoid breaking. Instead add `--print-summary-json` bool flag.
2. When `--print-summary-json` is set, print one JSON object to stdout at end (even with `--quiet`): `{"exit_code":<int>,"run_dir":"...","summary":{...}}`.
3. Write `latest/report.json`-style pointer already in P0.1. Add stable copies in `<out>/latest-run/` not needed. Do not duplicate artifacts.
4. Ensure SARIF includes rule IDs = finding code and locations include page URL; verify existing `internal/sarif` and add tests.

**Tests:**
- SARIF test: each result has ruleId and location URI.
- CLI test: `--print-summary-json` emits parseable JSON.

**DoD:**
- [ ] CI can parse one stdout JSON line/object.
- [ ] SARIF consumers see ruleId/location.

## P0.8 Add config validation / dry-run command

**Purpose:** fix “No config lint/dry-run”.

**Files:**
- `cmd/afford/main.go`
- `internal/config/config.go`
- `internal/check/check.go` or new `internal/doctor` package
- `docs/user-guide.md`, `docs/ci.md`

**Exact changes:**
1. Add command `afford validate`:
   - flags: `--config`, `--base-url`, `--profile`
   - loads config, applies profile, applies base-url override, validates.
   - checks: URL parse, profile valid, mutation guard evaluation (report but do not fail unless invalid), wait URL validity.
   - prints `ok: <config>` and effective key fields (base URL, profile, depth, max pages, fail-on, fail-on-incomplete).
   - exit 0 on valid, 2 on invalid.
2. Add command `afford doctor`:
   - flags: `--config`, `--base-url`, `--profile`
   - checks Playwright browser availability by attempting launch in dry mode? Decision: run `playwright.Install` check by trying `playwright.Run()` and browser launch with a short-lived context, then close.
   - checks base URL reachability if provided (HTTP GET, no wait loop, 5s timeout).
   - checks output dir writable.
   - prints each check as `PASS`/`FAIL` with message.
   - exit 0 if all PASS, 3 if any FAIL.
3. Do not prompt for credentials in validate/doctor.

**Tests:**
- CLI tests for validate success/failure.
- Doctor test with unreachable URL returns FAIL/exit 3.
- Doctor test for writable output dir.

**DoD:**
- [ ] `afford validate --config afford.toml` exits 0 for valid config.
- [ ] Invalid config exits 2.
- [ ] `afford doctor` reports browser/app/output checks.

## P0.9 Provide CI setup recipe and container guidance

**Purpose:** fix platform dependency for CI use.

**Files:**
- `docs/ci.md`
- `README.md`
- `docs/mcp.md` only if relevant (no)

**Exact changes:**
1. Add “GitHub Actions example” using Ubuntu runner:
   - install Go
   - `go build ./cmd/afford`
   - `./bin/afford install`
   - `npx playwright install-deps chromium` or `go run github.com/playwright-community/playwright-go/cmd/playwright@latest install --with-deps chromium` (pick one and verify). Decision: use `go run ./cmd/afford install` for browser download and document system deps via `npx playwright install-deps chromium` as an optional step; also provide Docker image alternative.
2. Add “Container recipe” Dockerfile example in docs (not required in repo unless requested): use `mcr.microsoft.com/playwright:v1.xx-jammy` matching Playwright-Go version, copy afford binary, run.
3. Add `afford doctor` to CI recipe.
4. Add smoke command example:

```sh
afford run --profile ci-smoke --config afford.toml --no-prompt \
  --wait-timeout 120 --fail-on critical --fail-on-incomplete \
  --out artifacts/afford --print-summary-json
```

**Tests:**
- Doc example commands are shell-valid (manual review).
- `make test` still passes.

**DoD:**
- [ ] `docs/ci.md` contains copy-paste CI example.
- [ ] Example includes install, wait, profile, fail-on-incomplete, artifact upload paths.

---

## 3. P1 — Efficient and Stable

## P1.1 Fix context-per-visit overhead with worker context pool

**Purpose:** fix “Context-per-visit overhead / docs mismatch” and “Browser lifecycle not pooled”.

**Files:**
- `internal/run/runner.go`
- `internal/browser/browser.go`
- `internal/auth/auth.go` if session refresh interface needs change
- `docs/architecture.md`
- tests in `internal/run/*`

**Exact changes:**
1. Replace per-visit context creation with a worker pool:
   - create `Limits.Concurrency` browser contexts at run start in `Run()`.
   - each context gets its own Playwright `BrowserContext` from current storage state.
   - store in `chan workerContext`.
2. Define `type workerContext struct { ctx playwright.BrowserContext; gen int }`.
3. `visitIsolated` acquires a worker context, runs visit, then:
   - if no reauth needed: return context to pool.
   - if reauth needed and refreshSession succeeds: close old context, create replacement from new session gen, return replacement.
   - if refresh fails: return old context and continue.
4. Ensure every context is closed on run end (`defer` close all).
5. Keep isolation invariant: one page visit at a time per context. Do not share pages.
6. Update architecture doc to match actual model (“worker-owned contexts reused across pages, recreated on session refresh”).

**Tests:**
- Runner test with fake browser/context factory: contexts reused, not created per page.
- Session refresh test: context recreated after refresh.
- Race test: `go test -race ./internal/run/...`

**DoD:**
- [ ] Number of contexts created equals concurrency plus refresh replacements.
- [ ] No context leaks on error paths.
- [ ] Docs match implementation.

## P1.2 Replace wave barrier with work-stealing queue

**Purpose:** fix limited parallelism / wave barrier.

**Files:**
- `internal/run/runner.go`
- `internal/run/runner_test.go`

**Exact changes:**
1. Replace `crawl(frontier []Item, sem chan struct{})` wave logic with a queue:
   - buffered channel or mutex-protected slice queue.
   - enqueue seed URLs.
   - start `Limits.Concurrency` workers.
   - each worker pops next item until queue empty and no active workers.
2. Preserve BFS-like depth accounting by storing `Depth` in `Item` (already exists).
3. Preserve budgets (`MaxPages`, `MaxDepth`, `MaxInstancesPerTemplate`) with existing mutex.
4. Preserve stop on context deadline: workers exit when ctx done; queue drains to not_tested.
5. Keep deterministic-enough tests by allowing order-independent assertions.

**Tests:**
- Crawl test: all enqueued URLs visited.
- Crawl test: depth limit still enforced.
- Crawl test: deadline stops workers.

**DoD:**
- [ ] No wave barrier; workers continuously pull work.
- [ ] Existing crawl tests pass with order-independent checks.

## P1.3 Make settle/scroll adaptive and profile-driven

**Purpose:** reduce idle wait tax.

**Files:**
- `internal/browser/browser.go`
- `internal/config/config.go`
- `internal/browser/browser_test.go` (if present/new)
- `docs/user-guide.md`

**Exact changes:**
1. Add config fields:
   - `Limits.NetworkIdleMS int \`toml:"network_idle_ms"\`` default 1200.
   - `Run.ScrollWaitMS int \`toml:"scroll_wait_ms"\`` default 250.
   - `Run.ActionSettleMS int \`toml:"action_settle_ms"\`` default 1000.
2. Use `NetworkIdleMS` in `settleHeuristic()` instead of hardcoded 2500/min logic: `timeout = min(cfg.Limits.NetworkIdleMS, cfg.Limits.SettleMS)` when NetworkIdleMS>0; if 0 skip networkidle wait.
3. Use `ScrollWaitMS` in `ScrollToLoad()` instead of 250.
4. Use `ActionSettleMS` in `SettleAction()` for max poll window; keep 100ms poll interval.
5. In `SettleAction()`, if `signature==nil`, still poll request count; if both already stable on first two samples return.
6. Set profile values:
   - ci-standard: `NetworkIdleMS=800`, `ScrollWaitMS=150`, `ActionSettleMS=700`
   - ci-smoke: `NetworkIdleMS=0`, `ScrollWaitMS=0`, `ActionSettleMS=500`
7. Do not reduce thorough defaults below current behavior except making them configurable.

**Tests:**
- Config tests for new defaults/profile values.
- Browser settle tests with fake clock/pages where feasible; otherwise unit-test helper functions.

**DoD:**
- [ ] No hardcoded 2500/250/1000 settle constants remain (except documented poll interval 100ms).
- [ ] CI profiles use shorter waits.

## P1.4 Make capture expensive work configurable

**Purpose:** reduce per-page overhead.

**Files:**
- `internal/config/config.go`
- `internal/run/runner.go`
- `internal/probe/probe.go`
- `internal/pass/pass.go`
- docs

**Exact changes:**
1. Add config fields:
   - `Run.Screenshot bool \`toml:"screenshot"\`` default `true`.
   - `Run.ScrollCapture bool \`toml:"scroll_capture"\`` default `true`.
   - `Run.StabilityCheck bool \`toml:"stability_check"\`` default `true`.
   - `Run.TextAudit bool \`toml:"text_audit"\`` default `true`.
   - `Run.ImageAudit bool \`toml:"image_audit"\`` default `true`.
2. Profile values:
   - ci-smoke: `Screenshot=true` (needed for evidence) but `StabilityCheck=false`, `ScrollCapture=false`, `TextAudit=true`, `ImageAudit=true`.
   - ci-standard: `StabilityCheck=false`, `ScrollCapture=true`.
   - thorough: current behavior (all true).
3. `probe.Reset` uses `cfg.Run.ScrollCapture` for capture path; probe path remains no-scroll.
4. `Runner.shoot` skips second stability screenshot when `!cfg.Run.StabilityCheck` or visual disabled.
5. `pass.Capture` runs text/image audits only when enabled.
6. `--no-screenshot` CLI flag sets `Run.Screenshot=false`; when false, skip screenshot capture and record not_tested `screenshots disabled`.

**Tests:**
- Config/profile tests.
- Runner test: screenshot disabled produces no screenshot paths.
- Pass test: text/image audit toggles.

**DoD:**
- [ ] Smoke profile does no scroll capture and no stability double-shot.
- [ ] `--no-screenshot` works.

## P1.5 Cap and stratify keyboard/axe audits

**Purpose:** fix keyboard/axe scale.

**Files:**
- `internal/config/config.go`
- `internal/audit/keyboard.go`
- `internal/pass/pass.go`
- `docs/user-guide.md`

**Exact changes:**
1. Add config fields:
   - `Run.A11ySample int \`toml:"a11y_sample"\`` default `0` (0 = all pages).
   - `Run.KeyboardSample int \`toml:"keyboard_sample"\`` default `0`.
   - `Run.KeyboardMaxTabs int \`toml:"keyboard_max_tabs"\`` default `120`.
   - `Run.AxeTags []string \`toml:"axe_tags"\`` default `["wcag2a","wcag2aa","wcag21a","wcag21aa"]`.
2. Pass `KeyboardMaxTabs` into keyboard audit.
3. If sample N > 0, run audit only for first N unique templates per run (track in runner/pass context). Decision: implement sampling in `Runner` by passing `runA11y/runKeyboard bool` per page based on template set.
4. Profiles:
   - ci-smoke: a11y false, keyboard false.
   - ci-standard: a11y true all pages, keyboard true but `KeyboardMaxTabs=60`.
   - thorough: defaults.

**Tests:**
- Keyboard test respects max tabs.
- Runner test samples by template.

**DoD:**
- [ ] Keyboard audit uses configured max.
- [ ] Sampling prevents audits on every page when configured.

## P1.6 Reduce duplicate scans/locates

**Purpose:** fix duplicate expensive work.

**Files:**
- `internal/discover/*`
- `internal/probe/probe.go`
- `internal/run/runner.go`
- `internal/pass/pass.go`

**Exact changes:**
1. Add `discover.ScanPage(page)` (existing) result reuse: do not rescan in `Locate` when probe can locate by selector from known idx after a fresh reset on unchanged URL. Decision:
   - after `ResetForProbe`, first try direct locator by original index/selector and frame for the element; verify fingerprint/name/tag matches by lightweight JS evaluation. If match, use it.
   - only fall back to full `Scan(page)` when direct locate misses.
2. Add helper `discover.VerifyLocator(page/frame, el)` returning bool.
3. In `SweepInputs`, keep one reset and one scan/lookup map by idx instead of calling `Locate` (which scans) for every input.
4. Cache scan result in `visit()` and pass to control probing where needed; do not rescan before each probe.
5. Add metric counters for rescans (`scan_count`) in debug/stats.

**Tests:**
- Probe test: no fallback scan when element still present.
- Probe test: fallback scan used when element moved.
- Sweep test: one scan per sweep.

**DoD:**
- [ ] Common case avoids full DOM rescan per control.
- [ ] Lazy-content miss still works via fallback.

## P1.7 Improve auth refresh strategy

**Purpose:** fix coarse auth refresh.

**Files:**
- `internal/config/config.go`
- `internal/run/runner.go`
- `internal/auth/auth.go`
- docs

**Exact changes:**
1. Add config:
   - `Auth.RefreshLimit int \`toml:"refresh_limit"\`` default `3`.
   - `Auth.RefreshOnStatuses []int \`toml:"refresh_on_statuses"\`` default `[401,403]`.
2. Track refreshes per worker/context generation, not only global count. Keep a global max of `RefreshLimit * concurrency` as safety cap.
3. When capture sees auth redirect OR response status in RefreshOnStatuses for document navigation, mark reauth.
4. Add summary counters: `auth_refreshes`, `auth_refresh_failures`.
5. Never refresh when mode is none or no refresh callback.

**Tests:**
- Runner test: refresh limit respected.
- Runner test: 401 triggers refresh when configured.

**DoD:**
- [ ] Refresh limit configurable.
- [ ] Summary shows refresh counts.

## P1.8 Improve popup capture lifecycle

**Purpose:** fix popup capture best-effort.

**Files:**
- `internal/probe/probe.go`
- `internal/browser/browser.go`
- `internal/config/config.go`

**Exact changes:**
1. Add `Popups.CaptureEarly bool \`toml:"capture_early"\`` default `true`.
2. In `ProbeControl`, before action register a temporary `bctx.On("page")` handler that records new pages into a slice protected by mutex. Remove/ignore after action window by setting a closed flag. (Decision: use flag + mutex; do not rely on listener removal.)
3. After action, merge polled pages and event-captured pages by page pointer/URL.
4. For each popup, attach collector immediately on capture event when possible.
5. Close popups after capture as before.
6. Add `popup_capture_missed` not_tested reason when popup detected but could not be scanned.

**Tests:**
- Probe test with popup page fixture: popup finding still emitted.
- Test that duplicate popup pages are not double-counted.

**DoD:**
- [ ] Popup capture uses event + poll.
- [ ] No double-counting.

## P1.9 Improve keyboard audit heuristics

**Purpose:** fix keyboard audit heuristic limits.

**Files:**
- `internal/audit/keyboard.go`
- `internal/audit/keyboard_test.go` (new)
- docs

**Exact changes:**
1. Add parameters:
   - max tabs (from config)
   - `includeDialogs bool` default true.
2. Rules:
   - if focus enters `[role=dialog]`/`dialog[open]`, evaluate trap only within dialog scope.
   - if focus moves to body and cycles, treat as cycle complete (existing).
   - do not flag `E_KEYBOARD_TRAP` when active element is iframe container but inner document is cross-origin opaque; record not_tested note instead (return finding? no). Decision: return no trap finding; caller adds not_tested `keyboard audit crossed opaque frame`.
3. Record evidence with first/last focused keys.

**Tests:**
- Fixture/page test for dialog trap.
- Fixture/page test for opaque iframe no false trap.

**DoD:**
- [ ] Dialog focus trap handled.
- [ ] Opaque iframe does not produce false trap.

## P1.10 Axe version/profile control

**Purpose:** fix axe version/profile control.

**Files:**
- `internal/audit/audit.go`
- `sources/INDEX.md`
- `internal/model/model.go` or summary metadata
- docs

**Exact changes:**
1. Add constant `AxeVersion = "4.10.2"` in audit package.
2. Include `axe_version` in summary and report metadata.
3. Allow configured axe tags (P1.5). Pass tags to axe run JS.
4. If axe run fails, add not_tested `axe audit failed: <error>` (not a product finding).

**Tests:**
- Audit test: version constant non-empty.
- Report test: summary contains axe_version when a11y enabled.

**DoD:**
- [ ] Axe version visible in report/summary.
- [ ] Axe tags configurable.

## P1.11 Optional active link checking

**Purpose:** fix observational link checking.

**Files:**
- `internal/config/config.go`
- `internal/run/runner.go`
- `internal/discover/*`
- `internal/model` (no new code unless needed)
- docs

**Exact changes:**
1. Add config:
   - `Run.CheckLinks bool \`toml:"check_links"\`` default `false`.
   - `Limits.MaxLinkChecks int \`toml:"max_link_checks"\`` default `200`.
2. When enabled, for followed in-scope links not probed as controls, perform HTTP HEAD (fallback GET) with timeout 5s.
3. Report dead links as `E_DEAD_LINK` with `detail.checked="http"` and `detail.method`.
4. Never check off-origin links.
5. Budget exhaustion records not_tested `link check budget exhausted`.

**Tests:**
- Link checker test with httptest server 404/200.
- Off-origin link not checked.

**DoD:**
- [ ] Optional link checker finds dead unclicked in-scope links.
- [ ] Off-origin never requested.

## P1.12 Visual CI stability

**Purpose:** fix visual environment sensitivity.

**Files:**
- `internal/visual/*`
- `internal/config/config.go`
- `internal/run/runner.go`
- docs

**Exact changes:**
1. Add config:
   - `Visual.IgnoreAntialiasing bool \`toml:"ignore_antialiasing"\`` default `true`.
   - `Visual.MaxDiffPixelsPercent` not needed; use existing threshold.
2. Include browser name and viewport in baseline key material: `sha1(template|widthxheight|browser)`.
3. If `IgnoreAntialiasing` true, treat a changed pixel as changed only when it differs by > tolerance and is not an isolated edge pixel (decision: use 3x3 neighborhood check; if all 8 neighbors unchanged in baseline/current comparison space, ignore).
4. Add docs section “CI visual baselines” with required same-OS/browser/font container.

**Tests:**
- Visual test: baseline key differs by browser.
- Visual test: isolated antialiasing pixel ignored when enabled.

**DoD:**
- [ ] Baseline key includes browser.
- [ ] AA ignore reduces noise in test fixture.

## P1.13 CI reporting integrations (full)

**Purpose:** complete reporting integrations.

**Files:**
- `internal/report/*`
- `internal/sarif/*`
- `cmd/afford/main.go`
- docs

**Exact changes:**
1. Add `--format text|json` for console summary (`text` default). `json` prints summary JSON to stdout.
2. Add GitHub Actions annotation output file `annotations.json` (optional) when `--github-annotations` set: lines `::error file=...,line=1::...` no; better write `github-annotations.txt`. Decision: `--github-annotations` writes `github-annotations.txt` with workflow commands for blocker/critical/major findings only.
3. Ensure JUnit includes properties for partial/incomplete/profile.

**Tests:**
- Golden test for annotations format.
- JUnit contains partial property.

**DoD:**
- [ ] CI can emit GH annotations file.
- [ ] Console JSON format works.

## P1.14 Split runner responsibilities

**Purpose:** reduce runner complexity.

**Files:**
- `internal/run/runner.go`
- `internal/run/visit.go` (new)
- `internal/run/probe.go` (new)
- `internal/run/summary.go` (new)
- `internal/run/visual.go` (new)

**Exact changes:**
1. Move methods without behavior change:
   - visit/visitIsolated/visitSafely/auditLinks -> `visit.go`
   - probeControls/sweep/probeForms/popupFindings -> `probe.go`
   - compareVisual/visualIgnored/relPath/shoot -> `visual.go`
   - summary/finalChecks/finish/stats helpers -> `summary.go`
2. No logic changes in this step.
3. Keep package `run`.

**Tests:**
- `go test ./internal/run/...` unchanged.

**DoD:**
- [ ] Only file moves/refactors; tests pass.
- [ ] `runner.go` contains only Runner struct, constructor, enqueue/crawl/run.

## P1.15 Type observation facts

**Purpose:** remove untyped side-channel for known facts.

**Files:**
- `internal/model/model.go`
- `internal/probe/*`
- `internal/oracles/*`
- `internal/pass/*`
- `internal/run/*`

**Exact changes:**
1. Add typed fields to `Observation`:
   - `TextSample string \`json:"text_sample,omitempty"\``
   - `OverflowX bool \`json:"overflow_x,omitempty"\``
   - `ScrollWidth int \`json:"scroll_width,omitempty"\``
   - `ViewportWidth int \`json:"viewport_width,omitempty"\``
   - `UploadError string \`json:"upload_error,omitempty"\``
   - `PopupURLs []string \`json:"popup_urls,omitempty"\``
   - `Revealed []Element \`json:"revealed,omitempty"\``
   - `RequestedURL string \`json:"requested_url,omitempty"\``
2. Keep `Extra` for unknown/debug-only values but stop reading known keys from it.
3. Update all producers/consumers.
4. Add compile-time coverage by removing old map key reads.

**Tests:**
- Update unit tests.
- `go test ./...`

**DoD:**
- [ ] No code reads known typed facts from `Extra`.
- [ ] Existing reports keep same meaning.

## P1.16 Remove run/check finding duplication

**Purpose:** keep run/check aligned.

**Files:**
- `internal/pass/pass.go`
- `internal/check/check.go`
- `internal/run/runner.go`

**Exact changes:**
1. Add `pass.DeeplinkFinding(requested, final, pageURL string) (model.Finding, bool)`.
2. Add `pass.AuthRedirectFinding(requested, final, pageURL string, status int) (model.Finding, bool)`.
3. Use helpers in both run and check.
4. Visual finding construction moves to `internal/visual/finding.go` helper used by run/check.

**Tests:**
- Unit tests for helpers.
- Existing mcp-smoke and canary pass.

**DoD:**
- [ ] No duplicated E_NOT_DEEPLINKABLE/E_AUTH_REDIRECT construction outside helper.

## P1.17 Split CLI command handlers

**Purpose:** reduce cmd monolith.

**Files:**
- `cmd/afford/main.go`
- `cmd/afford/run.go` (new)
- `cmd/afford/mcp_cmd.go` (new)
- `cmd/afford/validate.go` (new)
- `cmd/afford/doctor.go` (new)

**Exact changes:**
1. Move command functions into files in package `main`.
2. No behavior changes.

**DoD:**
- [ ] `go test ./cmd/...` and build pass.

## P1.18 First-class observability

**Purpose:** diagnose slowness in CI.

**Files:**
- `internal/run/*`
- `internal/model/model.go`
- `internal/report/*`
- docs

**Exact changes:**
1. Add `Summary.PhaseMS map[string]int64` with keys: `wait`, `auth`, `crawl`, `viewport_pass`, `role_pass`, `gate`, `report`.
2. Add `Summary.AuditMS map[string]int64` optional: `axe`, `keyboard`, `visual`.
3. Add `--debug-timings` flag to print phase timings to stderr.
4. Keep `AFFORD_DEBUG` behavior.

**Tests:**
- Summary JSON contains phase_ms keys.

**DoD:**
- [ ] CI can see where time went from summary.json.

## P1.19 Centralize safety/host policy

**Purpose:** avoid split policy surface.

**Files:**
- `internal/config/policy.go` (new)
- `internal/check/check.go`
- `internal/mcpserver/mcpserver.go`
- `internal/run/runner.go`

**Exact changes:**
1. Add `config.Policy` methods:
   - `AllowsHost(rawURL string) bool`
   - `AllowsMutation(host string) bool`
   - `AllowsDestructive(kind string) bool` (wrap existing).
2. Use in check and mcp server.
3. Add parity tests: same URL/host decision for run/check/mcp.

**DoD:**
- [ ] One host-allowlist implementation.
- [ ] Parity tests pass.

---

## 4. P2 — Scale

## P2.1 Probe parallelism within page (safe mode)

**Purpose:** major perf win after P1.1.

**Files:**
- `internal/run/probe.go`
- `internal/config/config.go`

**Exact changes:**
1. Add `Limits.ProbeConcurrency int \`toml:"probe_concurrency"\`` default `1` (preserve current behavior).
2. CI-standard profile sets `2`; ci-smoke sets `2`.
3. When >1, probe controls using worker pool contexts/pages in parallel, each with fresh load. Collect findings then append in deterministic order by control idx.
4. Keep form/validation sweep serial (mutates same page/form state).

**Tests:**
- Race test.
- Deterministic output ordering test.

**DoD:**
- [ ] Parallel mode produces same finding set for fixture.
- [ ] Default remains serial.

## P2.2 Diff-targeted scans

**Purpose:** reduce PR cost.

**Files:**
- `cmd/afford/main.go`
- `internal/config/config.go`
- `internal/routes/*`
- docs

**Exact changes:**
1. Add flags/config:
   - `--changed-routes-file` (newline-delimited paths/URLs)
   - `--max-routes-from-diff` default 50
2. Read file, normalize to in-scope URLs, enqueue before crawl as depth 0/1.
3. If file provided and `--profile ci-smoke`, do not crawl beyond changed routes unless `--discover` is set.

**Tests:**
- Only listed routes visited.

**DoD:**
- [ ] Changed-routes file limits crawl.

## P2.3 Resume/checkpoint

**Purpose:** recover long runs.

**Files:**
- `internal/store/*`
- `internal/run/*`
- `cmd/afford/main.go`

**Exact changes:**
1. Write `checkpoint.json` every 10 pages with visited set, frontier, counters.
2. Add `afford resume --run <dir>`.
3. Resume loads checkpoint and continues with same config snapshot (`run.json`).

**Tests:**
- Interrupted run can resume and final report contains both pages.

**DoD:**
- [ ] Resume command works.

## P2.4 Form/upload extensibility

**Purpose:** improve real workflow coverage.

**Files:**
- `internal/config/config.go`
- `internal/payloads/*`
- `internal/probe/*`
- docs

**Exact changes:**
1. Add config `fields.by_name` and `fields.by_selector` with explicit value lists.
2. Add `uploads.by_selector`.
3. Add scripted pre-probe action hooks per route (JSON/TOML table) with fixed actions: click, fill, wait_for.
4. No JS eval hooks.

**DoD:**
- [ ] Named field overrides used in tests.

## P2.5 Sharding

**Purpose:** scale large apps.

**Files:**
- `internal/config/config.go`
- `internal/run/*`
- `cmd/afford/main.go`
- `internal/report/merge.go` (new)

**Exact changes:**
1. Add `--shard-index` and `--shard-total`.
2. Deterministic shard assignment by hash of normalized URL.
3. Add `afford merge --runs a,b,c --out merged`.

**DoD:**
- [ ] Two shards cover disjoint URL sets; merge combines reports.

## P2.6 Modern auth bootstrap

**Purpose:** real CI auth.

**Files:**
- `internal/auth/*`
- docs

**Exact changes:**
1. Add `auth.mode=script`.
2. Script receives env `AFFORD_BASE_URL`, `AFFORD_LOGIN_URL`, `AFFORD_STORAGE_STATE`.
3. Script must write storage state path; afford verifies file exists.

**DoD:**
- [ ] Script auth works in fixture test.

## P2.7 Network control

**Purpose:** deterministic CI.

**Files:**
- `internal/config/config.go`
- `internal/browser/browser.go`

**Exact changes:**
1. Add `run.proxy`, `run.ignore_https_errors` (default true, current behavior), `run.block_hosts`, `run.extra_headers` already exists in auth; add run-level headers.
2. Apply in context creation.

**DoD:**
- [ ] Blocked host requests not emitted.

## P2.8 CI-oriented MCP jobs

**Purpose:** avoid blocking MCP calls.

**Files:**
- `internal/mcpserver/*`
- docs

**Exact changes:**
1. Add tools `start_crawl`, `get_job`, `cancel_job`.
2. Keep existing `crawl_site` synchronous for compatibility.
3. Jobs run in background goroutine with stored status/result.

**DoD:**
- [ ] start/get/cancel works in mcp smoke.

## P2.9 Stream store/report/gate

**Purpose:** scale memory.

**Files:**
- `internal/store/*`
- `internal/report/*`
- `internal/gate/*`

**Exact changes:**
1. Keep JSONL as source of truth.
2. Stream JSON/SARIF/JUnit writing from iterators.
3. Gate reads findings stream but still needs baseline/suppression maps in memory (small).

**DoD:**
- [ ] Large run does not require all findings duplicated in multiple slices.

---

## 5. Release/CI Process Changes

## P0.6 + Process

**Exact CI policy:**
- PR/default: `make vet && make test && make mcp-smoke && make canary-smoke`
- Nightly: full `make canary`
- Release: full `make ci` equivalent including full canary and mcp-smoke

**DoD:**
- [ ] `ci.toml` tiers reflect this.
- [ ] Docs reflect this.

---

## 6. Documentation Deliverables (must be updated as steps land)

- `docs/ci.md` — CI smoke profile, wait flags, fail-on-incomplete, doctor/validate, artifact list, GH Actions recipe.
- `docs/user-guide.md` — all new config keys/flags/defaults.
- `docs/architecture.md` — worker pool, queue, pipeline stages, observability.
- `docs/mcp.md` — any MCP job tools or behavior changes.
- `README.md` — quickstart CI smoke command.

DoD for docs in each PR:
- [ ] Every new flag/config key has name, type, default, and example.
- [ ] Removed/changed behavior is called out.

---

## 7. Suggested Implementation Order

1. P0.3 (timeout/incomplete, ctx plumbing) — safety/CI correctness.
2. P0.5 (counters) — low risk.
3. P0.4 (profiles) — enables fast path.
4. P0.2 (wait-for-url) — CI usability.
5. P0.1/P0.7 (summary/artifacts/output) — CI integration.
6. P0.8/P0.9 (validate/doctor/docs) — onboarding.
7. P0.6 (canary split) — developer/CI loop.
8. P1.3/P1.4/P1.5/P1.6 (performance) — speed.
9. P1.1/P1.2 (pool/queue) — throughput.
10. P1.7-P1.19 — stability/design cleanup.
11. P2 — scale.

This order keeps the tool safe and CI-usable before deep refactors.