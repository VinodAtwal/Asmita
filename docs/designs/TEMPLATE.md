# D<NNN> — <Title>

| | |
| --- | --- |
| **Status** | `DRAFT` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M<x>.<n> (issue #…) |
| **Author / date** | <agent-or-human>, YYYY-MM-DD |
| **Approved by / date** | — (user only) |
| **Supersedes / superseded by** | — |

## 1. Proposal

Goal, non-goal, and the shape of the thing (interfaces/contracts, not implementation).
≤ 5 lines of restatement first, then detail.

## 2. Fit in the global picture

- Which milestone / exit criteria / *Done when* it serves, and what unblocks downstream.
- How it relates to the existing services, libs, events, and `docs/STRUCTURE.md`.
- What it deliberately does NOT do (deferred to which task).

## 3. Options considered

| Option | Why considered | Why accepted / rejected |
| --- | --- | --- |
| <chosen> | | |
| <rejected> | | |

## 4. Reasoning & best practices

Why this design is right: design principles applied (simplicity, reversibility, symmetry,
deny-closed, determinism, "events are the contract"), code-volume trade-off, what was
intentionally left out. Cite the architecture root
(`docs/research/2026-10-07-technical-iam-rearchitecture.md`) and rule sections of
`docs/STRUCTURE.md` it derives from.

## 5. Standards adherence

| Standard / convention | How this design adheres | Where it applies later |
| --- | --- | --- |
| e.g. JSON Schema draft-2020-12, OpenAPI 3.1, RFC 7643/7644 (SCIM), CloudEvents-shaped envelope, Go idiom + `go vet`, Kantara consent receipt, WCAG, NIST 800-63 | … | … |

Honest gaps allowed — list them as "adheres later (task)".

## 6. Attack vectors (design perspective)

| # | Vector / threat | Why it applies | Mitigation in this design | Residual risk |
| --- | --- | --- | --- | --- |
| 1 | … | … | … | … |

Include: injection/eval in any DSL, unbounded input (size/depth/aliasing), authz bypass and
fail-open paths, PII leakage into logs/events, supply chain of new dependencies, tenant
cross-reads, determinism of published artifacts.

## 7. Grill verdict

Output of `design-grill` / `design-critic`: restatement, answers 1–17, failure-mode probes
(P1–P6) pass/fail, severity-labelled findings, verdict
(`APPROVED` / `APPROVED WITH CHANGES` / `REWORK`), required changes.

## 8. Counter-questions & corrections

| # | Question (who, date) | Answer | Resulting change to this doc |
| --- | --- | --- | --- |
| 1 | | | |

## 9. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| | user | Status → `APPROVED` (or REWORK) | comment / message |

## 10. Consequences & rollback

What becomes harder, what to watch, how to revert (config flag, module removal, versioned
contract change) — and the demo/proof that shows it works (link the task's *Done when*).
