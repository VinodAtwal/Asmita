# Keycloak plug-and-play ideology for password hashing (primary-source check)

Date: 2026-10-09 · Status: read-only research · feeds: design 011 (hasher seam) —
triggered by the user's question "have you checked keycloak plug and play ideology?"

Source: local clone `.refs/keycloak` @ `3c612ce66a38840ca6707bf31f101fae58946f42`
(file:line paths below are relative to the clone root). Companion report:
`2026-10-08-technical-credentials-identifiers.md`; `2026-10-08-technical-ory-keycloak-identity-modeling.md`.

## What Keycloak's plug-in model for hashing actually is

1. **SPI interface + factory, keyed by a string ID.** `PasswordHashProvider extends Provider`
   (`server-spi/.../credential/hash/PasswordHashProvider.java:28` — `verify`, `encodedCredential`,
   `policyCheck`); `PasswordHashProviderFactory` exposes the algorithm `ID`
   (`server-spi-private/.../credential/hash/PasswordHashProviderFactory.java`); the SPI is named
   `password-hashing` (`PasswordHashSpi.java:29`). Factories are discovered via
   `META-INF/services/org.keycloak.credential.hash.PasswordHashProviderFactory`. **Adding a
   provider = a new class + a services entry** — no core code change. This is our
   `spi.PasswordHasher` interface + named registry, structurally identical.

2. **Algorithm + iterations are PER-REALM policy values**, not compile-time constants. The realm
   password policy carries `hashAlgorithm` and `hashIterations`
   (`server-spi/.../models/PasswordPolicy.java:38,40,85-94`). Encode picks the provider by the
   real's policy: `session.getProvider(PasswordHashProvider.class, policy.getHashAlgorithm())`
   (`services/.../credential/PasswordCredentialProvider.java:176,290; 292` falls back to the
   default provider). Verify demuxes by the `algorithm` string stored on the credential itself
   (`PasswordCredentialProvider.java:234`; `PasswordCredentialModel.createFromValues(algorithm,
   salt, hashIterations, ...)`). **This is exactly our PHC-prefix demux — the analog of Keycloak's
   stored `algorithm` is our PHC algorithm string.**

3. **Multiple KDFs ship out of the box:** `pbkdf2-sha256` (SHA-256), `pbkdf2-sha512`,
   `argon2` (`crypto/default/.../Argon2PasswordHashProviderFactory.java`), and legacy
   `pbkdf2` = PBKDF2-HMAC-SHA1, explicitly warned against at factory init
   (`server-spi-private/.../Pbkdf2PasswordHashProvider.java:49`). Default algorithm/iterations come
   from the factory's default values (`HashAlgorithmPasswordPolicyProviderFactory.java:49`). Same
   philosophy as our "argon2id default + registered alternatives" (design 011 §8 Q2).

4. **Strength upgrade on login:** providers implement `policyCheck(PasswordPolicy, credential)`
   so a login handler can re-hash a stored credential that is now below the configured
   iterations/algorithm (e.g. `PasswordCredentialProvider` / `AuthenticatorUtils.java:80`).
   We mirror the intent but defer rehash-on-login to M2 (design 011 §1 restatement).

## Delta to the Asmita hasher seam (design 011)

Already aligned: interface+registry (1), demux-by-embedded-algorithm (2), multi-KDF ship (3).

Not aligned — the only real difference:
- Keycloak lets **each tenant/realm** choose its algorithm + iterations via policy; Asmita (011)
  fixes algorithm/params at **operator/wiring level** (`Register(Config)`, env-derived at M1.5 —
  §8 Q1b plug-and-play), with the store verifying against the params embedded per credential.
- Consequence either way is identical for *existing* credentials (verify always uses the per-row
  algorithm/params). The difference is only which *new* hashes use which algorithm/params:
  tenant-policy-driven (keycloak) vs operator-configured default (Asmita, kratos-style — kratos
  uses a process-level default hasher, not per-project).

Design 011's tenant policy JSON is extensible to carry `hash_algorithm`/`hash_iterations` later
(M2) without schema change; the deny-closed `Parse` is ours to extend in that same change, and
verify demux needs no change. This is recorded in design 011 §8 Q8 (§6 alternative row).

## Source pins

- `upstream=keycloak@3c612ce66a38840ca6707bf31f101fae58946f42` (same pin as
  `2026-10-08-technical-ory-keycloak-identity-modeling.md`).