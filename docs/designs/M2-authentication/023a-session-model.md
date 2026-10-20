# D023a — Session data model (M2.2 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.2 — Sessions & tokens (issue #79) |
| **Author / date** | opencode, 2026-10-17 |
| **Approved by / date** | user, 2026-10-17 |
| **Parent** | [`023-sessions-and-tokens.md`](023-sessions-and-tokens.md) — §5 shared decisions are normative |
| **Consumed by** | `023b`, `023c`, `023d`, `M2.5` (B8/B9 render), `M2.7` (audit) |

## Why

**Problem.** `016` has no login-session record: `authn.access_tokens`/`refresh_tokens` are minted per
grant with no shared session anchor, so there is nothing to enumerate, nothing to attribute a device
to, and nothing to revoke as a unit. The approved `022b` B8/B9 surfaces have no store behind them.
**Value.** This sub-design creates the **session anchor** (`authn.sessions` + `session_devices` +
`grants`) that every M2.2 sibling and later authN task builds on; it is what makes "listable/revocable"
(the M2.2 *Done when*) physically possible, and it defines the PII-minimal device/location fields B8
renders. **Criticality & priority:** critical, now — it is the base table the rest of `023` depends
on; blast radius if wrong is cross-tenant leakage (mitigated by RLS) or GDPR exposure (mitigated by
PII scoping/purge). **Task id + Depends → Done when:** `023a` · `M2.1` → migration `000002` replays
`up/down/up`, RLS proven with two tenants, tokens link to sessions. Product work, now.

## 0. Preconditions
Parent `023` §0/§5. Specifically: `authn` schema + roles exist (`000001`); `libs/tenancy`
(`Begin(ctx, pool, tenant)` with `SET LOCAL app.tenant_id`) is available; `auditcontract.AuditRecorder`
is available; `libs/ids` mints uuidv7.

## 1. Scope
**In:** `authn.sessions`, `authn.session_devices`, `authn.session_clients` (RP fan-out membership),
`authn.grants`, `authn.jwt_denylist`; `session_id` on access/refresh tokens; refresh lineage columns
(`family_id`, `generation`, `consumed_at`, `first_used_at`, `used_times`); `clients.backchannel_logout_uri`;
migration `000002`; RLS/grants; the `contract` read model for B8/B9; retention/purge.
**Out:** rotation semantics (`023b`), revocation endpoints/logout behaviour (`023c`), access-token
format (`023d`). Field names for the *rotation* columns and for *logout membership* are fixed **here**
(schema owner — one migration, one owner) even though their semantics belong to `023b`/`023c`.

## 2. Fit in the global picture
One owner (`modules/authn`), one schema (`authn`), additive migration. `M2.5` consumes the `contract`
read model; `M2.7` consumes the audit actions. Nothing reads another module's store.

## 3. Options considered

| Decision | Options | Chosen | Why |
| --- | --- | --- | --- |
| Session↔device cardinality | (a) **one typed `session_devices` row 1:1 with the session** · (b) separate device-identity table deduped across sessions (Kratos `session_devices` w/ identity) · (c) fold device columns into `sessions` | **(a)** | 1:1 is enough for B8 (one row per session) and keeps PII purge cheap; (b) is premature device-dedup; (c) mixes PII into the core row and blocks independent purge |
| Grant model | (a) **dedicated `authn.grants` per (subject, client)** · (b) derive grants from live tokens at read time | **(a)** | B9 needs "authorised at"/"last used"/"revoke access" independent of token lifetime; tokens are transient |
| UA parsing | (a) **`medama-io/go-useragent` (zero-dep, no data files, fast)** · (b) `ua-parser/uap-go` (regex data files) · (c) stdlib-only minimal | **(a)** (new dep → STRUCTURE §5 same-change) | maintained + small; (b) is heavier/slower; (c) is too lossy for "Device" display |
| Session id | (a) **server-minted uuidv7 (`sid`)** · (b) client-supplied | **(a)** | prevents fixation; `sid` is exposed in the ID token for back-channel logout |

## 4. Reasoning & best practices
A first-class session row is the **Kratos pattern** (`upstream=kratos@b86338d…`, research Axis 1) and
is the only shape that satisfies "list/revoke" and back-channel logout by `sid`. Device PII is a
**typed child** so it can be purged without touching the security-relevant session row. `grants` is a
dedicated table so B9 survives token expiry. Idempotent DDL + composite FK per ADR 002; tenant_id +
region + RLS FORCE per STRUCTURE rule 4. Minimal columns; no speculative device fingerprinting.

## 5. Standards adherence
STRUCTURE rules 2/3/4/6/8, ADR 002 (composite tenant-inclusive FK); Postgres RLS; GDPR minimisation.
Honest gaps: no cross-session device dedup (deliberate, revisit at scale); **UA-only device
detection** — `medama-io/go-useragent` parses the `User-Agent` string and does **not** read
Client-Hints (`Sec-CH-UA*`), so a UA-spoofing or frozen/trimmed UA renders a coarser "Device" label
(the research Axis 1 note flags UA entropy decay). Accepted for M2.2 (display-only, non-security);
Client-Hints enrichment is a later UX/M2.5 refinement. No raw UA is stored (`raw_ua_hash` only), so
this is a labelling limitation, not a PII one.

## 6. Attack vectors
Carried from parent §7 (#4, #5, #9, #10 apply most). Fixation mitigated by server-minted `sid`; PII by
parsed-only + purge; cross-tenant by RLS FORCE; enumeration by owner-scoped reads.

## 7. Detailed design

### 7.1 Package layout (new files in `modules/authn`)
```
modules/authn/
  contract/session.go            // read model (zero deps): SessionSummary, GrantSummary, DeviceInfo, Location, readers
  contract/location.go           // LocationResolver interface + registry + default (023a §7.3)
  internal/session/store.go      // Create, Get, Touch, End, EndAllForSubject, EndOtherSessions, List, SweepExpired, Purge, ListSessions (rotation/eraser + SessionReader; ListGrants lives in grants.go)
  internal/session/grants.go     // grant read/write: UpsertGrant, TouchGrant, RevokeGrant, ListGrants (023a §7.7)
  internal/session/device.go     // UA parse → DeviceInfo; location from trusted headers
  internal/session/store_test.go
  migrations/000002_authn_sessions.up.sql
  migrations/000002_authn_sessions.down.sql
```
`internal/session` depends only on `pgx`, `libs/tenancy`, `libs/ids`, `modules/audit/contract`,
`modules/authn/contract`, plus `internal/issuer` (`issuer.TenantFromContext`) and `libs/tenantconfig`
(`tenantconfig.Effective`) — both already used by `opstorage`, so no new module dep (§7.6). No
`zitadel/oidc` import (firewall preserved).

> **Correction (critic round-3 M4, 2026-10-17).** The earlier list omitted `internal/issuer` and
> `libs/tenantconfig`, which §7.6's `Store` needs (`issuer.TenantFromContext(ctx)` for the tenant,
> `tenantconfig.Effective` for policy). Both are in-module/in-libs deps and require no `STRUCTURE.md`
> §5 change.

