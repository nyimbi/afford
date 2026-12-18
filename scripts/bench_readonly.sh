#!/usr/bin/env bash
# Measures the read-only capture path against the full probe path on the same
# fixture and page budget. Not a gate: wall time is noisy and needs a server.
set -euo pipefail
cd "$(dirname "$0")/.."

PORT="${AFFORD_BENCH_PORT:-8096}"
PAGES="${AFFORD_BENCH_PAGES:-12}"
DEPTH="${AFFORD_BENCH_DEPTH:-2}"
OUT="$(mktemp -d)"
SERVER_PID=""

cleanup() {
	if [ -n "$SERVER_PID" ]; then
		kill "$SERVER_PID" 2>/dev/null || true
		wait "$SERVER_PID" 2>/dev/null || true
	fi
}
trap cleanup EXIT

python3 -m uvicorn app:app --app-dir fixtures/canary --port "$PORT" --log-level warning >/dev/null 2>&1 &
SERVER_PID=$!
for _ in $(seq 1 100); do
	if curl -sf "http://127.0.0.1:$PORT/" >/dev/null 2>&1; then
		break
	fi
	sleep 0.2
done

sed "s|http://127.0.0.1:8099|http://127.0.0.1:$PORT|g" fixtures/canary/afford.toml > "$OUT/afford.toml"

bench() {
	local name="$1"
	shift
	local dir="$OUT/$name"
	mkdir -p "$dir"
	local started
	started=$(python3 -c 'import time; print(time.time())')
	AFFORD_USERNAME=admin AFFORD_PASSWORD=secret \
		./bin/afford run --config "$OUT/afford.toml" --profile ci-smoke \
		--no-baseline --no-prompt --quiet --fail-on never --fail-on-incomplete=false \
		--max-pages "$PAGES" --max-depth "$DEPTH" --timeout 600 --out "$dir" "$@" >/dev/null 2>&1 || true
	python3 - "$name" "$dir" "$started" <<'PY'
import glob, json, sys, time
name, out, started = sys.argv[1], sys.argv[2], float(sys.argv[3])
elapsed = time.time() - started
reports = sorted(glob.glob(out + "/runs/*/report.json"))
if not reports:
    raise SystemExit(f"{name}: no report")
p = json.load(open(reports[-1]))
s = p["summary"]
print(json.dumps({
    "mode": name,
    "wall_s": round(elapsed, 1),
    "pages": s["pages_visited"],
    "controls_probed": s.get("controls_probed", 0),
    "forms_probed": s.get("forms_probed", 0),
    "payloads": s.get("payloads_sent", 0),
    "findings": len(p["findings"]),
    "codes": sorted({f["code"] for f in p["findings"]}),
}))
PY
}

bench probe
bench readonly --read-only
