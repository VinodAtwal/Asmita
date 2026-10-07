#!/usr/bin/env bash
# M0.7 `make demo` traced proof (D006): request -> outbox -> audit -> inbox,
# one transaction, leak-free, trace linked via corr-id/op-id. No psql needed:
# verification runs through `pramanik demo-prove` (pgx).
set -euo pipefail

DSN=${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable}
ADDR=${HTTP_ADDR:-127.0.0.1:8088}
LOG=$(mktemp)
BIN=$(mktemp)
trap 'kill ${SRV_PID:-0} 2>/dev/null || true; rm -f "$LOG" "$BIN"' EXIT

cd "$(dirname "$0")/.."
echo "==> migrating audit schema"
DATABASE_URL="$DSN" go run ./cmd/pramanik migrate -schema audit -dir modules/audit/migrations up

echo "==> building + starting gateway on $ADDR"
go build -o "$BIN" ./cmd/pramanik
DATABASE_URL="$DSN" HTTP_ADDR="$ADDR" AUDIT_RELAY_POLL_MS=200 "$BIN" >"$LOG" 2>&1 &
SRV_PID=$!

for i in $(seq 1 30); do
  curl -fsS "http://$ADDR/readyz" >/dev/null 2>&1 && break
  sleep 0.5
done
sleep 0.5
curl -fsS -H "X-Request-ID: demo-trace" -X POST "http://$ADDR/v1/demo/probe" | tee /tmp/demo_probe.json
echo

EVENT_ID=$(grep -o '"event_id":"[^"]*"' /tmp/demo_probe.json | cut -d'"' -f4)
if [ -z "$EVENT_ID" ]; then
  echo "FAIL: demo probe did not return an event_id" >&2
  exit 1
fi

echo "==> proving one tx + drained outbox + trace link"
DATABASE_URL="$DSN" go run ./cmd/pramanik demo-prove "$EVENT_ID"
echo "==> server log (selected):"
grep -E 'request|demo probe|outbox row published' "$LOG" | tail -4