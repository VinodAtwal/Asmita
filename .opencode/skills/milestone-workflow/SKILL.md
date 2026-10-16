---
name: milestone-workflow
description: Use when starting any build task in Asmita. Defines the loop: pick a task from MILESTONES.md, grill and get design approval, implement minimal code, run the independent implementation critic (best practices + how it merges with the whole project), verify with make check, update status. Keeps MILESTONES.md and GitHub issues in sync.
---

# Milestone Workflow — Asmita

## Loop

1. **Priority & scope check first** (AGENTS.md → *Priority & scope check*): classify the task (or
   any file/tool/dep/doc being added) as **product/domain** vs **infra/ops/DX**; if it is
   infra/ops/DX and **not** required by the current part's proof gate / the task's *Done when*,
   default it to a later/ops milestone and **surface the call to the user** (only the user re-orders
   milestones — `now / slim / defer`, logged in the design §8 + `MILESTONES.md`). Then:
   **Pick** the next unchecked task in `MILESTONES.md` (build order M0 → M8) and its
   GitHub issue (title `M<x>.<n> ...`). Read the milestone's exit criteria.
2. **Design first**: draft the proposal and run it through the `design-grill` skill.
   Present the verdict to the user and **wait for explicit approval**. No code before that.
   Architecture and step-by-step shape are under direct user observation — never skip the gate.
3. **Implement** only the agreed scope — minimal code, per `docs/STRUCTURE.md` conventions.
4. **Self-review the implementation against best practices** (before the independent critic):
   re-read your full diff as a critic and check it against the relevant skills —
   `asmita-structure` (boundaries, deps, idempotent SQL, module ownership),
   `golang-code-style`, `golang-naming`, `golang-error-handling`, `golang-concurrency`,
   `golang-context`, `golang-database`, `golang-security`, `golang-safety`, `golang-testing`,
   `golang-observability`, `golang-modernize`, `golang-design-patterns`/`golang-refactoring` —
   and ask for each: *is there a simpler, safer, or more idiomatic way?* For every improvement
   worth making: apply it (staying inside the approved scope) and note it; for every one you
   reject: say why. Anything that would change the approved design goes back to the user as a
   question, never a silent edit. Then re-run the checks below on the improved code.
5. **Independent implementation critic, after it exists (generator ≠ evaluator).** Run the
   **`implementation-critic`** agent on the diff. It reviews cold on two axes: (A) best practices
   (structure/boundaries, Go quality, idempotent SQL, tx/audit/outbox, minimal code) and (B)
   **integration/merge with the whole project** — contract/event compatibility, no duplication of
   `libs/`/module logic, cross-module impact, same-change docs, and no regressions in other
   modules. It returns APPROVED / APPROVED WITH CHANGES / REWORK with `file:line` findings. Apply
   in-scope corrections; raise anything that would change the approved design with the user (never
   a silent edit). The critic is read-only.
6. **Verify**:
   ```bash
   make check    # fmt + build + vet + test across all workspace modules
   ```
   Plus the task's own acceptance criteria (see `.harness/tasks/*.json` when present).
   Every milestone ends with: docs updated, tests green, Makefile target runs cleanly.
7. **Close out**:
   - tick the task in `MILESTONES.md` (`[x]`),
   - update/close the GitHub issue (`gh issue close <n> --comment ...`),
   - update `README.md` / `docs/STRUCTURE.md` if layout changed,
   - if a contract changed (event subject, envelope, OpenAPI): version it and note the ADR
     in `docs/decisions/`.

## Global Definition of Done (per milestone)

- [ ] All tasks in the milestone checked off
- [ ] Implementation self-reviewed against best practices (step 4) **and** independently reviewed
      by the `implementation-critic` (step 5); worthwhile/in-scope improvements applied and any
      design-affecting finding raised with the user
- [ ] Exit criteria demonstrated (demo-able to a human)
- [ ] CI green: build, lint, unit + integration tests
- [ ] Docs updated; audit/event contracts versioned
- [ ] No secrets in the repo — environment only

## Rules

- Never start a later milestone's task while an earlier blocking one is open
  (M0 is the only hard prerequisite; the rest may be re-sequenced only by user decision).
- One task = one issue = one reviewable diff. Do not batch milestones.
- Contracts never change silently: subject/envelope/OpenAPI changes require a version bump.
