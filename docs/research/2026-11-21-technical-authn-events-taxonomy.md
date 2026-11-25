# Research: authN event taxonomy, outbox emission & the PII boundary (M2.7 inputs)

- **Date**: 2026-11-21 · **Type**: technical · **Task**: **M2.7** — *Session & authentication
  audit events + PII boundary* (Depends: `2.2` → **Done when**: *events audited in-tx; no token
  material in logs/audit*)
- **Feeds**: `docs/designs/M2-authentication/034-m27-authn-events.md` (umbrella) +
  `034a-*` / `034b-*` (sub-designs) — research first, per AGENTS.md.
- **Read-first / do not re-derive**: the outbox mechanics axis was already researched for M1.7 —
  primary in-repo sources **`docs/research/2026-10-09-technical-directory-events-outbox.md`** (+
  its notes dir) and design **`docs/designs/M1-identity-directory/013-events-outbox.md`**
  (APPROVED). This report points at them and covers only the **authN-specific** axes: event
  taxonomy, PII/token-material in logs, back-channel logout durability, and ACR unification.
- **Method**: run **in-session** — sub-agents (`deep-research` fan-out, `design-critic`) are
  unusable (provider free-usage limit; precedent `033` §12, `032ec` §15). Local upstream clones
  (`.refs/*`, pinned 2026-10-08 per `docs/references/upstream-codebases.md`) = primary code
  evidence; web sources carry tier + URL + access date (Appendix); all accesses **2026-11-21**.
- **Tier legend**: **T1** = specification / standard / official upstream code · **T2** =
  vendor-official documentation / primary source · **T3** = practitioner article or library
  README (signal only, never load-bearing alone).

---

## 0. Why

### 0.1 Problem statement

Asmita's authentication layer (M2.1–M2.6 + the M2.4/M2.5 slices) now writes ~140 audit rows and
runs every real login path — password, TOTP, passkey, SAML, OIDC code flows — but **M2.7, the
task that owns the event contract and the PII boundary, was explicitly deferred** by a dozen
designs: `016` Q7 reserved `authn.v1.*` subjects *without emitting them*; `023` §5.5 denominated
"events/outbox deferred to M2.7"; `032c` D10/D31 gave the whole `authn.login.*` audit family away
to M2.7 (password login currently records **no** succeeded/failed row at all); `007` threat #3
promised a "log scrub rule in M2.7"; `032d` R6 promised ACR unification while two vocabularies
(`urn:asmita:acr:pwd|mfa` vs `urn:asmita:aal1|aal2`) are live in shipped logins; `023c` §8 #2
chose inline back-channel retries *because* no authn outbox exists, to be reworked at M2.7. The
work is therefore not "add some audits" — it is to make every deferred commitment real: a
designed `authn.v1.*` event contract on a transactional outbox, a complete `authn.login.*` audit
family, a proven no-token-material boundary across logs/audit/events, and one ACR vocabulary.

### 0.2 Value

Closing M2.7 turns authN from "locally audited" into a **first-class, contract-driven event
source**: downstream consumers (M4 provisioning, M5 webhooks/console, M6 compliance export)
subscribe to `authn.v1.*` instead of scraping rows; the audit viewer (`025`) gets the login
taxonomy + writer convention it needs; the Done-when proof (*events audited in-tx; no token
material in logs/audit*) becomes demonstrable rather than aspirational — directly feeding the
Part 3 proof gate (OIDC login round-trip with passkey + MFA, everything audited).

### 0.3 Criticality & priority

- **Criticality**: high on the security axis — an event/log pipeline that can carry token
  material is a credential leak (OWASP: logs become "classified themselves", T1/T2); a missing
  login-failure audit defeats ASVS 5.0 **V16.3.1** (log all authentication operations, success
  *and* failure) which M6.1's evidence pack must show. Blast radius if wrong: leaked secrets in
  log stores + un-auditable sign-ins + a second, incompatible event vocabulary that every later
  task would have to migrate around.
