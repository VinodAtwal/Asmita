#!/bin/sh
# D016 §7.12 — run the OIDF conformance suite against Asmita.
#
# What this does:
#   1. starts the pinned OIDF suite (docker compose, TLS on :8443);
#   2. migrates + provisions + starts Asmita (the conformance tenant/clients
#      are seeded by `asmita seed-oidc-conformance`);
#   3. always runs a local OP smoke check (discovery + JWKS) and fails if the
#      OP does not serve a well-formed configuration;
#   4. when CONFORMANCE_API_TOKEN is set, drives the Config OP and Basic OP
#      plans through the suite REST API and fails on any FAILED module;
#      otherwise prints the exact manual steps (the token is minted in the
#      suite UI) and exits 0.
#
# Login note (032c S2): `/login` is served by the real flows step machine
# (A1 identifier -> A2 credential -> A5 consent) in every posture — the
# `AUTHN_LOGIN_STUB` handler below is the nil-Flows fallback only and is not
# reached here. Browser-module tests therefore need the seeded conformance
# user's credentials (see 016 7.8), not the removed fixed-seed auto-login;
# those modules are tolerated to skip per 016 9 test 16, and the always-on
# smoke check (step 3) is login-free.
#
# Formal OIDF certification submission is M6.1. This target is local/dev-gated.
set -eu

ROOT=$(git rev-parse --show-toplevel 2>/dev/null || pwd)
cd "$ROOT"

COMPOSE=deployments/compose/conf/oidc-conformance.yml
BIN=.tmp/asmita-conformance
SLUG=conformance
OP_PORT=${OP_PORT:-8088}
OP_PID=""

command -v docker >/dev/null 2>&1 || { echo "docker not found" >&2; exit 1; }

