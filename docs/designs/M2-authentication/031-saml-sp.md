# 031 — SAML-SP login (M2.6)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.6  
> **Depends:** M2.1 `[x]`  
> **Status:** `DRAFT`  
> **Owner module:** `modules/authn`  
> **Related:** `016` (OIDC OP), `023`/`023a` (sessions/tokens), `017`/`G1` (tenant config), `029` (flows), ADR to be added  
> **Research:** `docs/research/2026-10-22-technical-saml-sp.md` (axes: `library-landscape`, `protocol-mechanics`, `request-tracker-pattern`, `patch-vigilance`)  
> **HTML companion:** `031-saml-sp.html`

## 0. Why we're building this (preamble — required)

### Problem statement

Part 3's proof gate reads "OIDC login round-trip with passkey + MFA by tenant policy; **SAML-SP fixture passes**". Asmita today has a working OIDC OP (`016`), sessions and tokens (`023`), passkeys (`026`), TOTP MFA (`030`), and the auth-flow surfaces (`029`) — but **no SAML at all**. Tenants whose identity provider is SAML-only (ADFS, Okta, Entra ID, PingFederate, Keycloak) cannot federate at all, and the Part 3 gate cannot close without it.

This is not a "parse some XML" task. A SAML Service Provider is an **authentication boundary**: it accepts an XML document from an unauthenticated network peer and, on the strength of one signature check, mints a session with an asserted identity and an asserted authentication level. The research turned up five concrete defects that a naive implementation would ship — a live signature-bypass CVE in the signature library, an `InResponseTo` check that silently disables itself under IdP-initiated flow, a cookie-based request tracker that drops the correlation cookie on the very POST that completes the login, and two spec-level validation gaps the library leaves open. Getting this wrong is an authentication bypass, not a feature gap.

### Value

SAML-SP turns Asmita from "OIDC-only" into a federation-capable identity platform, and it does so **on top of the seams already built** rather than beside them:

1. **Enterprise reach.** A tenant registers their IdP's metadata once and every employee authenticates against it. Without SAML, that tenant is simply not a customer.
2. **One session path, not two.** The SAML assertion completes through the *same* `opstorage.SetAuthRequestAuthorized` seam that passkeys (`026c`) and TOTP use, producing the same `authn.sessions` row with the same AMR/AAL/ACR model (`023a` §7.8). There is no parallel "SAML session" concept to keep in sync.
3. **It exercises the extension seam the platform was designed around** — a pluggable federation engine behind a narrow interface, which is the pattern `docs/STRUCTURE.md` rule 6 asks for and that `017`'s tenant-config registry already generalises.
4. **It closes the Part 3 proof gate**, which is the last thing standing between Part 3 and Part 4 (authorization).

### Criticality & priority

**High — now.** Blast radius if **absent**: the Part 3 proof gate stays open; SAML-only enterprise tenants are unsellable. Blast radius if **wrong**: an assertion-validation defect is an authentication bypass — an attacker who can get one malformed or replayed assertion accepted is authenticated as an arbitrary subject, at an arbitrary AAL, in an arbitrary tenant.

Priority relative to siblings: `M2.6`, `M2.7`, and `M2.8` are all parallel-safe after `M2.1`. `M2.6` is the one that closes the proof gate, so it goes first. It is **product** work (a capability another part and another tenant consume), not infra/DX.

**Task id + Depends → Done when:** `M2.6` · Depends `M2.1 [x]` → *IdP-initiated + SP-initiated flows; metadata exchange fixtures*.

## 1. Scope

### In scope

- SAML 2.0 **Service Provider** role, via `github.com/crewjam/saml` v0.5.1 with an explicit `goxmldsig` v1.6.1 floor (D1).
- **SP metadata endpoint** — publishes the SP entity descriptor, its signing certificate and its ACS location.
- **Assertion Consumer Service (ACS)** — receives the SAML `Response` over HTTP-POST.
- **SP-initiated SSO** — the user starts at Asmita; Asmita builds an `AuthnRequest` and redirects to the tenant's IdP.
- **IdP-initiated SSO** — the IdP POSTs an unsolicited `Response` to the ACS (tenant opt-in; D4).
- **Per-tenant IdP configuration** — `authn.saml_idps`, holding the IdP metadata / signing certificates, the SSO URL, the algorithm policy and the attribute mapping.
- **Request correlation** — the SAML `AuthnRequest/@ID` and the `RelayState` handle are stored **on the pending OIDC authorization request** (`authn.auth_requests`), not in a parallel table (D2).
- **Assertion validation** — the full OWASP/OASIS checklist, with the library's gaps closed explicitly (D6).
- **Replay protection** — a one-time-use ledger enforced *before* any identity work happens (D5).
- **Attribute mapping** — assertion `AttributeStatement` → user attributes, using `Name` (never `FriendlyName`, which the spec forbids as an identifier) (D9).
- **Session completion** — via `opstorage.SetAuthRequestAuthorized`, `amr = ["saml"]`, AAL/ACR derived from the assertion's `AuthnStatement` (D10).
- **Audit** — `authn.saml.*` audit rows written in the same tx as the session creation.
- **Routes** under the tenant path, alongside the other auth-flow routes from `029`.

### Out of scope

- The SAML **Identity Provider** role (Asmita acting as an IdP) — a separate, much larger surface.
- **Single Logout (SLO)** — deferred; the SP role does not require it to satisfy the proof gate, and half-implemented SLO is worse than none.
- **Attribute release consent** screens (per-attribute consent).
- **Just-in-Time provisioning** beyond minimal mapping — the assertion's `NameID` must resolve to an existing user; no silent account creation.
- **SCIM** provisioning (M4).
- **The M5.1 admin console UI** for IdP configuration — M2.6 ships the server-side contract and storage; the console lands with M5.1.

## 2. Constraints (inherited)

