# D026 — Passkeys / WebAuthn (M2.3 umbrella)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.3 — Passkeys/WebAuthn (small lib or stdlib-assist): enrollment + login, resident keys (issue #__) |
| **Author / date** | opencode, 2026-10-20 |
| **Approved by / date** | — |
| **Supersedes / superseded by** | — (extends `016`/`023`; consumes ADR `004`; feeds `M2.5`, `M2.7`, `M2.8`, `M3.4`) |
| **Sub-designs** | [`026a`](026a-rp-id-and-tenancy.md) · [`026b`](026b-credential-model.md) · [`026c`](026c-ceremonies-and-login.md) · [`026d`](026d-policy-and-recovery.md) |
| **Research** | [`docs/research/2026-10-20-technical-webauthn-passkeys.md`](../../research/2026-10-20-technical-webauthn-passkeys.md) |
| **ADR** | [`docs/decisions/004-webauthn-rp-id-subdomain.md`](../../decisions/004-webauthn-rp-id-subdomain.md) |

> **One-line shape.** Add **WebAuthn/passkeys as a first-class, per-tenant-scoped credential factor** in
> the `authn` module: a new `authn.webauthn_*` store, a **subdomain-per-tenant RP ID** (`{slug}.{host}`,
> ADR `004`) so credentials are cryptographically tenant-scoped, register/authenticate ceremonies that
> complete a pending auth request into a **session** with `amr=["webauthn"]`/`hwk` and AAL derived from
> the *verified* UV flag, and a policy/recovery surface (`u2f`-style sign-count as a **risk signal only**,
> attestation `none` by default, UV configurable but `required`-by-default, second-passkey + recovery-code
> posture) all registered in the `017` tenant-config registry.

---

## Why We're Building This

