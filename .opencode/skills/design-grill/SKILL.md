---
name: design-grill
description: Use BEFORE writing any code for a new service, lib, SPI seam, event contract, schema, or architecture change in Asmita. Grills the proposed design with hard questions, forces alternatives, and produces a verdict that the user must approve before development starts.
---

# Design Grill — Asmita

Asmita is built step-by-step under direct user observation. **Architecture and design are
discussed with the user first; no code is written until the user explicitly approves.**
This skill defines how a proposal is grilled before it earns that approval.

## When to use

- Any new service, library, database schema, migration, or SPI seam.
- Any change to event subjects/envelopes, OpenAPI contracts, or the definition model.
- Any new dependency, infrastructure component, or deployment shape change.
- Before ticking off a `MILESTONES.md` task that involves structural change.

## Priority & scope check (run before drafting any design — user directive 2026-10-14)

Classify the work and set its priority **before** writing the proposal (full check: AGENTS.md →
*Priority & scope check*). Compressed:

1. **Class** — product/domain capability, or **infra/ops/DX** (backup/DR, CI, deploy, tooling,
   repo hygiene, docs generation, observability)?
2. **Initial-scope test** — required by the current part's proof gate / the task's *Done when*? If
   it is infra/ops/DX and **not** required, it is **out of the initial scope** → default to a
   later/ops milestone.
3. **Criticality + latency** — blast radius if absent/wrong; is the risk real now or only with
   production data / a second consumer? Latent ⇒ defer.
4. **Overlap** — a later milestone already owns it (e.g. M6.2 owns DR/PITR)? Fold in, don't duplicate.
5. **Decide + log** — **now / slim / defer** + destination milestone + one-line reason; record in
   the design §8 and `MILESTONES.md`. Only the **user** re-orders milestones; surface it as a
   recommendation, never move it silently. *infra ≠ drop* — severity decides, timing is the user's.

If no `MILESTONES.md` task/exit criterion is served, stop (grill Q16). A proposal that skips this
check, or parks infra work in the initial scope without the user's call, is `REWORK`.

## Process

### 0. Extensiveness requirement (run FIRST, applies to every proposal)

Every design doc is **extensive and implementation-ready**, never a summary. An implementer must
be able to build the milestone **from the doc alone, without guessing**. Mandatory content each
design doc must include (omitting any = critic finding, REWORK if the guess is structural):

- **Why-before-what preamble** (user directive 2026-10-14): the first content section, before
  scope/constraints/detail, states in order **(1) Problem statement** (the concrete problem, in
  the system's own terms), **(2) Value** (how it strengthens the system; tie to the part's goal/
  user story and the proof gate it feeds), **(3) Criticality & priority** (blast radius if absent/
  wrong; priority vs sibling tasks; restate the `MILESTONES.md` task id and *Depends* → *Done
  when*). A doc missing this fails §0.
- **Split large designs into sub-designs** (user directive 2026-10-16): a design that is big or
  spans several bounded concerns (multiple modules/seams/contracts, many files, independent
  approval points) is not one monolithic doc — decompose it into **sub-design docs in the same
  part folder** (parent `NNN-<slug>.md` = index/umbrella with links + shared decisions; children
  `NNNa-*.md`/`NNNb-*.md` = one bounded concern each), each independently grillable, approvable and
  implementable, each following every §0 rule (why-preamble, research, DDL/signatures, tests,
  alternatives, HTML companion). Decide the split **before** grilling so the critic reviews the
  sub-designs rather than a monolith; small designs stay single-doc.
- **Precondition deep research** (AGENTS workflow — research always precedes the draft): the doc
  cites the dated `docs/research/` report(s) and every option carries evidence, sources, and gaps.
- **Restatement**: goal, non-goals, contract impact (events/openapi/db).
- **Constraints inherited** (quoted from parent designs) — what must not be re-litigated.
- **Exact schema/contract text**: verbatim DDL/table/column/index/constraint/RLS/grant,
  idempotency, and the exact type/function/API signatures to implement.