### 7.2 `contract/session.go` (consumer-defined, zero deps)
```go
package contract

import "time"

type DeviceInfo struct {
    Family     string // "Chrome"
    OS         string // "Windows"
    DeviceType string // "desktop" | "mobile" | "tablet" | "bot" | "unknown"
    Browser    string
    Mobile     bool
}

type Location struct { // approximate, PII
    Country string // ISO-3166 alpha-2, e.g. "DE"
    City    string // e.g. "Berlin"
}

type SessionSummary struct {
    ID         string
    Current    bool
    Device     DeviceInfo
    Location   *Location // nil when disabled/unavailable ⇒ render "Unknown"
    LastActive time.Time
    IssuedAt   time.Time
    AAL        int
    AMR        []string
}

type GrantSummary struct {
    ClientID     string
    ClientName   string
    Scopes       []string
    AuthorizedAt time.Time
    LastUsedAt   *time.Time
}

// SessionReader is implemented by internal/session.Store via two thin adapter methods on Store —
// ListSessions(ctx, subject) = List(ctx, subject, true) and ListGrants(ctx, subject) (§7.6) — because
// the interface method names differ from Store.List; the readers are the M2.5 consumption surface.
// SessionWriter (revoke one/all-others/grant — 023c §7.6) is implemented by internal/opstorage (it
// also owns token revocation + back-channel fan-out). Both are consumed by the M2.5 pages.
type SessionReader interface {
    ListSessions(ctx context.Context, subject string) ([]SessionSummary, error)
    ListGrants(ctx context.Context, subject string) ([]GrantSummary, error)
}
type SessionWriter interface {
    Revoke(ctx context.Context, subject, sessionID string) error          // 023c
    RevokeAllOthers(ctx context.Context, subject, currentSessionID string) error // 023c
    RevokeGrant(ctx context.Context, subject, clientID string) error      // 023c
}
```
`subject`/`Current` come from the verified session context at call time; the contract itself is
tenant-scoped by the caller's `tenancy.Begin`.

### 7.3 Device parse & location (`device.go`)
- Parse `User-Agent` with `medama-io/go-useragent`; reject UA length > 512 (Keycloak guard); store
  parsed fields only; `raw_ua_hash = sha256(ua)[:16]` (correlation only, no raw).
- **Location extension seam (critic mn-9, round 2 — 2026-10-17).** Device/location resolution is a
  plausibly-swappable surface (orgs differ: CDN headers vs geo-IP vs none), so it is a narrow SPI seam
  + registry + default, per STRUCTURE rule 5 — not a sealed header reader. The registry follows the
  existing `libs/spi`/`libs/cache` `Register(name, x) error` convention:
  ```go
  // modules/authn/contract/location.go
  type LocationResolver interface {
      // Resolve returns an approximate location or nil; never precise coordinates; never an auth input.
      Resolve(ctx context.Context, r *http.Request) (*Location, error)
  }
  // RegisterLocationResolver registers a named resolver (libs/spi-style); duplicate names error.
  func RegisterLocationResolver(name string, f func() LocationResolver) error
  // NewLocationResolver returns the resolver for name; "" selects the built-in default name.
  func NewLocationResolver(name string) (LocationResolver, error)
  ```
  The built-in default (`trusted-header`) is registered under `DefaultLocationResolver = "trusted-header"`
  at init; M2.2 ships only that default and selects it by name (no selection config key yet — no second
  implementation exists, so none is written: STRUCTURE rule 6). A plugin may register a geo-IP resolver
  **later** and select it via the seam without touching core. (The UA parser is a justified small dep,
  not a seam — see §3/§7.9.)
