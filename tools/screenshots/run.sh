#!/usr/bin/env bash
# Regenerates the README screenshots in docs/screenshots from a fresh demo
# database. Requires Go and Node with Playwright (see capture.cjs).
set -euo pipefail

cd "$(dirname "$0")/../.."
out=docs/screenshots
port="${SHOPPR_SCREENSHOT_PORT:-8099}"
base="http://localhost:${port}"
tmp="$(mktemp -d)"
pid=""
cleanup() {
  if [[ -n "$pid" ]]; then kill "$pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT

go build -o "$tmp/shoppr" ./cmd/shoppr
go run ./tools/screenshots/seed "$tmp/demo.db"

SHOPPR_ADDR="127.0.0.1:${port}" \
SHOPPR_BASE_URL="$base" \
SHOPPR_DB="$tmp/demo.db" \
SHOPPR_DEV_USER="anna@example.com" \
SHOPPR_LOG_LEVEL=warn \
  "$tmp/shoppr" &
pid=$!

for _ in $(seq 50); do
  if curl -fsS "$base/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.1
done

mkdir -p "$out"
rm -f "$out"/*.png
node tools/screenshots/capture.cjs "$base" "$out"
echo "Screenshots written to $out"