- **Implementation walkthrough (the "how to approach implementation")**: package layout, every
  file created/modified, function/type signatures, data flow, transactions, error paths, default
  values, concurrency/race handling, idempotency, and **every edge case enumerated** (input
  classes, invalid/null/empty, oversized/deep, concurrency, missing context, out-of-band writers).
- **Complete test plan**: every assertion the tests make, enumerated (unit + integration),
  plus verify commands, the done-when proof, and rollback.
- **Alternatives with cost** for every decision; **open questions** to the user (each with a
  recommended answer); **consequences & rollback**; **same-change docs** list.

### 0b. Design-for-extensibility filter (run next, applies to every proposal)

Asmita is an **enterprise open-source platform**: different kinds of organizations (varied
tenancy, compliance, and KDF/engine preferences) ship it and extend it. Every proposal must
answer, up front, *how will someone extend this without forking core?*

Ask and record (in the design doc):
- **Seam check**: which parts of this design are extension points (a thing another org would
  swap: credential hasher, authz `Check`, OIDC/SAML wrapper, Mapper, attribute validator)? Each
  one must be an **interface + registry + shipped default** (`libs/spi/` pattern, STRUCTURE
  rule 6) or be *explicitly* sealed with the reason.
- **Default check**: for every seam, what ships as the default and when is it *proved* by an
  override test / `plugins/` demo?
- **Swappable-libs check**: libraries are small and focused; a swapped library stays contained
  behind a seam (no core change) — small-libs policy.
- **Contract check**: the extension surface (events `domain.vN.event`, `contract/` interfaces)
  is versioned and stable; a new subject/version is a deliberate bump.
- **When NOT to build a seam**: only one implementer today and no plausible second consumer
  (rule 10 — extract at second use). State that explicitly; do not silently skip.

This filter is *in addition to* the 17 grill questions below; a proposal that fails the
seam/default/contract checks without an explicit "sealed because…" reason is `REWORK`.

### 1. Restate (≤5 lines)

Write the proposal as: goal, non-goal, main interface/contract, what it touches.
If it cannot be said in 5 lines, it is not understood well enough yet.
Also state the **extension surface** in one line: *who extends this, through which seam(s),
with what defaults shipped.*
Then write the **implementation walkthrough** (§0): every file, signature, SQL statement,
edge case, and test assertion the implementer needs — a doc that needs guessing is not ready.

### 2. Grill — answer every question, "unknown" is an answer

**Grills run exactly 2 times for every proposal**, before the user sees it:

- **Round 1 — self-grill** (this skill: answers 1–17 **and** the §2b failure-mode probes,
  against the draft doc).
- **Round 2 — independent critic** (`design-critic` agent): quote-backed findings only,
  generator ≠ evaluator; the person who wrote the proposal never also evaluates it.

Both rounds are mandatory **before the doc reaches the user**; a design never reaches the
user with an open BLOCKER/MAJOR finding (§3 severity ladder) — fix, then present. After
corrections, re-grill **only the changed part** (a targeted follow-up, not a full round); the
design is ready for the user when a follow-up over the changed part surfaces nothing new.
A §8 **user answer that changes the design** triggers the post-answer amendment procedure (§4).

**Method (both rounds)** — the decision tree is resolved dependency-first:
- Ask/answer **one question at a time**; never batch across a dependency.
- Every question carries a **recommended answer**.
- **Codebase-first**: resolve anything answerable from the repo (STRUCTURE.md, designs,
  research, code) before asking the human; ask the human only for true open decisions.
- Every finding **quotes the doc it comes from** or it is dropped.
- **Evidence beats consistency**: a design can be internally consistent and still wrong.
  Every claim about existing code (line citation, signature, policy, caller, shared helper)
  is verified by grepping the repo before it is accepted; a finding proven against the code
  outranks one derived from the doc alone, and a doc citation the repo contradicts is itself
  a finding.