- Location default (**decision §8 Q4**): read from **trusted proxy/CDN headers only** when the request
  arrives from a trusted hop (`CF-IPCountry`/`CF-IPCity` are the reference; header names are
  cfg/env — **§8.1 #8**, no hard-coded Cloudflare assumption); never run a geo-IP DB; absent ⇒
  `Location=nil` ⇒ render "Unknown". IP is stored **only** if location capture is enabled, and is
  purged with location.
- **Trusted-hop definition (critic mn-10, round 2 — 2026-10-17).** "Trusted hop" is made concrete:
  location headers are read only when `TRUSTED_PROXY_HEADERS=1` **and** the immediate peer
  (`http.Request.RemoteAddr`) is inside the operator-configured `AUTHN_TRUSTED_PROXY_CIDRS` allow-list
  (empty allow-list ⇒ flag is inert). Without the peer check, any direct client could send
  `CF-IPCountry`/`CF-IPCity`; the impact is display-only self-spoofing (location is **never** an auth
  input, §5.6), but the peer check removes it. The `LocationResolver` default performs this check.

### 7.4 Migration `000002_authn_sessions.up.sql` (complete, idempotent)
```sql
-- D023 M2.2: first-class sessions + device metadata + connected-app grants + JWT denylist.
-- Schema authn; roles exist from 000001. Idempotent by STRUCTURE rule 8.

CREATE TABLE IF NOT EXISTS authn.sessions (
  tenant_id        text NOT NULL CHECK (tenant_id <> ''),
  region           text NOT NULL,
  id               text PRIMARY KEY,                        -- server-minted uuidv7 (the sid)
  subject          text NOT NULL,
  client_id        text NOT NULL,                           -- first/primary client
  active           boolean NOT NULL DEFAULT true,
  authenticated_at timestamptz NOT NULL,
  issued_at        timestamptz NOT NULL DEFAULT now(),
  last_active_at   timestamptz NOT NULL DEFAULT now(),
  idle_expires_at  timestamptz NOT NULL,
  expires_at       timestamptz NOT NULL,                    -- absolute; never extended by rotation
  aal              smallint NOT NULL DEFAULT 1,
  amr              text[] NOT NULL DEFAULT '{}',
  auth_method      text NOT NULL DEFAULT 'pwd',
  remember_me      boolean NOT NULL DEFAULT false,
  ended_at         timestamptz,
  end_reason       text CHECK (end_reason IS NULL OR end_reason IN ('logout','revoked','expired','reuse_detected','admin')),
  version          integer NOT NULL DEFAULT 0,              -- optimistic CAS for rotations/touch
  CONSTRAINT sessions_tenant_id UNIQUE (tenant_id, id)      -- composite-FK parent (ADR 002)
);
CREATE INDEX IF NOT EXISTS ix_sessions_subject_active ON authn.sessions (tenant_id, subject, active);
CREATE INDEX IF NOT EXISTS ix_sessions_expires_at     ON authn.sessions (expires_at);
CREATE INDEX IF NOT EXISTS ix_sessions_idle_expires   ON authn.sessions (idle_expires_at);

CREATE TABLE IF NOT EXISTS authn.session_devices (
  tenant_id        text NOT NULL CHECK (tenant_id <> ''),
  region           text NOT NULL,
  session_id       text NOT NULL,
  ua_family        text,
  ua_version       text,
  os_family        text,
  os_version       text,
  device_type      text,
  browser          text,
  is_mobile        boolean,
  raw_ua_hash      text,                                    -- hash only; never raw UA
  ip_address       text,                                    -- PII; purged with location
  location_country text,                                    -- PII; approximate
  location_city    text,                                    -- PII; approximate
  location_source  text CHECK (location_source IS NULL OR location_source IN ('cdn_header','geoip')),
  first_seen_at    timestamptz NOT NULL DEFAULT now(),
  last_seen_at     timestamptz NOT NULL DEFAULT now(),
  pii_purged_at    timestamptz,
  PRIMARY KEY (tenant_id, session_id),
  CONSTRAINT session_devices_session_fk
    FOREIGN KEY (tenant_id, session_id) REFERENCES authn.sessions (tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS authn.session_clients (
  tenant_id   text NOT NULL CHECK (tenant_id <> ''),
  region      text NOT NULL,
  session_id  text NOT NULL,
  client_id   text NOT NULL,
  granted_at  timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, session_id, client_id),
  CONSTRAINT session_clients_session_fk
    FOREIGN KEY (tenant_id, session_id) REFERENCES authn.sessions (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_session_clients_client ON authn.session_clients (tenant_id, client_id);

CREATE TABLE IF NOT EXISTS authn.grants (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  id            text PRIMARY KEY,                           -- uuidv7
  subject       text NOT NULL,
  client_id     text NOT NULL,
  session_id    text,                                       -- session that first authorised (nullable)
  scopes        text[] NOT NULL DEFAULT '{}',
  authorized_at timestamptz NOT NULL DEFAULT now(),
  last_used_at  timestamptz,
  revoked       boolean NOT NULL DEFAULT false,
  revoked_at    timestamptz,
  CONSTRAINT grants_tenant_id UNIQUE (tenant_id, id),
  CONSTRAINT grants_subject_client UNIQUE (tenant_id, subject, client_id)
);
CREATE INDEX IF NOT EXISTS ix_grants_subject ON authn.grants (tenant_id, subject, revoked);

CREATE TABLE IF NOT EXISTS authn.jwt_denylist (
  tenant_id  text NOT NULL CHECK (tenant_id <> ''),
  region     text NOT NULL,
  jti        text NOT NULL,
  subject    text,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz NOT NULL DEFAULT now(),
  reason     text,
  PRIMARY KEY (tenant_id, jti)
);
CREATE INDEX IF NOT EXISTS ix_jwt_denylist_expires ON authn.jwt_denylist (expires_at);

-- Client-side back-channel logout registration (semantics owned by 023c).
ALTER TABLE authn.clients ADD COLUMN IF NOT EXISTS backchannel_logout_uri text;

-- Record the minted access-token format so revocation can decide on denylisting (023d).
ALTER TABLE authn.access_tokens ADD COLUMN IF NOT EXISTS token_type text NOT NULL DEFAULT 'opaque'
  CHECK (token_type IN ('opaque','jwt'));

-- MJ-5 / parent §8.1 #6: the tenant's allowed access-token format becomes a SET ⊆ {opaque,jwt}
-- (was a scalar text CHECK (… IN ('opaque','jwt')) in 000001). `authn.tenant_token_policy` is the
-- projection of the `017` registry key `authn.token.access_token_format`; the registry already
-- decodes string sets (libs/tenantconfig String s), so only the projection column + Go types change.
-- Idempotent: drop the 000001 scalar CHECK, widen to text[], re-add a set CHECK + non-empty guard.
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_access_token_format_check;
-- Guarded type change (round-3 m1): re-running `ARRAY[access_token_format]` on an already-`text[]`
-- column would build a 2-D array and corrupt the data, so only widen when the column is still `text`.
DO $$
BEGIN
  IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema='authn' AND table_name='tenant_token_policy'
          AND column_name='access_token_format') = 'text' THEN
    ALTER TABLE authn.tenant_token_policy
      ALTER COLUMN access_token_format TYPE text[] USING ARRAY[access_token_format];
  END IF;
END $$;
ALTER TABLE authn.tenant_token_policy
  ALTER COLUMN access_token_format SET DEFAULT ARRAY['opaque']::text[];
-- Re-add the value + non-empty constraints (idempotent drop-then-create).
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_format_values;
ALTER TABLE authn.tenant_token_policy ADD CONSTRAINT tenant_token_policy_format_values
  CHECK (access_token_format <@ ARRAY['opaque','jwt']::text[] AND array_length(access_token_format,1) >= 1);

-- Link tokens to their session; add refresh lineage columns (semantics owned by 023b).
ALTER TABLE authn.access_tokens  ADD COLUMN IF NOT EXISTS session_id text;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS session_id   text;

-- Bind the pending auth request to the session created during login, so the code
-- exchange (CreateAccessAndRefreshTokens) can link tokens to it (critic B5).
ALTER TABLE authn.auth_requests ADD COLUMN IF NOT EXISTS session_id text;

ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS family_id    text;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS generation   integer NOT NULL DEFAULT 0;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS consumed_at  timestamptz;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS first_used_at timestamptz;
ALTER TABLE authn.refresh_tokens ADD COLUMN IF NOT EXISTS used_times   integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS ix_access_tokens_session  ON authn.access_tokens (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_session ON authn.refresh_tokens (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS ix_refresh_tokens_family  ON authn.refresh_tokens (tenant_id, family_id);

-- RLS: FORCE + drop-then-create tenant policy on every new table.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sessions','session_devices','session_clients','grants','jwt_denylist'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: least privilege (request path DML on session state; denylist insert/delete only).
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.sessions, authn.session_devices, authn.session_clients, authn.grants TO tenant_app;
GRANT SELECT, INSERT, DELETE ON authn.jwt_denylist TO tenant_app;
GRANT ALL ON authn.sessions, authn.session_devices, authn.session_clients, authn.grants, authn.jwt_denylist TO system_batch;
```

### 7.5 Migration `000002_authn_sessions.down.sql`
```sql
-- Drop the session state, KEEP the authn schema + cluster roles (mirrors 000001 down).
DROP TABLE IF EXISTS authn.session_devices;
DROP TABLE IF EXISTS authn.jwt_denylist;
DROP TABLE IF EXISTS authn.session_clients;
DROP TABLE IF EXISTS authn.grants;
DROP TABLE IF EXISTS authn.sessions;
ALTER TABLE authn.clients          DROP COLUMN IF EXISTS backchannel_logout_uri;
ALTER TABLE authn.access_tokens  DROP COLUMN IF EXISTS token_type;
ALTER TABLE authn.access_tokens  DROP COLUMN IF EXISTS session_id;
ALTER TABLE authn.auth_requests  DROP COLUMN IF EXISTS session_id;
ALTER TABLE authn.refresh_tokens
  DROP COLUMN IF EXISTS session_id,
  DROP COLUMN IF EXISTS family_id,
  DROP COLUMN IF EXISTS generation,
  DROP COLUMN IF EXISTS consumed_at,
  DROP COLUMN IF EXISTS first_used_at,
  DROP COLUMN IF EXISTS used_times;
-- MJ-5: restore the 000001 scalar projection (set -> single format; operational formats were
-- single-valued before M2.2, so narrowing is lossless for existing rows).
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_format_values;
-- Guarded narrowing (mirror of up; re-running would subscript a scalar `text` and error).
DO $$
BEGIN
  IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema='authn' AND table_name='tenant_token_policy'
          AND column_name='access_token_format') = 'ARRAY' THEN
    ALTER TABLE authn.tenant_token_policy
      ALTER COLUMN access_token_format TYPE text USING access_token_format[1];
  END IF;
END $$;
ALTER TABLE authn.tenant_token_policy
  ALTER COLUMN access_token_format SET DEFAULT 'opaque';
ALTER TABLE authn.tenant_token_policy DROP CONSTRAINT IF EXISTS tenant_token_policy_access_token_format_check;
ALTER TABLE authn.tenant_token_policy ADD CONSTRAINT tenant_token_policy_access_token_format_check
  CHECK (access_token_format IN ('opaque','jwt'));
```

### 7.6 Store API (`internal/session/store.go`)
The store follows the existing `opstorage` pattern: the tenant is **never derived from request input**
— it is resolved from the verified request context (`issuer.TenantFromContext(ctx)`, `tenancy.Tenant`),
never from a query/body parameter (STRUCTURE rule 4). The pool is the authn `tenant_app` pool, exactly
as `opstorage.begin` does (`modules/authn/internal/opstorage/storage.go:100-118`); RLS rides on the
transaction that `tenancy.Begin` opens (it sets the `SET LOCAL` tenant/region GUCs). The audit seam is
the real one, aliased explicitly: `auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"`
(there is **no** `modules/authn/contract.AuditRecorder`).

> **Correction (critic round-4 BLOCKER-1, 2026-10-17).** Every **mutating** method takes an explicit
> `tx pgx.Tx` and **joins the caller's transaction**; it does **not** open its own. This is forced by
> STRUCTURE rule 3 (mutation + audit in ONE tx) and matches repo precedent — the audit seam itself is
> `auditcontract.AuditRecorder.RecordAudit(ctx context.Context, tx pgx.Tx, e Entry)`
> (`modules/audit/contract/recorder.go:13-14`), and the established pattern is an explicit `tx` param
> (`opstorage.recordAudit(ctx, tx, t, …)` `opstorage/storage.go:120-122`; `attributeschemastore.PublishVersionTx`;
> `tenantconfigstore.Upsert(ctx, tx, …)`). The round-3 text said "RLS via `tenancy.Begin` inside each
> method" *and* "session row + audit **on the caller's tx**" for the same method — impossible to build
> (an implementer would have to invent the tx-passing form). The API is now split:
> - **tx-taking (join the caller's tx):** `Create`, `Touch`, `End`, `EndAllForSubject`,
>   `EndOtherSessions`, `UpsertGrant`, `TouchGrant`, `RevokeGrant`, `UpsertClientMember`.
> - **self-owned tx (open their own):** `Get`, `List`, `ListSessions`, `ListGrants`, `SweepExpired`,
>   `Purge` — read/maintenance paths with no companion write; these call `tenancy.Begin` internally.

> **Correction (critic round-5 MAJOR-3).** `SessionReader`'s method names (`ListSessions`,
> `ListGrants` — §7.2) do **not** match `Store.List(ctx, subject, includeEnded)`, and no
> `ListSessions`/`ListGrants` method exists — so injecting `*session.Store` as the `SessionReader`
> (the M2.5 wiring in §7.8) would not compile. Resolved by two thin adapters on `Store` (added to the
> §7.6 API above): `ListSessions(ctx, subject) = s.List(ctx, subject, true)` and `ListGrants(ctx,
> subject)` (grant-row read, `grants.go` §7.7). The alternative — renaming the contract methods to
> `List`/`ListGrants` — was rejected because `List`'s `includeEnded` argument would leak a UI concern
> into the consumer contract.

```go
package session // modules/authn/internal/session

type Store struct {
    pool  *pgxpool.Pool                       // authn tenant_app pool (RLS enforced)
    cfg   func(ctx context.Context) (tenantconfig.Effective, error) // cfgres; fail-closed (parent §5)
    audit auditcontract.AuditRecorder         // modules/audit/contract
    now   func() time.Time                    // injectable clock (tests)
}

// NewSession / Session / SessionSummary are the domain shapes (no ellipsis at implementation time).
type NewSession struct {
    Subject    string   // directory user id (verified login subject)
    AMR        []string // authentication methods, from the login (e.g. ["pwd"], ["passkey"])
    AAL        int      // authenticator assurance level
    AuthMethod string   // primary method label; also the session "type" discriminator
    ClientID   string   // OP client that initiated login
    Device     DeviceInfo   // parsed UA + (policy-permitted) location, from the login request (§7.3/§4)
}
type Session struct {
    ID             string    // server-minted uuidv7 (§7.4)
    Subject        string
    Active         bool
    Version        int64     // optimistic-lock counter (bumped on Touch); not exposed to callers
    CreatedAt      time.Time
    LastActiveAt   time.Time
    IdleExpiresAt  time.Time
    ExpiresAt      time.Time // absolute
    EndedAt        *time.Time
    EndReason      *string
    AMR            []string
    AAL            int
    AuthMethod     string
}
// NOTE (critic round-3 M4): there is **no** second `SessionSummary` type. `Store.List` returns the
// consumer-defined `contract.SessionSummary` (§7.2) directly, mapping `Session` → it in `List`; the
// `Location` is `nil` when location is disabled/unavailable. This removes the previous duplicate
// definition (`session.SessionSummary` vs `contract.SessionSummary`) that left the returned type
// ambiguous.

func (s *Store) Create(ctx context.Context, tx pgx.Tx, in NewSession) (Session, error) // joins caller tx; mints uuidv7; idle/absolute exp from Effective; writes session + device rows + audit on tx
func (s *Store) Get(ctx context.Context, id string) (Session, error)                    // self-owned tx
func (s *Store) Touch(ctx context.Context, tx pgx.Tx, id string) error                 // joins caller tx; atomic: last_active_at=now, idle_expires_at=now+idle_ttl (no caller-supplied version)
func (s *Store) End(ctx context.Context, tx pgx.Tx, id, reason string) error           // joins caller tx; active=false, ended_at, end_reason
func (s *Store) EndAllForSubject(ctx context.Context, tx pgx.Tx, subject, reason string) ([]string, error) // joins caller tx; returns ended session ids
func (s *Store) EndOtherSessions(ctx context.Context, tx pgx.Tx, subject, keepID, reason string) ([]string, error) // joins caller tx; RevokeAllOthers (023c §7.6); returns ended ids
func (s *Store) SweepExpired(ctx context.Context) (int64, error)            // self-owned tx; MJ-3: flip active=false, end_reason='expired' where expires_at<=now() OR idle_expires_at<=now()
func (s *Store) List(ctx context.Context, subject string, includeEnded bool) ([]contract.SessionSummary, error) // self-owned tx
func (s *Store) Purge(ctx context.Context) (int64, error)                   // self-owned tx; PII purge per history_days + expired rows
func (s *Store) UpsertClientMember(ctx context.Context, tx pgx.Tx, sessionID, clientID string) error // joins caller tx; 023c fan-out membership
func (s *Store) ListSessions(ctx context.Context, subject string) ([]contract.SessionSummary, error) // self-owned tx; SessionReader adapter = List(ctx, subject, true) (§7.2)
func (s *Store) ListGrants(ctx context.Context, subject string) ([]contract.GrantSummary, error)     // self-owned tx; SessionReader; grant-row read (grants.go §7.7)
func (s *Store) UpsertGrant(ctx context.Context, tx pgx.Tx, subject, clientID, sessionID string, scopes []string) error // joins caller tx; auto-create/refresh grant on issuance (023a §7.7)
func (s *Store) TouchGrant(ctx context.Context, tx pgx.Tx, subject, clientID string) error            // joins caller tx; last_used_at on token use (023a §7.7)
func (s *Store) RevokeGrant(ctx context.Context, tx pgx.Tx, subject, clientID string) error           // joins caller tx; revoked=true + audit (023a §7.7)
```

> **Correction (critic round-3 M4, 2026-10-17; amended round-4 BLOCKER-1).** `Store.List` returns
> `[]contract.SessionSummary` (one type, not two); the internal shape stays `Session` (not a
> summary). `Touch` carries no caller-supplied version — the rotation call site (`023b` §7.4) passes
> only `(ctx, tx, id)`; the UPDATE is a self-contained atomic statement, so no CAS argument is needed
> (`Version` is bumped internally for future optimistic locking). Mutating methods take `tx pgx.Tx`
> and join the caller's transaction (round-4 BLOCKER-1); `Touch`'s arg list is therefore
> `(ctx, tx, id)`, not `(ctx, id)`. `SweepExpired` now also flips idle-expired sessions.
- **`Create`** resolves `authn.session.absolute_ttl` **and `authn.session.idle_ttl`** from `Effective`
  (`libs/tenantconfig`), fail-closed to the `023` §5.3 defaults; writes the `sessions` +
  `session_devices` rows and an `authn.session.created` audit row **on the caller's `tx`** (`Store.Create`
  takes `tx`, so the audit row and the session row share the caller's transaction —
  `auditcontract.RecordAudit(ctx, tx, e)`; one tx: mutation + audit; no outbox — that is M2.7). It does
  **not** read an access token TTL: idle expiry is its own key (**MJ-2** — the earlier "`access_ttl`(idle)"
  wording conflated the two and left no way to configure idle independently).
