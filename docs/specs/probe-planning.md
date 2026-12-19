# Spec: deterministic probe planning

Status: implemented, reviewed three times.
Measured: 180 -> 40 action probes at a 12-page canary budget (140 deduped,
150 HTTP checks); full canary 29/29.

## 1. Goal

Spend probe budget on behavior the run has not already proved. On the canary
fixture 151 of 180 action probes were repeats of 29 unique controls, mostly the
same nav links on 11 pages. The target is at least a 70% probe reduction with no
lost finding.

## 2. Non-goals

- An LLM or learned planner. Planning must be reproducible.
- Skipping without a recorded reason.
- Deduplicating destructive or unique page controls.
- Cross-run caching; dedupe is within one run only.

## 3. Requirements

### FR1 — link equivalence

Two links are equivalent only when all of these match:

`element fingerprint + resolved absolute target`

The source route template is not part of the key: shared chrome appears on many
templates and the click's behavior depends on the element and its target.

Unsound shortcuts (label only, target only) are refused. The first claimed key
is probed normally and owns attribution.

### FR2 — verification before skipping

A repeated equivalent link is not skipped blindly. Afford performs a bounded
HTTP GET (HEAD on failure) with the session headers:

- 2xx and in scope: skip, record `equivalent link verified: <target>`.
- 4xx/5xx or transport error: promote it to a normal click probe, so the
  finding is attributed to this page.
- budget exhausted: probe it.

The check budget is `[limits] max_link_checks`.

### FR3 — toggles

`[run] dedupe_links` default `true`; CLI `--no-dedupe-links`.

### FR4 — counters

`Summary.ProbesDeduped` and `Summary.LinkChecks` are reported. Every skip is in
`not_tested`.

### FR5 — preservation

- destructive controls still probe last
- revealed controls still probe
- forms and validation sweep are unchanged in this tranche
- parallel probing produces the same plan

## 4. Acceptance criteria

1. Canary finds all 29 planted defects.
2. Canary probe count drops by at least 70% at the same page budget.
3. Every skipped link has a `not_tested` reason.
4. A 404 duplicate target is promoted and reported, not silently skipped.
5. `--no-dedupe-links` restores current behavior.
6. Unit tests cover key soundness, claim ownership, verification outcomes and
   the toggle; `go test -race ./internal/run` passes.
7. Default tier and full canary pass.

## 5. Reviews

### Review 1

- Restricted equivalence to links. Buttons with no target cannot be proven
  equivalent; the data shows only 6 non-link probes anyway.
- Added HTTP verification instead of a blind skip, because a target can fail
  only under one page's state.
- Required `not_tested` accounting.

### Review 3 (implementation feedback)

- The first key included the route template. The unit test showed that nav
  links on `/dead` and `/console` then never matched, which removes the largest
  source of duplication. Template was dropped; the 404-promotion rule covers the
  state-dependent risk the template was meant to isolate.
- `LinkKey` takes `(fingerprint, target)`.

### Review 2

- Added the toggle and counters so the win is auditable.
- Kept soft-404 detection out of the HTTP check: the first clicked instance
  still catches it, and a raw-HTML heuristic would be noisy.
- Required the plan to be decided before dispatch so serial and parallel modes
  cannot diverge.

## 6. Disposition of the remaining items

- **Form dedupe:** not done. A form is the mutation path; its success can depend
  on per-page state that an HTTP check cannot verify, so equivalence cannot be
  proven without replaying the submission. Forms stay bounded by
  `[limits] max_forms_per_page` and planned per instance.
- **Soft-404 inside the HTTP pre-check:** not done. The first clicked instance
  still detects a soft 404; a raw-HTML heuristic on the pre-check would be noisy.
  A repeated target that returns 200 is skipped, but its first instance keeps
  the finding.
- **Representative re-probe:** covered by the existing confirm-on-reprobe layer
  for suspect findings. Re-probing every equivalence class would spend the
  budget the planning just saved.

AB evidence on the full canary crawl (accepted baselines, same fixture):

| run | entries | wall |
|---|---|---|
| dedupe (default) | 58 | 186s |
| `--no-dedupe-links` | 57 | 275s |

The only entry unique to either side was `E_NEW_TAB` for "Open the dead page in
a new tab", and it was present in the **dedupe** run. Three repeated one-page runs
per mode then produced identical 10-entry baselines with two `E_NEW_TAB` entries
every time. The count difference is the documented bounded miss of polling-based
popup capture, not a finding lost to planning. At a 12-page budget the two modes
also produced identical 24-finding sets.
