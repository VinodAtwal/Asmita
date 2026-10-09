# Credentials, identifiers & password policy — research notes (M1.4)

> Dated 2026-10-08 · feeds design **011** (M1.4 credentials + typed `identifiers`, decision G3/009).
> Primary sources: locally cloned upstream codebases (`.refs/`, pinned per
> `docs/references/upstream-codebases.md`) + OWASP/NIST/ASVS publications (web, 2026-09/10).

## 1. Password hashing: what the reference IAMs ship

| | Kratos | Keycloak | Zitadel | OWASP Cheat Sheet (2026) |
| --- | --- | --- | --- | --- |
| Default algorithm | bcrypt cost 12 (schema default; Go fallback says argon2 — ambiguity, see E3) | argon2id (since v25), m=7168 KiB, t=5, p=1, key 32 B | bcrypt cost 14 (via `zitadel/passwap`), argon2/pbkdf2/scrypt switchable | **argon2id preferred**, scrypt/bcrypt/PBKDF2 fallbacks |
| Stored format | PHC string in jsonb `config->>'hashed_password'` | base64 hash + params split across `SECRET_DATA`/`CREDENTIAL_DATA` CLOBs (not PHC) | PHC strings ("must comply with phc-sf-spec") | PHC (`$argon2id$v=19$m=…,t=…,p=…$salt$hash`) |
| Params | argon2: m=128 MiB, t=2, p=NumCPU×2, salt 16, key 32 | argon2: m=7168, t=5, p=1 | bcrypt cost 14; argon2 configurable (defaults.yaml) | ≥ one of m=47104/t=1, m=19456/t=2, m=12288/t=3, m=9216/t=4, m=7168/t=5 (p=1) |
| FIPS path | — (none) | PBKDF2-SHA256 600k / -SHA512 210k when FIPS mode | pbkdf2 rounds 290k in defaults.yaml | PBKDF2-HMAC-SHA-256, 600k work factor |
| Rehash-on-login | yes (`hash_comparator` upgrade path) | implied (params held on the row) | yes (passwap auto-upgrade) | recommend: compare stored params vs policy, rehash after successful login |

Evidence: `upstream=kratos@b86338d` — `driver/config/config.go:221-227,370` (argon2 defaults),
`hash/hasher_argon2.go:74-79` (PHC encode: `"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s"`, `v=19`, unpadded
std-base64 salt/hash, `m` in KiB), `hash_comparator.go:442-472` (decode requires exactly 6 `$`-parts).
`upstream=keycloak@3c612ce` — `crypto/default/…/Argon2Parameters.java:9-14`
(`DEFAULT_TYPE="id"`, `DEFAULT_MEMORY=7168`, `DEFAULT_ITERATIONS=5`, `DEFAULT_PARALLELISM=1`,
`DEFAULT_HASH_LENGTH=32`), `pbkdf2` factories `pbkdf2-sha256=600_000`/`-sha512=210_000`.
`upstream=zitadel@8a54a2a` — `internal/crypto/passwap.go`, `cmd/defaults.yaml`.

### Asmita decision inputs
- **Store the PHC string, not split columns.** Kratos keeps everything (algorithm, version, m/t/p,
  salt, digest) in one self-describing string → verification needs no config, params travel with
  the hash, and upgrade detection is a pure string comparison (compare parsed params to current
  policy). Keycloak's split CLOB/b64 shape buys nothing here and can't switch algorithms per row.
- **Rehash-on-login is M2**, but the *detection* helper (`parse params vs configured baseline`)
  falls out of PHC parsing — design the PHC module so M2 adds it without change.
- **`NeedsUpgrade` and param-bumping later must NOT invalidate existing hashes.** Because params
  live in each PHC string, raising the baseline only affects new hashes; old ones still verify.

## 2. Credential storage shape in the references

