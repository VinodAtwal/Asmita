# Locally cloned upstream codebases

For frequent cross-referencing during design/implementation (read-only, never commit these
dirs — see `.gitignore`, `/.refs/`). Shallow clones pinned to the **ref** column; refresh
only when a task's research needs a newer state.

| Upstream | Local path | Ref (pinned 2026-10-08) | Purpose in Asmita |
| --- | --- | --- | --- |
| ory/kratos | `.refs/kratos` | `b86338da04a040247a07f46100a86dcfb3875909` | identity model, JSON-schema identity, credentials, self-service flows, sessions (M1/M2) |
| ory/fosite | `.refs/fosite` | `a5f0b09bf31c17297b25637bb3fec2ff7a55b159` | OAuth2/OIDC server internals — candidate/small-lib + OP behavior (M2) |
| ory/keto | `.refs/keto` | `f50b4892b31d01d736720c7ec358db9a1bd3e724` | Zanzibar-style Check engine — `Check` seam reference (M3) |
| zitadel/zitadel | `.refs/zitadel` | `8a54a2a0c611b244a282bab70060e6e9bc7cfce3` | Go IAM monolith — hashers, MFA, sessions, projects, event sourcing reference (M1.4/M2/M4) |
| keycloak/keycloak | `.refs/keycloak` | `3c612ce66a38840ca6707bf31f101fae58946f42` | realms, user profile (declarative schema), federation, admin console UX (M1.3/M2/M4) |

`docs/research/` notes cite these by commit so write-ups stay reproducible. The two 2026-10-09
reports analyse provider **extensibility/plug-and-play** and per-system entity modeling side by side
(Keycloak, Ory, Zitadel, Fosite, managed SaaS); point designs at them instead of re-deriving.

## Related reports (reference entities)

- `docs/research/2026-10-09-technical-iam-extensibility-and-entity-modeling.md` (+ notes dir) —
  extensibility/plugin model + entity/data model per system, comparison matrix, adopt/adapt/reject.
- `docs/research/2026-10-09-keycloak-plug-and-play-hashing.md` — Keycloak `password-hashing` SPI
  vs Asmita's hasher seam (design 011).

## Cross-system architecture references (per-project)

Durable, cited comparisons that designs point at instead of re-deriving:

- `docs/research/2026-10-09-technical-iam-extensibility-and-entity-modeling.md` (+ notes folder) —
  **provider/plug-and-play extensibility + entity/data model** for Keycloak, Ory (Kratos/Keto/Hydra),
  Zitadel, Fosite, and managed SaaS (Auth0/Okta/Cognito), with an adopt/adapt/reject section.
- `docs/research/2026-10-09-keycloak-plug-and-play-hashing.md` — focused teardown of Keycloak's
  `password-hashing` SPI vs Asmita's hasher seam (design 011).
- `docs/research/2026-10-08-technical-ory-keycloak-identity-modeling.md` — identity/entity data-model
  comparison (Kratos vs Keycloak).

## Canonical paths (pin-stable entry points)

- **kratos** — `identity/{identity,schema,credentials}.go`, `schema/validator.go`,
  `persistence/sql/persister_identity.go`, `driver/config/schema.go`.
- **keycloak** — `core/src/main/java/org/keycloak/userprofile/UPAttribute*.java`,
  `services/src/main/java/org/keycloak/userprofile/`; user-profile JSON examples under
  `testsuite`/docs; realm model `core/src/main/java/org/keycloak/models/`; plug-and-play seam
  `server-spi{,-private}/src/main/java/org/keycloak/credential/hash/` +
  `.../models/PasswordPolicy.java` + `server-spi/src/main/java/org/keycloak/{provider,credential}/`.
- **zitadel** — hashers/migration `internal/crypto/` + `internal/command/user_*`,
  `internal/query/`, MFA `internal/command/` (`mfa`, `totp`, `u2f`), tokens `internal/command/`,
  sessions `internal/api/grpc/` + `internal/command/session*`.
- **fosite** — `oauth2/`, `oidc/`, `handlers/`, `compose/`.
- **keto** — `check/`, `engine/`, `namespace/`, `relationtuple/`.

## Rules

1. Read-only. Never `go build`, never write files inside `.refs/`.
2. Cite research notes as `upstream=<repo>@<commit>` (not paths).
3. Refresh: `git -C .refs/<name> pull ~ && git -C .refs/<name> rev-parse HEAD`, then update
   the pin above and note the new commit in the task's research report.
4. Annotations in these repos are read-only evidence, never applied wholesale.