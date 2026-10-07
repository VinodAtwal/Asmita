# AGENTS.md — how agents work in this repo

Audience: opencode agents (and any coding agent). Read this **before touching anything**.
Precedence on conflict: user instruction in chat > process skills (`design-grill`,
`milestone-workflow`) > `pramanik-structure` + `docs/STRUCTURE.md` > vendored Go skills >
this file. Humans own approvals; agents never flip a design's `Status`.

## Read-first order (before any edit)

1. **`AGENTS.md`** (this file) — workflow + guard rails.
2. **`MILESTONES.md`** — what task (id, *Depends* → *Done when*), what part, what's `[x]` already.
3. **`docs/STRUCTURE.md`** — where code lives, hard rules, dependency inventory, checklists.
4. **`docs/designs/<part>/NNN-*.md`** — the approved design for this task
   (`00-global/` for cross-cutting). Status must be `APPROVED` before code exists.
5. **`modules/<name>/README.md`** — the module dossier before editing that module;
   update it in the same change if behavior/contracts/events change.
6. Skill for the action (`design-grill`, `pramanik-structure`, `milestone-workflow`,
   `deep-research`, Go skills) — see `.opencode/skills/README.md`.
7. `docs/research/` (dated reports, incl. the architecture root `2026-10-07-technical-iam-rearchitecture.md`) — background, **read-only**.

## Workflow (every task — also in `MILESTONES.md`)

```
read task → design/grill → USER APPROVES design (status → APPROVED)
→ build minimal scope → verify (make check + Done-when proof) → close (tick row, GH issue, log corrections)
```

- **No code before explicit user approval of the design.** Never scaffold in the same turn
  as presenting a design.
- One task at a time unless the user says otherwise; respect the *Depends* column
  (`—` = parallel-safe).
- Counter-questions and corrections go into the design doc (§8), not just chat.

## Where things are (one line each)

| Need | File |
| --- | --- |
| Layout, rules, deps, checklists | `docs/STRUCTURE.md` |
| Tasks, parts, proof gates, status | `MILESTONES.md` |
| Approved designs / grill records | `docs/designs/NNN-*.md` (per-part folders) |
| One-page ADRs | `docs/decisions/NNN-<slug>.md` |
| Module dossiers | `modules/<name>/README.md` (template: `docs/templates/module-readme.md`) |
| Edge contracts | `docs/openapi/<module>.yaml` |
| Research reports (dated) | `docs/research/` (incl. architecture root 2026-10-07) |
| Skills provenance/precedence | `.opencode/skills/README.md` |
| Agents | `.opencode/agents/` (`design-critic`, `scaffolder`) |

## Rules digest (full text: `docs/STRUCTURE.md` §2)

1. One `go.mod` per module/lib; glue with `go.work`; only `cmd/pramanik` wires modules.
2. One owner per data store (schema-per-module); cross-module = contract interfaces + events.
3. DB write + outbox in ONE tx; `Nats-Msg-Id` = `event_id`; consumers dedupe on `event_id`.
4. Published form definitions immutable; every row `tenant_id` + `region`.
5. SPI seams = narrow interface + registry + default; core never hard-codes a seam.
6. Minimal diff; no speculative code; no comments unless asked; stdlib-first deps
   (new dep → justify in `STRUCTURE.md` §5 same change).
7. Env-only config/secrets; PII only where classified; deny-closed PEP/PDP.

## Commands

| Target | Meaning | Exists |
| --- | --- | --- |
| `make check` | build + vet + lint + boundary test + unit tests (all modules) | M0.1/M0.2 |
| `make test` | unit tests | M0.1 |
| `make dev` | dev env up (Postgres 16 + NATS JetStream) | M0.5 |
| `make demo` | end-to-end traced proof | M0.9 |

Until the Makefile lands (M0.1): per-module `go build ./... && go vet ./...` discovered via
`go list -m -f '{{.Dir}}'` from the workspace root.

- Never do

- Flip a design `Status` (user only) · scaffold before design approval
  · read/write another module's schema or `internal/` · add a dep not in
  `STRUCTURE.md` §5 · create empty milestone folders/dirs speculatively (only on the task
  that needs them) · put secrets anywhere but env.
