# Component model

> **Pointer.** This page is a *map*, not the specification. Each module's role, contract and schema
> are owned by its dossier (`modules/<name>/README.md`); layout rules are owned by
> `docs/STRUCTURE.md`. Nothing is restated here.

## Modules (bounded contexts)

| Module | Role | Schema | Status | Dossier |
| --- | --- | --- | --- | --- |
| `gateway` | HTTP edge: routing, correlation, health, tenant resolution | — (no DB) | M0.3 | `modules/gateway/README.md` |
| `audit` | Append-only audit trail + transactional outbox | `audit` | M0.6–M1.7 | `modules/audit/README.md` |
| `directory` | Identity directory; namespace root of tenancy | `directory` | M1.1–M1.7, G1 | `modules/directory/README.md` |
| `authn` | OIDC provider: authorize/token/userinfo, sessions, keys, passkeys | `authn` | M2.1–M2.3 | `modules/authn/README.md` |
| `authz` | Permission catalog behind the `Check` seam (AuthZEN-shaped) | `authz` | M3 (planned) | `docs/designs/00-global/007-iam-platform-architecture.md` §1 |
| `provisioning` | SCIM / import / outbound provisioning | `provisioning` | M4 (planned) | `docs/designs/00-global/007-iam-platform-architecture.md` §1 |

## Shared libraries (`libs/`)

Pure, side-effect-free logic. No module may be imported from a lib.

| Lib | Purpose | Dossier |
| --- | --- | --- |
| `libs/evbus` | Event envelope, `Bus` interface, outbox types | `docs/STRUCTURE.md` §1 |
| `libs/ids` | UUIDv7 minting + correlation-id validation (D005) | `docs/STRUCTURE.md` §1 |
| `libs/spi` | SPI seam interfaces + registries | `docs/STRUCTURE.md` §4 |
| `libs/tenancy` | Tenant transaction wrapper + role pools | `docs/STRUCTURE.md` §1 |
| `libs/tenantconfig` | Capability/policy registry + resolver + profiles (D017) | `docs/designs/00-global/017-tenant-configuration-and-compliance.md` |
| `libs/cache` | Byte-oriented cache SPI + in-memory default (D018) | `docs/designs/00-global/018-tenant-config-cache-and-resolution.md` |
| `libs/ui` | Render layer: `Page` + `Render`, 5 layout shells, 46 `a-*` partials, `RenderStyle` branding, per-response nonce + SecurityHeaders (S6 CSP + Trusted Types + `hx-csp`), hashed static assets | `docs/STRUCTURE.md` §1/§5, `docs/designs/M2-authentication/032b-ui-foundation.md` |

## Plugins (`plugins/`)

Provider overrides behind a `libs/` seam. Each has its own `go.mod` and is imported only when
`cmd/asmita` selects it.

| Plugin | Overrides | Dossier |
| --- | --- | --- |
| `plugins/cache-redis` | `libs/cache` provider (Redis) | `docs/designs/00-global/018-tenant-config-cache-and-resolution.md` |
| `plugins/hasher` | password-hasher seam | `docs/STRUCTURE.md` §4 |

## Composition root

`cmd/asmita` is the **only** deployable and the **only** place that wires modules together. It
holds zero domain logic.

Owner: `docs/STRUCTURE.md` §1, §2 rule 1.
