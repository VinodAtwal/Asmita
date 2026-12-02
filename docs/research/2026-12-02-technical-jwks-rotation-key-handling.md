# Research: JWKS rotation, key storage & key-id handling (M2.8 inputs)

- **Date**: 2026-12-02 · **Type**: technical · **Task**: **M2.8** — *Token/JWKS security review:
  rotation drill, key storage, key-id handling* (Depends: `2.1` → **Done when**: *JWKS rotation
  exercised; no hardcoded keys in repo/docs*).
- **Feeds**: `docs/designs/M2-authentication/035-token-jwks-security-review.md` — research first,
  per AGENTS.md.
- **Blocking input already resolved**: `016` §13 #17 (the "one active key" invariant ambiguity,
  pending user decision before M2.8 rotation DDL) was decided by the user **2026-12-01** →
  **Option A: one active OIDC key per (tenant, algorithm family)**; partial unique index
  `(tenant_id, algorithm) WHERE state='active' AND purpose='oidc'`. This report assumes A and
  researches everything else.
- **Read-first / do not re-research**: OIDC OP core design `016` §7.7 (signing keys & rotation)
  and §13 #17; outbox mechanics `docs/research/2026-10-09-technical-directory-events-outbox.md`
  (relevant only to the cache-invalidation option).
- **Method**: run **in-session** — sub-agents were unusable on 2026-11-21/25 (provider
  free-usage limit; precedent `033` §12) and the **web search integration was down on
  2026-12-02** (every `websearch` query returned empty, incl. `RFC 7517`); evidence gathered via
  `webfetch` of canonical URLs + the pinned local upstream clones (`.refs/*`, pinned 2026-10-08
  per `docs/references/upstream-codebases.md`) + the Go module cache for the pinned engine
  (`zitadel/oidc v3.51.14`). The `design-critic` round for design `035` will retry the agent
  (new day) before falling back in-session. All local accesses **2026-12-02**.
- **Tier legend**: **T1** = specification / standard / official upstream code · **T2** =
  vendor-official documentation / primary source · **T3** = practitioner article or library
  README (signal only, never load-bearing alone).

---

## 0. Why

### 0.1 Problem statement

Asmita's OIDC OP signs every `id_token`/`access_token` with per-tenant keys sealed at rest
(AES-256-GCM under `AUTHN_SIGNING_KEY_MASTER`), and rotation exists as machinery
(`keystore.Rotate`, made atomic by `016` §13 #17; `asmita rotate-signing-key` CLI at
`cmd/asmita/authn.go:140`) — but **rotation has never been exercised end-to-end**, so its
failure modes are unknown; the `Generate` SELECT-then-INSERT TOCTOU that `016` §13 #17 flagged
has **no partial unique index** (the DDL was blocked on the invariant ambiguity, now resolved);
`scripts/oidc-conformance.sh:51` **hardcodes a default master key** — a literal violation of
this task's Done-when ("no hardcoded keys in repo/docs"); and research found a latent defect:
the server-side JWKS cache (`AUTHN_JWKS_CACHE_TTL`, default **300s**, get/put only, **no
invalidation**) is populated by a *different process* than the one that rotates keys, so after a
rotation the JWKS endpoint can serve a pre-rotation key set that is missing the new `kid` for up
to five minutes.

### 0.2 Value

