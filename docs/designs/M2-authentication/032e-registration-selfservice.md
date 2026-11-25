# 032e — Registration, attribute collection & the self-service account centre (S4)

> **Status**: `APPROVED` — **user, 2026-11-12**. Both grill rounds are recorded (self-grill +
> independent `design-critic`), and every open question in this set is answered.
> **Parent**: [`032-authn-flows-rework.md`](032-authn-flows-rework.md) — slice **S4**, row 60 of §2.
> **Type**: implementation design · **Part**: 3 (`M2`), reopened M2.4/M2.5 · **Owner**: `M2.5`
> **Research**: [`2026-11-10-technical-registration-selfservice.md`](../../research/2026-11-10-technical-registration-selfservice.md)
> (4 axes; F1.1–F4.7 / R1.1–R4.4) — the cited authority for every non-obvious claim below.
> **Predecessors**: `032a` (identity seams) · `032b` (`libs/ui`) · `032c` (sign-in) · `032d` (TOTP)
> · `033` (session bootstrap) — all `APPROVED`/built.

## Sub-designs (read the index first — shared decisions live here)

| Doc | Bounded concern | Deliverable |
| --- | --- | --- |
| [`032ea-seams-registration.md`](032ea-seams-registration.md) | Cross-module seams + registration + attribute collection | `directory/contract` `AttributeSchema` + `UserWriter`, the shared create/update spine, `GET/POST /register` + `/register/profile` (A6/A7) with auto sign-in at A6, the schema→form mapping (composed from **existing** `libs/ui` parts — no new component, no `020b` amendment) |
| [`032eb-recovery.md`](032eb-recovery.md) | Account recovery (A11/A12) | `Notifier` SPI (log-sink default + SMTP), `authn.recovery_codes`, `/recover` request + verify/reset, Mailpit dev container |
| [`032ec-account-centre.md`](032ec-account-centre.md) | The **identity** surfaces of `/account` — B1–B5 | B1 identity line + profile card, B2 profile (schema form), B3 password, B4 identifiers (verify-before-change), B5 passkeys |
| [`032ed-sessions-danger.md`](032ed-sessions-danger.md) | The **session & lifecycle** surfaces — B8–B10, A13–A16 | B8 sessions, B9 connected apps, B10 Deactivate, the A13 step-up titles, full A14 logout, A15/A16 error + session-expired, the nav append |

**Build order**: `032ea` → (`032eb` ∥ `032ec`) → `032ed`. Both first-wave successors consume
`032ea`'s `UserWriter.SetPassword`; `032eb` and `032ec` are otherwise independent. `032ed` consumes
`032ec` only for the nav list it appends to (it can be built in parallel if the nav row is
merged first). Split decided by the user 2026-11-11 — twice: Q7 (index + three sub-designs), then
Q10 (the third was too large at ~12 surfaces across two dependency clusters, so it became
`032ec` + `032ed`). AGENTS.md 2026-10-16 directive: decide the split *before* grilling.

---

## 0. Why we're building this

### Problem statement

M2.5's own *Done when* — **"flows collect profile attributes per schema; validation rejections are
server-side and safe"** — is unmet, and nothing in the repo can currently meet it. `registerSubmit`
answers `501 not_implemented` (`modules/authn/internal/flows/handler.go:153-161`) and the GET
handler discards the schema bytes it fetched — `_ = schemaBytes` beside its own
`TODO: parse schema for form rendering` (`handler.go:131-139`); `handleRecover` is a terminal error page
(`handler.go:163-167`); the `AttributeSchemaReader` behind the registration form is an interface
with **no implementation anywhere** (`modules/authn/internal/flows/interfaces.go:17-19`); and
`directory/contract` exposes **no writer seam at all** — only `CreateUserRequest` as a DTO
(`modules/directory/contract/dto.go:23-30`) — so authn cannot create a user across the module
boundary at all. The account centre `033` opened (`/account`, `/account/authenticator`,
`/account/backup-codes`) has no profile, password, identifier, session, grant or danger-zone pages
behind it, and `accountNavItems()`'s caller carries an explicit *"032e appends"* comment
(`modules/authn/internal/flows/account.go:45`; the list itself is `account.go:59-65`). Ten sensitive-action constants already exist for
step-up with two titles filled in and the rest annotated *"032e appends"*
(`modules/authn/internal/flows/stepup.go:34-40`; the ten constants are `stepup.go:17-26`). The pieces are staged and waiting; the slice that
finishes them does not exist.

