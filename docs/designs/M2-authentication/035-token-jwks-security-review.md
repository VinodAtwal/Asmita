# 035 — Token/JWKS security review: rotation drill, invariant DDL, key-id & hardcoded-key audit (M2.8)

- **Status**: `APPROVED` — user decision 2026-12-02 (grill gate: 5 rounds, two consecutive clean
  at rounds 4–5; §8 Q1–Q4 answered **all at the recommended option**: Q1=A TTL→0 · Q2=A rotate-all
  · Q3=A in-tx audit for both rotates · Q4=A list-and-justify prose matches)
- **Task**: M2.8 (GH #85) · **Date**: 2026-12-02 · **Depends**: `2.1` `[x]`, M2.7 `[x]` — no build
  predecessor; standalone (parallel-safe with nothing else in flight).
- **Read-first**: research **`docs/research/2026-12-02-technical-jwks-rotation-key-handling.md`**
  (findings F1–F6, sources) → `016` §7.7 (keys & rotation), §7.9b (env table line 657), §13 #17
  (the invariant ambiguity this design discharges) → `000007_saml_sp_key.up.sql` (SAML index
  precedent + the comment to realign) → `034a` (authn outbox — only relevant if §8 Q1 = B).
- **Done when**: *JWKS rotation exercised; no hardcoded keys in repo/docs.*
- **User decision already in hand**: `016` §13 #17 → **Option A** (user, 2026-12-01): *one active
  OIDC key per (tenant, algorithm family)*. Everything below implements that.

---

## 0. Why

### 0.1 Problem statement

Asmita's signing keys are the OP's trust root, and the machinery around them has never been
proven: **rotation has never been exercised end-to-end** (the drill is the whole point of this
task), the `016` §13 #17 TOCTOU — `keystore.Generate` is SELECT-then-INSERT with **no unique
index** — can mint two active keys for one tenant+family, `keystore.Rotate`'s SELECT ignores the
algorithm family (so the newly decided invariant A cannot even be expressed in its current
shape), and research found a latent defect that guarantees the drill fails under default
posture: the JWKS endpoint caches the published key set for `AUTHN_JWKS_CACHE_TTL` (**default
300s**, `get`/`put` only — **no invalidation**), while rotation runs in a *different process*
(`asmita rotate-signing-key`), so for up to five minutes after every rotation the server serves
a key set **missing the new `kid`** — and the ecosystem RP library (`zitadel/oidc v3.51.14`)
*refetches JWKS immediately on an unknown `kid`*, gets the stale set again, and every
new-token validation fails until the TTL lapses (forced rotation has the mirror defect: a
revoked key keeps validating for ≤ TTL). Finally, `scripts/oidc-conformance.sh:51,50`
**hardcodes two 32-byte keys** as executable defaults — a literal violation of this task's
Done-when ("no hardcoded keys in repo/docs").

### 0.2 Value

Closing M2.8 turns key rotation from *machinery that has never run* into a **proved
operational control**: rollover continuity (old tokens verify across the grace overlap),
containment (forced rotation takes effect immediately), and key-id correctness (a fresh JWKS
for every RP refetch). The invariant index removes a silent double-active-key race before any
production key ceremony; the family-scoped `Generate` also fixes a latent issuance bug
(seeding a second family today returns the *wrong family's* kid, so a tenant with a non-default
active key can fail closed at signing). Removing the hardcoded script keys makes the Done-when
literally true and keeps M6.4's secret scanning from inheriting a known hit.

### 0.3 Criticality & priority

- **Criticality**: **high / security-critical**. Blast radius if absent or wrong: (a) rotation
  discovered broken during a real key compromise — the worst possible moment; (b) a ≤300s
  outage of all new-token validation by every RP after every rotation, plus a ≤300s window where
  a force-retired key still validates (containment failure exactly when a key is suspect);
  (c) a fixed, publicly-visible key material literal in a tracked script (RFC 7517 §9.2: private
  keys MUST be protected from disclosure — a repo default is disclosure by another name).
- **Priority**: **now** — user-set order M2.7 → M2.8 (M2.7 closed 2026-12-01); product/security
  work directly required by this task's *Done when*; the invariant blocker was resolved by the
  user 2026-12-01 (recorded above and in §8 Q-0).

### 0.4 Priority & scope check (AGENTS.md — now / slim / defer)

| Item | Class | Call | Destination & reason |
| --- | --- | --- | --- |
| Invariant DDL + family-scoped `Generate`/`Rotate` | product/security | **now** | Blocked M2.8 DDL; resolves `016` §13 #17 |
| JWKS staleness fix (§8 Q1) | product/security | **now** | Without it the drill fails under default posture — required by *Done when* |
| Rotation drill tests + live walk | product/security | **now** | = the *Done when* proof itself |
| Conformance-script key fix + recorded audit | product/security | **now** | = the other half of *Done when* |
| Permanent secret-scanning script / `make` target | infra/DX | **defer** | M6.4 already owns *secret scanning* + *no-secrets-in-repo audit*; a one-off recorded audit (§3.7) satisfies M2.8 without pre-empting it |
| Rotation **outbox event** | product (event contract) | **only if Q1=B** | The event's sole consumer would be the cache invalidation hook; without Q1=B there is no consumer → no speculative contract (events are contracts, not side effects) |
| SAML SP key rotation drill | product | **out (this task)** | Separate lifecycle already proven by `TestRotateSAMLKeyLeavesOIDCKeyAlone` (OIDC keys untouched); the Done-when is about the **JWKS** |
| Family-**removal** operation (retiring a whole alg family) | product | **defer** | Invariant A retires a family only by its own rotation; no operator has asked to delete a family — noted as a known limitation in §3.3, not built speculatively |

### 0.5 Extension surface (§0b filter)

- **No new seam.** Key generation/rotation is core authn behavior — there is exactly one
  implementer today and no plausible second consumer (rule 10), so nothing is extracted.
  **Explicitly sealed**: the signing-algorithm allow-list (`canonicalAlg`/`SupportedAlgs`) —
  a runtime-swallowable algorithm list is a security liability, not an extension point
  (`016` §7.7: no HS\\*); extensions arrive only by code change, deliberately.
- **Existing seams reused, not reinvented**: `modules/audit/contract.AuditRecorder`
  (consumer-defined interface; default = `audit.NewStore`, proved by every existing in-tx audit
  path in `internal/mfa`/`recovery`/`webauthn`) — §3.5 only adds a caller. The JWKS cache's
  extension point is the env knob itself (`AUTHN_JWKS_CACHE_TTL`), already registered in
  `016` §7.9b / `STRUCTURE` §5.
- **Contract check**: default answers (Q1=A, Q3=A) change **no** event subject and no OpenAPI
  file. If the user picks Q1=B, `authn.v1.signing_key.rotated` is a **new subject at its first
  version** (additive — no bump; the versioning story is `034` SH-D1).

---

## 1. Scope

**In**:

1. Migration `000016_signing_keys_active_alg` — duplicate reconciliation + the invariant-A
   partial unique index (§3.1).
2. `keystore.Generate` family-scoped + race-safe; `createKey` conflict handling widened so a
   lost race is an idempotent re-select instead of a 23505 error (§3.2).
3. `keystore.Rotate` family-scoped; `alg == ""` rotates **every** active family (§8 Q2,
   recommended A); return type widens to `[]string` (§3.3).
4. JWKS staleness fix (§8 Q1, recommended A: default `AUTHN_JWKS_CACHE_TTL` → `0`) (§3.4).
5. Rotation audit row (§8 Q3, recommended A) — in-tx, metadata-only (§3.5).
6. **The drill**: integration tests R1–R5 + migration replay + a live CLI walk recorded in §10
   (§3.6, §4).
7. Hardcoded keys: conformance-script fix + the repeatable audit definition and its recorded
   results (§3.7, §4, §10).
8. Same-change docs (§5).

**Out** (with reasons): permanent secret-scanning tooling (→ M6.4, §0.4); rotation outbox event
unless Q1=B; SAML-key drill; family-removal operation; RP-side caching behavior (ecosystem
libraries, out of our control); HSM/`signing_keys` in-DB posture review (already decided
`016` §7.7 — HSM = M6.4); re-litigating the invariant (user decided 2026-12-01, Q-0).

---

## 2. Constraints (inherited, not re-litigated)

- **C1** — one `go.mod` per module; `modules/authn` may import only **contract** packages of
  other modules (`modules/audit/contract` already imported by `internal/mfa` — same seam for
  §3.5). No new Go dependencies (small-libs policy).
- **C2** — every SQL idempotent (`IF NOT EXISTS` / `IF EXISTS`, drop-then-create for
  triggers — none here); migration replay = up → down → up green.
- **C3** — DB write + audit row in **ONE** tx; audit append-only, metadata-only, never key
  material (payload carries `kid`s only — public identifiers per RFC 7517 §4).
- **C4** — key writes stay on `system_batch` (instance jobs); the request path remains
  SELECT-only and fails closed without an active key (`016` §7.7).
- **C5** — env-only secrets; no key literal in any tracked executable file (§3.7).
- **C6** — minimal diff, no speculative code; the unused `next` state is **left unused** unless
  Q1 selects the two-phase option.
- **C7** — module boundaries (`check-boundaries.sh`), deny-closed defaults, no design status
  flips by the agent.

---

## 3. Design

### 3.1 Invariant A — DDL (migration `000016_signing_keys_active_alg`)

**Decision (user, 2026-12-01 — recorded here as Q-0)**: at most **one active key per
`(tenant_id, algorithm)` within `purpose='oidc'`**. Evidence chosen: `016` §7.7's *"mints a second
active key for that family"*, `SignatureAlgorithms`' `SELECT DISTINCT`, `SigningKey`'s alg hint,
and Keycloak's `DefaultKeyManager.getActiveKey(realm, use, algorithm)` (research §2.1).

`modules/authn/migrations/000016_signing_keys_active_alg.up.sql` (verbatim):

```sql
-- 035 §3.1 — invariant A (user decision 2026-12-01, 016 §13 #17 discharged):
-- at most ONE active OIDC signing key per (tenant, algorithm). The SAML
-- purpose keeps its own per-tenant index (000007); the two indexes coexist.

-- 1) Reconcile legacy duplicates (the open Generate TOCTOU could mint two):
--    keep the NEWEST active key per (tenant, algorithm), demote the rest to
--    retiring — still published for verification, dropped by the next prune.
WITH ranked AS (
  SELECT tenant_id, kid,
         row_number() OVER (PARTITION BY tenant_id, algorithm
                            ORDER BY created_at DESC, kid DESC) AS rn
    FROM authn.signing_keys
   WHERE state = 'active' AND purpose = 'oidc'
)
UPDATE authn.signing_keys k
   SET state = 'retiring', retire_after = now()
  FROM ranked r
 WHERE k.tenant_id = r.tenant_id AND k.kid = r.kid AND r.rn > 1;

-- 2) The invariant itself.
CREATE UNIQUE INDEX IF NOT EXISTS ux_signing_keys_active_oidc_tenant_alg
    ON authn.signing_keys (tenant_id, algorithm)
 WHERE state = 'active' AND purpose = 'oidc';
```

`000016_signing_keys_active_alg.down.sql`:

```sql
DROP INDEX IF EXISTS ux_signing_keys_active_oidc_tenant_alg;
```

- **Idempotency**: the `UPDATE` matches 0 rows on replay; the index is `IF NOT EXISTS` (C2).
- **Down caveat**: the index drops cleanly; the *reconciliation demotions are not reversed*
  (deliberate — a double-active row set was never valid). Documented in §6.
- **Why `retiring` and not `retired` for duplicates**: demoted keys stay published so any token
  signed by them before the migration keeps verifying (rollover continuity, RFC 7517 §4.5);
  the next rotation's prune (`retire_after = now() <` prune predicate) deletes them.
- **Tie-break** `created_at DESC, kid DESC` makes the kept row deterministic even inside one
  timestamp; the demotion joins on the **full PK** `(tenant_id, kid)` — note the CTE must
  **project `tenant_id`** for that join (round-3 critic R1: with `kid` alone in the projection
  the statement fails `column r.tenant_id does not exist`, live-proven on dev PG16).
- **Runner-privilege note (critic F9)**: `signing_keys` carries **FORCE RLS** (`000007:18-20`),
  so the reconciliation `UPDATE` sees existing rows only when the migration runner is
  superuser/BYPASSRLS — which today's runner is (`DATABASE_URL` = superuser,
  `isolation_integration_test.go:71`). A lesser role would silently skip the demotion and then
  **fail loudly** at `CREATE UNIQUE INDEX` with 23505 (a safe, non-silent failure path — no
  partial state is possible: if the index creates, the demotion ran).
