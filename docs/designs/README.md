# Design proposals — `docs/designs/`

Every non-trivial design (service, lib, SPI seam, contract, schema, dependency, deployment)
gets a numbered doc here **before code exists**. This is where design is discussed, corrected,
and approved — in the open, reviewable by any agent or human.

## Lifecycle

```
DRAFT ──grill+discussion──▶ IN REVIEW ──user approves──▶ APPROVED ──implemented──▶ IMPLEMENTED
  │                             │                            │
  └───────── REJECTED ◀────────┴──── superseded by ────────▶ SUPERSEDED (by newer doc)
```

- **Status changes only by user approval.** The `design-grill` skill / `design-critic` agent
  produces a verdict; the *user* flips `Status:` to `APPROVED`.
- **Counter-questions** go into §8 of the doc (question, answer, resulting change).
- **Corrections** are applied to the design sections themselves *and* logged in §8 —
  the doc always shows the current, corrected design; the log shows how it evolved.
- After implementation, set `IMPLEMENTED` and reference the commit/PR.

## Folder layout

Designs live in the folder of the **development part** they serve (one folder per milestone,
plus `00-global/` for cross-cutting decisions that outlive one milestone):

```
docs/designs/
  README.md                 ← this file
  TEMPLATE.md               ← copy for every new design
  00-global/                ← cross-cutting (M0.0+): 007-iam-platform-architecture.md (D007)
  M0-foundation/            ← Part 1  (M0)
  M1-identity-directory/    ← Part 2  (M1)
  M2-authentication/        ← Part 3  (M2)
  M3-authorization/         ← Part 4  (M3)
  M4-interoperability/      ← Part 5  (M4)
  M5-console-api/           ← Part 6  (M5)
  M6-assurance/             ← Part 7  (M6)
```

## Naming & sync

- File: `NNN-<kebab-slug>.md`, **numbering is global across all folders** (`001-…`, `002-…`).
- Header carries `Task: M<x>.<n>` — must match a `MILESTONES.md` row and its GitHub issue.
- The folder must match the part that lists the design as its *design gate* in `MILESTONES.md`.
- Relationship to other docs:
  - `TEMPLATE.md` — copy this for every new design.
  - `docs/decisions/` — short ADRs for a single locked decision; a design may cite them.
  - `docs/STRUCTURE.md` — global layout the design must fit into.
  - `MILESTONES.md` — the task the design serves and its *Done when* proof.