### Value

This is the slice that **delivers M2.5**. It converts five separate stubs into working surfaces —
registration that collects the tenant's declared attributes with the server as the only authority,
recovery a user can actually complete, and an account centre where a user can see and change their
own profile, password, identifiers, sessions and connected apps — which is the user story Part 3's
proof gate names ("registration collects attributes per schema"). It also retires four carry-forwards
in one change: the `032a` §8 Q1 verified-identifier key, the `033` §1.2 `WithCurrentSessionID`
wiring, the A13 step-up set extension, and the `032c` §8 Q7 `A-err`/`next` surface. M2.5 → `[x]`
unblocks the user-set reopen order **M2.7 → M2.8**.

### Criticality & priority

Blast radius if built wrong: a `UserWriter` that does not create user + identifiers + credentials +
attributes + outbox + audit in **one** directory transaction produces partial identities and breaks
STRUCTURE rules 2/3; a profile editor that could reach `app_metadata` would let a self-service user
write their own authorization data, defeating the M1.3 trust split; a recovery flow that echoed
per-account state would be an enumeration oracle on the front door; and a seam that returned the
compiled schema would push `*regexp.Regexp` and the spec document across a module boundary M1.3
forbids (`attributeschema/types.go:84-97`). **Priority: this is the last slice of the blocking spine
for Part 3.**

**Task id + Depends → Done when** (restated from `MILESTONES.md`):
> **`M2.5`** · *Depends* `UX.6`, `1.3`, `2.2` → *Done when* **"flows collect profile attributes per
> schema; validation rejections are server-side and safe."**

