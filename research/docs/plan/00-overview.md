# plan/00 — Introduction & How to Read the Plan

> One plan, split into focused documents so each section can be reviewed and locked
> independently before any code is written.

## Document map

| Doc | File | What it covers |
| --- | --- | --- |
| 00 | `00-overview.md` | This index, product definition, doc workflow |
| 01 | `01-goals-and-scope.md` | Goals, non-goals, guiding principles |
| 02 | `02-roadmap.md` | The build split into sections (0–8) with exit criteria |
| 03 | `03-architecture.md` | Container/architecture diagram, service responsibilities |
| 04 | `04-flow-diagrams.md` | Definition, submission, event, correlation flows |
| 05 | `05-engine-design.md` | The form engine: model, pipeline, validation, SPI extensions |
| 06 | `06-cross-cutting.md` | Multi-tenancy, events, telemetry, security, DR |
| 07 | `07-open-decisions.md` | Open questions + decision log (ADRs) to be locked |

## Product in one paragraph

`forma` is an enterprise **form-building platform for IAM**: admins author forms declaratively
(JSON), end users complete them, and the outcome produces identity attributes, approvals, and
consent — driven by policy and audit, built as a distributed Go system with a shared event
backbone. It is multi-tenant from day one and extension-friendly without forking core.

## Review workflow

1. You review each doc in the order above.
2. Open questions (doc 07) get answered; each answered question becomes a one-page ADR.
3. Only after a section's decisions are locked do we code that section (Section 0 first).

> Status: docs 00–07 are DRAFT, awaiting joint review.