- **No RLS/grant changes**: the index inherits the table's RLS posture; migrations run as owner.
- **`000007` comment realigned** (same change): its line *"The OIDC side keeps its existing
  'one active key' rule (§7.7)"* becomes *"...one active key **per (tenant, algorithm)** rule
  (§7.7 as amended by 035)"* — a comment-only edit to a completed migration (golang-migrate
  tracks versions, not content; no replay effect).

### 3.2 `createKey` conflict handling + family-scoped `Generate`

**Problem**: `createKey`'s insert (`keystore.go:274`) is `ON CONFLICT (tenant_id, kid) DO
NOTHING` — it does **not** cover the new partial unique index, so a concurrent `Generate` would
surface as a raw `23505` error instead of an idempotent race win; and `Generate`'s fast-path
SELECT (`keystore.go:86`) ignores the family, returning the wrong family's kid (research F1b:
a tenant whose active key is `RS256` seeded for `EdDSA` gets the RS256 kid, then fails closed at
signing because `SigningKey`'s hint filter finds no EdDSA row).

**Changes** (all in `modules/authn/internal/keystore/keystore.go`):

1. `createKey` returns `(kid string, inserted bool, err error)`; the insert becomes targetless:

   ```go
   tag, err := q.Exec(ctx, `INSERT INTO authn.signing_keys (...) VALUES (...)
       ON CONFLICT DO NOTHING`, ...)
   // inserted = tag.RowsAffected() == 1
   ```

   Targetless `DO NOTHING` covers **every** unique constraint (PK, the new OIDC index, the SAML
   index from `000007`) with one clause; a lost race becomes `inserted == false`, never an error.
2. **All four call sites handle `!inserted`** by re-selecting the surviving winner for their scope
   (so no caller can ever return a `kid` that is not in the database):
   - `Generate` → re-select `state='active' AND purpose='oidc' AND algorithm=$alg`.
   - `EnsureSAMLKey` → re-select active `purpose='saml'` row (same TOCTOU, fixed for free).
   - `Rotate` / `RotateSAMLKey` (in-tx) → re-select their family's active row.
3. `Generate` becomes family-scoped:

   ```go
   func Generate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant,
       master MasterKey, alg string) (string, error) {
       // empty tenant ⇒ error (unchanged)
       a, err := canonicalAlg(alg) // "" → EdDSA (defaultAlg); unknown ⇒ ErrUnsupportedAlg
       if err != nil { return "", err }
       // fast path — family-scoped (was: any active row)
       //   SELECT kid FROM authn.signing_keys
       //   WHERE tenant_id=$1 AND state=$2 AND purpose=$3 AND algorithm=$4 LIMIT 1
       // (row ⇒ return; other error ⇒ fail)
       // miss ⇒ createKey(..., a, StateActive, nil, PurposeOIDC);
       //   !inserted ⇒ re-select (the race winner) and return it
   }
   ```

   Behavior deltas (both intended): `Generate("bogus")` now fails *before* looking up (it
   already failed at insert time); a second family is now genuinely mintable (`Seed` with a
   non-default alg on a tenant that already has an active key — research F1b).

### 3.3 `keystore.Rotate` — family-scoped; `alg == ""` rotates every family (§8 Q2, rec A)

**Problem under A**: today's SELECT picks *the* active row ignoring family
(`keystore.go:189-192`). With two families live, `rotate -alg RS256` could retire the EdDSA key
and then insert a second RS256 — a guaranteed unique-index violation — and `alg == ""` resolves
via *"the outgoing key's"* (singular), which is undefined with two families.

**New semantics** (recommended option A of §8 Q2):

```go
// Rotate retires and re-creates OIDC signing keys in ONE transaction
// (retire → create → prune), so a failure can never leave a family without
// an active key.
//   alg != "" → rotate ONLY that family (mint it if the tenant has none
//               — nothing is retired in that case).
//   alg == "" → rotate EVERY family that currently has an active key; if the
//               tenant has none, mint the default family (EdDSA).
// force → outgoing rows go straight to 'retired' (gone from the JWKS now);
// else  → 'retiring' with retire_after = now()+grace (still published+validating).
// Returns the new kid(s) — one per rotated family, in algorithm order.
func Rotate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant,
    master MasterKey, alg string, force bool, grace time.Duration) ([]string, error)
