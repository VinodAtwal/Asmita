---
name: pramanik-structure
description: Use when creating or moving anything in the Pramanik repo — new service, lib module, SPI seam, migration, config, docs, or opencode agents/skills. Decides the correct directory/module and enforces the structural rules. Source of truth: docs/STRUCTURE.md.
---

# Pramanik Structure

Source of truth: **`docs/STRUCTURE.md`** (created by task M0.0). If this skill and
`docs/STRUCTURE.md` disagree, `docs/STRUCTURE.md` wins — update the skill.

Precedence: this skill overrides the vendored `go-ultimate` and `golang-*` skills on any
conflict about layout, module boundaries, or project conventions (see `.opencode/skills/README.md`).

## Layout

```
Pramanik/
├── go.work              # glues every module (go 1.26)
├── Makefile             # build / vet / test / fmt entry points
├── services/<name>/     # one deployable per directory, own go.mod, own DB
│   ├── main.go
│   ├── internal/...     # never import another service's internal/
│   └── migrations/      # golang-migrate, embedded, per service
├── libs/<name>/         # shared modules, own go.mod, no DB, no network side effects
├── deployments/compose/ # dev env: Postgres 16 + NATS JetStream
├── docs/                # STRUCTURE.md, decisions/ (ADRs), openapi/, operations/
├── research/            # read-only research + plan docs (source material)
└── .opencode/           # agents, skills, commands for multi-agent work
```

## Hard rules

1. One `go.mod` per service + one per lib; glue with `go.work` — never a single mega-module.
2. A service owns exactly one database; **never** read/write another service's DB. Events only.
3. DB write + outbox insert happen in ONE local transaction; consumers dedupe on `event_id`.
4. Events are the contract: subject `domain.vN.event`, envelope in `libs/evbus`.
5. Shared, side-effect-free logic goes in `libs/`; anything with a `main` or a DB goes in `services/`.
6. Extensibility points = interface + registry (SPI) with a shipped default. Core never hard-codes
   a seam implementation. IAM engine is plug-and-play behind these seams.
7. Published form definitions are immutable; every row carries `tenant_id` + `region`.
8. Minimal code: the smallest diff that meets the task's acceptance criteria. No speculative code,
   no comments unless asked, no abstractions with a single implementation yet.

## Where does X go?

| X | Location |
| --- | --- |
| HTTP routing / correlation / tenant resolution | `services/gateway` |
| Domain logic with its own DB | `services/<name>` |
| Reusable pure logic (engine, envelope, SPI registry) | `libs/<name>` |
| DB migration | `services/<name>/migrations/` (embedded) |
| OpenAPI contract | `docs/openapi/<service>.yaml` |
| Architecture decision | `docs/decisions/NNN-<slug>.md` (ADR) |
| Dev env / compose | `deployments/compose/` |
| New opencode agent/skill/command | `.opencode/agent(s)/`, `.opencode/skill(s)/`, `.opencode/command(s)/` |

## SPI seams (plug-and-play engine)

`FieldDefiner`, `Validator`, `ValueTransformer`, `PolicyGate`, `Mapper`, `Notifier`,
`RenderHook`, event handlers — each is an interface + registry with a default in `libs/`.
Overriding a seam must not require forking core. A sample plugin is an M0 exit criterion.

## Adding a service (checklist)

1. Grill the design first (`design-grill` skill) and get user approval.
2. `mkdir services/<name>`, own `go.mod` (`github.com/VinodAtwal/Pramanik/services/<name>`),
   `main.go`, `internal/`, `migrations/`.
3. Add to `go.work`; wire into `Makefile` module discovery.
4. Own DB only; outbox table from day one if it publishes events.
5. `make check` green; update `README.md` layout table + `MILESTONES.md` status.
