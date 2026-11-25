# 034 — M2.7: Session & authentication audit events + the PII boundary (umbrella)

- **Status**: `APPROVED` — user decision 2026-11-25 (grill gate: rounds 12–13 clean; §8 walk 22/22 answered)
- **Task**: **M2.7** — *Session & authentication audit events + PII boundary (authN events never
  expose secrets)* · **Depends**: `2.2` (done) · **Done when**: *events audited in-tx; no token
  material in logs/audit*
- **Part**: M2 Authentication · **Issue**: GH #84 · **Date**: 2026-11-21
- **Split** (user directive 2026-11-21 — *"split but cover each and every thing"*): this umbrella
  is the **index + shared decisions**; the two independently grillable/approvable sub-designs are
  **[`034a-authn-outbox-events.md`](034a-authn-outbox-events.md)** and
  **[`034b-login-taxonomy-pii-acr.md`](034b-login-taxonomy-pii-acr.md)**. Nothing deferred: every
  forward reference to M2.7 in the repo is dispositioned in §2.
- **Read-first**: `AGENTS.md` → `ARCHITECTURE.md` → `MILESTONES.md` (2.7 row) →
  `docs/STRUCTURE.md` → research **`docs/research/2026-11-21-technical-authn-events-taxonomy.md`**
  (why-first, five axes, sources) → the outbox primary sources **`docs/research/2026-10-09-technical-directory-events-outbox.md`**
  + **`docs/designs/M1-identity-directory/013-events-outbox.md`** (APPROVED — mechanics are frozen
  there; `034a` adapts content, not mechanics) → `docs/designs/UX-design/025-audit-and-states.md`
  §4/§4b (the writer convention this design binds to).
- **HTML companion**: same directory, same base name (`034-*.html`, `034a-*.html`,
  `034b-*.html`) — ad-hoc via `.tmp/regen.py`; Markdown is the source of truth.

---

## 0. Why

### 0.1 Problem statement