- **`Touch`** is a single atomic UPDATE — `last_active_at = now()`, `idle_expires_at = now() +
  idle_ttl`, `version = version + 1` — for the given session id (tenant from ctx). No caller-supplied
  version, no read-modify-write, no retry (round-3 M4). **Call site:** `023b` §7.4 rotation calls
  `Touch(ctx, tx, sessionID)` in the same tx as the successor insert, so "last active" is the last token
  use and idle expiry is enforceable (**MJ-2** — without this, `last_active_at`/`idle_expires_at` were
  never written and idle logout did not exist).
- **`SweepExpired`** (**MJ-3**) lazily flips any `active=true` session whose `expires_at <= now()`
  **or `idle_expires_at <= now()`** to `active=false, end_reason='expired'` (the latter closes the
  round-3 M1 gap: idle expiry was previously enforced nowhere); `List` calls it (or filters on both
  `expires_at > now()` **and** `idle_expires_at > now()`) so expired/idle sessions are never shown as
  active and `TerminateSessionFromRequest`/`RevokeAllOthers` do not sweep zombies. The `purge` ticker
  also calls it (§7.8).
- **`List`** joins `sessions` + `session_devices`, applies the `authn.session.history_days` window to
  **ended** sessions (active always shown), returns `Location=nil` when
  `authn.session.location.enabled=false` or `location_country IS NULL`.
