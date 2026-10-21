# Data flows

> **New content.** These five flows each cross several modules. Before this page, no single
> document traced any of them end to end. Each flow lists the `file#section` anchors that own its
> steps; where a step is not documented elsewhere, it is marked **New here**.

---

## Flow 1 — Request → gateway → tenant resolution → module

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant G as gateway
    participant M as module handler
    participant T as tenancy pool
    C->>G: HTTP request
    G->>G: correlation middleware<br/>(accept/mint X-Request-ID, seed ctx ids)
    G->>G: resolve tenant from verified session/token
    G->>T: open tenant-scoped tx (SET LOCAL tenant_id)
    T->>M: dispatch with tenant context
    M-->>G: response
    G-->>C: response + X-Request-ID echoed
```

- **Steps:**
  - Correlation + request-scoped logger + OTel root span: `modules/gateway/README.md` (Responsibilities).
  - Tenant context supplied by the verified session/token, never request input:
    `docs/STRUCTURE.md` §2 rule 8; `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 2.
  - Tenant-scoped transaction (`SET LOCAL`) and role pools: `libs/tenancy` (`docs/STRUCTURE.md` §1).
  - Route registration and mounting: `modules/gateway/README.md`; `cmd/asmita` mounts domain routes.
- **New here:** the ordering — correlation is seeded *before* tenant resolution, and tenant
  resolution happens *before* a module handler runs — stated as one sequence.
  *(Post-M2 the PEP slot sits between resolution and dispatch; see [security-architecture.md](security-architecture.md).)*

---

## Flow 2 — Mutation → one transaction (business write + outbox + audit)

```mermaid
sequenceDiagram
    autonumber
    participant H as module handler
    participant DB as Postgres (tenant_app)
    H->>DB: BEGIN
    H->>DB: business write (module schema)
    H->>DB: outbox row (event_id)
    H->>DB: audit_log row (same event_id)
    DB-->>H: COMMIT
    Note over H,DB: all three rows share one tx and one event_id
```

- **Steps:**
  - Rule: `docs/STRUCTURE.md` §2 rule 3.
  - Directory implementation (`recordMutation`): `modules/directory/README.md` (Events section).
  - Audit seam (`Record`/`RecordAudit` takes the caller's tx): `modules/audit/README.md`.
- **New here:** the concrete guarantee that the audit row and the outbox row share the **same**
  `event_id` and the **same** transaction.

---

## Flow 3 — Outbox → relay → consumer (inbox)

```mermaid
sequenceDiagram
    autonumber
    participant R as module relay
    participant O as <module>.outbox
    participant P as libs/spi.Publisher
    participant I as audit.inbox
    R->>O: claim due rows (FOR UPDATE SKIP LOCKED, attempts < 10)
    R->>P: publish(subject, envelope, event_id)
    P->>I: insert (ON CONFLICT event_id DO NOTHING)
    R->>O: mark published_at
```

- **Steps:**
  - Relay claim ordering + retry bound + publisher seam: `MILESTONES.md` (M1.7 entry);
    `modules/directory/README.md` (outbox/relay).
  - Default publisher = inbox table, deduped on `event_id`: `modules/audit/README.md`.
  - `Nats-Msg-Id` = `event_id` when a broker exists: `docs/STRUCTURE.md` §2 rule 3.
- **New here:** the at-least-once → dedupe chain drawn as one sequence, including the
  `attempts < 10` bound and post-publish marking.

---

## Flow 4 — OIDC authorize → login → token → session

```mermaid
sequenceDiagram
    autonumber
    participant U as User agent
    participant A as authn (/authorize)
    participant L as login interaction
    participant D as directory contract
    participant T as authn (/oauth/token)
    U->>A: /authorize (client_id, PKCE)
    A->>D: resolve tenant (TenantResolver), read Effective config
    A->>L: present login interaction
    L-->>A: authenticated subject (stub today; passkeys M2.3, MFA M2.4, flows M2.5)
    A-->>U: redirect with authorization code
    U->>T: /oauth/token (code + verifier)
    T->>T: issue session + opaque access token (+ refresh family)
    T-->>U: tokens
```

- **Steps:**
  - Endpoints, token policy from `Effective`, keystore: `modules/authn/README.md`.
  - Login interaction is a stub today; the real flows are M2.3/M2.4/M2.5: `MILESTONES.md` (Part 3).
  - Tenant resolution through `directory/contract.TenantResolver` (never the directory schema):
    `modules/authn/README.md` (Contracts).
  - Session/token issuance, refresh rotation, reuse eraser: `modules/authn/README.md`;
    `docs/designs/M2-authentication/023b-*.md`.
- **New here:** the tenant-config read placed at `/authorize` (per-tenant token policy applied at
  issuance), and the code→token handoff drawn as one sequence.

---

## Flow 5 — Tenant-config resolution (singleflight → cache → DB → fail-closed)

```mermaid
sequenceDiagram
    autonumber
    participant C as caller
    participant R as cmd/asmita/internal/confres
    participant CA as libs/cache
    participant D as directory contract.ConfigReader
    participant L as libs/tenantconfig
    C->>R: Effective(tenantID)
    R->>R: singleflight (collapse concurrent misses)
    R->>CA: Get(key)
    alt cache hit
        CA-->>R: cached Effective
    else cache miss
        R->>D: Effective(ctx, tenantID) (RLS-governed read)
        D-->>R: raw config
        R->>L: resolve defaults ⊂ profile ⊂ tenant ⊂ client
        L-->>R: Effective
        R->>CA: Set(key, Effective, TTL)
    end
    Note over R,L: any error or unknown ⇒ deny-closed result
    R-->>C: Effective
```

- **Steps:**
  - Resolver owner + singleflight/TTL/fail-closed: `docs/designs/00-global/018-tenant-config-cache-and-resolution.md`;
    `cmd/asmita/confres.go`.
  - Cache seam + in-memory default: `libs/cache`; Redis opt-in: `plugins/cache-redis`.
  - Model (defaults ⊂ profile ⊂ tenant ⊂ client) and fail-closed resolution:
    `docs/designs/00-global/017-tenant-configuration-and-compliance.md`.
  - Persistence owner (`tenant_config` + history): `modules/directory/README.md`.
- **New here:** the cache-hit / cache-miss / fail-closed branches drawn as one sequence with the
  singleflight collapse and the TTL write-back.