Its sibling row **`M2.4`** (*Depends* `2.1` → *Done when* "policy enforced; TOTP verify + backup
codes") is `[~]` because `032d` closed the TOTP mechanics but the policy key set and the challenge
wiring land across `032d`/`033`/`032e`; both rows close together when this slice verifies. The
reopened order was set by the user 2026-10-22: **finish M2.4 + M2.5 → M2.7 → M2.8**.

---

## 1. Scope

### In scope (the whole of `032e`, delivered as four sub-designs)

1. Two `directory/contract` seams — `AttributeSchema` (render + validate) and `UserWriter`
   (create/profile/password) — plus the shared directory-internal spine they hang off.
2. **A6** `GET/POST /register`, **A7** `GET/POST /register/profile` and **A8**
   `GET/POST /register/passkey`: staged registration, schema-driven attribute collection,
   server-side validation as the only authority, uniform non-enumerating responses, and the
   passkey stage **A8 — added to scope by §8 Q2's follow-up answer (2026-11-11)**. A8 was absent
   from this list and `021b`'s header assigns it to M2.3 (closed without it); it is the missing
   sibling of the already-built `/register/mfa` and `/register/backup-codes`
   (`flows/signin.go:319-329`) and the only wireframe-faithful home for the passkey ceremony
   (`021b:316` places it after A7).
3. **A11** `GET/POST /recover` and **A12** the verify/reset screen: the `Notifier` SPI with a
   log-sink default and an SMTP implementation, the `authn.recovery_codes` store, rate limiting,
   one-time HMAC'd codes.
4. **B1–B5** — the `/account` identity surfaces: the overview identity line, **B2** profile,
   **B3** password, **B4** identifiers (verify-before-change), **B5** passkeys.
5. **B8–B10** — sessions, connected apps, **B10 Deactivate**.
6. **A13**'s remaining step-up moments, **A14** full logout (three escalating actions),
   **A15/A16** error + session-expired.
7. The `libs/ui` schema-driven form composition (no new component, no `020b` amendment).
8. Dev-env mail container + the `STRUCTURE.md` §5 env rows for the notifier.

### Out of scope (explicitly, with where each belongs)

| Deferred | Where it belongs | Why not here |
| --- | --- | --- |
| **B10 Delete** — pending-deletion state, `restore_until`, grace key, purge job | its own design + milestone | user decision 2026-11-11; touches `M1.2`/`D017` territory recorded as unmet in `spec.md` §7. See §8 Q4. |
| **Email verification gate** on activation | the transport follow-on | user decision 2026-11-11 (Q5) — activation is immediate with `verified=false`. See §8 Q5. `032eb` builds the transport this gate will need, but gates nothing on it. |
| **M3.4** attribute-visibility policy | Part 4 | the schema's own `writable_by`/`readable_by` already authorises B2 (research F3.2). |
| **D017 per-action step-up policy key** | `D017`'s own config slice | one consumer's worth of value = speculative config (priority/scope check §2). |
| **Admin-initiated reset** (ASVS V6.4.6) | M5.1 console | the admin API already sets passwords; the *flow* is `032e`'s, the console button is not. |
| **Username input on A6** | when a tenant enables it | `021b` §A6 draws email only today; the `@` guard already exists (`032a` §8 Q3). |
| **Self-restore after Deactivate** (`022c` N7) | its own lifecycle slice (with `Delete`/`restore_until`) | **user decision 2026-11-11 — `032ed` §18 Q2 = A.** A deactivated account has no sign-in, so restoring it needs an authentication path for exactly the thing Deactivate removes; an emailed link would trust a `verified=false` identifier (D-E5) to resurrect a disabled account — a harder risk class than recovery mail. Admin re-enable ships at M5.1; `032ed` §8's copy states it plainly. |
| **RP-initiated logout interstitial** (`033` §7.2 L2, `021c` §A14 full) | its own slice (no milestone row owns it yet) | **user decision 2026-11-11 — `032ed` §18 Q1 = A.** Deferring costs only hygiene: `zitadel/oidc` already terminates the session, so the stale cookie is rejected server-side and swept at the next `/logout` (`033` D19). Building it here would mean either duplicating the engine's `post_logout_redirect_uri` allow-list (an open-redirect control in two places) or adding a seam *and* intercepting an engine-mounted endpoint. **The safe shape when it ships: seam reuse only, never a second implementation.** |
| **Enforcement of `authn.login.require_verified_identifier`** — the login gate that *consumes* the key `032ea` §7 registers | a follow-up login-gate slice (no milestone row owns it yet) | Registering the key retires the `032a` §8 Q1 carry-forward ("lands with `032e`"), but the *gate* that reads it does not exist in this set — `032ec` only records why it was not built here (§14 C5). Default `false`, so nothing behaves differently today. Recorded here so the key is never mistaken for a shipped control. |

### Priority & scope check (AGENTS.md, run before starting)

Class: **product** — it delivers domain capability a user consumes, and it is required by the
current part's proof gate (*Done when* above) ⇒ **now**. Infra touched is only the dev mail
container, which is *required* to demonstrate `A-recovery`'s round-trip ⇒ **now, slim** (one
service, `redis`-style dev-only posture). The purge job is infra **not** required here ⇒ **defer**
to the milestone that owns `M1.2`/`D017`. Overlap check: no later milestone owns registration or
the account centre.

---

## 2. Shared decisions (binding on all four sub-designs)

These are decided once here; the sub-designs cite them rather than re-argue them.

