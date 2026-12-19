# afford

**Automated verification for the buttons that do nothing.**

afford drives a real browser through your running web app, uses every control it
can reach, and reports the ones that break: the button with no handler, the link
that 404s, the form whose submit throws, the image that never loads, the menu the
keyboard cannot reach. One run gives you an HTML report with a screenshot of every
page, JSON, JUnit, SARIF, and an exit code CI can gate on.

```sh
go install github.com/nyimbi/afford/cmd/afford@latest
afford install                              # once: fetch the Playwright browsers
afford init --base-url http://localhost:3000
afford validate --config afford.toml        # config, profile, URL, mutation guard
afford doctor --config afford.toml          # browser, app and output checks
afford run --config afford.toml
afford run --profile ci-smoke --config afford.toml   # fast PR gate
afford run --read-only --config afford.toml           # capture + crawl, no probing
afford run --attach-cdp http://127.0.0.1:9222 --read-only  # reuse a signed-in Chrome
afford serve --out .afford                  # read-only HTTP view for agents
afford resume --run .afford/runs/<run-id>    # continue an interrupted run
afford merge --runs a,b --out .afford        # combine sharded runs
```

Prebuilt binaries for Linux (x86-64, arm64), macOS (Intel, Apple silicon) and
Windows (x86-64) are on the [releases page](https://github.com/nyimbi/afford/releases),
with SHA-256 checksums.

## Why

End-to-end suites test the paths somebody remembered to write. afford walks the app
instead: it follows links, clicks every enabled control from a fresh load, fills
every input with values derived from the field's own declared type, submits forms,
and records what happened to each action. An action that completes with no
navigation, no dialog, no DOM change and no request is a finding, and on most
codebases it is the highest-value one the tool produces.

It is automated verification that survives a real codebase:

- A no-op is re-probed before it is called a defect, so a flaky click does not
  wake anyone up.
- Runs gate on **new** findings against an accepted baseline, so the suite stays
  green until something actually changes.
- Every skip is reported: disabled, over budget, off-origin, cross-origin frame.
  A clean report from a crawl that saw nothing is the failure this tool exists to
  prevent.
- Credentials never enter argv or the report, and password fields are masked in
  every screenshot.

## Requirements

- Go 1.27.4 or newer. Standard library plus Playwright-Go, no cgo.
- Playwright browsers, about 300 MB, fetched once by `afford install`.
- A running instance of the app under test. afford drives a real browser; it does
  not start your server.

## What it does

For each reachable page it captures console errors, uncaught exceptions, 4xx/5xx
responses, failed requests, blank renders, framework error screens, horizontal
overflow, leaked `undefined`/`NaN` text, broken images, unhandled promise
rejections, and accessibility violations from a bounded axe-core rule set. A Tab
pass reports keyboard traps, visible controls the keyboard cannot reach, and
controls with no focus indicator.

Then, from a fresh load each time, it clicks every enabled control and classifies
what happened: `navigated`, `dialog`, `dom`, `network`, `popup`, or **`none`**.
Inputs are filled with a battery derived from the field's declared type and
constraints; forms are submitted once empty-required and once with valid values.

Dropdowns are audited: an option whose visible label is a UUID or ULID is reported,
as are UUID option values and a select with nothing to choose. Links are checked by
clicking them, so both 4xx/5xx targets and SPA "soft 404s" (HTTP 200 with "page not
found" text) are caught, and every link the crawler refuses is listed with its
reason under **Links not crawled**.

File inputs are exercised with a real file: a fixture from `[uploads]`, or a small
valid file synthesized to match the input's `accept` attribute. Change handlers,
client validation and the submit path all run. Pages opened in a new tab are
captured too: status, console errors, overflow, screenshot, and attributed to the
control that opened them. Every page records two timings: the browser load event,
and the settled time when the quiet-network and quiet-DOM criteria hold.

It does not prove business rules are correct. It proves the affordances it could
reach did not crash, fail, or go inert, and it prints what it did not test.

`afford checks` prints every check the tool performs, with its code, severity and
reason.

## Speed, profiles and CI

Three profiles set the budgets; explicit flags still win:

| profile | pages | depth | workers | notes |
|---|---|---|---|---|
| `thorough` | 200 | 4 | 3 | current defaults, full a11y/keyboard/scroll/confirm |
| `ci-standard` | 100 | 3 | 6 | shorter settles, keyboard capped at 60 tabs |
| `ci-smoke` | 25 | 2 | 6 | no a11y/keyboard/scroll capture, fails on incomplete |

Probe planning is on by default: a link already probed with the same element
identity and target is verified with one HTTP request instead of a click and a
fresh page load. On the canary fixture at a 12-page budget that cut action
probes from 180 to 40 while the full canary still found 29/29 planted defects.
`--no-dedupe-links` turns it off.

`--read-only` skips control probes, input sweeps, form submission and the role
pass while keeping the crawl, capture checks, links, screenshots, visual
comparison and every gate. Measured on the same fixture: 18.8s full probe vs
3.0s read-only, 12 pages each, with all remaining findings being page-level.
That is roughly 6x; it is not a blanket 100x, because a probe costs a fresh load.

Attached browser mode reuses a signed-in Chrome over CDP:
`afford run --attach-cdp http://127.0.0.1:9222 --read-only`. It requires a
loopback endpoint, `auth.mode = "none"`, read-only mode, and no viewports or role
profiles. afford opens its own pages in the existing context, closes only those,
and never closes your context or browser. No credentials or storage state are
used.

For large apps: `--changed-routes-file` limits a scan to listed routes,
`--shard-index/--shard-total` splits URLs deterministically, `afford merge`
combines the reports, and `afford resume --run` continues from a checkpoint.

## What a run writes

Under `.afford/runs/<run-id>/`:

- `report.html`: findings, evidence, and a screenshot of every page
- `report.json`: the same data for machines
- `summary.json`: the machine-readable summary, plus `<out>/latest.json`
- `summary.md`: a short Markdown digest
- `junit.xml`: for CI test reporters
- `results.sarif`: SARIF 2.1.0 for code scanning uploads
- `run.jsonl`: the append-only event log the report is built from
- `agent.md`: a read-only observation card for an agent
- `run.toml`: the effective configuration for this run
- `checkpoint.json`: resumable frontier and counters
- `github-annotations.txt`: workflow commands, with `--github-annotations`
- `screenshots/`: full-page PNG per page, with password fields masked

At the artifact root, `<out>/latest.json` points at the newest run (and
`<out>/latest` is a symlink where the platform supports one).

`agent.md` is a paste-ready, read-only observation card for the run, including
the `afford serve` and `afford mcp` entry points. `afford serve` exposes the run
tree over a tokenized HTTP API with event offsets, long-poll waits, screenshots
and activity. It never starts a browser or mutates a run.

`report.html` leads with severity counts and, past eight findings, a **Start here**
list of the three worst with their first piece of evidence. Then the findings table:
severity, code, what it means, the page, the control, and the payload or effect that
produced it. Expanding a row shows why the check matters, the console/HTTP
evidence, the structured detail, every other page carrying the same defect, and a
popup screenshot where one exists. Below that: a filterable page table (thumbnail,
status, load, settled, controls, probes, findings, where clicking a count filters
the findings), visual diffs side by side, links not crawled with reasons, and an
explicit list of what was not tested.

Each run also appends one line to `.afford/history.jsonl`: counts, load and settle
percentiles, duration, and how the run moved against the previous one for the same
base URL. `afford history` lists them.

## Safety

Clicks mutate state, and that is the first thing to understand about the tool.

- Point it at staging, a preview deployment, or a disposable instance. Not at
  production with mutation grants on.
- Form submission is a grant (`[safety] submit_forms`). Deletion and other
  irreversible actions are separate, explicit grants, and every skipped control is
  reported with the flag that would allow it.
- `--allow-delete`: click controls that delete or erase data
- `--allow-side-effects`: click pay/send/publish/approve/logout controls
- `--allow-destructive`: both grants at once
- `--no-submit`: fill and validate without ever submitting a form
- `--max-pages`, `--max-depth`, `--timeout`: hard budgets
- `[safety] mutation_hosts`: a production guard. A mutating run against a host that
  is not allowlisted is a configuration error (exit 2) before the browser starts.
  Read-only runs are not restricted.
- Links off-origin or excluded by `[scope]` are recorded, never followed
- Password inputs are masked in every screenshot, popups included

## Reports that survive a second run

`afford run --accept` records today's findings as the baseline; later runs fail only
on **new** ones. Control findings are re-probed and labelled `confirmed` or
`unconfirmed` (unconfirmed never gates). A suppression file mutes a finding with an
owner, a reason and an expiry, and raises `E_SUPPRESSION_EXPIRED` when the rule
lapses. `[readiness]` declares what "rendered" means per route, and a mid-run logout
is recovered by logging in again.

## Authentication

```toml
[auth]
mode = "form"            # none | form | basic | bearer | storage | script
login_url = "/login"
# username_field = "input[name=email]"
# password_field = "input[type=password]"
```

Credentials come from a TTY prompt, from `AFFORD_USERNAME` / `AFFORD_PASSWORD`, or
from a saved `--storage-state` file. They never enter argv, the report, or the run
log. If every navigation lands back on a login path, the run emits `E_AUTH_WALL`
at blocker severity rather than reporting a clean one-page crawl.

Role coverage takes `[[auth.profiles]]`: each profile logs in, reloads every page
the primary role found, and reports a route that loads despite being listed under
`deny` (`E_AUTHZ_REACHABLE`), plus an informational diff of which controls each
role sees.

## Visual regression

```sh
afford run --visual              # compare against .afford/baselines
afford run --update-baseline     # accept the current rendering as the reference
```

The first `--visual` run seeds a baseline per route template and viewport and
reports `E_VISUAL_BASELINE_WRITTEN`. Later runs report `E_VISUAL_DIFF` with the
percentage of changed pixels, a bounding box, and baseline/current/diff images side
by side in the report.

```toml
[visual]
enabled = false
threshold_pct = 0.1        # percent of pixels that may differ before it is a finding
tolerance = 12             # per-channel difference treated as identical
max_diff_pixels = 0        # absolute floor, 0 disables
mask = [".timestamp", ".live-indicator"]   # hidden from the screenshot
ignore = ["/admin/**"]
dir = ".afford/baselines"
```

A baseline is an artefact of one browser on one platform. Font rendering and
antialiasing differ across machines, so generate and compare baselines on the same
machine and OS. Pages that repaint on a timer are caught: each page is captured
twice, and a page whose two captures disagree is reported as not compared rather
than as a diff. Mask anything that legitimately changes between runs.

## More than clicking

Per page: leaked `undefined`/`NaN` text, broken images, unhandled rejections, the
axe-core subset and the Tab pass. Per run: extra viewports (`[run] viewports`),
role profiles over declared `deny` routes (`[[auth.profiles]]`), routes named by a
sitemap or framework manifest that no link reaches, fixture hooks (`[fixtures]`
setup and teardown with `AFFORD_RUN_ID`), SARIF output, 429 backoff, and run
history.

## Configuration

`afford init` writes a starter `afford.toml`. The interesting knobs:

- `[run] profile`: `thorough`, `ci-standard`, `ci-smoke`
- `[run] depth`: `smoke` (one payload per input), `standard` (boundaries and
  unicode), `deep` (injection sentinels)
- `[run] read_only`, `dedupe_links`, `check_links`, `screenshot`, `scroll_capture`
- `[run] proxy`, `block_hosts`, `extra_headers`, `ignore_https_errors`
- `[run] wait_for_url`, `wait_timeout_secs`, `fail_on_incomplete`
- `[fields]` valid-value overrides, `[actions]` fixed pre-probe clicks/fills
- `[run] viewports`: extra `[width, height]` pairs, captured after the primary size
- `[run] a11y`, `[run] keyboard`: switch the slower page audits off
- `[limits] concurrency` and page budgets
- `[scope]` include and exclude globs
- `[uploads]` file fixtures (`by_name`, `by_accept`, `by_selector`), `[popups] mode`, `capture_early`
- `[safety]` grants and `mutation_hosts`
- `[readiness]` per-route render conditions
- `[routes]` enumeration, `[fixtures]` hooks, `[privacy] mask`
- `[visual]` baseline settings, including `ignore_antialiasing`

The [user guide](docs/user-guide.md) documents every key.

## Watch a run: read-only HTTP

```sh
afford serve --out .afford
# afford serve: http://127.0.0.1:54321/<token>/
```

The printed URL is the guide. It offers `status`, `runs`, `runs/<id>`,
`events?since=<offset>&limit=N`, `wait?since=<offset>&timeout=60&pattern=...`,
screenshots confined to the run directory, and `activity`. Event offsets are
bytes in `run.jsonl`; `X-Offset` is the next value and a stale offset is
disclosed with `X-Truncated: 1`. `wait` returns `[events]`, `[matched: ...]`,
`[finished]`, `[idle ...]` or `[timeout ...]` plus a final offset. The server is
read-only, binds loopback by default, and requires `--allow-remote` for a
network address. `--socket PATH` serves on a mode-0600 Unix socket instead.

## MCP: let an agent check one page

```sh
afford mcp --config afford.toml      # stdio; no browser starts until the first call
```

Nine tools: `inspect_page` (capture only, never interacts), `check_page` (click,
fill, optionally submit), `crawl_site` (bounded whole-site sweep that writes a
report), `start_crawl`/`get_job`/`cancel_job` (background sweeps), `list_runs`,
`get_run`, and `get_screenshot` (serves PNGs only from the output directory). Results carry structured findings, probe counts and the path to
a screenshot.

The safety posture belongs to the server, not the caller: deletion needs
`--allow-delete`, other irreversible actions need `--allow-side-effects`, forms are
not submitted unless a call asks, the URL host allowlist blocks an agent from
aiming the browser at arbitrary hosts, and credentials come from the server's
environment rather than tool arguments. Wiring, arguments and the agent flow are in
[`docs/mcp.md`](docs/mcp.md).

## CI

```sh
afford install
AFFORD_USERNAME=… AFFORD_PASSWORD=… \
  afford run --config afford.toml --profile ci-smoke --no-prompt \
    --wait-timeout 120 --fail-on critical --fail-on-incomplete \
    --out artifacts/afford --print-summary-json
```

Exit codes are the contract:

| code | meaning |
|---|---|
| 0 | no findings at or above `--fail-on` |
| 1 | findings at or above `--fail-on` (artifacts still written) |
| 2 | usage or configuration error |
| 3 | the run could not complete (browser, credentials, zero pages captured, timeout or incomplete when requested) |

`--fail-on` accepts `blocker`, `critical` (default), `major`, `minor`, `info`, or
`never`. A run that captures no page exits 3: a clean report from a crawl that saw
nothing is the failure mode this tool exists to avoid. `--fail-on-incomplete`
also exits 3 when budgets or the deadline leave work untested, and
`--print-summary-json` prints one machine-readable object. See
[`docs/ci.md`](docs/ci.md).

## Development

```sh
make build
make test          # unit tests
make canary-smoke  # fast PR gate: core defects + artifact contract
make canary        # full regression gate, nightly/release
make mcp-smoke     # JSON-RPC over stdio against the shipped binary
make ci            # llocal-ci: format, vet, build, test, mcp-smoke, canary-smoke
```

The canary fixture is an app with planted defects and a ground-truth table in
`fixtures/canary/GROUND_TRUTH.md`. Every gate in `ci.toml` declares a `falsify`
mutation that must make it fail, and `llocal-ci --falsify` proves each one. If
`make canary` fails, afford broke.

Contributor notes, invariants and the recipe for adding a check are in
[`docs/contributing.md`](docs/contributing.md). Design decisions and rejected
alternatives are in [`DESIGN.md`](DESIGN.md) and
[`docs/architecture.md`](docs/architecture.md).

## Status

0.1.0. Finding codes and the report schema are stable enough to build on; flags and
TOML keys may still move between minor versions. Issues and pull requests are
welcome. For a security problem, use the repository's private vulnerability
reporting rather than a public issue.

## License

MIT. See [LICENSE](LICENSE).

Bundled third-party code: axe-core 4.10.2, MPL-2.0, shipped unmodified and
injected at runtime for the accessibility rules. Provenance and licence text are
recorded in [`sources/INDEX.md`](sources/INDEX.md).
