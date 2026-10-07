---
name: design-grill
description: Use BEFORE writing any code for a new service, lib, SPI seam, event contract, schema, or architecture change in Pramanik. Grills the proposed design with hard questions, forces alternatives, and produces a verdict that the user must approve before development starts.
---

# Design Grill — Pramanik

Pramanik is built step-by-step under direct user observation. **Architecture and design are
discussed with the user first; no code is written until the user explicitly approves.**
This skill defines how a proposal is grilled before it earns that approval.

## When to use

- Any new service, library, database schema, migration, or SPI seam.
- Any change to event subjects/envelopes, OpenAPI contracts, or the definition model.
- Any new dependency, infrastructure component, or deployment shape change.
- Before ticking off a `MILESTONES.md` task that involves structural change.

## Process

### 1. Restate (≤5 lines)

Write the proposal as: goal, non-goal, main interface/contract, what it touches.
If it cannot be said in 5 lines, it is not understood well enough yet.

### 2. Grill — answer every question, "unknown" is an answer

**Shape**
1. What is the simplest version that ships this milestone's exit criteria? What can be deleted?
2. What are at least two alternative designs, and why is this one better? (Cost of the rejected one must be stated.)
3. Where does this break first at 10x data / 10x tenants / 10x throughput?

**Contracts & versioning**
4. Does it change an event subject (`domain.vN.event`), envelope, or OpenAPI contract? If yes, what is the version bump and the compatibility story?
5. Is anything recorded becoming non-immutable or non-append-only? (Audit rows and identity
   lifecycle are immutable — never break this.)

**Multi-tenancy & security**
6. Does every new row/table carry `tenant_id` + `region`?
7. Where is the PEP, and what does the PDP decide? Deny-closed: what happens on PDP timeout/error?
8. New secrets or PII paths? Secrets live in env only; PII needs classification.

**Architecture rules (from `docs/STRUCTURE.md`)**
9. Does it touch another service's DB? (Hard no — events are the only contract.)
10. Does the DB write and outbox insert share ONE local transaction?
11. One `go.mod` per service, shared `libs` module, `go.work` glue — does the layout hold?
12. Is it an interface + registry (SPI seam) where the plan says extensible, with a default impl?

**Dependencies & code volume**
13. Every dependency justified (stdlib-first, boring Go)? Name it and why stdlib is not enough.
14. Lines of code: what is the minimal diff? Prefer deleting code over adding it.

**Reversibility & proof**
15. How do we demo/verify it (exit criteria, test, Makefile target)? What is the rollback?
16. Which `MILESTONES.md` task and exit criterion does it serve? If none — stop.

### 3. Verdict

Produce exactly one:

- **APPROVED** — no blocking issues; ready to implement after user confirms.
- **APPROVED WITH CHANGES** — list of concrete required changes; re-grill only the changed part.
- **REWORK** — fundamental problem; state it and propose the alternative to discuss.

### 4. User gate (mandatory)

Present the proposal, the grill answers, and the verdict to the user and **stop**.
Do not scaffold, edit, or generate implementation code in the same turn.
Only after the user replies with explicit approval does development start —
and then only the agreed scope, with `MILESTONES.md` status updated at the end.

## Output template

```markdown
## Proposal: <name>  (task M<x>.<n>)
**Goal / non-goal**: ...
**Contract impact**: events: none|<subject> · openapi: none|<file> · db: <tables>
**Alternatives considered**: 1) ... 2) ...
**Grill answers**: 1–16 (compact, honest)
**Risks / rollback**: ...
**Verdict**: APPROVED | APPROVED WITH CHANGES | REWORK
**Awaiting**: your approval — no code until then.
```