- `github.com/crewjam/saml` is pre-committed in `docs/STRUCTURE.md` §5 for M2.6 — the pin and the dependency's justification must be updated in **the same change** that adds it.
- **Module boundaries are law.** `modules/authn` owns the `authn` schema. The directory module is reached only through `contract/` interfaces; never a join, never another module's tables.
- **Server-side validation is the only authority.** Nothing in an assertion is trusted because a client said so.
- **Tenant context comes from the verified session/route**, never from raw request input — including the SAML `RelayState`.
- **No secrets or PII in logs or URLs.** Assertion XML, attribute values, `NameID`, and certificate material are never logged.
- **Audit rows are append-only** and written in the **same transaction** as the mutation they describe.
- **Small-libs policy** — one runtime dependency, justified in `STRUCTURE.md` §5 in the same change.
- **Package firewall** — `crewjam/saml` types stay inside `internal/saml`; the surface the rest of `modules/authn` sees exposes plain Asmita types only.
- **Deny-closed** — an unreachable PDP/config or a validation error denies the login; it never falls through to "let them in".

## 3. Options considered

### 3.1 Library (Q3)

| Option | Trade-off | Evidence | Verdict |
| --- | --- | --- | --- |
| **`github.com/crewjam/saml` v0.5.1** + explicit `require github.com/russellhaering/goxmldsig v1.6.1` | The only mature Go SAML **SP** library. Provides `ServiceProvider` with `Metadata()`, `MakeRedirectAuthenticationRequest()`, `ParseResponse()`; the `possibleRequestIDs` argument to `ParseResponse` *is* the built-in `InResponseTo` correlation check. | research `library-landscape` §1–§3; ZITADEL, Grafana and StackRox all use it; Dex hand-rolls on the same primitives | **Chosen** |
| `github.com/zitadel/saml` | Maintained, but it is an **IdP-only** library (`pkg/provider`, `pkg/http`); the `/serviceprovider` package its README advertises **does not exist** in the published v0.4.1 tarball or `main`. | research `library-landscape` §6 (verified by downloading both tarballs) | Rejected — wrong role |
| `github.com/russellhaering/gosaml2` | A different (2.x) API surface, used by StackRox. Smaller ecosystem, fewer documented interop notes. | research `library-landscape` §2 | Rejected — weaker precedent |
| Hand-roll on `etree` + `goxmldsig` (Dex's approach) | Maximum control; no middleware-shaped API to work around. | research `library-landscape` §7 | Rejected — re-implementing XML-DSig reference resolution is exactly the class of bug `CVE-2026-33487` lives in |
| Write SAML from scratch | No dependency at all. | — | Rejected — XML canonicalisation, XSW defence and assertion conditions are security-critical and large |

**Cost of the rejected crewjam-based options:** `crewjam/saml` is `v0.x` (breaking changes permitted), its upstream `main` has been frozen since 2025-05-09, and it has five historical advisories. Section 3.4 and the ADR make that cost explicit and bounded rather than hidden.

### 3.2 Request correlation — where the SAML state lives (Q1)

| Option | Trade-off | Evidence | Verdict |
| --- | --- | --- | --- |
| **Reuse `authn.auth_requests`** — add `saml_request_id` + `saml_relay_state` columns; the pending OIDC auth request *is* the tracker | One expiry, one purge, one row. The SAML correlation lives exactly where the thing it correlates to lives. | research `request-tracker-pattern` §9 — ZITADEL stores `SAMLRequestID` on `domain.AuthRequest`; Keycloak stores it as a client note on the auth session; **Dex uses the OIDC auth request ID verbatim as the SAML request ID** | **Chosen** |
| A separate `authn.saml_requests` table | Cleaner in isolation. | — | Rejected — two expiries, two purges, and a synchronisation bug waiting to happen (research §9) |
| `crewjam/saml`'s built-in cookie tracker | Zero code. | — | Rejected — **fails on the POST binding**: the browser drops the cookie on the cross-site ACS POST; default TTL is 90 s; the cookie is signed with the SP's *private key*, so a key rotation kills in-flight logins; and it cannot satisfy Asmita's audit requirement (research §6) |

### 3.3 `RelayState` shape (Q2)

| Option | Trade-off | Evidence | Verdict |
| --- | --- | --- | --- |
| **(B) A separate short opaque handle**, stored in `authn.auth_requests.saml_relay_state`, mapping to the row | One extra column; buys concurrent SAML logins against one auth request and keeps the SAML protocol ID opaque and SAML-native. | research `request-tracker-pattern` §9 — ZITADEL's native-SAML `sp.LoginURL(authRequest.GetID())` uses a *storage-generated* ID distinct from the protocol request ID | **Chosen** |
| (A) `RelayState` = the auth request's own `id` | Zero new state. | Dex's model (research §9) | Rejected — no room for a second concurrent login on one auth request; the row ID is long and is not SAML-native |
| (C) `RelayState` = a signed JWT | Self-describing; no lookup for the correlation itself. | Keycloak's model | Rejected — the SAML binding caps `RelayState` at 80 bytes, which is exactly why `crewjam` abandoned JWT `RelayState` ("relayState is limited to 80 bytes but also must be integrity protected … we cannot use a JWT because it is way too long"); and it still needs server state for the one-time-use ledger |

### 3.4 Dependency posture (Q4)

`crewjam/saml` **cannot deliver its own security fix**. Every published version — v0.4.14, v0.5.0, v0.5.1 — *and* its unreleased `main` — pins a `goxmldsig` inside the affected range of **CVE-2026-33487 / GHSA-479m-364c-43vc** (`GO-2026-4753`, CVSS 8.1 `AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:H/A:N`, CWE-347/CWE-682, published 2026-03-18): `validateSignature` takes the address of a range loop variable, so the verified `Reference` always resolves to the *last* reference in `SignedInfo` — an attacker can substitute the content of one signed element for another and the signature still validates. `goxmldsig` is fixed in **v1.6.0**; the upstream fix PR (`crewjam/saml#662`) is still open and upstream `main` has been frozen since 2025-05-09.

**Therefore: upgrading `crewjam/saml` alone does not fix it, and neither does tracking `main`.** Asmita must carry an explicit **`require github.com/russellhaering/goxmldsig v1.6.1`** in `modules/authn/go.mod`. This is the established ecosystem pattern — Grafana, ZITADEL and StackRox all pin the fixed `goxmldsig` directly rather than forking (research `patch-vigilance` §5; Teleport, which forked `crewjam/saml`, is **still exposed** at `goxmldsig` v1.4.0 — a warning against treating a fork as a mitigation).

A direct `require` (not a `replace`) is used because Go's minimal version selection only ever *raises* versions, so the floor survives any future `go mod tidy` or a `go get` of a *lower* version of another dependency; and it stays visible in the module's own `go.mod`, so `govulncheck`, `go list -m all` and every other scanner sees it. The override also modernises the whole transitive subtree (etree v1.5.0 → v1.7.0, clockwork v0.2.2 → v0.5.0).

**Verified empirically on 2026-10-22** (go1.26.3, govulncheck v1.9.0): with the v1.4.0 pin, `govulncheck` reports `GO-2026-4753` with exit code 3; with the explicit v1.6.1 override the finding **disappears entirely** from the report.

### 3.5 Design granularity

One doc. M2.6 is a single bounded concern (one role, one module, one migration, one dependency, one set of routes) and does not warrant the `026`/`023` umbrella-plus-sub-designs split — those were warranted by an ADR, a credential model, a ceremony surface and a policy surface. The ADR that the patch-vigilance posture demands is a **separate** `docs/decisions/NNN-saml-patch-vigilance.md`, per `asmita-structure`.

## 4. Shared decisions (normative)

- **D1 — Library and pin.** `github.com/crewjam/saml v0.5.1` with an explicit `require github.com/russellhaering/goxmldsig v1.6.1` (D1 detail in §3.4). The `goxmldsig` floor is a **tested invariant**, not a one-time edit: a test asserts the resolved version is ≥ v1.6.0.
- **D2 — The tracker is the auth request.** The SAML `AuthnRequest/@ID` and the `RelayState` handle are columns on `authn.auth_requests`. No `saml_requests` table (§3.2).
- **D3 — `RelayState` is a short opaque handle**, generated server-side, stored in `authn.auth_requests.saml_relay_state`, unique per tenant (§3.3). It is **never** derived from, or decodable to, the row's primary key.
- **D4 — IdP-initiated is supported but opt-in per tenant.** It cannot be otherwise: the task's *Done when* names it. `crewjam`'s `AllowIDPInitiated = true` **disables the `InResponseTo` check entirely** (`service_provider.go`: `if sp.AllowIDPInitiated { requestIDvalid = true }`), so Asmita supplies its **own** `sp.ValidateRequestID` hook (D6/D5) rather than accepting the library's default. IdP-initiated assertions carry no `InResponseTo` and no `RelayState`; the tenant must have `idp_initiated_enabled = true`, and every such login is audited and rate-limited.
- **D5 — Replay protection is a one-time-use ledger, enforced early.** The `InResponseTo` check does **not** provide one-time use — a replayed `Response` carries the same `InResponseTo` and passes it. The real guard is a conditional claim on the pending auth request, executed **before** any identity work:
  `UPDATE authn.auth_requests SET saml_consumed_at = now() WHERE tenant_id = $1 AND saml_relay_state = $2 AND saml_consumed_at IS NULL RETURNING id, saml_request_id`.
  Zero rows ⇒ the request was already consumed or does not exist ⇒ deny. This ordering matters: research `request-tracker-pattern` §3 found that ZITADEL's crewjam path re-parses and re-links the user *before* the code-exchange guard fires; Asmita claims the row first.
- **D6 — Validation is library-plus-explicit.** `crewjam` performs signature validation, `Conditions` (`NotBefore`/`NotOnOrAfter`), `AudienceRestriction`, `Issuer` and `SubjectConfirmationData` checks, and it validates the `InResponseTo` against `possibleRequestIDs`. It does **not** check: the SAML `Version` attribute, `SubjectConfirmation/@Method`, `AuthnStatement/@SessionNotOnOrAfter`, or `AuthnContextClassRef`. Asmita adds those four explicitly (§5.5). It also sets `sp.ValidateAudienceRestriction` and `sp.ValidateRequestID` hooks.
- **D7 — Signature-algorithm policy is per-tenant.** OWASP says reject SHA-1 outright; the SAML Redirect binding spec mandates `rsa-sha1` support and Entra ID's IdP-federation guide requires an `rsa-sha1` digest. These conflict, so the algorithm allow-list is **tenant configuration**, defaulting to **SHA-256 only**, with SHA-1 reachable only by explicit per-tenant opt-in and an audit trail of that opt-in (research `protocol-mechanics` §4).
- **D8 — One IdP-config table.** `authn.saml_idps`, owned by `modules/authn`, tenant-scoped, holds the IdP metadata or certificate PEM, the SSO URL, the algorithm policy, the attribute mapping and the IdP-initiated flag. M5.1's console will manage it; M2.6 ships the storage and the server-side contract.
- **D9 — Attribute mapping keys on `Name`, never `FriendlyName`.** The SAML spec states `FriendlyName` "MUST NOT be used as a basis for formally identifying SAML attributes". The mapping is a `jsonb` object of `saml_attribute_name → directory_attribute_key`.
- **D10 — Session completion reuses the M2.2 seam.** `amr = ["saml"]`; `acr` = `urn:asmita:aal1` or `urn:asmita:aal2` per the assertion's `AuthnContextClassRef`; `aal` = 1 or 2 correspondingly. AAL2 is granted **only** when the IdP asserts a recognised MFA context — never inferred.
- **D11 — `NameID` must resolve to an existing user.** No just-in-time provisioning. An unknown `NameID` fails the login, is audited, and — like every other unknown-subject case in the platform — returns the same response as any other failure (no enumeration oracle).
- **D12 — Package firewall.** `crewjam/saml` types never escape `internal/saml`. The interface the rest of `modules/authn` consumes is a plain Asmita type (`saml.Assertion`-free).
- **D13 — The SP reuses the tenant's existing signing key, and gains an X.509 certificate column.** SAML SP metadata must publish a `KeyDescriptor` carrying an X.509 certificate (`saml.ServiceProvider.Certificate *x509.Certificate`), but `authn.signing_keys` stores only JWKs — `private_jwk` (AES-256-GCM sealed) and `public_jwk`. There is no certificate to publish. Asmita therefore adds a **`certificate_pem text NULL`** column to `authn.signing_keys` (additive migration), holding a self-signed certificate for the tenant's key. This keeps **one** key lifecycle per tenant — the same key the OIDC JWKS publishes, rotated by the same drill (M2.8) — instead of a second SAML-specific key store. The SP's XML-DSig algorithm is RSA-SHA256 (D7); the tenant's key must therefore be an RSA key, and the SAML SP is disabled for a tenant whose key algorithm cannot sign XML-DSig.
- **D14 — The SP never fetches remote IdP metadata at request time.** The IdP's metadata or signing certificates are stored in `authn.saml_idps` (D8) at configuration time. Nothing in the request path performs an outbound HTTP fetch to an IdP-supplied URL — that is an SSRF surface and a availability dependency on the customer's IdP being up. The one legitimate fetch (metadata at configuration time) is an administrator action, not a request-path action, and is out of M2.6's scope (§1).

## 5. Implementation walkthrough

### 5.1 Files created / modified

| File | Action | Purpose |
| --- | --- | --- |
| `modules/authn/go.mod` | modify | add `crewjam/saml v0.5.1` + `goxmldsig v1.6.1` floor |
| `modules/authn/internal/saml/doc.go` | create | package documentation |
| `modules/authn/internal/saml/sp.go` | create | `ServiceProvider` construction from tenant config; the `ValidateRequestID` / `ValidateAudienceRestriction` hooks; the SP signer/certificate from `authn.signing_keys` (D13) |
| `modules/authn/internal/saml/store.go` | create | `IDPStore` interface + `PostgresIDPStore` |
| `modules/authn/internal/saml/assertion.go` | create | assertion → plain Asmita `Identity` (subject, attributes, AAL/ACR); the explicit D6 checks |
| `modules/authn/internal/saml/handlers.go` | create | metadata handler, ACS handler, SP-initiated redirect handler |
| `modules/authn/internal/saml/tracker.go` | create | the `Tracker` implementation over `authn.auth_requests` (D2, D5) |
| `modules/authn/internal/flows/saml.go` | create | route wiring on the `029` flows surface |
| `modules/authn/migrations/000005_saml.up.sql` | create | `authn.saml_idps` |
| `modules/authn/migrations/000005_saml.down.sql` | create | rollback |
| `modules/authn/migrations/000006_saml_tracking.up.sql` | create | additive `ALTER`s: the tracking columns + `signing_keys.certificate_pem` |
| `modules/authn/migrations/000006_saml_tracking.down.sql` | create | rollback |
| `modules/authn/internal/saml/*_test.go` | create | unit + fixture tests |
| `docs/STRUCTURE.md` §5 | modify | the pin and its justification, in the same change |
| `docs/decisions/005-saml-patch-vigilance.md` | create | the ADR demanded by §3.4 |

### 5.2 Schema (verbatim, idempotent)

`modules/authn/migrations/000005_saml.up.sql` — follows the established `authn` schema pattern verbatim (`000002`/`000003`): `tenant_id text` + `region text`, `CREATE TABLE IF NOT EXISTS`, `FORCE` RLS with a **created** tenant policy, and least-privilege grants.

```sql
-- M2.6: SAML Service Provider — per-tenant IdP configuration.
CREATE TABLE IF NOT EXISTS authn.saml_idps (
  tenant_id             text NOT NULL CHECK (tenant_id <> ''),
  region                text NOT NULL,
  id                    text PRIMARY KEY,
  entity_id             text NOT NULL,
  metadata_url          text,
  metadata_xml          bytea,
  certificate_pem       text,
  sso_url               text NOT NULL,
  name_id_format        text NOT NULL DEFAULT 'unspecified',
  signature_algorithms  text[] NOT NULL DEFAULT '{http://www.w3.org/2001/04/xmldsig-more#rsa-sha256}',
  attribute_mapping     jsonb NOT NULL DEFAULT '{}'::jsonb,
  idp_initiated_enabled boolean NOT NULL DEFAULT false,
  enabled               boolean NOT NULL DEFAULT false,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT saml_idps_tenant_id   UNIQUE (tenant_id, id),
  CONSTRAINT saml_idps_tenant_entity UNIQUE (tenant_id, entity_id)
);

CREATE INDEX IF NOT EXISTS ix_saml_idps_tenant_enabled
  ON authn.saml_idps (tenant_id) WHERE enabled = true;

-- RLS: FORCE, tenant-scoped, one policy per table (mirrors 000003).
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['saml_idps'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE  ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

-- Grants: tenant_app gets request-path DML; system_batch gets ALL for the
-- admin/purge path (mirrors webauthn_users).
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.saml_idps TO tenant_app;
GRANT ALL ON authn.saml_idps TO system_batch;
```

**Why `tenant_id text`, not `uuid`:** every existing `authn` table uses `text NOT NULL CHECK (tenant_id <> '')` (`authn.sessions`, `authn.clients`, `authn.auth_requests`, `authn.webauthn_users`). The tenant identifier in Asmita is a text slug, not a UUID — using `uuid` would silently make the RLS policy's `tenant_id = current_setting('app.tenant_id', true)` comparison always false and every row invisible. The same applies to the user identifier: it is the `subject` (`text`), matching `authn.sessions.subject`.

`modules/authn/migrations/000006_saml_tracking.up.sql` (additive; never edits `000001`):

```sql
-- M2.6: SAML request correlation, stored on the pending OIDC authorization request
-- (the tracker IS the auth request — no parallel saml_requests table).
ALTER TABLE authn.auth_requests
  ADD COLUMN IF NOT EXISTS saml_request_id  text,
  ADD COLUMN IF NOT EXISTS saml_relay_state text,
  ADD COLUMN IF NOT EXISTS saml_issuer      text,
  ADD COLUMN IF NOT EXISTS saml_consumed_at timestamptz;

CREATE UNIQUE INDEX IF NOT EXISTS ix_auth_requests_saml_relay_state
  ON authn.auth_requests (tenant_id, saml_relay_state)
  WHERE saml_relay_state IS NOT NULL;

CREATE INDEX IF NOT EXISTS ix_auth_requests_saml_request_id
  ON authn.auth_requests (tenant_id, saml_request_id)
  WHERE saml_request_id IS NOT NULL;

-- D13: SAML SP metadata must publish an X.509 KeyDescriptor, but
-- authn.signing_keys stores only JWKs. Add the self-signed certificate for the
-- tenant's key so the SP reuses ONE key lifecycle (the same key the OIDC JWKS
-- publishes, rotated by the same M2.8 drill).
ALTER TABLE authn.signing_keys
  ADD COLUMN IF NOT EXISTS certificate_pem text;
```

**No `region` column is added** — `authn.auth_requests` already carries it (STRUCTURE rule 7). **No new RLS policy** — both tables already have `FORCE` RLS with the tenant policy from `000001`; `ALTER TABLE … ADD COLUMN` does not change that. **No new grants** — `tenant_app` already holds `SELECT, INSERT, UPDATE, DELETE` on `authn.auth_requests` and `SELECT` on `authn.signing_keys` from `000001`.

**No cross-schema foreign key:** the SAML subject links to a directory user through the existing `contract/` seam, never a join (STRUCTURE rule 2).

### 5.3 Key signatures

```go
// internal/saml/store.go

// IDPConfig is the tenant's SAML IdP configuration.
type IDPConfig struct {
    TenantID            tenancy.Tenant
    Region              string
    EntityID            string
    MetadataURL         string
    MetadataXML         []byte
    CertificatePEM      string
    SSOURL              string
    NameIDFormat        string
    SignatureAlgorithms []string
    AttributeMapping    map[string]string
    IdPInitiatedEnabled bool
    Enabled             bool
}

// IDPStore persists SAML IdP configuration, tenant-scoped.
type IDPStore interface {
    Get(ctx context.Context, t tenancy.Tenant, entityID string) (*IDPConfig, error)
    List(ctx context.Context, t tenancy.Tenant) ([]*IDPConfig, error)
    Upsert(ctx context.Context, t tenancy.Tenant, cfg *IDPConfig) error
}
```

```go
// internal/saml/assertion.go

// Identity is the plain, library-free result of validating a SAML assertion.
type Identity struct {
    Subject    string
    Attributes map[string][]string
    AAL        int
    ACR        string
    AMR        []string
    SessionNotOnOrAfter *time.Time
    AuthnInstant      time.Time
}
```

```go
// internal/saml/sp.go

// Builder constructs a per-tenant saml.ServiceProvider from its IdP configuration.
type Builder struct {
    // ... key material, issuer resolution, clock
}

// Build returns a configured ServiceProvider for the given tenant configuration.
// It returns ErrNoIdP when the tenant has no enabled SAML IdP configured.
func (b *Builder) Build(ctx context.Context, t tenancy.Tenant, cfg *IDPConfig) (*saml.ServiceProvider, error)
```

```go
// internal/saml/handlers.go

// Tracker correlates an in-flight SAML request with the pending OIDC authorization request.
type Tracker interface {
    // Begin records the SAML request ID and RelayState handle against the pending auth request.
    Begin(ctx context.Context, t tenancy.Tenant, authRequestID, samlRequestID, relayState string) error
    // Claim atomically marks the pending auth request consumed and returns its SAML request ID.
    // It returns ErrNoPendingRequest when the request is unknown or already consumed.
    Claim(ctx context.Context, t tenancy.Tenant, relayState string) (samlRequestID string, err error)
}
```

**The `Tracker` interface is the seam.** `internal/saml` defines it (consumer-defined, per STRUCTURE rule 6); the implementation lives in `internal/opstorage` or `internal/session` next to the `authn.auth_requests` access it already owns. The library's own `samlsp.RequestTracker` is **not** used — its `http.ResponseWriter`/`*http.Request` shape does not fit Asmita's tenant-context middleware and its cookie default fails the POST binding (research §6).

### 5.4 Routes

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/{tenant}/saml/metadata` | SP metadata XML for IdP registration |
| `GET` | `/{tenant}/saml/login` | SP-initiated — redirect to the IdP with an `AuthnRequest` |
| `POST` | `/{tenant}/saml/acs` | Assertion Consumer Service — receives the SAML `Response` |

All three are registered on the `029` flows surface, under the tenant path, and resolve the tenant from the **route context** — never from request input.

### 5.5 Flow — SP-initiated

1. The user arrives at the OIDC `/authorize` endpoint; the OP creates the pending `authn.auth_requests` row (`016`/`023a`).
2. The user chooses "Sign in with SAML"; the handler resolves the tenant's enabled `authn.saml_idps` row. No enabled IdP ⇒ the option is not offered and the route returns a safe error.
3. A fresh `AuthnRequest/@ID` is generated; a short opaque `RelayState` handle is generated (D3).
4. `Tracker.Begin` writes `saml_request_id`, `saml_relay_state` and `saml_issuer` onto the pending auth request, in one tx.
5. `MakeRedirectAuthenticationRequest(relayState)` produces the redirect to the IdP's SSO URL; the browser is redirected.
6. The IdP POSTs the `Response` to the ACS.

### 5.6 Flow — the ACS leg (both flows converge here)

1. Parse the POST body for `SAMLResponse`; reject a missing or oversized body.
2. Look up the pending auth request by `RelayState` (D3). **IdP-initiated** has no `RelayState` — handle that branch separately.
3. **Claim first.** `Tracker.Claim` performs the conditional `UPDATE … WHERE saml_consumed_at IS NULL RETURNING …` (D5). Zero rows ⇒ deny. This happens **before** the assertion is even parsed, so a replay cannot reach user-linking.
4. Build the `saml.ServiceProvider` for the tenant (D1) and call `ParseResponse(req, possibleRequestIDs)`, where `possibleRequestIDs` is the claimed `saml_request_id` (or, for IdP-initiated, an empty list — see D4/D6).
5. Apply the explicit D6 checks the library does not make: SAML `Version`, `SubjectConfirmation/@Method`, `AuthnStatement/@SessionNotOnOrAfter`, `AuthnContextClassRef`.
6. Map attributes via `cfg.AttributeMapping` (D9); resolve `NameID` to a directory user through the `contract/` seam (D11).
7. Derive AAL/ACR from `AuthnContextClassRef` (D10) — AAL2 only on a recognised MFA context.
8. Complete the session via `opstorage.SetAuthRequestAuthorized(tenant, authRequestID, subject, amr, acr, authTime, device)` — the same seam passkeys use.
9. Write the `authn.saml.*` audit rows **in the same tx** as the session creation.
10. Redirect the user to the original destination.

**IdP-initiated branch:** no `RelayState`, no pending auth request. The tenant must have `idp_initiated_enabled = true`; the assertion is validated in full; the `NameID` resolves to a user; a session is created directly (not via a pending auth request) with `amr = ["saml"]`; the user lands on the tenant's default post-login page. There is **no** one-time-use ledger for this flow — which is precisely why it is opt-in, audited and rate-limited (D4).

### 5.7 IdP-initiated security posture (the honest part)

The research is unambiguous: **IdP-initiated SAML cannot carry the `InResponseTo` correlation that SP-initiated SAML uses**, and `crewjam`'s `AllowIDPInitiated` flag disables that check rather than weakening it. Consequently an IdP-initiated assertion is, by construction, a **replayable** assertion until its `Conditions/NotOnOrAfter` expires. This is a property of the SAML profiles, not of Asmita's implementation.

Asmita's posture, stated plainly so it can be reviewed:

- IdP-initiated is **off by default** per tenant and must be enabled explicitly.
- The assertion's short validity window bounds the replay window; the SP refuses assertions whose `NotOnOrAfter` has passed (library-enforced).
- Every IdP-initiated login is audited with its IdP entity ID and assertion issuer, so replay is detectable after the fact.
- The ACS rate-limits per tenant and per source.
- The `SubjectConfirmationData/@Recipient` must equal our ACS URL (library-enforced), which blocks an assertion minted for a different SP.
- The alternative — refusing IdP-initiated entirely — contradicts the task's *Done when*, so it is not available; this trade-off is recorded here for the user's review.

### 5.8 Edge cases (enumerated)

| Case | Behaviour |
| --- | --- |
| Missing `SAMLResponse` in the POST body | 400, generic error, no detail leakage |
| Oversized POST body | 413 before parsing |
| Malformed base64 / XML | 400, generic error |
| Unsigned assertion | rejected by the library (`WantAssertionsSigned` default) |
| Signature present but invalid | rejected; the `goxmldsig` v1.6.1 floor prevents the substitution class |
| Assertion expired (`NotOnOrAfter` in the past) | rejected |
| Assertion not yet valid (`NotBefore` in the future) | rejected; small clock skew allowance only |
| Wrong `Audience` | rejected via the `ValidateAudienceRestriction` hook |
| Wrong `Issuer` | rejected |
| `Destination` ≠ our ACS URL | rejected |
| `SubjectConfirmationData/@Recipient` ≠ our ACS URL | rejected |
| `SubjectConfirmation/@Method` not `bearer` | rejected (D6 explicit check) |
| SAML `Version` ≠ `2.0` | rejected (D6 explicit check) |
| `InResponseTo` mismatch | rejected via the `ValidateRequestID` hook |
| `RelayState` unknown | rejected — no pending auth request |
| `RelayState` already consumed (replay) | rejected by the D5 conditional claim |
| IdP-initiated while the tenant has it disabled | rejected |
| IdP-initiated with an unknown `NameID` | rejected, audited, indistinguishable from any other failure |
| Attribute missing from the assertion but required by the mapping | rejected |
| Attribute present but not mapped | ignored (never silently mapped by `FriendlyName`) |
| IdP metadata unreachable at configuration time | configuration rejected with a clear error; **runtime never fetches remote metadata** (SSRF surface) |
| `authn.saml_idps` row disabled between the SP-initiated leg and the ACS leg | the ACS leg re-reads the config and fails closed |
| Two concurrent SAML logins against one auth request | distinct `RelayState` handles (D3) |
| SAML `Version`/`SubjectConfirmation` fields absent | rejected (D6) |

### 5.9 Transaction boundaries

- `Tracker.Begin` — one tx: the `UPDATE authn.auth_requests SET saml_request_id, saml_relay_state, saml_issuer …`.
- `Tracker.Claim` — one tx: the conditional `UPDATE … WHERE saml_consumed_at IS NULL RETURNING …`.
- Session creation + `authn.saml.*` audit rows — **one tx** (STRUCTURE rule 3). The session store already owns this seam (`internal/session/store.go` `RecordAudit` inside the session-creation tx).

## 6. Test plan

### 6.1 Unit — `internal/saml`

| # | Assertion |
| --- | --- |
| U1 | `Build` returns `ErrNoIdP` when the tenant has no enabled IdP row |
| U2 | `Build` produces a `ServiceProvider` whose metadata names the tenant's ACS URL |
| U3 | The `ValidateRequestID` hook accepts an `InResponseTo` equal to the claimed request ID |
| U4 | The `ValidateRequestID` hook rejects an `InResponseTo` that is not the claimed request ID |
| U5 | The `ValidateRequestID` hook rejects an empty `InResponseTo` when the tenant has IdP-initiated disabled |
| U6 | The `ValidateRequestID` hook accepts an empty `InResponseTo` only when the tenant has IdP-initiated enabled |
| U7 | An assertion with `Version != "2.0"` is rejected |
| U8 | An assertion with `SubjectConfirmation/@Method != bearer` is rejected |
| U9 | An assertion with an expired `AuthnStatement/@SessionNotOnOrAfter` is rejected |
| U10 | An unknown `AuthnContextClassRef` maps to AAL 1, never AAL 2 |
| U11 | A recognised MFA `AuthnContextClassRef` maps to AAL 2 and `urn:asmita:aal2` |
| U12 | Attribute mapping keys on `Name`; an attribute matched only by `FriendlyName` is **not** mapped |
| U13 | A multi-valued attribute maps to every value |
| U14 | An unmapped assertion attribute is ignored |
| U15 | A required mapped attribute absent from the assertion fails the mapping |
| U16 | `Claim` on an already-claimed relay state returns `ErrNoPendingRequest` |
| U17 | The relay-state handle is unique per tenant |
| U18 | The relay-state handle is not derived from the auth request's primary key |

### 6.2 Integration — fixtures

| # | Assertion |
| --- | --- |
| I1 | `GET /{tenant}/saml/metadata` returns a metadata document containing the SP entity ID, the ACS URL and the signing certificate |
| I2 | `GET /{tenant}/saml/login` issues a 302 to the IdP SSO URL carrying a DEFLATE-encoded `SAMLRequest` and the `RelayState` handle |
| I3 | After `GET /saml/login`, the pending `authn.auth_requests` row carries the SAML request ID and the relay-state handle |
| I4 | `POST /{tenant}/saml/acs` with a valid signed assertion completes a session with `amr = ["saml"]` and the expected AAL |
| I5 | `POST /saml/acs` with an invalid signature completes **no** session and writes a failure audit row |
| I6 | `POST /saml/acs` with a replayed assertion (same `RelayState`, same `Response`) completes **no** session — the D5 claim fails |
| I7 | `POST /saml/acs` with a valid assertion for tenant A cannot complete a tenant B auth request |
| I8 | The session-creation tx writes the `authn.saml.*` audit row atomically — rolling the tx back leaves neither |
| I9 | An IdP-initiated `POST /saml/acs` with no `RelayState` completes a session **only** when the tenant has IdP-initiated enabled |
| I10 | An IdP-initiated `POST /saml/acs` with no `RelayState` is rejected when the tenant has IdP-initiated disabled |
| I11 | Migration `000005` + `000006` replay up → down → up → down cleanly |
| I12 | `govulncheck` reports no finding for `goxmldsig` in `modules/authn` — the D1 floor is an asserted invariant |

### 6.3 Verify commands

```
go build ./modules/authn/... ./cmd/asmita/...
go test ./modules/authn/...
make check
make test-integration
govulncheck ./...            # run per module (see §7.4)
```

## 7. Consequence analysis, risks & rollback

### 7.1 Consequences

(a) The `authn` schema gains one table (`saml_idps`) and four columns on `authn.auth_requests`. (b) The tenant path gains three routes. (c) `crewjam/saml` and four transitive dependencies enter the tree and must be monitored (ADR). (d) Federation becomes a per-tenant configuration surface that M5.1's console will expose. (e) `modules/authn` gains a **second** way to complete a session (IdP-initiated, with no pending auth request) — the first outside the `authn.auth_requests` flow.

### 7.2 Risks

| Risk | Likelihood | Mitigation |
| --- | --- | --- |
| A signature-validation bypass reaches production | Medium (the class of bug is real and has a live CVE in the dependency tree) | The D1 `goxmldsig` v1.6.1 floor, asserted by test I12; the library's own signature handling; the ADR's monitoring clause |
| IdP-initiated replay | **High by protocol construction** | Opt-in per tenant (§5.7); audited; rate-limited; bounded by the assertion's validity window |
| Upstream `crewjam/saml` is frozen | High | The D1 override means a security fix can land **without** an upstream release; the ADR defines the swap criteria |
| `crewjam/saml` is `v0.x` and may break | Medium | The pin is explicit; the usage is confined to `internal/saml`; the firewall means a bump touches one package |
| `go mod tidy` in `modules/directory` / `cmd/asmita` still fails | Medium | Pre-existing, unrelated to SAML; the D1 dependency is added to `modules/authn` only, whose `go.mod` was repaired in the same change (the `audit/contract` require/replace was ambiguous) |
| The Go toolchain is below the advisory floor (21 stdlib findings on go1.26.3) | High | **Surfaced to the user below** — not in M2.6's scope to bump the toolchain, but it gates any govulncheck-based CI gate |

### 7.3 Rollback

- `000006_saml_tracking.down.sql` drops the four columns; `000005_saml.down.sql` drops the table.
- The three routes are unwired in one commit.
- The dependency is removed from `modules/authn/go.mod`.
- No data outside the `authn` schema is touched. Rows in `authn.auth_requests` gained four nullable columns, so the down-migration is safe with in-flight rows present.

### 7.4 Same-change docs

- [ ] `docs/STRUCTURE.md` §5 — the `crewjam/saml` pin, the `goxmldsig` floor, and the justification, updated in the same change that adds the dependency.
- [ ] `docs/decisions/005-saml-patch-vigilance.md` — the ADR (monitoring signals, cadence, escalation, the transitive-override invariant, swap criteria, the CI gate).
- [ ] `modules/authn/README.md` — the new package and the new routes.
- [ ] `docs/STRUCTURE.md` §5 env inventory — if the SP signing key is configured from the environment.
- [ ] This doc + its HTML companion.

## 8. Counter-questions (for the user, one at a time)

**Q1 — IdP-initiated support and its replay consequence.** The task's *Done when* names "IdP-initiated + SP-initiated flows", so refusing IdP-initiated is not available. But IdP-initiated SAML **cannot** carry the `InResponseTo` correlation that SP-initiated SAML uses, and `crewjam`'s `AllowIDPInitiated` flag *disables* the check rather than weakening it — an IdP-initiated assertion is therefore replayable until its validity window expires. This is a property of the SAML profiles, not of Asmita's code.

- **Option A — support it, opt-in per tenant (recommended).** The tenant explicitly enables it; every such login is audited and rate-limited; the assertion's short validity window bounds the replay window; the `Recipient` and `Destination` checks still apply. Cost: an accepted, documented residual risk.
- **Option B — support it, enabled by default.** Lower friction; a materially larger residual risk on every tenant.
- **Option C — SP-initiated only.** Strongest security posture, but contradicts the task's *Done when* and the Part 3 proof gate.

**Recommendation: A.** The user's answer is recorded in §8.1 below.

**Q2 — `RelayState` shape.** Option B (a separate short opaque handle column) is recommended in §3.3; option A (the auth request's own row ID) is the zero-new-state alternative; option C (a signed JWT) is rejected on the 80-byte binding limit.

**Q3 — the library's maintenance posture.** `crewjam/saml` upstream has been frozen since 2025-05-09 and cannot deliver its own security fix; the D1 `goxmldsig` override is what closes CVE-2026-33487. Accepting that posture (with the ADR's monitoring and swap criteria) versus deferring SAML until an alternative appears.

**Q4 — the toolchain advisory floor.** `govulncheck` reports **21 reachable standard-library vulnerabilities** on the repo's `go1.26.3` (fixed by `go1.26.10`). Raising the toolchain floor is a repo-wide, cross-cutting change — **not** M2.6 product scope. It is surfaced here because the ADR's CI gate cannot be green until it is.

### 8.1 Numbered open items

_(to be filled as the questions are answered)_

## 9. Self-grill (round 1)

**Verdict:** APPROVED WITH CHANGES — all changes applied in-doc.

| # | Finding | Issue | Fix applied |
| --- | --- | --- | --- |
| F1 | The draft pinned `crewjam/saml v0.4.14` and said nothing about `goxmldsig` | Every published version of `crewjam/saml` pins a `goxmldsig` inside the affected range of **CVE-2026-33487** (signature-validation bypass). The draft would have shipped a known-vulnerable dependency tree. | D1: pin v0.5.1 + an explicit `goxmldsig v1.6.1` floor, with the empirical govulncheck evidence and the ecosystem precedent; asserted by test I12 |
| F2 | The draft proposed a separate `authn.saml_idps` table for the request tracker | Two expiries, two purges, a synchronisation bug waiting to happen. | D2: the tracker **is** the pending `authn.auth_requests` row; the migration adds four columns instead of a table |
| F3 | The draft had no replay-protection design | The `InResponseTo` check does not provide one-time use — a replayed `Response` passes it. | D5: a conditional one-time-use claim, executed **before** any identity work; enumerated in §5.8 and tested by I6 |
| F4 | The draft assumed `crewjam`'s default `ValidateRequestID` | `AllowIDPInitiated = true` disables the check entirely. | D4/D6: Asmita supplies its own `ValidateRequestID` hook and the four checks the library omits (Version, SubjectConfirmation/@Method, SessionNotOnOrAfter, AuthnContextClassRef) |
| F5 | The draft used `crewjam`'s `samlsp.RequestTracker` | Its `http.ResponseWriter`/`*http.Request` shape does not fit the tenant-context middleware, and its cookie default **fails on the POST binding** (the browser drops the cookie on the cross-site ACS POST). | §5.3: an Asmita-owned `Tracker` interface backed by `authn.auth_requests`; the library's tracker is not used |
| F6 | The draft had no §0 preamble, no full DDL, no implementation walkthrough, no edge-case table, no rollback | AGENTS.md §0 requires implementation-ready detail; a doc an implementer must guess from is a grill REWORK. | §0 rewritten in the required order; §5.2 verbatim DDL; §5.3 signatures; §5.8 edge-case table; §6 enumerated assertions; §7.3 rollback; §7.4 same-change docs |
| F7 | The draft's test plan was a checklist, not assertions | A checklist cannot fail. | §6 rewritten as 18 unit + 12 integration assertions, each stating what it proves |
| F8 | The draft did not mention the SHA-1 algorithm conflict | OWASP rejects SHA-1 outright; the SAML Redirect binding mandates `rsa-sha1`, and Entra ID's federation guide requires it. | D7: a per-tenant algorithm allow-list, SHA-256 by default, SHA-1 only by explicit opt-in |
| F9 | The draft did not consider `FriendlyName` | The SAML spec forbids using `FriendlyName` as the basis for formally identifying an attribute. | D9: mapping keys on `Name`; test U12 asserts a `FriendlyName`-only attribute is not mapped |
| F10 | The draft did not state the IdP-initiated replay trade-off | Leaving it implicit would hide a real residual risk from the reviewer. | §5.7 states it plainly, and Q1 puts it to the user as a decision |
| F11 | The draft did not consider the `go mod tidy` breakage | `modules/authn/go.mod` carried an ambiguous `require modules/audit/contract` + `replace … => ../../modules/audit`, which made `go mod tidy` fail — so the dependency could not be added cleanly. | Repaired in the same change: the require/replace now names the `modules/audit` module, `go mod tidy` succeeds, and the stale `crewjam/saml v0.4.14` / `goxmldsig v1.3.0` indirect pins are gone |
| F12 | The draft did not address the SAML signing key | The SP needs a key to sign `AuthnRequest`s and publish in its metadata. | D13: the tenant's **existing** `authn.signing_keys` key is reused; a `certificate_pem` column is added because `signing_keys` stores only JWKs and SAML metadata needs an X.509 `KeyDescriptor`; one key lifecycle, rotated by the same M2.8 drill |
| F13 | The draft's `saml_idps` DDL enabled RLS but **created no policy and granted no privileges** | `ALTER TABLE … ENABLE/FORCE ROW LEVEL SECURITY` with no policy is deny-all — the table would be permanently invisible to `tenant_app`. The draft also used `tenant_id uuid`, while every existing `authn` table uses `tenant_id text NOT NULL CHECK (tenant_id <> '')`; with a `uuid` column the RLS comparison `tenant_id = current_setting('app.tenant_id', true)` is always false, so the table would be invisible for a second, independent reason. The draft also omitted `region`, which STRUCTURE rule 7 requires on every store. | The DDL in §5.2 now mirrors the established `000002`/`000003` pattern verbatim: `tenant_id text` + `region text`, `CREATE TABLE IF NOT EXISTS`, `FOREACH … DROP POLICY IF EXISTS + CREATE POLICY`, and least-privilege `GRANT`s to `tenant_app` and `system_batch` |
| F14 | The draft's `000006` migration did not say what it does *not* need | An implementer could plausibly re-add RLS or grants that are already present, or add a `region` column that already exists. | §5.2 now states explicitly: no new `region`, no new RLS policy, no new grants — with the reason for each |
| F15 | The draft assumed an SP signing key existed | `authn.signing_keys` stores `private_jwk`/`public_jwk` — there is **no X.509 certificate** for SAML metadata to publish, and no API to hand `crewjam` a `crypto.Signer` + certificate pair. | D13 + the `certificate_pem` column in §5.2; the SP is disabled for a tenant whose key algorithm cannot sign XML-DSig |
| F16 | The draft did not exclude request-path metadata fetching | Fetching the IdP's metadata URL during a login is an SSRF surface and makes availability depend on the customer's IdP. | D14: the IdP's metadata/certificates are stored in `authn.saml_idps` at configuration time; the request path performs **no** outbound fetch |
| F17 | The draft did not state what happens to the `authn.signing_keys` **rotation** interaction | Rotating the tenant's key changes the SP's published certificate mid-flight; an IdP that pinned the old certificate will reject the next `AuthnRequest`. | §7.1 + §7.3: the SP reuses the tenant's key and therefore inherits the M2.8 rotation drill's semantics; the ADR must require the rotation runbook to include "re-publish the SP certificate to the IdP" |

## 10. Independent critic (round 2)

_(pending — run after the user's answers to §8)_

## 11. Verify record

_(to be filled after implementation)_