Every M2 slice shipped local, in-tx audit rows — but **M2.7, the task that owns the authN event
contract and the PII boundary, was explicitly deferred by fifteen written commitments** (§2
C1–C15): `authn.v1.*` subjects are *reserved but never emitted* (`016` Q7) and no
`authn.outbox` table exists; the whole **`authn.login.*` audit family is absent** — password
login records *no* succeeded/failed row (only a consent-deny escape hatch `032c` D10 allowed),
so ASVS 5.0 V16.3.1 ("log all authentication operations, successful and unsuccessful") is
unmet; the promised **log-scrub rule** (`007` threat #3) has no mechanism and no proof; **two
ACR vocabularies are live in shipped logins** (`urn:asmita:acr:pwd|mfa` vs
`urn:asmita:aal1|aal2`, `032d` R6 promised unification); and back-channel logout still runs
**inline, in-process retries** because `023c` §8 #2 deferred the outbox rework to M2.7. The
Done-when — *events audited in-tx; no token material in logs/audit* — is currently neither fully
demonstrable nor test-proven.

### 0.2 Value

Closing M2.7 makes authN a **first-class, contract-driven event source**: downstream tasks (M4
provisioning, M5 webhooks/console, M6 compliance export) consume a designed `authn.v1.*`
contract instead of scraping tables; the `025` audit viewer gets its login taxonomy + label
rows; a **canary-proven** boundary (no token material in logs, audit payloads, or event
payloads) turns the security promise into a repeatable test; and one ACR vocabulary removes a
known inconsistency from every shipped login path. It directly feeds the Part 3 proof gate
(everything audited) and M6.1's evidence pack.

### 0.3 Criticality & priority

- **Criticality — high (security axis):** an event/log pipeline that can carry token material
  is a credential leak (OWASP: logs "become classified themselves"); an un-audited login-failure
  path defeats incident response (ASVS V16.3.1/V16.3.3); a second event vocabulary shipped now
  would force migration work on every later consumer. Blast radius if wrong: leaked secrets in
  log stores, un-auditable sign-ins, incompatible event contracts.
- **Priority:** user-set order **M2.4/M2.5 → M2.7 → M2.8** (`MILESTONES.md` header,
  2026-11-21); M2.4/M2.5 closed `[x]` the same day — **M2.7 is the active task**. Task id:
  `2.7`, *Depends* `2.2` → *Done when* *events audited in-tx; no token material in logs/audit*.

---

## 1. Scope & split

### 1.1 In scope

| Sub-design | Covers |
| --- | --- |
| **`034a` — authN outbox + `authn.v1.*` event contract** | `authn.outbox` (migration `000015`, RLS + grants + partial index), the subject catalog + payload specs, the in-tx emission helper + every emission site, the module relay (`spi.Publisher`, default = audit's inbox, no NATS), the lag checker + `cmd` wiring, **back-channel logout rework onto the outbox** (`023c` §8 #2), **MFA outbox events** (`032d` out-of-scope), and the shared emission conventions (§3). |
| **`034b` — `authn.login.*` taxonomy + PII boundary + ACR unification** | the **`authn.login.*` audit family** (success funnel + every failure site), the **full taxonomy reconciliation** against `025` §4/§4b (writer convention, outcome-derivation compliance, label-map amendment), the **log-scrub mechanism + canary proof** (Done-when), **correlation completeness** (`016` §7.11), **ACR unification** (`032d` R6), the **`audit_log` index claim** (`025` S2 precondition, RLS disposition), and the evidence discharges for already-built items (C10/C11/C14). `034b` also writes the `authn.login.succeeded` **event** at the funnel **and pairs `authn.v1.login.failed` on every F1–F4 failure/throttle site** (Q-A6=B + Q-A6b=A; both subjects declared in `034a`). |

### 1.2 Out of scope (explicitly — with owners)

- **NATS / any broker / external consumers** — none until a consumer exists (M0.4 decision;
  default publisher = `audit.inbox`).
- **Audit viewer UI, its reader queries, M5.1 console** — consumes the rows `034` writes.
- **AuthZ decision events** (`authz.*`) — M3.5.
- **Compliance export API** — M6.1 (reads audit rows + events).
- **Invite-email flow/template** — M5.1's onboarding picker; the *seam* already exists (§2 C11;
  built in S4b, `internal/notify`).
- **Front-channel logout, RP-initiated interstitial** — deferred by `032ed` Q1 / `023c`.

---

## 2. Commitment disposition (every forward reference to M2.7 — the scope checklist)

Source lines verified 2026-11-21; **every row must be closed by a sub-design section or an
evidence discharge before M2.7 can close** (verified in §10).

| # | Commitment (source) | Disposition |
| --- | --- | --- |
| C1 | `authn.v1.*` reserved, emit at M2.7 (`016` Q7:1130, §4:155, §10:1012) | → **034a §3.1** (subject catalog) + §3.5 (emission) |
| C2 | Full audit taxonomy + CorrID/OpID envelope + "no token material ever enters a row" (`016` §7.11:692-706) | → **034b §3.1/§3.2** (taxonomy) + §3.4 (proof + correlation assertions) |
| C3 | `iam.v1.session.*`/token events + any authn outbox "denominated to M2.7" (`023` §5.5:236-246) | → **034a §3.1/§3.5** (note: final prefix is `authn.v1.*` — `023`'s `iam.v1.session.*` was a draft spelling; recorded as a decision, §3 SH-D1) |
| C4 | "M2.7 owns the whole `authn.login.*` taxonomy"; step transitions stay unaudited (`032c` §8 D10/D31:302-303,454,475) | → **034b §3.1** (family) + §3.2 (reconciliation); D31 unchanged (transitions stay unaudited — recorded) |
| C5 | Log-scrub rule (`007` threat #3) | → **034b §3.3** (mechanism) + §3.4 (canary proof) |
| C6 | ACR unification + MFA events + metadata-only payloads (`032d` R6 / out-of-scope) | → **034b §3.5** (ACR) / **034a §3.5** (MFA events) / **umbrella §3 SH-D3** (payload allowlist — the definitions live here) |
| C7 | Back-channel retries reworked "via the outbox" (`023c` §8 #2:381-382) | → **034a §3.6** (three shapes, §8 Q-A3) |
| C8 | Writer convention `<domain>.<entity>.<event>` or `payload.outcome`, issued to M2.7 (`025` §4:145-167) | → **umbrella §3 SH-D3/D4** (the definitions — this table's own §3) + **034b §3.2** (compliance table for every action) |
| C9 | `audit_log` backend precondition — RLS + `GRANT SELECT` + index (`025` §4 S2) | → **034b §3.6** (index claim; RLS disposition = **`034b` §8 Q-B6** — owner is `modules/audit`, standing `012 §8 Q17` INSERT-only stand-in) |
| C10 | "authn owns delivery (M2.7)" — B4 identifier-change email (`022` Q7:589, `022a`:8) | → **034b §3.7 evidence discharge** (built in S4b: `internal/notify`, **`032eb` §4 I4** live SMTP round-trip — not `034b` §4 I4; the UX ref is stale) |
| C11 | "invite email once M2.7" (`024` Q4:515, `024a`:229,421) | → **034b §3.7** (seam exists; invite *flow* is M5.1's picker per `024a` itself — discharge + note) |
| C12 | MFA outbox events deferred to M2.7 (`032d` out-of-scope; `030`:167) | → **034a §3.5** (subset + §8 Q-A4) |
| C13 | Audit viewer data = "rows written in-tx by M1.7/**M2.7**" (`019` §C13:506) | → **034b §3.1** (the `authn.login.*` rows) + **034a §3.5** (the `authn.v1.*` event rows) — both written in-tx; render contract via C8 |
| C14 | WebAuthn/MFA audit at M2.7 (`026b`:10) | → **034b §3.7 evidence discharge** (shipped in `026c`/S3) |
| C15 | Threat #8 "ids only" holds by discipline, unproven (`016`:294) | → **034b §3.4** (assertion tests) |

Also discharged by **scope note** (surveyed, no code): `025` §4's label-map additions (appendix
rows via a `025` amendment note, `034b` §5) and `032c` F17 (step transitions remain unaudited —
re-affirmed, not changed).

---

## 3. Shared decisions (binding on both sub-designs)

| ID | Decision | Basis |
| --- | --- | --- |
| **SH-D1** | Event subject prefix = **`authn.v1.<entity>.<event>`** (`016` Q7's literal reservation). `023` §5.5's `iam.v1.session.*` spelling is superseded (recorded as deviation in `034a` §8 Q-A1); `iam.v1.*` remains the *directory* prefix (11 live subjects). | Research F2 + `016` Q7 |
| **SH-D2** | **One `event_id` (uuidv7) per fact, shared between the audit row and the outbox row** (013 §3.5 pattern); the id is minted at the emission site (`libs/ids`), never derived from token material. | `013` §3.5, STRUCTURE rule 3 |
| **SH-D3** | **Event payload = audit payload = metadata-only allowlist**: `025` §4b keys (`action`, `resource_type`, `resource_id`, `outcome`, `reason`, …) + fact fields (`client_id`, `amr`, `aal`, `acr`, `scopes`, `reason`, pseudonymous fingerprints `recipient_fp`/`identifier_fp` — 12-hex `notify.Fingerprint`, non-reversible, **not** identifier values, precedent `032eb`); **never** token values/JWTs, raw UA/IP/location, passwords, OTP/backup/recovery codes, email addresses, or identifier *values* beyond the subject id. Carve-out: **work-row payloads** (the `logout.deliver` queue rows — never published, pair no audit row) carry only the executor's context fields (`034a` §3.6). | `025` §4b, `016` §7.11, `023` §5.5/§5.6, research F3 |
| **SH-D4** | **Writer convention**: every new action follows `<domain>.<entity>.<event>` with a last segment that falls out of `025` §4's outcome rule (failure tokens `{failed,error,rejected}`, deny tokens `{deny,denied,detected,blocked}`), or sets `payload.outcome` explicitly. Compliance table: `034b` §3.2. | `025` §4:156-167 |
| **SH-D5** | Correlation envelope on every audit **and** event row: `corr_id` = gateway `X-Request-ID` from context, `op_id` = OTel/span id from context (`gwycontract.RequestID/OpID`), `tenant_id`/`region` from the verified tenant — never from request input. | `016` §7.11, STRUCTURE rule 4 |
| **SH-D6** | Mechanics of outbox/relay/publish are **inherited verbatim** from `013` + research `2026-10-09`: in-tx append, `FOR UPDATE SKIP LOCKED`, `attempts < 10`, `ORDER BY recorded_at, event_id`, `libs/spi.Publisher` default = `audit.inbox`, `Nats-Msg-Id` = `event_id` only when a broker exists (none), consumer dedupe on `event_id`, every SQL idempotent (rule 11). | `013`, STRUCTURE rule 3/11 |
| **SH-D7** | **No new Go dependencies**; no cross-module schema access; authn owns `authn.outbox` (schema `authn`); relay drains on the `system_batch` pool (BYPASSRLS) wired from `cmd/asmita`. | STRUCTURE rules 1/2/6 |

---

## 4. Build order, grills & verify

- **Grill gate** (both sub-designs, each): self-grill (`design-grill` 1–17 + §2b probes) **and**
  independent `design-critic` **rounds** — run **in-session** (sub-agents unusable, provider
  limit; precedent `033` §12 / `032ec` §15), repeated until **two consecutive rounds surface
  nothing new** (AGENTS.md), findings recorded in each sub-doc §9. Then user
  review (one question at a time) → user flips `Status`.
- **Build order**: **`034a` first** (the outbox substrate + emission helper), then `034b`
  (login family writes audit **and** its event through `034a`'s helper). No other interlock.
- **Verify (aggregate, §10)**: `make check` + `make test-integration` + `make docs-links` green,
  plus the Done-when proofs — *events audited in-tx* (`034a` e2e: business row + outbox row +
  audit row, shared `event_id`, one tx) and *no token material in logs/audit* (`034b` canary
  proof) — recorded per sub-doc §10 with exit codes, mirrored here.

## 5. Same-change docs (umbrella's own)

- This umbrella + both sub-docs + HTML siblings; `modules/authn/README.md` (new outbox
  subsection + login family — detailed in each sub-doc §5); `MILESTONES.md` 2.7 status note on
  close; `docs/index.md`/`ARCHITECTURE.md` only if the event contract is added as an entry point
  (decision in `034a` §5).

## 6. Rollback

Per sub-doc (`034a` §6: migration `down` + relay stop + emission-site revert; `034b` §6:
hook/audit revert + `audit` index `DROP INDEX IF EXISTS` + constant revert). Umbrella adds no
schema.

## 7. Status gate

Both sub-docs must be `APPROVED` (user only) before any code; M2.7 closes only when §2's table
is fully dispositioned and §10 is green.

## 8. Open questions (umbrella level; user decisions)

| Q | Question | Recommended + basis |
| --- | --- | --- |
| **Q-U1** | Approval sequencing — grill both sub-docs now and present them **together** (one review round), or present `034a` first and `034b` after its corrections? | **A — together.** Both are drafted from one research pass and share SH-D1…D7; a single review avoids re-litigating shared decisions twice. Fall back to sequential only if the combined review is too large. **Answered: A — 2026-11-24 (user).** |
| **Q-U2** | Where does the aggregate Done-when proof live? **(A)** per sub-doc §10 + pointer rows in this umbrella §10 · **(B)** aggregate rows only in this umbrella §10 (sub-doc §10s left as bare templates). | **(A)** — keeps each doc self-contained for later readers (the closeout fills the sub-doc record where the work happened); umbrella §10 stays a one-glance dashboard either way, so (B) saves nothing and loses the per-doc evidence trail. **Answered: (A) — 2026-11-24 (user).** | AGENTS.md §10-record convention; umbrella §10's existing pointer rows |

## 9. Grills

- **9.1 Self-grill round 1** (`design-grill` 1–17 + §2b failure probes) — **run 2026-11-21
  against all three docs; verdict REWORK → all findings applied; the per-doc finding tables
  live in `034a` §9.1 (A1–A12) and `034b` §9 (B1–B17).** Umbrella finding:

  | # | Sev | Finding → fix |
  | --- | --- | --- |
  | U1 | med | C9's disposition pointed at "**§8 Q-B5**" — Q-B5 is the ACR question; the `audit_log` RLS question is **Q-B6** → cross-ref corrected |

- **9.2 Independent critic round 2** (`design-critic`, in-session, quote-backed; sub-agents
  unavailable, precedent `033` §12) — **run 2026-11-22 as a cold read of the umbrella after the
  round-1 fixes; verdict REWORK → all three findings applied in this round.**

  | # | Sev | Finding → fix |
  | --- | --- | --- |
  | U2 | med | C13's disposition said "covered by C4 + C8" without section pointers → now points at **`034b` §3.1** (login rows) + **`034a` §3.5** (event rows) explicitly |
  | U3 | low | §1.2's invite-seam note cited "**§2 C10**" (identifier-change email) — the invite-email commitment is **C11** → corrected |
  | U4 | low | SH-D3's "event payload = audit payload" phrasing could be read to forbid `tenant_slug` in `034a`'s work rows → carve-out sentence added (work-row payloads, `034a` §3.6, never published, pair no audit row) |

- **9.3 Independent critic rounds 3–4** (round 3 = implementation-readiness lens; round 4 =
  cross-doc consistency lens) — **run 2026-11-22/23; verdicts APPROVED WITH CHANGES → all
  findings applied** (no structural defects; cite/consistency only). Umbrella-owned findings:

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 3 | — | — | umbrella clean under the implementation-readiness lens (no findings) |
  | 4 | F-R4-1 | med | C13 is dispositioned to both sub-docs (§2) but was claimed in **neither** sub-doc's "Covers" line → `034a` header now claims **C13 (event-row half)**, `034b` header **C13 (login-row half)** |
  | 4 | F-R4-2 | low-med | C8's disposition pointed at "**`034a` §3** SH-D3/D4" — SH-D3/D4 are defined in **this doc's §3** → pointer corrected to "umbrella §3 SH-D3/D4" |
  | 4 | F-R4-4 | low | §4's gate said "an independent `design-critic` round" (singular) — the gate is repeated rounds until two consecutive clean → wording fixed |

- **9.4 Independent critic round 5** (cold full re-read of all three docs + in-repo
  verification of every load-bearing cite) — **run 2026-11-23; verdict APPROVED WITH CHANGES →
  all findings applied.** Umbrella-owned findings:

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 5 | R5-1 | low-med | C6's disposition pointed at "**`034a` §3 SH-D3**" — SH-D3 is defined in **this doc's §3** → "umbrella §3 SH-D3 (the definitions live here)" |
  | 5 | R5-2 | med | §5 claimed the `docs/index.md`/`ARCHITECTURE.md` call was a "(decision in `034a` §5)" — `034a` §5 contained no such decision → decision bullet added to `034a` §5 (no entry now; authority = this doc + authn README; revisit when a consumer lands at M5) |
  | 5 | R5-3 | low | C9's disposition said "§8 **Q-B6**" — ambiguous with this doc's own §8 (Q-U1/2) → "**`034b` §8 Q-B6**" |
  | 5 | — | — | sub-doc findings recorded where they live: `034a` §9.4 (**R5-4…R5-7**), `034b` §9 (**R5-8…R5-10**) |

- **9.5 Independent critic round 6** (fresh pass over all three docs after the round-5
  fixes; lens: internal contradiction + user-walk readiness + re-verification of the
  round-5-applied cites) — **run 2026-11-23/24; verdict APPROVED WITH CHANGES → all findings
  applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 6 | R6-1 | low | §2's C10 row cited the delivery proof as "`034b` §4 **I4**" — I4 is the *failure-site* integration test; the live delivery round-trip is **`032eb` §4 I4** (S4b's Mailpit proof) → cite corrected |
  | 6 | — | — | sub-doc findings recorded where they live: `034a` §9.5 (**clean**), `034b` §9 (**R6-2**, **R6-3**); `032ed` §8 Q1's line-82 attribution re-checked (RP-initiated interstitial deferral — correct) |

- **9.6 Independent critic round 7** (transaction-boundary/error-path audit + a fresh full
  read of the umbrella) — **run 2026-11-24; verdict APPROVED WITH CHANGES → all findings
  applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 7 | — | — | umbrella clean under the round-7 lens: every §2 pointer resolves to a real sub-doc section; SH-D3/D5/D6 re-verified against the sources (`session/store.go:706-707` + `opstorage/storage.go:142-143` populate `corr_id`/`op_id`, so SH-D5 holds for the new rows) |
  | 7 | — | — | sub-doc findings recorded where they live: `034a` §9.6 (**clean**), `034b` §9 (**R7-1**) |

- **9.7 Independent critic round 8** (security/PII adversarial lens + DDL practicality) —
  **run 2026-11-24; verdict APPROVED WITH CHANGES → all findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 8 | — | — | umbrella clean under the round-8 lens (no DDL of its own; SH-D3 deny-set and SH-D5 envelope re-verified against the sub-docs) |
  | 8 | — | — | sub-doc findings recorded where they live: `034a` §9.7 (**clean**), `034b` §9 (**R8-1**) |

- **9.8 Independent critic round 9** (cold read of `034a`'s previously-truncated lines +
  test-plan↔claim completeness across the set) — **run 2026-11-24; verdict APPROVED WITH
  CHANGES → all findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 9 | — | — | umbrella clean under the round-9 lens (index doc; §2/§4/§9 re-read rounds 7–8) |
  | 9 | — | — | sub-doc findings recorded where they live: `034a` §9.8 (**R9-1**), `034b` §9 (**clean**) |

- **9.9 Independent critic round 10** (§8 question-readiness — options + recommendation on
  every open question — plus manifest ↔ body completeness) — **run 2026-11-24; verdict
  APPROVED WITH CHANGES → the one finding applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 10 | R10-1 | low | **Q-U2 had no explicit option set** — the cell read "**A —** per sub-doc §10 + pointer rows…" with the alternative (B: aggregate rows only in the umbrella) never stated, the only question in the whole 21-question set (Q-U1, Q-A1…A9, Q-B1…B10) missing spelled-out options, against AGENTS.md's "no single prescribed answer without the option set behind it" → rewritten as **(A)** per-sub-doc §10 + pointer rows vs **(B)** umbrella-only, with (A)'s trade-off reasoning (closeout fills the record where the work happened; (B) saves nothing and loses the per-doc evidence trail) |
  | 10 | — | — | umbrella §10's existing pointer rows already match Q-U2 (A) ✓ |
  | 10 | — | — | sub-doc findings recorded where they live: `034a` §9.9 (**clean**), `034b` §9 (**clean**) |

- **9.10 Independent critic round 11** (quantitative/figure verification + build-order
  dependency audit + §5 same-change docs) — **run 2026-11-24; verdict APPROVED WITH CHANGES →
  all findings applied.**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 11 | — | — | umbrella clean: §4 build order/grill-gate/verify wording accurate · §5's conditional `index.md` pointer matches `034a` §5's recorded decision (no entry now) · §6/§7 consistent with the sub-docs ✓ |
  | 11 | — | — | figures verified across the set: outer ladder `{30s,2m,10m,1h…}` ⇒ first three retries ≈12.5 min, Σ ≈ 6 h 12 m over the 10-attempt lifecycle ✓ · inner `{1s,4s,16s}` ⇒ ≤4 POSTs/attempt, 10×4 = 40 POSTs, +≤3.5 min ⇒ ≈ 6 h 16 m ✓ · E10's seven sites, E9's four sites, 14 ACR `.go` hits, 21 questions (2+9+10), C1–C15, SH-D1…D7 all recounted ✓ |
  | 11 | — | — | sub-doc findings recorded where they live: `034a` §9.10 (**R11-1**), `034b` §9 (**R11-2**) |

- **9.11 Independent critic rounds 12–13** (round 12 = section-numbering integrity + link
  hygiene + status/table well-formedness; round 13 = cold linear read of `034b` §0–§2 + §3.1
  + cross-doc payload/cite spot-checks) — **run 2026-11-24; verdicts APPROVED — both clean,
  no findings. GATE MET: two consecutive clean rounds (12, 13) after eleven rounds that all
  found something (AGENTS.md).**

  | Round | # | Sev | Finding → fix |
  | --- | --- | --- | --- |
  | 12 | — | — | umbrella clean: §0–§11 contiguous, §9.x sequence ordered, Status `DRAFT`, new §9 tables well-formed |
  | 12 | — | — | set-wide: `make docs-links` green (485 links, exit 0) · finding-count cross-refs exact (`034a` §9.1 = A1–A12, `034b` §9 = B1–B17) · Python table sweep: 0 malformed tables across the three docs · all `Status` lines `DRAFT` |
  | 13 | — | — | umbrella clean (index doc re-checked against the sub-docs' final text) |
  | 13 | — | — | sub-docs clean: `034b` §0–§2 why-preamble complete + Covers = 11 commitments matching the umbrella's split · §3.1 F1–F8 cites + seam signatures + R5-9/R6-2/R7-1 fixes all present · `signin.go:215-216` quote exact · E11's payload `{client_id, amr, aal, acr}` byte-matches `034b` §3.1 · the 8-arg `recordMutation` call matches `034a` §3.3 |

## 10. Verify record (aggregate — filled at M2.7 close)

| Check | Result | When |
| --- | --- | --- |
| `034a` §10 verify (build + tests + e2e one-tx proof) | _pending_ | |
| `034b` §10 verify (taxonomy + canary + ACR proof) | _pending_ | |
| `make check` / `make test-integration` / `make docs-links` at close | _pending_ | |
| §2 disposition table fully closed (C1–C15) | _pending_ | |

## 11. File manifest (umbrella)

- Created: `docs/designs/M2-authentication/034-m27-authn-events.md` (+ `.html`),
  `034a-authn-outbox-events.md` (+ `.html`), `034b-login-taxonomy-pii-acr.md` (+ `.html`).
- Created (research, already landed): `docs/research/2026-11-21-technical-authn-events-taxonomy.md`.
- No code, no schema in the umbrella.
