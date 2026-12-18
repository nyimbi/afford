package observe

func guideMarkdown() string {
	return `# afford observation guide

This API is **read-only**. It never starts a browser, changes a run, or writes
an artifact.

All endpoints are under this tokenized path.

## Resources

- status — service version, output root, read-only flag, run count.
- runs?limit=20 — recent runs, newest first.
- runs/<run-id>?limit=25 — summary, pages, findings, links.
- runs/<run-id>/summary — summary JSON.
- runs/<run-id>/events?since=0&limit=200 — complete JSONL events.
- runs/<run-id>/wait?since=0&timeout=30&pattern=ERROR — long-poll.
- runs/<run-id>/screenshot?path=screenshots/x.png — PNG inside the run.
- activity?limit=50 — recent read requests, with the token redacted.

## Offsets

Event offsets are bytes in run.jsonl. Pass the X-Offset response header, or the
[offset N] line, as the next since. A partial final line is never returned.

## Wait

wait returns exactly one reason:

- [matched: <line>]
- [events]
- [finished]
- [timeout after <duration>]

It polls at 250 ms and is capped at 10 minutes. The body includes the events
after since and a final [offset N] line.

## Safety

The server binds loopback by default. A non-loopback bind needs an explicit
permission at startup. A wrong token gets 403; too many wrong tokens lock the
server for 10 minutes. Screenshots must be PNGs inside the run directory.
`
}
