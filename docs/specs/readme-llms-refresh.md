# Spec: README and llms.txt refresh

Status: final, reviewed twice.

## 1. Goal

Bring `README.md` in line with what afford does after the CI and observation
work, and add a root `llms.txt` that gives an agent a correct, compact map of the
repository, commands, docs and invariants.

## 2. Non-goals

- Repeating the full config key list; the user guide owns it.
- Marketing claims or benchmark claims that were not measured.
- A website; `llms.txt` is a repository-root file.

## 3. Requirements

### README

- R1: quick start covers run, profile, read-only, serve, validate and doctor.
- R2: a speed/CI section states profiles, read-only semantics, route
  targeting, sharding/merge, parallel probes and pooling, and the measured
  read-only ratio with its caveat.
- R3: artifacts list includes `agent.md`, `summary.json`, `latest.json`,
  `latest`, `run.toml`, `checkpoint.json`, `github-annotations.txt`.
- R4: auth modes include `script`.
- R5: configuration highlights include profile, read_only, fields, actions,
  popup early capture, visual antialiasing and network controls.
- R6: serve section mentions Unix sockets and the read-only boundary.
- R7: CI section mentions `canary-smoke`, read-only, sharding and
  `--print-summary-json`.

### llms.txt

- L1: follows the llms.txt convention: H1 name, blockquote one-liner, details,
  then H2 sections of short link lists.
- L2: links only to files that exist in this repository.
- L3: states the non-negotiables: finding catalogue, shared pass, safety
  classes, host allowlist, exit codes, artifacts-before-exit.
- L4: gives the CI commands and package map.
- L5: no secrets, no token, no stale version claim.

## 4. Acceptance criteria

1. Every path linked from README and llms.txt exists.
2. Every command shown in llms.txt has a matching subcommand.
3. `llms.txt` is valid Markdown and under 200 lines.
4. No claim contradicts measured output.
5. `gofmt`, `go test ./...` and the default tier are unaffected.

## 5. Reviews

### Review 1

- Added the measured-ratio caveat; a README that implies 100x would be false.
- Added artifact completeness, which was the largest README drift.
- Required llms.txt to state invariants, not just links.

### Review 2

- Kept the user guide as the single owner of every config key.
- Dropped a planned feature matrix; it would duplicate the user guide and rot.
- Required link existence checks so both files stay reliable.
