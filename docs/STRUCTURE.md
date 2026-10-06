# Pramanik — Structure blueprint (`docs/STRUCTURE.md`)

Source of truth for **where code lives and what rules it obeys**. Created by task **M0.0**,
governs every later task (the `pramanik-structure` skill defers to this file).
Build shape per **D001** (`docs/designs/00-global/001-modular-design.md`, APPROVED 2026-10-06):
one deployable, eight bounded-context modules, extractable later.

## 1. Layout

```
Pramanik/
├── AGENTS.md                  # agent workflow: read-first order, task loop, rules digest
├── go.work                    # glues every module (go 1.26) — committed, architectural
├── Makefile                   # check / test / demo / dev entry points (module discovery via go list)
├── cmd/
│   └── pramanik/              # THE composition root — the only deployable (D001)
│       └── main.go            # wires modules; zero domain logic; only code importing all modules
├── modules/                   # bounded contexts — one go.mod per directory
│   ├── gateway/               # M0.4  HTTP edge: routing, corr-id, tenant resolution (no DB)
│   ├── audit/                 # M0.7  audit trail + outbox proof        [schema: audit]
│   ├── definitions/           # M1    form definitions, versions        [schema: formdef]
│   ├── submissions/           # M3    submissions, consent              [schema: subms]
│   ├── policy/                # M4    PEP wrappers, PDP clients         [schema: policy]
│   ├── tenancy/               # M5    tenants, regions, cells           [schema: tenancy]
│   ├── scim/                  # M6    SCIM 2.0 endpoints                [schema: scim]
│   ├── webhooks/              # M3.6/M7  notifications, outbound hooks  [schema: hooks]
│   └── <name>/                # every module has the same shape:
│       ├── go.mod             #   module github.com/VinodAtwal/Pramanik/modules/<name>
│       ├── README.md          #   module dossier for agents (docs/templates/module-readme.md)
│       ├── contract/          #   ONLY public surface others may import: interfaces + DTOs, zero deps
│       ├── internal/          #   private — CI boundary test forbids any cross-module import
│       └── migrations/        #   golang-migrate SQL, embedded, owned by this module
├── libs/                      # shared modules — pure logic, no DB/network side effects at init
│   ├── evbus/                 # M0.1  event envelope, Bus interface, outbox types
│   ├── spi/                   # M0.8  seam interfaces + registries (defaults live in modules)
│   ├── engine/                # M1/M2 definition model, rule DSL, render contract
│   └── iam/                   # M4    claims/tenant-context helpers
├── plugins/sample/            # M0.8  demo SPI plugin — own go.mod, imported only by cmd (build tag)
├── scripts/
│   └── check-boundaries.sh    # boundary test (§6): go list import-graph guard, run by `make boundary`
├── deployments/compose/       # dev env: Postgres 16 + NATS JetStream
├── docs/
│   ├── STRUCTURE.md           # this file
│   ├── designs/               # NNN design docs, approved BEFORE code (00-global/ + M0…M8/)
│   ├── decisions/             # NNN-<slug>.md one-page ADRs
│   ├── openapi/               # <module>.yaml contracts (source of truth for edge APIs)
│   ├── operations/            # runbooks, drills (M8)
│   └── research/              # dated research reports produced by the deep-research skill
├── research/                  # READ-ONLY source material: market research, plan docs 00-07
├── .github/workflows/ci.yml   # CI: `make check` on push/PR (fmt, build, vet, lint, boundary, test)
├── .githooks/                 # pre-commit (fmt+boundary+build); enable: git config core.hooksPath .githooks
├── testdata/                  # shared fixtures only (module-specific fixtures stay in-module)
└── .opencode/                 # agents, skills, commands for multi-agent work
```

## 2. Hard rules

1. **One `go.mod` per module and per lib**, glued by `go.work` — never a mega-module; never
   a shared `internal/`.
2. **One owner per data store**: schema-per-module today, own database on extraction (D001).
   Never read/write another module's schema; no cross-schema FK/JOIN — events only.
3. DB write + outbox insert happen in **ONE local transaction**; relay publishes with
   `Nats-Msg-Id` = `event_id`; consumers dedupe on `event_id` (at-least-once).
4. **Events are the contract**: subject `domain.vN.event`, envelope in `libs/evbus`;
   synchronous cross-module calls go through `contract/` interfaces only.
5. Shared, side-effect-free logic goes in `libs/`; domain logic lives in
   `modules/<name>/internal/`. Only `cmd/pramanik` wires modules together.
6. **Extensibility = interface + registry (SPI) with a shipped default.** Core never
   hard-codes a seam implementation; overriding must not require forking core.
7. Published form definitions are immutable; every row carries `tenant_id` + `region`.
8. **Minimal code**: smallest diff that meets the acceptance criteria. No speculative code,
   no comments unless asked, no abstraction with a single implementation yet
   (extract at the second real use).

## 3. Where does X go?