cleanup() {
	[ -n "$OP_PID" ] && kill "$OP_PID" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

# --- dev-only, stable keys (never production): seed and serve must agree ------
export AUTHN_ISSUER_BASE=${AUTHN_ISSUER_BASE:-http://localhost.emobix.co.uk:$OP_PORT}
export AUTHN_ISSUER_MODE=${AUTHN_ISSUER_MODE:-path}
export AUTHN_INSECURE=${AUTHN_INSECURE:-1}
# Legacy/dev fallback: with Flows mounted (the conformance env always mounts
# it) this flag is inert — /login reaches the real step machine either way.
# Kept so a nil-Flows build still has a login surface (032c D4 nil-Flows fallback).
export AUTHN_LOGIN_STUB=${AUTHN_LOGIN_STUB:-1}
# Cross-run agreement without fixed material in the repo: persist the per-machine
# keys in the gitignored .tmp/ (never tracked — 035 §3.7 classification (c)).
# Both vars set by the caller ⇒ honored as-is; both unset ⇒ source-or-create the
# file; exactly one set ⇒ fatal (a mixed posture is ambiguous). umask 077.
ENV_FILE=${OIDC_CONFORMANCE_ENV:-.tmp/oidc-conformance.env}
if [ -n "${AUTHN_SIGNING_KEY_MASTER:-}" ] && [ -n "${AUTHN_TOKEN_CRYPTO_KEY:-}" ]; then
	: # caller-pinned
elif [ -n "${AUTHN_SIGNING_KEY_MASTER:-}" ] || [ -n "${AUTHN_TOKEN_CRYPTO_KEY:-}" ]; then
	echo "set both AUTHN_SIGNING_KEY_MASTER and AUTHN_TOKEN_CRYPTO_KEY, or neither" >&2
	exit 1
else
	if [ ! -f "$ENV_FILE" ]; then
		command -v openssl >/dev/null 2>&1 || { echo "openssl not found" >&2; exit 1; } # only needed to CREATE the file — N1
		mkdir -p "$(dirname "$ENV_FILE")"; umask 077   # dirname, not ${ENV_FILE%/*} — R4
		TCK=$(openssl rand -base64 32)   # plain assignments: errexit fires if the tool fails
		SKM=$(openssl rand -base64 32)
		[ -n "$TCK" ] && [ -n "$SKM" ] || { echo "key generation failed" >&2; exit 1; }
		printf 'export AUTHN_TOKEN_CRYPTO_KEY=%s\nexport AUTHN_SIGNING_KEY_MASTER=%s\n' \
			"$TCK" "$SKM" >"$ENV_FILE"
	fi
	. "$ENV_FILE"
fi

# --- Postgres + role pools (same defaults as `make test-integration`) ---------
DATABASE_URL=${DATABASE_URL:-postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable}
TENANT_LOGIN_PASSWORD=${TENANT_LOGIN_PASSWORD:-tenantlogin}
SYSTEM_LOGIN_PASSWORD=${SYSTEM_LOGIN_PASSWORD:-systemlogin}
TENANT_DATABASE_URL=${TENANT_DATABASE_URL:-postgres://tenant_login:$TENANT_LOGIN_PASSWORD@localhost:5432/asmita?sslmode=disable}
SYSTEM_DATABASE_URL=${SYSTEM_DATABASE_URL:-postgres://system_login:$SYSTEM_LOGIN_PASSWORD@localhost:5432/asmita?sslmode=disable}
LOOKUP_DATABASE_URL=${LOOKUP_DATABASE_URL:-$TENANT_DATABASE_URL}
export DATABASE_URL TENANT_LOGIN_PASSWORD SYSTEM_LOGIN_PASSWORD \
	TENANT_DATABASE_URL SYSTEM_DATABASE_URL LOOKUP_DATABASE_URL \
	HTTP_ADDR=:$OP_PORT AUTHN_JWKS_CACHE_TTL=0s

echo "==> starting OIDF conformance suite"
docker compose -f "$COMPOSE" up -d --wait

echo "==> building Asmita"
mkdir -p .tmp
go build -o "$BIN" ./cmd/asmita

echo "==> migrating + provisioning login roles"
go run ./cmd/asmita migrate -schema audit -dir modules/audit/migrations up >/dev/null
go run ./cmd/asmita migrate -schema directory -dir modules/directory/migrations up >/dev/null
go run ./cmd/asmita migrate -schema authn -dir modules/authn/migrations up >/dev/null
go run ./cmd/asmita provision-logins

echo "==> seeding conformance tenant $SLUG"
go run ./cmd/asmita seed-oidc-conformance -tenant "$SLUG" \
	-redirect-uri "https://localhost.emobix.co.uk:8443/test/a/asmita/callback"

echo "==> starting Asmita (real flows login) on :$OP_PORT"
"$BIN" >.tmp/asmita-conformance.log 2>&1 &
OP_PID=$!

ready=""
for _ in $(seq 1 40); do
	if curl -fsS "http://127.0.0.1:$OP_PORT/readyz" >/dev/null 2>&1; then
		ready=1
		break
	fi
	sleep 0.5
done
[ -n "$ready" ] || { echo "Asmita did not become ready; see .tmp/asmita-conformance.log" >&2; exit 1; }

ISSUER="http://localhost.emobix.co.uk:$OP_PORT/t/$SLUG"
DISCO="http://127.0.0.1:$OP_PORT/t/$SLUG/.well-known/openid-configuration"

echo "==> local OP smoke check: $ISSUER"
curl -fsS "$DISCO" -o .tmp/oidc-discovery.json
python3 - <<'PY'
import json, sys
d = json.load(open(".tmp/oidc-discovery.json"))
need = ["issuer", "authorization_endpoint", "token_endpoint", "userinfo_endpoint",
        "introspection_endpoint", "revocation_endpoint", "jwks_uri"]
missing = [k for k in need if not d.get(k)]
if missing:
    sys.exit(f"discovery missing fields: {missing}")
if "code" not in d.get("response_types_supported", []):
    sys.exit("response_types_supported has no 'code'")
print("discovery OK:", d["issuer"])
PY
curl -fsS "$ISSUER/keys" -o .tmp/oidc-jwks.json
python3 - <<'PY'
import json, sys
j = json.load(open(".tmp/oidc-jwks.json"))
if not j.get("keys"):
    sys.exit("JWKS has no keys")
print("JWKS OK:", len(j["keys"]), "key(s)")
PY

echo
echo "Asmita OP is up at $ISSUER"
echo "  confidential clients: asmita-basic (secret conformance-basic-secret), asmita-post"
echo "  public PKCE client:   asmita-pkce"
echo "  redirect URI:         https://localhost.emobix.co.uk:8443/test/a/asmita/callback"

if [ -z "${CONFORMANCE_API_TOKEN:-}" ]; then
	echo
	echo "CONFORMANCE_API_TOKEN is unset — skipping the suite REST driver."
	echo "Mint a token in the suite UI (http://localhost:8443 -> Advanced -> API) and re-run to"
	echo "drive the Config OP + Basic OP plans automatically and fail on FAILED."
	exit 0
fi

echo "==> driving OIDF suite via REST API"
python3 - "$ISSUER" "$CONFORMANCE_API_TOKEN" <<'PY'
import json, sys, time, urllib.request, urllib.error

issuer, token, base = sys.argv[1], sys.argv[2], "http://localhost:8443/"

def api(path, body=None):
    url = base + path
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data,
                                 headers={"Authorization": "Bearer " + token,
                                          "Content-Type": "application/json"},
                                 method="POST" if body is not None else "GET")
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return json.loads(r.read().decode() or "{}")
    except urllib.error.HTTPError as e:
        sys.exit(f"{url} -> HTTP {e.code}: {e.read().decode()[:500]}")

def run_plan(plan_name, config):
    plan = api("api/plan", {"planName": plan_name, "config": config, "variant": {}})
    failures = []
    for mod in plan.get("modules", []):
        name = mod.get("testName")
        cfg = dict(config)
        cfg.setdefault("server", {}).setdefault("issuer", issuer)
        create = api("api/runner", {"test": name, "config": cfg, "variant": mod.get("variant", {})})
        runner = create["id"]
        api(f"api/runner/{runner}", {})
        for _ in range(240):
            info = api(f"api/info/{runner}")
            if info.get("status") in ("FINISHED", "INTERRUPTED"):
                break
            time.sleep(1)
        results = [m for m in info.get("results", []) if m.get("result") == "FAILED"]
        if info.get("status") == "FAILED" or results:
            failures.append((name, results or info.get("status")))
        print(f"  [{info.get('status')}] {name}")
    return failures

failures = []
failures += run_plan("oidcc-config-certification-test-plan", {})
failures += run_plan("oidcc-basic-certification-test-plan", {
    "client": {"client_id": "asmita-basic", "client_secret": "conformance-basic-secret"},
})
if failures:
    for name, why in failures:
        print(f"FAILED: {name}: {why}", file=sys.stderr)
    sys.exit(1)
print("all OIDF modules passed")
PY

echo "==> DONE — conformance driver finished without FAILED modules"
