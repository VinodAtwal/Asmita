# AGENTS.md — how agents work in this repo

Audience: opencode agents (and any coding agent). Read this **before touching anything**.
Precedence on conflict: user instruction in chat > process skills (`design-grill`,
`milestone-workflow`) > `asmita-structure` + `docs/STRUCTURE.md` > vendored Go skills >
this file. Humans own approvals; agents never flip a design's `Status`.

## Read-first order (before any edit)

1. **`AGENTS.md`** (this file) — workflow + guard rails.
2. **`ARCHITECTURE.md`** + **`docs/index.md`** — the system shape and which document is
   authoritative for what (one hop; keep them current in the same change).
3. **`MILESTONES.md`** — what task (id, *Depends* → *Done when*), what part, what's `[x]` already.
4. **`docs/STRUCTURE.md`** — where code lives, hard rules, dependency inventory, checklists.
5. **`docs/designs/<part>/NNN-*.md`** — the approved design for this task
   (`00-global/` for cross-cutting). Status must be `APPROVED` before code exists.
6. **`modules/<name>/README.md`** — the module dossier before editing that module;
   update it in the same change if behavior/contracts/events change.
7. Skill for the action (`design-grill`, `asmita-structure`, `milestone-workflow`,
   `deep-research`, `ux-design`, `apple-design`, Go skills) — see `.opencode/skills/README.md`.
8. `docs/research/` (dated reports, incl. the architecture root `2026-10-07-technical-iam-rearchitecture.md`) — background, **read-only**.
9. `docs/references/upstream-codebases.md` — locally cloned upstream IAM codebases
   (kratos/keycloak/zitadel/fosite/keto) + pinned commits for cross-referencing.

## Priority & scope check (run before starting any task or adding anything — user directive 2026-10-14)

Before picking up a milestone task — or adding **any** file, tool, dependency, doc, or
"nice-to-have" — classify it and set its priority. Never let infra/DX/tooling work take the
initial-scope slot by inertia.

1. **Class — product vs infra.** Does it deliver a **product/domain capability** (something a user
   or another part consumes), or is it **infra/ops/DX** (backup/DR, CI, deploy, tooling, repo
   hygiene, docs generation, observability plumbing)?
2. **Initial-scope test.** Is it required by the **current part's proof gate / the task's *Done
   when***? If it is infra/ops/DX and **not** required there, it does **not** belong in the initial
   scope — default it to a later/ops milestone.
3. **Criticality + latency.** Blast radius if absent or wrong (data loss, security, correctness)?
   Is the risk real **now**, or only once there is production data / a second consumer? A latent
   risk is correctly deferred.
4. **Overlap.** Does a later milestone already own it (e.g. M6.2 owns DR/PITR)? Then fold it in,
   don't duplicate.
5. **Decide and log.** Choose **now / slim / defer**, name the destination milestone, give a
   one-line reason, and record it (design doc §8; `MILESTONES.md` row + status note). **Only the
   user may re-order milestones** — surface the call as a recommendation with evidence; never move
   it silently. Note: *infra ≠ drop* — severity decides, but timing is the user's call.

## Workflow (every task — also in `MILESTONES.md`)

Every piece of work follows this gate, in order. No step is skipped for convenience.

```
PRIORITY & SCOPE CHECK (product vs infra → now / slim / defer; see above)
→ read task → DESIGN DOC (docs/designs/<part>/NNN-*.md, DRAFT)
→ GRILL #1 self (design-grill answers 1–17 + §2b failure-mode probes against the doc)
→ GRILL #2 independent critic (design-critic agent, quote-backed findings, generator ≠ evaluator)
→ apply corrections → come back to the USER for review
→ answer the user's questions (one at a time, recommended answer each, codebase-first)
→ USER SATISFIED → user flips Status → APPROVED
→ build minimal scope
→ IMPLEMENTATION CRITIC independent (implementation-critic agent: diff vs best practices + how it
   merges with the whole project — boundaries, contracts/events, duplication, docs, regressions)
→ apply in-scope corrections
→ VERIFY (never closes without proof) → close (tick row, GH issue, log corrections)
```