```

Implementation shape (one tx, as today):

1. `BEGIN` (rollback on any error; commit at end — unchanged structure).
2. Scoped mode (`alg != ""`): `a := canonicalAlg(alg)` → `UPDATE ... SET state/retire_after
   WHERE tenant_id=$1 AND state='active' AND purpose='oidc' AND algorithm=$a` (0 rows is fine)
   → `createKey(..., a, active)` → `!inserted` ⇒ re-select family winner.
3. All mode (`alg == ""`): `SELECT kid, algorithm FROM ... WHERE active AND purpose='oidc'
   ORDER BY algorithm` → **for each row**: retire it (force/grace as above) → `createKey` with
   the *same* algorithm → collect kids. **Zero rows** ⇒ mint the default family (preserves
   today's "first rotation creates the key" behavior). Note each `createKey` does RSA/EC keygen
   in-tx — bounded (a handful of families max), acceptable for an operator command.
4. Prune `retiring` rows whose `retire_after < now()` (unchanged; now sweeps demoted duplicates
   from §3.1 too).
5. Optional audit append (§3.5, if Q3=A) **before** `COMMIT`.
6. `COMMIT` → return the kids.

**Ripple**: `authn.RotateSigningKey` (authn.go:481) widens to `([]string, error)`; its only
callers are the CLI (`cmd/asmita/authn.go:176`, printing **exactly one line per new kid** —
`fmt.Printf("active kid=%s tenant=%s\n", kid, slug)` inside a loop, including the single-family
case — F6.1: one pinned format, no either/or)
and `modules/authn/keystore_integration_test.go:133,144` which already use `_, err :=` — so the
**`[]string` ripple alone requires no test edits**. Under **Q3=A** the recorder parameter is a
real ripple: those two call sites plus `internal/keystore/keystore_integration_test.go:146`
(`keystore.RotateSAMLKey`, fixed arity) take the new trailing argument as `nil` — enumerated in
§3.5 (F4). `RotateSAMLKey` otherwise keeps its signature (single family, untouched).

**Known limitation (documented, not built)**: under A there is no *family-removal* operation —
`-alg X` never retires another family, and an unwanted family persists until hand-managed.
Accepting this is part of Q2 option A; a `-retire <alg>` flag would be speculative until an
operator needs it (§0.4).

**Behavior change to record**: today `-alg X` *switches* families (retires whatever is active);
under A it only touches family X. Any operator muscle memory changes — called out in the README
edit (§5).

### 3.4 JWKS staleness — the drill-breaking defect (§8 Q1, rec A)

**Defect** (research §3, load-bearing): `keyCache` (`opstorage/keys.go:154-176`) memoises the
whole published JWKS per tenant for `AUTHN_JWKS_CACHE_TTL` (default **300s**,
`config.go:100`; asserted by `config_test.go:44`) and has **no invalidation**; rotation happens
in another process; RPs refetch on unknown `kid` and get the stale set back ⇒ new-token
validation fails for ≤ TTL after every rotation (and a force-retired key validates for ≤ TTL).

**Recommended fix — option A: default the TTL to `0` (disable the cache):**

- `config.go:100` → `envDurationAllowZero("AUTHN_JWKS_CACHE_TTL", 0)` (+ comment: *0 = always fresh
  JWKS; a non-zero TTL reintroduces the post-rotation staleness window — see 035 §3.4*).
  **Amended Q5=A (2026-12-02)**: `AllowZero`, not `envDuration` — the zero value *is* the
  default, so an explicit `0`/`0s` must parse like unset; `envDuration` rejects `d <= 0` and
  would kill `scripts/oidc-conformance.sh:62` (`AUTHN_JWKS_CACHE_TTL=0s`) at boot before
  `gateway listening` (empirically `exit=1`, present since M2.1).
- `config_test.go:44` → assert `JWKSCacheTTL == 0`.
- **No other code change needed**: `keyCache.get/put` already no-op when `ttl <= 0`
  (`keys.go:155,168`) — the disabled posture is the tested "off" path (`models_test.go:234`).
- Cost model: `KeySet` runs only on JWKS HTTP requests (`/keys`), one indexed SELECT of ≤ a
  handful of rows — event-driven (RP startup, unknown kid), not per-token; the cache was a perf
  guard against a storm that does not materialise in practice. Stampede → rate-limiting is the
  gateway's job (M6 territory), not a correctness-masking cache.
- **Supporting evidence**: `scripts/oidc-conformance.sh` *already* runs the OP with
  `AUTHN_JWKS_CACHE_TTL=0s` — zero-ambiguity freshness is what we ship for certification.

**Alternatives (fully sketched in §8 Q1)**: **B** — keep the default, add
`authn.v1.signing_key.rotated` emitted in-tx by rotation and invalidate the tenant entry when
authn's own relay (`034a internal/outbox`) consumes it (window ≈ `AUTHN_RELAY_POLL_MS`;
costs a new event contract + relay hook + CLI outbox wiring); **C** — activate the reserved
`next` state for two-phase pre-publish (mint `next` → `KeySet` publishes
`active,next,retiring` → switch after a dwell ≥ TTL; no window, but a two-step choreography,
a `KeySet` query change and operator timing discipline); **D** — document the ≤TTL window and
ship the drill with TTL forced to 0 in tests only (defect survives in default posture —
not recommended).

### 3.5 Rotation audit row (§8 Q3, rec A) — conditional section

**Gap**: every other mutation class in authn writes an in-tx audit row, but the four key-mutation
entry points (`Seed`/`Generate`, `EnsureSAMLKey`, `Rotate`, `RotateSAMLKey`) write **none**
(research S13 — no CLI mutation audits today), so a key rotation would leave no forensic trace —
a real hole for a security review, though outside the literal *Done when* (hence the question).

**If Q3 = A (build)**:

- **Prerequisite migration** (self-grill P1 + critic F1 — the drafted plan was unbuildable
  without **both** privileges): `system_batch` has **no INSERT grant** on `audit.audit_log`
  (only `tenant_app`, `000002_admin_crud.up.sql:19`) **and no `USAGE` on schema `audit`** (the
  only schema grant in the repo is `000002:18` for `tenant_app`; compare how every other schema
  grants both halves to both roles — `directory/migrations/000001:36`,
  `authn/migrations/000001:155`), while rotation's tx runs on the **system pool**
  (`tenancy.NewSystemPool` does `SET ROLE system_batch` per connection,
  `libs/tenancy/tenancy.go:86`). Without the grant pair the audit insert fails `42501`
  (`permission denied for schema audit` — proved live against the dev DB: `has_schema_privilege
  ('system_batch','audit','USAGE')` = false). Add
  `modules/audit/migrations/000004_system_batch_audit.up.sql` (precedent: M2.7's `034b` added
  `000003_audit_index` from an authn design):

  ```sql
  -- 035 §3.5: instance jobs (system_batch) write in-tx audit rows (key rotation).
  -- Both halves are required: schema USAGE and the table INSERT (critic F1).
  GRANT USAGE ON SCHEMA audit TO system_batch;
  GRANT INSERT ON audit.audit_log TO system_batch;
  ```
  down:
  ```sql
  REVOKE INSERT ON audit.audit_log FROM system_batch;
  REVOKE USAGE ON SCHEMA audit FROM system_batch;
  ```
  (`GRANT` re-run is a no-op ⇒ idempotent; `audit_log` has **no RLS** — only the append-only
  trigger (`000001_audit_schema.up.sql:68-76`) — so no `SET LOCAL` is involved; `corr_id` is
  `''` when unset per `000003`'s header comment ⇒ an empty CLI `CorrID` is valid.)

- `keystore.Rotate` and `RotateSAMLKey` gain a recorder parameter
  (`rec auditcontract.AuditRecorder` from `modules/audit/contract` — the seam `internal/mfa`
  already uses; **nil ⇒ skip**, the documented test posture, C1-compliant: authn → other
  module's *contract* package only). Construction evidence: `audit.NewStore(pool)` exposes
  `RecordAudit(ctx, tx, entry)` (`modules/audit/store.go:58`) and executes on the **passed**
  tx — so one recorder over the CLI's existing system pool serves both rotate commands
  (construction precedent: `cmd/asmita/main.go:222`).
- One row per invocation, appended **inside the existing tx, before COMMIT** (C3), built
  directly (the `mfa` helper is package-local and hardcodes `Entity: "user/"+subject`).
  Note `Entry.Payload` is `[]byte` (`modules/audit/contract/entry.go:25`) — marshal first,
  exactly as `internal/mfa/service.go:367-371` does:

  ```go
  payload, err := json.Marshal(map[string]any{
      "kids":    newKids,          // []string — the collected return slice from §3.3's rotate loop
      "alg":     alg,              // the rotate call's alg argument; "" = all families
      "force":   force,
      "purpose": purpose,          // "oidc" | "saml"
  })
  if err != nil { return err }
  entry := auditcontract.Entry{
      EventID: id /* ids.New() */, TenantID: t.ID, Region: t.Region,
      Actor:    "system",                    // Entry.Actor is free-form ("admin","self")
      Action:   "authn.signing_key.rotated", // 034b taxonomy pattern: authn.<domain>.<event>
      Entity:   "tenant/" + t.ID,            // the resource whose key set changed
      Source:   "authn.keystore",
      CorrID:   gwycontract.RequestID(ctx),  // empty from the CLI — corr_id = '' is valid
      Payload:  payload,                     // []byte, metadata-only
  }
  if err := rec.RecordAudit(ctx, tx, entry); err != nil { return err }
  ```

  Metadata-only: `kid`s are public identifiers (RFC 7517 §4.5), never `private_jwk`/key
  material (C3). Imports land in `keystore`: `auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"`
  and `gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"` (both already
  imported elsewhere in authn — `internal/mfa/service.go:20,23`).
- Wiring (F4 — signatures pinned, recorder is the **trailing** parameter):

  ```go
  // keystore (internal)
  func Rotate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant,
      master MasterKey, alg string, force bool, grace time.Duration,
      rec auditcontract.AuditRecorder) ([]string, error)   // rec == nil ⇒ no audit row
  func RotateSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant,
      master MasterKey, force bool, grace time.Duration,
      rec auditcontract.AuditRecorder) (string, error)
  // authn public wrappers (modules/authn/authn.go:481,496)
  func RotateSigningKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant,
      master [32]byte, alg string, force bool, grace time.Duration,
      rec auditcontract.AuditRecorder) ([]string, error)
  func RotateSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant,
      master [32]byte, force bool, grace time.Duration,
      rec auditcontract.AuditRecorder) (string, error)
  ```

- Wiring: `authn.RotateSigningKey` / `authn.RotateSAMLKey` / `authn.Seed`? — **only the two
  rotate entry points** get the recorder (Q3 option A2 symmetry: both operator rotations; seeding
  stays unaudited like all seeding today). The CLI builds the recorder from a store over its
  existing system pool (`audit.NewStore(pool)` — precedent `cmd/asmita/main.go:222`).
  **Under Q3=A these three existing test call sites take the new trailing argument** (they pass
  `nil`): `modules/authn/keystore_integration_test.go:133,144` (`authn.RotateSigningKey`) and
  `modules/authn/internal/keystore/keystore_integration_test.go:146`
  (`keystore.RotateSAMLKey` directly). Under Q3=B none of them change.
- **No outbox event** with Q3=A alone (research §7): events are contracts with consumers; the
  only would-be consumer is the Q1=B invalidation hook.
- **Test R5** asserts: exactly one new row per rotation, `action`/`payload` exact, payload
  contains no key material (assert no `"private"`, no base64 blobs ≥ 40 chars).

**If Q3 = B**: §3.5 does not exist; the gap + its deferral destination are recorded in §8 and
the README's rotation section.

### 3.6 The rotation drill (the *Done when* evidence)

**Automated** (§4) + **live walk** recorded in §10 (W1): a real `asmita` binary, dev Postgres,
default config (TTL now 0), a signed `id_token` obtained over a PKCE code flow (request shapes
mirrored from `cmd/asmita/authn_integration_test.go`), then:

1. JWKS before rotation → kid set + `alg`/`use` assertions, **no private material** in the body.
2. `asmita rotate-signing-key -tenant <slug>` (grace) → **immediately** re-fetch `/keys`:
   old kid present (retiring) + new kid present (active); the original `id_token`'s kid still
   resolves in JWKS; a second login's `id_token` carries the **new** kid.
3. `asmita rotate-signing-key -tenant <slug> -alg <family>` (multi-family tenant, Q2=A) →
   the other family's kid unchanged.
4. `asmita rotate-signing-key -tenant <slug> -force` → old kid **absent** from `/keys` on the
   first fetch (containment with no TTL window — this is the Q1=A payoff).
5. Audit rows (if Q3=A) read straight from the audit schema; server log checked for
   ERROR/panic.

The **integration tests R1–R5** encode the same proofs against the test server so the drill
survives CI: they run rotation **cross-process-equivalent** — via `authn.RotateSigningKey` on a
`tenancy.NewSystemPool` handle while the httptest server serves JWKS (exactly the CLI/server
process split), reusing the `newOIDCEnv` harness (`logout_integration_test.go:141-171` shows the
existing JWKS-fetch + Ed25519-verify pattern to copy).

**Harness additions** (same file, minimal): expose the env's tenant (`tenancy.Tenant`), master
key, and a system-pool constructor on the env struct if not already reachable — noted in §11.

### 3.7 Hardcoded keys — script fix + the repeatable audit