| X | Location |
| --- | --- |
| HTTP routing / correlation / tenant resolution | `modules/gateway` |
| Domain logic with its own schema | `modules/<name>/internal/` |
| Interfaces/DTOs another module must consume | `modules/<name>/contract/` (zero deps) |
| Wiring, lifecycle (errgroup/Supervisor), build tags | `cmd/pramanik/` |
| Reusable pure logic (envelope, engine, registries) | `libs/<name>/` |
| DB migration | `modules/<name>/migrations/` (embedded; run at deploy, not bootstrap) |
| SPI seam interface + default registry | `libs/spi/`; default impl with its module |
| Demo/override plugin | `plugins/<name>/` (own `go.mod`) |
| OpenAPI contract | `docs/openapi/<module>.yaml` |
| Architecture decision | `docs/decisions/NNN-<slug>.md` (ADR) |
| Design proposal (before code) | `docs/designs/<part>/NNN-<slug>.md` |
| Module dossier (agent-facing) | `modules/<name>/README.md` (template: `docs/templates/module-readme.md`) |
| Agent workflow | `AGENTS.md` (root) |
| Dev env / compose | `deployments/compose/` |
| New opencode agent/skill/command | `.opencode/agents/`, `.opencode/skills/`, `.opencode/commands/` |

## 4. SPI seams (plug-and-play engine)

`FieldDefiner`, `Validator`, `ValueTransformer`, `PolicyGate`, `Mapper`, `Notifier`,
`RenderHook`, event handlers — each is a **narrow interface (1–3 methods) + registry** in
`libs/spi/` with a shipped default. Overriding a seam must not require forking core.
`plugins/sample` proves the seam in M0.8: registered via blank import in `cmd/pramanik`
behind build tag `sample`; the core never imports it.

## 5. Dependency inventory (every dep justified; stdlib-first)

| Dependency | First needed | Why stdlib is not enough |
| --- | --- | --- |
| `go-chi/chi/v5` | M0.4 | plan-endorsed router; method/path pattern + middleware idioms (stdlib mux acceptable fallback — decide in M0.4 design) |
| `jackc/pgx/v5` | M0.5 | Postgres driver: batch, notifications, stdlib interop; `database/sql` wrapper alone lacks these |
| `golang-migrate/migrate/v4` | M0.5 | embedded, versioned, up/down migrations (plan 06); hand-rolled runners lack checksum safety |
| `nats-io/nats.go` | M0.5 | JetStream client behind `libs/evbus.Bus` interface — no other official client |
| `google/uuid` | M0.1 | UUIDv7 for the event envelope (`libs/evbus`) + later IDs (RFC 9562, avoids hand-rolling) |
| `go.opentelemetry.io/otel` | M0.6 | traces/OTLP; hand-writing spans/metrics exporters is not our product |
| `google/jsonschema-go` | M1/M2 | draft-2020-12 validation, stdlib-only (market research §4.6) |
| `getkin/kin-openapi` | M0.3 | OpenAPI spec validation test in CI — stdlib has no OpenAPI parser (test-only, no runtime surface) |
| `authzed/connect-go` + gRPC | M4 | SpiceDB client (plan tooling §10) — ADR at 4.1 |
| `open-policy-agent/opa/v1` | M4 | in-process Rego evaluation, bundles — ADR at 4.1 |
| `oapi-codegen` (tool) | M7 | client SDKs from OpenAPI (M7.4) |

Not adopted yet (decision points): **sqlc** (revisit at M3 when query volume justifies codegen),
**testcontainers** (compose-based integration tests suffice until then), **testify**
(stick to stdlib `testing` unless a pattern proves painful), **golangci-lint** (tool, not a
dep — required in CI from M0.2).

## 6. Conventions

- Go **1.26**, module path `github.com/VinodAtwal/Pramanik/...`, `gofmt` + golangci-lint in CI.
- Boundary test in CI (M0.2): `scripts/check-boundaries.sh` (`make boundary`) — no module
  imports another module's code except its `contract/` package; libs import no modules;
  only `cmd/` imports all modules. Covers test files (`go list -deps -test`).
- CI: `.github/workflows/ci.yml` runs `make check`; local pre-commit runs
  fmt+boundary+build — enable once per clone with `git config core.hooksPath .githooks`.
  Build artifacts go to `/dev/null`; binaries are never committed (`.gitignore`).
- Config & secrets: **env only** (`os.Getenv`), never in repo or images; PII only where
  classified (M3.4).
- Logging: `log/slog` JSON; every line carries `uuidv7` + `request_id` (correlation from
  gateway).
- Errors: stdlib `errors`/`fmt.Errorf %w` + sentinel/typed errors; no error-handling dep.
- Tests: stdlib `testing`, table-driven; integration tests behind `-tags=integration`
  against `deployments/compose`; fixtures in `testdata/`.
- API/versioning: edge contracts OpenAPI-first (`/v1`); events `domain.vN.event`.
- Migrations: expand → migrate → contract; run at deploy, never on app bootstrap.

## 7. Checklists

**Adding a module**: 1) design doc in `docs/designs/<part>/` approved by user ·
2) `modules/<name>/{go.mod,README.md,contract/,internal/,migrations/}` — README from
`docs/templates/module-readme.md`, filled in (not a stub) · 3) add to `go.work` +
Makefile discovery · 4) schema owned exclusively, outbox if it publishes events ·
5) wire in `cmd/pramanik` only · 6) `make check` green; update this file + `MILESTONES.md`
+ README layout table + GitHub issue · 7) every later change to the module updates its
README in the same change.

**Adding an SPI seam**: 1) narrow interface in `libs/spi/` + registry · 2) default impl with
its module · 3) override test proves replacement without touching core · 4) covered by
`plugins/sample` if user-visible.

**Adding a dependency**: justify here (§5) in the same PR — an unlisted dep fails review.
