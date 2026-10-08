---
name: asmita-structure
description: Use when creating or moving anything in the Asmita repo — new module, lib, SPI seam, migration, config, docs, or opencode agents/skills. Decides the correct directory/module and enforces the structural rules. Source of truth: docs/STRUCTURE.md.
---

# Asmita Structure

Source of truth: **`docs/STRUCTURE.md`** (approved D002, 2026-10-06). If this skill and
`docs/STRUCTURE.md` disagree, `docs/STRUCTURE.md` wins — update the skill.

Precedence: this skill overrides the vendored `go-ultimate` and `golang-*` skills on any
conflict about layout, module boundaries, or project conventions (see `.opencode/skills/README.md`).

## Layout

```
Asmita/
├── AGENTS.md              # agent workflow (read-first order, task loop, rules digest)
├── go.work                # glues every module (go 1.26)
├── Makefile               # check / test / dev / demo entry points
├── cmd/asmita/          # THE composition root — the only deployable (D001)
├── modules/<name>/        # one bounded context per directory, own go.mod + schema
│   ├── README.md          # module dossier for agents (docs/templates/module-readme.md)
│   ├── contract/          # interfaces + DTOs others may import (zero deps)
│   ├── internal/          # private — never imported by another module
│   └── migrations/        # golang-migrate, embedded, per module
├── libs/<name>/           # shared modules, own go.mod, no side effects at init
├── plugins/<name>/        # SPI overrides, own go.mod, blank-imported by cmd only
├── deployments/compose/   # dev env: Postgres 16 + NATS JetStream
├── docs/                  # STRUCTURE.md, designs/, decisions/, openapi/, templates/, research/
├── research/              # READ-ONLY research + plan docs (source material)
└── .opencode/             # agents, skills, commands for multi-agent work
```

## Hard rules

1. One `go.mod` per module + one per lib; glue with `go.work` — never a mega-module.
   Only `cmd/asmita` wires modules together; CI boundary test enforces it.
2. One owner per data store: schema-per-module (own DB on extraction, D001); **never**
   read/write another module's schema; no cross-schema FK/JOIN. Events only.
3. DB write + outbox insert happen in ONE local transaction; relay publishes with
   `Nats-Msg-Id` = `event_id` **when a broker exists**; consumers dedupe on `event_id`.
4. Events are the contract: subject `domain.vN.event`, envelope in `libs/evbus`;
   synchronous cross-module calls go through `contract/` interfaces only.
5. Shared, side-effect-free logic goes in `libs/`; domain logic lives in
   `modules/<name>/internal/`.
6. Extensibility points = interface + registry (SPI) with a shipped default. Core never
   hard-codes a seam implementation. IAM engines are plug-and-play behind these seams.
7. Audit is append-only (written in-tx, never updated); every store carries
   `tenant_id` + `region` with RLS.
8. Minimal code: the smallest diff that meets the task's acceptance criteria. No speculative
   code, no comments unless asked, no abstractions with a single implementation yet.

## Where does X go?

| X | Location |
| --- | --- |
| HTTP routing / correlation / tenant resolution | `modules/gateway` |
| Domain logic with its own schema | `modules/<name>/internal/` |
| Interfaces/DTOs another module consumes | `modules/<name>/contract/` |
| Module wiring / lifecycle / build tags | `cmd/asmita/` |
| Reusable pure logic (engine, envelope, SPI registry) | `libs/<name>/` |
| DB migration | `modules/<name>/migrations/` (embedded) |
| Demo/override plugin | `plugins/<name>/` |
| OpenAPI contract | `docs/openapi/<module>.yaml` |
| Architecture decision | `docs/decisions/NNN-<slug>.md` (ADR) |
| Design proposal (before code) | `docs/designs/<part>/NNN-<slug>.md` |
| Dev env / compose | `deployments/compose/` |
| New opencode agent/skill/command | `.opencode/agents/`, `.opencode/skills/`, `.opencode/commands/` |

## SPI seams (plug-and-play engine)

Every module that exposes something a *different kind of organization* might swap ships it as an
**interface + registry + a shipped default** (`libs/spi/`) — the enterprise-open-source extension
surface. Candidates: credential hasher, authN OIDC/SAML wrapper, authZ `Check`, provisioning
Mapper, attribute validators, event handlers.

`FieldDefiner`, `Validator`, `ValueTransformer`, `PolicyGate`, `Mapper`, `Notifier`,
`RenderHook`, event handlers — each is an interface + registry (`libs/spi/`) with a default.
Overriding a seam must not require forking core. A sample plugin is an M0 exit criterion.

**When creating a module or seam, answer the extension filter (see `design-grill` §0):**
1. What can an outside org swap without touching core? → seam (interface + registry + default).
2. What is the shipped default, and when is the `plugins/` override proof / override test?
3. What is deliberately sealed, and why? (No silent skips — rule 10: extract at second use.)
4. Is the extension surface versioned (events `domain.vN.event`, `contract/` stable)?

## Adding a module (checklist)

1. Grill the design first (`design-grill` skill) and get user approval.
2. `mkdir modules/<name>`: `go.mod`
   (`github.com/VinodAtwal/Asmita/modules/<name>`), filled-in `README.md`
   (from `docs/templates/module-readme.md`), `contract/`, `internal/`, `migrations/`.
3. Add to `go.work`; wire into `Makefile` module discovery; wire into `cmd/asmita`.
4. Own schema only; outbox table from day one if it publishes events.
5. `make check` green; update `docs/STRUCTURE.md` + `MILESTONES.md` + README layout table.
6. Every later change to the module updates its `README.md` in the same change.

## Adding a dependency

Justify it in `docs/STRUCTURE.md` §5 in the same PR — an unlisted dep fails review.
