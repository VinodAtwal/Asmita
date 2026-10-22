# 031 — SAML-SP login (M2.6)

> **Part:** 3 — AuthN engines (M2)  
> **Task:** M2.6  
> **Depends:** M2.1 `[x]`  
> **Status:** `APPROVED`  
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

One doc. M2.6 is a single bounded concern (one role, one module, two migrations, one dependency, one set of routes) and does not warrant the `026`/`023` umbrella-plus-sub-designs split — those were warranted by an ADR, a credential model, a ceremony surface and a policy surface. The ADR that the patch-vigilance posture demands is a **separate** `docs/decisions/005-saml-patch-vigilance.md`, per `asmita-structure`.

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
- **D11a — The NameID resolves through the directory's generic subject-key lookup, and WHICH directory attribute it maps to is per tenant (D11 as amended 2026-10-22, user decision Q-B).** D11 needs a directory lookup, and the directory had none — so every SAML login failed closed and the feature was inert in production. Asmita therefore adds the **generic** capability to the module that owns the data: `directory/contract.UserResolver.ResolveBySubjectKey(ctx, tenantID, key, value)` ("which user does this external identity belong to?"), implemented by the directory over its **trusted** identity only — the canonical email, the login identifiers, and the admin-owned `app_metadata`; the user-editable `user_metadata` is **never** searched, because a match there would be an impersonation path (M1.3's trust split). The capability is deliberately generic: SAML is the first consumer, SCIM (M4) and the legacy importers (M4.5) are the next. **Per tenant**: the IdP registration names the attribute the NameID maps to (`authn.saml_idps.name_id_attribute`, default `email`) — the knob a multi-tenant deployment needs, where one organisation's IdP asserts an email and the next an employee number. A miss is an error, never a create (D11).
- **D12 — Package firewall.** `crewjam/saml` types never escape `internal/saml`. The interface the rest of `modules/authn` consumes is a plain Asmita type (`saml.Assertion`-free).
- **D13 — The SP reuses the tenant's existing signing key, and gains an X.509 certificate column.** SAML SP metadata must publish a `KeyDescriptor` carrying an X.509 certificate (`saml.ServiceProvider.Certificate *x509.Certificate`), but `authn.signing_keys` stores only JWKs — `private_jwk` (AES-256-GCM sealed) and `public_jwk`. There is no certificate to publish. Asmita therefore adds a **`certificate_pem text NULL`** column to `authn.signing_keys` (additive migration), holding a self-signed certificate for the tenant's key. This keeps **one** key lifecycle per tenant — the same key the OIDC JWKS publishes, rotated by the same drill (M2.8) — instead of a second SAML-specific key store. The SP's XML-DSig algorithm is RSA-SHA256 (D7); the tenant's key must therefore be an RSA key, and the SAML SP is disabled for a tenant whose key algorithm cannot sign XML-DSig.
- **D13a — The SP has its OWN RSA key (D13 as amended 2026-10-22, user decision Q6).** D13 above couples the SP to the tenant's **OIDC** signing key: the SP needs RSA (XML-DSig has no EdDSA), so a tenant on the platform default (EdDSA) had **no SAML SP at all** — and the only remediation was to rotate the tenant's OIDC key, changing the algorithm its OIDC clients see. Asmita therefore gives the SP a **separate key row** with its own lifecycle: `authn.signing_keys` gains a `purpose` column (`'oidc'` | `'saml'`, migration `000007`), the SP key is an RSA key minted **with** its certificate, and the two lifecycles never touch each other (the OIDC rotation does not rotate the SP key and vice versa; the JWKS never publishes the SP key). The SP key is created by an **explicit administrative action** (`asmita saml-sp-key -tenant <slug>`, `keystore.EnsureSAMLKey`) — never on an unauthenticated request path — and rotated with `asmita saml-sp-key -tenant <slug> -rotate`. A tenant with no SP key has no SAML SP (fail-closed, `ErrNoSAMLKey`), exactly as a tenant with a non-RSA key had none under D13.
- **D14 — The SP never fetches remote IdP metadata at request time.** The IdP's metadata or signing certificates are stored in `authn.saml_idps` (D8) at configuration time. Nothing in the request path performs an outbound HTTP fetch to an IdP-supplied URL — that is an SSRF surface and a availability dependency on the customer's IdP being up. The one legitimate fetch (metadata at configuration time) is an administrator action, not a request-path action, and is out of M2.6's scope (§1).
- **D15 — Two session-completion paths, each with its own audit discipline; neither changes a shared seam.**
  *SP-initiated* uses `opstorage.SetAuthRequestAuthorized(...)` unchanged. That function opens and owns its transaction and has **no** in-tx audit extension point, so it is **not** modified (a new parameter would change a seam passkeys and MFA already share). The `authn.saml.login_succeeded` row is written **after** it commits, on its own transaction — the same out-of-band pattern already used by `recordCreateFailed` (`opstorage/authrequest.go`), `authn.logout.*` and `authn.token.reuse_detected`. STRUCTURE rule 3 is satisfied by the mutation's own audit (`authn.session.created`), which the session store writes *inside* the seam's tx.
  *IdP-initiated* uses `session.Store.Create(ctx, tx, NewSession{…})`, which joins a caller-owned tx and writes `authn.session.created` inside it; the SAML row joins the **same** tx.
  This is a deliberate choice over the two alternatives: (a) adding an audit-hook parameter to `SetAuthRequestAuthorized` — a cross-cutting change to a seam two shipped features depend on; (b) the SAML package opening its own session transaction — duplicating the auth-request lookup + link + session + audit sequence that the seam already implements.

## 5. Implementation walkthrough

### 5.1 Files created / modified