**Fix (K1/K1b — `scripts/oidc-conformance.sh:50,51`)** — replace both fixed defaults with
keys that are **stable across runs but never in the repo**. Pure per-run randomness is wrong
here (critic F2): the script targets the *persistent* dev DB, `seed-oidc-conformance` is
idempotent (`authn.go:446` → `Generate`'s fast path returns the stored kid without re-sealing),
and signing unseals the stored blob with the master in effect at seal time
(`keystore.go:303` fails closed on a foreign master) — so a fresh key on run ≥ 2 would break
**token issuance** while discovery/JWKS still pass. Mechanism (pinned):

```sh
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
```

*Fail-closed chain (critic R2 — corrected citations)*: when generation runs, the `command -v`
guard aborts on a missing tool; `set -eu` fires on the plain `openssl rand` assignments; and
even an empty key that slips through is fatal at startup — `internal/config/config.go:162-163`
(`decodeKey` refuses an empty/short `AUTHN_SIGNING_KEY_MASTER`) and
`modules/authn/authn.go:403-404` (the master-key check) — so the OP never serves with weak
material.
*Known caveats (documented, accepted)*: (i) deleting `.tmp/oidc-conformance.env` while the dev
DB persists ⇒ run ≥ 2 fails closed at token issuance (same class as any master-key change) —
recovery is to reset the conformance tenant's keys or restore the file; (ii) a **corrupt or
empty** env file (e.g. a crashed generation) ⇒ **delete `.tmp/oidc-conformance.env` and re-run**
— the file never self-heals, so the caveat must say so. *Rejected alternative*: wiping +
re-seeding `signing_keys` every run (destructive on a shared dev DB; A is non-invasive).

**Audit definition (repeatable; scope = tracked files via `git ls-files`)**:

| Pattern | Rule |
| --- | --- |
| P1 — `BEGIN … PRIVATE KEY` blocks | any match ⇒ classify below; PEM in *executable* files ⇒ violation |
| P2 — `AUTHN_SIGNING_KEY_MASTER` / `AUTHN_TOKEN_CRYPTO_KEY` assigned a **literal** value | violation in `.go`/`.sh`/`.yaml`/`.yml` (an ephemeral `$(openssl rand …)` or unset-required guard is fine) |
| P3 — base64 literals ≥ 40 chars assigned to `*KEY`/`*MASTER`/`*SECRET` identifiers | classify below |
| P4 — `HS256`/`HS512` shared-secret literals | classify (expected: none — we ship **no HS\\*** keys, `016` §7.7) |

**Verbatim commands (A1 runs these exact lines; scope = tracked files only):**

```sh
# P1 — PEM private-key blocks (file:line per match)
git ls-files | xargs grep -nE 'BEGIN (RSA |EC |DSA |OPENSSH )?PRIVATE KEY' || true
# P2 — literal-valued key env assignments in executable files
git ls-files | grep -E '\.(go|sh|ya?ml|json|env|toml)$' | xargs grep -nE \
  'AUTHN_(SIGNING_KEY_MASTER|TOKEN_CRYPTO_KEY)=[^$(]|\$\{AUTHN_(SIGNING_KEY_MASTER|TOKEN_CRYPTO_KEY):-[^$]' || true
# P3 — long base64 literals ASSIGNED to key-ish identifiers (assignment anchor kills
#      filename/path noise like keyboard.md — critic R3)
git ls-files | xargs grep -nE '[A-Za-z0-9+/]{40,}={0,2}' \
  | grep -Ei '(key|master|secret)[A-Za-z0-9_]* *[:=]' || true
# P4 — HS* shared secrets
git ls-files | xargs grep -nE 'HS(256|384|512)' || true
```

**Classification (every match recorded in §10 with its verdict)**: (a) *functional* key used by
code when the env is unset ⇒ violation — must be fixed; (b) *educational example* key material in prose docs and vendored non-code assets
(`.md`, vendored `.json`) ⇒ allowed **with the match listed and justified** (e.g. the vendored
`.opencode/skills/golang-security/references/secrets.md` reference — never imported by any
Asmita binary; our own research report quotes the old script literal in prose) — a match with
**no actual key material** (URL/commit-SHA text merely co-occurring with a key-ish word) is
recorded as a *false positive* in the same table — §8 **Q4** pins
this allowlist scope; (c) gitignored/local files (`.tmp/*`) ⇒ out of scope by construction
(`git ls-files` never sees them); (d) **reject-list / test-vector literals in executable files**
(e.g. the `HS256` deny-list vectors in `jose_test.go:14`, `keystore_test.go:29`,
`token_test.go:39-40`) ⇒ allowed with justification: they assert an algorithm is *refused*,
never used as a secret (critic R3 — bucket added so P4's hits have a home). **Local-dev
DB/login passwords** (compose defaults) are *credentials for local dev*, not cryptographic keys —
out of M2.8's scope, already owned by M6.4's broader *no-secrets-in-repo audit* (§0.4).

### 3.8 Signature / behavior change summary

| Symbol | Before | After | Callers touched |
| --- | --- | --- | --- |
| `keystore.Generate` | any-active SELECT, PK-only conflict | family-scoped SELECT + `ON CONFLICT DO NOTHING` + winner re-select | none (signature unchanged) |
| `createKey` | `(string, error)` | `(string, bool, error)` | 4 internal call sites (`keystore.go:94,116,154,214`) — F4 |
| `keystore.Rotate` | `(string, error)`, one family assumed | `([]string, error)`, family-scoped / all-families, trailing `rec` if Q3=A | `authn.RotateSigningKey`; tests `_:133,144` (`[]string`-compatible) + `internal/…:146` (Q3=A arg) |
| `authn.RotateSigningKey` | `(string, error)` | `([]string, error)`, trailing `rec auditcontract.AuditRecorder` if Q3=A (nil ⇒ skip) | CLI print loop; `modules/authn/keystore_integration_test.go:133,144` |
| `authn.RotateSAMLKey` / `keystore.RotateSAMLKey` | unchanged | trailing `rec` if Q3=A | CLI print unchanged; `internal/keystore/keystore_integration_test.go:146` (Q3=A) |
| `config.JWKSCacheTTL` default | `300s` | `0` | `config_test.go:44` |
| `signing_keys` | no active-key uniqueness (OIDC) | partial unique `(tenant_id, algorithm)` | migration `000016` |
| `signing_keys.state='next'` | unused | **still unused** (C6) — unless Q1=C | — |

---

## 4. Test plan (enumerated — every assertion)

**Migration**

- **M1** — `000016` replay: up → up (idempotent, no-op) → down → up green; after up,
  `ux_signing_keys_active_oidc_tenant_alg` exists (`pg_indexes`), after down it does not.
- **M2** — reconciliation: with the index dropped in-test, insert a legacy double-active pair
  (same tenant+alg), run the migration's exact `UPDATE` (test-local copy of the file's
  statement), then recreate the index ⇒ kept row = newest (`state='active'`), other =
  `state='retiring' AND retire_after IS NOT NULL`; replay the UPDATE ⇒ 0 rows affected.
- **M3** (only if Q3=A) — `000004_system_batch_audit` replay up → up → down → up in its
  harness home **`cmd/asmita/internal/migrate/audit_migration_integration_test.go`** (existing
  audit-migration replay; it already points `os.DirFS` at `modules/audit/migrations`, line 31);
  after `up` assert **both** privileges (critic F1 — table-only asserts are a false green while
  schema `USAGE` is missing): `has_schema_privilege('system_batch','audit','USAGE')` **and**
  `has_table_privilege('system_batch','audit.audit_log','INSERT')` are true; after `down`, both
  false. (Guard: without the pair, R5 fails `42501`.)

**Unit** (`modules/authn` + `internal/config`)

- **U1** — `config_test`: `ConfigFromEnv()` default `JWKSCacheTTL == 0` (updated line 44).
- **U1b** (Q5=A) — `config_test` subtest `jwks ttl zero allowed`: explicit
  `AUTHN_JWKS_CACHE_TTL=0s` ⇒ `FromEnv()` succeeds with `JWKSCacheTTL == 0`; `-1s` ⇒ error
  (negative still rejected — fail-closed preserved).
- **U2** — `models_test` (kept): `keyCache` with `ttl <= 0` ⇒ `get` always misses, `put` no-ops
  (the default posture is exercised by the existing "off" case).
- **U3** — `keystore` unit: `canonicalAlg("") == defaultAlg`, unknown ⇒ `ErrUnsupportedAlg`
  (guards the new pre-lookup canonicalization).

**Integration — keystore (`internal/keystore`, real DB)**

- **I1** — family-scoped `Generate`: tenant with active EdDSA → `Generate("EdDSA")` returns the
  **same** kid, 1 row; `Generate("RS256")` mints a second row ⇒ 2 active rows, distinct
  families; `Generate("")` ⇒ EdDSA kid (default).
- **I2** — concurrent `Generate` (8 goroutines, same tenant+alg, barrier-started): no error, **1**
  active row afterwards, all returned kids equal that row's kid. (Best-effort race coverage — the
  pool may serialize; I2b is the deterministic proof of the conflict branch.)
- **I2b** — deterministic `!inserted` proof: new file
  `modules/authn/internal/keystore/keystore_race_integration_test.go`
  (`package keystore`, `//go:build integration` — internal access is required because
  `createKey` is unexported and the existing integration file is `package keystore_test`):
  call `createKey` twice for the same tenant+family ⇒ first returns `inserted == true`, second
  `inserted == false` **without error**, and the re-select path returns the first `kid`.
- **I3** — `Rotate(alg="RS256")` on a two-family tenant: EdDSA row byte-identical (kid,
  `created_at`), RS256 old row → `retiring` + `retire_after = now()+grace`, new RS256 active;
  returns exactly 1 kid.
- **I4** — `Rotate(alg="")` (Q2=A) on a two-family tenant: **both** families' kids change,
  returns 2 kids ordered by algorithm, each family exactly 1 active, both old rows `retiring`.