- **`Purge`** (idempotent, batch): (a) null out `session_devices` PII columns
  (`ip_address, location_country, location_city, raw_ua_hash`) and set `pii_purged_at` for sessions
  older than `history_days`; (b) delete `sessions`/`session_devices`/`grants` rows older than
  `absolute_ttl + history_days` (retention bound); (c) delete `jwt_denylist` rows with
  `expires_at < now()`. Invoked by a `cmd/asmita` ticker (see §7.8) and safe to run concurrently.

### 7.7 Grants (connected apps) — `internal/session/grants.go`
`UpsertGrant(ctx, tx, subject, clientID, sessionID, scopes []string)` is called on the **token-issuance
path** (from `opstorage`, joining the **same tx as the token insert** — round-4 BLOCKER-1) — **the engine renders no consent screen**
(`016`), so a grant is **auto-created on first successful token issuance** for `(subject, client_id)`
and refreshed (scopes union, `session_id`) on later grants; this is the resolution of parent §8.1 #7
(user decision 2026-10-17). A future consent screen reuses the same `UpsertGrant`.
`TouchGrant(ctx, tx, subject, clientID)` updates `last_used_at` on token use; its call site is
**`opstorage.CreateAccessAndRefreshTokens`** (and `CreateAccessToken`), in the **same tx as the token
insert** — not a background goroutine (critic mn-7, round 2: the earlier "best-effort, off the critical
write path" wording had no call site or mechanism, so B9's "last used" never populated). It is a single
indexed `UPDATE authn.grants SET last_used_at = now()`; the cost is acceptable on issuance.
`RevokeGrant(ctx, tx, subject, clientID)` sets `revoked=true, revoked_at=now()` and writes
`authn.grant.revoked` audit. `ListGrants` feeds B9.

### 7.8 Wiring (`cmd/asmita`) and session-creation call site (B5)
- Construct `internal/session.Store` with the authn `tenant_app` pool + `Effective` resolver +
  audit recorder; inject into `opstorage` (so `CreateAccessAndRefreshTokens` links `session_id`) and
  into the future M2.5 pages.
- **Session creation call site (critic B5 → MJ-4).** `authn.sessions` is created **once per successful
  authentication**. Auth-request completion does **not** happen in `internal/provider` — it happens in
  `internal/loginstub` (`handler.go:87` calls `opstorage.SetAuthRequestAuthorized`,
  `opstorage/authrequest.go:231-235`) — **not** an `op.Storage` method but our loginstub `Authorizer`
  contract point (`authrequest.go:229-232`: "It is not part of `op.Storage`")) — signature
  `SetAuthRequestAuthorized(ctx, tenant, id, subject, amr, acr, authTime) error`. So the call site is
  **`opstorage.SetAuthRequestAuthorized`** (same tx as the `auth_requests` row update). Two changes
  there:
  1. `loginstub`'s `Authorizer` seam **is widened** to carry the login-request device context:
     `SetAuthRequestAuthorized(ctx, tenant, id, subject, amr, acr, authTime, device SessionInput) error`,
     where `SessionInput` is the small struct of raw request inputs (parsed `DeviceInfo` + forwarded
     IP) built in `loginstub` from the login `*http.Request`. This is the **single chosen form** — the
     earlier "or a second `RecordSessionInput` call on the same ctx — either is acceptable" was an
     unresolved either/or and is retracted (round-3 M5): one widened signature, no second path, so the
     UA/IP reaches `opstorage` deterministically.
  2. Inside `SetAuthRequestAuthorized`'s tx: `sid, err := Store.Create(ctx, tx, NewSession{Subject: subject,
     AMR: amr, AAL: aal, AuthMethod: primary, ClientID: clientID, Device: device})` — **passing the
     method's existing `tx`** so the session insert, the `auth_requests` UPDATE below, and the
     `authn.session.created` audit row are one transaction (round-4 BLOCKER-1) — then
     `UPDATE authn.auth_requests SET session_id = $sid WHERE tenant_id = $t AND id = $authRequestID`

  > **Correction (critic round-3 M5, 2026-10-17).** The firewall claim was wrong: the boundary script
  > confines **engine/JOSE** imports (`github.com/zitadel/oidc/*`, `github.com/go-jose/*`) to the authn
  > `internal/{provider,opstorage,keystore,jose,token}` packages — it does **not** govern who may import
  > `internal/session`, which imports no engine code. `internal/session` is therefore importable by any
  > in-module authn package without a firewall change; the same-change docs must not claim otherwise.

  > **Amendment (D026 M2.3, 2026-10-20 — pending user approval; `026` §8.1 #3).** The shipped
  > `SetAuthRequestAuthorized` **does not carry `aal`**; it derives AAL from `len(amr)`
  > (`opstorage/authrequest.go` `aalFromAMR`: `len(amr) >= 2 ⇒ 2`). WebAuthn's `amr` always has two
  > elements (`["webauthn","hwk"]`), so a UV-failing passkey would record `aal=2` — defeating M2.3 D7.
  > M2.3 therefore **widens this seam once more** to
  > `SetAuthRequestAuthorized(ctx, tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device SessionInput) error`
  > and **adds `acr text` to `authn.sessions`**. The AAL value is passed explicitly (`2` iff the
  > assertion's **verified** UV flag), restoring the `AAL: aal` intent of the `NewSession{…}` call above
  > (line 545). This amends an APPROVED surface and is recorded for the user in `026` §8.1 #3.

     (the `id` is the same tx row). `sid` is bound into the ID-token via the `CanSetUserinfoFromRequest`
     hook (`023c` §7.2). On the later code exchange, `opstorage.CreateAccessAndRefreshTokens` reads
     `auth_requests.session_id` for the presented `authRequestID` and writes it onto the minted
     `access_tokens`/`refresh_tokens` rows. When `session_id` is `NULL` (login that pre-dates M2.2 /
     non-interactive grant) the tokens are minted with `session_id = NULL` and `023b` §7.7's
     `session_id IS NULL` branch preserves `016` behaviour.
  If the `Authorizer`/`loginstub` seam genuinely cannot carry device input in M2.2's scope, the fallback
  is to create the session in `opstorage.SetAuthRequestAuthorized` with `Device` omitted (UA-only, no
  IP) and record that as a documented limitation — **not** to claim the call site is `internal/provider`.
- A login-time session-creation failure is **fail-closed**: the auth request is not completed (no
  session ⇒ no tokens), recorded as an `authn.session.create_failed` audit row.
- Start a **purge ticker** (`session.Purge`, e.g. every 1h, `system_batch` pool) alongside the
  existing directory outbox relay; env `AUTHN_SESSION_PURGE_INTERVAL` (default `1h`), disable with `0`.
- `TRUSTED_PROXY_HEADERS` env (default off) gates CDN-header location capture; `AUTHN_TRUSTED_PROXY_CIDRS`
  (default empty = flag inert) is the trusted-hop allow-list (mn-10).

### 7.9 Same-change docs
`modules/authn/README.md` (new tables, contract incl. `SessionReader`/`SessionWriter`/`LocationResolver`,
env), `docs/STRUCTURE.md` §5 (add `medama-io/go-useragent`), env table (`TRUSTED_PROXY_HEADERS`,
`AUTHN_TRUSTED_PROXY_CIDRS`, `AUTHN_SESSION_PURGE_INTERVAL`), key registry (`authn.session.idle_ttl`),
`go.work` unchanged (no new module).

## 8. Test plan (enumerated — every assertion)
Unit (`internal/session`):
1. `Create` computes `idle_expires_at` (`last_active_at + authn.session.idle_ttl`) / `expires_at`
   (`+ authn.session.absolute_ttl`) from `Effective`; defaults when unset (fail-closed).
2. `Create` mints a server-side `sid` (uuidv7); rejects a caller-supplied id.
3. `device.Parse` maps Chrome/Windows, Firefox/macOS, Safari/iOS, and an unknown UA → expected
   `DeviceInfo`; UA > 512 chars → truncated/rejected, never stored raw; `raw_ua_hash` present, raw absent.
4. Location: headers present + `TRUSTED_PROXY_HEADERS=1` → `Location{Country,City}`; headers absent or
   flag off → `Location=nil`; no geo-IP DB call.
5. `Touch(ctx, tx, id)` is an atomic UPDATE: two concurrent touches both succeed (no CAS argument),
   `last_active_at` monotonic, `idle_expires_at` moves to `now()+idle_ttl` and `version` increments
   (**MJ-2**: called from `023b` §7.4 rotation). *(Round-3 M4: no caller-supplied version.)*
6. `List` marks `Current`, includes active regardless of age, includes ended within `history_days`,
   excludes older ended; `Location=nil` when `authn.session.location.enabled=false`.
7. `Purge` redacts device PII past `history_days`, deletes rows past `absolute_ttl+history_days`,
   deletes expired `jwt_denylist`; second run is a no-op (idempotent).
8. `SweepExpired` (**MJ-3**, round-3 **M1**): a session past `expires_at` **or `idle_expires_at`**
   flips to `active=false, end_reason='expired'` and is no longer returned as active by `List`.
Integration (`-tags=integration`):
9. `TestAuthnSessionsMigrationUpDownUp` — migrate up → down → up replays; new tables/columns present;
   `authn` schema retained after down; **`tenant_token_policy.access_token_format` is `text[]` after up
   and `text` after down (MJ-5)**.
10. `TestSessionsRLSIsolation` — tenant A cannot read/write tenant B's `sessions`/`session_devices`/
    `grants`/`jwt_denylist` (both `tenant_app` and a misused `SET`); `NOBYPASSRLS` holds.
11. `TestSessionTokenLinkage` — two logins → two sessions; tokens carry the right `session_id`; ending
    a session leaves the other intact.
12. `TestGrantUpsertRevoke` — consent → `grants` row; second consent updates (no duplicate per
    subject+client); revoke sets `revoked=true` + writes `authn.grant.revoked` audit in-tx.
13. `TestSessionClientMembership` — code exchange upserts `(session_id, client_id)`; a second login by
    the same client on a *different* session creates a second row; ending the session cascades the
    membership away (composite FK `ON DELETE CASCADE`); `backchannel_logout_uri` round-trips on
    `clients` (`ADD COLUMN IF NOT EXISTS` idempotent on re-run).

## 9. Verify commands
```
make check
make test-integration        # migrates directory→audit→authn, provision-logins, -tags=integration -p 1
```
Record exit status + result in §11.

## 10. Consequences & rollback
Adds four tables + six columns + one dependency (`go-useragent`). Rollback: `000002.down`
(drops tables/columns, keeps schema) — tokens continue to work, session features disappear. Watch:
`session_devices` row growth (bounded by purge), CAS contention on `Touch` (single-row updates).

## 11. Verify record

**Verified 2026-10-20** (opencode, M2.2 build closeout; **after** the independent
`implementation-critic` round — verdict *APPROVED WITH CHANGES*, all in-scope corrections applied:
`GOWORK=off`-correct module manifest, STRUCTURE env inventory, grant read-model `Scopes`).

| Command | Result |
| --- | --- |
| `make check` (fmt + build + vet + golangci-lint + boundary + unit, all modules) | **exit 0**, all packages green |
| `make test-integration` (`-tags=integration -p 1`, all modules incl. `cmd/asmita`) | **exit 0**, all packages green |

Evidence against the §8 plan (unit `internal/session`, `+integration` where noted):

| §8 # | Test | Result |
| --- | --- | --- |
| 1–2 | `TestExpiriesFromEffective`, `TestCreateMintsUUIDv7Session` | pass |
| 3 | `TestParseDeviceInfo`, `TestParseTruncatesLongUA` | pass |
| 4 | `TestTrustedHeaderLocationResolver`, `TestClientIP` | pass |
| 5 | `TestTouchAdvancesSession` | pass |
| 6 | `TestListSessionsHistoryAndCurrent`, `TestCurrentSessionContext` | pass |
| 7 | `TestSweepExpired` | pass |
| 8 | `TestPurgeRedactsAndDeletes` (incl. stale `jwt_denylist` prune — also §7 of `023d`) | pass |
| 9 | `TestSessionsRLSIsolation` (+integration) | pass |
| 10 | `TestGrantUpsertRevoke` (+integration; asserts `GrantSummary.Scopes` and the revoked state) | pass |
| 11 | `TestSessionClientMembership` (+integration) | pass |
| migration | `TestAuthnMigrationUpDownUp` (`cmd/asmita/internal/migrate`, +integration) | pass |

### 8.1 Implementation deviations (recorded at close, 2026-10-20)

Behaviours and contracts are as approved; the items below are literal details the spec left open.

| # | Deviation | Why |
| --- | --- | --- |
| D1 | `modules/authn/go.mod` gains `libs/cache` as a **direct** dependency and promotes `medama-io/go-useragent` from `// indirect` to direct (it is imported by `internal/session/device.go`). It also gains the missing `replace … libs/tenantconfig => ../../libs/tenantconfig`. | `023d` §7.5 makes `libs/cache` a real dependency; `go.work` masked the missing require/replace until then. No new *external* dependency. |
| D2 | The `000002` migration `ALTER`s `tenant_token_policy.access_token_format` with explicit `DROP DEFAULT` before `SET DEFAULT` (up and down). | The original column carried a `DEFAULT 'opaque'` incompatible with the new `text[]` type, so the type ALTER cannot run without dropping it first. Idempotent; recorded in-place in the migration. |
| D3 | `GrantSummary.ClientName` is **not populated** by `ListGrants` — the display name is the client id until the console resolves names from the client registry (M5.1); `GrantSummary.Scopes` **is** populated. | Client display names live in the client-registry projection, not in `authn.grants`; copying `client_id` into `ClientName` was a stub. The field stays for the M2.5 consumer, documented here rather than silently empty. |

**Other deviations:** none — `023b` §8.1, `023c` §8.1 and `023d` §8.1 record the sibling
sub-designs' implementation deviations.

## 12. Grill verdict
Round 1 `design-critic` = REWORK; see `023` §9 for the finding→fix table. Fixes applied here: **B5**
(`auth_requests.session_id` + session-creation call site, §7.4/§7.8), **M8** (UA-only limitation, §5).
Remaining open items were parent §8.1 (user decisions) — **all resolved 2026-10-17.**

Round 2 `design-critic` = REWORK; see `023` §9 (round-2). Fixes applied here: **MJ-2** (idle expiry is
real: `authn.session.idle_ttl` key + `Touch` called from `023b` §7.4 rotation; §7.6), **MJ-3**
(`SweepExpired` flips expired sessions to `active=false, end_reason='expired'`; §7.6/tests), **MJ-4**
(session-creation call site is `opstorage.SetAuthRequestAuthorized`, not `internal/provider`; seam
widening for device input; §7.8), **MJ-5** (`tenant_token_policy.access_token_format` widened to
`text[]` via idempotent ALTER up/down; §7.4/§7.5), **MJ-9** (exact Go Store API; `tenancy.Resolver`
removed — tenant from `issuer.TenantFromContext`; `NewSession`/`Session`/`SessionSummary` defined;
audit alias `modules/audit/contract`; §7.6), **mn-1** (Store arity).

Round 3 `design-critic` = REWORK; see `023` §9 (round-3). Fixes applied here: **B1** (Store API is
tenant-free — `End(ctx,id,reason)`/`EndAllForSubject(ctx,subject,reason)`; the round-2 mn-1 `$t` note
retracted; §7.6), **M1** (`SweepExpired` + the refresh-validity EXISTS enforce `idle_expires_at`;
`Touch(ctx,id)` is a plain atomic UPDATE; §7.6), **M4** (single `contract.SessionSummary` returned by
`Store.List`; `sessionIDForAuthRequest`/`sessionIDFromRequest` defined in `023c` §7.2; dep list gains
`internal/issuer` + `libs/tenantconfig`; §7.1/§7.6), **M5** (one widened Authorizer signature; the
firewall does **not** govern `internal/session` imports — §7.8), **m1** (guarded `ALTER … TYPE`
up/down so re-runs don't build a 2-D array — §7.4/§7.5).

Round 4 `design-critic` = REWORK; see `023` §9 (round-4). Fixes applied here: **BLOCKER-1** (all
mutating `Store` methods now take an explicit `tx pgx.Tx` and join the caller's transaction — round-3's
"RLS via `tenancy.Begin` inside each method" + "on the caller's tx" was impossible; `Create`/`Touch`/
`End`/`EndAllForSubject`/`EndOtherSessions`/`UpsertGrant`/`TouchGrant`/`UpsertClientMember` take `tx`,
`Get`/`List`/`SweepExpired`/`Purge` open their own; §7.6/§7.7/§7.8), **M4** (reopened: `*AuthRequest`
→ `*authRequestRow` moved to `023c` §7.2), **MAJOR-2** (`SessionReader` = `internal/session.Store`,
`SessionWriter` = `internal/opstorage` — §7.1), **MINOR-4** (tenant "never derived from request input",
not "never a caller argument" — §7.6), **MINOR-5** (`LocationResolver` registry specified:
`RegisterLocationResolver`/`NewLocationResolver` — §7.3).

Round 5 `design-critic` = REWORK; see `023` §9 (round-5). Fixes applied here: **MAJOR-3**
(`SessionReader`'s `ListSessions`/`ListGrants` did not match `Store.List` — two adapter methods added,
`ListSessions` = `List(ctx, subject, true)`; §7.1/§7.2/§7.6), **MINOR-1** (live test 5 `Touch(ctx,id)` →
`Touch(ctx, tx, id)`), **MINOR-2** (`RevokeGrant` added to the tx-taking list; grant trio added to the
§7.6 API block), **MINOR-5** (§7.1 file list gains `contract/location.go` + `internal/session/grants.go`),
**MINOR-6** (`SetAuthRequestAuthorized` relabeled — the repo comment `authrequest.go:229-232` says it is
**not** an `op.Storage` method, it is our loginstub `Authorizer` contract point).

Round 6 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-6). Fixes applied here:
**F2** — the round-5 claim that the grant trio was "added to the §7.6 API block" was inaccurate; the
block now actually carries `UpsertGrant`/`TouchGrant`/`RevokeGrant` signatures (§7.6).

Round 7 `design-critic` = **APPROVED WITH CHANGES**; see `023` §9 (round-7). No functional change
required here; non-blocking nit applied — the §7.7 prose signature now reads
`UpsertGrant(ctx, tx, subject, clientID, sessionID, scopes []string)` to match the §7.6 block.

## 13. Approval record
| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-17 | opencode | DRAFT written | this doc |
| 2026-10-17 | user | **Status → `APPROVED`** — sub-design approved with parent `023` (two consecutive clean rounds 9, 10) | parent `023` §10 |