- **Label every finding with a severity** (§3 ladder) and carry its evidence (doc quote,
  `file:line`, or the failing reasoning) into the output.
- Leftover unknowns go to the design doc §8 as open questions for the user — never silently
  left open.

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
    Plus the **extension filter from §0**: which seams exist, what default ships, when is the
    override/plugin proof, and which parts are explicitly sealed (and why)?

**Dependencies & code volume**
13. Every dependency justified (stdlib-first, boring Go)? Name it and why stdlib is not enough.
14. Lines of code: what is the minimal diff? Prefer deleting code over adding it.

**Reversibility & proof**
15. How do we demo/verify it (exit criteria, test, Makefile target)? What is the rollback?
16. Which `MILESTONES.md` task and exit criterion does it serve? If none — stop.
17. **Extensiveness**: can the intended implementer build this **from the doc alone**, without
    guessing even one file, signature, SQL statement, edge case, or test assertion? List anything
    a fresh implementer would have to improvise (else it gets implemented wrong or differently).

### 2b. Failure-mode probes (mandatory, both rounds — after answers 1–17)

The 17 questions check *structure*; the probes below check *the defect classes Asmita has
actually shipped into review rounds* (each proven by a real critic finding). Run every probe
against every SQL statement, every branch, and every error path the doc specifies; record
pass/fail in the output. A failed probe is a finding with a severity (§3) — usually BLOCKER
or MAJOR.

- **P1 — Tenancy/RLS execution trace.** For every SQL statement the design specifies: which
  transaction executes it, and where is `SET LOCAL app.tenant_id`/`region` set? A query the
  doc runs on the bare pool where the RLS policy needs the session variable returns zero rows
  silently ⇒ BLOCKER. (Caught late in 032a: a status query specified outside `tenancy.Begin`.)
- **P2 — Branch-equivalence (oracle audit).** Enumerate every branch pair a caller can
  distinguish by data existence or state (found/miss, valid/invalid, exists/taken). For each:
  (a) equal *class* of work on both branches, or an explicit reason the difference is
  unobservable; (b) one identical error value (uniform sentinel); (c) no branch-dependent
  query/compare count. Equalizing only the miss branch, or differing error text, is an
  enumeration oracle ⇒ BLOCKER. (Caught late in 032a: found/miss timing oracle.)
- **P3 — Error taxonomy.** Classify every error the design can return: uniform sentinel
  (credential/auth failures), typed sentinel → mapped HTTP status, wrapped non-sentinel → 500.
  No PII or secret in any error string; every new sentinel has its caller-side mapping *and*
  a test pinning that mapping; every infrastructure failure path resolves to deny/500, never
  to "verified"/"allowed".
- **P4 — Call-site & test-feasibility completeness.** Every new field, method, and sentinel
  in the doc's signatures has ≥1 caller in the design (a dead member = finding); every
  enumerated test assertion references members that exist in the doc's own §signatures and
  can be written in the planned test environment (seeding helpers, build tags). An assertion
  that cannot be written without changing the design is a finding.
- **P5 — Read/write validation symmetry.** A validation rule added to a shared normalizer,
  helper, or lookup **also runs on read paths**. Decide explicitly: validate writes, keep
  reads permissive to rows older code may have written (or migrate them first) — a silent
  behaviour change on reads is a finding. (Codified from the 032a §8 Q3 decision.)
- **P6 — Reconciliation sweep.** Every stale artefact the doc carries from an earlier revision
  (comments, risk text, edge numbers, disposition tables, file lists) is updated in the same
  change as the decision that superseded it. A stale comment contradicting a fresh decision is
  a finding, not a nit, when the implementer would follow it.

### 3. Verdict

**Severity ladder** (applies to every finding in both rounds):

- **BLOCKER** — ships a vulnerability/correctness bug, breaks a hard architecture rule, or
  leaves the implementer with a structural guess. Any open BLOCKER ⇒ **REWORK** (never
  "approved with blockers outstanding").
