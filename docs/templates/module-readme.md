# `<module-name>` — module dossier

> One per module, colocated at `modules/<name>/README.md`. Purpose: an agent reads **this
> file only** to work on the module — no full-code scan needed. Keep it current; updating it
> is part of every change to the module (same PR/commit as the code).
> Fill every section when the module is scaffolded; delete the italic hints.

- **Milestone tasks** (MILESTONES.md): `M<x>.<n>`, … · **Status**: scaffolded at `M<x>.<n>`
- **Owner/domain**: *(one sentence: what this bounded context owns)*

## Responsibilities & non-goals

- **Does**: *(bullets — the jobs of this context)*
- **Does not**: *(what it must not do — keeps boundaries honest)*

## Schema & data

| | |
| --- | --- |
| Schema name | `<name>` (one owner: this module; see D001) |
| Tables | *(name → purpose; every row carries `tenant_id` + `region`)* |
| Migrations | `migrations/` (golang-migrate, embedded; expand → migrate → contract) |
| Cross-module access | *never — events only; contract interfaces for sync needs* |

## Contracts

- **Exposes** (`contract/`): *(type/interface → who consumes it)*
- **Consumes** (other modules' `contract/`): *(module → interface)*

## Events (outbox = truth)

| Subject (`domain.vN.event`) | Direction | Payload gist |
| --- | --- | --- |
| | published ▸ / ◂ consumed | |

## SPI seams used/implemented

*(seam from `libs/spi/` → default impl here / overridden by plugin / n/a)*

## Dependencies

*(module go.mod deps — all must appear in `STRUCTURE.md` §5)*

## Key invariants & gotchas

- *(behavior an agent must not break: immutability, idempotency keys, deny-closed, …)*
- *(surprising local conventions, performance notes, known sharp edges)*

## Where things live

| Piece | Path |
| --- | --- |
| HTTP handlers/routes | `internal/...` |
| Domain logic | `internal/...` |
| Outbox/relay | `internal/...` |
| Tests/fixtures | `.../testdata/` |
