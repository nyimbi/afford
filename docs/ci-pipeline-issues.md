# CI Pipeline Readiness — Performance, Functionality, Capability, Design, and Architecture Issues

This document records the current gaps that make `afford` slow and not yet dependable as a CI pipeline gate. It is grounded in the current tree (`README.md`, `docs/architecture.md`, `docs/ci.md`, `ci.toml`, `cmd/afford/main.go`, `internal/{run,probe,browser,pass,oracles,audit,config,check,mcpserver,model,gate,store,report,visual}`) and the canary gate (`scripts/canary.sh`).

## Summary

afford's core model is sound for CI: a deterministic finding catalogue (`internal/model`), pure oracles, shared run/check capture (`internal/pass`), gating/baseline/suppression (`internal/gate`), JUnit/SARIF/JSON/Markdown/HTML reports, and explicit exit codes with zero-page/auth-wall guards.

The main blockers to practical CI use are:

- **Runtime cost**: sequential fresh-load probing plus conservative settle/scroll/audits, with a full canary that is ~48 minutes.
- **Operational gaps**: no CI profile, no app-readiness wait, timeout does not fully cancel in-flight work, no doctor/image, and incomplete-run handling can be ambiguous.
- **Scale gaps**: no sharding, resume/checkpoint, or diff-targeted scans.

## 1. Performance

| Issue | Evidence | Impact | Resolution / expansion |
|---|---|---|---|
| Sequential probe model: one fresh navigation per control | `internal/run/runner.go` `probeControls()` loops controls serially. Each probe goes through `pass.Control()` -> `probe.ProbeControl()` -> `ResetForProbe()` (full nav + settle), locate, act, `SettleAction()`. Confirm reprobes suspect findings (`pass.Control`, `run.confirm=true` by default). | Cost scales as `pages * controls * (nav + settle)`. This dominates runtime. | Add bounded per-page probe parallelism with isolated contexts/pages; batch low-risk read-only checks; cache by route template + control fingerprint where safe; make confirm opt-in per severity/code or cap reprobes; emit per-run phase timing breakdown. |
| Settle is wait-heavy by design | `internal/browser/browser.go` `settleHeuristic()` waits for load, then network idle up to `min(2500, settle_ms)` (default `settle_ms=1200`), then polls node-count stability with `QuietMS` sleep (default 350ms) up to 10 polls. `ScrollToLoad()` sleeps 250ms/step and waits network idle up to `min(1500, settle_ms)` per step (default 5 steps). `SettleAction()` polls every 100ms up to 10 times (1s). | ~0.35–2s+ idle tax per load; capture can add seconds of scroll/network-idle waiting; fast local apps still pay floors. | Adaptive settle (return early on stable DOM + no pending relevant requests), lower CI defaults, separate smoke settle profile, skip scroll-to-load unless lazy content is detected or explicitly enabled per route, make network-idle wait opt-in, record settle-wait metrics. |
| Capture pass is expensive before probing | `probe.Reset()` (capture) always scrolls-to-load (`reset(..., scroll=true)`). `visit()` always screenshots; with visual enabled it takes a second screenshot after a 400ms sleep for stability. `pass.Capture()` runs rendered-text/image/rejection/axe/keyboard audits per page. | Every visited page pays scroll + audits + screenshot I/O. | Lazy/conditional audits (by profile, template, or changed/failed pages), disable scroll-to-load in smoke mode, skip stability shot unless visual comparison is active, reuse one DOM snapshot across audits. |
| Keyboard and axe audits scale with page complexity | `internal/audit/keyboard.go` presses Tab up to `len(wanted)+8` (cap 120) with Playwright round-trips per keypress. `audit.Axe()` runs per page when `run.a11y` is enabled. | Large pages become slow; keyboard pass is serialized browser interaction. | Cap/stratify keyboard audit, run on representative templates/viewports, cache axe results per template fingerprint, run axe/keyboard as budgeted passes, add a fast/CI profile. |
| Limited cross-page parallelism and wave barrier | `Limits.Concurrency` defaults to 3 (`config.Default()`). `Runner.crawl()` uses BFS waves and waits for the whole wave. Viewport/role passes use `parallelPages()` but each creates a fresh context/page and does a full load. | Underutilizes CI runners; one slow page stalls a wave. | Work-stealing queue instead of wave barrier, higher CI concurrency, reuse worker contexts with safe reset, parallelize independent probes on isolated pages/contexts. |
| Context-per-visit overhead / docs mismatch | `visitIsolated()` creates and closes a new browser context per URL (`newContext()` each attempt). `docs/architecture.md` states “one context per worker”. | Context creation and storage-state rehydration per page add overhead; code and architecture doc disagree. | Pool/reuse worker contexts (clear state between visits or recreate only on auth refresh), align code/docs. |
| Duplicate expensive work | `Locate()` re-scans the DOM after reload (`discover.Scan`) per probe. `SweepInputs()` does its own `Reset()` and locates each input. Forms probe modes sequentially. Visual compare reads files and computes pixel diffs. | Repeated full DOM scans and loads. | Index controls once per fresh load, keep locator handles where stable, avoid rescans when page is unchanged, share scan results across sweep/form setup. |
| No incremental/cached run | No changed-route detection, no persisted DOM/control fingerprints for skip, no artifact reuse except visual baselines. `history.jsonl` records summaries only. | CI rechecks everything on every run. | Add `--since`/git-diff route targeting, content-hash/template cache, “smoke changed routes + critical flows” mode, resumable/partial-run checkpoint. |
| Canary proves the slowness | `ci.toml` gives canary `timeout = 5400` and notes ~48 minutes / historical crawl measurements. `docs/ci.md` states ~48 minutes. | Default `llocal-ci` / `make ci` is not PR-CI-friendly. | Split fast canary (core invariants) from full canary (nightly), profile and budget by phase, add a performance budget gate. |

