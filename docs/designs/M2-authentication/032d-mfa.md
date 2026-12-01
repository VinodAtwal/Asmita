# 032d — MFA challenge & enrolment (M2.4 / M2.5 slice **S3**)

> **Part:** 3 — AuthN engines (M2) · **Tasks:** M2.4 `[~]` (primary), M2.5's A4/A9/A10 surface
> **Slice:** **S3** of umbrella [`032`](032-authn-flows-rework.md) — *after* `032a` (S1a, `[x]`),
> `032b` (S1b, `[x]`) and `032c` (S2, `[x]`); *before* `032e` (S4).
> **Status**: `APPROVED` — by the user in chat 2026-10-31 (§8 Q1–Q4 all answered at/near the
> recommended options; Q2 = build-the-gap via sibling design, Q3 = 8 keys). Build authorised.
> **Owner module:** `modules/authn` (page templates + data types in `libs/ui` per `020` §0c)
> **Research cited:** [`2026-10-22-technical-authn-credential-mfa-seams.md`](../../research/2026-10-22-technical-authn-credential-mfa-seams.md)
> **R2.1–R2.5** (policy keys, sealing, hashing, step machine, interposition) + **R4.1–R4.3**
> (corrected DDL, down strategy, policy decode) · umbrella `032` §3 shared decisions **D-S1–D-S6** ·
> `021a` **§A4** · `021b` **§A9a/§A9b/§A10** · `019` §5.1 (routes) · `016` **§7.6a** (acr honesty) ·
> `032c` **D5/D9/D29/D32** (PRG, limiter, generic copy, deny-closed) · `spec.md` §5.1 **A4/A9/A10**
> **HTML companion**: `032d-mfa.html` (same directory, same base name; the Markdown file is the
> source of truth)

---

## 0. Why we're building this (preamble — required)

### 0.1 Problem statement

MFA does not exist in Asmita as a behaviour, and the package that would provide it cannot work.
Five defects, all verified in the tree:

1. **A tenant cannot turn MFA on.** No `mfa.*` policy key exists in the `libs/tenantconfig`
   registry — only `mfa.passkey.uv` (registered by `webauthn.RegisterConfig`,
   `modules/authn/internal/webauthn/policy.go:71`). `mfa.FromEffective`
   (`modules/authn/internal/mfa/policy.go:21-25`) hardcodes `return Policy{Required: false}`.
   `MILESTONES.md`'s M2.4 row: *"…**no `mfa.*` policy key exists** in the tenant-config registry"*.
2. **No flow renders an MFA challenge.** The sign-in machine (`032c`) goes
   password → `NextStep:"consent"` (`modules/authn/internal/flows/signin.go:219-222`) — there is
   no `mfa` step transition, no `/mfa` route in the flows switch
   (`modules/authn/internal/flows/handler.go:63-79`), and `/mfa` is absent from `isFlowsPath`
   (`modules/authn/internal/mount/mount.go:108`). A9/A10 fall into the default branch →
   `handleLogin`.
3. **`internal/mfa` is dead and internally broken.** Zero importers; `Enforcer`/`PolicyReader`
   (`policy.go:27-41`) are never constructed; `postgres.go` runs every statement on the **bare
   pool** (`s.pool.Begin`) — under `FORCE ROW LEVEL SECURITY` the `app.tenant_id` GUC is never
   `SET LOCAL`, so every query would silently return **0 rows** (the exact defect class the grill
   P1 probe caught in `032a`); backup codes are hashed **SHA-256 hex** (`backupcodes.go:20-32`) —
   a fast, unsalted-in-PHC hash for a password-equivalent secret, inconsistent with the
   directory's argon2id PHC policy (D011 / `libs/spi`).
4. **Migration `000004` is structurally defective** (`MILESTONES.md` M2.4 reopen note): the only
   authn migration with **no `IF NOT EXISTS`** (rule 11); `tenant_id uuid` where every other authn
   table uses `text NOT NULL CHECK (tenant_id <> '')` (rule 8); **no `region`**, **no RLS** (not
   even `ENABLE`), **no grants** to `tenant_app`/`system_batch` (rule 8). Its own store could
   not run against it under the app role.
5. **`acr` is never computed.** `consent.go:140` carries `acr := "" // …032d computes it from
   policy`, and `opstorage/signin.go:25-27` defers ACR to this slice (`032c` §9 F9): the engine
   default for password-only is fine today, but a2-factor login must publish an achieved ACR.

### 0.2 Value

This slice closes **M2.4's *Done when*** — *"policy enforced; TOTP verify + backup codes"* — and
makes the second factor real end-to-end: a tenant flips `mfa.required`, a password login
interposes the A4 challenge (or blocks on A9→A10 enrolment when nothing is enrolled), TOTP and
backup codes verify under rate limiting, and every state change is audited in-tx. It feeds the
**Part 3 proof gate** — *"OIDC login round-trip with passkey + MFA by tenant policy"* — and it
renders the approved `021a` A4 and `021b` A9a/A9b/A10 wireframes. It also retires a dead package,
a defective migration and a fail-open policy decoder instead of layering more code on them.

### 0.3 Criticality & priority

- **Task:** `MILESTONES.md` **M2.4** `[~]` · *Depends* **M2.1** (`[x]`) → *Done when* **"policy
  enforced; TOTP verify + backup codes"**. Slice plan (user decision 2026-10-22): S1a `[x]`,
  S1b `[x]`, S2 `[x]` → **S3 (this doc)** → S4 (`032e`).
- **Blast radius if absent:** MFA remains advertised-but-unenforceable — a security control gap
  in an enterprise IAM platform, and the reopen audit's exact finding.
- **Blast radius if wrong:** (a) *fail-open* — policy `required` yet the challenge skipped ⇒
  silent security regression; (b) *fail-closed misconfig* — users locked out. The design is
  deny-closed on (a) and surfaces (b) as a terminal, auditable error (D7, D10).
- **Priority vs siblings:** S3 blocks only S4's registration wiring of the same routes; M2.7
  (authN audit events) and M2.8 (rotation) sit after it and consume the factor it creates. It is
  the next task in the user-decided order (finish M2.4 + M2.5 → M2.7 → M2.8).

**Priority & scope check** (AGENTS.md): *class* = **product/domain capability** (M2.4's proof
gate names it) → **now**. B6/B7, remember-device and events are the infra/adjacent calls — each
classified and deferred with a destination in §1/§8 (user's call where it changes a milestone
line).

---

## 1. Scope

### In (S3)

| # | Item |
|---|---|
| I1 | **Corrected `000004_mfa.up.sql`** rewritten in place (R4.1 verbatim: text `tenant_id` + `region`, `IF NOT EXISTS`, partial indexes, FORCE-RLS DO-block, grants) + `000004.down` kept with an R4.2 comment |
| I2 | **New migration `000010_authn_mfa`** — corrective drop-then-create of both MFA tables (converges already-applied DBs: dev is at `000009`) **and** the step-CHECK extension adding `enrol_totp`, `enrol_codes` |
| I3 | **8 `mfa.*` policy keys** registered via `mfa.RegisterConfig` chained into `authn.RegisterConfig` (`authn.go:48-53`); **real `mfa.FromEffective`** over `Effective.Policy(k)` |
| I4 | **Keystore exported `Seal`/`Open`** (AES-GCM, master key) — TOTP secrets sealed at rest (R2.2); `DecryptPrivate` becomes a thin delegate |
| I5 | **Backup codes → argon2 PHC** via `spi.DefaultHasher()` (R2.3), single-use `used_at IS NULL`, display format `4821-7739` (021b A10, 10 codes) |
| I6 | **`flows.Deps.MFA` seam** — narrow 6-method interface (primitives only) implemented by `*mfa.Service`; **nil ⇒ deny-closed** (terminal 500) *when policy requires*; policy read via pure `mfa.FromEffective` in flows |
| I7 | **A4 challenge** — `verifyStep` interposition (`mfa` step), `GET/POST /t/{tenant}/mfa`, TOTP + backup-code mode, own rate limiter (10/5 min per tenant‖subject), first-failure category hint → generic |
| I8 | **A9/A10 enrolment interposition** — `enrol_totp`/`enrol_codes` steps on the login machine: `GET/POST /register/mfa` (QR + manual key + live-code verify), `GET/POST /register/backup-codes` (display-once grid, acknowledge gates Done) |
| I9 | **ACR in `finalize`** — `urn:asmita:acr:pwd` / `urn:asmita:acr:mfa` computed from achieved AAL (never from requested `acr_values`, `016` §7.6a) |
| I10 | **libs/ui**: `MFAChallengePage`, `EnrolTOTPPage`, `BackupCodesPage` data types + `templates/pages/{mfa-challenge,enrol-totp,backup-codes}.html` over existing partials (`a-otp`, `a-qr`, `a-secret`, `a-code`, `a-checkbox`) |
| I11 | **In-tx audit** `authn.mfa.{verified,enrolled,backup_codes_issued}` (auditcontract, `ids.New()` UUIDv7, metadata-only payloads) |
| I12 | **QR data-URI PNG** — new small dep `github.com/skip2/go-qrcode` (§2 O8, STRUCTURE §5 entry same change) |

### Out (with destination)

| Item | Why out | Destination |
|---|---|---|
| **B6/B7** account-centre factor management (`022b`) | no session resolver exists in production posture — `authn.go:214` wires `flows.DenyAllSessions{}`; `handleAccount` (`handler.go:175`) 501s; **no `http.SetCookie` anywhere in `modules/authn`**. Building them now *inside 032d* = unreachable dead surface (the S2 reopen sin) | **sibling design + slice** (session bootstrap → B6/B7) — §8 **Q2** (user decision: build the gap, not defer; S3 line unchanged) |
| Registration-machine wiring of A9/A10 | S4 owns A6–A10 sequencing; S3 delivers the same routes driven by the *login* machine | `032e` |
| `mfa.remember_seconds` (registry row only) + remember-device enforcement | enforcement needs session-cookie/device state that doesn't exist yet; the **key + validator ship now** (§8 Q3 user decision) so the future slice only adds the `Policy` field + enforcement | enforcement → sibling session-bootstrap slice (D11) |
| A13 step-up set; SAML/passkey MFA interposition | passkey already proves AAL2; SAML interposition + step-up are separate decisions | `032e`; M2.7 |
| Outbox events for MFA | M2.7 owns the authN event taxonomy; M2.4's Done-when names audit-level proof only | M2.7 — **landed, `034a` E9** (`authn.v1.mfa.{enrolled,verified,removed}`) |
| ACR vocabulary on webauthn/SAML direct-authorize paths | those handlers call `SetAuthRequestAuthorized` directly, bypassing `finalize` | M2.7 (unification) |