| # | Decision | Evidence / origin |
| --- | --- | --- |
| **D-E1** | **The directory owns every self-service write.** Profile, password, identifier, lifecycle and attribute operations reach the data only through a `directory/contract` seam. authn never opens a directory store. | Extends D-S1 (user 2026-10-22); STRUCTURE rules 2/5 |
| **D-E2** | **The compiled schema never crosses the boundary.** `AttributeSchema.Fields` returns a *rendering projection* (`FieldDescriptor` — plain data, pattern as display text only); `AttributeSchema.Validate` is the **only** validation authority and runs directory-side. The spec document and `*regexp.Regexp` stay internal. | research F2.3 (`attributeschema/types.go:84-97`), sharpens R4.4 |
| **D-E3** | **One shared create/update spine.** `httpapi.createUser` and `contract.UserWriter` call the same directory-internal sequence; they differ only in which fields are accepted, what `verified` is passed, and the audit actor. | research F2.5 (`httpapi/users.go:23-99` already runs the full one-tx sequence) |
| **D-E4** | **Self-service structurally cannot write `app_metadata`.** No self-service request type carries the field. The M1.3 trust split is enforced by the signature, not by filtering in a handler. | research F2.6; kratos `MetadataAdmin` precedent (`identity.go:134`) |
| **D-E5** | **Registration activates immediately; identifiers insert `verified=false`.** The `021b` §A6/§A7 verify-before-activate gate is **deferred** (§8 Q1). The `032a` §8 Q1 tenant key (`require_verified_identifier`, default `false`) registers in `032ea` so an unverified identifier still logs in by default. | user 2026-11-11; `032a` §8 Q1 |
| **D-E6** | **Uniform non-enumerating registration.** On the self-service path a duplicate address returns the same copy, status and timing as a new one — no 409. The admin API keeps `mapIdentifierErr`'s 409 (research F2.8/F2.5). | user 2026-11-11 (§8 Q2); OWASP Forgot Password; `021b` §A6 states row |
| **D-E7** | **Staged A6→A7 with the browser session as the hand-off.** A6 validates, creates the account (active, `verified=false`) **and establishes the session in the same request**, then 303s to `/register/profile`, which is session-gated like every other `/account` page. **No `authn.registration_flows` table and no migration** — the password cannot be staged server-side, so the account must be created at A6 anyway, and a session already answers "which user". Never a cookie-borne step state, never a hidden password field. Zero-attribute schema ⇒ **skip A7 entirely**, never render an empty form. | user 2026-11-11 (§8 Q3 **revised**, Q8); D-S3; `021b` §A7 states row |
| **D-E8** | **`Notifier` SPI: log-sink default, SMTP opt-in.** Two implementations, selected by env. The default sink **never prints the code or the link**. SMTP uses stdlib `net/smtp` — zero new Go dependencies. | user 2026-11-11 (§8 Q5); research F1.2/F1.3, R1.1 |
| **D-E9** | **B10 ships Deactivate only.** `active → disabled`, reversible, ends live sessions. Delete/grace/purge is out of `032e` (§8 Q4). | user 2026-11-11 |
| **D-E10** | **The step-up action set is fixed in v1** — the ten constants already in `stepup.go` — with `stepUpFreshness` as the single primitive. No per-action tenant-config key yet. | research Axis 3 Q3; `033` D12 |
| **D-E11** | **Every policy decision reads `tenantconfig.Effective`** (D-S4). New keys register in `libs/tenantconfig`'s registry in the same change that consumes them. | D-S4, G1/D4-A |

---

## 3. What each sub-design owes the others

- **`032ea`** defines `directory/contract.{AttributeSchema,UserWriter}` and the shared spine, and
  therefore lands first. It also registers the `authn.login.require_verified_identifier` key
  (`032a` §8 Q1) because D-E5 makes this slice its first producer.
- **`032eb`** consumes `UserWriter.SetPassword` (from `032ea`) for A12 and owns `Notifier` + the
  recovery store + the dev mail container.
- **`032ec`** consumes `UserWriter.{UpdateProfile,SetPassword}` and `AttributeSchema` (from
  `032ea`), defines B1–B5, and adds two `directory/contract` methods the seam does not yet carry
  (`UserWriter.AddIdentifier` / `ApplyIdentifierChange` for B4) plus `flows.Passkeys` and the
  `000013` label migration. It also consumes `PasskeyReader` + `RemoveCredential` (shipped by
  `026`) for B5.
- **`032ed`** consumes `SessionReader`/`SessionWriter`/`GlobalRevoker` (already shipped by `023`)
  and a new read-only `ClientReader` (A15); it **defines** `directory/contract.UserWriter.Deactivate`
  itself (B10) and owns the A13 title rows, full A14, A15/A16 and the final nav order. It ships
  no migration.

---

## 8. Open questions & user decisions

### 8.1 Decisions taken (user, 2026-11-11 — one at a time, each with a recommendation)