## 2. Functionality

| Issue | Evidence | Impact | Resolution / expansion |
|---|---|---|---|
| Global timeout does not interrupt in-flight page work | `cmdRun` sets `context.WithTimeout`; `Runner.crawl()` checks `r.ctx.Err()` between waves only. `probeControls()`, `sweep()`, and `probeForms()` loops do not check ctx. Playwright calls have their own timeouts but loops can continue. | CI runs may overrun wall clock or hang after timeout. | Thread ctx through probe/sweep/form loops and browser operations; cancel Playwright contexts on deadline; return partial report with explicit timeout cause. |
| Auth refresh is bounded but coarse | `refreshSession()` allows at most 3 re-logins total (`refreshes >= 3`). `wantReauth()` only retries after prior success. No per-role/per-worker session health strategy. | Long runs can degrade into unauthenticated coverage or miss pages after session churn. | Per-worker session refresh, configurable limit/backoff, detect 401/403 auth-loss signals, expose re-auth metrics in summary. |
| Summary counters are partly misleading | `stats.controlsSkipped` exists in stats/summary but is not incremented; skips are recorded in `skipped`/`notTested` maps. | Metrics can mislead CI triage. | Audit counters against definitions; add tests for summary accounting; expose probed/reprobed/confirmed/unconfirmed separately. |
| Popup capture is polling-based and best-effort | `probe.capturePopups()` polls `bctx.Pages()` after action, binds collector after the page exists, then closes popups. | Early console output and fast-closing popups can be missed. | Context-level popup listener with bounded queue (mind Playwright listener lifecycle), capture early lifecycle events, add configurable popup interaction. |
| Keyboard audit has heuristic limits | Budget capped at 120; opaque iframe handling returns/continues; trap detection is based on repeat/cycle heuristics. | False negatives/positives on complex widgets. | Widget-aware focus scope rules, dialog/tabpanel semantics, configurable budgets, capture trace when trap suspected. |
| Axe integration needs explicit version/profile control | `pass.Capture()` calls `audit.Axe()` and `sources/` bundles axe-core. | Rule/version/config drift risk; hard to tune performance. | Pin/report axe version in output, allow rule set/profile selection, cache injected script. |
| Link checking is mostly observational | `auditLinks()` records non-followed links only; dead-link findings come from clicked link navigation/popup status, not comprehensive link validation. | Unclicked/unreachable links may be under-reported. | Add optional budgeted HEAD/GET link checker (origin-scoped), distinguish “clicked dead” vs “checked dead”. |
| Form/upload coverage is heuristic | Synthetic values/files (`uploads.Resolve()`), submit modes are empty-required/valid only; no per-field fixture DSL beyond config mapping. | Misses real workflows and can be noisy on strict apps. | Field override DSL, scripted actions/steps, fixture datasets, request/response contract hooks. |
| Visual mode is environment-sensitive | Docs note baselines are platform/browser specific; stability check uses a 400ms two-capture heuristic. | CI flakes across OS/fonts/renderers. | Include browser/platform/font-pack hash in baseline key, provide Dockerized renderer profile, add ignore regions/mask presets, use anti-aliasing-tolerant diff defaults for CI. |
| Partial-run behavior is ambiguous | Timeout marks remaining frontier as not tested and sets `gate.Options.Partial=true`; exit code reflects findings found so far. A clean partial run may still pass unless other guards trigger. | CI could pass on incomplete scan. | Add `--fail-on-incomplete` / exit 3 when budget/timeout is hit; mark summary `partial=true`; support required minimum coverage thresholds. |