**Contract impact:** events **none** · openapi **none** · db: `authn.totp_secrets`,
`authn.backup_codes` (shape corrected), `authn.auth_requests` (step CHECK extended).
**Extension surface:** the tenant-config policy keys (any org tunes MFA per tenant without
forking); `flows.Deps.MFA` is an interface with one implementation (no registry — sealed with
reason: a second MFA *mechanism* (WebAuthn-2nd-factor, email OTP) would arrive as new `mode`
values + a registry — **not built now** (rule 10: one consumer today); `spi.PasswordHasher` for
backup-code hashing ships argon2id with `LookupHasher` demux already in place.

**Inherited constraints (must not be re-litigated):** STRUCTURE rules 8/11 (text tenant_id,
RLS, idempotent SQL); `032c` D5 (PRG everywhere), D9 (limiter answers 429 directly), D29 (one
generic user-facing copy), D32 (nil seam ⇒ terminal 500); `016` §7.6a (requested ≠ achieved ACR);
`021a` §A4 state table (empty ⇒ blocking redirect to A9); `021b` A9a (QR **and** manual key always
visible), A10 (display-once, checkbox gates Done); research R2.1–R2.5, R4.1–R4.3.

---

## 2. Options considered (alternatives with trade-offs — required)

### O1 — How to correct the `000004` migration (dev DB already recorded it at v4)

| | Option | Cost |
|---|---|---|
| A | Rewrite `000004` in place only; repair dev via full authn `down→up` replay | Replay from v9→0 wipes **all** authn dev data (clients, signing keys, sessions, SAML IdPs); the migrate CLI has **no `force`** (`cmd/asmita/internal/migrate/migrate.go`) to re-run just v4 |
| **B** | **Rewrite `000004` in place (R4.1 verbatim) AND add idempotent `000010` corrective (drop-then-create corrected shape + step CHECK)** | One extra file pair; on a fresh DB `000010` re-creates identical empty tables (harmless, idempotent) |
| C | Leave `000004` defective; corrective only | Rule 11/4/8 violation stays in the tree forever; the reopen note explicitly says *"incl. a corrected `000004`"* |

**Recommendation: B.** A fixes the tree for fresh installs, the replay test and rule 11 (research
R4.1: *"same version number, rewritten before M2.4 ships"*); B's `000010` converges the dev DB on
the next `make test-integration` (the target runs `migrate … up` first — `Makefile:47-49`) with zero
manual steps and no data loss. A's replay is destructive; C contradicts the task text.

### O2 — Policy `required` + nothing enrolled at login: interpose or block?

| | Option | Cost |
|---|---|---|
| **A** | **Interpose A9→A10 before consent** (research R2.5; Keycloak required-action pattern: `021a` A4 "empty ⇒ *blocking redirect to A9 enrolment*, never an empty form") | Enrolment routes run inside a login session (S3 builds them login-first; S4 reuses for registration) |
| B | Block with a terminal error ("contact your admin to enrol") | User cannot self-serve enrolment; needs out-of-band admin setup — worse UX, still needs A9/A10 built for S4 |

**Recommendation: A** — §8 **Q1** (user confirms; product behaviour).

### O3 — How to represent the two enrolment states in the machine

| | Option | Cost |
|---|---|---|
| **A** | **New step values `enrol_totp`, `enrol_codes`** — extend `auth_requests_step_check` (drop-then-create, `000009` pattern) | One CHECK migration (in `000010`); `redirectToStep` learns two targets |
| B | Reuse step `mfa` + a phase column / `method` sub-state | New column, branchy guards, `redirectToStep` must read phase — implicit state the machine was built to avoid (`032c` §4: one row = one step) |

**Recommendation: A** — explicit states, one idempotent constraint change, `step` stays the single
source of routing truth.

### O4 — Register `mfa.remember_seconds` now?

| | Option | Cost |
|---|---|---|
| **A** | **Register all 8 keys (R2.1)** | Key ships with **no consumer** until the sibling session-bootstrap slice (remember-device B6) — accepted by the user (§8 Q3) so the future slice only adds enforcement, never registry plumbing |
| B | Register 7 keys now; defer `mfa.remember_seconds` | Deviation from R2.1; the key lands with its enforcement slice |

**Recommendation (user decision: A — register now, 2026-10-31):** the dead-config cost (rule 10)
is accepted as a one-key registry row + validator; B6's enforcement comes with the sibling
session-bootstrap slice (§8 Q2), at which point the key already exists.

### O5 — Backup-code hashing

| | Option | Cost |
|---|---|---|
| **A** | **argon2 PHC via `spi.DefaultHasher()`** (R2.3; registered by `directory.RegisterHashersFromEnv` in `cmd/asmita/main.go`) | Verify iterates ≤ `count` (≤20) hashes — worst ~1–2 s, bounded by the MFA limiter (§7) |
| B | Keep SHA-256 hex (status quo) | Fast offline crack on DB leak; contradicts D011 KDF policy — rejected |
| C | HMAC with a server pepper | Second secret to manage; PHC keeps `LookupHasher` demux working — rejected |

**Recommendation: A.**

### O6 — Backup-code display format

| | Option | Cost |
|---|---|---|
| **A** | **8 digits, hyphen-grouped `4821-7739`** — exactly the approved `021b` A10 grid | 26.6 bits/code (mitigated: argon2 + single-use + 10/5-min limiter + password prerequisite) |
| B | Keep current 8-hex (`backupcodes.go`) | 32 bits but shows letters — deviates from the approved wireframe |
| C | 10/12 digits | More entropy; changes the approved grid without a UX decision |

**Recommendation: A** — wireframe fidelity; entropy risk recorded in §7.

### O7 — TOTP secret sealing

| | Option | Cost |
|---|---|---|
| **A** | **Master-key AES-GCM via new exported `keystore.Seal`/`Open`** (R2.2; reuses `seal`/`newGCM`/`DecryptPrivate` bodies) | +2 tiny exported wrappers |
| B | Dedicated MFA key (zitadel `CryptoMFA`) | Second env var + rotation path for a factor not in production — R2.2 rejects; recorded follow-up if key separation is ever required |
| C | Plaintext at rest | Rejected outright |

**Recommendation: A.**

### O8 — QR rendering for A9a

| | Option | Cost |
|---|---|---|
| **A** | **`github.com/skip2/go-qrcode`** → base64 **data-URI PNG** in the page (CSP already has `img-src 'self' data:` — `securityheaders.go:20`) | New dep — single-purpose, MIT, zero transitive deps; STRUCTURE §5 entry + justification same change |
| B | Manual-key-only (drop the QR block) | Deviates from approved `021b` A9a (QR is the primary affordance; `a-qr` partial exists) |
| C | Client-side JS QR | CSP/`trusted-types` weight, no JS build pipeline in `libs/ui` — rejected |

**Recommendation: A.**

### O9 — A4 failure counter

| | Option | Cost |
|---|---|---|
| **A** | **Reuse `auth_requests.attempts`** — `SetSignInProof` resets it to 0 when A2 writes the proof, so it starts fresh at the `mfa` step; first failure (0→1) gets the category hint, later ones generic (`021a` §A4 states) | None |
| B | New `mfa_attempts` column | Schema churn for a counter that is already per-step |

**Recommendation: A.**

### O10 — ACR vocabulary in `finalize`

| | Option | Cost |
|---|---|---|
| **A** | **`urn:asmita:acr:pwd` (AAL1) / `urn:asmita:acr:mfa` (AAL2)** — computed from achieved proof | New (small) vocabulary; flows-path only (webauthn/SAML keep their own values until M2.7) |
| B | Keep `""` | Breaks the explicit `032c` hand-off (`consent.go:140`) — an unfulfilled forward-reference the P6 probe would flag |
| C | Adopt `urn:mace:incommon:iap:*` levels | Overclaims assurance we don't certify — rejected |

**Recommendation: A** — §8 **Q4** (standards-facing naming ⇒ user confirms).

### O11 — B6/B7 in S3 or S4?

| | Option | Cost |
|---|---|---|
| A | Defer to S4 — S3 ships the *service operations* B6/B7 need behind the same `mfa.Service`, pages wire when a session resolver + cookie exist | S3 milestone line loses B6/B7 |
| B | Build B6/B7 now behind `DenyAllSessions` | Dead routes in production posture — repeats the exact defect the reopen audit condemned |
| **C** | **Build the enablers (session cookie + real resolver + account surface) in a sibling slice, then B6/B7 on top** — keeps 032d MFA-only (cookie-less CSRF posture intact) while the S3 line keeps its B6/B7 commitment | One extra design doc (session bootstrap) + slice; B6/B7 land slightly later than S3 proper |

**Recommendation (amended by §8 Q2 user decision): C** — the user rejected deferral; the gap gets
built as a **sibling design + slice**. M2.4's *Done when* ("policy enforced; TOTP verify + backup
codes") is still met by 032d alone.

### O12 — A10 refresh semantics (display-once vs re-render)

| | Option | Cost |
|---|---|---|
| **A** | **Generate on an explicit POST; GET is a pure read** — first visit (no codes) renders a Generate button, refresh (hashes exist) renders a placeholder with [Regenerate] (POST → new set) + [Done] (POST ack) — display-once holds across refresh, saved codes never silently invalidated | One extra page state + one extra POST action + **one extra click vs the wireframe** (critic M4: the draft's "generate on first GET" violated the no-mutating-GET doctrine and carried the dead-code TOCTOU) |
| B | Regenerate on every GET | Simplest, but a refresh silently kills the set the user just saved — support ticket bait |
| C | Plaintext in an encrypted cookie | Secret in browser storage — rejected |

**Recommendation: A** (wireframe A10: *"you won't see them again"* is a security property, not
copy; the M4 amendment keeps the property while honoring `signin.go:63`).

### O13 — Where the MFA logic lives

| | Option | Cost |
|---|---|---|
| **A** | **`flows.Deps.MFA` narrow interface (6 methods, primitive params) implemented by `*mfa.Service`; policy read in flows via pure `mfa.FromEffective(eff)`** — the exact `032c` seam pattern (`CredentialVerifier`, `SignInStore`) | Service takes pool (audit-only tx for the stateless TOTP verify) |
| B | flows imports `*mfa.Service` concrete | Unit tests need store + keystore + hasher — untestable seam, breaks `032c` pattern |
| C | Fat interface exposing `mfa.Policy` | Couples the render layer to the impl package — rejected |

**Recommendation: A.**

---

## 3. Decisions (the contract — implementation must match)

- **D1 (O1=B):** rewrite `000004_mfa.up.sql` in place with R4.1's DDL; keep `000004.down.sql`
  (already `DROP … IF EXISTS` per R4.2) + file comment; add **`000010_authn_mfa`** (corrective
  drop-then-create + step-CHECK extension). Dev DB converges on the next `migrate up`.
- **D2 (O2=A, §8 Q1):** policy `required` + no verified secret at A2 success ⇒ `NextStep`
  `"enrol_totp"` (interpose A9→A10 before consent).
- **D3 (O3=A):** step values `enrol_totp`, `enrol_codes` added to
  `auth_requests_step_check` by `000010`; down maps any such rows → `consent` (subject/amr already
  proven) then restores the 5-value CHECK.
- **D4 (O4=A, §8 Q3 user decision — *amended from* O4=B):** register **8** keys — `mfa.required`,
  `mfa.totp.enabled`, `mfa.totp.issuer`, `mfa.totp.digits`, `mfa.totp.period`, `mfa.totp.window`,
  `mfa.backup_codes.count`, `mfa.remember_seconds` — defaults `off / true / "" / 6 / 30 / 1 / 10 /
  28800` (8 h, R2.1). `mfa.remember_seconds` has **no consumer in 032d** (accepted, one-key
  registry row + validator); its enforcement lands with the sibling session-bootstrap slice (D11).
- **D5 (O5=A):** backup codes hashed with `spi.DefaultHasher()` PHC strings; verification demuxes
  via the PHC prefix (the hasher registry already supports it). `Require` at construction:
  `hasher, err := spi.DefaultHasher()` — error ⇒ authn fails to start (deny-closed).
- **D6 (O6=A):** generate `count` codes as 8 digits (4 random bytes → `uint32 % 100_000_000`, bias
  negligible at 2³²/10⁸ ≈ 42.9 — document in code comment), stored hashed, displayed
  `dddd-dddd`; input normalised (strip `-`/whitespace) before verify.
- **D7 (O7=A):** `keystore.Seal`/`keystore.Open` exported; TOTP secret sealed with
  `keystore.MasterKey(cfg.SigningKeyMaster)`; `DecryptPrivate` delegates to `Open`.
- **D8 (O8=A):** `github.com/skip2/go-qrcode` renders the otpauth URI to PNG →
  `data:image/png;base64,…` passed to the page; STRUCTURE §5 entry same change.
- **D9 (O9=A):** A4 failures increment `auth_requests.attempts` via `SignInStep` patch; hint =
  `attempts == 1` (category copy) else generic (`032c` D29).
- **D10 (O10=A, §8 Q4):** `finalize` sets `acr` from achieved AAL — constants
  `acrPassword = "urn:asmita:acr:pwd"`, `acrMFA = "urn:asmita:acr:mfa"`; requested `acr_values`
  are **never** echoed (`016` §7.6a).
- **D11 (O11=C, §8 Q2 user decision — *amended from* O11=A):** B6/B7 are **not deferred** — a
  **sibling design + slice** (next free number, e.g. `033-session-bootstrap.md`) builds the
  enablers (browser session cookie, the real `SessionResolver` replacing `DenyAllSessions`, the
  `handleAccount` surface) and then B6/B7 on top; the S3 milestone line is unchanged. 032d itself
  stays MFA-only; its `mfa.Service` is built so the sibling slice adds `Delete*` ops + remember
  enforcement without touching the challenge paths (§5.5).
  **Delivered (2026-11-09 by `033`):** `033` added `DeleteTOTP` (B6 Remove), `GetTOTPStatus`,
  `BackupCodesSaved`/`AckBackupCodes` (B7), the `RememberSeconds` decode + issue/skip enforcement,
  and `flows.Deps.Insecure` — all additive to `internal/mfa`, no challenge path changed. B6/B7
  therefore ship **inside** `033` §5.6/§5.8/§5.9, not in `032e`.
- **D12 (O12=A, amended by critic M4):** A10 = generate on **explicit POST** (`action=generate`) +
  placeholder-on-refresh + explicit Regenerate — the GET is a pure read (`HasBackupCodes`), which
  preserves the package's no-mutating-GET doctrine (`signin.go:63`) and removes the dead-code
  TOCTOU (a converging insert cannot restore plaintext in the losing response). Plaintext
  display-once (POST→200 sanctioned, F5 carve-out); acknowledge gates Done. Residual
  double-submit race → §7 R9; the one-click deviation from `021b` A10 is annotated in §13.
- **D13 (O13=A):** `flows.Deps.MFA` interface (§5.7); nil seam ⇒ **terminal 500** the moment the
  policy requires a factor — never a skipped challenge; policy `off` never consults the seam.
- **D14 (critic M1):** **config-absence is deny-closed.** Any `tenantconfig.EffectiveFromContext`
  `ok=false` in the MFA paths (`verifyStep`, `Service.*`) ⇒ log + terminal 500 (or non-sentinel
  error for the service), never a zero-value `FromEffective` "MFA off" decode — the confres
  contract is deny-by-absence (`confres/resolver.go:58-60`) while MFA's shipped default is the
  insecure direction. Unit tests seed the ctx with `tenantconfig.WithEffective`.

**Errata policy (grill P3):** every authn-layer failure the user can trigger on A4/A9b converges
to **one** sentinel `mfa.ErrFactorRejected` (wrong code, window miss, no secret, codes
exhausted/used) → flows renders one generic copy + increments attempts. Infra failures
(store/keystore/hasher) are non-sentinel → log + terminal 500 (`032c` D32). No code, hash or
secret appears in any error string or audit payload.

---

## 4. Data model & migrations (verbatim, idempotent)

### 4.1 `modules/authn/migrations/000004_mfa.up.sql` — rewritten in place (research R4.1)

```sql
-- M2.4: TOTP MFA and backup codes (corrected 032d D1: text tenant_id + region
-- + FORCE RLS + grants + idempotent — replaces the uuid/no-RLS original; see
-- research 2026-10-22 R4.1. Already-applied DBs converge via 000010.)
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;   -- drop-then-create (rule 11: objects w/o CREATE OR REPLACE)

CREATE TABLE IF NOT EXISTS authn.totp_secrets (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  user_id       text NOT NULL CHECK (user_id <> ''),   -- directory subject (opaque); no cross-schema FK (rule 2 / ADR 002)
  secret_encrypted text NOT NULL,                      -- keystore AES-GCM seal (032d D7); plaintext never stored
  verified_at   timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE IF NOT EXISTS authn.backup_codes (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id text NOT NULL CHECK (tenant_id <> ''),
  region    text NOT NULL,
  user_id   text NOT NULL CHECK (user_id <> ''),
  code_hash text NOT NULL,                             -- argon2 PHC (032d D5)
  used_at   timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- invariants / lookups (all idempotent)
CREATE UNIQUE INDEX IF NOT EXISTS ux_totp_secrets_verified
  ON authn.totp_secrets (tenant_id, user_id) WHERE verified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_backup_codes_active
  ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;

-- RLS (matches 000003's DO-block style)
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['totp_secrets','backup_codes'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO system_batch;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO system_batch;
```

### 4.2 `modules/authn/migrations/000004_mfa.down.sql` — unchanged content + comment

```sql
-- 032d R4.2: drop both tables with IF EXISTS; NEVER restore the old uuid shape
-- (it was never valid and never shipped to a consumer).
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;
```

### 4.3 `modules/authn/migrations/000010_authn_mfa.up.sql` — new

```sql
-- 032d D1/D3: (a) converge every already-applied DB on the corrected MFA shape
-- (dev recorded 000004 before the rewrite; drop-then-create is idempotent and
-- both tables are pre-production); (b) add the enrolment-interposition steps.
DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;

CREATE TABLE IF NOT EXISTS authn.totp_secrets (
  tenant_id     text NOT NULL CHECK (tenant_id <> ''),
  region        text NOT NULL,
  user_id       text NOT NULL CHECK (user_id <> ''),
  secret_encrypted text NOT NULL,
  verified_at   timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id)
);

CREATE TABLE IF NOT EXISTS authn.backup_codes (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id text NOT NULL CHECK (tenant_id <> ''),
  region    text NOT NULL,
  user_id   text NOT NULL CHECK (user_id <> ''),
  code_hash text NOT NULL,
  used_at   timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_totp_secrets_verified
  ON authn.totp_secrets (tenant_id, user_id) WHERE verified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_backup_codes_active
  ON authn.backup_codes (tenant_id, user_id) WHERE used_at IS NULL;

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['totp_secrets','backup_codes'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.totp_secrets  TO system_batch;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.backup_codes  TO system_batch;

-- enrolment steps for the A9/A10 interposition (032d D3; drop-then-add, the
-- 000009 pattern — constraints have no CREATE OR REPLACE)
ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_step_check
  CHECK (step IN ('identifier', 'credential', 'mfa', 'enrol_totp', 'enrol_codes', 'consent', 'done'));
```

### 4.4 `modules/authn/migrations/000010_authn_mfa.down.sql` — new

```sql
-- Rows mid-enrolment return to consent: the A2 proof (subject/amr/aal) was
-- written before interposition, so consent remains reachable; pre-032d code
-- renders it correctly. subject = '' rows (invariant violation) fall back to
-- the credential step.
UPDATE authn.auth_requests SET step = 'consent'
 WHERE step IN ('enrol_totp', 'enrol_codes') AND subject <> '';
UPDATE authn.auth_requests SET step = 'credential'
 WHERE step IN ('enrol_totp', 'enrol_codes');

ALTER TABLE authn.auth_requests DROP CONSTRAINT IF EXISTS auth_requests_step_check;
ALTER TABLE authn.auth_requests
  ADD CONSTRAINT auth_requests_step_check
  CHECK (step IN ('identifier', 'credential', 'mfa', 'consent', 'done'));

DROP TABLE IF EXISTS authn.backup_codes;
DROP TABLE IF EXISTS authn.totp_secrets;
```

**Convergence note:** `make test-integration` runs `migrate … up` per schema before tests
(`Makefile:47-49`), so the dev DB (at v9) picks up `000010` automatically — no manual repair, no
`force` command needed (the wrapper has none).

---

## 5. Implementation walkthrough (exact — the implementer does not improvise)

### 5.1 `modules/authn/internal/keystore/keystore.go` (modify)

```go
// Seal encrypts plain with the master key as a base64 nonce||ciphertext blob —
// the exported wrapper around seal for non-JWK secrets (032d D7: TOTP secrets).
func Seal(master MasterKey, plain []byte) (string, error) { return seal(master, plain) }

// Open unseals a base64 nonce||ciphertext blob with the master key (fail closed
// on any tampering). This is the generic opener; DecryptPrivate delegates here.
func Open(master MasterKey, sealedB64 string) ([]byte, error) { /* current DecryptPrivate body */ }

func DecryptPrivate(master MasterKey, sealedB64 string) ([]byte, error) { return Open(master, sealedB64) }
```

Behaviour-preserving; existing keystore tests keep passing (U-set: new round-trip + tamper test).

### 5.2 `modules/authn/internal/mfa/policy.go` (rewrite)

Delete `PolicyReader` + `Enforcer` (dead members, grill P4 — they have no caller and
`FromEffective` is the D4-A path). Keep the file to:

```go
// Keys declared exactly as webauthn/policy.go:26-36 declares its keys (same
// const block style + type — note the explicit tenantconfig.Key type, absent in
// the draft). Defaults are the registry Defaults (R2.1). Eight keys — the 8th
// (KeyRememberSeconds) is registry-row + validator only in 032d (§8 Q3 user
// decision): Policy does not carry it until the remember-device enforcement
// slice (sibling design, D11) — no dead field, no dead decode:
const (
	KeyRequired        tenantconfig.Key = "mfa.required"           // "off" | "required"        — default "off"
	KeyTOTPEnabled     tenantconfig.Key = "mfa.totp.enabled"       // bool                      — default true
	KeyTOTPIssuer      tenantconfig.Key = "mfa.totp.issuer"        // string; "" ⇒ branding     — default ""
	KeyTOTPDigits      tenantconfig.Key = "mfa.totp.digits"        // 6 | 7 | 8                 — default 6
	KeyTOTPPeriod      tenantconfig.Key = "mfa.totp.period"        // 15 | 30 | 60              — default 30
	KeyTOTPWindow      tenantconfig.Key = "mfa.totp.window"        // 1..10                     — default 1
	KeyBackupCodeCount tenantconfig.Key = "mfa.backup_codes.count" // 0..20                     — default 10
	KeyRememberSeconds tenantconfig.Key = "mfa.remember_seconds"   // 0..604800                 — default 28800
)

// Policy is the resolved per-tenant MFA posture (research R2.1). Every field has
// a shipped default, so the set is never empty.
type Policy struct {
	Required        bool
	TOTPEnabled     bool
	Issuer          string // "" ⇒ fall back to ui.branding.product_name, then "Asmita"
	Digits          int
	PeriodSeconds   int
	Window          int
	BackupCodeCount int
}

// FromEffective resolves the posture from Effective (D4-A). Missing/unreadable
// keys keep the shipped defaults — MFA ships OFF, TOTP ships enabled.
func FromEffective(eff tenantconfig.Effective) Policy {
	p := Policy{TOTPEnabled: true, Digits: 6, PeriodSeconds: 30, Window: 1, BackupCodeCount: 10}
	if v, ok := eff.Policy(KeyRequired); ok {
		if s, ok := v.(string); ok { p.Required = s == "required" }
	}
	if v, ok := eff.Policy(KeyTOTPEnabled); ok {
		if b, ok := v.(bool); ok { p.TOTPEnabled = b }
	}
	if v, ok := eff.Policy(KeyTOTPIssuer); ok {
		if s, ok := v.(string); ok { p.Issuer = s }
	}
	// digits/period/window/count: int assertions, keep default on type miss
	… // same pattern for the remaining four keys
	return p
}

// RegisterConfig declares authn's MFA keys (research R4.3). Chained by
// authn.RegisterConfig after token + webauthn. Mirrors webauthn.RegisterConfig
// ({Key, Default, Decode, Validate, Describe} rows over the tenantconfig
// aliases: DecodeString/DecodeBool/DecodeInt).
func RegisterConfig(reg *tenantconfig.Registry) error

// Local validators, mirroring webauthn/policy.go:192-215 (unexported there —
// duplicating two ~10-line pure validators beats exporting them from a
// different package's internals; consolidation into tenantconfig is a separate
// cleanup, not this slice):
func validateOneOf(allowed ...string) func(any) error        // string membership
func validateIntOneOf(allowed ...int) func(any) error        // {15,30,60} for period
func validateRange(lo, hi int) func(any) error               // window 1..10, count 0..20, remember_seconds 0..604800, digits 6..8 (digits uses validateIntOneOf{6,7,8})
```

**Misconfiguration edge (D10):** `required=true` + `totp.enabled=false` is *representable* (keys
validate independently). `FromEffective` does **not** silently clamp it; both flows and the
service treat `Required && !TOTPEnabled` as **deny-closed terminal error** ("server_error" —
misconfigured tenant, no factor available ⇒ challenge impossible ⇒ never skip, never lock the
user in a loop). Logged with tenant id; surfaced in §7.

### 5.3 `modules/authn/internal/mfa/totp.go` (fix + keep)

- `Verify(code, secret string, cfg Config) bool` — **fix**: today it ignores `cfg`
  (`totp.Validate`, SHA1/30/6 defaults). Rewrite over the real API (N4 — the exact call already
  in this file at `totp.go:62-68`):
  `totp.ValidateCustom(code, secret, time.Now(), totp.ValidateOpts{Period: cfg.Period, Skew: cfg.Skew, Digits: cfg.Digits, Algorithm: otp.HashAlgorithmSHA1})`
  (`Skew` is pquerna's ±window in periods). Delete `VerifyWithWindow`
  (folded into `Verify`) — grep callers first (today: none outside the package).
- Keep `GenerateSecret` (SecretSize 20, `totp.Generate`), `GenerateSecretKey`, `QRCodeURI`
  (builds the `otpauth://` URI; issuer/account/period/digits supplied by the caller).
- Algorithm fixed **SHA1** (RFC 6238 baseline; universal authenticator-app support) — explicitly
  sealed: no algorithm policy key now (R2.1 has none; adding one is a product decision).
- `Config` gains nothing; service maps `Policy{Digits, PeriodSeconds, Window}` → `Config{Digits,
  Period: uint, Skew: uint, Issuer}`.

### 5.4 `modules/authn/internal/mfa/backupcodes.go` (rewrite)

```go
// GenerateBackupCodes issues count codes as cleartext (display dddd-dddd) with
// argon2 PHC hashes via h (032d D5/D6). rand is crypto/rand.
func GenerateBackupCodes(count int, h spi.PasswordHasher) (plaintext []string, hashes []string, err error)

// NormalizeBackupCode strips display formatting ("-"/whitespace, ASCII digits only).
func NormalizeBackupCode(code string) string
```

- No package-level `HashBackupCode`/`VerifyBackupCode` SHA-256 (deleted — every verify goes
  through the injected hasher).
- `BackupCodeCount`/`BackupCodeLength` constants deleted (count comes from Policy).
- Code body: `b := make([]byte, 4); if _, err := rand.Read(b); err != nil { return nil, err }; n := binary.BigEndian.Uint32(b) % 100_000_000;
  fmt.Sprintf("%08d", n)` — the `rand.Read` error check is mandatory (S3: `crypto/rand.Read`
  can fail; a discarded error here would silently weaken the code space); hash =
  `h.HashPassword([]byte(plaintext))`.

### 5.5 `modules/authn/internal/mfa/store.go` (interface rewrite)

```go
// Store is the MFA persistence seam (032d D13). Every method executes inside
// tenancy.Begin (SET LOCAL app.tenant_id/region — FORCE RLS) and mutations
// write their in-tx audit row (rule 3).
type Store interface {
	// GetTOTPSecret returns the sealed secret and whether it is verified.
	// No row ⇒ ErrNotFound.
	GetTOTPSecret(ctx context.Context, t tenancy.Tenant, userID string) (sealed string, verified bool, err error)
	// SaveTOTP inserts the pending (unverified) secret. An existing row is
	// untouched (ON CONFLICT DO NOTHING) — refresh must not rotate the QR.
	SaveTOTP(ctx context.Context, t tenancy.Tenant, userID, sealed string) error
	// MarkTOTPVerified sets verified_at (one tx; audit authn.mfa.enrolled).
	MarkTOTPVerified(ctx context.Context, t tenancy.Tenant, userID string) error
	// SaveBackupCodes replaces the subject's set (DELETE + batch INSERT, one tx;
	// audit authn.mfa.backup_codes_issued). Reuse = S4's B7 regenerate.
	SaveBackupCodes(ctx context.Context, t tenancy.Tenant, userID string, hashes []string) error
	// GetUnusedBackupCodeHashes lists active hashes (used_at IS NULL).
	GetUnusedBackupCodeHashes(ctx context.Context, t tenancy.Tenant, userID string) ([]string, error)
	// UseBackupCode marks one code used atomically
	// (UPDATE … WHERE code_hash = $3 AND used_at IS NULL); 0 rows ⇒ ErrCodeUsed
	// (concurrent double-spend rolls the tx — and its audit — back).
	UseBackupCode(ctx context.Context, t tenancy.Tenant, userID, hash string) error
}

var ErrNotFound = errors.New("mfa: not found")
var ErrCodeUsed = errors.New("mfa: code already used")
```

**Delete** `SaveTOTPSecret`/`DeleteTOTPSecret`/`GetUnusedBackupCodes`/`UseBackupCode`-old/
`DeleteBackupCodes` — replaced by the six above; delete-ops for B6/B7 arrive with the sibling
session-bootstrap slice (§8 Q2 user decision, D11).

### 5.6 `modules/authn/internal/mfa/postgres.go` (rewrite — fixes the P1 defect)

```go
func NewPostgresStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) *PostgresStore
```

- **Every** method: `tx, err := tenancy.Begin(ctx, s.pool, t)` + `defer tx.Rollback(ctx)` (reads:
  query then commit — the `opstorage`/`session` pattern, `session/store.go:306`).
- INSERTs carry `region = t.Region` and `updated_at = now()` on save.
- Mutations call the webauthn `recordPayload` pattern in the same tx
  (`webauthn/store.go:499-523`): `ids.New()` → `auditcontract.Entry{EventID, TenantID, Region,
  Actor: subject, Action, Entity: "user/<subject>", Source: "authn.mfa",
  CorrID: gwycontract.RequestID(ctx), OpID: gwycontract.OpID(ctx), Payload: metadata-only JSON}`.
  A nil recorder is a no-op (tests).
- Payloads are metadata only: `{"method":"totp"}` / `{"count":10}` — **never** a code, hash or
  secret (M2.7 PII boundary prep).

### 5.7 `modules/authn/internal/mfa/service.go` (new) + `flows` seam

```go
// Service is the second-factor engine behind flows.Deps.MFA (032d D13).
// Policy is read per call from tenantconfig.Effective on the ctx (D4-A) — same
// pure FromEffective the render layer uses, so the two can never disagree.
type Service struct {
	store  Store
	pool   *pgxpool.Pool // audit-only tx for the stateless TOTP verify
	master keystore.MasterKey
	hasher spi.PasswordHasher
	audit  auditcontract.AuditRecorder
	log    *slog.Logger
	now    func() time.Time // clock seam for tests; TOTP validity uses time.Now inside pquerna (real clock in prod)
}

func NewService(store Store, pool *pgxpool.Pool, master keystore.MasterKey,
	hasher spi.PasswordHasher, audit auditcontract.AuditRecorder, log *slog.Logger) *Service
```

**`flows/interfaces.go` — the seam (6 methods, primitive params):**

```go
// MFA is the second-factor surface (032d D13), satisfied by *mfa.Service.
// Nil ⇒ deny-closed: the moment the tenant policy requires a factor the handler
// renders a terminal 500 — the challenge is NEVER skipped (032c D32). Policy
// "off" never consults this seam.
type MFA interface {
	// HasVerifiedSecret reports whether the subject holds a verified TOTP enrolment.
	HasVerifiedSecret(ctx context.Context, t tenancy.Tenant, subject string) (bool, error)
	// Verify checks one submitted factor. mode: "totp" (default) | "backup".
	// nil only when the factor passed. All authn failures = mfa.ErrFactorRejected
	// (uniform: wrong code, window miss, no secret, codes exhausted/used).
	Verify(ctx context.Context, t tenancy.Tenant, subject, code, mode string) error
	// BeginEnrolment returns the pending TOTP secret: otpauth:// URI + grouped
	// base32 manual key. Creates the pending row when absent; reuses it on
	// refresh (QR stable). A *verified* row in this state is an invariant
	// violation ⇒ non-sentinel error (terminal, logged) — never fail-open.
	BeginEnrolment(ctx context.Context, t tenancy.Tenant, subject, account string) (uri, manual string, err error)
	// ConfirmEnrolment verifies one live code against the pending secret and
	// marks it verified (in-tx + authn.mfa.enrolled audit).
	ConfirmEnrolment(ctx context.Context, t tenancy.Tenant, subject, code string) error
	// IssueBackupCodes replaces the subject's set and returns the plaintext once
	// (display-once; only argon2 PHC hashes persist).
	IssueBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) ([]string, error)
	// HasBackupCodes reports whether any unused code exists — the single caller
	// is A10's GET refresh detection (032d §5.9/D12).
	HasBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) (bool, error)
}

var ErrFactorRejected = errors.New("mfa: factor rejected") // uniform sentinel (P3)
```

**Service method contracts:**

- `HasVerifiedSecret` → `store.GetTOTPSecret`; `ErrNotFound` ⇒ `(false, nil)`; store error ⇒
  error (flows ⇒ terminal 500 — never treated as "false ⇒ skip").
- `Verify(ctx, t, subject, code, mode)`:
  - policy from `tenantconfig.EffectiveFromContext(ctx)` → `FromEffective`; `!ok` ⇒ non-sentinel
    error (config outage ⇒ deny, mirroring §5.8/M1 — never a zero-value "off" policy);
    `Required && !TOTPEnabled`
    ⇒ non-sentinel (D10 terminal).
  - `"totp"`: `store.GetTOTPSecret` (not found or `!verified` ⇒ `ErrFactorRejected` — uniform);
    `keystore.Open(master, sealed)` failure ⇒ non-sentinel; `mfa.Verify(norm, plain, cfg)` false ⇒
    `ErrFactorRejected`; success ⇒ **audit-only tx** (`authn.mfa.verified`, payload
    `{"method":"totp"}`) then `nil`.
  - `"backup"`: `store.GetUnusedBackupCodeHashes`; iterate ≤ `count`, `hasher.VerifyPassword(h,
    []byte(norm))` — first match wins; match ⇒ `store.UseBackupCode` (its tx carries the
    `authn.mfa.verified` `{"method":"backup"}` audit row) → `nil`; `ErrCodeUsed` from the store ⇒
    `ErrFactorRejected`; no match (incl. 0 hashes) ⇒ `ErrFactorRejected`.
  - unknown `mode` ⇒ non-sentinel (programmer error).
  - `now` is not consulted for TOTP (pquerna uses the real clock) — the field exists for future
    remember-device; **omit it if unused** (P4: a member with no reader is a finding — decide at
    build: if nothing calls `now`, do not add it).
- `BeginEnrolment`: get row → `verified` ⇒ non-sentinel invariant error; existing pending ⇒
  unseal + rebuild URI (stable across refresh); absent ⇒ `mfa.GenerateSecret(account, cfgFromPolicy)`
  → `keystore.Seal` → `store.SaveTOTP` (ON CONFLICT DO NOTHING) → re-read (two racing tabs converge
  on one row) → return URI + `formatManual(secret)` (base32 in 4-char groups: `JBSW Y3DP EHPK 3PXP`).
  Issuer resolution: `Policy.Issuer` → else `ui.branding.product_name` from Effective → else `"Asmita"`.
- `ConfirmEnrolment`: same verify path as `"totp"` but on the **pending** row (not found ⇒
  `ErrFactorRejected`); success ⇒ `store.MarkTOTPVerified` (in-tx `authn.mfa.enrolled` audit).
- `IssueBackupCodes`: `GenerateBackupCodes(policy.BackupCodeCount, hasher)` →
  `store.SaveBackupCodes` (in-tx audit) → return plaintext slice.

### 5.8 `modules/authn/internal/flows/signin.go` (modify)

**`verifyStep` success branch (today: `NextStep: "consent"` + 303 `/consent`, lines 209-230):**

```go
proof := opstorage.SignInProof{Subject: subject, AMR: []string{amrPassword}, AAL: 1,
	AuthTime: time.Now().UTC(), NextStep: "consent"}
// M1 (critic round 2): `ok=false` (config resolution outage — confres returns
// (zero, false), mount leaves the ctx unset) must never decode as "MFA off":
// the confres contract is deny-by-absence (confres/resolver.go:58-60), and
// FromEffective's zero-value default is the *insecure* direction here.
eff, ok := tenantconfig.EffectiveFromContext(r.Context())
if !ok {
	h.deps.Log.ErrorContext(r.Context(), "flows: effective config absent at password success")
	h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
	return
}
pol := mfa.FromEffective(eff)
if pol.Required {
	if !pol.TOTPEnabled {
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain) // D10 deny-closed
		return
	}
	if h.deps.MFA == nil { // D13: policy requires ⇒ seam mandatory
		h.deps.Log.ErrorContext(r.Context(), "flows: MFA seam nil under required policy")
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	enrolled, err := h.deps.MFA.HasVerifiedSecret(r.Context(), tenant, subject)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "flows: enrolment lookup failed", "error", err)
		h.terminalError(w, r, http.StatusInternalServerError, "server_error", tryAgain)
		return
	}
	if enrolled { proof.NextStep = "mfa" } else { proof.NextStep = "enrol_totp" } // D2
}
// SetSignInProof as today; redirect target = publicPath(r, stepRoute(proof.NextStep), r.URL.RawQuery)
```

`stepRoute` is a new helper (also used by `redirectToStep`, which today only knows
`consent|login` — `signin.go:256`):

```go
func stepRoute(step string) string {
	switch step {
	case "consent":           return "/consent"
	case "mfa":                return "/mfa"
	case "enrol_totp":         return "/register/mfa"
	case "enrol_codes":        return "/register/backup-codes"
	case "identifier", "credential": return "/login"
	default:                   return "/login"
	}
}
```

`redirectToStep` is rewritten to loop over `stepRoute(st.Step)` (single source of routing truth).

**M3 (critic round 2): `loginGET` must learn the new steps.** Its switch (`signin.go:68-87`)
falls into `default: terminalErrorNoExit(404, invalidOrExpired)` for any step that isn't
identifier/credential/consent — so a user returning to `/login?authRequestID` at step `mfa` /
`enrol_*` (browser back, manual nav, or **the error page's own exit link**, which points at
`/login?authRequestID` — `render.go:82-87`) gets a terminal "invalid or expired" on a live row,
the exact dead-end loop `032c` §8 Q7 eliminated. Fix: route `loginGET`'s unknown-step branch
through `h.redirectToStep(w, r, st)` (one line — the rewritten helper handles all steps), keeping
the existing `credential`+non-password guard (`signin.go:72-79`, D21) as-is before it.

**Constants:** add `amrOtp = "otp"` beside `amrPassword` (`handler.go:19`). The `method` column
stays `password` (CHECK allows `otp`, but `amr` is the multi-value truth — no patch).

### 5.9 `modules/authn/internal/flows/mfa.go` (new — the three page handlers)

```go
func mfaKey(tenantID, subject string) string { return "mfa:" + tenantID + "|" + subject }
```

Shared prologue for all three handlers: load `SignInState` by `authRequestID` (query **or** body,
`queryParam` = `"authRequestID"`); `ErrAuthRequestNotFound` ⇒ `terminalErrorNoExit` 404 generic
(`032c` D29); `st.Step` mismatch ⇒ `redirectToStep` (PRG).

**M2 (critic round 2): every POST in this file starts with the package's origin defence** —
`if !sameOrigin(r) { h.terminalError(w, r, http.StatusForbidden, "access_denied", "Request blocked."); return }`
(`sameOrigin` is the package func, `signin.go:350`; `loginPOST`/`consentPOST` carry it since
`032c` D6, and it is the *only* CSRF defence here — no cookies, no token). This specifically
blocks a cross-site `POST /register/backup-codes?action=regenerate` from destroying a freshly
saved code set. It runs **before** the limiter and the state load (a rejected origin never
touches state, so no attempts/step write).

**`handleMFA` — `GET/POST /mfa` (A4):**

- *GET:* if `pol.Required && !HasVerifiedSecret` ⇒ 303 `/register/mfa` (`021a` A4 empty state —
  blocking redirect, never an empty form). Else render `MFAChallengePage` via `h.page(w, r,
  "mfa-challenge", "Enter your verification code", …)`; `BackupLink` set iff
  `pol.BackupCodeCount > 0`; skip link **never rendered** (policy enum is `off|required` — §7 R5);
  `Hint` copy carries `pol.PeriodSeconds` ("Codes change every 30 seconds.").
- *POST:* `h.deps.MFALimiter.Allow(mfaKey(tenant.ID, st.Subject))` false ⇒ 429 +
  `Retry-After: mfaRetryAfter` ("300") — direct answer, no state write (`032c` D9). Empty/missing
  `code` ⇒ treat as a failed attempt (uniform). `mode=backup` chooses the Verify mode.
  - success ⇒ `SetSignInProof{Subject: st.Subject, AMR: append(st.AMR, amrOtp), AAL: 2,
    AuthTime: authTime, NextStep: "consent"}` — **A2's auth_time is preserved** (MFA does
    not move primary auth time); `N1 (critic): st.AuthTimeOrNow()` does not exist — spell the
    `finalize` fallback inline: `authTime := time.Now().UTC(); if st.AuthTime != nil { authTime = *st.AuthTime }`
    (`consent.go:136-139` pattern) — then 303 `/consent` (`r.URL.RawQuery`).
  - `errors.Is(err, mfa.ErrFactorRejected)` ⇒ `attempts := st.Attempts + 1`; patch
    `SignInStep{Attempts: &attempts, LastError: &errMsg}` with `errMsg := "invalid_code"`
    (pointer fields per `opstorage/signin.go:53-59`); 303 `/mfa…` (PRG). Render copy:
    `attempts == 1` ⇒ category hint, else generic (`032c` D29).
  - anything else ⇒ log + terminal 500.

**`handleEnrolTOTP` — `GET/POST /register/mfa` (A9a/A9b):**

- *GET (A9a):* step guard; `uri, manual, err := h.deps.MFA.BeginEnrolment(…, st.Identifier)`;
  `qrDataURI(uri)` → render `EnrolTOTPPage` (`a-qr` with `Src`/`Alt`/`ManualKey`, app-neutral list
  per `021b` R §5, Continue link → `/register/mfa?…&verify=1`).
- *GET `?verify=1` (A9b):* render `MFAChallengePage` variant (title "Enter the code from your app",
  `Hint` = period copy, **no** backup link — backup codes don't exist yet; **`Alternate`** set to
  "Use a different method" → `/login?…&reenter=1` (N5b — `021b` A9b's alternate affordance,
  target exists: D25 reenter at `signin.go:62-64` — pure display flag → A1 from any non-done
  step)).
- *POST:* MFALimiter (same key); `ConfirmEnrolment`; success ⇒ next step =
  `enrol_codes` if `pol.BackupCodeCount > 0` else `consent` — patch step, 303 to `stepRoute(next)`;
  `ErrFactorRejected` ⇒ attempts++ + PRG back to `?verify=1` (same hint logic as A4); else 500.
  Zero codes ⇒ `ConfirmEnrolment` success writes `NextStep:"consent"` directly (no `enrol_codes`
  visit).

**`handleEnrolCodes` — `GET/POST /register/backup-codes` (A10, D12):**

**M4 (critic round 2): generation moves to an explicit POST.** The draft generated codes on
GET — violating the package doctrine stated at `signin.go:63` (*"a GET never mutates, so no CSRF
defence is needed"*) and carrying a TOCTOU where two racing first GETs both read `has=false`, the
second `SaveBackupCodes` (replace) kills the set the first tab displayed, and the user saves dead
recovery codes (a lockout). A converging `INSERT … WHERE NOT EXISTS` cannot fix the display half:
the losing response can only re-read *hashes* — the plaintext exists solely in the response that
generated it. So (b), the option that satisfies both constraints — and with M2's `sameOrigin` on
POSTs, a forged GET can no longer create anything either:

- *GET:* step guard; `has := HasBackupCodes(...)` — **pure read, no mutation**. `has=false` ⇒
  render `BackupCodesPage{Issued:false}` — generate empty-state (primer copy + single
  [Generate codes] button, POST `action=generate`); `has=true` ⇒ render
  `BackupCodesPage{Issued:true}` — placeholder state (single type, `N2`: no second page type):
  "codes already generated — you won't see them again", [Regenerate] + [Done] buttons, warning copy.
- *POST `action=generate`:* `IssueBackupCodes` (first set or replace) ⇒ render the codes grid —
  POST→200 with plaintext is the sanctioned display-once carve-out (F5): PRG cannot carry a value
  that exists only in this response.
- *POST `action=regenerate`:* `IssueBackupCodes` (replaces the set) ⇒ re-render codes grid
  (same carve-out; the state change is idempotent-replace).
- *POST `action=done`:* require `ack=on` (server-side authority; checkbox absence ⇒ re-render with
  error summary `032c` D29); patch `NextStep:"consent"`; 303 `/consent`.
- No limiter on GET (no guessable input); the three POSTs are origin-defended (M2) and ride the
  MFALimiter anyway.
- **Residual race (§7 R9):** two *concurrent generate POSTs* can still leave a displayed set
  superseded — narrowed from refresh-storm to deliberate double-submission, mitigated by
  [Regenerate]; a per-subject insert lock is not worth the complexity (pre-production, one user
  action at a time).
- **Wireframe deviation to annotate:** `021b` A10 shows the grid directly on first visit; S3 adds
  one Generate click (the doctrine cost above). Recorded in §13 for the `021b` annotation.

**`qrDataURI(uri string) (string, error)`** — `qrcode.Encode(uri, qrcode.Medium, 256)` →
`"data:image/png;base64," + base64.StdEncoding.EncodeToString(png)` (D8; CSP `img-src data:` ok).

**Navigation:** `navCurrent` (`render.go:37`) needs no change — unknown define names return `""`
(no shell link marked current).

### 5.10 `modules/authn/internal/flows/consent.go` (modify — the `032c` hand-off)

`finalize` line 141: replace `acr := "" // …032d computes it from policy` with:

```go
acr := acrPassword          // achieved AAL 1
if st.AAL >= 2 { acr = acrMFA }
```

Constants `acrPassword = "urn:asmita:acr:pwd"`, `acrMFA = "urn:asmita:acr:mfa"` declared beside
`amrPassword`. Comment must state: computed from **achieved** proof, never from requested
`acr_values` (`016` §7.6a). `st.AAL` comes from the row (the A4 proof wrote `AAL: 2`).

### 5.11 Routing + wiring

- **`handler.go` switch (before the existing cases — suffix order matters):**

  ```go
  case strings.HasSuffix(path, "/register/mfa") || path == "/register/mfa":
      h.handleEnrolTOTP(w, r)
  case strings.HasSuffix(path, "/register/backup-codes") || path == "/register/backup-codes":
      h.handleEnrolCodes(w, r)
  case strings.HasSuffix(path, "/mfa") || path == "/mfa":
      h.handleMFA(w, r)
  ```

  (`/register/mfa` also suffix-matches `/mfa` — **placement before `/mfa` is load-bearing**; the
  SAML prefix guard at `handler.go:58` already runs first.)
- **`handler.go` `Handler()`:** initialise `MFALimiter` when nil —
  `ratelimit.NewRateLimiter(10, 5*time.Minute)` + `mfaRetryAfter = "300"` (mirrors `LoginLimiter`
  / `loginRetryAfter`).
- **`mount.go:108`:** add `"/mfa"` to `isFlowsPath` (`/register` already covers the two enrol
  routes).
- **`Deps` (interfaces.go):** add `MFA MFA` + `MFALimiter limiter` with deny-closed doc comments.
- **`authn.go`:**
  - `RegisterConfig` (line 48): chain `mfa.RegisterConfig(reg)` after `webauthn.RegisterConfig`.
  - Construction (near line 207, mirroring line 233):
    ```go
    mfaStore := mfa.NewPostgresStore(deps.TenantPool, deps.Audit, deps.Log)
    hasher, err := spi.DefaultHasher()   // authn.go:320 already uses this pattern
    if err != nil { return err }         // deny-closed: no hasher ⇒ no boot
    mfaSvc := mfa.NewService(mfaStore, deps.TenantPool, keystore.MasterKey(cfg.SigningKeyMaster), hasher, deps.Audit, deps.Log)
    ```
    passed as `MFA: mfaSvc` in the `flows.Deps{}` literal.
  - `master key source`: the same `cfg.SigningKeyMaster` keystore construction already in
    `authn.go` (grep `MasterKey` — mirror the existing site; do not introduce a second source).

### 5.12 `libs/ui` pages + templates

`pages.go` additions (pattern: `LoginPage`, field bodies via `RenderPartial`):

```go
// MFAChallengePage is the A4 (and A9b) code-entry data (021a §A4).
type MFAChallengePage struct {
	Action    string // public POST URL
	OTPField  Field  // label + Body=RenderPartial("a-otp", …) — autocomplete=one-time-code
	Hint      string // "Codes change every 30 seconds." (pol.PeriodSeconds); zero ⇒ omitted (N3)
	BackupLink Link  // A4 only: GET /mfa?…&mode=backup; zero value ⇒ hidden
	Alternate Link  // A9b only: "Use a different method" → A1 reenter; zero ⇒ hidden (N5b)
	Summary   FormSummary
	Submit    Button // "Verify"
}

// EnrolTOTPPage is the A9a enrolment data (021b §A9a).
type EnrolTOTPPage struct {
	QR          template.HTML // RenderPartial("a-qr", {Src, Alt, ManualKey})
	ManualKey   string        // grouped base32 (a-qr renders it too — kept for tests)
	ContinueURL string        // GET /register/mfa?…&verify=1
	HelpURL     string        // "What is an authenticator app?" — zero ⇒ omitted
}

// BackupCodesPage is the A10 data (021b §A10). Codes[] non-empty only on the
// generate render; Issued=true on GET-with-codes (placeholder render).
type BackupCodesPage struct {
	Codes      []string // dddd-dddd strings for the a-code grid (generate render only)
	CodesText  string   // strings.Join(Codes, "\n") — payload for the copy/download hooks
	CopyLabel  string
	Action     string    // POST /register/backup-codes?… (both actions)
	Issued     bool      // GET discriminator (M4): false ⇒ generate button, true ⇒ placeholder
	DoneURL    string    // placeholder: POST action=done
	RegenURL   string    // placeholder: POST action=regenerate
	Acknowledge Field   // a-checkbox "I have saved these codes" (codes view only)
	Summary    FormSummary
	Submit     Button   // "Done"
}
```

Templates in `libs/ui/templates/pages/` (define names = `mfa-challenge`, `enrol-totp`,
`backup-codes` — the file base name minus `.html`, `render.go` R1):

- `mfa-challenge.html` — shell-auth page: h1 title, `{{if .Hint}}` primer line `{{end}}`, `a-otp`
  input inside `<form method=post action={{.Action}}>`, `{{.Summary}}`, submit; `{{if .BackupLink}}`
  a-link below (A4); `{{if .Alternate}}` a-link "Use a different method" → A1 reenter (A9b, N5b);
  hidden `authRequestID` + `mode` inputs.
- `enrol-totp.html` — `{{.QR}}`, manual-key block with a **Copy** button beside the setup key
  (N5a — `021b` A9a shows `[Copy]`; existing `data-a-copy`/`data-a-copy-text={{.ManualKey}}` hooks,
  no new JS), app-neutral list, Continue link (GET), help link.
- `backup-codes.html` — `{{if .Issued}}` placeholder: warning copy + Regenerate/Done buttons
  `{{else if .Codes}}` generate render: `a-panel` primer, `a-code` grid, Copy + Download,
  `a-checkbox` + submit (client-side disabled-until-ticked is enhancement only — server rejects a
  missing `ack`) `{{else}}` generate empty-state: primer + [Generate codes] button `{{end}}`.
  **M5 (implementable, no hedge):** *Copy* = a button carrying the existing
  `data-a-copy`/`data-a-copy-text={{.CodesText}}` hooks (`libs/ui/static/ui.js:164-170` — the
  per-element clipboard hook shipped in S1b; `CodesText` = `strings.Join(Codes, "\n")`).
  *Download* = the **one new `ui.js` hook in this slice**: `data-a-download-text` +
  `data-a-download-filename` on an `<a download>` — the handler builds a `Blob`, an object URL
  and a programmatic click **entirely inside `ui.js`** (no inline JS — S6 CSP; Trusted-Types-safe:
  `URL.createObjectURL` + `a.click()`, no `innerHTML`), ~12 lines mirroring the copy hook's shape.
  Coverage: gallery entry under the existing Copy demo (`gallery.html`, `go test -tags dev` axe
  pass) + the `libs/ui` static-test asserting the attribute pair renders in the template.
  If the hook cannot be made CSP/Trusted-Types-safe at build, Download ships hidden and `021b`
  A10 is annotated (R4 pattern) — Copy (the primary affordance) is never blocked.

No inline JS/styles anywhere (S6 CSP + `hx-csp`); all URLs built with `publicPath`.

### 5.13 Dependency + docs (same change)

- `modules/authn/go.mod`: `github.com/skip2/go-qrcode` (D8) — `go get` + `go mod tidy`.
- `docs/STRUCTURE.md` §5: one row — *skip2/go-qrcode — modules/authn — RFC 6238 enrolment QR
  (032d D8): single-purpose, MIT, zero transitive deps; stdlib has no QR encoder; confined to the
  flows render path.*

### 5.14 Data flow / transactions (one glance)

```
A2 password OK ─► policy off ───────────────► proof(consent) ─► 303 /consent   (today's path)
                  policy required + no secret ► proof(enrol_totp) ─► 303 /register/mfa
                  policy required + secret ──► proof(mfa) ─► 303 /mfa
A4 POST ─► limiter ─► Verify(mode) ─► OK: proof(pwd,otp / AAL2 / consent) ─► 303 /consent
                              └─ ErrFactorRejected: attempts++ ─► 303 /mfa (PRG)
A9a GET ─► BeginEnrolment (seal + save pending, idempotent) ─► QR+manual
A9b POST─► ConfirmEnrolment ─► MarkTOTPVerified [tx: row + authn.mfa.enrolled] ─► enrol_codes|consent
A10 GET ─► pure read: no codes ──► empty-state (Generate button)
                            codes ──► placeholder ─► regenerate (POST) | done (POST, ack=on) ─► 303 /consent
       POST action=generate ─► IssueBackupCodes [tx: replace + authn.mfa.backup_codes_issued] ─► grid (plaintext once)
backup POST ─► argon2 verify all unused ─► match: UseBackupCode [tx: used_at + authn.mfa.verified]
```

All tenant rows: `tenancy.Begin` (GUC) → FORCE RLS applies; audit shares the mutation tx (rule 3);
no outbox rows (M2.7).

---

## 6. Test plan (enumerated — every assertion named)

### Unit (module-local; fake Store, real keystore master, test hasher registered via `spi.RegisterHasher`)

| ID | Assertion |
|---|---|
| U1 | `FromEffective` zero-Effective ⇒ defaults (`Required=false, TOTPEnabled=true, Digits=6, Period=30, Window=1, BackupCodeCount=10`) |
| U2 | `FromEffective` full key set ⇒ every field decoded; `required` string ⇒ true; unknown string ⇒ false |
| U3 | `FromEffective` type-mismatched value (int where string) ⇒ keeps default (never panics) |
| U4 | `RegisterConfig` ×2 ⇒ duplicate-key error; each of the 8 keys present in the registry with its default (incl. `mfa.remember_seconds` = 28800) |
| U5 | Registry validators: digits 5/9 reject, 6/7/8 accept; period 30 accept, 31 reject; window 0 reject, 10 accept; count 21 reject; `remember_seconds` −1 reject, 604801 reject, 0/28800 accept; `required` "maybe" reject |
| U6 | `keystore.Seal`/`Open` round-trip; `Open` with flipped byte ⇒ error; `DecryptPrivate` delegates (existing test still green) |
| U7 | `mfa.Verify` honours `cfg`: code generated for period 30 verifies at t, fails at t+60s; window 2 accepts t−60s code (pquerna clock fixed by generating expected code) |
| U8 | `GenerateBackupCodes(10, h)` ⇒ 10 plaintext matching `^\d{8}$`, 10 distinct PHC strings with `$argon2` prefix; each `h.VerifyPassword(hash, plaintext)` true, wrong plaintext false |
| U9 | `NormalizeBackupCode("4821-7739 ")` ⇒ `"48217739"`; non-digit input ⇒ not equal to any hash |
| U10 | Service `Verify("totp")`: pending-only secret ⇒ `ErrFactorRejected`; verified + wrong code ⇒ `ErrFactorRejected`; verified + right code ⇒ nil **and** an audit-only row recorded (fake recorder) |
| U11 | Service `Verify("backup")`: exhausted set ⇒ `ErrFactorRejected`; used-again (store returns `ErrCodeUsed`) ⇒ `ErrFactorRejected`; success ⇒ nil + audit action `authn.mfa.verified` payload `{"method":"backup"}`, **payload contains no code/hash** |
| U12 | Service `Verify` unknown mode ⇒ non-sentinel (≠ `ErrFactorRejected`) |
| U13 | Service `BeginEnrolment`: absent ⇒ creates + URI contains `otpauth://totp/` + account + secret; second call ⇒ **same** secret (refresh-stable); verified row ⇒ non-sentinel error |
| U14 | Service `BeginEnrolment` issuer: policy issuer set ⇒ used; empty ⇒ branding fallback; both empty ⇒ `"Asmita"` |
| U15 | Service `ConfirmEnrolment`: wrong code ⇒ `ErrFactorRejected` **and** secret stays pending (verified_at NULL); right code ⇒ nil + `authn.mfa.enrolled` audit |
| U16 | Service `IssueBackupCodes`: returns plaintext matching stored hashes; second call replaces (old plaintexts no longer verify) |
| U17 | flows `verifyStep`: policy off ⇒ `NextStep:"consent"` + 303 `/consent` (today's behaviour byte-identical) |
| U18 | `verifyStep` required + enrolled ⇒ `NextStep:"mfa"` + 303 `/mfa`; required + unenrolled ⇒ `NextStep:"enrol_totp"` + 303 `/register/mfa` |
| U19 | `verifyStep` required + `MFA == nil` ⇒ terminal 500, **no proof write** (deny-closed); required + `HasVerifiedSecret` error ⇒ terminal 500, no proof write |
| U20 | `verifyStep` `Required && !TOTPEnabled` ⇒ terminal 500 (D10), no proof write |
| U21 | A4 GET wrong step ⇒ `redirectToStep`; unknown id ⇒ 404 generic; required + unenrolled ⇒ 303 `/register/mfa` |
| U22 | A4 POST success ⇒ proof `AMR=["pwd","otp"]`, `AAL=2`, `AuthTime` **unchanged** from A2, 303 `/consent` |
| U23 | A4 POST wrong code ⇒ attempts 0→1 + category hint render; attempt 2 ⇒ generic copy; limiter-denied ⇒ 429 + `Retry-After` and **no** attempts increment |
| U24 | A4 backup mode: same page copy with backup label; empty submit ⇒ uniform failure (same copy as wrong code — no oracle) |
| U25 | A9b POST success + count>0 ⇒ step `enrol_codes` + 303 `/register/backup-codes`; count=0 ⇒ step `consent` + 303 `/consent` |
| U26 | A10 flow (M4): GET first ⇒ **generate empty-state, no codes issued** (store never called with a write; page has no plaintext); POST `action=generate` ⇒ grid of 10 + `CodesText` joined payload; GET again ⇒ placeholder (no plaintext); POST `done` without `ack` ⇒ error summary, step unchanged; with `ack` ⇒ step consent + 303; POST `regenerate` ⇒ new set replaces old |
| U27 | `finalize` AAL1 ⇒ `acr="urn:asmita:acr:pwd"`; AAL2 ⇒ `"urn:asmita:acr:mfa"` (row-written values asserted, not requested values) |
| U28 | Route dispatch: `POST /t/x/register/mfa` reaches `handleEnrolTOTP` (not `handleMFA`, not `handleLogin`); `/mfa` reaches `handleMFA` — table over all 10 paths (`/mfa`, `/register/mfa`, `/register/backup-codes` × GET/POST) |
| U29 | `qrDataURI` output starts `data:image/png;base64,` and decodes to PNG magic bytes `89 50 4E 47` |
| U30 | **(M1/D14)** flows tests seed `tenantconfig.WithEffective`; a request whose ctx lacks Effective (`ok=false`) at password success ⇒ terminal 500, **no proof write, no MFA step decision** — never decodes as "MFA off" |
| U31 | **(M2)** A4/A9b/A10 POST with a foreign `Origin`/`Referer` ⇒ 403 before limiter and state load (no attempts/step write, no store call); same-origin POST proceeds |
| U32 | **(M3)** `loginGET` at step `mfa`/`enrol_totp`/`enrol_codes` ⇒ 303 via `redirectToStep` (not the terminal 404); `credential` + non-password still 404 (D21 preserved) |
| U33 | **(N6)** `ui.Render` of `MFAChallengePage` ⇒ define resolves + renders OTP field label, hint text, backup link, alternate link |
| U34 | **(N6)** `ui.Render` of `EnrolTOTPPage` ⇒ define resolves + renders the manual-key copy button (`data-a-copy-text` carrying the key) |
| U35 | **(N6)** `ui.Render` of `BackupCodesPage` (generate render + placeholder render) ⇒ define resolves; codes grid + `data-a-copy-text`/`data-a-download-text` payload present in generate render; absent in placeholder |

### Integration (`-tags=integration`; dev DB; non-superuser login roles)

| ID | Assertion |
|---|---|
| I1 | Migration replay: authn schema `up → down → up → up` green **including `000010`** (second `up` no-op) |
| I2 | Corrected shape: `\d authn.totp_secrets` shows `text tenant_id`, `region`, FORCE RLS policy `totp_secrets_tenant`; same for `backup_codes`; grants present for `tenant_app`/`system_batch` |
| I3 | Step CHECK accepts `enrol_totp`/`enrol_codes`, rejects `'bogus'` (insert error) |
| I4 | RLS isolation: save/verify under tenant A; read as tenant B ⇒ `ErrNotFound` (0 rows) — cross-tenant `GetTOTPSecret`, `GetUnusedBackupCodeHashes` |
| I5 | Bypass attempt: as `tenant_login`, `SET app.tenant_id='b'` mid-session cannot read A's rows (FORCE RLS + `NOBYPASSRLS` — the M1.1 proof pattern applied to the new tables) |
| I6 | Full round-trip: tenant policy `mfa.required=required` → OIDC authorize → A1 → A2 (password) → **A4** → TOTP code → consent → callback; `authn.auth_requests.amr=@{pwd,otp}`, `aal=2`, `acr='urn:asmita:acr:mfa'` |
| I7 | Interposition: same tenant with no enrolment → A2 lands on `/register/mfa` → A9b code → `/register/backup-codes` → Generate (POST) → grid → ack → consent → callback; steps observed via row after each redirect |
| I8 | Backup-code login: delete TOTP path (fresh subject) → A4 `mode=backup` with one generated code ⇒ success; **same code again ⇒ rejected** (single-use `used_at`); exhausted ⇒ uniform rejection |
| I9 | Policy off ⇒ no MFA step at all (row goes straight to consent; no `/mfa` redirect) |
| I10 | Sealing at rest: raw `SELECT secret_encrypted` ≠ plaintext secret, decrypts only with `keystore.Open(masterKey, …)`; `code_hash` has `$argon2` prefix (never the digits) |
| I11 | Audit in-tx: after I7 assert rows `authn.mfa.enrolled`, `authn.mfa.verified`, `authn.mfa.backup_codes_issued` exist with `tenant_id`, `source='authn.mfa'`, payload JSON free of codes/secrets |
| I12 | Limiter: 11th A4 POST in the window ⇒ 429 + `Retry-After: 300` |
| I13 | Misconfig: `required=true` + `totp.enabled=false` ⇒ terminal 500 at A2, request never reaches consent (deny-closed lockout visible, auditable) |
| I14 | Production wiring: `cmd/asmita` test (the `032c`/`026c` §8 #15 pattern) asserts `/t/{tenant}/mfa`, `/register/mfa`, `/register/backup-codes` dispatch through `mount` → flows handler (not 404/stub) |

**Verify commands (§11 will record exit status):**

```sh
PATH="$PATH:$(go env GOPATH)/bin" make check
DATABASE_URL=… TENANT_DATABASE_URL=… SYSTEM_DATABASE_URL=… make test-integration
make docs-links
```

**Done-when proof (M2.4):** I6 (policy enforced + TOTP verify end-to-end) + I8 (backup codes,
single-use) + I1/I2 (corrected schema) — demonstrated live before close.

---

## 7. Consequences, risks and rollback

- **R1 — Backup-code verify cost:** argon2 over ≤20 hashes (worst ~1–2 s) per attempt, bounded by
  the 10/5-min subject limiter; accepted (rare fallback path). Mitigation if load ever matters:
  short-circuit PHC prefix lookup — not now.
- **R2 — 8-digit entropy (26.6 bits):** mitigated by argon2 + single-use + rate limit + password
  prerequisite; offline attack needs the DB *and* argon2 work per guess. Accepted against the
  approved wireframe (O6); revisit only if the limiter changes.
- **R3 — Misconfig lockout (D10):** `required` + `!totp.enabled` denies every password login with
  a terminal error. Deliberate (deny-closed); the fix is one config write. Recorded for the
  console slice (M5.1 should surface the contradiction in the config UI).
- **R4 — A4 never shows "Skip for now":** the policy enum is `off|required` (R2.1) — there is no
  `optional` mode, so the wireframe's optional-only affordance has no render condition. If
  `optional` is ever added, the skip link returns with it (flagged for UX.3/M5.1).
- **R5 — A10 refresh:** placeholder-with-Regenerate costs one extra state; the alternative
  (silent invalidation) was rejected as a support hazard (O12).
- **R6 — ACR scope:** only the flows `finalize` path publishes the new constants; webauthn/SAML
  direct-authorize paths keep their existing (empty) ACR until M2.7 unifies the vocabulary — an
  RP requiring `acr_values` may see differing values per login method in the interim (documented
  in `016` §7.6a follow-up). **Discharged by `034b` §3.5 (M2.7):** the vocabulary is now the
  single pair `urn:asmita:aal1` / `urn:asmita:aal2` everywhere (flows `finalize` included) — the
  interim divergence this row recorded no longer exists; this row is kept as the historical
  record (dated).
- **R7 — New dep:** `skip2/go-qrcode` enters `modules/authn/go.mod` (STRUCTURE §5 same change);
  confined to one render helper; swappable behind `qrDataURI` if ever needed.
- **R8 — `000010` drops MFA tables on already-applied DBs:** both are pre-production and empty in
  every existing environment (the package was dead); the replay test proves up/down/up.
- **R9 — A10 double-submit race (critic M4):** two *concurrent* `POST action=generate`s can leave
  the displayed set superseded by the later write (the earlier plaintext is dead on arrival).
  Narrowed from the draft's refresh-storm TOCTOU (a mutating GET) to deliberate double-submission,
  mitigated by the [Regenerate] affordance; a per-subject insert lock is not worth the complexity
  pre-production. The doctrine fix (GET = pure read) means a forged cross-site GET can no longer
  create or destroy a set — POSTs carry the M2 `sameOrigin` 403.
- **Rollback:** revert the code (032d is additive; `verifyStep` returns to today's behaviour) +
  `migrate down` (000010 restores the 5-value CHECK, maps mid-enrolment rows → consent, drops the
  MFA tables; 000004.down drops them again). No data outside `authn.totp_secrets`/`backup_codes`
  changes shape; `auth_requests` rows in `mfa`/enrol steps remain valid under the 5-value CHECK
  except `enrol_*` (mapped by 000010.down).

---

## 8. Open questions for the user (one at a time, each with a recommended answer)

> Asked in chat, not answered here. Answers are recorded back into this section (§8) when given.
> **All four answered 2026-10-31:** Q1 = A (interpose) · Q2 = build the gap via **sibling
> design + slice** (D11/O11 amended, S3 line unchanged) · Q3 = A (register all **8** keys; D4
> amended) · Q4 = A (publish both ACR constants).

**Q1 — Enrolment interposition vs blocking (O2/D2).** When policy is `required` and the user has
no TOTP secret, should login **interpose A9→A10** (self-serve enrolment before consent, Keycloak
required-action pattern, research R2.5, `021a` A4 empty-state: *"blocking redirect to A9
enrolment"*) — or **block** with "contact your administrator"?
**Recommended: A — interpose.** It is the wireframe's own state, needs no out-of-band admin
process, and A9/A10 are required for S4's registration path anyway.

> **Answered by the user: A — interpose (2026-10-31).** D2 stands as written; the `021a` A4
> empty-state redirect is the specified behaviour.

**Q2 — B6/B7 in S3 or S4 (O11/D11).** The S3 milestone line lists B6/B7, but no session resolver
or cookie exists in production posture (`DenyAllSessions` wired at `authn.go:214`,
`handleAccount` 501s, zero `http.SetCookie` in `modules/authn`) — building them now ships
unreachable routes. Move them to **S4** (where the account centre + session bootstrap land) and
edit the S3 line?
**Recommended: A — defer to S4.** M2.4's *Done when* doesn't need them; S4 already owns the
self-service family (B1–B10); this avoids the dead-surface defect the reopen audit condemned.

> **Answered by the user: neither — build the gap (2026-10-31).** The user rejected the deferral:
> rather than moving B6/B7 out of scope, the *missing enablers* (browser session cookie, real
> `SessionResolver` replacing `DenyAllSessions`, `handleAccount`) get built so B6/B7 can ship.
> **Follow-up answer (Q2a):** landed as a **new sibling design + slice** — 032d stays MFA-only as
> grilled (its CSRF posture stays cookie-less); a sibling design (next free number, e.g.
> `033-session-bootstrap.md`) owns the session cookie + resolver hand-off + account surface, then
> B6/B7 on top. **D11/O11 amended accordingly; the S3 milestone line is NOT edited** — B6/B7 stay
> in the S3 line, delivered via the sibling slice instead of deferred.
>
> **Delivered (2026-11-09, design `033` `APPROVED` 2026-11-05, built):** the sibling slice shipped
> the session cookie at all four completion points, the cookie→session `Resolver`, the
> `handleAccount` surface (`/account`, `/account/authenticator`, `/account/backup-codes`) and the
> B6/B7 cards — so S4 (`032e`) extends a working account surface. `033` §8 Q9 scoped the fourth
> cookie site (SAML IdP-initiated) into the build, and `033` D23 widened
> `directory/contract.CredentialVerifier` with `VerifyPasswordForSubject` for `/reauth`.

**Q3 — `mfa.remember_seconds` (O4/D4).** Register the 8th key now (R2.1 lists it) even though
nothing can enforce remember-device yet — or defer the key until its enforcement slice?
**Recommended: B — defer.** An unenforced key is dead config (rule 10 / grill P4); remembering a
device needs the session cookie that S4/M2.7 is bringing.

> **Answered by the user: A — register all 8 keys now (2026-10-31).** `mfa.remember_seconds`
> (default 28800 = 8 h, range 0..604800) ships as a **registry row + validator only** — `Policy`
> does not carry it and `FromEffective` does not decode it until the remember-device enforcement
> slice (the sibling session-bootstrap design, D11), so no dead field/dead decode ships. **D4
> amended; §1 I3, U4/U5 updated.**
>
> **Enforcement delivered (2026-11-09, `033` §5.10):** `mfa.FromEffective` now decodes
> `mfa.remember_seconds` into `Policy.RememberSeconds`, A4's opt-in issues the HMAC remember cookie
> (only when the checkbox is ticked **and** `remember_seconds > 0`), and the challenge interposition
> skips ahead when the cookie verifies — enrolment (`enrol_totp`) is never skipped, and the
> remembered login stays AAL1/`amr=["pwd"]`. `0` disables issue **and** accept.

**Q4 — ACR vocabulary (O10/D10).** Publish `urn:asmita:acr:pwd` / `urn:asmita:acr:mfa` (computed
from achieved AAL, flows path only) — or keep `acr=""` until M2.7's unification?
**Recommended: A — publish now.** `032c` explicitly assigned this to `032d`
(`consent.go:140`); honest two-value vocabulary lets RPs distinguish AAL2 logins immediately, and
M2.7 extends it to the other paths.

> **Answered by the user: A — publish both constants now (2026-10-31).** D10 stands as written;
> the flows `finalize` path computes ACR from achieved AAL (1 ⇒ `urn:asmita:acr:pwd`,
> 2 ⇒ `urn:asmita:acr:mfa`); webauthn/SAML direct-authorize paths keep their existing values until
> M2.7 (§7 R6).

---

## 9. Self-grill (round 1 — `design-grill` answers 1–17 + §2b failure-mode probes)

*(Filled after the draft — see §10 for the independent round.)*

**Restate (≤5 lines):** Goal: make tenant MFA policy real — correct schema, registered keys, and
an A4/A9/A10 challenge-enrolment machine on the `032c` step machine. Non-goals: B6/B7, remember-
device, events, step-up, registration sequencing (S4). Contract: no events/openapi; two MFA tables
corrected + one CHECK extended; one new narrow `flows.Deps.MFA` seam. Extension surface: per-tenant
`mfa.*` keys (config, not code) + `spi.PasswordHasher` for the backup-code KDF; the seam itself is
sealed with reason (one MFA mechanism today).

1. **Simplest version:** the six §1 items are the floor — cut A10's placeholder (O12-B) or the QR
   (O8-B) only by deviating from approved wireframes; `Enforcer`/`PolicyReader`/SHA-256 helpers/
   `Delete*` store ops are *deleted*. Deletable: nothing in §1 without breaking a Done-when.
2. **Alternatives:** O1–O13 each carry ≥2 options with cost; recommendations cited above.
3. **10× break points:** backup-code verify O(count) argon2 per attempt (bounded by limiter);
   in-memory MFA limiter shares the 8192-key cap with login's — separate instance, fine; QR encode
   is per-A9a-GET (256px PNG, cheap). RLS + `tenancy.Begin` per op matches every existing store.
4. **Contracts:** events **none** (M2.7 owns the taxonomy); openapi none; db changes are local to
   authn's own schema — no cross-module read.
5. **Immutability:** audit rows append-only, written in-tx (§5.6); nothing existing becomes
   mutable; `auth_requests` only gains CHECK-allowed values.
6. **Tenancy:** both tables carry `tenant_id` + `region`; every statement specified under
   `tenancy.Begin` (§5.6) — see P1.
7. **PEP/PDP:** N/A (authn path). Deny-closed analogues: nil seam ⇒ 500, `required&&!enabled` ⇒
   500, store error ⇒ 500 — never "skip MFA", never "verified".
8. **Secrets/PII:** TOTP secret sealed with the existing master key (env-only — no new secret);
   codes shown once, hashed at rest; audit payloads metadata-only; identifier appears in pages
   that already render it.
9. **Other service's DB:** no — authn's own tables only; subjects are opaque strings (rule 2).
10. **One tx:** mutations + their audit row share the tx (store methods); challenge verify has no
    mutation → single audit-only tx (documented); no outbox rows in this slice (M2.7).
11. **Layout:** no new module; new package file inside `internal/mfa`; new dep logged in §5.
12. **SPI:** `flows.Deps.MFA` interface + default impl `*mfa.Service` (no registry — explicitly
    sealed: one mechanism today, extract at second use; rule 10). `spi.DefaultHasher` is the
    registry-backed seam for the KDF.
13. **Dependencies:** `skip2/go-qrcode` — stdlib has no QR encoder; single-purpose, MIT, zero
    transitive deps; everything else already in tree (`pquerna/otp`).
14. **Minimal diff:** rewritten files ≤ the size they replace (policy/store/postgres/backupcodes
    are dead-code rewrites); additions = one service file, one flows file, three page types, three
    templates, one migration pair. Deletions: `Enforcer`, `PolicyReader`, SHA-256 helpers,
    `VerifyWithWindow`, old store ops.
15. **Demo/rollback:** I6+I8 + `make check`/`make test-integration`; rollback §7.
16. **Task:** M2.4 *Done when* "policy enforced; TOTP verify + backup codes" — §0.3.
17. **Extensiveness:** the implementer receives verbatim DDL, every signature, route table, copy
    rules, audit actions and 49 test assertions. Items that would have been guesses are pinned:
    which store methods exist (six, named), limiter sizing, `stepRoute` table, ACR constants,
    issuer fallback chain, manual-key grouping, `000010` down-mapping, seeding (test hasher via
    `spi.RegisterHasher`). Remaining build-time lookups are *existing-code references*, not design
    decisions (e.g. the exact `cfg.SigningKeyMaster` site in `authn.go`; the `ui.js` copy/download
    hooks are pinned as of the M5 fix, §5.12).

**Failure-mode probes:**

- **P1 — Tenancy/RLS trace: PASS.** Every SQL statement in §4/§5 executes inside
  `tenancy.Begin(ctx, pool, t)` (`SET LOCAL app.tenant_id/region`), including the audit-only verify
  tx (service holds the pool and uses the same Begin). The bare-`pool.Begin` defect of the old
  `postgres.go` is the explicit target of D-store rewrite; I4/I5 prove it live. The `000010` DO-block
  and grants run as the migration owner (superuser/asmita) — outside RLS by design (DDL, not DML).
- **P2 — Branch-equivalence: PASS (with documented asymmetries).** (a) A4 wrong-code vs
  empty-code vs exhausted-backup vs no-secret → **one** sentinel `ErrFactorRejected`, one copy
  path, one attempts++ — no text/branch oracle. (b) *No-secret* timing: unreachable as an oracle —
  `/mfa` is only enterable when `HasVerifiedSecret` was true at A2, and no deletion surface exists
  in S3 (S4's B6 will reintroduce it; noted there). (c) *Backup exhausted* (0 hashes → immediate
  return) vs N hashes (argon2 work) is a timing difference revealing only "codes remain", low
  value to an attacker who already holds the password and is rate-limited; documented rather than
  equalized with dummy work (cost > benefit). (d) `BeginEnrolment` found/miss both perform a
  write-or-reuse and return the same shapes.
- **P3 — Error taxonomy: PASS *(round 2: FAIL — M1; see §10)***. `ErrFactorRejected` (uniform authn sentinel) mapped to generic
  copy + attempts (U10–U12, U23–U26 pin it); `ErrNotFound`/`ErrCodeUsed` are store-internal,
  never surfaced raw; all infra errors non-sentinel → 500; no secret/code/hash in any error or
  payload (U11 asserts); `Retry-After` set only on 429.
- **P4 — Call sites & test feasibility: PASS (one amendment) *(round 2: FAIL — N1/N2/N3/N5/N7/M5;
  see §10)***. Every seam method has exactly one
  named caller (§5.9); `HasBackupCodes` was added as seam method 6 with its single A10 caller —
  §1 I6, O13 and §5.7 now all say six methods; each U/I assertion references members defined in
  §5. `now`-field: flagged *omit if
  unused* rather than ship a dead member. Tests need no new build tags beyond `-tags=integration`
  and `spi.RegisterHasher` seeding (already how `libs/spi` tests work).
- **P5 — Read/write validation symmetry: PASS.** `FromEffective`'s default-keep runs identically
  on every read (no write-time-only path exists — validation happens at registry write via
  `Validate`, decode defaults at read; the two layers agree by construction: U1–U5 pin both).
  `NormalizeBackupCode` runs on every verify (write side stores hashes of normalised input — U9).
- **P6 — Reconciliation: PASS (by construction — new doc).** Cross-references checked while
  drafting: `consent.go:140`'s `032d` promise is fulfilled (D10); `opstorage/signin.go:25-27`
  deferral discharged; `032c` §9 F9 satisfied; `000009` CHECK quoted from the file, not memory;
  `MILESTONES.md` S3 line is quoted in §0.3 and amended *by user decision* only (§8 Q2)
  *(round 2/user: Q2 answered "build the gap via sibling design" — the line is now **not**
  amended; see the §8 answer record and D11)*.

**Self-grill verdict:** **APPROVED WITH CHANGES** — findings applied before round 2:
**F1 (MAJOR)** — §5.7 said "5 methods" but A10's refresh state needs a read (`HasBackupCodes`):
seam widened to **six** methods with its single caller named (P4); §1 I6/D13 text updated.
**F2 (MINOR)** — `VerifyWithWindow` deletion needed its caller check: `grep` shows no external
caller (only `totp.go`), deletion safe; stated in §5.3.
**F3 (MINOR)** — `mfaRetryAfter` had no value: pinned to `"300"` (§5.9/§5.11).
**F4 (MINOR)** — A4 empty-submit handling was ambiguous (skip vs fail): pinned to uniform failed
attempt (§5.9, U24).
**F5 (MINOR)** — A10's "POST→200 with plaintext" broke the blanket D5-PRG rule: explicitly
carved out with rationale (display-once) in §5.9.
**F6 (NIT)** — `authn.mfa.verified` audit for the stateless TOTP path lacked a transaction home:
specified audit-only tx via service pool (§5.7).

---

## 10. Independent critic (round 2 — `design-critic`)

Run after the self-grill (§9) corrections were in the doc. Generator ≠ evaluator; every finding
quote-backed against the doc and (where claimed) spot-verified against the tree by the author
before application.

**Verdict: `APPROVED WITH CHANGES`** — 5 MAJOR, 7 MINOR, 3 NIT. Probes P1/P2/P5/P6 PASS; P3 and
P4 FAILED on findings M1 and N1/N2/N3/N7/M5 respectively — both probe records in §9 (round 1)
are superseded by this round's dispositions.

| # | Sev | Finding (doc quote) | Disposition |
|---|---|---|---|
| M1 | MAJOR | `eff, _ := tenantconfig.EffectiveFromContext(r.Context())` (§5.8, then line 716) discards `ok` — a config-outage (`confres/resolver.go:58-60` leaves ctx unset) silently decodes as `FromEffective` zero ⇒ **MFA off: fail-open**, the doc's own §0.3(a) top risk | **Applied.** `eff, ok :=` + `!ok` ⇒ log + terminal 500 (§5.8); service reads branch the same way, `!ok` ⇒ non-sentinel error (§5.7); new **D14** in §3; new **U30** |
| M2 | MAJOR | the three POST handlers (then §5.9) spec'd no `sameOrigin` — unlike `loginPOST`/`consentPOST` (032c D6), leaving the A10 POSTs cookie-CSRF-able (package has no token defence) | **Applied.** `sameOrigin(r)` 403 as first statement of all three POSTs, before limiter/state load (§5.9 prologue); pinned in **U31** |
| M3 | MAJOR | `loginGET`'s switch (`signin.go:68-87`) falls into `default: terminalErrorNoExit(404)` for `mfa`/`enrol_*` — returning users dead-end on a live row, the `032c` §8 Q7 loop class | **Applied.** unknown-step branch routes through `h.redirectToStep(w, r, st)`; D21 credential guard kept (§5.8); pinned in **U32** |
| M4 | MAJOR | A10's first **GET** called `IssueBackupCodes` — a mutating GET (violates `signin.go:63` doctrine) with a TOCTOU: two racing GETs, the replace kills the first tab's displayed set ⇒ **dead recovery codes** | **Applied (option b).** generation moved to explicit `POST action=generate`; GET = pure read (`HasBackupCodes`) rendering generate-empty-state or placeholder; single `BackupCodesPage` with `Issued` discriminator; D12 amended; residual double-submit race → new **§7 R9**; wireframe deviation (one Generate click) → §13 `021b` annotation; **U26** rewritten, **I7** updated |
| M5 | MAJOR | Copy/Download in `backup-codes.html` were hedged ("if no such API exists… check `ui.js` at build") — not an implementation-ready spec | **Applied.** Copy = existing `data-a-copy`/`data-a-copy-text` hooks (`ui.js:164-170`) + `CodesText` field; Download = the one new `ui.js` hook (`data-a-download-text`/`-filename`, Blob + object URL, Trusted-Types-safe, gallery + static-test coverage), with a hide-and-annotate fallback (§5.12); **U35** |
| N1 | MINOR | `st.AuthTimeOrNow()` — no such method; `SignInStep` fields are pointers (`opstorage/signin.go:53-59`) | **Applied.** inline `finalize` fallback (`consent.go:136-139` pattern) + `SignInStep{Attempts: &attempts, LastError: &errMsg}` (§5.9) |
| N2 | MINOR | `BackupCodesPlaceholderPage` referenced but never defined (§5.12 lists one type) | **Applied.** single `BackupCodesPage` + `Issued` discriminator (M4) |
| N3 | MINOR | §5.9 renders `Hint` but `MFAChallengePage` has no such field | **Applied.** `Hint string` added (§5.12) |
| N4 | MINOR | `totp.ValidateCustom(cfg.Period, cfg.Digits, alg, now, secret, code)` — wrong argument order/shape vs the real API (already used at `totp.go:62-68`) | **Applied.** real signature `ValidateCustom(code, secret, time.Now(), ValidateOpts{…})` (§5.3) |
| N5 | MINOR | `021b` A9a shows `[Copy]` beside the key and A9b an alternate link — neither spec'd | **Applied (as affordances, not annotations).** A9a Copy button via existing `data-a-copy` hooks (§5.12); A9b `Alternate Link` "Use a different method" → reenter (target exists, `signin.go:62-64`) (§5.9/§5.12) |
| N6 | MINOR | no render test for the three new page defines (S1b pattern) | **Applied.** **U33/U34/U35** (`ui.Render` + key-token assertions) |
| N7 | MINOR | `ErrFactorJECTED` typo (U10) | **Applied.** `ErrFactorRejected` |
| S1 | NIT | STRUCTURE rule numbering drift: tenancy is rule **8** (not 4); idempotency 11; events 4 | **Applied.** §0.1 #4 → rule 8/8; §1 inherited constraints → "rules 8/11" |
| S2 | NIT | citation drift: `consent.go:141`→**140**, `mount.go:107`→**108**, `signin.go:212-215`→**219-222**, `webauthn/policy.go:26-35`→**26-36**, `Makefile:46`→**47-49** (authn migrate at 49), U28 "8 paths"→**10**, §5.2 const block missing the `tenantconfig.Key` type | **Applied.** all seven verified against the tree first, then fixed (the A9b reenter citation was re-pointed to its true home, `signin.go:62-64`) |
| S3 | NIT | `rand.Read(b)` error discarded in §5.4 (a failed read silently weakens the code space) | **Applied.** `if _, err := rand.Read(b); err != nil { return nil, err }` |

**Areas verified clean by the critic (no findings):** the `000004`-correction/`000010` DDL pair
(idempotency, down-migration safety, CHECK mapping), the keystore `Seal`/`Open` reuse, the
argon2 backup-code design, the 7-key registry as then drafted (validators/defaults, no collision with
`mfa.passkey.uv`), tenancy/RLS coverage of every store statement under `tenancy.Begin`, the
in-tx audit payload discipline (no codes/secrets), the `skip2/go-qrcode` justification, §7
honesty, and §8 recommendations. The B6/B7→S4 deferral reasoning (Q2) was checked against M2.4's
*Done when* and the reopen order and found sound.

**Author spot-verification:** every code-evidence claim above (M1 `resolver.go:58-60` +
`EffectiveFromContext` two-value signature; M2 `sameOrigin` at `signin.go:350`; M3 the `default`
dead-end; M4 the doctrine comment at `signin.go:63`; N1 `consent.go:137` + pointer fields; N4
`totp.go:62-68`; S1/S2 rule numbers and line numbers) was re-checked against the tree before
application — all confirmed.

---

## 11. Verify record (mandatory before close)

**Verified 2026-11-03**, after the §12 critic corrections (build + corrections in one tree — the
numbers below are post-correction):

| Command | Exit |
|---|---|
| `PATH="$PATH:$(go env GOPATH)/bin" make check` | **0** |
| `DATABASE_URL=… TENANT_DATABASE_URL=… SYSTEM_DATABASE_URL=… make test-integration` | **0** — every module `ok`, no `FAIL` |
| `make docs-links` | **0** — 482 links (class L 193, class C 289) |

**Test proofs.**

- Unit: **U1–U35** green — `modules/authn/internal/mfa` (service/store/policy/totp/backupcodes),
  `modules/authn/internal/flows` (U17–U32), `libs/ui` (U33–U35).
- Integration: **I1–I14** green — `cmd/asmita` `go test -tags=integration -run 'TestMFA'`
  (`ok`, ≈5 s) + `modules/authn/internal/mfa` (I4/I5/I10a) + migration replay (I1–I3).
- **I6 done-when:** authorize → A1 → A2 → A4 → TOTP → consent → callback with
  `auth_requests.amr = {pwd,otp}`, `aal = 2`, and `acr = urn:asmita:acr:mfa` in the id_token
  claims (D10/Q4=A — `auth_requests` carries `aal`; the session value lives on `sessions.acr`).
- **I8 done-when:** backup login driven through the **rendered form** (mapping below).

**Readings recorded here (they differ from the §6 wording):**

- **I11 `source='authn.mfa'`** — `audit.audit_log` has **no `source` column** (only `outbox` does)
  and `RecordAudit` does not persist `Entry.Source`. The assertion maps to: exact
  `payload = $3::jsonb` equality for the three actions
  (`authn.mfa.{verified,enrolled,backup_codes_issued}`) + an `action LIKE 'authn.mfa.%'` scan,
  payload free of codes/secrets — no `source` predicate, no manual 8-digit key.
- **I8 through the form** — the backup view is GET-fetched and its `<form action>` extracted
  (`backupForm` asserts the label, both hidden inputs, `maxlength="9"`, `pattern="[0-9-]*"` and
  the view toggle) **before** the TOTP row is deleted (after the delete, a required-policy
  GET `/mfa` 303s to enrolment); every POST is exactly what the page sends.
- **Config seeds are scalar JSON** — `{"mfa.required":"required"}` ·
  `{"mfa.required":"required","mfa.backup_codes.count":2}` ·
  `{"mfa.required":"required","mfa.totp.enabled":false}`: the registry decoders are
  `DecodeString`/`DecodeInt`/`DecodeBool`, so array values fail resolution ⇒ no `Effective` on
  the ctx ⇒ `errNoTenantPolicy` ⇒ authorize 400 (never "MFA off").
- **Shared-limiter accounting** — `enrolMFA` spends 4 hits (A9b ×2, A10 ×2); I12 loops until 429
  (`Retry-After: 300`, `attempts == allowed`, step unchanged); I8 seeds
  `mfa.backup_codes.count:2` so 4 + 5 = 9 ≤ 10 stays inside the window.
- **Test hasher** — tests register a real argon2id hasher (`golang.org/x/crypto/argon2`, cheap
  params) via `spi.RegisterHasher("argon2id", …)`; the **production** registration is proven by
  I10 (the stored `code_hash` over HTTP-enrolled rows carries the `$argon2` PHC prefix).

**Deviations from the design text — build-time (a)–(e), §12-dispositioned (f)–(g):**

- **(a)** `ui.BackupCodesPage` has no `DoneURL`/`RegenURL` — the placeholder template hardcodes
  both POST buttons against the single `Action`.
- **(b)** `ui.QR.Src` is `template.URL` — html/template rewrites a `data:` URI carried as a
  plain string to `#ZgotmplZ` (recorded in `libs/ui/README.md`).
- **(c)** `mfa.NewService(…, log *slog.Logger)` — a nil logger falls back to `slog.Default()`.
- **(d)** the store's tx seam is the unexported `beginTx` (no exported injection point).
- **(e)** no `now func()` (grill P4) — every timestamp comes from Postgres.
- **(f) A7** — GET `/mfa`'s defensive required-unenrolled branch patches `step`
  (`patchStepRedirect`) before its 303 `/register/mfa`; the design text says a plain 303, but
  without the patch that redirect loops through `mfaPrologue`'s step mismatch. Unreachable in
  live flows (A2 interposes the unenrolled subject at A2); reachable only from test-seeded rows.
- **(g) A9** — `SaveTOTP` (the pending, unverified secret row) writes no in-tx audit: a declared
  rule-3 exception. The user-visible mutation is ConfirmEnrolment, whose `authn.mfa.enrolled`
  shares the verify tx; auditing the pending insert would double-count enrolment.

---

## 12. Implementation critic (post-build — `implementation-critic`)

**Verdict: REWORK** (round 1, 2026-11-03; attempts 1–2 failed on provider usage limits, attempt 3
completed). Every finding below is applied or dispositioned; the tree was re-verified after the
corrections (§11).

| # | Sev | Finding | Disposition |
|---|---|---|---|
| A1 | BLOCKER | Backup mode unreachable through the shipped UI: `mfa-challenge.html` emitted none of §5.12's hidden `authRequestID`/`mode` inputs, the handlers read `PostFormValue("mode")` (body-only) while `mode` travelled only in the form action's query, the render's view switch (`PostFormValue` on a GET) never fired, and the backup view's toggle linked back to itself (`RawQuery` still carried `mode=backup`) | **Fixed** — `MFAChallengePage.AuthRequestID`/`Mode` + both hidden inputs; handlers read `r.FormValue("mode")` (query+body); new `withMode` helper builds the toggle/backup links, and the mode is normalised so A9b can never enter backup mode. New proofs: U24 backup GET (label/toggle/hidden inputs/input attrs/action), U24 POST mode table (hidden-input body carrier **and** query carrier), U33 hidden-input assertions, I8 driven through the rendered form |
| A2 | should-fix | A10 `done` without `ack` re-rendered with **no** error summary (§5.9/U26) — and the re-render always lands on the issued placeholder, which had neither the checkbox nor a summary slot, so the D29 error would name a checkbox that isn't there and placeholder-`Done` could never succeed | **Fixed** — `renderBackupCodes` takes a `summary`; the issued state carries the ack checkbox + summary slot (021b A10's mandatory gate now holds in every state that offers `Done`); copy Heading "Confirm your codes" / "Tick the box to confirm you saved your codes."; asserted in test |
| A3 | should-fix | U27 vacuous — the fake dropped the `acr` argument, so nothing proved the row-written value | **Fixed** — fake captures `acr`; U27 asserts `urn:asmita:acr:pwd` / `urn:asmita:acr:mfa` |
| A4 | nit | Redundant nil-seam checks after `mfaPrologue` (which already 500s on `MFA == nil`) | **Fixed** — dropped in `handleMFA` GET, `handleEnrolTOTP`, `handleEnrolCodes` |
| A5 | nit | `renderMFAChallenge`'s `fieldErr` parameter passed the literal `""` at every call site | **Fixed** — parameter dropped (the copy lives in the Summary) |
| A6 | nit | `tenant` shadowed by a second `TenantFromContext` fetch in `enrolCodesPOST`'s done branch | **Fixed** — inner fetch removed |
| A7 | nit | GET `/mfa` writes `auth_requests.step` (`patchStepRedirect`) — a GET mutation the design text doesn't specify | **Kept + declared** (§11 (f)) — without the patch the defensive branch loops through the step mismatch; unreachable in live flows (A2 interposes) |
| A8 | nit | Dead symbols `DefaultConfig` + `ErrInvalidCode` (zero callers) | **Fixed** — deleted (with the now-unused `errors` import) |
| A9 | nit | `SaveTOTP` has no in-tx audit (rule 3) | **Declared exception** (§11 (g)) — pending-row insert; `authn.mfa.enrolled` fires at ConfirmEnrolment |
| A10 | should-fix | U28's POST dispatch untested (the table's `calls` field never wired); I11's `source='authn.mfa'` unprovable | **Fixed** — U28 rewritten with three POST rows + call-count assertions; I11's `source` maps to payload equality + `action LIKE 'authn.mfa.%'` because `audit_log` has no `source` column (mapping recorded §11) |
| B1 | docs | `modules/authn/README.md` not updated | **Applied** — migrations → `000010`, A4/A9/A10 routes, `MFA`/`MFALimiter` seams, `mfa.*` keys, MFA audit table, MFA invariants, "Where things live" rows |
| B2 | docs | `libs/ui/README.md` not updated | **Applied** — three page types, three templates, `a-qr` / `template.URL` gotcha |
| B3 | docs | `021a`/`021b` UX annotations missing (skip-link R4; A10 generate-first M4; A9a Copy; A9b alternate) | **Applied** — one note in `021a` §A4, two in `021b` (the A9 pair, A10) |
| B4 | docs | §11 empty; I8 must be re-proven through the rendered form | **Applied** — §11 filled; I8 drives the extracted `<form action>` |

**Self-found during the correction pass (not in the critic's list):**

- **O6/D6 display format** — the build emitted plain `11111111` while D6/O6=A mandate the
  wireframe's `dddd-dddd`. `GenerateBackupCodes` now returns the hyphen-grouped display (the hash
  stays over the digits; `NormalizeBackupCode` strips the hyphen on input); U9/U16 and the
  `codesRe` extraction updated (`\d{4}-\d{4}`).
- **Backup input attrs** — the shared `a-otp` rendered `maxlength="6"` + `pattern="[0-9]*"` in
  backup mode: an 8-digit code could neither be typed nor pasted (a second UI-unreachable factor,
  a sibling of A1). `ui.OTP` gained `Pattern` (default `[0-9]*` — existing renders byte-identical);
  backup mode renders `maxlength="9"` + `pattern="[0-9-]*"`; asserted in U24 and I8.

---

## 13. Same-change docs

| Doc | Change |
|---|---|
| `modules/authn/README.md` | M2.4 rows: policy keys, A4/A9/A10 routes, `mfa.Service` seam, corrected schema, limiter |
| `libs/ui/README.md` | three new page types + templates + `a-qr` data-URI usage |
| `docs/STRUCTURE.md` §5 | `skip2/go-qrcode` justification row (D8) |
| `MILESTONES.md` | **no S3 line edit** (§8 Q2 user decision: B6/B7 stay in the line, delivered via a new sibling session-bootstrap design/slice — D11); status note when closed; a new task row/design for the sibling slice is added by the user's call at that point |
| `docs/designs/UX-design/021a` | A4 note: skip-link branch has no render condition under `off|required` (R4) — annotation only, wireframe unchanged |
| `libs/ui/static/ui.js` | the one new hook: `data-a-download-text`/`data-a-download-filename` (Blob download, ~12 lines; gallery + static-test coverage) — critic M5 |
| `docs/designs/UX-design/021b` | three annotations (R4 pattern, wireframes unchanged): **A10** first visit shows a Generate button before the grid (M4, the no-mutating-GET doctrine cost); **A9a** Copy button beside the setup key (N5a — exists in the wireframe, now implemented); **A9b** "Use a different method" alternate link (N5b — exists in the wireframe, now implemented) |
| **A10 `done` coherence (applied by `033`, 2026-11-09)** | `POST /register/backup-codes action=done` **and** the new B7 `action=done` both persist `AckBackupCodes` (`backup_codes.acknowledged_at`, migration `000011`) instead of only flipping presentation state — the "saved" status is now readable by B7 (`033` D17, §8 Q5-A). The ack still writes **no** audit row (presentation state). |
| HTML companion | `032d-mfa.html` regenerated with this doc (ad-hoc, `html-artifact` skill) |