Signing keys are the OP's trust root: every token any RP accepts hangs on them. Exercising
rotation proves the three properties the whole token system rests on — (1) rollover continuity
(old tokens verify across the grace overlap, per RFC 7517's `kid` design), (2) immediate
containment on forced rotation (compromised key stops validating), (3) key-id correctness
(RPs can always fetch a set containing the `kid` they were just handed). Fixing the cache
staleness removes a *login-outage-on-every-rotation* class defect before any operator ever runs
the command in anger; the invariant index removes a silent double-active-key race. The
hardcoded-key fix makes the Done-when literally true rather than aspirational.

### 0.3 Criticality & priority

- **Criticality**: **high, security-critical**. Blast radius if absent/wrong: (a) an untested
  rotation discovered broken during a real key compromise = the worst possible moment; (b) the
  300s stale-JWKS window = bounded outage of *all new-token validation* by every RP after every
  rotation, plus — for forced rotation — a ≤300s window where a revoked key still validates;
  (c) a hardcoded master key in a tracked script is a credential-in-repo (fails the Done-when
  literally, and would be flagged by M6.4's secret scanning). RFC 7517 §9.2 (T1): private keys
  MUST be protected from disclosure — a repo-committed key is disclosure.
- **Priority**: **now** — user-set order M2.7 → M2.8 (M2.7 closed `[x]` 2026-12-01, GH #84);
  GH #85 open; product/security work, not infra — no deferral candidate. The invariant decision
  (the previous blocker) was taken 2026-12-01.

---

## 1. Spec axis — what rollover requires (RFC 7517, T1)

Source: RFC 7517 (`https://www.rfc-editor.org/rfc/rfc7517.txt`, accessed 2026-12-02 via
`webfetch`).

- **§4.5 `kid` (Key ID)** — *"used to match a specific key … for instance, to choose among a
  set of keys within a JWK Set **during key rollover**. The structure of the kid value is
  unspecified. When kid values are used within a JWK Set, different keys within the JWK Set
  SHOULD use distinct kid values."* → rollover is an explicit first-class concern of JWK; our
  `kid = t{tenant}-{uuidv7}` (`keystore.go:246`) satisfies "unspecified structure" +
  "distinct values" (uuidv7, PK `(tenant_id, kid)`).
- **§5.1 (ordering)** — the order of keys in a JWK Set conveys no preference → our
  `ORDER BY created_at` in `KeySet` is purely cosmetic; no correctness constraint.
- **§9.2 (private key protection)** — *"servers MUST protect the private key against disclosure"*
  → satisfied by AES-256-GCM sealing (`keystore.seal`, `keystore.go:256`) + env-only master
  (`config.go:88`, fail-closed `authn.go:404`). **No change needed** — but the audit (§5) must
  confirm no key material leaks into the repo at all.
- **§7/§3.1 (`use`, `alg`, `key_ops`)** — optional but recommended parameters binding a JWK to
  its algorithm/use → we already emit `{"alg": …, "use": "sig", "kid": …}` (`keys.go:281-283`).

**Gap note**: the OIDF conformance suite's coverage of rotation could **not** be verified from a
primary source today — `websearch` integration down and `api.github.com` unreachable (both
2026-12-02); `scripts/oidc-conformance.sh` (M2.1) fetches `/keys` but runs no rotation test.
Non-blocking: the Done-when is satisfied by our own drill, not by the certification suite.

---

## 2. Upstream precedent — how mature OPs model key states

### 2.1 Keycloak (T1 — `.refs/keycloak@3c612ce`)

- **`core/src/main/java/org/keycloak/crypto/KeyStatus.java`** — three states:
  `ACTIVE, PASSIVE, DISABLED`; `isActive()` = `ACTIVE` only; **`isEnabled()` = `ACTIVE ||
  PASSIVE`** (line 36).
- **`services/.../keys/DefaultKeyManager.java`** — the selection logic maps 1:1 onto ours:
  - line 98: **signing key** = `key.getStatus().isActive() && matches(key, use, algorithm)` —
    active-key selection is **per (use, algorithm)** → Keycloak supports *multiple concurrent
    active keys, one per algorithm family*. **This is independent precedent for the user's
    invariant-A decision.**
  - line 124: **lookup by `kid`** uses `isEnabled()` (ACTIVE **or** PASSIVE) → a token signed
    before rotation still verifies against a demoted-but-enabled key — exactly our
    `active`/`retiring` overlap.
  - line 144: **JWKS listing** also `isEnabled()` → PASSIVE keys are published for
    verification; DISABLED keys are not — our `KeySet` publishing `active+retiring`
    (`opstorage/keys.go:98-101`) matches.
- **Takeaway**: nothing in Keycloak's model contradicts A; A is *the* industry shape.

### 2.2 ZITADEL (T1 — `.refs/zitadel@8a54a2a`)

- **`internal/api/oidc/key.go`** — a verification-key cache keyed **(instanceID, kid)** with
  per-entry `lastUse` + `expiry`, purged by a background ticker (`purgeOnInterval`,
  `maxAge/5`), reading by-kid from the query layer on miss. Note their cache is **verification
  side** (lookup by kid on our own token checks), whereas our `keyCache` caches the **whole
  JWKS set served to RPs** — a different, more staleness-sensitive artifact (§3).
- ZITADEL mints keys through event-sourced commands (`internal/command/key_pair.go` = SAML CA
  certs; OIDC signing keys via query-layer key pairs) — no directly reusable rotation-drill
  harness.

---

## 3. The critical finding — server-side JWKS staleness after rotation

This is the load-bearing research result for design `035`'s central question.

### 3.1 RP behavior (pinned engine, T1)

`zitadel/oidc v3.51.14` (our pinned engine **and** the RP library the ecosystem uses;
`go.mod` + module cache) — `pkg/client/rp/jwks.go`, `remoteKeySet.VerifySignature`:

1. try cached keys for a matching `(kid, alg)`;
2. if **no matching key** → `verifySignatureRemote` → **fetch the OP's JWKS immediately** →
   verify against the fetched set → replace the cache.

So an RP that receives a token signed with a `kid` it has never seen **refetches our JWKS
endpoint right away**. (Same behavior in `coreos/go-oidc`; the whole "unknown-kid refetch"
pattern is the ecosystem norm.)

### 3.2 Our serving side (T1 — this repo)

- `opstorage/keys.go:84-101` — `KeySet` = cache get → on miss, one tx reading
  `state IN (active, retiring) AND purpose='oidc'` → cache put. **No invalidation method
  exists** — `keyCache` has only `get`/`put` (`keys.go:154,167`).
- `config.go:100` — `AUTHN_JWKS_CACHE_TTL` default **300s** (`config_test.go:44` asserts it).
- Rotation runs in the **`asmita rotate-signing-key` CLI process**
  (`cmd/asmita/main.go:63`) — a *different process* from the serving binary, so
  in-process invalidation on rotate is structurally impossible without a cross-process signal.

### 3.3 The failure mode

```
t0  RP fetches JWKS → {K1}; server cache = {K1}
t1  asmita rotate-signing-key   → DB: K1 retiring, K2 active
t1..t1+300s  server cache still {K1} (no invalidation)
    RP sees token signed kid=K2 → refetch → server serves stale {K1} → K2 not found →
    verification FAILS → RP recaches {K1} → repeats until the server cache expires
⇒ every new-token validation fails for ≤ TTL after every rotation
```

Mirror image for **forced** rotation: the revoked key keeps validating (server-side) for ≤
TTL after `--force`, weakening containment precisely when a key is compromised.

Design consequence: rotation must make the JWKS **immediately fresh**, or pre-publish the new
key before any token uses it. Options and the recommendation live in design `035` §8 (Q1) —
candidate fixes: TTL default → 0 (fresh always), outbox-driven invalidation (rotation writes
`authn.v1.signing_key.rotated` in-tx; the existing `034a` relay invalidates the tenant entry),
or activating the reserved `next` state for two-phase pre-publish (§4), or accept-and-document.

---

## 4. Codebase state inventory (facts the design must build on)

Surveyed 2026-12-02. This table **is the change checklist**:

| # | Fact | Evidence | Status for M2.8 |
| --- | --- | --- | --- |
| S1 | `Rotate` is atomic (retire → create → prune, one tx); grace default = `AccessTokenTTL` (15 min); `--force` → `retired` immediately | `keystore.go:175-228`; `cmd/asmita/authn.go:168` | ✅ built, **unexercised** → drill |
| S2 | `Generate` = SELECT-then-INSERT, **no `alg` filter, no unique index** → TOCTOU double-active + wrong-family return | `keystore.go:84-94`; `000001:115-128` (only `ix_signing_keys_state`, non-unique) | ❌ DDL + family scope (invariant A) |
| S3 | `Rotate`'s SELECT also **ignores `alg`** — under invariant A, `rotate -alg X` while the newest active key is family Y would retire Y then insert X → unique-index violation; and `alg==""` defaults to "the outgoing (singular) key's" alg | `keystore.go:189-213` | ❌ family-scoped rewrite (invariant A) |
| S4 | SAML purpose **already** has a per-tenant active-key unique index; its comment asserts the OIDC side's "one active key" rule (written under the ambiguity) | `000007_saml_sp_key.up.sql` | ⚠️ comment + invariant to align with A |
| S5 | `state='next'` allowed by CHECK and `StateNext` defined but **never populated by any code path** | `keystore.go:36`; `000001:124`; grep `StateNext` → 1 hit | ⚠️ reserved for pre-publish (a Q1 option) |
| S6 | `KeySet` publishes `active+retiring`, `purpose='oidc'` only (SAML rows never leak into JWKS) | `opstorage/keys.go:98-101` | ✅ no change |
| S7 | `SigningKey` selects with the client's effective alg hint (`provider.go:126` → `storage.go:187-197`), fallback any active `ORDER BY created_at` (oldest first) | `storage.go:30-34` | ✅ correct under A (hint = family-scoped) |
| S8 | `SignatureAlgorithms` = `SELECT DISTINCT algorithm` over active OIDC keys — built for multiple families | `opstorage/keys.go:53` | ✅ correct under A |
| S9 | JWKS cache: get/put only, 300s default, **no invalidation** | §3.2 | ❌ fix (Q1) |
| S10 | `kid = t{tenant}-{uuidv7}`, PK `(tenant_id, kid)`, distinct per RFC 7517 §4.5 | `keystore.go:246`; `000001:126` | ✅ review-pass |
| S11 | Private JWKs sealed AES-256-GCM; master env-only, fail-closed on zero key | `keystore.go:256`; `config.go:88`; `authn.go:404` | ✅ review-pass |
| S12 | `scripts/oidc-conformance.sh` has **no rotation test** (fetches `/keys` only) | script `:104,112` | ❌ Done-when evidence gap |
| S13 | **No CLI mutation writes an audit row** today (no precedent: `rotate-signing-key`, `saml-sp-key`, `provision-logins`, `seed-oidc-conformance` all skip audit) | grep `cmd/asmita/*.go` | ⚠️ decision needed (global rule 3 vs precedent) |
| S14 | cmd integration tests already build authn with `JWKSCacheTTL: 0` | `authn_integration_test.go:238`, `confres_integration_test.go:199` | ℹ️ drills can't rely on a non-zero TTL path |

---

## 5. Hardcoded-keys audit (the Done-when input)

Audit patterns used (tracked files, excluding gitignored `.tmp/` and the pinned `.refs/`):
`BEGIN … PRIVATE KEY` blocks; `AUTHN_SIGNING_KEY_MASTER=<value>` assignments; long base64
literals assigned to key-ish identifiers; HS* secrets.

| # | Location | What | Verdict |
| --- | --- | --- | --- |
| K1 | `scripts/oidc-conformance.sh:51` (tracked) | `AUTHN_SIGNING_KEY_MASTER=${AUTHN_SIGNING_KEY_MASTER:-AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=}` — a **usable default key** (the canonical PKCS#8 test vector for bytes 00…1f) applied whenever the env var is unset | ❌ **violation** — code *uses* it as a real key; fix in M2.8 (fail if unset, or generate per run) |
| K2 | `.tmp/walk.env`, `.tmp/asmita-live` (key material from live walks) | gitignored — `git check-ignore` confirms | ✅ not in repo |
| K3 | `.opencode/skills/golang-security/references/secrets.md` (tracked) | educational example PEMs in a vendored skill's reference doc | ⚠️ **classification needed**: prose examples, not usable by any Asmita code — the audit's scope rule must state this explicitly rather than silently exclude it |
| K4 | `docs/**` (designs, STRUCTURE, READMEs) | reference the env var **name** only, never a value | ✅ clean |
| K5 | Go code (`config.go`, `authn.go`, `keystore.go`) | reads from env, fails closed on zero/short key; no literals | ✅ clean |

**Conclusion**: exactly one functional violation (K1). The design must (a) fix K1, (b) define
the audit as a repeatable proof (greps + an explicit allowlist rule for K3-class educational
material) recorded in the design §10 — one-off greps alone don't satisfy "recorded results".

---

## 6. Key findings (synthesis)

- **F1** — Invariant A (user, 2026-12-01) requires three coordinated changes: the partial
  unique index (with a duplicate-reconciliation pass first — existing data may hold two active
  OIDC rows per tenant from the open TOCTOU), `Generate`'s SELECT gaining `AND algorithm = $alg`
  (canonicalized first, `keystore.go:64`), and `Rotate` becoming family-scoped (today's SELECT
  would violate the new index — S3). `createKey`'s insert conflict handling must move from the
  PK-only `ON CONFLICT (tenant_id, kid)` (`keystore.go:274`) to *any* unique violation
  (targetless `ON CONFLICT DO NOTHING` + re-select-the-winner), otherwise a concurrent
  `Generate`/`Rotate` becomes a hard 23505 error instead of an idempotent race win.
- **F2** — The 300s stale-JWKS window (§3) is a **real defect that the drill will expose**:
  with the default TTL, rotation + immediate RP refetch fails for ≤300s. Must be fixed or
  explicitly accepted in `035` §8 (Q1) before "rotation exercised" can be called green under
  default posture.
- **F3** — K1 hardcoded key violates the Done-when literally; fix is required, not optional.
- **F4** — The unused `next` state (S5) makes two-phase pre-publish a cheap *option* (schema
  already allows it), but it costs a two-step rotation choreography — compare in Q1 options.
- **F5** — Rotation writes **no audit row** (S13): every other mutation class in this system is
  audited in-tx (STRUCTURE rule 3), but no CLI command audits today. Surface as a scope question
  (Q3) rather than silently building or silently skipping.
- **F6** — Key storage and key-id handling are **already sound** (S10/S11/S6/S7/S8): sealed at
  rest, env-only master, distinct kids, purpose-filtered JWKS, family-aware signing. M2.8's
  review half = record this as evidence, not new code.

---

## 7. Strategic recommendations → design `035` §8 options

1. **Q1 (JWKS staleness)** — recommended **A: default `AUTHN_JWKS_CACHE_TTL` → 0** (fresh JWKS
   always; the cache was a perf guard against RP refetch storms that are, in practice,
   event-driven and trivial — one indexed SELECT of ≤ a handful of rows). Keep the env knob,
   document the rotation caveat when re-enabled. Alternatives: **B** outbox invalidation (keeps
   TTL; new `authn.v1.signing_key.rotated` contract + relay hook; window ≈ relay poll), **C**
   two-phase pre-publish via `next` (no window; two-step choreography + `KeySet` query change),
   **D** document-only (accept ≤TTL outage/containment gap — weak, but honest baseline).
2. **Q2 (`rotate` without `-alg` under A)** — recommend **rotate every active family in one
   tx** (the flag then means "only this family"; today's "keep the outgoing key's" wording is
   singular and ambiguous with two families).
3. **Q3 (rotation audit row)** — recommend **build it** (in-tx `authn.signing_key.rotated` via
   the existing audit seam, `system_batch` actor) since a security review that adds a rotation
   drill while rotation stays unaudited would likely be re-worked later; but the no-CLI-audit
   precedent means this must be the user's call (it widens scope beyond the literal Done-when).
4. **Drill proof (R1–R5)** — grace overlap (old `kid` still served + verifies; new `kid` signs),
   forced rotation (old `kid` absent immediately under default posture), family-scoped rotation
   (S3/A), concurrent-`Generate` idempotency (F1), JWKS content assertions (`kid`/`alg`/`use`,
   no private material) — plus the hardcoded-key audit recorded as repeatable proof (F3).

---

## 8. Gaps & uncertainties

- **Web search integration down (2026-12-02)**: no third-party practitioner sources (T3)
  consulted; conclusions rest on T1 sources (RFC, pinned upstream code, this repo). Flagged
  rather than papered over.
- **OIDF conformance-suite rotation coverage unverified** (GitHub API + search unreachable
  2026-12-02) — §1 gap note; non-blocking for the Done-when.
- **Sub-agent availability** for `design-critic` round 2 unknown this session; will retry once,
  else run in-session (`033` §12 precedent).
- **Existing duplicate active keys** in dev databases (from the open TOCTOU) are *assumed* to
  exist but not enumerated — the migration's reconciliation pass is written defensively
  (idempotent, no-op when clean), so the assumption needn't be verified first.

---

## Appendix — sources

| Tier | Source | Access |
| --- | --- | --- |
| T1 | RFC 7517 — JSON Web Key (JWK), M. Jones, Microsoft, 2015 — §4.5 `kid`, §5.1 ordering, §9.2 private-key protection | 2026-12-02 via `webfetch` (`rfc-editor.org/rfc/rfc7517.txt`) |
| T1 | Keycloak `KeyStatus.java` (ACTIVE/PASSIVE/DISABLED) + `DefaultKeyManager.java` (active-by-(use,alg), `isEnabled()` kid lookup & JWKS listing) | 2026-12-02, `.refs/keycloak@3c612ce` |
| T1 | ZITADEL `internal/api/oidc/key.go` — (instance, kid) verification cache + purge ticker | 2026-12-02, `.refs/zitadel@8a54a2a` |
| T1 | `zitadel/oidc v3.51.14` `pkg/client/rp/jwks.go` — unknown-`kid` refetch | 2026-12-02, Go module cache (pinned engine) |
| T1 | This repo: `modules/authn/internal/{keystore,opstorage,config}`, `cmd/asmita/authn.go`, `modules/authn/migrations/`, `scripts/oidc-conformance.sh`, `docs/designs/M2-authentication/016-oidc-op-core.md` | 2026-12-02, file:line cited inline |
| — | OIDF conformance suite | **unreachable 2026-12-02** (gap, §1/§8) |