## 3. Capability Gaps (CI)

| Gap | Why it matters in CI | Expansion |
|---|---|---|
| No app-readiness / retry gate | `docs/ci.md` expects a running app; there is no `--wait-for-url` / `--wait-timeout`. | Add startup wait, healthcheck, exponential retry before run. |
| No CI profiles/presets | Defaults are thorough/heavy (`max_pages=200`, standard depth, a11y+keyboard+scroll+confirm, 900s timeout). | Add `--profile ci-smoke|ci-standard|ci-deep` with tuned budgets/timeouts. |
| No sharding / distributed mode | Large apps cannot split across CI workers. | Deterministic URL partitioning and mergeable run artifacts. |
| No resume/checkpoint | Timeout/failure loses remaining crawl progress. | Persist frontier/visited state; add `afford resume`. |
| No diff-targeted scan | PRs pay full-crawl cost. | Route map from git diff/build manifest; prioritize impacted templates. |
| No modern auth bootstrap helpers | Form/basic/bearer/storage only; no OIDC/OAuth scripted flow/MFA hook. | Pluggable auth script/hook, Playwright scriptlet, headed login capture command. |
| No network control | No proxy/CA config, request mocking/blocking/throttling controls. | Proxy/CA env support, block third-party noise, deterministic fixture mode. |
| Limited CI reporting integrations | JUnit/SARIF/JSON/MD exist, but no annotations, no GitHub/GitLab-specific output, no stable latest pointer. | `latest/` or `summary.json` pointer, PR comment formatter, SARIF metadata quality checks, concise stdout machine summary. |
| No config lint/dry-run | Misconfig is discovered at run time. | `afford validate-config`, `--dry-run` (scope/auth/url resolution only). |
| MCP is not CI-oriented | Server is useful for agents but serialized; long crawl blocks calls. | Async job IDs/progress events, cancellation, read-only defaults for CI agent use. |

## 4. Design Issues

| Issue | Evidence | Impact | Resolution |
|---|---|---|---|
| Runner owns too much | `internal/run/runner.go` and `internal/run/extras.go` handle crawl, auth refresh, probing, sweeps, forms, visual, roles, orphans, stats, and summary. | Hard to reason about performance and add CI features safely. | Split into pipeline stages (discover/capture/probe/audit/visual/gate/report) with explicit interfaces and per-stage metrics. |
| Untyped observation side-channel | `model.Observation.Extra map[string]any` carries text sample, overflow, revealed controls, upload errors, popup URLs, etc. | Fragile contracts; easy regressions. | Use typed observation fields/sub-structs for known facts; keep extension map only for optional debug data. |
| Duplicate orchestration in run/check | Both emit some findings directly (`E_AUTH_REDIRECT`, `E_NOT_DEEPLINKABLE`, visual findings) while sharing `pass`. | Drift risk. | Move page/control finding construction into `pass`/oracles helpers; keep run/check as transport/orchestration only. |
| CLI monolith | `cmd/afford/main.go` contains command parsing, run wiring, and report writing. | Harder to test CI behaviors. | Extract command handlers/packages; add golden tests for CLI outputs/exit codes. |
| Defaults optimized for thoroughness, not CI | Defaults enable confirm/a11y/keyboard/scroll and use 200 pages / 900s timeout. | Slow first CI experience. | Provide explicit thorough vs CI-smoke defaults; print active profile/budget at start. |
| No first-class observability | Only `AFFORD_DEBUG` stderr prints. | Hard to diagnose slowness in CI. | Structured logs, phase timers, per-page/probe counters, optional trace/export. |