Kratos `identity_credentials` (jsonb `config`, `identity_credential_type_id`, `identity_id`,
`version`, `nid`) + `identity_credential_identifiers`:
`VARCHAR(255) identifier`, unique **`(nid, identity_credential_type_id, identifier)`** — the
per-network uniqueness backstop (Asmita maps `nid` → `tenant_id`). Password config jsonb =
`{"hashed_password": "<PHC string>"}` (migratest fixture `5ff66179-…`).
Keycloak `CREDENTIAL` (ID, TYPE, USER_ID, `SECRET_DATA` CLOB, `CREDENTIAL_DATA` CLOB, PRIORITY,
VERSION) with `PasswordSecretData{"value": b64hash, "salt": b64salt}` +
`PasswordCredentialData{"hashIterations", "algorithm", "algorithmData"}`; only index
`IDX_USER_CREDENTIAL (USER_ID)`.
Zitadel: PHC strings, per-credential rows, MFA types in the same credential model.

### Asmita decision inputs
- Separate `credentials` table (not a column on `users`) ✓ already decided (D008 §3) — one user
  later holds several verifiers (password/webauthn/totp).
- One **active** credential per (tenant, user, kind) is the invariant; rotation overwrites the
  row. D008 §7.2 Q5: credential rows are *not* history — a rotated hash is deleted/cleared, never
  retained (unlike append-only audit + schema_versions).
- Do not pre-create a `credential_types` lookup table (kratos does); a `kind text` column with
  additive values is enough at M1 scale and M2 types extend without a migration (no CHECK).

## 3. Identifier normalization — kratos is the reference

`upstream=kratos@b86338d` — `x/normalize.go`:
- `emailProfile = precis.NewFreeform(precis.FoldWidth, precis.LowerCase(), precis.DisallowEmpty,
  precis.BidiRule, precis.Norm(norm.NFKC), precis.Disallow(runes.In(disallowedIdentifierRunes)))`
  with `disallowedIdentifierRunes` = Bidi_Control ∪ Other_Default_Ignorable_Code_Point ∪
  Unicode.Other ∪ Noncharacter_Code_Point.
- Then `strings.TrimSpace(value)` → apply PRECIS → if valid E.164 phone ⇒ phone form; else if
  contains `@` ⇒ email profile; else email profile (username/default).
- Write path normalizes once; read paths do **exact-match on the stored normalized value** with a
  legacy raw fallback (`identifier IN (?, ?)`) — case-insensitivity is a **write-time** guarantee,
  not a collation/`citext` trick.
- Kratos imposes **no** username charset/length policy beyond PRECIS (no allow-list, no min);
  `VARCHAR(255)` bound.

### Asmita decision inputs
- Normalize identifiers with the same PRECIS recipe (NFKC + case-fold + width-fold + bidi/other
  rune screening): username, email, phone (E.164 for phone). Use `golang.org/x/text/secure/precis`
  (kratos-identical); `golang.org/x/text` is already an indirect dep of `modules/directory`
  (v0.42.0 via pgx) — promoting it to direct adds no new module to `go.sum`.
- Uniqueness = the **normalized** value (case/width-insensitive), enforced by a DB
  `UNIQUE (tenant_id, type, normalized_value)` (G3 race backstop) + in-tx code check.
- Asmita may add a username **min** length (kratos has none; NIST silent) — decision for 011 Q6.

## 4. Password policy — standards vs shipped defaults

**NIST SP 800-63B-4 (2025-08):** (1) single-factor passwords SHALL be ≥ **15** chars; MFA-bound
passwords MAY be ≥ 8. (2) SHOULD permit max **≥ 64**. (4) accept Unicode; count code points.
(9) verify the full password, never a subset/truncation. Composition rules SHALL NOT be imposed
(no digits/upper/special requirements). A **blocklist** of commonly used/compromised passwords
SHALL be consulted at set/change time (whole-password comparison; sized so online guessing can't
beat throttling).

**ASVS 5.0 (V6 Authentication):** 6.2.1 ≥8 char (strongly recommend 15) · **6.2.4** top-3000
common-password check at set/change · 6.2.9 allow ≥64. (ASVS combine-note: 15 applies when no MFA.)

