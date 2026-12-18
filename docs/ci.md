# Running afford in CI

afford is designed to sit after your unit tests and before you call a deploy good.
The contract is the exit code plus the artifacts, never log scraping.

## Fast PR gate, nightly full gate

| target | what it runs | typical use |
|---|---|---|
| `make canary-smoke` | small fixture slice, `ci-smoke` profile, core defects + artifact contract | every PR |
| `make canary` | full fixture crawl with every planted defect | nightly / release (`llocal-ci --tier e2e`) |
| `make mcp-smoke` | JSON-RPC over stdio against the shipped binary | every PR |

Local CI (`llocal-ci`) gates live in `ci.toml`. The default tier includes
`canary-smoke`; the full `canary` gate is `tier = "e2e"`.

Every gate declares a `falsify` mutation. `require_falsification = true` refuses a
gate nobody has watched fail.

## Profiles

Use a profile instead of hand-tuning budgets, then override only what you need:

```sh
afford run --profile ci-smoke --config afford.toml
afford run --profile ci-standard --config afford.toml
```

- `thorough` — current defaults; maximum coverage.
- `ci-standard` — 100 pages, depth 3, concurrency 6, shorter settle, keyboard cap 60.
- `ci-smoke` — 25 pages, depth 2, concurrency 6, no a11y/keyboard/scroll capture,
  short settle, fails on incomplete by default.

Explicit CLI flags always override the profile.

## GitHub Actions example

```yaml
name: afford
on: [pull_request]
jobs:
  afford:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.27"
      - name: Install browser and system deps
        run: |
          go build -o bin/afford ./cmd/afford
          ./bin/afford install
          npx --yes playwright install-deps chromium
      - name: Validate configuration
        run: ./bin/afford validate --config afford.toml --profile ci-smoke
      - name: Check the preview
        env:
          AFFORD_USERNAME: ${{ secrets.AFFORD_USERNAME }}
          AFFORD_PASSWORD: ${{ secrets.AFFORD_PASSWORD }}
        run: |
          ./bin/afford run --config afford.toml --profile ci-smoke \
            --wait-timeout 120 --no-prompt --fail-on critical --fail-on-incomplete \
            --out artifacts/afford --print-summary-json
      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: afford
          path: artifacts/afford
```

## Container recipe

Pin the Playwright image to the browser build Playwright-Go expects, then copy the
binary in:

```dockerfile
FROM mcr.microsoft.com/playwright:v1.55.0-jammy
WORKDIR /app
COPY bin/afford /usr/local/bin/afford
ENTRYPOINT ["afford"]
```

The system image is what makes rendering and visual baselines reproducible; a
Chromium baseline must not be compared against a WebKit render. `run.browser` is
part of the baseline key.

## Diagnose before you crawl

```sh
afford validate --config afford.toml --profile ci-smoke
afford doctor --config afford.toml --profile ci-smoke
```

`validate` checks the config, profile, URL and mutation guard. `doctor` launches
the browser, checks the app over HTTP and verifies the output directory is
writable. Both exit non-zero on failure and never prompt.

## Wait for the preview deployment

```sh
afford run --config afford.toml --profile ci-smoke \
  --wait-timeout 120 --wait-interval-ms 1000 \
  --wait-for-url "$PREVIEW_URL/health" \
  --no-prompt --fail-on critical --fail-on-incomplete \
  --out artifacts/afford --print-summary-json
```

The app is polled before the browser starts. A response below HTTP 500 counts as
ready; 5xx and connection failures are retried until the timeout. Failure exits 3
before the browser starts.

## Exit codes

| code | meaning | what CI should do |
|---|---|---|
| 0 | clean | proceed |
| 1 | findings at or above `--fail-on` | fail the job, publish the report |
| 2 | bad flags or config | fail fast; the tool did not run |
| 3 | run could not complete | fail; check browser install, credentials, app readiness, timeout or incomplete coverage |

A zero-page run exits 3. A deadline timeout exits 3 after writing artifacts. With
`--fail-on-incomplete`, a run that hit a page/depth budget also exits 3.

## Artifacts

Under `.afford/runs/<run-id>/`:

- `report.html`, `report.json`, `summary.json`
- `summary.md`
- `junit.xml`
- `results.sarif`
- `run.jsonl`
- `screenshots/`
- `github-annotations.txt` when `--github-annotations` is set

At the artifact root:

- `.afford/latest.json` — stable pointer to the newest run
- `.afford/latest` — symlink to the newest run directory where supported
- `.afford/history.jsonl` — one line per run and its movement

## Capture-only gate

When interaction is not possible (production, no mutation grants, a very large
app), `--read-only` keeps the crawl and every page-level check but skips control
probes, input sweeps, form submission and the role pass:

```sh
afford run --config afford.toml --profile ci-smoke --read-only \
  --no-prompt --fail-on critical --fail-on-incomplete --out artifacts/afford
```

It still reports HTTP errors, console and page errors, blank/error renders,
overflow, leaked text, broken images, axe and keyboard findings, dead links
reached by navigation, and screenshots. It reports zero controls/forms probed
and records `read-only: controls not probed`.

Probe planning is on by default: a repeated equivalent link is HTTP-verified
instead of clicked again. On the canary fixture at a 12-page budget this cut
action probes from 180 to 40 (140 deduplicated, 150 HTTP checks) with the full
canary still finding 29/29 planted defects. Disable it with
`--no-dedupe-links` when every page instance must be clicked.

Measured on the canary fixture with a 12-page budget (`scripts/bench_readonly.sh`):

| mode | wall | pages | controls | forms | findings |
|---|---|---|---|---|---|
| probe | 18.8s | 12 | 180 | 4 | 24 |
| read-only | 3.0s | 12 | 0 | 0 | 8 |

That is about 6x on this fixture; the remaining findings are the capture-level
ones. The gap grows with controls per page, because each probe costs a fresh
load.

## Agent observation after a run

```sh
afford serve --out artifacts/afford
```

The printed URL is a read-only, tokenized guide. It exposes run summaries,
`run.jsonl` by byte offset, a long-poll `wait`, and screenshots. It never starts
a browser or mutates a run. Each run also writes `agent.md` beside its report.

## Machine-readable console output

```sh
afford run --format json ...
# or, while keeping the human summary:
afford run --print-summary-json ...
```

The object is `{"exit_code":N,"run_id":"...","run_dir":"...","summary":{...}}`.

## CI-safe settings

- `--no-prompt` makes a missing credential a hard failure instead of a hang.
- `--timeout` is a wall clock, not a per-page budget.
- `--fail-on never` is for the tool's own canary, never for an application.
- Against production, use `--no-submit` and a low `--max-pages`; still expect GETs
  and link checks.
- Deletion and other irreversible actions stay off unless granted.

## Sharding and merging

```sh
afford run --shard-index 0 --shard-total 2 --profile ci-standard ...
afford run --shard-index 1 --shard-total 2 --profile ci-standard ...
afford merge --runs runs/a,runs/b --out artifacts/afford
```

Shard assignment is deterministic by URL hash, so two shards cover disjoint URL
sets. `merge` writes a combined report and recalculates counts from the merged
findings.