## 5. Architecture Issues

| Issue | Evidence | Impact | Resolution |
|---|---|---|---|
| Browser lifecycle is not pooled | New context per visit; no worker-context reuse strategy; cleanup is only host close. | Resource churn and avoidable slowdown. | Worker-owned context pool with reset policy; periodic context recycle; measure memory. |
| Event collector/listener lifecycle is leaky by construction | `Collector.Bind()` attaches listeners with no detach (popup limitation noted in architecture). | Leak risk for long-lived pages/contexts. | Scope collectors to page lifetime; explicit unbind or one-shot collector objects. |
| Scan/locate protocol is expensive and stringly | DOM is scanned via JS eval and re-scanned to locate by fingerprint; selector uses stamped idx. | CPU/latency overhead; brittle on dynamic DOM. | Stable element handles where possible, incremental scan diff, avoid full rescan on probe when unchanged. |
| Linear in-memory store/report | `store` keeps slices/maps and merges in memory; JSONL replay reads all. | Fine now, but limits large CI crawls/shards. | Stream report generation, chunked findings, external merge step for shards. |
| Gate/report coupling to full snapshot | `finish()` snapshots all findings/pages, gates, then rewrites store findings. | Extra memory/copies; harder to stream. | Gate incrementally or as a post-processing pass over JSONL. |
| Policy/safety surface is split across config, CLI, MCP | MCP has its own flags/allowlist logic; runner/check both enforce some rules. | Easy to miss a case. | Central capability/policy object used by CLI/MCP/run/check alike; add parity tests. |
| Platform dependency for visual/a11y/browser | Playwright browsers, font rendering, embedded axe-core. | CI reproducibility pain. | Official CI image, pinned browser/axe versions, `afford doctor`. |

## CI Pipeline Readiness (Prioritized)

### P0 — blockers for practical CI

- Add `--profile ci-smoke` (low budgets: max pages/depth/controls, a11y/keyboard off or sampled, scroll off, confirm off, short settle) and a `--fail-on-incomplete` / timeout-exit policy.
- Add app readiness wait (`--wait-for-url`, `--wait-timeout`) and clear nonzero diagnostics.
- Make timeout actually cancel/stop probes (ctx-aware loops) and always emit partial artifacts + `summary.partial`.
- Publish a slim/fast canary target for PRs; keep the full canary nightly (48 minutes is not PR-viable).
- Provide an official Playwright CI setup recipe/image and `afford doctor` (browser installed, config valid, base URL reachable).

### P1 — efficient and stable

- Reduce settle/scroll defaults under CI profile; instrument phase timings.
- Fix context reuse/pooling mismatch; cap/protect keyboard and axe cost.
- Add coverage thresholds (`--min-pages`, fail if auth wall/zero useful probes).
- Add stable artifact pointers (`latest/`, `summary.json` stdout) and SARIF quality checks.

### P2 — scale

- Sharding + merged reports, resume/checkpoint, diff-targeted scans.
- Auth/script extensibility, network controls, richer integration outputs.

## Notes

- The existing CI contract is good: exit codes (`0/1/2/3`), JUnit/SARIF/JSON artifacts, and “artifacts written before exit code is decided” (`docs/ci.md`). The work is to make that contract fast and operationally reliable.
- The most valuable first performance win is reducing per-control cost (fresh-nav/settle/confirm) and adding a CI profile; the most valuable first CI reliability win is readiness wait + strict incomplete handling.