| # | Question | Answer | Consequence recorded |
| --- | --- | --- | --- |
| **Q1** | Does `032e` ship A11/A12 with no mailer? | **A — seam + log sink** → **then revised**: *"you can use mailhog container for dev env"* ⇒ **build SMTP now, mail container in dev** | `Notifier` ships log-sink default **and** `net/smtp` impl; Mailpit in compose; `STRUCTURE` §5 env rows. **A6 activation is NOT reopened** — stays immediate + `verified=false`. |
| **Q2** | Duplicate email on registration: 409 or uniform? | **uniform non-enumerating** (D-E6) | 409/`mapIdentifierErr` stays admin-only; `021b` §A6's no-hedge rationale is invalidated by Q3 ⇒ a `021b` amendment, not a silent change. |
| **Q3** | Standalone `/register` or OIDC-only? | **both** | ~~new `authn.registration_flows` table~~ — **superseded by Q8**: the hand-off rides the browser session, so no table and no migration. OIDC keeps D-S3 state on `authn.auth_requests` until finalize. |
| **Q4** | How does B10 Delete land? | **D — Deactivate only; defer Delete** | `spec.md` §5.1 `B-danger` stays **unmet**; `022c` §87/§144–150 grace+Restore moves to the deferred design; recorded as an `021b`/`022c` deviation in §12. |
| **Q5** | A6 verify-before-activate vs immediate? | **activate now, `verified=false`, defer the gate** | enumeration safety falls back to the uniform hedge (Q2); `email_verified` stays false in claims until the gate lands. |
| **Q6** | Which mail container? | **Mailpit** | MailHog rejected on evidence: archived (last release 2020-08, last commit 2022-08) + unfixed stored XSS, Exploit-DB 50971, in the UI that renders captured HTML. Mailpit = same ports, maintained, `GET /api/v1/messages` is the test surface. |
| **Q7** | Split `032e` into sub-designs? | **index + `032ea`/`032eb`/`032ec`** | this doc is the index; grilling runs per sub-design. |
| **Q8** | Does A6→A7 need the `authn.registration_flows` table from Q3? | **No — auto sign-in at A6** | A6 creates the account **and** the session in one request; A7 is session-gated. **No table, no migration in `032ea`.** Supersedes Q3's table framing. |
| **Q9** | How does **B4** verify-before-change land? | **Hold both identifier rows — no pending table, no directory migration** | `AddIdentifier` inserts the new value as `verified=false` and **keeps the old row**; `ApplyIdentifierChange` marks the new verified, deletes the old, notifies the old address, `RevokeAllOthers`. Verification reuses `032eb`'s `Notifier` + a second `purpose` on `authn.recovery_codes`. `022a` §B4 renders as drawn. Alternative (full `identifier_changes` table, `000011`) rejected as unnecessary. |
| **Q10** | Is the third sub-design (`032ec`) too large? | **Split it → `032ec` (B1–B5) + `032ed` (B8–B10, A13–A16)** | The enumeration found ~12 surfaces across two dependency clusters (`AttributeSchema`/`UserWriter` vs `SessionReader`/`GlobalRevoker`). Supersedes Q7's three-doc shape. |

### 8.2 Open for the user at review (each carries a recommendation; resolved in the sub-designs)

| # | Question | Recommended | Sub-design |
| --- | --- | --- | --- |
| **O1** | Does a changed login identifier (B4) invalidate the current session? | **No** — keep it; offer the ASVS V7.4.3 "sign out other devices" option. The user just proved themselves. | `032ec` |
| **O2** | Does B3 password change rotate the *current* session id? | **Yes** (ASVS V7.2.4); revoke others only when the box is ticked. | `032ec` |
| **O3** | Does B10 Deactivate end live sessions? | **Yes** — otherwise a disabled account keeps working for its access-token TTL, defeating the control. | `032ed` |
| **O4** ✅ **answered 2026-11-11** | Render `writable_by=admin` attributes on A7/B2 (greyed) or omit? | **Both, configurational** — `032ea` §8 Q1 rule A: `readable_by=self`+`writable_by=self` ⇒ editable; `readable_by=self`+`writable_by=admin\|none` ⇒ **readonly**; `readable_by=admin\|none` ⇒ **hidden** (value too). Derived from the two axes the schema already has; no new key. Supersedes research F3.2. | `032ea` §4.1/§4.3 · `032ec` §9.1 |
| **O5** | May a user remove a now-required attribute in B2? | **No** — re-validate the merged result; reject with the field named. | `032ec` |
| **O6** ✅ **answered 2026-11-11** | Mailpit in `make dev` unconditionally, or behind a profile like `jaeger`? | **Unconditional — always-on, like `redis`** *(user's choice; supersedes this row's draft recommendation of profile `mail`)*. `mailpit` carries no `profiles:` key, `make dev` starts it, `make dev-down` stops it, and **no `make dev-mail` target is added**. The `otel` pair (`compose.yaml:34-36`, `Makefile:67-68`) remains the precedent for genuinely optional collectors, but the deciding input is research Q6/Q1 — "`make dev` should give a working mailbox". Full reasoning and the superseded evidence: `032eb` §9 Q4 + E16. | `032eb` §9 Q4 |
| **O7** | Post-recovery "sign out other devices": default checked or unchecked? | **Checked** — compromise is why the user is there. | `032eb` |