- **Priority**: **user-set order — M2.7 before M2.8** (recorded in `MILESTONES.md` header
  2026-11-21). M2.4/M2.5 closed `[x]` the same day; M2.7 is the active task, M2.8 follows
  (keystore invariant `016` §13 #17 still pending before M2.8).

---

## 1. Background — the commitment inventory (every forward reference to M2.7)

Surveyed 2026-11-21 (grep across `docs/designs/**`, `security/`, `modules/`). This table **is the
scope checklist** the design must close or explicitly discharge with evidence:

| # | Source (doc §line) | Commitment made to M2.7 | Current state (2026-11-21) |
| --- | --- | --- | --- |
| C1 | `016` Q7 + §4/§10 (`016:155,1012,1130`) | `authn.v1.*` event subjects **reserved only**; emit at M2.7; "M2.1 writes minimal authN audit rows; **M2.7 owns the full taxonomy and PII boundary**" | ❌ no `authn.outbox` table, zero emission (grep `outbox` in `modules/authn` → only comments) |
| C2 | `016` §7.11 (`016:692-706`) | exact minimal audit rows + "CorrID from gateway `X-Request-ID` in context; OpID from OTel span (**M2.7 owns the full taxonomy**); no token/secret material ever enters a row" | ⚠️ minimal rows shipped (`authn.token.issued/revoked`, `authn.client.auth_failed`); full taxonomy owed |
| C3 | `023` §5.5 (`023:236-246`) | minimum audit actions set (shipped); "**events deferred to M2.7** — the `iam.v1.session.*`/`iam.v1.token.*` event taxonomy and any `authn` outbox … denominated, not forgotten" | ⚠️ audits ✓ / events ❌ |
| C4 | `032c` §8 D10/D31 + F17 (`032c:302-303,413,454,475,1931`) | "Record **exactly one** action (`authn.consent.denied`) … **M2.7 owns the whole `authn.login.*` taxonomy**"; step transitions unaudited; new taxonomy would collide if invented early | ❌ **no `authn.login.*` action exists anywhere** (only the policy *key* `authn.login.require_verified_identifier`, `flows/policy.go:10`) |
| C5 | `007` threat #3 (log scrub rule) | "authN events carry event_id + subject, never token payload; **log scrub rule in M2.7**" | ❌ no scrub/redaction layer in the logger |
| C6 | `032d` R6 + out-of-scope table | **ACR unification** (webauthn/SAML direct-authorize paths keep own ACR "until M2.7 unifies"); MFA outbox events → M2.7; payloads metadata-only (PII prep) | ❌ **three live vocabularies** (see F5) |
| C7 | `023c` §7.1 + §8 #2 (`023c:67,381-382`) | back-channel logout: "bounded retries + audit **now**; **M2.7 reuses them via the outbox**"; "no authn outbox until M2.7" | ⚠️ inline goroutine retries + audit (safe, durable-ish, not outbox-backed) |
| C8 | `025` §4 writer convention (`025:145-167`) | writer rule issued to **M2.7/M3.5**: `<domain>.<entity>.<event>` with a last segment that falls out of the S1 outcome rule, **or** set `payload.outcome` explicitly; label map is display data | ❌ no new writers yet to bind; rule must be applied to every C1/C4 action |
| C9 | `025` §4 S2 backend precondition | audit-store **RLS policy + `GRANT SELECT` + index** = "the owning task's change" | ❌ `audit.audit_log`: RLS **off** (`relrowsecurity=f`), **no** tenant/corr index (PK only) — but see F6: documented stand-in, owner = `modules/audit` |
| C10 | `022` Q7 + `022a:8` (`B4 delivery`) | "authn owns delivery (`M2.7`)" for the identifier-change code email | ✅ **already shipped early**: S4b built `modules/authn/internal/notify` (Notifier seam + `net/smtp` sink) — ref is **stale**, discharge with evidence |
| C11 | `024` Q4 + `024a:229,421` (onboarding picker) | "invite email **once M2.7**" (capability gate for the C4 flow set) | ⚠️ the *seam* exists (C10); the invite *flow* is a M5.1 console feature — design must record which half M2.7 owes |
| C12 | `030:167` + `032d` out-of-scope | "Audit MFA events … events should be added"; MFA outbox events → M2.7 | ⚠️ MFA **audits** shipped in S3 (`authn.mfa.*`); MFA **events** not |
| C13 | `019:506` (`019` §C13) | audit viewer data source = "rows written in-tx by M1.7/**M2.7**" | ⚠️ rows exist; taxonomy/labels for login rows owed |
| C14 | `026b:10` | "audit MFA/WebAuthn (… M2.7 (audit))" | ✅ shipped in `026c`/S3 (`authn.webauthn.*`, `authn.mfa.*`) — discharge with evidence |
| C15 | `016:294` (threat #8) | "authN audit/events carry ids only (§7.11)" | ⚠️ holds today by discipline; **no test proves it** (Done-when needs a proof) |

---

## 2. Methodology

Five axes, each with primary sources; outbox mechanics (axis 2) intentionally **not re-derived**:

| Axis | Question | Primary evidence |
| --- | --- | --- |
| 1. Upstream event taxonomies | What do established IAM systems emit as authN events — naming, granularity, success/failure pairing? | Local clones: `.refs/keycloak`, `.refs/zitadel`, `.refs/kratos` (pinned 2026-10-08) |
| 2. Outbox/relay mechanics | (reuse) in-tx emission, relay, dedupe | `2026-10-09-technical-directory-events-outbox.md`, `013`, live `directory.outbox` |
| 3. Token material & PII in logs | What does "no token material in logs/audit" require, and how is it *proven*? | OWASP ASVS 5.0 + Logging Cheat Sheet (T1/T2), Go `log/slog` official docs (T1), practitioner patterns (T3) |
| 4. Back-channel logout durability | What does the spec permit/require for retries — does an outbox rework fit? | OIDC Back-Channel Logout 1.0 final (T1) + practice (T3) |
| 5. ACR/AMR vocabulary | What is an ACR semantically, and what should the one Asmita vocabulary be? | RFC 7519/8176 (T1), NIST SP 800-63-4 (T1), vendor practice (T2) |

---

## 3. Findings

### F1 — Upstream authN event taxonomies (local clones, T1)

**Keycloak** (`.refs/keycloak/server-spi-private/.../events/`, pinned `3c61…`): a flat, explicit
`EventType` enum with **`_ERROR` twin for every auth operation** — grep yields
`LOGIN|LOGIN_ERROR`, `REGISTER|REGISTER_ERROR`, `LOGOUT|LOGOUT_ERROR`, `CODE_TO_TOKEN(+_ERROR)`,
`REFRESH_TOKEN(+_ERROR)`, `VALIDATE_ACCESS_TOKEN(+_ERROR)`, `INTROSPECT_TOKEN(+_ERROR)`,
`UPDATE_PASSWORD(+_ERROR)`, `UPDATE_TOTP(+_ERROR)`, `GRANT_CONSENT(+_ERROR)`,
`REVOKE_GRANT(+_ERROR)`, `VERIFY_EMAIL(+_ERROR)`, `REMOVE_TOTP(+_ERROR)` … Admin actions are a
**separate family** (`admin/OperationType` + `ResourceType`), built through `EventBuilder` with a
controlled `Details` key map (`Details.java`, `AuthDetails.java`), delivered via `EventStoreSpi`.

**ZITADEL** (`.refs/zitadel/internal/eventstore`, pinned `8a54…`): a true event-sourced core —
typed event streams per aggregate; local grep shows the naming convention
`<aggregate>.<past-tense-event>` (`user.created`, `user.updated`, `user.deleted`, `user.added`);
events are the system of record (projections rebuild from them). Asmita is **not** event-sourced
(state lives in tables; the outbox is a side-car), but its subject naming already matches this
convention (`iam.v1.user.created`).

**Kratos** (`.refs/kratos`, pinned `b863…`): **no domain-event system at all** — the only "events"
are the file-watcher (`x/events`, `oryx/watcherx`) used for config hot-reload. An identity server
with no authentication-event trail is exactly the gap ASVS V16.3.1 forbids (see F3); worth citing
in the design as the anti-pattern Asmita deliberately avoids.

**Synthesis for the design**: (a) **explicit success/failure pairing** is the industry norm and a
compliance requirement, not a nicety; (b) controlled **detail-key allowlists** (Keycloak's
`Details`) map cleanly onto `025` §4's payload allowlist (`action`, `resource_type`,
`resource_id`, `outcome`, `reason`, …) — same idea, already specified; (c) keep **auth events and
admin events in separate families** (already true: `user.*`/`group.*` vs `authn.*`/`authz.*`).

### F2 — Outbox mechanics: established in-repo (point, don't re-derive)

Primary sources: **`2026-10-09-technical-directory-events-outbox.md`** (+ notes) and **`013`**
(APPROVED; structure to mirror: §3.1 subject catalog → §3.2 schema/migration → §3.3 store →
§3.4 relay → §3.5 in-tx write path → §3.6 wiring → §3.7 health checker → §3.8 data flow → test
plan → rollback → open questions → grills → verify). Frozen facts the authn design inherits:

- **One tx**: business write + outbox row + `audit_log` row share **one transaction** and one
  `event_id` (STRUCTURE rule 3); `Nats-Msg-Id` = `event_id` **only when a broker exists** — none
  does (NATS deliberately out of compose, M0.4: added only when a consumer exists).
- **Relay**: `FOR UPDATE SKIP LOCKED`, `attempts < 10`, `ORDER BY recorded_at, event_id`,
  publish via **`libs/spi.Publisher`** whose default implementation is the **inbox table** owned by
  `modules/audit` (`event_id UNIQUE` = consumer-side dedupe) — wired from `cmd/asmita`, so no
  module writes another module's schema.
- **Live precedent**: `directory.outbox` (migration `000006`) already publishes 11 `iam.v1.*`
  subjects (grep 2026-11-21: user/group/membership/attribute_schema/tenant_config/status_changed).
- **`modules/audit` owns** schema `audit`: `audit_log` (append-only, immutable trigger),
  `outbox` (M0 proof — the business-recorder seam), `inbox` (broker stand-in), plus
  `checker.go` (`audit.outbox.lag` readiness) and `contract/` (`Entry`, `AuditRecorder`). It
  "never opens its own connection for a write — the caller supplies the tx".

**Nothing here needs re-deciding**; `034a` cites this report + `013` and adapts the *content*
(subject set, emission sites) only.

### F3 — Token material & PII in logs: what "no token material" requires and how to prove it

**Standards (the Done-when's yardstick):**

- **ASVS 5.0** (the version M6.1 targets): **V16.2.5** (L2) — *when logging sensitive data, the
  application enforces logging based on the data's protection level*: credentials/payment
  **never**; session/access tokens only **hashed or masked**. **V16.3.1** (L2) — *log **all**
  authentication operations, successful **and unsuccessful***, with metadata such as factor type.
  **V16.3.2** — failed authorization attempts logged. **V16.4.2** — logs protected from
  modification. (Legacy numbering for the same rule: ASVS 4.0 **V7.1.1** — credentials never,
  session tokens only in "irreversible, hashed form"; **V7.2.1** — all authentication decisions
  logged "without storing sensitive session tokens or passwords".)
- **OWASP Logging Cheat Sheet** (T1/T2): the exclusion list — *"Session identification values
  (consider replacing with a hashed value if needed), **Access tokens**, … Authentication
  passwords, … Encryption keys and other primary secrets"* — should be "removed, masked,
  sanitized, hashed, or encrypted". Also: sanitize to prevent **log injection** (CRLF),
  correlate via safe ids.

**How Go code actually delivers this (all stdlib — small-libs compatible):**

1. **Type-owned redaction — `slog.LogValuer`** (official `log/slog` docs, T1): a type implements
   `LogValue()` and redacts *itself* (`Token` → `"REDACTED_TOKEN"`); the official example is
   literally a secret. Practitioner consensus (T3, multiple independent articles): this is the
   **robust** layer because the policy travels with the value — a future field or call site stays
   safe; **key-name-only redaction is bypassable** (`"upstream_token"` slips past a
   `token`-specific rule; `string(secret)` conversions defeat everything).
2. **Handler-level last guard — `HandlerOptions.ReplaceAttr`** (T1): rewrites/drops attributes
   before output (group-aware); good for a denylist of key *suffixes* (`_token`, `_secret`,
   `_password`, `authorization`, `cookie`, `code`) — but explicitly *"a last guard, not a complete
   privacy boundary"* (T3): it cannot see inside `msg`/error strings or mistyped keys.
3. **Message-side scrub (T3, pattern from `RedactingHandler` implementations)**: regex over
   strings for `Bearer …`, `password=…`, credentials in URLs (`scheme://user:pass@host` → strip) —
   optional hardening; every article warns it costs per-record regex and still misses novel shapes.

**Proof methodology (from ASVS 5.0 guidance + practitioner test recipes, T3):**
**canary testing** — plant a known password / access token / refresh token / OTP secret, run the
real flows, then **grep every log destination + every audit payload + every event payload** for
the canary; any hit = failure; automate it in CI. Pair with a unit test asserting
`LogValue()` output contains no secret, and a JSON-handler contract test asserting the emitted
field set.

**Synthesis for the design**: the boundary = **(1)** type-owned redaction on the few authn types
that hold secrets (`LogValuer`), **(2)** a small `ReplaceAttr` deny-suffix guard on the shared
logger, **(3)** a *writer-side allowlist discipline* for audit/event payloads (already the rule:
`025` §4 payload allowlist; `016` §7.11 "ids only"), and **(4)** a **canary integration test**
that proves 1–3 end-to-end. No new dependency; stdlib only.

### F4 — Back-channel logout durability: what the spec permits (the `023c` rework input)

- **OIDC Back-Channel Logout 1.0, final (2023-12-15, errata set 1)** (T1):
  §2.5 **retransmission**: an OP *"SHOULD NOT retransmit logout requests … unless it believes the
  previous transmissions may have failed due to potentially recoverable errors"* and *"SHOULD
  delay any retransmission"* — conservative by design; parallel fan-out is **encouraged**
  ("OPs are encouraged to send logout requests in parallel", §4.1) so one slow RP does not delay
  others. **Logout token `exp` ≤ 120 s is recommended** → *every retry needs a freshly minted
  token*; a queue that retries must re-mint, not replay. The token binds `sid`/`sub`, is
  JWT-signed, `typ=logout+jwt`, must not carry a nonce/AT hash confusion (§2).
- **Practice (T3)**: real OP retry ladders re-mint per attempt (e.g. 30 s → 2 m → 10 m → 1 h,
  abandon after) *because of token expiry*; `better-auth` uses a 5 s timeout and **no** retry
  explicitly citing §2.5's conservative stance; `authlib` queues deliveries and re-signs under
  expiry. Signal: nobody replays the same logout token; the durable part is *the intent*, not the
  bytes.

**Synthesis for the design** (seeds `034a`'s options, does not decide): the outbox row should
record the **durable fact** (`session ended` / `logout requested` per client member) + drive a
retrying delivery worker that **mints a fresh `logout_token` per attempt**, with the existing
audit trio (`authn.logout.delivered/skipped/delivery_failed`) kept as the outcome record. This
satisfies `023c` §8 #2 ("M2.7 reuses them via the outbox") without violating §2.5. Alternative
shape (keep inline retries, outbox only publishes the *fact*) must be weighed against the
wording of the commitment.

### F5 — ACR/AMR: one vocabulary (the `032d` R6 input)

**Semantics (T1):** **RFC 7519 §4.1.3** — `acr` identifies the *Authentication Context Class*
the RP relies on; values should be an absolute URI or an RFC 6711 registered string; `"0"` = low
confidence. **RFC 8176** — `amr` lists the *methods* actually used (separate axis: class vs
method). **OIDC Core 5.5.1.1** — essential-`acr` requests must fail auth when unmet.
**NIST SP 800-63-4** — AAL1 (some auth), AAL2 (≥ 2 distinct factors), AAL3 (phishing-resistant) —
the *classes* an ACR should encode.

**Practice (T2):** `login.gov` uses URI ACRs per assurance type
(`urn:acr.login.gov:auth-only` → "AAL1 or AAL2 depending on agency config"); Akamai documents
`urn:akamai-ic:nist:800-63-3:aal:N`; Keycloak (26.4+) ships an ACR→AAL mapping; OIDF publishes an
EAP ACR profile. Pattern: **URIs whose meaning = assurance class; method lives in `amr`.**

**Asmita's current three vocabularies (survey 2026-11-21):**

| Path | `acr` value | `amr` | Decision of record |
| --- | --- | --- | --- |
| flows (password → MFA finalize, incl. consent/account re-entry) | `urn:asmita:acr:pwd`, `urn:asmita:acr:mfa` | `pwd`/`otp`… | `032d` Q4 (=A: "from achieved AAL") |
| WebAuthn direct authorize | `urn:asmita:aal1`, `urn:asmita:aal2` | `webauthn` | `026c` Q2/D9 |
| SAML direct authorize | `urn:asmita:aal1`, `urn:asmita:aal2` (assertion + session) | `saml`(+ctx) | `031` D10 |
| login stub (dev) | `""` | stub | `016` loginstub |

Semantically the pairs **agree** (`acr:pwd` ≡ AAL1, `acr:mfa` ≡ AAL2, `aal1`/`aal2` same classes)
— only the **naming** diverges. RFC 7519 style favours class-encoding values; `032d` Q4 already
derived the flows pair *from achieved AAL*, so unification is an alignment, not a re-decision of
Q4's semantics. Since **zero production RPs exist**, now is the only cheap moment to pick one
pair (option set for `034b` §8: **`urn:asmita:aal1|aal2`** (two of three paths already publish
it; smallest diff = flows only) vs `urn:asmita:acr:aal1|aal2` (URI literally named `acr`) vs
keeping `acr:pwd|mfa` (would force webauthn-aal1 to a method-shaped lie)).

### F6 — Local state survey (facts the design builds on)

1. **No `authn.login.*` action exists** — and **password failure writes no audit row at all**:
   `flows/signin.go` has zero `recordAudit` calls (grep 2026-11-21); wrong-password re-renders,
   rate-limit 429s silently; `DenyAuthRequest` audits only the consent-deny path
   (`consent.go:91`, `authn.consent.denied`). ASVS V16.3.1 is unmet until `034b` lands. Success,
   by contrast, funnels through **one point** — `SetAuthRequestAuthorized` (session + audit in
   one tx; called by flows, WebAuthn `flows.go:420`, SAML `handlers.go:379`, loginstub) — so a
   single success-hook covers every method (with a method discriminator; note reauth/step-up also
   pass through it and must be distinguishable).
2. **Existing audit vocabulary** (families, exact enumeration = `034b` deliverable):
   `authn.session.*`, `authn.token.*`, `authn.grant.revoked`, `authn.logout.*`, `authn.consent.
   denied`, `authn.client.auth_failed`, `authn.mfa.*` (8), `authn.webauthn.*` (5),
   `authn.saml.*` (6), `authn.recovery.*` (6), `authn.account.*` (3), `authn.credentials.*`/passkey
   label actions (S4c). Caveat: a naive grep for `"authn.*"` **conflates tenant-config policy
   keys** (`authn.login.require_verified_identifier`, `authn.session.*_ttl`, `authn.session.location
   .enabled` …) with audit actions — the design must enumerate from `RecordAudit` call sites, not
   from string literals.
3. **`audit.audit_log` posture**: owner = `modules/audit` (schema `audit`; D001/D006).
   `relrowsecurity = f` (**RLS off**), **no index beyond PK** (no tenant/corr — the `025` S2
   filter would seq-scan), grants = `tenant_app` **INSERT-only** (documented stand-in:
   `modules/audit/README.md` — "no RLS of its own yet (rule 8 stand-in via env config;
   `tenant_app` gets INSERT-only on `audit_log`, **012 §8 Q17**)"). So C9 is a **known,
   deliberately deferred** gap with a named decision — not a fresh discovery; the *read* path
   (SELECT for M5.1's viewer) does not exist yet, which is when RLS + index become load-bearing.
   Owner of the fix = `modules/audit` (rule: one owner per store) — `034b` must either claim it or
   record the exact discharge (who + when) rather than silently inherit it.
4. **Email delivery (C10/C11)**: the seam **already exists** — S4b shipped
   `modules/authn/internal/notify` (`Notifier`: log default printing only a 12-hex
   `recipient_fp`, opportunistic-STARTTLS `net/smtp` sink, no new Go dep) and S4b's I4 proves the
   round-trip live with Mailpit. The UX docs' "delivery → M2.7" refs are therefore **stale**;
   what *may* remain for M2.7 is only the invite-email *template/flow*, which `024a` itself
   assigns to the M5.1 onboarding picker. Discharge with evidence + a note in the same change.
5. **Correlation**: `016` §7.11 asserts CorrID from `X-Request-ID` context and OpID from the OTel
   span id. The audit `Entry` carries `corr_id`/`op_id` (`modules/audit/contract/entry.go`);
   whether every authn site populates both from context (vs `""`) is a **to-verify** item for the
   design's test plan (the Done-when's "events audited in-tx" implies the envelope must be
   complete).
6. **Event payload = audit payload discipline**: `016` §7.11 / `023` §5.5 already mandate
   metadata-only rows; what's missing is the **test** (C15) and the event-side equivalent.

---

## 4. Analysis — implications per sub-design

**For `034a` (outbox + `authn.v1.*` contract):**

- The *mechanics* are frozen by `013`/F2 — the design's real content is the **subject set** and
  the **emission sites**. Two constraints surface: (i) **minimum set** must cover what downstream
  tasks already expect to consume — session/token/grant/login lifecycle (C1–C4), MFA events
  (C12), and the logout-fact for C7; (ii) Keycloak's lesson (F1) says pair success/failure events
  — but *failure* events with no state change may be audit-only (no tx mutation ⇒ no outbox row),
  which is an honest tension the design must resolve explicitly: **outbox rows ride an existing
  mutation tx** (STRUCTURE rule 3), so an event whose occurrence has no write (e.g. rate-limit
  hit) can only emit via a dedicated tiny write or must stay audit-only.
- C7's rework shape is seeded by F4: durable *intent* row + per-attempt fresh `logout_token`,
  parallel fan-out, bounded attempts, audit trio retained.
- Wiring mirrors `013` §3.6: relay takes `libs/spi.Publisher` (default = audit's inbox via
  `cmd/asmita`) — no cross-schema writes, no NATS.

**For `034b` (login taxonomy + PII boundary + ACR):**

- F3 gives the four-layer boundary + canary proof; ASVS 5.0 V16.3.1/V16.2.5 are the acceptance
  yardsticks to cite in the verify record.
- F6.1 gives the login-family funnel: success = one hook at `SetAuthRequestAuthorized` (with
  reauth/step-up discriminator); **failure hooks must be added** where they don't exist (wrong
  password, unknown user, rate-limit, MFA failure, WebAuthn/SAML failures — SAML/WebAuthn
  already have their own failed actions to reconcile, Keycloak-style pairing).
- `025` §4b's writer rule (C8) binds every new action name (last-segment ⇒ S1 outcome, or
  `payload.outcome` explicit) — this is also the contract `025`'s label map will render.
- F5 gives the ACR option set; F6.3 gives the `audit_log` hardening ownership question (claim vs
  discharge with a named owner + date — recommend claiming the **index** (cheap, rule 4) and
  making **RLS** an explicit decision because INSERT-only grants are the standing `012 §8 Q17`
  answer and SELECT-side RLS only matters when the reader ships (M5.1)).
- C10/C14 are discharged with evidence (already built), not re-built — protects against scope
  creep in the other direction.

---

## 5. Recommendations (option seeds for the design docs — decisions stay with the user)

| # | Question (→ design) | Options | Lean (tier) |
| --- | --- | --- | --- |
| R1 | Subject prefix for authN events (`034a`) | (a) `authn.v1.*` (as reserved in `016` Q7) · (b) `iam.v1.session.*` etc. under the directory-style prefix | **(a)** — it is the literal reservation of record; `iam.v1.*` already means *directory* facts (F2) |
| R2 | Failure events on the outbox (`034a`) | (a) only events that ride a real mutation tx; failure-without-state-change stays **audit-only** · (b) give every failure a tiny write so it can emit | **(a)** — STRUCTURE rule 3 means an event *is* a fact of a write; (b) invents writes to justify events (ASVS logging is satisfied by the audit row) |
| R3 | Back-channel logout onto the outbox (`034a`, C7) | (a) outbox durable *intent* + retry worker that **mints a fresh logout_token per attempt** (parallel fan-out kept) · (b) keep inline retries; outbox only publishes `session ended` | **(a)** — matches `023c` §8 #2's wording ("reuses them via the outbox") + spec §2.5/§4.1 (F4); (b) is the fallback if (a) balloons |
| R4 | Login success hook (`034b`) | (a) one `authn.login.succeeded` at `SetAuthRequestAuthorized` with `method` discriminator (reauth/step-up tagged) · (b) rely on `authn.session.created` alone | **(a)** — ASVS V16.3.1 wants *authentication operations* logged as such; `session.created` also fires for non-login session mutations (F6.1) |
| R5 | Login failure family (`034b`) | (a) `authn.login.failed{reason∈allowlist}` at every failure site (password, unknown-user, rate-limit, MFA, WebAuthn, SAML) + keep method-specific `authn.<m>.*_failed` · (b) unify everything into `authn.login.failed`, drop method twins | **(a)** — Keycloak's pairing (F1) + existing shipped method actions; (b) renames shipped, tested vocabularies for no gain |
| R6 | ACR unification (`034b`, C6) | (a) one pair `urn:asmita:aal1\|aal2` (flows renames) · (b) `urn:asmita:acr:aal1\|acr:aal2` (all three paths rename) · (c) keep `acr:pwd\|mfa`, rename webauthn+SAML | **(a)** — two of three paths already publish it; class semantics; `amr` already carries method (F5) |
| R7 | `audit_log` hardening (`034b`, C9) | (a) claim: add tenant/corr **index** now + defer **RLS** with a named discharge (reader ships at M5.1) · (b) claim both now · (c) pure discharge note to `modules/audit` | **(a)** — index is cheap + rule 4 hygiene; RLS on the SELECT side has no reader yet (F6.3); (c) risks nobody doing it before M5.1's filter queries |
| R8 | Log-scrub implementation (`034b`, C5) | (a) stdlib-only: `LogValuer` on secret-holding types + `ReplaceAttr` deny-suffix guard + canary integration test · (b) regex `RedactingHandler` over all strings · (c) discipline only (no mechanism) | **(a)** — official stdlib shape + canary proof (F3); (b) per-record regex cost + false confidence; (c) fails Done-when's *proof* |
| R9 | Invite email (C11) | (a) record: seam exists (S4b `notify`); invite *flow* stays M5.1 · (b) ship an invite template now | **(a)** — `024a` assigns the flow to the M5.1 picker; shipping a template with no caller violates minimal-diff (F6.4) |

---

## 6. Gaps, conflicts, confidence

- **No official OIDF ACR registry value** was consulted beyond the EAP profile mention — if the
  user wants OIDF-registered ACR values, that is an open question for `034b` §8 (low
  likelihood of need at v1).
- **NIST SP 800-63-4** details come from T1/T2 summaries (final publication 2025); the design
  cites it only for the AAL1/2/3 class framing, not for control text.
- **Back-channel practice article URLs**: the retry-ladder article's URL was not captured in the
  search result; the ladder is corroborated by the spec's own expiry math (T1) and is therefore
  only illustrative, not load-bearing.
- **Conflict surfaced**: `025` S2's "owning task" (C9) vs `modules/audit` ownership vs the
  standing `012 §8 Q17` decision — resolved in F6.3/ R7 as an explicit user question rather than
  a silent claim.
- **Not surveyed** (deliberately): Auth0/Okta proprietary event taxonomies (T2 vendor-only, adds
  no constraint Asmita's own `025` convention doesn't already fix).
- **Confidence**: F1/F2/F5 ≈ high (local pinned code + RFCs); F3 ≈ high (ASVS 5.0 + Go official);
  F4 ≈ high for the spec, medium for practice details; F6 ≈ high (live greps + psql same day).

---

## Appendix — sources (all accessed **2026-11-21**)

**T1 — specifications / standards / official code**

- OpenID Connect Back-Channel Logout 1.0 incorporating errata set 1 (final, 2023-12-15) —
  <https://openid.net/specs/openid-connect-backchannel-1_0.html>
- RFC 7519 JSON Web Token, §4.1.3 (`acr`) — <https://www.rfc-editor.org/rfc/rfc7519.html#section-4.1.3>
- RFC 8176 Authentication Method References (`amr`) — <https://www.rfc-editor.org/rfc/rfc8176.html>
- NIST SP 800-63-4 (digital identity guidelines; AAL1/2/3) — cited via T2 mappings below
- OWASP Application Security Verification Standard 5.0 — V16 Security Logging and Error Handling
  (V16.2.5, V16.3.1, V16.3.2, V16.4.2) — <https://owasp.org/www-project-application-security-verification-standard/>
- OWASP ASVS 4.0 §V7 (V7.1.1, V7.2.1 — legacy numbering, same rules) —
  <https://github.com/OWASP/ASVS/blob/master/4.0/en/0x15-V7-Error-Logging.md>
- Go `log/slog` official documentation (`LogValuer` secret example, `ReplaceAttr`) —
  <https://pkg.go.dev/log/slog>
- Local pinned clones (primary code): `.refs/keycloak/.../events/{EventType,EventBuilder,Details}.java`
  (`3c61…`), `.refs/zitadel/internal/eventstore` (`8a54…`), `.refs/kratos/x/events` + `x/watcherx`
  (`b863…`) — pins per `docs/references/upstream-codebases.md`.

**T2 — vendor-official documentation / primary sources**

- OWASP Logging Cheat Sheet (exclusion list, sanitization, correlation) —
  <https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html>
- login.gov OpenID Connect docs — `acr_values` → AAL service levels
  (`urn:acr.login.gov:auth-only` …) — <https://developers.login.gov/oidc/authorization/>
- In-repo primary sources: `docs/research/2026-10-09-technical-directory-events-outbox.md`,
  `docs/designs/M1-identity-directory/013-events-outbox.md`, `modules/audit/README.md`,
  `docs/references/upstream-codebases.md`.

**T3 — practitioner articles / libraries (signal only)**

- ASVS 5.0 V16.2.5 remediation guide (classification table + canary test recipe) —
  <https://safeguard.sh/resources/blog/asvs-5-v16-2-5-protect-sensitive-data-in-logs>
- ASVS 7.1.1 remediation guide (omit/mask/encrypt hierarchy) —
  <https://docs.hounddog.ai/owasp/asvs/7-1-1/>
- Structured logging redaction patterns (`ReplaceAttr` + JSON contract test) —
  <https://fluxtail.io/blog/golang-structured-logging>
- Type-owned redaction with `slog.LogValuer` — <https://nalar.dev/control-structured-log-output-with-slog-logvaluer/>
- `masq` / slog redaction practice — <https://dev.to/mizutani/redacting-sensitive-data-in-gos-slog-a-practical-guide-with-masq>
- `RedactingHandler` regex patterns (Bearer/URL/key=value) —
  <https://github.com/gridctl/gridctl/blob/main/pkg/logging/redact.go>
- Back-channel logout practice: retry under token expiry (Authlib), no-retry 5 s timeout
  (better-auth, citing §2.5) — search results 2026-11-21 (article URLs partially uncaptured;
  corroborated by T1 spec math).