- **I5** — `Rotate(alg="")` on a zero-key tenant ⇒ mints the default family (today's behavior).
- **I6** — forced rotation: outgoing row `state='retired'`, `retire_after IS NULL`; a subsequent
  `KeySet`/JWKS-shaped SELECT does not return it.
- **I7** — prune sweep: an expired `retiring` row (incl. a §3.1 demoted duplicate) is deleted by
  the next rotation's prune; unexpired `retiring` rows survive.
- **I8** — invariant enforcement: direct `INSERT` of a second active row for an existing
  tenant+alg fails with unique violation (23505); a second **family** inserts cleanly.
- **I9** — concurrent `Rotate` (2 goroutines, `alg=""`): both succeed, no 23505, each family
  ends with exactly 1 active row. (Concurrent runs may *cascade*-rotate — the loser's retire
  step matches the winner's fresh key and rotates again; the assertion is invariant-level:
  one active key per family, no error, every returned kid exists.)
- **I10** (critic F1 regression) — scoped rotate of an ABSENT family: `Rotate(alg="RS256")` on
  an EdDSA-only tenant mints a new **active RS256** row (never the default family, never
  returning the existing EdDSA kid), EdDSA row byte-identical, nothing retired ⇒ one active
  row per family (design §3.3 *"mint it if the tenant has none"*).

**Integration — drill (`cmd/asmita/rotation_integration_test.go`, full server)**

- **R1 — grace-rotation continuity**: login → `id_token` kid = K1 → JWKS contains K1 → rotate
  (grace, via `authn.RotateSigningKey` on a *system pool* — the CLI's cross-process path) →
  first `/keys` fetch **immediately** shows K1 **and** K2; K1's public key still verifies the
  original `id_token` signature (ed25519 verify, `logout_integration_test.go` pattern); a new
  login's `id_token` kid = K2 and verifies against K2's JWKS entry.
- **R2 — forced containment**: `-force` → K1 absent from the first `/keys` fetch; verifying the
  pre-rotation token fails with *kid not in key set*; a fresh token (K2) verifies.
- **R3 — family-scoped rotation over the wire**: two families live → `-alg RS256` → JWKS still
  holds both families, EdDSA kid unchanged, RS256 kid new; `SignatureAlgorithms`-equivalent JWKS
  `alg` set = both.
- **R4 — JWKS content & key-id hygiene**: every key carries non-empty `kid`, `alg` ∈
  {EdDSA,RS256,RS384,RS512,ES256,ES384,ES512}, `use:"sig"`; kids unique across the set; the raw
  body contains **no** private fields (`"d":`, `"p":`, `"k":` absent) and no `certificate_pem`.
- **R5 — audit row (only if Q3=A)**: after one rotation exactly **one** new `audit.audit_log`
  row for that tenant with `action='authn.signing_key.rotated'`, `actor='system'`,
  `entity='tenant/<id>'`; payload **unmarshalled** (not string-compared) to exactly the four
  declared keys `{kids, alg, force, purpose}` with `alg == ""` for an all-family rotation, and
  no value containing key material (no field outside the four; every `kid` matches the
  `t{tenant}-{uuidv7}` shape; no base64 blob ≥ 40 chars).
- **R6 — default-posture freshness**: server built with `ConfigFromEnv()` defaults (TTL 0)
  serves the new kid on the **first** fetch after rotation (proves the Q1=A fix at the level the
  operator actually runs; pairs with U1).

**Static / audit**

- **A1** — the §3.7 audit run (P1–P4 over `git ls-files`) completes and its **classification
  table** is recorded in §10: every match listed with verdict; zero (a)-class matches remain.

**Walk** — **W1** (live binary, §10): the §3.6 script with recorded commands + outputs.

---

## 5. Same-change docs

| Doc | Edit |
| --- | --- |
| `016` §7.7 | "one active signing key" → **one per (tenant, algorithm) family**; `Generate`/`Rotate` family-scoped + rotate-all semantics; **line 616** cache sentence corrected *and* updated: the implementation caches the whole set **per tenant** (not keyed by `kid`) and the default is now `0` = always-fresh JWKS, non-zero TTL caveat (Q1-A) |
| `016` §7.9b (line 657) | `AUTHN_JWKS_CACHE_TTL` default `300s` → `0` |
| `016` §13 #17 | disposition: **resolved** — user decision A 2026-12-01 (Q-0), DDL in `035` §3.1; row stays as history with ✅ pointer |
| `000007_saml_sp_key.up.sql` | comment line realigned to invariant A (comment-only) |
| `modules/authn/README.md` | keystore/rotation section: invariant A, rotate-all, `-alg` scoping change (was family-switch), TTL default, audit row (if Q3=A), known limitation (no family-removal) |
| `modules/audit/README.md` (only if Q3=A) | module-dossier rule: document the `system_batch` schema-`USAGE` + `INSERT` grant (`000004`) and *why* instance jobs write audit rows |
| **P6 sweep (same change — hits pre-enumerated by critic F5, not deferred to build time)** | (a) `cmd/asmita/authn.go:141-150` flag help + usage strings — *"(default: keep the outgoing key's)"* becomes wrong under rotate-all → rewrite to *"families to rotate (default: all active families)"*; (b) `keystore.Generate` doc comment (`keystore.go:76`: *"creates an active OIDC signing key if none exists"* → *"…if none exists for that algorithm"*); (c) `keystore.Rotate` doc comment rewritten with §3.3; (d) `docs/designs/UX-design/024-console-wireframes.md:446` — *"pending user decision before M2.8 DDL"* is **false since Q-0 (2026-12-01)** → amend to *"decided 2026-12-01 — 035 §3.1"*; (e) `docs/designs/UX-design/spec.md:299` + `docs/designs/UX-design/028-handoff-spec.md:278` — same stale *"pending"* decision rows → same amend; (f) `modules/authn/README.md:182` (*"install one active key without duplicating"*) → *"…one active key per algorithm family"*; (g) `modules/authn/README.md:244` env row `AUTHN_JWKS_CACHE_TTL … 300s` → `0` (named explicitly, F5); (h) final repo-wide grep `one active key|one active signing key` across `docs/**` + `*.md` — any hit **not** listed here must be either amended the same way or justified as dated read-only history (`docs/research/**` — justify) before close |
| `docs/STRUCTURE.md` §5 | **no change** — the `AUTHN_*` row (line 307) points at `016 §7.9b`, which is updated |
| Research | `2026-12-02-technical-jwks-rotation-key-handling.md` (created 2026-12-02, Markdown-only) |
| HTML companions | `035.html` (this doc, at presentation) + **`016` regenerated** (its `.md` changes) |

---

## 6. Rollback

- **Migration**: `down` drops the index (one statement); demoted duplicates stay `retiring`
  (never re-promoted — they were never a valid state; documented in §3.1). If Q3=A ships,
  `000004`'s `down` revokes the `system_batch` audit INSERT grant (rotation then fails closed
  at the audit append — the tx rolls back, no partial state).
- **Code**: all changes are additive/toggle-shaped; revert the commit to restore prior
  behavior (the index is harmless to old code — old `Generate`/`Rotate` simply don't know about
  it; the *reconciliation* is the only one-way step).
- **Config**: setting `AUTHN_JWKS_CACHE_TTL=300s` in any environment restores the old default
  *deliberately* — README warns this re-opens the staleness window (§3.4).
- **Script**: previous script revision is in git history if a pinned key is ever wanted locally
  (callers can export their own).

---

## 7. Dependencies & sequencing

No build predecessor (M2.7 closed; invariant decision in hand). Internal order:

```
000016 DDL (+ 000007 comment)  →  createKey/Generate/Rotate (§3.2/3.3, incl. []string ripple)
  →  config default (§3.4)  →  000004 audit grant + recorder (§3.5, only if Q3=A)
  →  tests §4 (M/U/I/R)  →  script fix (§3.7) + audit run A1  →  docs §5  →  verify §10
```

---

## 8. Open questions (presented to the user, one at a time)

**Q-0 (already answered — recorded for the file).** *What is the true "one active OIDC key"
invariant?* → **A: one active per (tenant, algorithm family)** (user, 2026-12-01). Drives
§3.1–§3.3; discharges `016` §13 #17.

**Q1 — How should rotation beat the JWKS cache?** (research §3, F2; the drill-breaking defect)

| | Option | Window after rotation | Cost |
| --- | --- | --- | --- |
| **A ✅ rec** | Default `AUTHN_JWKS_CACHE_TTL` → `0` (fresh JWKS always; knob kept, caveat documented) | **0** | one config default + one test line; no code (`keyCache` already no-ops at 0) |
| B | Keep 300s; rotation writes `authn.v1.signing_key.rotated` in-tx; authn's relay invalidates the tenant entry | ≈ relay poll | new event contract + relay hook + CLI outbox wiring — the only consumer is this hook |
| C | Activate reserved `next`: pre-publish → dwell ≥ TTL → switch (`KeySet` publishes `active,next,retiring`) | 0 (with dwell) | two-step CLI choreography + `KeySet` query change + operator timing discipline |
| D | Document only; drill tests force TTL=0 | ≤ TTL in prod | defect survives default posture |

*Why A*: smallest change that fully closes the outage class; JWKS reads are cheap and
event-driven; the conformance script already runs at 0. B/C buy a cache whose workload doesn't
need it; D leaves the bug in.

**Q2 — What does `rotate-signing-key` without `-alg` mean now (two families live)?**

| | Option | Effect |
| --- | --- | --- |
| **A ✅ rec** | Rotate **every** active family in one tx (returns all new kids) | one command rotates the tenant fully — what an operator means by "rotate"; `-alg X` = just that family; return type `[]string` (ripple is `_`-compatible) |
| B | Rotate the default family (EdDSA) only | single-kid return stays; other families silently never rotate unless `-alg` is used |
| C | Require `-alg` (error on empty) | most explicit; breaks today's default and the M2.1 integration tests' `alg=""` calls |

**Q3 — Should rotation write an audit row?** (research S13/F5; outside the literal *Done when*)

| | Option | Effect |
| --- | --- | --- |
| **A ✅ rec** | In-tx `authn.signing_key.rotated` for **both** rotate commands (`rotate-signing-key` + `saml-sp-key -rotate`), nil-recorder posture for tests, no outbox | key lifecycle becomes forensically traceable; closes a rule-3 gap the review itself found; +1 test (R5) |
| B | No audit in M2.8 | consistent with today's unaudited CLI mutations; recorded as a deferred gap for M6.1 evidence-readiness — but a security review that adds a drill while rotation stays untraceable invites re-work |

**Q4 — What is the allowlist scope for the hardcoded-key audit?** (§3.7 classification)

| | Option | Effect |
| --- | --- | --- |
| **A ✅ rec** | Prose `.md` matches are allowed **only** with the match listed + justified in §10 (vendored skill example PEMs, our quoted test vector); executable files: **zero** fixed key literals | honest, auditable, doesn't edit vendored third-party content |
| B | Strict — no PEM/base64 key literal anywhere tracked | requires scrubbing/rewriting `.opencode/skills/golang-security/references/secrets.md` (vendored skill — diverges from upstream for no security gain) |

**Q5 — Should an explicit `AUTHN_JWKS_CACHE_TTL=0` parse, or be a boot error?** (build-time
discovery 2026-12-02: §3.4's pinned helper contradicts §3.4's own evidence)

The §3.4 build plan pins `envDuration("AUTHN_JWKS_CACHE_TTL", 0)`, but `envDuration` rejects
**any** non-empty value ≤ 0 (`config.go` *"must be positive"*) — so an explicit `0`/`0s` is a
boot error, while the same §3.4 cites `scripts/oidc-conformance.sh:62`
(`AUTHN_JWKS_CACHE_TTL=0s`) as supporting evidence. Empirically confirmed at build time: with
`DATABASE_URL` set (as the script sets it), the server exits `1` with
`authn config invalid: authn: AUTHN_JWKS_CACHE_TTL must be positive` **before**
`gateway listening` — a latent breakage present since M2.1 (CI never runs that script).

| | Option | Effect |
| --- | --- | --- |
| **A ✅ rec** | `envDurationAllowZero(..., 0)` — explicit `0`/`0s` = disable (identical to the default); negative still rejected | coherent: the knob's zero value *is* the shipped default, so writing it must work; **fixes the conformance script as written**; same-file precedent `AUTHN_SESSION_PURGE_INTERVAL` (0 = disable ticker); §3.4's evidence citation stays true; deviation = one helper name, recorded here |
| B | Keep `envDuration` (design-literal) — explicit 0 = boot error; **delete** the script's now-redundant `AUTHN_JWKS_CACHE_TTL=0s` line | zero helper deviation, but "0 = the default, yet writing 0 fails" incoherence for operators, and §3.4's evidence sentence must be amended to match the removed line |

*Why A*: the failure mode of B is a confusing boot error on the shipped default's own value,
and B additionally forces an evidence rewrite; A's cost is one helper name with an in-file
precedent, plus the script (which the design already relies on) keeps working unmodified.

### §8 answers (user, 2026-12-02) — one at a time, all at the recommended option

| Q | Answer | Resulting change to this doc |
| --- | --- | --- |
| **Q1** | **A** — default `AUTHN_JWKS_CACHE_TTL` → `0` | §3.4 is the build plan as written (`config.go:100` default + `config_test.go:44` assertion + `016` §7.9b/line-616 doc rows); R6/U1 prove the default posture; no B/C/D work |
| **Q2** | **A** — rotate every active family in one tx | §3.3 is the build plan as written: `keystore.Rotate`/`authn.RotateSigningKey` → `([]string, error)`, CLI prints one line per kid; family-removal stays a documented limitation |
| **Q3** | **A** — in-tx `authn.signing_key.rotated` for **both** rotate commands | §3.5 activated as written: trailing `rec auditcontract.AuditRecorder` (nil ⇒ skip), `000004` grant pair migration, marshal-first `Entry`, tests M3 + R5 live; no outbox event (no consumer) |
| **Q4** | **A** — list-and-justify prose matches | §3.7 classification (a)–(d) as written: executable files zero-tolerance; prose/vendored matches listed with verdict (incl. false-positive bucket); §10 records the ~17-row table |
| **Q5** | **A** — `envDurationAllowZero` (explicit `0`/`0s` = disable) | §3.4 helper line amended (`envDuration` → `envDurationAllowZero`) with the boot-break evidence; new `config_test` subtest `jwks ttl zero allowed` pins `0s` ⇒ `JWKSCacheTTL == 0` and `-1s` ⇒ error (§4 U1b); `scripts/oidc-conformance.sh:62` left as-is — now correct |

**Status flipped to `APPROVED` by the user in chat, 2026-12-02.**

---

## 9. Grill record

### Round 1 — self-grill (`design-grill` skill), 2026-12-02

**Priority & scope**: product/security → **now** (log table §0.4; tooling → M6.4).

**Restate (§1)**: goal — prove JWKS rotation end-to-end, close the invariant-A DDL + the
family-scoping it forces, fix the post-rotation JWKS staleness, and make "no hardcoded keys"
literally true. Non-goals — SAML drill, family-removal, secret-scanner tooling, RP-side
behavior, HSM. Contract impact — events: **none** (default answers; Q1=B would add a
first-version subject), openapi: none, db: `authn.signing_keys` index + states (+ `audit.audit_log`
grant if Q3=A). Extension surface — §0.5: no new seam; algorithm list **sealed** (security
allow-list); audit recorder = existing contract seam.

**Grill answers 1–17**

1. **Simplest version / deletable?** Literal Done-when = script fix + drill only; the invariant
   DDL is the task's named DDL (MILESTONES lineage) and family-scoping is *forced* by it (today's
   `Rotate` would violate the new index — §3.3), the cache fix is forced by the walk at default
   posture (§0.1), the audit row is gated behind Q3 rather than smuggled in. Nothing else could
   be deleted without breaking a Done-when half.
