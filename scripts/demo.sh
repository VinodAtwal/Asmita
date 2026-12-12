#!/usr/bin/env bash
# M3.3 `make demo` traced proof (036c §3.9): the M1.5 admin CRUD proof — one tx
# writes the user + audit row + idempotency claim; a replayed request is served
# from the cached response byte-identically; `asmita admin-prove` asserts the
# lineage — now routed THROUGH the gateway PEP: the first admin is registered
# (A6, outside the admin API), granted tenant-admin by the privileged
# `authz-grant` CLI, and every admin call carries the session cookie explicitly.
# No psql / jq / openssl needed: verification runs through the pgx-based
# subcommand; the authn keys are fixed base64 literals.
set -euo pipefail

DSN=${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable}
ADDR=${HTTP_ADDR:-127.0.0.1:8088}
SLUG=${DIRECTORY_TENANT_SLUG:-acme}
REGION=${DIRECTORY_REGION:-local}
LOG=$(mktemp)
BIN=$(mktemp)
TMP1=$(mktemp)
TMP2=$(mktemp)
TMP3=$(mktemp)
HDRS=$(mktemp)
SEED_ERR=$(mktemp)
trap 'kill ${SRV_PID:-0} 2>/dev/null || true; rm -f "$LOG" "$BIN" "$TMP1" "$TMP2" "$TMP3" "$HDRS" "$SEED_ERR"' EXIT

cd "$(dirname "$0")/.."

# 036c §3.9 step 2 — authn env (test keys, fixed; both decode to exactly 32
# bytes). Exported so BOTH seed-oidc-conformance (authn.ConfigFromEnv) and the
# gateway inherit them. AUTHN_INSECURE=1 allows the http issuer (dev only).
export AUTHN_ISSUER_BASE="http://$ADDR"
export AUTHN_INSECURE=1
export AUTHN_TOKEN_CRYPTO_KEY='MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY='
export AUTHN_SIGNING_KEY_MASTER='REVNTy1ERU1PLURFTU8tREVNTy1ERU1PLURFTU8tREU='

echo "==> migrating audit + directory + authz + authn schemas"
DATABASE_URL="$DSN" go run ./cmd/asmita migrate -schema audit -dir modules/audit/migrations up
DATABASE_URL="$DSN" go run ./cmd/asmita migrate -schema directory -dir modules/directory/migrations up
DATABASE_URL="$DSN" go run ./cmd/asmita migrate -schema authz -dir modules/authz/migrations up
DATABASE_URL="$DSN" go run ./cmd/asmita migrate -schema authn -dir modules/authn/migrations up

echo "==> seeding tenant '$SLUG' (region=$REGION) + authz catalog + authn clients"
# stderr carries tenant_id=<uuid> (036c §3.9 step 3); stdout stays the
# oidc-conformance.sh contract. The seed runs EnsureTenant + SeedBuiltin +
# EnsureSeedUser + authn.Seed, all idempotent by slug.
DATABASE_URL="$DSN" go run ./cmd/asmita seed-oidc-conformance -tenant "$SLUG" -region "$REGION" >"$TMP1" 2>"$SEED_ERR"
TENANT_ID=$(grep -o 'tenant_id=[0-9a-f-]*' "$SEED_ERR" | head -1 | cut -d= -f2)
if [ -z "$TENANT_ID" ]; then
  echo "FAIL: seed did not print tenant_id= on stderr" >&2
  cat "$SEED_ERR" >&2
  exit 1
fi
echo "    tenant_id=$TENANT_ID"

echo "==> building + starting gateway on $ADDR (slug=$SLUG tenant_id=$TENANT_ID region=$REGION)"
go build -o "$BIN" ./cmd/asmita
# The gateway keys the PDP/RLS/admin routes on the tenant UUID, never the slug.
DATABASE_URL="$DSN" HTTP_ADDR="$ADDR" AUDIT_RELAY_POLL_MS=200 \
  DIRECTORY_TENANT_ID="$TENANT_ID" DIRECTORY_REGION="$REGION" "$BIN" >"$LOG" 2>&1 &