- **The implementation is grilled once, independently, after it exists (user directive 2026-10-14).**
  After the build and before VERIFY, the **`implementation-critic`** agent reviews the diff cold
  (generator ≠ evaluator) on two axes: (A) best practices — structure/boundaries, Go quality,
  SQL idempotency, tx/audit/outbox, minimal code; and (B) **integration** — how it merges with the
  rest of the project: contract/event compatibility, no duplication of `libs/`/module logic,
  cross-module impact, same-change docs, and no regressions in other modules. It returns
  APPROVED / APPROVED WITH CHANGES / REWORK with `file:line`-quoted findings. In-scope corrections
  are applied; anything that would change the approved design goes back to the user as a question.
  Only then does VERIFY run. The critic is read-only and never edits files.

- **Verify is mandatory after every implementation (user directive 2026-10-08).** "Built" is not
  done: run the verification each task's *Done when* names (typically `make check` +
  `make test-integration`) and record the results + exit status in the task's design doc §10.
  No design is closed, no milestone row ticked, no commit made without that record.

- **No code before explicit user approval of the design.** Never scaffold in the same turn
  as presenting a design.
- **Doubt ⇒ ask, never guess (user directive 2026-10-08).** If the approved design leaves a point
  the implementer would have to improvise on, ask the user directly in chat — one question at a
  time, each carrying a recommended answer + evidence from the codebase/design/docs. A silent
  assumption during implementation is a defect. If the answer changes the design, record it in the
  design doc §8 in the same change.
- **Grilling runs 2 times** for every design (self-grill + independent critic). A grill pass is
  the decision tree done dependency-first: one question at a time, every question carries a
  recommended answer, resolve from the codebase/docs before asking the human, and every
  finding must quote the doc or be dropped. Stop when two consecutive rounds surface nothing
  new; leftover unknowns go to §8 as open questions for the user.
- **Deep research before every design.** Draft a design doc only after a research pass on the
  task's open questions (deep-research skill; primary sources = upstream codebases/docs/web).
  Tech/domain/market unknowns land in a dated `docs/research/` report first and feed the design.
- **Every design AND research doc opens with "why" before "what" (user directive 2026-10-14).**
  The first content section (before scope/landscape/detail) states, in order: **(1) Problem
  statement** — the concrete problem this work solves, in the system's own terms; **(2) Value** —
  how it strengthens the system, tied to the part's goal/user story and the proof gate it feeds;
  **(3) Criticality & priority** — how critical it is (blast radius if absent/wrong) and its
  priority relative to sibling tasks, with the `MILESTONES.md` task id and *Depends* → *Done when*
  restated. Only then does the detailed content follow. A doc missing this preamble fails the
  grill (§0) and the critic checks it.
- **Design docs are extensive and implementation-ready.** Every design doc specifies exactly how
  the task is implemented — package layout, every file created/modified, exact type/function/API
  signatures, verbatim DDL/SQL (idempotent), data flow and transactions, defaults, concurrency,
  an enumerated test plan (every assertion), verify commands, rollback, and same-change docs —
  so the implementer **never improvises**. A doc the implementer would have to guess from is a
  grill REWORK (design-grill §0/17; critic checks it).
- **Designs are presented as options, not directives.** Every design decision carries 2+
  alternatives with reasoning (trade-offs, evidence, sources) and a recommendation; the user
  picks. No single prescribed answer without the option set behind it.
- **Split large designs into sub-designs (user directive 2026-10-16).** When a task's design is
  big or spans several bounded concerns (multiple modules/seams/contracts, many files, independent
  approval points), don't ship one monolithic doc: decompose it into **sub-design docs under the
  same part folder** (e.g. `NNN-<slug>.md` for the whole, `NNNa-*.md` / `NNNb-*.md` for the
  sub-parts), each covering one bounded concern, each independently grillable, approvable, and
  implementable, with the parent doc as the index/umbrella (links + shared decisions). Keep small
  designs single-doc. Each sub-design still follows every rule here (why-preamble, options,
  implementation-ready, HTML companion, §8/§13). Decide the split **before** grilling so the critic
  reviews the sub-designs, not a monolith.