**Keycloak** policies (opt-in per realm; empty policy = nothing enforced): length default "8"
when enabled, maxLength "64", composition policies (digits/upper/lower/special), notUsername,
history, regexPattern. Enforced at set via `PasswordPolicyManagerProvider.validate`.
**Kratos** password policy is config (not per-tenant): `min_length` default 8 (schema min 6),
HIBP pwned-check enabled with `IgnoreNetworkErrors=true`, identifier-similarity (levenshtein ≥ 5).

**D007 §8 decision (binding):** "15-char default password policy behind configurable engine"
(aligned with NIST 800-63B-4 / ASVS 5.0); D008 §2: policy is a **per-tenant JSON column on
`directory.tenants`**, not a settings engine.

### Asmita decision inputs
- Default min **15**, max **64** (NIST numeric values; ASVS 6.2.1-strong/6.2.9). No composition
  rules (NIST SHALL-NOT). Unicode accepted, code-point counting.
- **Deny-list at set-time** = embed a top-N common-password list (ASVS 6.2.4 ⇒ 3000; NIST SHALL).
  Source: SecLists `CommonCredentialSets/10k-most-common.txt` (MIT) trimmed to top 3000 — licenses
  and provenance go in the data file. HIBP-style breach check stays M2 (network call, kratos
  `IgnoreNetworkErrors` precedent) — out of the synchronous set-time path.
- Out-of-range/unknown policy keys ⇒ reject (deny-closed, 011 mirrors 010 §3.4 style).

## 5. G3 identifier-index summary (from 009, binding)

- Keep `users.email` NOT NULL as canonical contact + merge key (no DB unique — decision A4).
- Typed `identifiers` table at M1.4: `UNIQUE (tenant_id, type, normalized_value)`; **username
  always-on** (default, non-removable); email/phone enabled per-tenant login policy (code/config).
- Email reuse-after-tombstone handled in code (decision A); identifier rows released when a user
  leaves (M1.5 delete path).
- `username` is an identifier, NOT a profile attribute (010 §8 Q11) — never a jsonb-bag attribute.

## 6. Open questions the design must carry (§8)

- Q (argon2 params): OWASP m=19456/t=2/p=1 (19 MiB) vs kratos m=131072/t=2 (128 MiB) baseline.
- Q (alternates shipped): argon2id only+test-only swap proof vs argon2id+scrypt+pbkdf2-sha256
  implements (D008 §3 names scrypt + PBKDF2 as "registered alternatives").
- Q (deny-list): embed top-3000 now (NIST SHALL) vs defer list to M2.
- Q (normalization): `x/text` PRECIS (kratos-identical) vs hand-rolled trim+lower.
- Q (policy column shape): one `password_policy` JSON (per D008 §2) vs combined blob.
- Q (username bounds): min 3 / max 64 code points, no charset allow-list.

## 7. Source pins

- `upstream=kratos@b86338da04a040247a07f46100a86dcfb3875909`
- `upstream=keycloak@3c612ce66a38840ca6707bf31f101fae58946f42`
- `upstream=zitadel@8a54a2a0c611b244a282bab70060e6e9bc7cfce3`
- OWASP Password Storage Cheat Sheet (read 2026-09-06 via pwdfortress mirror of 2026-09-06)
- NIST SP 800-63B-4, 2025-08-01/26 (pages.nist.gov/800-63-4/)
- ASVS 5.0 V6 Authentication (asvs.dev/v5.0.0/V6-Authentication/)
- SPECIAL NOTE E1: kratos hasher-algorithm ambiguity (schema default bcrypt vs Go default argon2)
  — Asmita default = argon2id, decided at D007/D008 (PHC winner), this report does not re-litigate.
  E2: kratos `p=NumCPU*2` makes hashes host-dependent-ish for *new* hashes but params embed per row
  → verification unaffected; Asmita pins `p=1` for determinism across hosts.