### Problem statement
Part 3's proof gate is "*OIDC login round-trip with **passkey** + MFA by tenant policy*"
(`MILESTONES.md`), and `016` shipped only the OP core with a **stub** login surface
(`internal/loginstub` performs no credential check and is mounted only under `AUTHN_LOGIN_STUB=1`).
Today Asmita can authenticate nobody: there is no credential, no ceremony, and no browser-facing
authentication factor at all. The approved auth-flow wireframes (`021a` A3 conditional-UI sign-in,
`021b` A8 enrolment, `021c` recovery) describe exactly the passkey surfaces and have **no owner**
until M2.3. `docs/STRUCTURE.md` §5 lists `go-webauthn` as the M2.3 dependency ("small-libs
candidate; ADR at M2"), so the library choice is pre-committed but unvalidated.

Deeper: WebAuthn scopes every credential to an **RP ID that is a bare hostname** — paths and ports are
irrelevant to the ceremony — so Asmita's current issuer mode (`/t/{tenant}`, one host, many tenants)
would put **two tenants in one cryptographic scope**: a discoverable credential can be silently
overwritten across tenants (a WebAuthn authenticator stores **one discoverable credential per user
handle per RP ID**), and a tenant-A credential is structurally exercisable at tenant-B's origin. The
W3C maintainers state plainly that "multiple independent applications on one host" is **not a
supported deployment pattern** ([w3c/webauthn #2457](https://github.com/w3c/webauthn/issues/2457)).
So M2.3 is not "add a factor": it forces an **RP-ID / multi-tenancy decision** that changes the
deployment shape.

### Value
M2.3 is what makes Asmita **an authenticator** rather than an OP skeleton. It gives (1) the user a
phishing-resistant, passwordless primary factor with a recovery path; (2) the tenant a policy surface
— UV requirement, attestation posture, resident-key requirement, MFA-by-policy — that feeds the Part 3
proof gate; (3) the platform the **credential anchor** later tasks consume: the sessions/AMR/AAL model
(`023`) gains its strongest `amr`, `M2.5` renders against the ceremony contracts defined here, `M2.7`
audits the ceremonies, `M2.8` exercises the store in the rotation drill, and `M3.4`'s attribute-level
visibility can treat "has a passkey" as an access-impacting attribute. It is the first *real*
authentication factor in the system.

### Criticality & Priority
**Critical, now.** Blast radius if absent or wrong is severe: a wrong RP-ID choice silently collapses
tenant isolation at the cryptographic layer (cross-tenant credential overwrite / exercise); a wrong UV
default lets a UP-only passkey masquerade as AAL2 and break the "MFA by tenant policy" gate; storing
the public key or AAGUID wrong (or not persisting the sign counter / `uvInitialized` flag) is a silent
clone-detection / re-attestation defect that cannot be repaired retroactively; failing to bind a
ceremony to `tenant_id + user_id + challenge` is a classic authentication-bypass. It is the **first
task of Part 3 after sessions**, on the critical path to `2.4` (MFA policy) and `2.5` (registration/
login rendering). **Task id + Depends → Done when:** `M2.3` · `M2.1` → *enroll → login round-trip;
recovery path*. Design is split (per AGENTS.md "split large designs") into this umbrella + four
grillable sub-designs because it spans four bounded concerns (RP-ID/tenancy, credential store,
ceremonies/login integration, policy/recovery) with an ADR-class deployment decision in the first. It
is **product** work, **now**, not infra.

---

## 0. Read-first / preconditions (frozen facts this design builds on)

- **`016` (M2.1, APPROVED + `[x]`)** fixed: `authn` is a firewalled module (no OP/JOSE import outside
  `opstorage`/`provider`/`mount`); the login surface is reached via `issuer.Resolver.LoginURL(slug, id)`
  → `mount.Deps.Login`; login completion is `opstorage.Storage.SetAuthRequestAuthorized(ctx, tenant, id,
  subject, amr, acr, authTime, device)` which **mints the session** (023a §7.8) on one tx; the
  **issuer resolver already supports `mode="subdomain"`** (`issuer.New(base, mode, insecure)`,
  `AUTHN_ISSUER_MODE=subdomain`, `Slug` reads the leftmost host label, `Issuer(slug)` = `https://{slug}.{host}`,
  `LoginPath` = `/login`) — §3 D1 option B, §7.5. So the R1 decision is a **config/wiring** change, not a
  rewrite. Per-tenant config is read from the resolved `tenantconfig.Effective` on the request context
  (`tenantconfig.WithEffective`, D4-A).
- **`023` (`023a`–`023d`, APPROVED + `[x]`)** fixed: `authn.sessions` (with `amr text[]`, `aal smallint`,
  `auth_method text`), `authn.session_devices`, `authn.session_clients`, `authn.grants`
  (migration `000002`); `contract.SessionReader`/`SessionWriter`; the **AMR/AAL model** a passkey
  enrols into; `Begin(ctx, pool, tenant)` sets `SET LOCAL app.tenant_id`; mutation + audit are one tx.
- **`017`/`G1` (APPROVED + `[x]`)** fixed the config model: `libs/tenantconfig` registry + `Policy`
  (`Key`, `Default`, `Decode`, `Validate`, `Stability`, `Describe`) + profiles + fail-closed `Effective`;
  authn already registers keys in `internal/token/policy.go` (`RegisterConfig(reg, SessionDefaults)` via
  `authn.RegisterConfig`).
- **`UX.2`** (`021a` A3 conditional-UI sign-in · `021b` A8 enrolment · `021c` A11–A13 recovery,
  APPROVED) owns the **rendered** passkey surfaces; M2.3 owns the **server contracts + semantics** they
  render against. **`UX.6`** (handoff spec) is still open and gates `M2.5`, not `M2.3`.
- **`STRUCTURE.md` §5** pre-commits `go-webauthn` for M2.3 with "ADR at M2". `STRUCTURE.md` §2.6
  small-libs policy applies; §5 must list the pin in the same change that adds it.
- **`ADR 001`–`003`** exist; the RP-ID decision here becomes **`ADR 004`** (`docs/decisions/`).
- **Two-id model** (`D005`): every store carries `tenant_id` + `region`; RLS `FORCE`d; tenant context
  only from the verified session/issuer, never from request input (STRUCTURE rule 4).

**User decisions taken before drafting (2026-10-20, one-at-a-time; recorded in §8):** Q1 = **R1**
subdomain-per-tenant RP IDs; Q5 = **P1** sign-count risk-signal only; Q6 = **configurable
`mfa.passkey.uv`, default `required`**, AAL from verified UV; Q9 = **second passkey + recovery codes
primary, email/OTP a logged downgrade**. The remaining research questions (Q2/Q4/Q7/Q8/Q10–Q14) are
resolved to the research recommendation and listed with their disposition in §8.

---

## 1. Scope

**In:** WebAuthn/passkey factor for `modules/authn` — RP-ID/tenancy model + ADR `004` (`026a`); the
credential store `authn.webauthn_users` + `authn.webauthn_credentials` + ceremony-state table +
migration `000003_authn_webauthn` (`026b`); registration + authentication (discoverable and
allow-list) ceremony handlers wired into the `mount` login surface and completing into a session via
`SetAuthRequestAuthorized` (`026c`); policy keys (`authn.webauthn.*`, `mfa.passkey.uv`) in the `017`
registry + sign-count/attestation/MDS/AAGUID/UV/recovery posture (`026d`); the `contract` surface M2.5
renders against; audit/event taxonomy for ceremonies; the test strategy (in-process
`virtualwebauthn` + opt-in CDP browser E2E).

**Out:** TOTP + backup codes + the MFA *policy* engine — **`M2.4`** owns `mfa.*`, the display-once
recovery codes, and the "required MFA" enforcement (`026d` §7.7 defines the boundary); the rendered
pages themselves — **`M2.5`** (UX.2/UX.6); SAML-SP (`M2.6`); the JWKS rotation drill (`M2.8`); any
PoP/sender-constrained token work (`016` §13 Q13 reserved seam); LDAP/attribute visibility (`M3.4`).

---

## 2. Fit in the global picture

One owner (`modules/authn`), one schema (`authn`), **additive** migration `000003` (never edits
`000001`/`000002`). No new module, no new lib, no cross-schema FK/JOIN: the credential store links to
the user by `(tenant_id, subject)` only — the directory owns the user row, authn references it by the
opaque subject already used by sessions/grants. The RP-ID change is a **deployment/config** change
(`AUTHN_ISSUER_MODE=subdomain` + wildcard DNS/TLS), recorded as ADR `004`, and it is backwards
compatible with path mode at the code level (both modes stay supported; passkeys are simply
**deny-closed** in path mode — see §5 D1). Events/audit: `authn.webauthn.registered`,
`authn.webauthn.authenticated`, `authn.webauthn.removed`, `authn.webauthn.clone_warning`,
`authn.webauthn.registration_failed` — no PII, no key material (`026d` §7.6). Docs touched in the same
change: `STRUCTURE.md` §5 (pin), `modules/authn/README.md`, ADR `004`, **`scripts/check-boundaries.sh`
+ `modules/authn/firewall_test.go`** (D12 enforcement), this doc set + HTML companions.

---

## 3. Sub-design index

| Doc | Bounded concern | Decides |
| --- | --- | --- |
| [`026a`](026a-rp-id-and-tenancy.md) | RP-ID & multi-tenancy model + ADR `004` | R1 subdomain RP ID; per-tenant host; deployment prerequisites; deny-closed path-mode posture; building the shared `*webauthn.WebAuthn` per tenant |
| [`026b`](026b-credential-model.md) | Credential + ceremony data model & store | `webauthn_users` (user handle) + `webauthn_credentials` + ceremony-state; uniqueness keys; RLS/grants; `contract.PasskeyStore`; migration `000003` |
| [`026c`](026c-ceremonies-and-login.md) | Ceremony flows & login-handler integration | begin/finish registration + login (discoverable + allow-list); challenge binding; session completion (`amr`/`aal`/`acr`); route + `mount` wiring; manage/list/remove |
| [`026d`](026d-policy-and-recovery.md) | Policy, security posture & recovery | `authn.webauthn.*` + `mfa.passkey.uv` registry keys; sign-count P1; attestation `none`; AAGUID/MDS; BE/BS + flags persistence; conditional UI; recovery posture; event/audit taxonomy; test strategy |

---

## 4. Options considered (umbrella-level)

### 4.1 Library (Q3)
| Option | Trade-off | Evidence |
| --- | --- | --- |
| **`github.com/go-webauthn/webauthn` v0.18.2 (BSD-3)** — recommended | The de-facto Go RP library; ships the W3C-parity credential model, attestation verification, `SessionData`, discoverable/mediated ceremonies, MDS hook. Pinned by both upstream IAM codebases we reference (Kratos `v0.11.2`, Zitadel `v0.10.2`). | research §2; `pkg.go.dev` v0.18.2; `.refs/kratos/go.mod:35`, `.refs/zitadel/go.mod:42` |
| `duo-labs/webauthn` | **Archived/unmaintained.** | research §2 |
| Self-implement | OWASP explicitly advises against hand-rolling attestation/parsing; the CBOR/COSE/attestation surface is large and security-critical. | research §2 |

**Chosen: `go-webauthn/webauthn` v0.18.2.** v0.18.2 postdates the credential-model/storage
rework and the `go-webauthn/x` split; it is the version whose **own** PostgreSQL credential-store
guidance (§ "Storage") this design follows verbatim in `026b`. Minor upgrades tracked with a
migration note (SessionData encoding changes across releases ⇒ in-flight ceremonies must drain on
upgrade — research §2, `026c` §7.7).

### 4.2 RP-ID / multi-tenancy (Q1 — user decision)
| Option | Trade-off | Evidence |
| --- | --- | --- |
| **R1 — subdomain-per-tenant RP IDs** (`{slug}.{host}`) — **chosen by user** | Restores **cryptographic** per-tenant scoping; 016 already ships subdomain mode. Cost: wildcard DNS + wildcard TLS + host-based resolution become prerequisites (ops deliverable, Q14). | research §4; `issuer.go` subdomain path |
| R2 — shared RP ID + server-side invariants | No wildcard infra, but tenancy becomes an *application* invariant, not a cryptographic one; discoverable-credential overwrite across tenants must be defended by five hand-maintained invariants; per-tenant branding of the passkey prompt impossible. | research §4 (fallback invariants) |

**Chosen: R1** (user, 2026-10-20). Consequence: uniqueness key `(rp_id, credential_id)`; the
authentication manager is built **per tenant** from that tenant's resolved RP ID; path mode is
**deny-closed** for WebAuthn (no credentials can exist under a shared path origin). ADR `004`.

### 4.3 Design granularity
| Option | Trade-off |
| --- | --- |
| One monolithic `026` | Rejected: four independently-approvable bounded concerns, ~1 ADR, a migration, a login-handler integration, and a policy surface. |
| **Umbrella `026` + `026a`–`026d`** — recommended | Each sub-design is independently grillable/approvable/implementable (AGENTS split-large-designs). Chosen. |

---

## 5. Shared decisions (binding on `026a`–`026d`)

- **D1 — RP ID is a per-tenant hostname; availability is a global mode switch.** RP ID =
  `{slug}.{host}` derived from the issuer resolver in `subdomain` mode; origin = `https://{slug}.{host}`.
  Availability is governed by the **global, boot-resolved `AUTHN_ISSUER_MODE`** (user clarification,
  2026-10-20): under `subdomain` mode the feature is wired; in `path` mode (or when the host is not a
  registrable suffix — e.g. `localhost` in dev) WebAuthn is **deny-closed**: `/webauthn/*` returns `404`
  and the login surface offers no passkey option. This is a **deployment-level switch computed once at
  boot** (`Deriver.Enabled()`, `026a` §7.4) — **not** a per-tenant or per-request toggle. `localhost`
  is treated as a **single-RP dev shortcut** (RP ID `localhost`, one tenant only) — documented, never
  production.
- **D2 — Uniqueness key is `(rp_id, credential_id)`.** A credential is scoped to its RP ID; a user
  handle is unique per `(rp_id, user_id)` **and** per `(rp_id, handle)`. Store the user handle **once
  per user** (`webauthn_users`), never on the credential row (library guidance; `026b`).
- **D3 — Ceremonies are bound to `tenant_id + user_id + challenge`.** The challenge and the
  reconstructed `SessionData` are stored **server-side**, single-use, expiring, and consumed only by a
  Finish call under the **same** RP ID (library requirement). No ceremony state in the client.
- **D4 — Session completion reuses the M2.2 seam, but the seam must be widened for AAL (see §8.1 #3).**
  A successful WebAuthn finish calls `SetAuthRequestAuthorized(...)` with `amr = ["webauthn","hwk"]`
  (discoverable) or `["webauthn","swk"]` (allow-list) and `auth_method = "webauthn"`. **The shipped
  seam derives AAL from `len(amr)`** (`opstorage/authrequest.go` `aalFromAMR`: `len(amr) >= 2 ⇒ 2`),
  which would make **every** 2-element WebAuthn `amr` record `aal=2` regardless of UV — defeating D7.
  So M2.3 **widens the `loginstub.Authorizer` / `SetAuthRequestAuthorized` seam to take an explicit
  `aal int` parameter** (passkey passes `2` iff the assertion's **verified** UV flag is set, else `1`),
  and adds `acr` onto the **session** (today `acr` lands only on `authn.auth_requests`; `authn.sessions`
  has no `acr` column). This is a change to the **APPROVED `023a` §7.8** surface + `000002` schema —
  recorded as an open item for the user (§8.1 #3). Alternative (option set in `026c` §3.2): keep the
  seam and encode AAL in `amr` length — rejected because it conflates "distinct factors" with
  "assurance level". No new session *path* is invented either way.
- **D5 — Sign count is a risk signal, never a blocker (P1).** Persist `sign_count`, `clone_warning`,
  `backup_eligible`, `backup_state`, and the mutable `user_verified` (uvInitialized) flag; write them
  back on **every** successful login; a non-increase emits `authn.webauthn.clone_warning` and never
  fails the ceremony.
- **D6 — Attestation is `none` by default.** Tenant may opt into `direct` for enterprise fleets; the
  full **MDS is opt-in** (FIDO non-redistribution terms preclude bundling the BLOB). AAGUID is **always
  stored** and shown from an in-code name map; no MDS dependency in the default build (`026d`).
- **D7 — UV is configurable, `required` by default, fail-closed.** `mfa.passkey.uv ∈ {required,
  preferred}` registered in `017`; an unset/unreadable key resolves to `required`. AAL is derived from
  the **verified** flag, so a tenant that relaxes to `preferred` records `aal=1` for UP-only passkeys.
- **D8 — Resident (discoverable) keys required by default** (`residentKey: required`,
  `userVerification` per D7), enabling username-less passkey login; allow-list login remains supported
  for non-discoverable/explicit flows and step-up.
- **D9 — Recovery posture.** Primary: a **second registered passkey** (self-service); secondary:
  **one-time recovery codes** — owned by **M2.4** (display-once, hashed), M2.3 owns the passkey factor
  and the **post-recovery re-enrolment prompt**. Tertiary: verified-email/OTP **downgrade**, deliberate
  and **audited** (rate-limited, never silent, no auto-login — session-fixation guard from UX.2 A12).
  Fairness/anti-oracle: identical responses for unknown user vs. no credential on the allow-list paths.
- **D10 — One store, one owner, additive migration.** `026b` owns migration `000003`; all WebAuthn
  tables live in schema `authn`, carry `tenant_id` + `region`, are RLS-`FORCE`d, and are written
  through `tenancy.Begin` only.
- **D11 — No secrets in logs/audit.** Never log or audit credential public keys, the challenge, the raw
  attestation object, or user handles; audit carries IDs + flags + outcome only (`026d` §7.6).
- **D12 — Package firewall preserved (and enforced).** The `go-webauthn` library and `protocol` types
  appear **only** inside `internal/webauthn` (`tenant.go`/`manager.go`/`store.go`/`model.go`/
  `handler.go`/`flows.go`/`authz.go`) — the store↔handler exchange of library types is **intra-package**
  and legal; nothing across `contract/` or the public `authn` surface may leak a library type. This is
  **enforced**, not asserted: `scripts/check-boundaries.sh` gains a `github.com/go-webauthn/*` case
  allowing only `*/internal/webauthn` (mirroring the existing `zitadel/oidc`/`go-jose` cases), and
  `firewall_test.go` gains a negative test (a source importing `go-webauthn` outside the allow-list must
  fail) — both listed as **same-change docs** (critic #5/#7).

---

## 6. Standards adherence

- **WebAuthn L2/L3** (`navigator.credentials.create/get`, `PublicKeyCredential` JSON, `credProtect`),
  **CTAP2** resident/discoverable credentials, **COSE** key encoding — handled by the library; this
  design consumes `protocol.*` and must not re-implement parsing (research §1/§9).
- **NIST SP 800-63B / 800-63-4 syncable-authenticator** guidance: a synced passkey is single-factor-ish
  unless combined with a second factor or UV; hence `mfa.passkey.uv` and the AAL-from-verified-UV rule
  (D7), and the "passkey + MFA by tenant policy" proof gate (research §5, `026d` §3).
- **OWASP Passkey/WebAuthn cheat sheet**: treat the counter as a risk signal (D5); attestation `none`
  default (D6); require discoverable credentials for passkey UX (D8); bind ceremony state server-side
  (D3) (research §9).
- **W3C RP-ID rules**: RP ID must equal or be a registrable suffix of the origin host; no path/port —
  the reason for ADR `004` (research §4).
- **FIDO MDS usage terms**: limited, non-redistributable grant ⇒ runtime out-of-band consumption only,
  opt-in (D6, research §8).

---

## 7. Attack vectors (design perspective)

| Vector | Mitigation |
| --- | --- |
| Cross-tenant credential exercise / discoverable overwrite | Per-tenant RP ID (D1) ⇒ different RP scope; server-side binding of ceremony to `tenant_id` (D3); no shared RP ID in prod |
| Challenge replay / cross-ceremony substitution | Server-stored, single-use, expiring challenge; `SessionData` restored verbatim; Finish under the same RP ID only (D3) |
| Origin spoofing / phishing | Origin verified against the configured RP origin by the library; RP ID is a registrable suffix of the origin (D1) |
| User-handle confusion (attacker supplies another user's handle) | `handle` unique per `(rp_id)`, bound to `user_id`; discoverable finish resolves handle→user and rejects a mismatch (D2, `026c`) |
| Clone / cloned authenticator | Sign-count is a risk signal only (D5) — never a hard fail (synced passkeys always report 0) |
| UP-only passkey presented as AAL2 | AAL derived from the **verified** UV flag (D7); UP-only ⇒ `aal=1` |
| Credential-allow-list enumeration | Identical begin/response shapes + timing-insensitive flow for unknown vs. known users (`026d` §6, UX.2 A11) |
| Credential-store PII/secret leakage | Store public key + metadata only; never log/audit key material, challenge, or attestation; RLS + purge posture (`026b`, D11) |
| Stale/abandoned ceremony state | Short TTL + reaper + single-use consumption (`026b` §7.6) |
| Removal of the last passkey (lockout) | Second-passkey / recovery-code posture (D9); warn on last-credential removal (`026c` §7.6) |

---

## 8. Counter-questions & decisions

Research carried **14 open questions**; all are resolved below. Q1/Q5/Q6/Q9 were asked of the user
one at a time on 2026-10-20 (before drafting, per `design-grill`); the rest take the research
recommendation and are recorded for transparency.

| # | Question | Decision | Source |
| --- | --- | --- | --- |
| Q1 | RP-ID strategy under path mode | **R1 — subdomain-per-tenant RP IDs** | **user, 2026-10-20** |
| Q2 | Per-tenant host shape | RP ID = `{slug}.{host}`; origin = `https://{slug}.{host}`; path mode deny-closed | follows Q1 · `026a` |
| Q3 | Library pin | `go-webauthn/webauthn` **v0.18.2** (BSD-3); bump with migration note | research §2 |
| Q4 | Credential uniqueness key | `(rp_id, credential_id)`; handle unique per `(rp_id,user_id)` & `(rp_id,handle)` | follows Q1 · `026b` |
| Q5 | Sign-count policy | **P1 — risk signal only, never block** | **user, 2026-10-20** |
| Q6 | UV posture + AAL mapping | **configurable `mfa.passkey.uv`, default `required`**, fail-closed; AAL from verified UV | **user, 2026-10-20** |
| Q7 | Attestation default | `none`; `direct` opt-in per tenant; no conveyancing/policy engine in v1 | research §6 · `026d` |
| Q8 | AAGUID / MDS | Always store AAGUID + in-code name map; **MDS opt-in**, never bundled | research §8 · `026d` |
| Q9 | Recovery posture | **Second passkey + recovery codes primary; email/OTP a logged downgrade** | **user, 2026-10-20** |
| Q10 | Ceremony state location | Server-side, single-use, expiring, RP-ID-bound | research §9 · `026c` |
| Q11 | Conditional UI | Support `mediation: "conditional"` + an explicit button (progressive enhancement) | research §7 · `026d` |
| Q12 | Test strategy | In-process `descope/virtualwebauthn` for all ceremony logic + opt-in CDP browser E2E | research §10 · `026d` |
| Q13 | M2.3/M2.4 boundary | M2.4 owns TOTP, backup codes, MFA-policy enforcement; M2.3 owns the passkey factor + re-enrolment prompt | `026d` §7.7 |
| Q14 | Ops prerequisites owner | Wildcard DNS/TLS + host-based resolution = **ops deliverable** (M6.x/`M6.2` adjacency); M2.3 ships the code + a documented prerequisite; dev uses `localhost` single-RP | `026a` §7.5 |

### 8.1 Numbered open items (for the user at review)
1. **Ops timing for R1 prerequisites.** **DECIDED by the user 2026-10-20: recommended option.**
   R1 requires wildcard DNS + wildcard TLS + host-based tenant resolution before passkeys are *usable
   in production*. M2.3 **delivers the code + a documented prerequisite** and proves the round-trip on
   the `localhost` single-RP dev path; the wildcard infra is booked as an **ops deliverable attached to
   the deploy milestone adjacent to `M6.2`** (which already owns prod-posture deploy/DR), **not** M2.3.
   *Additional user clarification (2026-10-20):* WebAuthn availability is a **global, deployment-level
   configuration keyed on the issuer mode** — the feature is enabled when the deployment runs in
   `AUTHN_ISSUER_MODE=subdomain` and is **deny-closed** under `AUTHN_ISSUER_MODE=path`. It is a global
   mode switch resolved once at boot (D1, `026a` §7.4), **not** a per-tenant or per-request toggle. The
   wildcard infra is the deployment-side prerequisite for choosing subdomain mode.
2. **`acr` value string.** **DECIDED by the user 2026-10-20: URN style.**
   `acr = "urn:asmita:aal2"` when UV is verified, `"urn:asmita:aal1"` otherwise. Rationale: it encodes
   the exact assurance level 1:1 with `023`'s `aal` column (so the two can never drift), is
   self-describing for any future `acr_values` step-up enforcement, and is namespaced so it cannot
   collide with a client-supplied value. (Alternatives — semantic `phrh`/`phr`, URI-authority
   `https://…/acr/…`, free string — rejected; see review record.)
3. **Widening the `023a` §7.8 session-completion seam (critic finding #1 — BLOCKING).**
   **DECIDED by the user 2026-10-20: YES — widen the seam explicitly.** The shipped
   `loginstub.Authorizer.SetAuthRequestAuthorized(...)` has **no `aal` parameter** and derives AAL from
   `len(amr)` (`opstorage/authrequest.go` `aalFromAMR`); `authn.sessions` has **no `acr` column**
   (`acr` is written to `authn.auth_requests` only). M2.3's D7 ("AAL from the *verified* UV flag")
   cannot be expressed through it. **Decision:** change `SetAuthRequestAuthorized` to take an explicit
   `aal int` parameter, and add `acr text` to `authn.sessions` (additive migration step), passing `2`
   iff the assertion's verified UV is set else `1`. This modifies the **APPROVED `023a` §7.8** surface +
   `000002` schema; the amendment note is recorded in `023a` §7.8. The alternative — encode AAL in
   `amr` length (e.g. UP-only ⇒ `amr=["webauthn"]`) — was **rejected** (`026c` §3.2) because it
   conflates factor count with assurance level and breaks the `hwk`/`swk` vocabulary.

---

## 9. Grill verdict

**Round 1 (self-grill, `design-grill` Q1–17, 2026-10-20).** Verdict: **APPROVED WITH CHANGES** (all
changes applied in-doc before the critic round). Findings:

- **S1 — §0 extensiveness.** Why-preamble present in `026` and every sub-design (problem/value/
  criticality + task id + Depends→Done-when). ✔
- **S2 — granularity.** Four bounded concerns split into `026a`–`026d` (AGENTS split-large-designs). ✔
- **S3 — attribution column coupled to the library enum (CORRECTION APPLIED).** `026b` originally
  hard-`CHECK`ed `attestation_type IN ('none','self','basic','attca','anonca')`. In `go-webauthn ≥
  v0.17` `AttestationType` was split from `AttestationFormat` and the library now ships
  `IsAttestationFormatString` "to detect and migrate records from prior releases which stored the
  format string in the AttestationType field" (pkg.go.dev v0.18.2, `protocol.IsAttestationFormatString`).
  A hard DB enum would break on a library bump. **Fix:** removed the CHECK; the column is validated in
  Go (`model.go`) against the pinned library's values. Evidence applied in `026b` §7.3.
- **S4 — missing `discoverable` column (CORRECTION APPLIED).** Research §5 says to persist the
  `credProps.rk` result; the field was absent. **Fix:** added `discoverable boolean` to
  `webauthn_credentials`, to `contract.PasskeyCredential`, and to the round-trip test. Applied in
  `026b`.
- **S5 — option names verified.** `WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired)`,
  `WithConveyancePreference(protocol.PreferNoAttestation)`, `protocol.VerificationRequired`,
  `WithRegistrationOrigin`/`WithLoginOrigin` — all exist in v0.18.2 (pkg.go.dev v0.18.2 `protocol`).
  `protocol.ResidentKeyRequired()` also exists as the legacy `*bool` helper; the design uses the
  modern `ResidentKeyRequirement` value. ✔
- **S6 — tenancy/security (§2.6/2.7/2.8).** Every table carries `tenant_id`+`region`; RLS `FORCE`d;
  ceremony state server-side (D3); PII/secrets posture explicit (D11); deny-closed path mode (D1). ✔
- **S7 — architecture rules (§2.9–2.12).** No cross-module DB access (credentials link by subject);
  mutation + audit one tx; one `go.mod` per module; firewall preserved (D12); planner seam question
  answered below. ✔
- **S8 — dependency (§2.13).** One new runtime dep (`go-webauthn` v0.18.2, BSD-3, pre-committed in
  STRUCTURE §5) + one **test-only** dep (`descope/virtualwebauthn`) — both justified with cost. ✔
- **S9 — reversibility (§2.15).** Demo = enroll→login round-trip + cross-tenant negative test; rollback
  = unwire routes + `000003.down`. ✔
- **S10 — extensibility filter (§0b).** **Seams:** the factor is **explicitly sealed** as a concrete
  implementation, not an SPI seam — there is exactly one WebAuthn implementation and no plausible
  second consumer (rule 10: extract at second use). Documented as sealed with this reason. The
  **policy surface** *is* the extension point: tenants extend behaviour via `017` registry keys
  (interface = `tenantconfig.Registry`, default = shipped secure defaults). The **MDS provider** is a
  seam (`metadata.Provider`) shipped unset by default, opt-in — a plugin/demo proof is deferred with
  the MDS feature. ✔
- **S11 — open questions (§8.1).** Three items for the user (ops-milestone destination; the `acr` URN
  string; **widening the APPROVED `023a` §7.8 seam to carry `aal`** — critic #1). Each carries a
  recommendation. ✔
- **S12 — 10x break-point (§1 of the shape).** Ceremony table is high-churn; at 10× tenants the
  per-tenant RP-ID memoisation (`026a`) and the ceremony reaper are the first pressure points —
  both are O(1) per tenant and bounded by TTL, so they scale linearly; noted, no change needed. ✔

**Round 2 (independent `design-critic`, 2026-10-20).** Verdict: **REWORK** — 11 findings (3
build-stoppers), all substantiated against the codebase; all applied in-doc. Per the grill rule the
round-2 corrections that touch APPROVED designs go back to the user as §8.1 #1/#3.

| # | Sev | Finding (quote) | Fix applied |
| --- | --- | --- | --- |
| 1 | **blocking** | AAL is derived from `len(amr)`, not verified UV (`opstorage/authrequest.go` `aalFromAMR`: `len(amr) >= 2 ⇒ 2`); the seam has no `aal` param and `authn.sessions` has no `acr` column — D7 is unimplementable through the "existing" seam. | D4 rewritten: **widen the seam to take explicit `aal int`** + add `acr` to `authn.sessions`; raised as **§8.1 #3 (user decision, touches APPROVED `023a` §7.8)**. |
| 2 | **blocking** | Migration grants omit `system_batch`, but `ReapCeremonies` runs on the system pool (`authn.go` `StartSessionMaintenance(systemPool,…)`); every prior migration grants it (`000002:162`). | Added `GRANT … TO system_batch` for the ceremony table (and users/credentials) in `026b` §7.3 + a test. |
| 3 | **blocking** | `/webauthn/*` has no route-wiring mechanism: `mount.Deps` has no `WebAuthn` field and `Handler()` dispatches only `LoginPath` vs `Provider`; tenant ctx is seeded **only** inside `Handler()`. | `026c` §7.6 now specifies adding `WebAuthn http.Handler` to `mount.Deps` + a `/webauthn/` branch **inside `Handler()`** (the only place tenant ctx is seeded), with the guarantee restated. |
| 4 | major | Verbatim DML absent (only DDL + Go signatures). | Added verbatim `INSERT/UPDATE/DELETE` for every store method in `026b` §7.5a. |
| 5 | major | D12 firewall unenforceable: `scripts/check-boundaries.sh` has no `go-webauthn` case; `firewall_test.go` negative-tests JOSE only. | `026 §5 D12` now lists the `check-boundaries.sh` change + negative firewall test as same-change. |
| 6 | major | False claim: "`tenancy` import … already is in `contract/session.go`". | Corrected in `026b` §7.2 — the real justification is that the boundary script allows modules→`libs/*`. |
| 7 | major | Intra-package firewall rule not stated (store returns library types from `internal/webauthn`). | `026 §5 D12` now states the package-level rule: library types legal **inside** `internal/webauthn` (store↔handler), never across `contract/`/public `authn`. |
| 8 | minor | `TouchCredential` must use `Flags.UpdateWithUVInitialization` / `WithLoginAuthorizeUVInitialization`; unnamed. | Named in `026b` `model.go` mapping + `026c` §7.3. |
| 9 | minor | (attempted, not substantiated) ceremony `subject=""` + uniqueness. | Recorded as **dropped** (no defect beyond the design's own statement). |
| 10 | minor | Recent-auth requirement (OWASP §8(k)) unaddressed for credential add/remove. | `026c` §7.6 adds a recent-auth (`auth_time` window) gate on registration/removal + a config key. |
| 11 | minor | Go validator's accepted `AttestationType`/`Format` value set not enumerated. | `026b` §7.3 note + `model.go` now enumerate the set. |

Findings the critic **attempted but could not substantiate** (dropped): missing why-preamble; missing
research citation; `(rp_id,credential_id)` uniqueness; chi route collision; non-existent library
options; missing `region`; M2.3/M2.4 boundary contradiction; `PasskeyReader` seam. Each was verified
false or non-material.

---

## 10. Approval record

| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted | 2026-10-20 | umbrella + 4 sub-designs |
| Reviewer | user | answered Q1–Q3 | 2026-10-20 | Q1 widen seam; Q2 `acr` URN; Q3 ops-defer + global mode switch (§8.1 #1–#3) |
| Reviewer | user | **APPROVED** | 2026-10-20 | design set + ADR `004` approved; build may start |

---

## 11. Consequences & rollback

**Consequences.** (a) A deployment that wants passkeys **must** serve tenants on subdomains (or the
feature is absent, deny-closed) — a real ops cost, accepted by the user as R1. (b) The `authn` schema
gains three tables + a migration; the login surface gains `/webauthn/*` routes and a real factor.
(c) `mfa.passkey.uv` and `authn.webauthn.*` become part of the tenant-config contract forever
(deprecation via `Stability`, never removal). (d) `M2.4` and `M2.5` get a concrete boundary and store
to build on. (e) WebAuthn availability is a **single global deployment switch** keyed on
`AUTHN_ISSUER_MODE` (subdomain ⇒ on, path ⇒ off/deny-closed) — resolved once at boot, giving operators
one unambiguous knob and preventing an accidental partial deployment.

**Rollback.** Migration `000003` has a tested `down` (drop the three tables, keep schema/roles);
`/webauthn/*` can be unwired by config in one commit; `AUTHN_ISSUER_MODE` stays `path` by default so
no existing deployment changes until an operator opts in. No data outside `authn` is touched.

---

## 12. Build status

_Not started (design stage). Filled at close._
