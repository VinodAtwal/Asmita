#!/usr/bin/env bash
# M1.5 `make demo` traced proof (012 §3.9.1): admin CRUD -> one tx writes the
# user + audit row + idempotency claim; a replayed request is served from the
# cached response byte-identically; `asmita admin-prove` asserts the lineage.
# No psql / jq needed: verification runs through the pgx-based subcommand.
set -euo pipefail

DSN=${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable}
ADDR=${HTTP_ADDR:-127.0.0.1:8088}
TENANT=${DIRECTORY_TENANT_ID:-acme}
REGION=${DIRECTORY_REGION:-local}
LOG=$(mktemp)
BIN=$(mktemp)
TMP1=$(mktemp)
TMP2=$(mktemp)
TMP3=$(mktemp)
trap 'kill ${SRV_PID:-0} 2>/dev/null || true; rm -f "$LOG" "$BIN" "$TMP1" "$TMP2" "$TMP3"' EXIT

cd "$(dirname "$0")/.."

echo "==> migrating audit + directory schemas"
DATABASE_URL="$DSN" go run ./cmd/asmita migrate -schema audit -dir modules/audit/migrations up
DATABASE_URL="$DSN" go run ./cmd/asmita migrate -schema directory -dir modules/directory/migrations up

echo "==> building + starting gateway on $ADDR (tenant=$TENANT region=$REGION)"
go build -o "$BIN" ./cmd/asmita
DATABASE_URL="$DSN" HTTP_ADDR="$ADDR" AUDIT_RELAY_POLL_MS=200 \
  DIRECTORY_TENANT_ID="$TENANT" DIRECTORY_REGION="$REGION" "$BIN" >"$LOG" 2>&1 &
SRV_PID=$!

for i in $(seq 1 30); do
  curl -fsS "http://$ADDR/readyz" >/dev/null 2>&1 && break
  sleep 0.5
done
sleep 0.5

KEY=$(uuidgen | tr 'A-Z' 'a-z')
SUF=$(date +%s)
BODY="{\"email\":\"ada+$SUF@example.com\",\"name\":\"Ada Lovelace\",\"username\":\"ada$SUF\"}"

echo "==> POST /admin/v1/users (Idempotency-Key: $KEY)"
curl -fsS -H "Idempotency-Key: $KEY" -H 'Content-Type: application/json' \
  -X POST --data "$BODY" "http://$ADDR/admin/v1/users" | tee "$TMP1"
echo

USER_ID=$(grep -o '"id":"[^"]*"' "$TMP1" | head -1 | cut -d'"' -f4)
if [ -z "$USER_ID" ]; then
  echo "FAIL: create did not return an id" >&2
  exit 1
fi

echo "==> replaying the identical request; bodies must be byte-identical"
curl -fsS -H "Idempotency-Key: $KEY" -H 'Content-Type: application/json' \
  -X POST --data "$BODY" "http://$ADDR/admin/v1/users" >"$TMP2"
if ! cmp -s "$TMP1" "$TMP2"; then
  echo "FAIL: replay response differs from the original" >&2
  diff "$TMP1" "$TMP2" >&2 || true
  exit 1
fi
echo "OK (identical)"

echo "==> GET /admin/v1/users/$USER_ID"
curl -fsS "http://$ADDR/admin/v1/users/$USER_ID" | tee "$TMP3"
echo

echo "==> proving the write lineage"
DATABASE_URL="$DSN" "$BIN" admin-prove "$USER_ID"
echo "==> server log (selected):"
grep -E 'request|admin API enabled' "$LOG" | tail -4