- **MAJOR** — the implementer would build it wrong, or a specified test/audit cannot be
  written as drafted. Any open MAJOR ⇒ **APPROVED WITH CHANGES** listing every required fix.
- **MINOR** — real inconsistency/debt with a known fix, not blocking implementation.
- **NIT** — wording/style.

Produce exactly one:

- **APPROVED** — no BLOCKER/MAJOR findings; ready to implement after user confirms.
- **APPROVED WITH CHANGES** — concrete required changes enumerated (each with severity and
  evidence); the author applies them, then re-grills **only the changed part**; the verdict
  stands once that follow-up surfaces nothing new. Record both the findings and their applied
  disposition in the doc's grill section.
- **REWORK** — at least one unresolved BLOCKER (or a fundamental problem); state it and
  propose the alternative to discuss.

### 4. User gate (mandatory)

Present the proposal, **both grill rounds' verdicts**, and the open §8 questions to the user and
**stop**. Every **design doc** has an **HTML companion in the same directory with the same base
name** (`NNN-x.md` → `NNN-x.html`), produced **ad-hoc with the `html-artifact` skill** when the doc
is presented (user directive 2026-10-14; no generator tool — Markdown stays the source of truth).
**Research docs and all other docs stay Markdown-only.** Answer the
user's questions, one at a time, each with
a recommended answer, codebase-first. Do not scaffold, edit, or generate implementation code in the same turn.
Record the **user's** counter-questions/answers/resulting changes in the design doc §8
(git-tracked doc is the memory) — but never file the agent's own confirmation questions into
the doc: if the agent needs confirmation of anything, **ask the user directly in chat**. Only
after the user replies with explicit approval does development start — and then only the agreed
scope, with `MILESTONES.md` status updated at the end.

### 4b. Post-answer amendments (a §8 answer changed the design after round 2)

User answers often *extend* the design (new work item, new file, new edge). Such an amendment
has **not** been seen by either round, so it must not ride on the earlier verdict:

1. **Apply** the answer's consequences to the doc in full (work items, §signatures, edges,
   tests, file lists, risks) — never a one-line note.
2. **Self-check** the amendment against §0/§17 extensiveness and the §2b probes (P1–P6),
   recorded as a **post-round addendum** subsection in the grill record (e.g. `§10.1`), which
   explicitly states *the independent critic has not seen this amendment*.
3. **Offer a targeted critic round** over just the amended sections when the amendment adds a
   work item, a contract/seam, a file, or security-relevant behaviour; a user answer that only
   records a decision without scope change needs no extra round.
4. Present the addendum to the user with the approval ask — the verdict the user approves
   covers the amended design, not the pre-answer one.

## Output template

```markdown
## Proposal: <name>  (task M<x>.<n>)
**Priority & scope**: product | infra/ops/DX → now | slim | defer (destination milestone; reason)
**Problem statement**: <the concrete problem, in the system's own terms>
**Value**: <how it strengthens the system; ties to the part's goal/user story + proof gate>
**Criticality & priority**: <blast radius if absent/wrong; priority vs sibling tasks; task id + Depends → Done when>
**Goal / non-goal**: ...
**Contract impact**: events: none|<subject> · openapi: none|<file> · db: <tables>
**Extends through**: <seam (interface + registry + default) or "explicitly sealed — <why>">
**Alternatives considered**: 1) ... 2) ...
**Grill answers**: 1–17 (compact, honest)
**Failure-mode probes**: P1 tenancy/RLS · P2 branch-equivalence · P3 error taxonomy · P4 call sites/tests · P5 read/write validation · P6 reconciliation — state pass/fail per probe
**Findings**: <n> (<b> BLOCKER, <m> MAJOR, <mn> MINOR/NIT) — each with evidence + required change
**Risks / rollback**: ...
**Verdict**: APPROVED | APPROVED WITH CHANGES | REWORK
**Awaiting**: your approval — no code until then.
```
