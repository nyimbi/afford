#!/usr/bin/env bash
# Fast canary: a small, deterministic slice of the fixture used on every PR.
# The full canary (scripts/canary.sh) remains the nightly/release gate.
set -euo pipefail
cd "$(dirname "$0")/.."

PORT="${AFFORD_CANARY_SMOKE_PORT:-8097}"
OUT="$(mktemp -d)"
SERVER_PID=""

cleanup() {
	if [ -n "$SERVER_PID" ]; then
		kill "$SERVER_PID" 2>/dev/null || true
		wait "$SERVER_PID" 2>/dev/null || true
	fi
}
trap cleanup EXIT

python3 -m uvicorn app:app --app-dir fixtures/canary --port "$PORT" --log-level warning &
SERVER_PID=$!

ready=0
for _ in $(seq 1 100); do
	if curl -sf "http://127.0.0.1:$PORT/" >/dev/null 2>&1; then
		ready=1
		break
	fi
	sleep 0.2
done
if [ "$ready" -ne 1 ]; then
	echo "canary-smoke: fixture app did not start on port $PORT" >&2
	exit 3
fi

sed "s|http://127.0.0.1:8099|http://127.0.0.1:$PORT|g" fixtures/canary/afford.toml > "$OUT/afford.toml"
AFFORD_USERNAME=admin AFFORD_PASSWORD=secret \
AFFORD_VIEWER_USER=viewer AFFORD_VIEWER_PASSWORD=view \
	go run ./cmd/afford run \
		--config "$OUT/afford.toml" \
		--profile ci-smoke \
		--no-baseline --no-prompt --quiet --fail-on never --fail-on-incomplete=false \
		--max-pages 12 --max-depth 2 --timeout 300 --out "$OUT/artifacts"

python3 - "$OUT/artifacts" <<'PY'
import glob
import json
import os
import sys

runs = sorted(glob.glob(sys.argv[1] + "/runs/*/report.json"))
if not runs:
    raise SystemExit("canary-smoke: no report was written")
run_dir = os.path.dirname(runs[-1])
payload = json.load(open(runs[-1]))
found = {f["code"] for f in payload["findings"]}
expected = {
    "E_DEAD_CONTROL", "E_EMPTY_HREF", "E_UNCAUGHT", "E_HTTP_4XX",
    "E_500_ON_VALID", "E_VALIDATION_NOT_ENFORCED", "E_DEAD_LINK",
    "E_DESTRUCTIVE_SKIPPED",
}
missing = expected - found
if missing:
    raise SystemExit(f"canary-smoke: missing {sorted(missing)}; found {sorted(found)}")
for name in ("report.json", "summary.json", "junit.xml", "results.sarif"):
    path = os.path.join(run_dir, name)
    if not os.path.exists(path):
        raise SystemExit(f"canary-smoke: missing artifact {path}")
for name in ("latest.json",):
    path = os.path.join(sys.argv[1], name)
    if not os.path.exists(path):
        raise SystemExit(f"canary-smoke: missing artifact {path}")
print(f"canary-smoke ok: {len(expected)} required findings, artifacts present")
PY