SRV_PID=$!

for i in $(seq 1 30); do
  curl -fsS "http://$ADDR/readyz" >/dev/null 2>&1 && break
  sleep 0.5
done
sleep 0.5

# 036c §3.9 step 5 — the first admin: A6 registration (auto-sign-in) mints the
# session OUTSIDE the admin API; a fresh EMAIL each run takes the fresh-user
# path. Fields mirror the test regForm (register_integration_test.go:61-74).
# The password clears the default policy (15/64 + deny-list, passwordpolicy
# Default) — the design's sample "Demo-pass123!" is 13 chars and 422s.
EMAIL="demo-$(date +%s)@example.com"
echo "==> registering the demo admin ($EMAIL)"
curl -sS -D "$HDRS" -o /dev/null -H "Origin: http://$ADDR" \
  --data-urlencode email="$EMAIL" \
  --data-urlencode name="Demo Admin" \
  --data-urlencode method=password \
  --data-urlencode password='Demo-pass12345!' \
  --data-urlencode confirm='Demo-pass12345!' \
  "http://$ADDR/t/$SLUG/register"
COOKIE=$(grep -i '^set-cookie: asmita_session=' "$HDRS" | head -1 | sed -e 's/^[Ss]et-[Cc]ookie: //' -e 's/^asmita_session=//' -e 's/;.*$//')
if [ -z "$COOKIE" ]; then
  echo "FAIL: registration set no asmita_session cookie" >&2
  cat "$HDRS" >&2
  exit 1
fi

# 036c §3.9 step 6 — the grant: self-registration must never grant privileges,
# so the privileged out-of-band CLI does it (idempotent, same store path as
# POST /admin/v1/roles/{role}/users).
echo "==> granting tenant-admin via asmita authz-grant"
DATABASE_URL="$DSN" "$BIN" authz-grant -tenant "$TENANT_ID" -email "$EMAIL" -region "$REGION"

# 036c §3.9 step 7 — the path-mode session cookie has Path=/t/{slug}, so a
# cookie jar would never send it to /admin/v1: every admin call passes it
# explicitly. Idempotency keys, bodies, cmp, admin-prove and the log-grep tail
# are unchanged from the M1.5 proof.
KEY=$(uuidgen | tr 'A-Z' 'a-z')
SUF=$(date +%s)
BODY="{\"email\":\"ada+$SUF@example.com\",\"name\":\"Ada Lovelace\",\"username\":\"ada$SUF\"}"

echo "==> POST /admin/v1/users (Idempotency-Key: $KEY, admin session)"
curl -fsS -H "Cookie: asmita_session=$COOKIE" -H "Idempotency-Key: $KEY" -H 'Content-Type: application/json' \
  -X POST --data "$BODY" "http://$ADDR/admin/v1/users" | tee "$TMP1"
echo

USER_ID=$(grep -o '"id":"[^"]*"' "$TMP1" | head -1 | cut -d'"' -f4)
if [ -z "$USER_ID" ]; then
  echo "FAIL: create did not return an id" >&2
  exit 1
fi

echo "==> replaying the identical request; bodies must be byte-identical"
curl -fsS -H "Cookie: asmita_session=$COOKIE" -H "Idempotency-Key: $KEY" -H 'Content-Type: application/json' \
  -X POST --data "$BODY" "http://$ADDR/admin/v1/users" >"$TMP2"
if ! cmp -s "$TMP1" "$TMP2"; then
  echo "FAIL: replay response differs from the original" >&2
  diff "$TMP1" "$TMP2" >&2 || true
  exit 1
fi
echo "OK (identical)"

echo "==> GET /admin/v1/users/$USER_ID"
curl -fsS -H "Cookie: asmita_session=$COOKIE" "http://$ADDR/admin/v1/users/$USER_ID" | tee "$TMP3"
echo

echo "==> proving the write lineage"
DATABASE_URL="$DSN" "$BIN" admin-prove "$USER_ID"
echo "==> server log (selected):"
grep -E 'request|admin API enabled' "$LOG" | tail -4