All seven are answered inside the sub-designs. The questions still open **at review** live with
the doc that owns them (one at a time, each with a recommendation):

| Sub-design | Questions — status (all answered 2026-11-11) |
| --- | --- |
| `032ea` | §8 **Q1–Q5 ✅** — `Fields` projection → **A** (two axes of the schema, no new key) · A6's passkey radio → **A, two parts** (both radios; **A8 `/register/passkey` built**, zero-credential window accepted) · A6's fields → **A** (`Name` collected at A6; `021b` A6/A7 amended) · duplicate-email session row → **none** (corollary of Q5) · **D-E6 vs D-E7 uniformity → A** (uniform `303`, decoy-equalised) |
| `032eb` | §9 **Q1–Q5 ✅** — 750 ms floor → **A** (constant, not env) · passkey-only recovery → **A** (`SetPassword` creates the credential) · `/recover/revoke` → **A** (signed one-time envelope) · Mailpit profile → **B** *(chosen against the recommendation — always-on, `Makefile` unchanged)* · `Expire` purge ticker → **A** (`AUTHN_SESSION_PURGE_INTERVAL`) |
| `032ec` | **none open** — its one carry-forward (`ActionTOTPSetup`) was posed as `032ed` §18 Q5 and is **answered A** (gated, `032ed` §12) |
| `032ed` | §18 **Q1–Q6 ✅** — RP-initiated logout interstitial → **A** (deferred, seam-reuse-only if ever built) · self-restore after Deactivate → **A** (admin-only re-enable) · A15's `Return to …` → **A′** (renders; never forwards `error_description`) · location policy key → **A** *(corrected mid-question: the key already existed and was already wired — nothing built)* · `ActionTOTPSetup` → **A** (gated) · A15's unfed attributable branch → **A** (built, reachable only by crafted URL) |

---

## 10. Verify record

*Filled at close by each sub-design's own verify section; the umbrella closes when all four are green.*

| Check | Command | Result | When |
| --- | --- | --- | --- |
| build + vet + lint + boundary + unit | `PATH="$PATH:$(go env GOPATH)/bin" make check` | _pending_ | |
| integration | `make test-integration` (DSN trio) | _pending_ | |
| docs links | `make docs-links` | _pending_ | |

## 11. Corrections & deviations

*Recorded at build time; none yet.*

## 12. Independent critic record

### Round 1 — self-grill (`design-grill`), 2026-11-11 — recorded per sub-design

The self-grill ran **per sub-design** and is written into each doc's own record section:
`032ea` §12 · `032eb` §13 · `032ec` §15 · `032ed` §16 (answers 1–17 + probes P1–P6 each).
Set-level result: **APPROVED WITH CHANGES in all four** — no open BLOCKER at that point; the two
structural findings (D-E6 vs immediate activation) were posed as `032ea` §8 Q5 rather than guessed.

### Round 2 — independent critic (`design-critic` agent), 2026-11-11

**Verdict: REWORK — 11 findings (2 BLOCKER, 2 MAJOR, 6 MINOR, 1 NIT), every one applied.**
Findings and dispositions are recorded in each sub-design's own §12/§13/§15/§16; this table is the
set-level roll-up.