2. **Alternatives?** Q1 A/B/C/D, Q2 A/B/C, Q3 A/B, Q4 A/B — each with cost (§8).
3. **10x break point?** `/keys` without cache = one indexed SELECT per *event-driven* fetch
   (rate-limiting owns abuse — §3.4); rotate-all keygen is bounded by family count (≤7 allow-listed)
   inside one operator tx; migration `UPDATE` is a one-time window over a small table. No
   scaling cliff in scope.
4. **Contract change?** None by default. Q1=B → new subject `authn.v1.signing_key.rotated` at
   first version (additive; §0.5).
5. **Immutability?** Audit rows append-only (INSERT only; `000001` trigger enforces);
   `signing_keys` is a lifecycle table by design; reconciliation mutates `state` only.
6. **tenant_id + region?** No new tables; audit `Entry` carries both; index is tenant-scoped.
7. **PEP/PDP?** No authorization decision here — rotation is an instance job gated by system-DB
   access; signing still fails closed without an active key (C4). Deny-closed holds.
8. **Secrets/PII?** Master key env-only; script keys become ephemeral; audit payload = kids only.
9. **Other service's DB?** No — all SQL is `authn.*` (owned) + `audit.audit_log` **through the
   contract** `RecordAudit(ctx, tx, …)` (same seam as `internal/mfa`).
10. **One tx?** Yes — audit append (Q3=A) joins the rotation tx before COMMIT; outbox only under
    Q1=B (same tx). Migrations are DDL, not module mutations.
11. **Layout holds?** Zero new modules; only `cmd` + `modules/authn` (+ one `modules/audit`
    migration with M2.7 `034b` precedent).
12. **SPI/seam?** §0.5 — no new seam (rule 10: one implementer); algorithm allow-list sealed
    with reason; audit recorder = existing interface + default (`audit.NewStore`).
13. **Deps?** None added; `openssl rand` for the script is guarded by an explicit
    `command -v` check (mirroring the script's existing docker guard) — and the guarantee is
    fail-closed config: plain assignments trip `set -eu`, an empty key is refused at
    `internal/config/config.go:162-163` (`decodeKey`) / `modules/authn/authn.go:403-404`
    (critic F8/R2 — no repo script currently calls `openssl`; the claim rests on the
    fail-closed posture, not on precedent).
14. **Minimal diff?** ~migration 20 lines, keystore ~80 changed, config 2, cmd ~10, script 3;
    no deletions available (the cache stays as an opt-in knob).
15. **Proof/rollback?** §4 enumerated tests + W1 walk + A1 audit; §6 rollback per artifact.
16. **Task?** M2.8 / GH #85 — Done-when restated in the header and split across §3.6 (rotation
    exercised) + §3.7 (no hardcoded keys).
17. **From the doc alone?** Post-fix audit: every signature, SQL statement, file, edge and
    assertion is pinned (§3.1–§3.8, §4); the only walk-time open item is the exact curl
    transcription of the PKCE flow, recorded in §10 as evidence (precedent: `032ed`/`032ec`
    walks), not an implementation guess.

**Failure-mode probes**

- **P1 tenancy/RLS** — ✅ pass after fix: every statement traced — migration runs as owner
  (superuser dev role; `000007` precedent for DDL on `signing_keys`); `Generate`/`Rotate` run on
  the **system pool** (`system_batch`, same as today's `Rotate`); `KeySet` untouched (tenant pool
  + `SET LOCAL` via `s.begin`); the audit insert rides the rotation tx and `audit_log` has **no
  RLS** — but **the original draft was BLOCKER-shaped**: `system_batch` lacks INSERT on
  `audit.audit_log` (only `tenant_app`, `000002:19`) ⇒ `000004` grant migration added (§3.5),
  pinned by M3. — **finding F1, applied**.
- **P2 branch-equivalence** — ✅ pass: `Generate`/`Rotate` found/miss branches are operator-path
  (no untrusted observer, no auth decision, no user-visible error-text divergence); the login
  path (`SigningKey`, `SignatureAlgorithms`) is unchanged.
- **P3 error taxonomy** — ✅ pass: `ErrUnsupportedAlg` reused (existing sentinel, CLI-exit
  mapping unchanged); `!inserted` re-select `ErrNoRows` ⇒ wrapped non-sentinel "active key
  missing after conflict" ⇒ non-zero exit; no PII/secret in any error; all failure paths abort
  before commit (deny, never "rotated").
- **P4 call sites & test feasibility** — ✅ pass after fixes: every new member has a caller
  (`inserted` → 5 sites; `[]string` → CLI + `_`-compatible tests; recorder → both CLIs, nil in
  tests); I2's conflict branch was **not deterministically reachable** from the external test
  package ⇒ **I2b added** (internal test file, `createKey` ×2) — **finding F2, applied**;
  `gwycontract` import path pinned to `modules/gateway/contract` (evidence `mfa/service.go:23`).
- **P5 read/write validation** — ✅ pass: pre-lookup `canonicalAlg` applies to the write path
  only; read paths query stored canonical values (no behavior change on reads); the new index
  constrains writes only.
- **P6 reconciliation** — ✅ pass after fixes: stale artifacts enumerated and scheduled in §5 —
  CLI flag help (`authn.go:141-150`), `Generate`/`Rotate` doc comments (`keystore.go:76,170`),
  `000007` comment, `016` §7.7/§7.9b/§13 + the line-616 *keyed-by-kid* doc-vs-code divergence,
  repo-wide "one active key" grep sweep — **finding F3, applied**.

**Findings**: 3 applied (**1 BLOCKER** F1 = audit grant, **2 MAJOR** F2 = I2b reachability,
F3 = P6 sweep) · 0 open. Doc amended in-place; §3.5/§4/§5/§6/§7 carry the changes.

**Verdict (round 1)**: **APPROVED WITH CHANGES** — all three findings applied above; the
changed parts are re-grilled with round 2's scope.

### Round 2 — independent critic (`design-critic` agent), 2026-12-02

**Verdict: REWORK** — 2 BLOCKERs, 4 MINORs, 3 NITs. All nine applied in-doc (dispositions
below). The critic's consistency check of round 1: *"consistent with the document as observed"*,
with two caveats now folded in — (a) round 1's F1 fix was **incomplete** (missing schema
`USAGE`), (b) round 1's "inserted → 5 sites" figure was wrong vs code (4).