- **The user review is the gate.** Present the doc + both grill verdicts; answer the user's
  questions until they are satisfied; record question/answer/resulting-change in the design
  doc §8. Only the user may move a design to `APPROVED`.
- **HTML companion for every design doc (user directive 2026-10-14).** Each design doc
  (`docs/designs/**`) gets a **sibling HTML** — same directory, same base name
  (`NNN-x.md` → `NNN-x.html`) — produced **ad-hoc with the `html-artifact` skill** when the doc is
  presented for review. **No generator tool** (ad-hoc, decided 2026-10-14). Markdown stays the
  durable **source of truth**; the sibling `.html` is the readable/presentable view. **Research docs
  (`docs/research/**`) and all other docs stay Markdown-only.** Bespoke (non-derived) views live in
  `docs/views/<slug>-<YYYY-MM-DD>.html`. Never place tenant/PII data in any artifact (STRUCTURE rule 7).
- One task at a time unless the user says otherwise; respect the *Depends* column
  (`—` = parallel-safe).
- **The user's counter-questions and decisions are recorded in the design doc §8** (git-tracked,
  so they survive the session). The agent never plants its own confirmation questions into
  docs: if the agent needs confirmation of anything, **ask the user directly in chat**.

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
| HTML companion of a design doc | same dir, same base name: `NNN-x.md` → `NNN-x.html` (ad-hoc) |
| Bespoke user-facing views (not derived from a `.md`) | `docs/views/<slug>-<YYYY-MM-DD>.html` |
| Skills provenance/precedence | `.opencode/skills/README.md` |
| Agents | `.opencode/agents/` (`design-critic`, `implementation-critic`, `scaffolder`) |

## Rules digest (full text: `docs/STRUCTURE.md` §2)

1. One `go.mod` per module/lib; glue with `go.work`; only `cmd/asmita` wires modules.
2. One owner per data store (schema-per-module); cross-module = contract interfaces + events.
3. DB write + outbox + audit row in ONE tx; `Nats-Msg-Id` = `event_id` (only when a broker
   exists); consumers dedupe on `event_id`; audit is append-only.
4. Every store carries `tenant_id` + `region`; pooled Postgres + RLS (FORCE/NOBYPASSRLS);
   tenant context only from the verified session/token — never request input.
5. SPI seams = narrow interface + registry + default; core never hard-codes a seam.
6. Minimal diff; no speculative code; no comments unless asked; **small-libs policy** —
   stdlib-first, small focused libraries only, no product-scale/framework deps
   (new dep → justify in `STRUCTURE.md` §5 same change).
7. Env-only config/secrets; PII only where classified; deny-closed PEP/PDP (down/timeout ⇒ deny).
8. Every SQL statement is idempotent — `CREATE IF NOT EXISTS` / `CREATE OR REPLACE` /
   `DROP ... IF EXISTS` (drop-then-create for triggers); never rely on runner bookkeeping alone.

## Commands

| Target | Meaning | Exists |
| --- | --- | --- |
| `make check` | build + vet + lint + boundary test + unit tests (all modules) | M0.1/M0.2 |
| `make test` | unit tests | M0.1 |
| `make dev` | dev env up (Postgres 16) — compose | M0.4 |
| `make demo` | end-to-end traced proof (request → outbox → audit) | M0.7 |

Per-module `go build ./... && go vet ./...` via `go list -m -f '{{.Dir}}'` until a Makefile
target exists for the build step.

- Never do

- Flip a design `Status` (user only) · scaffold before design approval
  · read/write another module's schema or `internal/` · add a dep not in
  `STRUCTURE.md` §5 · create empty milestone folders/dirs speculatively (only on the task
  that needs them) · put secrets anywhere but env.