| File | Action | Purpose |
| --- | --- | --- |
| `modules/authn/go.mod` | modify | add `crewjam/saml v0.5.1` + `goxmldsig v1.6.1` floor (+ `beevik/etree`, the direct XML dependency of the two raw-document checks — §11.6) |
| `modules/authn/internal/saml/doc.go` | create | package documentation |
| `modules/authn/internal/saml/sp.go` | create | `ServiceProvider` construction from tenant config; the `ValidateRequestID` / `ValidateAudienceRestriction` hooks; the SP signer/certificate from `authn.signing_keys` (D13) |
| `modules/authn/internal/saml/store.go` | create | `IDPStore` interface + `PostgresIDPStore` |
| `modules/authn/internal/saml/assertion.go` | create | assertion → plain Asmita `Identity` (subject, attributes, AAL/ACR); the explicit D6 checks |
| `modules/authn/internal/saml/handlers.go` | create | metadata handler, ACS handler, SP-initiated redirect handler |
| `modules/authn/internal/saml/tracker.go` | create | the `Tracker` interface (D2, D5) |
| `modules/authn/internal/opstorage/tracker.go` | create | `PostgresTracker` — the concrete implementation, in the package that already owns `authn.auth_requests` access |
| `modules/authn/internal/keystore/keystore.go` | modify | `Generate`/`Rotate` also mint the self-signed X.509 certificate into `signing_keys.certificate_pem` (D13), and a `Certificate(ctx, t, kid)` read accessor for the SP |
| `modules/authn/internal/flows/saml.go` | create | route wiring on the `029` flows surface |
| `modules/authn/migrations/000005_saml.up.sql` | create | `authn.saml_idps` |
| `modules/authn/migrations/000005_saml.down.sql` | create | rollback |
| `modules/authn/migrations/000006_saml_tracking.up.sql` | create | additive `ALTER`s: the tracking columns + `signing_keys.certificate_pem` |
| `modules/authn/migrations/000006_saml_tracking.down.sql` | create | rollback |
| `modules/authn/migrations/000007_saml_sp_key.up.sql` | create | `signing_keys.purpose` + the one-active-SP-key index (D13a) |
| `modules/authn/migrations/000007_saml_sp_key.down.sql` | create | rollback |
| `modules/authn/migrations/000008_saml_name_id.up.sql` | create | `saml_idps.name_id_attribute` — the per-tenant NameID mapping (D11a) |
| `modules/authn/migrations/000008_saml_name_id.down.sql` | create | rollback |
| `modules/directory/contract/resolver.go` | create | the `UserResolver` seam — the generic "which user does this external identity belong to?" lookup (D11a) |
| `modules/directory/internal/subjectresolver/resolver.go` | create | its implementation: the canonical email, the login identifiers, the admin-owned `app_metadata` (D11a) |
| `modules/directory/subject.go` | create | `directory.NewSubjectResolver(pool)` — the constructor the composition root injects (D11a) |
| `modules/authn/internal/saml/subject.go` | create | the SAML adapter: the tenant's `name_id_attribute` → the directory lookup (D11a) |
| `cmd/asmita/authn.go` + `cmd/asmita/main.go` | modify | the `asmita saml-sp-key` subcommand (create / rotate the tenant's SP key — D13a) and the directory resolver injection (D11a) |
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
// internal/saml/tracker.go

// Tracker correlates an in-flight SAML request with the pending OIDC authorization request.
type Tracker interface {
    // Begin records the SAML request ID and RelayState handle against the pending auth request.
    Begin(ctx context.Context, t tenancy.Tenant, authRequestID, samlRequestID, relayState string) error
    // Claim atomically marks the pending auth request consumed and returns its SAML request ID.
    // It returns ErrNoPendingRequest when the request is unknown or already consumed.
    Claim(ctx context.Context, t tenancy.Tenant, relayState string) (samlRequestID string, err error)
}
```

**The `Tracker` interface is the seam.** `internal/saml` defines it (consumer-defined, per STRUCTURE rule 6); the concrete `PostgresTracker` is implemented in **`modules/authn/internal/opstorage/tracker.go`** — that package already owns every other `authn.auth_requests` read/write (`SetAuthRequestAuthorized`, `IsPending`), so the tracker must not open a second access path to the same table from another package. The library's own `samlsp.RequestTracker` is **not** used — its `http.ResponseWriter`/`*http.Request` shape does not fit Asmita's tenant-context middleware and its cookie default fails the POST binding (research §6).

The SP's identifiers are **derived from the tenant's resolved issuer**, never from the incoming request (`internal/issuer`):

```go
// internal/saml/sp.go

// URLs is the SP's public identity for one tenant.
type URLs struct {
    EntityID     string // {issuer}/saml/metadata
    ACS          string // {issuer}/saml/acs
    Metadata     string // {issuer}/saml/metadata
}

// URLs derives the SP's entity ID, ACS and metadata URLs from the tenant issuer.
func URLs(r *issuer.Resolver, slug string) URLs
```

`crewjam` requires `sp.EntityID`, `sp.AcsURL` and `sp.MetadataURL`; all three come from `URLs`, so a `Host`/`X-Forwarded-Host` header can never move the audience or the `Destination` check. `crewjam` also requires `sp.AuthnNameIDFormat`, taken from `IDPConfig.NameIDFormat`.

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
8. Complete the session via the **exact** M2.2/M2.3 seam signature:
   `opstorage.SetAuthRequestAuthorized(ctx, tenant, authRequestID, subject, amr, acr, aal, authTime, device)`
   — the same seam passkeys use (`026c`), with `aal` passed explicitly (never derived from `len(amr)`, per `026` §8.1 #3).
9. Write the `authn.saml.login_succeeded` row **after** that call returns, on its own committed tx (D15). The session mutation's own audit (`authn.session.created`) is already inside the session tx, so STRUCTURE rule 3 is satisfied by the seam that owns it; the SAML protocol row is additional and follows the established out-of-band precedent (`recordCreateFailed`, `authn.logout.*`, `authn.token.reuse_detected`).
10. Redirect the user to the original destination.

**IdP-initiated branch:** no `RelayState`, no pending auth request — and therefore **not** `SetAuthRequestAuthorized`, which requires a pending `authn.auth_requests` row (`SELECT client_id … WHERE id = $1 AND NOT done`). This flow uses the session store's own transaction-joining seam instead:

```
tx := tenancy.Begin(ctx, pool, tenant)
sess, err := sessions.Create(ctx, tx, session.NewSession{
    Subject: subject, AMR: []string{"saml"}, AAL: aal, ACR: acr,
    AuthMethod: "saml", Device: …, UAHash: …, IP: …, Location: …,
})                                  // writes authn.session.created in this tx
recordAudit(ctx, tx, "authn.saml.login_succeeded", …)   // same tx
tx.Commit(ctx)
```

`session.Store.Create` takes the caller's `pgx.Tx` and writes the session row, its device row and `authn.session.created` atomically (`internal/session/store.go`), so this path is still one tx and still one audit discipline — it simply has no `auth_requests` row to link, and `client_id` is empty (an IdP-initiated login has no initiating OIDC client). There is **no** one-time-use ledger for this flow — which is precisely why it is opt-in, audited and rate-limited (D4).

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
| Unsigned assertion | rejected — the library requires a signature on the response or the assertion (`signatureRequired`); Asmita additionally rejects a document with no `SignatureMethod` at all |
| A SHA-1 **digest** under an allowed signature method | rejected unless the tenant opted into SHA-1 (D7 — a digest is an independent algorithm choice) |
| `Destination` ≠ our ACS URL (and ≠ the request URL) | rejected, classified as `destination` |
| A signed-but-incomplete assertion (no `Issuer` / `Conditions` / `Subject` / `SubjectConfirmationData`) | rejected before the library parses it — the library dereferences those fields without a nil check (D6) |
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
- **SP-initiated:** session creation + `authn.session.created` — one tx, inside `SetAuthRequestAuthorized` (which also links `auth_requests.done/session_id`). The `authn.saml.login_succeeded` row is written **after** that commit, on its own tx (D15), matching `recordCreateFailed`.
- **IdP-initiated:** session + device + `authn.session.created` + `authn.saml.login_succeeded` — **all one tx**, because `session.Store.Create` joins the caller's `pgx.Tx` (D15).
- A **failed** ACS leg has no mutation to accompany; its `authn.saml.login_failed` row is written out-of-band on its own committed tx, so it survives any rollback — the same rule `recordCreateFailed` follows.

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
| U16 | `Claim` on an already-claimed relay state returns `ErrNoPendingRequest` — **proven by the tracker integration test**: the claim is a conditional `UPDATE` against `authn.auth_requests` and needs the database (§11.2) |
| U17 | The relay-state handle is unique per tenant |
| U18 | The relay-state handle is opaque and high-entropy: it is not a UUID/row-ID-shaped string and carries no tenant or request identifier — asserted by shape and by generating 1,000 handles with zero collisions |
| U19 | The `ValidateAudienceRestriction` hook rejects an assertion whose `Audience` is not the tenant's SP entity ID |
| U20 | The `ValidateAudienceRestriction` hook accepts an assertion whose `Audience` equals the tenant's SP entity ID |
| U21 | **Added during implementation** — an oversized ACS body is answered `413` before it is parsed (§5.8) |
| U22 | **Added during implementation** — the structural pre-check rejects an assertion with no `Issuer` / `Conditions` / `Subject` / `SubjectConfirmationData`, and a document with no assertion at all (§5.8) |
| U23 | **Added during implementation** — a SHA-1 **digest** is rejected unless the tenant opted into SHA-1, even when the signature method is allowed (D7) |
| U24 | **Added during implementation** — the `Destination` check accepts the request URL or the ACS URL and rejects anything else, classified as `destination` |
| U25 | **Added during implementation** — the rate limiter's key table is bounded (an attacker-controlled key space cannot grow it without limit) |
| U26 | **Added during implementation** — two assertion names mapping to one directory attribute are each required on their own (a partial profile is never authenticated) |
| U27 | **Added during implementation (D13a)** — the SP key lifecycle is independent of the OIDC key: `EnsureSAMLKey` is idempotent and creates an RSA key **with** a certificate, the OIDC key keeps its own algorithm, and rotating the SP key leaves the OIDC key active. Proven by `internal/keystore/keystore_integration_test.go` (a DB-backed proof — the key lifecycle is a database concern, so it lives with the key store) |
| U28 | **Added during implementation (D11a)** — the SAML adapter resolves the NameID through the directory with the **tenant's** `name_id_attribute` (the default is `email`), a miss is `ErrUnknownSubject` (never a create), and no resolver at all fails closed | `internal/saml/subject_test.go` |
| U29 | **Added during implementation (D11a)** — the directory's subject-key lookup resolves the canonical email, the login identifiers (normalised) and an admin-owned `app_metadata` attribute; the **user-editable `user_metadata` is never searched**; the lookup is tenant-scoped. Proven by `internal/subjectresolver/resolver_integration_test.go` (the directory owns the users, so the proof lives there) |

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
| I11 | Migration `000005` + `000006` replay up → down → up → down cleanly, and the down of `000006` removes `signing_keys.certificate_pem` |
| I12 | The resolved `goxmldsig` version in `modules/authn` is ≥ v1.6.0 — asserted by parsing `go list -m -f '{{.Version}}' github.com/russellhaering/goxmldsig` in the module directory, so the D1 floor is a **deterministic, offline, gating** test (not a `govulncheck` run, which is red repo-wide for unrelated stdlib findings — Q4) |
| I13 | An IdP-initiated login writes `authn.session.created` and `authn.saml.login_succeeded` in one tx: rolling back leaves neither row |
| I14 | **Added during implementation** — a *correctly signed* assertion that omits `Conditions` / `Subject` / `SubjectConfirmationData` is rejected: `400`, an `authn.saml.login_failed` row, no session, and the library never sees the document |
| I15 | **Added during implementation** — the SAML routes work through the **production** wiring (gateway router → tenant-prefix middleware → flows router → SAML handler): `GET /t/{slug}/saml/metadata` returns the SP descriptor, and an unknown tenant never reaches the SAML surface. Lives in `cmd/asmita` (only the composition root may import both modules) |
| I16 | **Added during implementation (D13a)** — the SAML integration env keeps the tenant's OIDC key on the platform default (**EdDSA**) and gives the tenant its own **RSA SP key**: the whole SP surface (metadata, login, ACS) works while the OIDC signing algorithm stays untouched — the coupling D13a removed |
| I17 | **Added during implementation (D11a)** — the composition root resolves a SAML NameID through the **directory's real** subject-key lookup (the tenant's canonical email), in the real deployment environment | `cmd/asmita/saml_integration_test.go` |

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

(a) The `authn` schema gains one table (`saml_idps`), four columns on `authn.auth_requests` and one column on `authn.signing_keys` (`certificate_pem`, D13). (b) The tenant path gains three routes. (c) `crewjam/saml` and four transitive dependencies enter the tree and must be monitored (ADR). (d) Federation becomes a per-tenant configuration surface that M5.1's console will expose. (e) `modules/authn` gains a **second** way to complete a session (IdP-initiated, with no pending auth request) — the first outside the `authn.auth_requests` flow.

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

- `000006_saml_tracking.down.sql` drops the four `authn.auth_requests` columns **and** `authn.signing_keys.certificate_pem` (the `ADD COLUMN IF NOT EXISTS` counterpart, dropped with `DROP COLUMN IF EXISTS`); `000005_saml.down.sql` drops the table.
- The three routes are unwired in one commit.
- The dependency is removed from `modules/authn/go.mod`.
- No data outside the `authn` schema is touched. Rows in `authn.auth_requests` gained four nullable columns and `authn.signing_keys` one nullable column, so the down-migrations are safe with in-flight rows present.

### 7.4 Same-change docs

- [ ] `docs/STRUCTURE.md` §5 — the `crewjam/saml` pin, the `goxmldsig` floor, and the justification, updated in the same change that adds the dependency.
- [ ] `docs/decisions/005-saml-patch-vigilance.md` — the ADR (monitoring signals, cadence, escalation, the transitive-override invariant, swap criteria, the CI gate).
- [ ] `modules/authn/README.md` — the new `internal/saml` package, the three routes, and the `authn.saml.*` audit actions.
- [ ] This doc + its HTML companion.

**No `docs/STRUCTURE.md` §5 env inventory change:** D13 reuses the tenant key already sealed in `authn.signing_keys` with the existing `AUTHN_SIGNING_KEY_MASTER`-class master key. No new environment variable, no new secret, so there is nothing to add to the inventory. (The SP certificate is derived from that key, not configured.)

**Audit action taxonomy** (exact strings — no `authn.saml.*` wildcard, an implementer must not invent names):

| Action | When | Tx |
| --- | --- | --- |
| `authn.saml.login_succeeded` | an assertion completed a session (both flows) | SP-initiated: after the seam commits (D15); IdP-initiated: same tx |
| `authn.saml.login_failed` | any ACS rejection (`reason` in the entry metadata, never assertion content) | own tx |
| `authn.saml.idp_initiated_denied` | an unsolicited response arrived while `idp_initiated_enabled = false` | own tx |
| `authn.saml.relay_state_replayed` | the D5 conditional claim returned zero rows | own tx |
| `authn.saml.algorithm_opt_in` | a tenant's allow-list includes SHA-1-based algorithms (D7) | with the config write |
| `authn.saml.idp_config_changed` | `IDPStore.Upsert` | with the config write |

No field in any row carries the assertion XML, an attribute value, the `NameID`, or certificate material (STRUCTURE rule 7). `reason` is a short enumerated code (`signature`, `conditions`, `audience`, `issuer`, `destination`, `subject_confirmation`, `version`, `authn_context`, `unknown_subject`, `relay_state`, `idp_initiated_disabled`, `malformed`, `assertion`). The last two were added during implementation to name the two rejection classes §5.8 already required but the list did not cover: `malformed` = the request body is not a decodable SAML document (bad base64 / unreadable XML / no assertion), `assertion` = the document is parseable but the assertion itself is unusable (the structural pre-check of §5.8's last row, or a library fault recovered by the panic net). Both are recorded in §11.3.

## 8. Counter-questions (for the user, one at a time)

**Q1 — IdP-initiated support and its replay consequence.** The task's *Done when* names "IdP-initiated + SP-initiated flows", so refusing IdP-initiated is not available. But IdP-initiated SAML **cannot** carry the `InResponseTo` correlation that SP-initiated SAML uses, and `crewjam`'s `AllowIDPInitiated` flag *disables* the check rather than weakening it — an IdP-initiated assertion is therefore replayable until its validity window expires. This is a property of the SAML profiles, not of Asmita's code.

- **Option A — support it, opt-in per tenant (recommended).** The tenant explicitly enables it; every such login is audited and rate-limited; the assertion's short validity window bounds the replay window; the `Recipient` and `Destination` checks still apply. Cost: an accepted, documented residual risk.
- **Option B — support it, enabled by default.** Lower friction; a materially larger residual risk on every tenant.
- **Option C — SP-initiated only.** Strongest security posture, but contradicts the task's *Done when* and the Part 3 proof gate.

**Recommendation: A.** The user's answer is recorded in §8.1 below.

**Q2 — `RelayState` shape.** Option B (a separate short opaque handle column) is recommended in §3.3; option A (the auth request's own row ID) is the zero-new-state alternative; option C (a signed JWT) is rejected on the 80-byte binding limit.

**Q3 — the library's maintenance posture.** `crewjam/saml` upstream has been frozen since 2025-05-09 and cannot deliver its own security fix; the D1 `goxmldsig` override is what closes CVE-2026-33487. Accepting that posture (with the ADR's monitoring and swap criteria) versus deferring SAML until an alternative appears.

**Q4 — the toolchain advisory floor.** `govulncheck` reports **21 reachable standard-library vulnerabilities** on the repo's `go1.26.3` (fixed by `go1.26.10`). Raising the toolchain floor is a repo-wide, cross-cutting change — **not** M2.6 product scope. It is surfaced here because the ADR's CI gate cannot be green until it is.

**Q5 — how does an IdP configuration get created in M2.6?** The design ships `authn.saml_idps`, `IDPStore.Upsert` and the three SP routes, but the admin console is `M5.1` and authorization (`M3`) does not exist yet. So something must decide how a tenant's first IdP row is written.

- **Option A — store-level only (recommended).** `IDPStore.Upsert` is the only writer; the integration fixtures seed the row through it. M2.6's *Done when* is satisfied ("metadata exchange fixtures"), no unauthenticated admin surface is invented, and `M5.1` owns the real console. Cost: an operator cannot configure SAML until M5.1 lands — the capability is provable but not self-service.
- **Option B — a minimal admin HTTP endpoint now.** Operator-usable immediately, but it must be authorized, and `M3` (the PEP/PDP) is not built — so it would need a stopgap authorization check, exactly the kind of speculative security surface the structure rules forbid.
- **Option C — a CLI subcommand** (`asmita saml-idp put --tenant … --metadata …`), built on Option A's store. Operator-usable now, no HTTP surface, no authz hole, audited via `authn.saml.idp_config_changed`. Cost: a new `cmd/asmita` surface, and `M5.1` will supersede it.

**Recommendation: A**, with C recorded as the fallback if the capability must be demonstrable on a real IdP before M5.1.

### 8.1 Numbered open items

| # | Question | User answer | Resulting change |
| --- | --- | --- | --- |
| Q1 | IdP-initiated support and its replay consequence | **A — support it, opt-in per tenant** (2026-10-22) | §5.7 confirmed as written: `idp_initiated_enabled` defaults to `false`, every IdP-initiated login audited (`authn.saml.login_succeeded` / `authn.saml.idp_initiated_denied`), rate-limited, and bounded by `NotOnOrAfter`; U5/U6, I9/I10 assert the gate. No design change needed — option A was already normative in D4. |
| Q2 | `RelayState` shape | **B — a separate short opaque handle** (2026-10-22) | §3.3 confirmed: `saml_relay_state` column, unique per tenant, never derived from the row PK; U17/U18 and I2/I3 assert it. |
| Q3 | The library's maintenance posture | **Accept `crewjam/saml` with the `goxmldsig` v1.6.1 floor + ADR 005** (2026-10-22) | D1 and §3.4 confirmed; `docs/decisions/005-saml-patch-vigilance.md` is a same-change deliverable (§7.4) carrying the monitoring signals, cadence, escalation, swap criteria and the CI gate. |
| Q4 | The toolchain advisory floor | **Defer the `go1.26.10` bump to its own repo-wide task** (2026-10-22) | No M2.6 change: I12 asserts the resolved `goxmldsig` version (`go list -m`), not a `govulncheck` exit code, so M2.6 verifies green independently of the 21 stdlib findings. The bump is logged as an open item for the user's later milestone call — **not** silently moved (`AGENTS.md` priority check §5). |
| Q5 | How an IdP configuration gets created in M2.6 | **A — store-level only; `IDPStore.Upsert` is the only writer** (2026-10-22) | No new HTTP or CLI surface in M2.6. Integration tests (I1–I10) seed `authn.saml_idps` through `IDPStore.Upsert`; the row is `enabled = false` and `idp_initiated_enabled = false` by default, so a seeded row is inert until M5.1's console (or a later CLI) deliberately enables it. M5.1 owns the operator surface; the `authn.saml.idp_config_changed` audit action is defined now so that surface inherits it unchanged. |
| Q6 | Which key signs the SAML SP (raised by the implementation critic — D13's "the tenant's key must be an RSA key" against the platform default of EdDSA) | **The SP gets its own RSA key, inside M2.6** (2026-10-22) | **D13 amended** (see §4 D13a): `authn.signing_keys` gains a `purpose` column (`'oidc'` / `'saml'`, migration `000007`); the SP key is a separate row with its own lifecycle (`asmita saml-sp-key -tenant <slug> [-rotate] [-force]`, `keystore.EnsureSAMLKey` / `RotateSAMLKey`); the tenant's OIDC key keeps whatever algorithm it has (the platform default EdDSA included) and the JWKS never publishes the SP key. The SP's certificate is minted with the SP key, so the "rotate the tenant's OIDC key to RS256" remediation disappears. |
| Q7 | How the `NameID` reaches a directory user (raised by the implementation critic — D11 with no directory lookup seam, so every login failed closed) | **Build the generic directory lookup now, with a per-tenant mapping** (2026-10-22) | **D11 amended** (see §4 D11a): `directory/contract.UserResolver.ResolveBySubjectKey` — the generic "which user does this external identity belong to?" lookup, implemented by the directory over its **trusted** identity only (the canonical email, the login identifiers, the admin-owned `app_metadata`; never the user-editable `user_metadata`), with the **per-tenant** knob `authn.saml_idps.name_id_attribute` (migration `000008`, default `email`) naming which attribute the NameID maps to. SAML is the first consumer; SCIM (M4) and the importers (M4.5) reuse it. No just-in-time provisioning (D11 stands) |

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

**Verdict:** APPROVED WITH CHANGES — all findings applied in-doc below. No finding changed the architecture; three were mechanical corrections, two closed genuine implementation gaps the self-grill missed.

| # | Finding (quote-backed) | Issue | Fix applied |
| --- | --- | --- | --- |
| C1 | §5.6 step 8 wrote `SetAuthRequestAuthorized(tenant, authRequestID, subject, amr, acr, authTime, device)` | The real signature is `(ctx, tenant, id, subject, amr, acr, aal, authTime, device)` (`opstorage/authrequest.go`) — **`aal` was missing**, and `aal` must be passed explicitly rather than derived from `len(amr)` (`026` §8.1 #3) | §5.6 step 8 now carries the exact signature, including `aal` |
| C2 | §5.6 said both flows converge on step 8, yet §5.6 also said IdP-initiated creates a session "directly (not via a pending auth request)" | `SetAuthRequestAuthorized` requires a pending `authn.auth_requests` row (`SELECT client_id … WHERE id = $1 AND NOT done`), so it **cannot** serve IdP-initiated. The two statements were in direct contradiction and an implementer would have guessed | D15 + §5.6: IdP-initiated uses `session.Store.Create(ctx, tx, …)`, which joins a caller-owned tx (`internal/session/store.go`), with the SAML audit in the same tx |
| C3 | §5.6 step 9 / §5.9 required `authn.saml.*` "in the same tx as the session creation" | `SetAuthRequestAuthorized` owns and commits its tx and exposes no audit hook; an external row cannot join it. The requirement was unachievable without changing a seam passkeys and MFA share | D15: the session mutation's audit (`authn.session.created`) is in-tx inside the seam; the SAML protocol row is post-commit, matching the existing `recordCreateFailed` / `authn.logout.*` precedent |
| C4 | §7.1 said the schema gains "four columns on `authn.auth_requests`"; §7.3's rollback dropped "the four columns" | `000006` also adds `signing_keys.certificate_pem` (D13). Consequences and rollback both undercounted, so the down-migration would have leaked a column | §7.1 and §7.3 corrected to five columns; §7.3 + I11 now drop `certificate_pem` |
| C5 | §5.3 put the `Tracker` interface in `// internal/saml/handlers.go` and said the implementation "lives in `internal/opstorage` **or** `internal/session`" | The header contradicted §5.1's `tracker.go`, and "or" is exactly the improvisation AGENTS.md forbids | §5.3 header is `// internal/saml/tracker.go`; the concrete `PostgresTracker` is pinned to `internal/opstorage/tracker.go` with the reason (that package owns `auth_requests` access) |
| C6 | The doc never stated the SP's `EntityID`, `AcsURL` or `MetadataURL` | `crewjam` requires all three; leaving them unstated invites deriving them from `Host`/`X-Forwarded-Host`, which would move the audience and `Destination` checks | §5.3 adds `saml.URLs(r, slug)` derived from `issuer.Resolver` — never from request input |
| C7 | D13 added `signing_keys.certificate_pem` but no file in §5.1 ever writes it | Nothing populates the column, so `Metadata()` would publish no certificate and I1 would fail | §5.1 adds a `keystore` modify row: `Generate`/`Rotate` mint the self-signed certificate, plus a `Certificate(ctx, t, kid)` read accessor |
| C8 | §7.4 listed "env inventory — if the SP signing key is configured from the environment" | D13 says the key is the existing DB-sealed tenant key; the item is a leftover that would send an implementer hunting for a new env var | §7.4 now states explicitly that no env inventory change is needed, and adds the exact `authn.saml.*` action taxonomy |
| C9 | The doc said "Write the `authn.saml.*` audit rows" without naming a single action | An implementer would invent names, and taxonomy drift is already a flagged class in this repo (`026c` added `TestAuditTaxonomyExactFields` for exactly this) | §7.4 adds the six exact action strings, their trigger, their tx, and the enumerated `reason` codes, plus the no-PII rule |
| C10 | U18 asserted "the relay-state handle is not derived from the auth request's primary key" | Not falsifiable by a test — a reviewer cannot prove non-derivation, so the assertion would pass vacuously | U18 rewrites it as an entropy/shape assertion (1,000 handles, zero collisions, no row-ID shape) |
| C11 | §5.8 listed "Wrong `Audience` → rejected via the `ValidateAudienceRestriction` hook" but no test covered it | A stated control with no assertion is a control that can regress silently | U19/U20 added for the audience hook, accept and reject |
| C12 | I12 asserted "`govulncheck` reports no finding for `goxmldsig`" | `govulncheck` is red repo-wide for 21 unrelated stdlib findings (Q4), so I12 could never gate; and a scanner run is not a deterministic test | I12 now asserts the **resolved version** via `go list -m` — offline, deterministic, gating |
| C13 | §3.5 said "one migration"; §5.1 lists two (`000005`, `000006`) | Internal inconsistency | §3.5 corrected to two migrations |

## 11. Verify record

**Environment** — macOS (darwin/arm64), Go **1.26.3**, Postgres **16** (compose service
`asmita-dev-postgres-1`), 2026-10-22.

### 11.1 Commands and exit status

| Command | Exit | What it proves |
| --- | --- | --- |
| `make check` | **0** | `fmt` + `build` + `vet` + `lint` (golangci-lint v2.14.0) + `boundary` + `docs-links` + unit tests, every module of the workspace |
| `make test-integration` | **0** | the whole `integration`-tagged suite against Postgres 16 (`-p 1`, serial) |

`make check` was run with `PATH="$PATH:$(go env GOPATH)/bin"` — `golangci-lint` is installed in
`GOPATH/bin` but is not on the default `PATH` in this environment; the `lint` target fails
fast with an install hint when it cannot find it. That is an environment quirk, not a code
defect.

### 11.2 Test-plan coverage

| # | Proof | Where |
| --- | --- | --- |
| U1 | `TestBuildWithoutEnabledIdPReturnsErrNoIDP` | `internal/saml/saml_test.go` |
| U2 | `TestBuildMetadataNamesACSURL` | `internal/saml/saml_test.go` |
| U3 | `TestRequestIDValidatorAcceptsMatchingRequestID` | `internal/saml/saml_test.go` |
| U4 | `TestRequestIDValidatorRejectsForeignRequestID` | `internal/saml/saml_test.go` |
| U5 | `TestRequestIDValidatorRejectsUnsolicitedWhenDisabled` | `internal/saml/saml_test.go` |
| U6 | `TestRequestIDValidatorAcceptsUnsolicitedWhenEnabled` | `internal/saml/saml_test.go` |
| U7 | `TestValidateAssertionRejectsWrongVersion` | `internal/saml/saml_test.go` |
| U8 | `TestValidateAssertionRejectsNonBearerSubjectConfirmation` | `internal/saml/saml_test.go` |
| U9 | `TestValidateAssertionRejectsExpiredSession` | `internal/saml/saml_test.go` |
| U10 | `TestIdentityFromUnknownContextIsAAL1` | `internal/saml/saml_test.go` |
| U11 | `TestIdentityFromMFAContextIsAAL2` | `internal/saml/saml_test.go` |
| U12 | `TestMapAttributesKeysOnNameOnly` | `internal/saml/saml_test.go` |
| U13 | `TestMapAttributesKeepsEveryValue` | `internal/saml/saml_test.go` |
| U14 | `TestMapAttributesIgnoresUnmapped` | `internal/saml/saml_test.go` |
| U15 | `TestMapAttributesRejectsMissingRequired` | `internal/saml/saml_test.go` |
| U16 | `Claim` on an already-claimed relay state returns `ErrNoPendingRequest` | `internal/opstorage/tracker_integration_test.go` — **placement note**: the claim is a conditional `UPDATE` against `authn.auth_requests`, so it needs the database; the assertion is unchanged, only the file moved |
| U17 | `TestNewRelayStateIsOpaqueAndUnique` (1,000 handles, zero collisions) | `internal/saml/saml_test.go`; per-tenant uniqueness is additionally enforced by the partial unique index and proven by the tracker test |
| U18 | `TestNewRelayStateIsOpaqueAndUnique` (shape: not a UUID/row id, carries no tenant or request id) | `internal/saml/saml_test.go` |
| U19 | `TestAudienceValidatorRejectsForeignAudience` | `internal/saml/saml_test.go` |
| U20 | `TestAudienceValidatorAcceptsOwnAudience` | `internal/saml/saml_test.go` |
| U21 | `TestACSRejectsOversizedBody` — **added** (§5.8: an oversized ACS body answers 413 before it is parsed) | `internal/saml/saml_test.go` |
| U22 | `TestCheckAssertionStructure` — **added** (§5.8's last row: the structural pre-check rejects an assertion with no `Issuer` / `Conditions` / `Subject` / `SubjectConfirmationData`, and a document with no assertion at all) | `internal/saml/saml_test.go` |
| U23 | `TestCheckSignatureAlgorithmsRejectsSHA1Digest` — **added** | `internal/saml/saml_test.go` |
| U24 | `TestCheckResponseDestination` — **added** | `internal/saml/saml_test.go` |
| U25 | `TestRateLimiterTableIsBounded` — **added** | `internal/saml/saml_test.go` |
| U26 | `TestMapAttributesRequiresEachMappedName` — **added** | `internal/saml/saml_test.go` |
| I1 | `TestI1_Metadata` | `internal/saml/saml_integration_test.go` |
| I2 | `TestI2_LoginRedirect` | `internal/saml/saml_integration_test.go` |
| I3 | asserted inside `TestI2_LoginRedirect` (`getAuthRequest` reads the pending row) | `internal/saml/saml_integration_test.go` |
| I4 | `TestI4_ACSSuccessSPInitiated` — the session is completed through the **real** `opstorage.SetAuthRequestAuthorized` seam (the test wraps it to record the arguments), and the test reads the `authn.sessions` row it wrote | `internal/saml/saml_integration_test.go` |
| I5 | `TestI5_BadSignature` | `internal/saml/saml_integration_test.go` |
| I6 | `TestI6_Replay` | `internal/saml/saml_integration_test.go` |
| I7 | `TestI7_CrossTenant` | `internal/saml/saml_integration_test.go` |
| I8 | `TestI8_SessionTxAtomicity` | `internal/saml/saml_integration_test.go` |
| I9 | `TestI9_IdPInitiatedEnabled` | `internal/saml/saml_integration_test.go` |
| I10 | `TestI10_IdPInitiatedDisabled` | `internal/saml/saml_integration_test.go` |
| I11 | `TestAuthnSAMLMigrationReplay` | `cmd/asmita/internal/migrate/authn_migration_integration_test.go` — the runner is internal to `cmd/asmita`, so the replay lives there (the same reason `TestAuthnMigrationUpDownUp` lives there) |
| I12 | `TestI12_GoxmldsigVersion` | `internal/saml/saml_integration_test.go` |
| I13 | `TestI13_IdPInitiatedOneTx` | `internal/saml/saml_integration_test.go` |
| I14 | `TestI14_IncompleteAssertion` — **added** (a *correctly signed* assertion that omits `Conditions` / `Subject` / `SubjectConfirmationData` is rejected: 400, an `authn.saml.login_failed` row, no session, and the library never sees the document) | `internal/saml/saml_integration_test.go` |
| I15 | `TestSAMLWiringMetadata` + `TestSAMLWiringUnknownTenant` — **added** (the production route chain) | `cmd/asmita/saml_integration_test.go` |
| I16 | the SAML integration env itself (tenant OIDC key = EdDSA, tenant SP key = RSA) — the whole suite runs that way | `internal/saml/saml_integration_test.go` |
| U27 | `TestEnsureSAMLKeyIsIdempotentAndIndependent` + `TestRotateSAMLKeyLeavesOIDCKeyAlone` + `TestActiveSigningMaterialWithoutSPKey` — **added** (D13a's key lifecycle) | `internal/keystore/keystore_integration_test.go` |
| U28 | `TestDirectorySubjectsUsesTenantNameIDAttribute` + `TestDirectorySubjectsDefaultsToEmail` + `TestDirectorySubjectsMissIsUnknownSubject` + `TestDirectorySubjectsWithoutUsersFailsClosed` — **added** (D11a's adapter) | `internal/saml/subject_test.go` |
| U29 | `TestResolveByCanonicalEmail` + `TestResolveByIdentifier` + `TestResolveByAppAttribute` + `TestUserMetadataIsNeverSearched` + `TestResolveIsTenantScoped` — **added** (D11a's directory lookup) | `modules/directory/internal/subjectresolver/resolver_integration_test.go` |
| I17 | `TestSAMLWiringDirectorySubjectResolution` — **added** (the composition root resolves a NameID through the directory's real lookup) | `cmd/asmita/saml_integration_test.go` |

### 11.3 As-built deltas against §5.3 (signatures)

No design decision changed; these are the concrete signatures the implementation needed. The
seams the rest of the module sees are unchanged.

| §5.3 sketch | As built | Why |
| --- | --- | --- |
| `func URLs(r *issuer.Resolver, slug string) URLs` | `func URLsFor(r *issuer.Resolver, slug string) URLs` | `URLs` is the **type** name; Go cannot have both |
| `func (b *Builder) Build(ctx, t, cfg)` | `func (b *Builder) Build(ctx, t, cfg, allowIDPInitiated bool)` | `crewjam`'s `AllowIDPInitiated` is per-SP, and the SP-initiated path must **not** have it (the library disables its `InResponseTo` checks whenever it is set). One SP per request ⇒ the flag is a per-request argument |
| `Tracker.Begin(ctx, t, authRequestID, samlRequestID, relayState)` | `Tracker.Begin(ctx, t, authRequestID, samlRequestID, relayState, idpEntityID)` | the IdP entity ID is recorded on the request row (`saml_issuer`) so the audit row can name the IdP without re-reading the config |
| `Tracker.Claim(ctx, t, relayState) (samlRequestID string, err error)` | `Tracker.Claim(ctx, t, relayState) (authRequestID, samlRequestID string, err error)` | the SP-initiated leg must complete **the** pending auth request; the design's §5.6 step 8 needs its id |
| `IDPStore` interface | adds `Enabled(ctx, t) (*IDPConfig, error)` | the request path needs "the tenant's single enabled IdP"; `Get`/`List` stay for the M5.1 console |
| — | `Builder.Material func(ctx, t) (keystore.SigningMaterial, error)` | a seam so the SP can be built without a database (unit tests); production always reads `authn.signing_keys` |
| — | `Deps.Audit` is the `auditcontract.AuditRecorder` **interface** | the atomicity proofs (I8/I13) inject a failing recorder to prove the transaction rolls back as a unit |
| — | `Deps.Sessions` is the `SessionCreator` **interface** (`Create(ctx, tx, in)`) | D15 — the IdP-initiated session joins the caller's transaction |
| §5.8's last row ("`Version`/`SubjectConfirmation` fields absent → rejected") | a **structural pre-check** on the raw document: `checkAssertionStructure(rawXML []byte) error` | the library dereferences `assertion.Subject`, `SubjectConfirmationData` and `assertion.Conditions` **without a nil check** (`crewjam`'s `validateAssertion`), so a signed-but-incomplete assertion panics inside it instead of being rejected. The pre-check runs before the library sees the document and rejects with a classified reason (§5.8, §7.4) — proven by U22 and I14 |
| §5.7 ("rate-limit per tenant and per source") | `Deps.TrustedCIDRs []*net.IPNet`; the key is built by the platform's own `session.ClientIP` | the source address must be the **client's**, not the proxy's — otherwise every client behind a trusted proxy collapses into one bucket. `AUTHN_TRUSTED_PROXY_CIDRS` is the same allow-list the device/IP resolver already uses |
| — | `Builder.MetadataSP(ctx, t) (*crewjam.ServiceProvider, error)` | the SP metadata is published **before** an IdP is registered: the document is what the operator hands to the IdP administrator, so it must not depend on a registration that has not happened yet (§5.4). It needs only the tenant's own key + certificate |
| — | `authn.Deps.Subjects contract.SubjectResolver` (module-level, optional; defaults to `contract.DenyAllSubjects`) | D11's seam had **no injection point**: the composition root could not supply a directory-backed resolver without editing the module's internals. Mirrors the existing `Deps.ResolveEffective` pattern |
| D7 ("SHA-1 reachable only by explicit opt-in") | the check covers the **digest** algorithm too (`checkSignatureAlgorithms`) | the digest is an independent algorithm choice: an IdP may sign with RSA-SHA256 and digest with SHA-1, which the signature-only check accepted with no opt-in and no audit |
| §5.8's "`Destination` ≠ our ACS URL → rejected" | `checkResponseDestination(rawXML, acsURL, currentURL)` | the library rejects a wrong `Destination` but reports it as an opaque "Authentication failed"; the check mirrors the library's rule exactly (request URL **or** ACS URL) so the rejection is classified (`destination`) |
| — | `ReasonOf` classifies the library's opaque error | the library reports every validation failure as "Authentication failed"; the private cause is inspected for the one class an operator acts on — a signature that does not verify. A change in the library's wording degrades the classification to `assertion`, never to an acceptance |
| — | `contract.SubjectResolver.ResolveSubject(ctx, tenant tenancy.Tenant, nameID)` | the lookup is RLS-scoped, so the tenant must carry its **region** as well as its id — the id alone is not enough to open a scoped transaction |
| — | `authn.Deps.Users directorycontract.UserResolver` | the composition root injects the **directory's** lookup; authn builds the SAML adapter around it. `authn.Deps.Subjects` (a full resolver) still wins when supplied, so the seam stays swappable and testable |
| — | `directory/contract.UserResolver` + `directory.NewSubjectResolver(pool)` | the directory owns the users, so the lookup belongs to the directory — as a consumer-defined contract (STRUCTURE rule 2). The trust rule (only directory-controlled identity is searchable) lives in the directory implementation, not in the SAML caller, so the next consumer (SCIM, M4) inherits it |

### 11.4 Files beyond §5.1

| File | Why |
| --- | --- |
| `modules/authn/internal/saml/ratelimit.go` | the ACS rate limiter (§5.7: rate-limit per tenant and per source) |
| `modules/authn/internal/keystore/keys.go` | the self-signed certificate minting and `ActiveSigningMaterial` (D13) — a separate file rather than a longer `keystore.go` |
| `modules/authn/contract/saml.go` | the `SubjectResolver` seam (D11) — a **public contract**, so it lives in `contract/`, not in `internal/saml` |
| `modules/authn/internal/flows/interfaces.go`, `internal/flows/handler.go`, `internal/mount/mount.go`, `authn.go` | the wiring of the three routes onto the flows router (D9's route table) |
| `scripts/check-boundaries.sh` + `modules/authn/firewall_test.go` | the import firewall that confines `crewjam/saml` + `goxmldsig` to `internal/saml` (D1/Q3, ADR 005) — negative-tested, so the guard is proven live |
| `modules/authn/README.md` | §7.4 same-change docs |

### 11.5 The fixture's canonicalisation constraint (worth recording)

**An assertion signed with inclusive canonicalisation never validates.** The fixture signs the
assertion with `dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")` (exclusive c14n); with
the inclusive canonicaliser the reference digest is computed over a different namespace context
than `goxmldsig` reconstructs at validation time, and **every** assertion fails validation —
which looks like "the library is broken" but is a canonicalisation mismatch. A **response-signed**
document does validate with inclusive c14n.

Two further fixture rules, learned the hard way:

- the fixture must **rebuild the assertion from scratch on every call** — `goxmldsig`'s
  `SignEnveloped` returns a *copy* with the `Signature` as the last child, and a stale
  `assertion.Signature` left on the shared element corrupts the next build;
- the fixture must not reuse the mutated assertion element after signing.

### 11.6 Scope notes

- **No session cookie in M2.6.** The IdP-initiated ACS leg completes the session and redirects
  (303) to the callback; **issuing the cookie is M2.5's** job (the `SessionResolver` /
  session middleware). M2.6 proves the session row, its device row and the audit rows — the
  cookie is deliberately not in this milestone's scope.
- **I8/I13 use an injected failing `AuditRecorder`.** I8 fails the handler's own row (the last
  statement of the transaction) — the session row and the `authn.saml.login_succeeded` row are
  both absent afterwards. I13 fails the session store's row (the middle statement) — the session
  row, `authn.session.created` and `authn.saml.login_succeeded` are all absent. Both assert the
  *atomicity* of one transaction, not just its failure handling.
- **The migration replay lives in `cmd/asmita`.** The `golang-migrate` runner is internal to
  `cmd/asmita/internal/migrate`, so the `authn` schema cannot be replayed from inside the
  `authn` module — the same reason `TestAuthnMigrationUpDownUp` already lives there.
- **`govulncheck` is not a gate (Q4).** The repo's Go 1.26.3 toolchain carries 21 reachable
  standard-library findings fixed by `go1.26.10`; the bump was deferred by the user to its own
  repo-wide task. I12 asserts the **resolved** `goxmldsig` version instead — offline,
  deterministic and gating.
- **`github.com/beevik/etree` is a direct dependency.** We traverse the raw SAML document
  ourselves (the algorithm allow-list of D7 and the structural pre-check of §5.8) instead of only
  through the library, so the XML parser is imported directly rather than reached transitively.
  It was already in the module graph via `crewjam/saml` — making it direct adds **no** new module
  to the tree — and it is inside the same import firewall (`scripts/check-boundaries.sh`, ADR 005),
  negative-tested in `modules/authn/firewall_test.go`.
- **The signing certificate is minted with the SP key, never back-filled.** `signing_keys.certificate_pem`
  is written in the same INSERT that creates the key, and only the **SP** key gets one — the OIDC
  key never carries an SP certificate. Under D13a the SP has its own key, so there is nothing to
  back-fill: a tenant's SP key is created complete (RSA + certificate) by an explicit
  administrative action (`asmita saml-sp-key -tenant <slug>`), and it is rotated with
  `asmita saml-sp-key -tenant <slug> -rotate`. The certificate is never written on a read path,
  where the write could not carry the audit row STRUCTURE rule 3 requires (the SAML audit taxonomy
  is closed, and the keystore has no audit seam of its own). Only **RSA** keys get a certificate:
  the SP signs its AuthnRequests with RSA-SHA256 (D7/D13), so a certificate for another key type
  would advertise a capability the SP cannot use.
- **The OIDC key and the SP key never mix.** `authn.signing_keys.purpose` separates them: the JWKS
  (`KeySet`), the signing key (`SigningKey`) and the tenant's signature algorithms read
  `purpose = 'oidc'` only, so the SP's RSA key is never published to OIDC clients and never
  changes the tenant's advertised algorithms.
- **The NameID resolves against trusted identity only (D11a).** The directory's subject-key lookup
  searches the canonical email, the login identifiers and the **admin-owned** `app_metadata` — the
  user-editable `user_metadata` is never searched, so a user cannot claim another user's
  identity by editing their own profile. Which attribute the NameID maps to is **per tenant**
  (`authn.saml_idps.name_id_attribute`, default `email`), because every organisation's IdP asserts
  its own identifier shape.
- **Open item (not dropped): the `app_metadata` lookup has no index.** The custom-key path
  compares `app_metadata->>key = value` (a text comparison, so a numeric or boolean attribute
  still matches the string an IdP sent) — correct and RLS-scoped to the tenant, but it is a scan
  over the tenant's users. A tenant-scale index (a GIN index on `app_metadata`, or a generated
  column) belongs with the directory's own performance work, when a tenant's user count makes the
  scan measurable. Recorded here rather than silently deferred (AGENTS.md priority check).
- **The SP metadata is published before an IdP is registered.** `GET /{tenant}/saml/metadata`
  needs only the tenant's own key and certificate — it does **not** require an enabled
  `authn.saml_idps` row. The metadata document is what an operator hands to the IdP
  administrator; making it depend on a registration that has not happened yet would invert the
  order. (The IdP registration itself still has no admin surface in M2.6 — Q5, store-level only.)
- **The ACS rate limiter is process-local.** The counter table lives in the replica's memory, so
  a multi-replica deployment enforces the limit **per replica**. It is a bound on unauthenticated
  work, not a distributed quota; a shared quota would need the `libs/cache` seam (M5.x).
- **The integration proofs run in CI.** The two new integration files follow the repo-wide skip
  pattern (`DATABASE_URL` unset **and** `CI` unset ⇒ skip), so `make test-integration` exercises
  I1–I15 against the CI Postgres service instead of skipping there.

### 11.7 Implementation critic (independent, after the build)

**Agent**: `implementation-critic` (read-only; the generator ≠ the evaluator). The critic's
session hit the provider's usage limit **before it emitted its formatted verdict**, but every
finding it had confirmed is recorded below, with the file:line evidence it quoted and the fix
that was applied. Two findings it raised as *design-level* are not code defects and are recorded
as open questions for the user in §11.8.

| # | Severity | Finding (critic's evidence) | Resolution |
| --- | --- | --- | --- |
| 1 | major | `modules/authn/go.mod:29` — `beevik/etree` was imported directly but marked `// indirect`; `go mod tidy -diff` was not clean | **Applied** — `go mod tidy` promoted it to a direct `require`; documented in `docs/STRUCTURE.md` §5 and ADR 005 |
| 2 | major | `assertion.go:231-255` — `checkSignatureAlgorithms` inspects only `//SignatureMethod`, never `//DigestMethod`; `goxmldsig` v1.6.1 accepts `http://www.w3.org/2000/09/xmldsig#sha1`, so a **SHA-1 digest** passed the allow-list with no opt-in and no audit — a direct hole in D7 | **Applied** — the check now covers the digest algorithm; a SHA-1 digest needs the tenant's SHA-1 opt-in, an unknown digest is rejected (U23) |
| 3 | major | `ratelimit.go:42-46` — the key table grew without bound: `prune` only ran when the table was already at the cap and could not free anything, so an attacker-controlled key space grew the map | **Applied** — `reserve` keeps the table at `maxLimiterKeys`: expired windows first, then the oldest live one (U25) |
| 4 | major | `handlers.go` — the SP-initiated path was proven against a **test double**: `opstorage.SetAuthRequestAuthorized` was never exercised, so I4's "completes a session" was unproven | **Applied** — the integration env now wires the real `opstorage.Storage` (wrapped only to record the arguments) and I4 reads the `authn.sessions` row it wrote |
| 5 | major | `handlers.go` — the metadata endpoint required an **enabled IdP row**, inverting the order (the metadata is what the operator hands to the IdP administrator) | **Applied** — `Builder.MetadataSP` publishes the SP descriptor from the tenant's key alone (U/I15 cover the route) |
| 6 | major | `authn.go:165` — `DenyAllSubjects{}` was hard-coded and `authn.Deps` had **no** `Subjects` field, so a directory-backed resolver could never be injected | **Applied** — `authn.Deps.Subjects` (optional, deny-closed default) mirrors `Deps.ResolveEffective` |
| 7 | major | the production wiring was untested: the SAML tests built the handler directly and injected the tenant context by hand, so the route table, the tenant-prefix strip and the tenant-context seeding were unproven | **Applied** — I15 drives the real chain (gateway → mount → flows → SAML) in `cmd/asmita/saml_integration_test.go` |
| 8 | major | `saml_integration_test.go` (I1) — the metadata test asserted the entity ID and the ACS URL but **not the signing certificate**, which §6.2 I1 requires | **Applied** — I1 now asserts the tenant's certificate appears in the document |
| 9 | minor | `assertion.go` — `ReasonDestination` was declared but never produced, and the library's `Destination` rejection was audited as a generic failure | **Applied** — `checkResponseDestination` mirrors the library's rule and classifies the rejection (U24) |
| 10 | minor | `assertion.go` — the required-attribute check ran per **mapped key**, so two assertion names mapping to one directory attribute let a partial profile through | **Applied** — the check is per assertion name (U26) |
| 11 | minor | `keystore/keys.go` — a certificate was minted for ECDSA keys too, but `ActiveSigningMaterial` accepts RSA only: the column advertised a capability the SP cannot use | **Applied** — only RSA keys get a certificate |
| 12 | minor | `handlers.go` — the `Deps` doc comment claimed "any nil seam fails closed" while a nil `Store`/`Auth`/`Sessions`/`Audit` would panic | **Applied** — the comment now states the truth (a missing seam is a wiring bug) |
| 13 | minor | the rate limiter's process-local nature was undocumented | **Applied** — recorded in §11.6 and in `modules/authn/README.md` |
| 14 | minor | §5.8 claimed "Unsigned assertion → rejected by the library (`WantAssertionsSigned` default)"; the library's actual behaviour is `signatureRequired` on the response/assertion | **Applied** — §5.8 now states the real rule |
| 15 | minor | the as-built additions (U21+, I14+) were recorded in §11 only, not in the normative §6.1/§6.2 | **Applied** — §6.1 and §6.2 now carry U21–U26 and I14–I15 |
| 16 | minor | `modules/authn/firewall_test.go` — the negative test covered `crewjam/saml` and `etree` but not `goxmldsig` | **Applied** — all three libraries are negative-tested |
| 17 | minor | the CI skip pattern in the two new integration files (`CI` set ⇒ skip) meant the SAML proofs never ran in CI | **Applied** — the repo-wide pattern (`DATABASE_URL` unset **and** `CI` unset) is used now |
| 18 | minor | the ACS panic net wrote **no** audit row and logged the raw panic value (which can carry assertion content) | **Applied** — the net writes an `authn.saml.login_failed` row and logs no value; a structural pre-check removes the panic path in the first place |
| 19 | minor | `store.go` — two `json.Marshal` errors were ignored | **Applied** — both are handled |
| 20 | minor | the rate-limit key used `RemoteAddr` only, so every client behind a proxy shared one bucket | **Applied** — the key uses the platform's own `session.ClientIP` with the trusted-proxy allow-list |
| 21 | minor | `docs/STRUCTURE.md` §5 / ADR 005 did not list `beevik/etree` | **Applied** — both updated in the same change |

Two further points the critic raised are **design-level consequences of the approved design**,
not defects. **Both were put to the user and answered on 2026-10-22**: the SP gets its own RSA
key inside M2.6 (D13a, §8.1 Q6) and the NameID resolves through the directory's generic
subject-key lookup with a per-tenant mapping (D11a, §8.1 Q7).

### 11.8 Open questions for the user (design-level, raised by the critic)

**Q-A — the SP key. ANSWERED 2026-10-22 (see §8.1 Q6).** D13 reuses the tenant's OIDC signing key
and requires it to be RSA, but the platform's default algorithm is **EdDSA**
(`internal/keystore/keystore.go:40`), so a tenant that had not rotated to RSA had **no** SAML SP
at all. The user chose **the SP gets its own RSA key, inside M2.6** — D13 is amended by **D13a**
(§4): a `purpose` column on `authn.signing_keys`, a separate SP key with its own lifecycle, an
explicit `asmita saml-sp-key` action, and a JWKS that never publishes it. The consequence
recorded in the code: a tenant with **no SP key** has no SAML SP (fail-closed,
`ErrNoSAMLKey`) — the same posture D13 had for a non-RSA key, but now the tenant's OIDC algorithm
is free.

**Q-B — the subject resolver. ANSWERED 2026-10-22 (see §8.1 Q7).** D11 requires the `NameID` to resolve to
an existing user, and the directory had no user-lookup seam — so every SAML login failed closed and
the feature was inert in production. The user chose **build the generic directory lookup now,
with a per-tenant mapping**: `directory/contract.UserResolver.ResolveBySubjectKey` (the directory
owns the users, so the lookup belongs to the directory — and it is generic: SAML is the first
consumer, SCIM and the legacy importers follow in M4), searching only directory-controlled
identity, plus the per-tenant knob `authn.saml_idps.name_id_attribute` that names which attribute
the NameID maps to. D11's "no just-in-time provisioning" stands.

