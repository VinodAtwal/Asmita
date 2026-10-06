# D002 — Structure blueprint: repo layout, module/lib inventory, conventions

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.0 — blueprint artifact is `docs/STRUCTURE.md` |
| **Author / date** | opencode, 2026-10-06 |
| **Approved by / date** | user, 2026-10-06 |
| **Supersedes / superseded by** | amends `pramanik-structure` skill (skill says STRUCTURE.md wins); consistent with D001 |

## 1. Proposal (restate)

- **Goal**: one document — `docs/STRUCTURE.md` — that fixes where code lives
  (`cmd/` + `modules/` + `libs/` + `plugins/`), the 8-module catalog with schemas and
  milestone mapping, hard rules (incl. D001's schema-per-module), the SPI seam table, a
  justified dependency inventory, conventions, and add-module/Seam/dep checklists.
- **Non-goal**: no code scaffold in this task; engine design (M1), gateway contract (M0.3/4).
- **Contracts touched**: events: none · openapi: none · db: none (schema names declared only).

## 2. Key decisions inside the blueprint

1. **`modules/` replaces `services/`** (D001): one binary; "services" would imply processes
   that don't exist yet.
2. **Contract = package inside each module** (`modules/<name>/contract/`), not a separate
   contract module — zero deps enforced by lint; `internal/` hides everything else; on
   extraction the package becomes its own module unchanged. *(Deviation from D001 wording
   "contract modules" — logged as correction in §8.)*
3. **Schema-per-module** (not DB-per-module) until an extraction trigger fires (D001).
4. **`plugins/sample` = own `go.mod`**, blank-imported by `cmd/` behind build tag `sample` —
   proves a seam can be overridden without the core importing it.
5. **`libs/` rule tightened**: no side effects at *init*; DB/network happens when called.
6. **Makefile discovers modules via `go list -m`** (root has no `go.mod`, so `./...` doesn't work).
7. **Defer**: sqlc (revisit M3), testcontainers (compose suffices), testify (stdlib first),
   engine placement detail (M1 design).
8. **Agent-facing docs**: root `AGENTS.md` = agent workflow (read-first order, task loop,
   rules digest, commands); per-module dossier at `modules/<name>/README.md` from template
   `docs/templates/module-readme.md` — colocated so an agent works a module from one file
   instead of scanning code; filled at scaffold, updated with every module change.

## 3. Alternatives considered

| Alternative | Why rejected |
| --- | --- |
| Keep `services/<name>/` naming | contradicts D001; implies N deployables |
| Separate `contracts/<name>/` top-level module per context | +8 tiny go.mods to maintain now; in-module `contract/` package gives the same compiler guarantee (internal/ + zero-dep lint) with less machinery — extractable later |
| Single `go.mod` for the whole repo | no compiler-enforced boundaries at all (research §2) |
| stdlib `net/http` mux instead of chi | viable; left as M0.4 decision — chi is plan-endorsed, tiny, boring |

## 4. Grill answers (Q1–16)

1. **Simplest**: layout + rules only; every empty dir is milestone-triggered (§1 tree marks
   M0.4/M1/M3…). Deletable: `testdata/` root until first shared fixture, `docs/operations/`
   until M8. ✓
2. **Alternatives**: §3 — cost of rejected ones stated. ✓
3. **Breaks first at 10x**: module count (go.work edit + CI time) and gateway fan-out —
   mitigations: make discovery dynamic (`go list -m`), extraction trigger per D001 §4.
4. **Contracts**: no event/OpenAPI change in M0.0. ✓
5. **Published blobs**: untouched. ✓
6. **Rows**: no new tables; schema names carry `tenant_id`+`region` when created (rule 7). ✓
7. **PEP/PDP**: not touched; rule 4/6 keep deny-closed path intact. ✓
8. **Secrets/PII**: none new; env-only config rule restated. ✓
9. **Other module's DB**: rule 2 makes it structurally impossible (schema ownership). ✓
10. **One tx**: rule 3 restated with `Nats-Msg-Id` = `event_id`. ✓
11. **Layout**: `go.work` + per-module `go.mod` + shared `libs` — holds (this doc). ✓
12. **SPI**: rule 6 + §4 seams table + override test. ✓
13. **Deps**: §5 table — each named with "why stdlib is not enough"; 10 deps, all plan-endorsed.
14. **Minimal diff**: document-only task; zero code. ✓
15. **Proof/rollback**: demo = user reads STRUCTURE.md and approves; rollback = revert the file
    (no code exists yet). M0.1 build must match it (`make check` + acceptance of `.harness/tasks/m0-1-go-workspace.json`).
16. **Serves**: M0.0 exactly; unblocks M0.1 scaffold. ✓

## 5. Verdict

**Verdict: `APPROVED WITH CHANGES` (self-grill)** — changes applied before presenting:
(a) contract-as-package deviation logged (§2.2, §8), (b) chi left as an M0.4 choice rather
than locked now, (c) sqlc/testcontainers/testify explicitly deferred (§2.7, STRUCTURE §5).

## 6. Counter-questions & corrections

| # | Question (who, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| 1 | D001 said "contract **modules**"; blueprint uses contract **packages**. Contradiction? | Same guarantee (internal/ + zero-dep lint), fewer moving parts; extraction promotes the package to a module. | STRUCTURE §1/§3 wording; this log |
| 2 | | | |

## 7. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-06 | user | **APPROVED** — layout, module catalog, contract-as-package, SPI seams, dep inventory, conventions accepted | this conversation |

## 8. Consequences & rollback

- This file becomes the **source of truth**; the `pramanik-structure` skill must be updated to
  match (services→modules, schema-per-module) in the same approval round.
- README layout table (`docs/plan/` vs actual `research/docs/plan/`) fixed when M0.1 lands.
- Rollback: revert `docs/STRUCTURE.md` + this doc — no code exists yet.
- **Done when**: user approves this doc → status `APPROVED` → M0.1 scaffold begins.
