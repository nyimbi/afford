# Spec: performance and reliability

Status: implemented. Final, reviewed twice.
Measured: 18.8s probe vs 3.0s read-only on the canary fixture, 12 pages (~6x);
findings 24 vs 8, all remaining ones capture-level.

## 1. Goal

Make the common CI path dramatically faster without weakening evidence or the
exit-code contract, and make its reliability measurable rather than asserted.

"100x" is not a blanket claim. The target is:

- capture-only runs: 10-100x faster than the current probe-everything path on
  probe-heavy apps;
- normal runs: 2-10x faster from existing profiles, route targeting, pooling and
  parallelism;
- every speedup measured on the canary fixture, not inferred.

## 2. Non-goals

- Making an action-probing run as fast as a capture-only run. A probe requires a
  fresh load; that is the product.
- Removing findings to make the clock look better.
- Caching results across runs in a way that can hide a regression.
- A new test framework, browser engine, or database.

## 3. Requirements

### FR1 — read-only capture mode

New `[run] read_only` and CLI `--read-only`.

A read-only run:

- crawls links and captures every reachable page;
- runs capture oracles (HTTP status, console/page errors, blank/error render,
  overflow, text/image audits when enabled, axe/keyboard when enabled);
- takes screenshots and visual baselines when enabled;
- does **not** probe controls, fill/sweep inputs, submit forms, click
  destructive controls, or run the role pass;
- records `read-only: controls not probed` in `not_tested`;
- reports control/form/probe counters as zero;
- keeps auth, link scope, page budgets, deadline, history, baseline, suppression,
  SARIF, JUnit and exit codes unchanged.

### FR2 — fast CI profile

`ci-smoke` plus `--read-only` is the recommended capture gate. No new profile is
required; the mode is orthogonal to budget profiles.

### FR3 — reliability

- A zero-page run still exits 3.
- A read-only run that hits the page/depth budget still reports partial coverage.
- The deadline still stops crawling and writes artifacts.
- A mid-run auth wall still produces `E_AUTH_WALL` or `E_AUTH_REDIRECT` as before.
- Link discovery is unchanged; capture findings remain attributable.

### FR4 — measurement

Record, in docs and the final report:

- canary capture-only wall time with `--read-only`, screenshots off and on;
- canary probe-everything wall time for comparison;
- pages visited and findings found in both, so speed is not bought by silently
  doing less.

## 4. Acceptance criteria

1. `afford run --read-only` probes zero controls and zero forms.
2. It still visits pages, discovers links and writes a report.
3. `not_tested` contains `read-only: controls not probed`.
4. `summary.json` records `read_only: true`.
5. A page-budget-limited read-only run still exits 3 with
   `--fail-on-incomplete`.
6. `llocal-ci --tier default --trust` and `make canary` pass.
7. A measured capture-only run on the canary fixture is at least 5x faster and
   does not lose capture findings; the report states the actual ratio.

## 5. Spec reviews

### Review 1

- Reframed "100x" as mode-specific and measured; a blanket claim would be false.
- Added counters and `not_tested` requirements so speed cannot hide skipped work.
- Kept auth, zero-page, timeout and baseline semantics, which are the reliability
  contract.

### Review 2

- Made read-only orthogonal to profiles; one mode, no profile matrix.
- Explicitly kept role pass off in read-only, because role login mutates session
  state and is not observation-only.
- Added measurement of findings, not just time, so the faster mode is comparable.

## 6. Implementation note

Read-only mode is implemented (`[run] read_only`, `--read-only`). Measured on
the canary fixture at a 12-page budget: 18.8s full probe vs 3.0s read-only,
with the same 12 pages and only page-level findings remaining.