| # | Sev | Finding (quote) | Disposition |
| --- | --- | --- | --- |
| **F1** | BLOCKER | §3.5's `GRANT INSERT` alone is insufficient — `system_batch` has **no `USAGE` on schema `audit`** (only `000002:18` grants it to `tenant_app`); live proof: `has_schema_privilege('system_batch','audit','USAGE')` = f, `SET ROLE system_batch` → `permission denied for schema audit`; M3's table-only assert would be a **false green** | **Applied** — `000004` now grants **both** halves (+ both `REVOKE`s in down); §3.5 cites the live proof + the per-schema-grant pattern (`directory/…000001:36`, `authn/…000001:155`); M3 asserts `has_schema_privilege` **and** `has_table_privilege` |
| **F2** | BLOCKER | Pure per-run ephemeral keys break run ≥ 2: seed is idempotent (`Generate` returns the stored kid without re-sealing), signing unseals with the master in effect at seal time (`keystore.go:303` fails closed) ⇒ token issuance dies on the persistent dev DB while discovery/JWKS still pass; the script's own comment (`:42`) documents the cross-run constraint | **Applied** — §3.7 mechanism pinned: source-or-create **gitignored** `.tmp/oidc-conformance.env` (both-set ⇒ honored, both-unset ⇒ source-or-create, exactly-one ⇒ fatal, `umask 077`), known caveat + rejected alternative (wipe+re-seed) documented |
| **F3** | MINOR | `Entry.Payload` is `[]byte` (`entry.go:25`) — the drafted literal doesn't compile | **Applied** — marshal step shown (`json.Marshal` → `Payload: payload`, mirroring `mfa/service.go:367-371`) |
| **F4** | MINOR | "five call sites" = 4 (`keystore.go:94,116,154,214`); §3.3's "no test edits required" contradicts §3.5's recorder ripple; recorder position unpinned | **Applied** — count corrected in §3.2/§3.8; §3.3 scopes the claim to the `[]string` ripple and enumerates the three Q3=A test call sites; §3.5 pins all four signatures with the **trailing** `rec` parameter |
| **F5** | MINOR | P6 sweep deferred hits the critic found in one grep — incl. three UX docs still asserting the invariant is *"pending user decision before M2.8 DDL"* (false since Q-0) + README `:182`/`:244` | **Applied** — §5 pre-enumerates (d)–(g) with amend verdicts; README `:244` named; sweep residual rule (h) tightened (amend or justify-as-dated-history before close) |
| **F6** | MINOR | Unpinned micro-decisions: CLI print either/or, M3 test home unnamed, A1 patterns prose-only | **Applied** — one pinned print format (one line per kid); M3 home = `cmd/asmita/internal/migrate/audit_migration_integration_test.go` (existing `os.DirFS` harness, `:31`); A1's four verbatim `git ls-files \| xargs grep` commands pinned in §3.7 |
| **F7** | NIT | Citation drift: `mfa/service.go:13` → `:20`; `authn.go:168` → `:176`; `authn.go:40` doesn't construct the store | **Applied** — all three corrected (`:20,23`, `:176`, construction cite = `main.go:222` only) |
| **F8** | NIT | §9 answer 13 claimed `openssl` is "already used by walk scripts" — repo grep contradicts | **Applied** — reworded to the defensible fail-closed claim (`set -eu` + `authn.go:400-401`) |
| **F9** | NIT | Reconciliation visibility depends on a superuser runner (FORCE RLS) — undocumented safe-fail path; join used `k.kid` alone vs PK `(tenant_id, kid)` | **Applied** — §3.1: composite join + runner-privilege note (lesser role ⇒ silent skip then loud 23505 at index creation ⇒ if the index exists, the demotion ran) |

**Mandatory checks reported by the critic**: research PASS · milestone tie PASS (GH #85 verified
open, M2) · scope discipline PASS · extension filter §0 PASS · hard rules PASS except rule-3
execution path (F1) · extensiveness FAIL until F1/F2 fixed (both now fixed in-doc).

**Verdict (round 2)**: **REWORK → findings F1–F9 all applied in-doc** (this record). Changed
parts: §3.1, §3.3, §3.5, §3.7, §4 (M3), §5, §9 — re-grilled in round 3.

### Round 3 — re-grill of the changed parts (round-2 fixes), 2026-12-02

**Verdict: REWORK** — F1–F9 verified **closed** (F5/F6/F8 partial closures surfaced as new
findings), but the fixes introduced/left 5 issues. All five applied in-doc:

| # | Sev | Finding (quote / evidence) | Disposition |
| --- | --- | --- | --- |
| **R1** | BLOCKER | F9's composite join referenced `r.tenant_id` but the CTE projected only `kid, rn` — live-proven on dev PG16: `ERROR: column r.tenant_id does not exist` ⇒ `000016`'s first statement unexecutable, so the whole DDL was unbuildable | **Applied** — CTE now projects `SELECT tenant_id, kid, row_number() …`; §3.1 bullet records why (quote the live error) |
| **R2** | MINOR | F8's replacement rationale wrong twice: errexit does **not** fire on command-substitution failure inside `printf` args (writes an empty key file, poisoning later runs), and the cited check is `modules/authn/authn.go:403-404` (+ `config.go:162-163` `decodeKey`), not `authn.go:400-401` | **Applied** — explicit `command -v openssl` guard (mirrors the docker guard), plain `TCK=$(…)/SKM=$(…)` assignments + non-empty assertions, corrected citations, caveat extended with *corrupt/empty env file ⇒ delete and re-run* |
| **R3** | MINOR | A1's P3 command returned 453 rows (filename/path contamination: `keyboard.md` matches `key`); P4's `HS256` hits (`jose_test.go:14`, `keystore_test.go:29`, `token_test.go:39-40`) had no classification bucket | **Applied** — P3 anchored to assignment context `(key\|master\|secret)[A-Za-z0-9_]* *[:=]`; classification bucket **(d) reject-list/test-vector literals** added with justification |
| **R4** | NIT | `mkdir -p "${ENV_FILE%/*}"` creates a *directory* named `keys.env` for a slash-less override | **Applied** — `dirname "$ENV_FILE"` |
| **R5** | NIT | §3.5 payload snippet referenced undefined `scope` | **Applied** — renamed to `alg` (the function argument), comment updated |

**Round-3 probe results**: P1–P6 all PASS except extensiveness (R1 §3.1 SQL, R2 §3.7 shell) —
both now fixed; signatures/call-site inventory, grant pair, M3 home, P6 line numbers and A1
command portability (BSD userland) all independently verified against HEAD.

**Verdict (round 3)**: **REWORK → R1–R5 applied in-doc** (this record). Changed parts: §3.1,
§3.7, §9 — re-grilled in round 4.

### Round 4 — verification of the round-3 fixes, 2026-12-02

**Verdict: APPROVED** (0 BLOCKER · 0 MAJOR · 0 MINOR · 3 optional NITs — all three applied
anyway). Evidence from the critic's live verification:

- **R1 closed — executed live**: the §3.1 statement ran against a session-temp replica —
  `UPDATE 1` demoted the older duplicate (kept the newest; other tenant/family/purpose rows
  untouched; composite join correct), replay `UPDATE 0` (idempotent), `CREATE UNIQUE INDEX`
  second run skipped, a second active insert failed 23505, tie-break `kid DESC` verified at
  identical `created_at`.
- **R2 closed**: extracted shell block `sh -n` + `/bin/sh -n` exit 0; `TCK=$(missing)` → exit 127
  under `set -eu`; guard present and scoped; env file created `-rw-------` (umask 077) and
  **sourced identically on run 2** (cross-run stability proven); exactly-one-set → exit 1;
  both-set honored; citations re-grepped exact (`config.go:162-163`, `authn.go:403-404`).
