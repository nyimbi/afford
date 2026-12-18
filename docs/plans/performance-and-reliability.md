# Plan: performance and reliability

Spec: `docs/specs/performance-and-reliability.md`.

## Tranche 1 — read-only mode

Files:
- `internal/config/config.go`
- `internal/config/config_test.go`
- `cmd/afford/run.go`
- `internal/model/model.go`
- `internal/run/summary.go`
- `internal/run/visit.go`
- `internal/run/runner_test.go`
- `cmd/afford/cli_test.go`

APIs:
- `RunConfig.ReadOnly bool`
- `Summary.ReadOnly bool`
- CLI `--read-only`.
- In `visit`, after capture and link discovery, if read-only: add not-tested note
  and return before `probeControls`, `sweep`, `probeForms`.
- In `rolePass`, if read-only: add not-tested note and return.
- `summary()` carries `ReadOnly`.

Tests:
- config/CLI parse.
- `TestReadOnlyRunSkipsProbes` uses the existing browser fixture and asserts
  `ControlsProbed == 0`, `FormsProbed == 0`, pages > 0, note present.
- `TestFailOnIncompleteReadOnly` (existing incomplete test can use read-only).

DoD: targeted tests pass.

## Tranche 2 — benchmark

- Add `scripts/bench_readonly.sh` (not a gate) that starts the canary fixture,
  runs the same page budget with and without `--read-only`, prints wall time,
  pages, controls and findings.
- Record measured ratios in `docs/ci.md`.

DoD: script runs and output is quoted in the final evidence.

## Tranche 3 — docs and reliability checks

- README, user guide, CI, architecture: read-only semantics, counters, where it
  is appropriate.
- Re-run `go test ./...`, race, `llocal-ci --tier default --trust`, canary.

## Plan reviews

### Review 1

- Put the skip after link discovery, not before capture, so read-only still
  crawls and reports.
- Put role-pass skip in `rolePass`, not validation, so read-only works with a
  config that has profiles.
- Added `Summary.ReadOnly` so CI can prove which mode produced a report.

### Review 2

- Benchmark script is not a CI gate: it needs a live server and wall time is
  noisy. The gate remains canary-smoke/full canary.
- The benchmark uses identical budgets, so the comparison is honest.
- No caching was added; caching risks stale evidence and is not needed for the
  measured win.