| # | Sev | Doc | Finding | Disposition |
| --- | --- | --- | --- | --- |
| **F1** | **BLOCKER** | `032ea` | §5 named a partial unique index on `directory.users (tenant_id, email)` as the race arbiter. **It does not exist** — `000002:6`/`:53` make email uniqueness *code-enforced* with *no DB index* (M1.5 decision A), so the race loser's error was unmapped and would have been a 500, breaking D-E6 and making I8 unprovable. | Fixed: the arbiter is `identifiers_unique` (`directory/migrations/000004_credentials.up.sql:50`, step 5); constraint+type → error mapping, `pgconn` detection rule, diagram branch, I8 restated. **C7.** |
| **F2** | **BLOCKER** | `032eb` | `Service.Consume` claimed claim + password + audit in **ONE tx**, but `contract.UserWriter.SetPassword` opens its own — two commits ⇒ a committed password change can coexist with a **live one-time code**, the exact property A12 exists to prevent. | Fixed: a single tx across both module schemas is unavailable under STRUCTURE rule 2 (the tx-taking contract method is the same violation by another name). Replaced with **claim → password → release-on-failure**, whose invariant is stronger. **C1**, I7 re-specified as four assertions, new append-only `authn.recovery.reset_abandoned` (**C3**). |
| **F3** | **MAJOR** | `032ed` | `ClientReader` returned `flows.Client` while `opstorage` was named its implementer — `flows` imports `opstorage` in four non-test files, so the cycle **does not compile**. `clientColumns` also does not select `display_name`. | Fixed: seam moved to `modules/authn/contract`; `opstorage` uses a new narrow SELECT. **C10.** |
| **F4** | **MAJOR** | `032ea` | §8 Q4 (*"no session"*) and Q5-A (*"both branches set the cookie"*) recommended opposite rules, and U10 encoded Q4's side — approving both would hand the implementer a contradiction. | Fixed: Q4 re-scoped to *"no session **row**"* and marked superseded by Q5; U10 marked contingent with both variants. |
| **F5** | MINOR | `032ed` | *"118 `terminalError*` call sites"* is **108** (96 + 12 non-test) at four sites + U21 — contradicting round 1's own *"re-verified against HEAD"* claim. | Corrected at all five places. **C11.** |
| **F6** | MINOR | `032ec` | Three sentinels asserted by tests were never declared verbatim. | Declared in §4.2. |
| **F7** | MINOR | index | `authn.login.require_verified_identifier` had no named consumer anywhere in the set. | New *Out of scope* row naming a follow-up login-gate slice; `032ea` §7 points at it. |
| **F8** | MINOR | index | The open-question table still read *"`032ea` §8 Q1–Q4"* after Q5 was added — the artefact that hid F4. | Corrected to Q1–Q5. |
| **F9** | MINOR | all four | No `outbox.Subject*` was pinned for any new `recordMutation` call site (zero `iam.v1.` hits). | Pinned per call site in `032ea` §5, `032ec` §4.2, `032ed` §8 — **no new subject added** (the catalog already carries `SubjectUserStatus`). **C8**, **C13**. |
| **F10** | MINOR | `032ed` | The `authn.account.deactivated` audit was *"in-tx"* at a point where no tx was open. | Row dropped; directory's audit rides directory's tx, `023c`'s rides authn's. **C12.** |
| **F11** | NIT | 4 docs | 11 line citations drifted. | All corrected against HEAD. **C2** (`032eb`), **C14** (`032ed`), plus the `032ea` four and the index's three. |

**Checked and found correct** (so the sweep is provably real): why-preamble in all five docs ·
options set for every decision (E1–E32, D-E1–D-E11) · implementation-ready with verbatim idempotent
DDL for `000012`/`000013` · migration numbering (`000012`/`000013` free, `000014` untouched) ·
`directory/contract` ownership consistent across the five docs · build order · every wireframe quote
verbatim · P1/P5 probes green in all four · no new Go dependency · no cross-schema read · PII
metadata-only · nav order single-sourced.

**Re-grill required on F1 and F2 only** (the two BLOCKERs); both are corrected above and the
re-grill is recorded in `032ea` §12 and `032eb` §13 respectively.

## 13. Same-change docs

- `modules/directory/README.md`, `modules/authn/README.md` — new seams, routes, env.
- `libs/tenantconfig` registry keys (D-E5's `require_verified_identifier`).
- `docs/STRUCTURE.md` §5 — env rows for the notifier + §7 dev-infra note for the mail container.
- `deployments/compose/compose.yaml` — Mailpit service.
- `021b` §A6/§A7 deviation note (Q5/Q2 — activation + enumeration hedge). **No `020b`
  amendment**: every part A6/A7 needs (`Field`, `Input`, `PasswordInput`, `Select`, `RadioGroup`,
  `FormSummary`, `Progress`, `Option`) already exists in `libs/ui/components.go`.
- `spec.md` §5.1 — `B-danger` re-scope note (Q4).
- HTML companions for all five docs (`032e`, `032ea`, `032eb`, `032ec`, `032ed`).