- **R3 closed, volumes re-measured**: P3 453 → **10** (2 = the script literals this fix removes,
  8 = prose false positives), P4 = 7 (4 executable = exactly bucket (d)'s named vectors), P1 = 1
  → §10's classification table is a practical ~17 rows.
- **R4/R5 closed**: `dirname` fix works (slash-less override → regular file); `scope` gone,
  `alg` + `purpose` pinned by comment.
- Probes P1–P6 all PASS; **extensiveness §0/§17 PASS** (the round-3 fail conditions are both
  executable and proven); §9 round-3 dispositions match the applied text (no overstatement).

**NITs (N1–N3) — applied in-doc** (round 4's optional polish): N1 `command -v` guard moved
inside the create branch (a caller-pinned run no longer requires openssl); N2 bucket (b) gained
the *no-key-material ⇒ false positive* clause + covers vendored non-code assets; N3 `newKids`
given its binding comment (§3.3's collected return slice).

**Verdict (round 4)**: **APPROVED → N1–N3 applied** (this record) — final confirmation round 5.

### Round 5 — final confirmation, 2026-12-02

**Verdict: APPROVED — 0 findings (0 BLOCKER · 0 MAJOR · 0 MINOR · 0 NIT). Two consecutive
clean rounds achieved (4 + 5) ⇒ grill gate met.** The critic re-ran `sh -n` + `/bin/sh -n`
(exit 0) and a PATH-restricted behaviour matrix proving N1 (both-set works **without** openssl,
exit 0; neither-set without openssl still fails closed, exit 1; reuse path openssl-free;
exactly-one-set exit 1; `-rw-------` file), verified N2/N3 wording against the doc, confirmed
§9 round-4 evidence matches its own measurements, and re-ran all six probes P1–P6 +
extensiveness §0/§17 — all PASS. *"The doc is implementation-ready from the doc alone: every
SQL statement executed, every shell path behaviour-tested, every citation re-verified against
HEAD, audit volumes measured."*

**Grill summary (5 rounds)**: R1 self-grill **APPROVED WITH CHANGES** (3 findings: audit-grant
BLOCKER, I2b reachability, P6 sweep — applied) → R2 independent critic **REWORK** (2 BLOCKERs:
schema-`USAGE` gap, cross-run key agreement + F3–F9 — applied) → R3 **REWORK** (R1 CTE BLOCKER
live-proven + R2–R5 — applied) → R4 **APPROVED** (3 NITs applied) → R5 **APPROVED, 0 findings**.
No design substance changed after round 5. **Presented to the user with §8 Q1–Q4; only the
user flips `Status` → `APPROVED`.**

---

## 10. Verify record

**Date**: 2026-12-03 · build on top of `3895b31` (the approved design + research).

### 10.1 Verify commands

| Command | Exit | Evidence / notes |
| --- | --- | --- |
| `make check` | **0** | `.tmp/check-m28.log` — build + vet + lint + boundary + unit, **0 lint issues**, no `FAIL` |
| `make test-integration` (1st run) | **2** | one failure: `TestAuthnOutboxMigrationReplay` — `version after down = 15, want 14` (the replay asserted the exact HEAD=15 it was written at; `000016` moved the authn schema HEAD to 16). **Fixed**: down-loop `for version() > 14` — the same pattern the audit replay already uses |
| `make test-integration` (2nd run) | **0** | `.tmp/check-int-m28-2.log` — **47 pkgs ok**, 0 `FAIL` |
| `make docs-links` | **0** | `.tmp/docs-links-m28.log` — **487 links** (class L 194 / class C 293); re-run after §10/§11 + the HTML regen: **487 links, exit 0** (this record adds no new links) |

Test inventory exercised: config unit **U1/U1b** (TTL-0 default + `envDurationAllowZero`), keystore unit **U3**, keystore integration **I1–I10 + I2b** (`internal/keystore` — incl. the F1 regression **I10** and the F3-fixed **I7**), module-root signing-key lifecycle tests, **R1–R6** (`cmd/asmita/rotation_integration_test.go`), migration replays **M1–M3** plus the pre-existing session/bootstrap/outbox replays.

### 10.2 Implementation critic — in-session (subagent unavailable twice)

The `implementation-critic` subagent aborted twice before emitting a verdict (1st: session timeout `ses_dc8f77809ffet4w4b2AfZnRadD`; 2nd: provider free-usage limit `ses_dc86d515effeY5pzQl2B2JcbNn`). At the user's direction ("continue"), the review ran **in-session** — the same precedent recorded in `033` §12 and `032ed` Round 3 — reviewing the diff cold after the build (generator ≠ evaluator).

**Round 1 — verdict `REWORK`** (2026-12-03):

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F1** | **BLOCKER** | `keystore.Rotate`'s scoped-mint path violated §3.3 (*"mint it if the tenant has none"*): with `alg != ""` and **no** active key in that family, `newAlgs` fell through to `[defaultAlg]`, so the call returned the **existing EdDSA kid** as if rotated, minted nothing, retired nothing, and appended a misleading audit row (`alg:"RS256"`, `kids:[<EdDSA kid>]`). No test covered family-absent scoped rotate (I3 = family exists, I5 = `alg=""`) | **Applied** — `var scoped string` hoisted after `canonicalAlg`; `newAlgs` is now a `switch` (`scoped != ""` → `[scoped]` · else outgoing-derived · else `[defaultAlg]`); regression test **I10** `TestRotateScopedMintsAbsentFamily` added (+ the §4 I10 row) |
| **F2** | observation | M2's reconciliation test runs a test-local copy of `000016`'s UPDATE instead of the file itself | **Dispositioned as-designed** — §4 M2 explicitly prescribes *"test-local copy of the file's statement"*; drift is covered by M1's real-file replay + the migrations-are-immutable rule. No change |
| **F3** | test defect (surfaced running the round) | I7's fixture used `now() $3` with `$3='- interval '1 second''` — a bind parameter is not textual substitution ⇒ `syntax error at or near "$3"` | **Applied** — `now() + make_interval(secs => $3)` with `float64` secs (`-2` / `3600`) |

**Round 2 — verdict `APPROVED`** (2026-12-03): cold re-read of the fixed `Rotate` (`scoped` now covers both mint-absent and rotate-existing with an identical value; the audit payload stays consistent; ordering/capacity unchanged), **I10 green**, **R1–R6 re-run green**, no regressions.

### 10.3 A1 — hardcoded-key audit (§3.7 verbatim commands, scope = `git ls-files`)

| Pattern | Hits | Classification | Verdict |
| --- | --- | --- | --- |
| P1 `BEGIN … PRIVATE KEY` | **1** | `.opencode/skills/golang-security/references/secrets.md:189` — a vendored skill's PEM-header *table row* (text, not key material) → **(b)** | **pass** |
| P2 literal key-env assignments | **3** | `scripts/oidc-conformance.sh:55,57` (set/unset **guards**, no literal) · `:67` (`printf …%s` fed by `$(openssl rand …)`) → **false positives** (the rule allows unset-guards + ephemeral generation) | **pass — zero (a)**: the pre-fix literal default (research K1) is gone from the script |
| P3 ≥40-char base64 under a key-ish anchor | **12** | 11 × URL/prose co-occurrence (`keycloak…`, `residentKey:'required'` URLs, commit SHAs, the design's own §3.7 table echoed in `035.html:433,446`) → **false positives**; 1 × `docs/research/2026-12-02-…md:212` quotes the **pre-fix** script literal in prose → **(b)** (allowed by §3.7; imported by no binary) | **pass — zero (a)** |
| P4 `HS256/384/512` literals | **13** | 4 × reject-list/test-vector lines in executables — `jose_test.go:14`, `keystore_test.go:30`, `token_test.go:39,40` → **(d)** (they assert an algorithm is *refused*, never used as a secret); 9 × prose/self-reference (`evals.json`, vendored `architecture.md`, `iam-pitfalls-and-cves.md:32`, `035.md`/`035.html` describing the pattern) → **(b)/(FP)** | **pass — zero (a)** |

**No functional (a)-class key anywhere in tracked executable files** — M2.8's *no hardcoded keys in repo/docs* half is proven and repeatable (the four commands above are the standing audit). Gitignored `.tmp/*` key files (walk + conformance env) are out of scope by construction **(c)**.

### 10.4 W1 — live rotation drill (§3.6, real binary, 2026-12-03)

Setup: fresh `.tmp/asmita-walk035` build; **`AUTHN_JWKS_CACHE_TTL` unset** (= shipped default `0`, Q1=A); `AUTHN_ISSUER_MODE=path`, `AUTHN_INSECURE=1`, port 8099, tenant `walk035`, keys from the gitignored `.tmp/walk035.env`; confidential client **`asmita-basic` + PKCE** (the engine permits an `http` redirect_uri only for a confidential code-flow client — `zitadel/oidc auth_request.go:360` — mirroring the R-test harness's `it-web` + verifier shape). Full transcript: `.tmp/walk035.out`.

| # | Step | Evidence (abridged from the transcript) |
| --- | --- | --- |
| 1–3 | build · seed (EdDSA, then RS256 = family-scoped mint) · boot + discovery | `readyz {"status":"ok"}`; JWKS-before: `alg` set `{EdDSA, RS256}` (8 keys incl. grace-retiring), every key `use=sig` + non-empty `kid`, **no** `"d":`/`"p":`/`"k":`/`certificate_pem` in the raw body |
| 4 | register A6 → A7 (no active schema ⇒ A7 self-skips) | `A6 GET 200 → POST 303 + Set-Cookie → profile→account 200` |
| 5 | login #1 (A1 → A2 → consent → code → token) | `token1 200`; `id_token kid = …01a23a82-a8d4…`, `alg: EdDSA` |
| 6 | **grace rotate** (`rotate-signing-key -tenant walk035`) | CLI printed **both** families' new kids; **first** `/keys` fetch = old + new (`jwks count: 10`); `old … still published` assertion OK |
| 7 | login #2 | consent GET **303** (grant remembered — A5 never re-rendered); `token2 200`; `id_token#2 kid = …01a23a83-4202…` = **the new active key** (`new active: True`) |
| 8 | **scoped** `-alg RS256` | `EdDSA kids unchanged` — byte-identical set before/after; the CLI minted exactly one new RS256 kid (`…01a23a83-440d…`) |
| 9 | **force** `-force` | `forced-retired kid absent on first fetch: OK` — PREV = the kid that had signed `id_token#2`; grace-retiring rows stay published by design (`remaining: 11 keys`) |
| 10 | audit rows (Q3=A) | **8 rows** (3 drill cycles), all `authn.signing_key.rotated` · `actor=system` · `subject=tenant/<uuid>` · payload exactly `{alg, kids, force, purpose}` — **metadata only, no key material**; grace rows `alg:"" force:false [2 kids]`, scoped rows `alg:"RS256" [1 kid]`, force rows `force:true [2 kids]` |
| 11 | server log | `no ERROR/panic lines in 36 log lines` |

**W1 COMPLETE** — every §3.6 assertion green. Walk notes: no SSO skip exists (`/login` always renders A1 — the drive mirrors the harness's A1→A2→consent shape); the register address is per-run because a duplicate A6 answers with the uniform non-usable 303; JWKS key counts accumulate across attempts because grace-retiring rows stay published until their deadline/prune — the *set* assertions are what carry the proof.

---

## 11. Manifest (files created/modified)

**Created**

| File | Why |
| --- | --- |
| `docs/research/2026-12-02-technical-jwks-rotation-key-handling.md` | the research feeding this design (done 2026-12-02) |
| `docs/designs/M2-authentication/035-token-jwks-security-review.md` + `.html` | this design + its presentation sibling |
| `modules/authn/migrations/000016_signing_keys_active_alg.{up,down}.sql` | §3.1 invariant-A DDL |
| `modules/audit/migrations/000004_system_batch_audit.{up,down}.sql` | §3.5 grant pair — **only if Q3=A** |
| `modules/authn/internal/keystore/keystore_race_integration_test.go` | I2b — deterministic `!inserted` proof (internal package) |
| `cmd/asmita/rotation_integration_test.go` | R1–R6 drill tests |
| `docs/designs/UX-design/spec.html` | §5 companion of `spec.md` (was missing; created by the same-change HTML sweep) |

**Modified**

| File | Why |
| --- | --- |
| `modules/authn/internal/keystore/keystore.go` | §3.2/§3.3: `createKey`→`(string,bool,error)` + targetless conflict, family-scoped `Generate`, family-scoped/all-families `Rotate`→`[]string`, doc comments, optional recorder (Q3=A) |
| `modules/authn/authn.go` | `RotateSigningKey`/`RotateSAMLKey` wrapper signatures (§3.5) |
| `cmd/asmita/authn.go` | CLI: one-line-per-kid print (:176), flag help rewrite (:141-150), recorder wiring (Q3=A) |
| `modules/authn/internal/config/config.go` + `config_test.go` | TTL default `300s`→`0` (+ assertion, §3.4) |
| `modules/authn/keystore_integration_test.go` · `internal/keystore/keystore_integration_test.go` | new I1–I10 (I10 = critic F1 regression); Q3=A nil-recorder args at `:133,144` / `:146`; I7 fixture fix (`make_interval`, critic F3) |
| `modules/authn/internal/keystore/keystore_test.go` | U3: `errors.Is(err, ErrUnsupportedAlg)` assertion |
| `cmd/asmita/authn_integration_test.go` | R6 default-posture drill: `oidcEnvOpts.cfg` knob (builds from `ConfigFromEnv()`) |
| `cmd/asmita/internal/migrate/authn_migration_integration_test.go` | M1 `000016` replay + outbox-replay down-loop fix (`for version() > 14`, §10.1) |
| `cmd/asmita/internal/migrate/audit_migration_integration_test.go` | M3 `000004` privilege replay (§3.5) |
| `scripts/oidc-conformance.sh` | §3.7 gitignored env-file mechanism (:50-51 + guard) |
| `modules/audit/README.md` | grant documented — **only if Q3=A** |
| `000007_saml_sp_key.up.sql` | comment realigned (comment-only) |
| `016-oidc-op-core.md` (+ HTML regen) | §5: §7.7 / line 616 / §7.9b / §13 #17 |
| `modules/authn/README.md` | §5 + P6 (f)(g) |
| `docs/designs/UX-design/024-console-wireframes.md` · `spec.md` · `028-handoff-spec.md` (+ HTML regen) | §5 P6 (d)(e) — stale *"pending invariant"* rows amended |
| `MILESTONES.md` | row tick at close (after verify) |
