# D027 — AI-native repository surface (§4.1 reconciliation)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | `G2` (global cross-cutting — `MILESTONES.md`; see §11) |
| **Author / date** | opencode, 2026-10-21 |
| **Approved by / date** | user, 2026-10-21 (chat: `approved`) |
| **Supersedes / superseded by** | — |
| **Source** | `docs/references/ai-native-software-engineering-blueprint.md` §4.1 (reference repo structure) |

## 0. Why (problem · value · criticality)

**Problem.** Asmita is an agent-developed repository whose knowledge is authoritative and
well-maintained, but its **entry points** are not: architecture is spread across
`docs/STRUCTURE.md` §1–§5, `docs/designs/00-global/007-*, 017, 018` and the research root
`docs/research/2026-10-07-…-rearchitecture.md`; there is **no root architecture entry point** and
**no documentation index**. An agent (or a new engineer) must currently read 4–6 files to learn
the shape of the system, and must already know which files those are. There is also no consolidated
**threat model** — security reasoning lives scattered across `007` §6 and per-design attack-vector
tables.

**Value.** §4.1's stated purpose is *"an agent can find the rules and authoritative docs in one
hop."* Closing the entry-point gaps makes every future task's discovery step shorter and more
deterministic, and makes the repo legible to a contributor who is not the current agent. It
strengthens the *discovery* stage (§9 Stage 2) that every task in every part depends on, and it
strengthens the Part 7 (assurance) evidence story by consolidating the threat model.

**Criticality & priority.** **Low blast radius, high leverage.** Nothing breaks today — this is
harness quality, not product capability. Per `AGENTS.md`'s priority & scope check it is
**infra/DX**, and it is *not* required by any current part's proof gate. It is **not** proposed as
a new milestone row; §11 proposes it as a bounded hygiene task to be done now, deliberately, rather
than letting it displace product work later.

**This doc decides:** which elements of the §4.1 reference structure Asmita adopts, which it maps
onto an existing authority, which it defers, and which it rejects as divergent-by-design — plus the
exact files, their content contract, and their single-authority rules.

**Depends:** — (none; additive docs).
**Done when:** `ARCHITECTURE.md`, `docs/architecture/` (5 files), `docs/index.md` and
`security/threat-model.md` exist; every boundary check resolves; `make check` green; the doc index
reconciles every §4.1 element with a verdict.

---

## 1. Proposal

**Restatement (≤5 lines):** Adopt the **4 genuine gaps** of §4.1 — root `ARCHITECTURE.md`, a
`docs/architecture/` entry-point set (5 thin docs that *point at*, never restate, existing
authorities), a root `docs/index.md` documenting one authority per kind of knowledge, and a
consolidated `security/threat-model.md`. Map every other §4.1 element onto its existing Asmita
authority (or record it deferred / divergent-by-design) **in `docs/index.md`**, so the *capability*
is discoverable under the reference name without creating a second directory. No code, no renames,
no directory moves, no new dependencies.

**This doc does NOT do:** create `specs/`, `docs/plans/`, `src/`, `test/`, `config/`, `infra/`,
`docs/contracts/`, `CODEOWNERS`, `CONTRIBUTING.md`, `evals/`, `security/agent-permissions.md`,
`security/dependency-policy.md`, or slim down `AGENTS.md` (§3 rejects each, with reason).

---

## 2. Fit in the global picture

- **Serves** `AGENTS.md`'s read-first order (step 4 = `docs/STRUCTURE.md`; step 8 = research root):
  the new entry points shorten steps 2–3 and 7, and add the missing index. **This requires one
  pointer line added to `AGENTS.md`** — see §7 and §12 F-M; without it the entry points are inert
  for agents and this doc's value claim is unattainable.
- **Registers itself in the layout authority.** `docs/STRUCTURE.md` §1/§3/§7 gain the new paths
  (§7), because `STRUCTURE.md` *is* the authoritative layout and a tree it does not name is
  itself a divergence (§12 F-C). This is a pointer registration, not a restatement.
- **Consumes** already-approved designs without changing them: `007` (four planes, small-libs,
  tenancy, attack vectors), `017` (config-first tenant capability/compliance), `018` (cache seam).
  `ARCHITECTURE.md` is a *pointer layer* over `007`, not a replacement for it.
- **Touches no module, no schema, no migration, no event, no contract.** No `go.mod` change.
- **Does not re-open any approved design.** Where this doc and an approved design appear to differ,
  the approved design wins and this doc is corrected.
- **Extends the harness, not the product.** The `ai-project-setup` skill (extended 2026-10-21,
  `references/brownfield.md`) requires exactly this shape of change: *additive first, executable
  always; restructuring an existing repository is reconciliation, not replacement.*

---

## 3. Options considered (per §4.1 element family)

Not every element gets its own row — elements with the same verdict share one.

| Option | Why considered | Why accepted / rejected |
| --- | --- | --- |
| **Adopt root `ARCHITECTURE.md`** | §4.1's one required root entry point; Asmita has none | **accepted** — highest-value single addition; pure pointer, zero duplication risk |
| **Adopt `docs/architecture/` (5 thin docs)** | §4.1 architecture folder; content exists but is scattered | **accepted, scoped** — `system-overview` + `component-model` + `dependency-rules` are thin pointers to `007`/`STRUCTURE.md` §1–2/§4; only `data-flow` and `security-architecture` add genuinely unhomed content |
| **Adopt `docs/index.md`** | §4.1 navigation + the natural home for the reconciliation table | **accepted** — this is where "one authority per kind of knowledge" is recorded |
| **Adopt `security/threat-model.md`** | §4.1 `full`-profile item; Asmita's threat reasoning is scattered across `007` §6 + per-design tables | **accepted** — consolidates; must *aggregate and cite*, not re-derive (otherwise it duplicates `007` §6) |
| Create `specs/` | §4.1 specifications | **rejected** — `docs/designs/<part>/NNN-*.md` **is** the specification authority (approved-before-code, acceptance criteria, verify record, §8 decisions). A `specs/` tree would be a second authority for the same knowledge. Mapped in `docs/index.md` |
| Create `docs/plans/` | §4.1 durable multi-stage plans | **rejected** — `MILESTONES.md` (tasks, deps, status, proof gates) + `.harness/tasks/*.json` (per-task contract) + design docs §10 (verify record) already own this, and own it better. Mapped |
| Create `src/` | §4.1 generic layout | **rejected — divergent-by-design** — Go convention is `cmd/` + `modules/` + `libs/` + `plugins/`, glued by `go.work` (`STRUCTURE.md` §1). `references/language-profiles.md` (skill) records this mapping |
| Create `test/` | §4.1 test tree | **rejected — divergent-by-design** — `STRUCTURE.md` §1 + §6 own the choice: tests colocated in-module (`*_integration_test.go`, `-tags=integration`), fixtures in `testdata/`. Renaming to `test/` would break `make test-integration` and every module's build |
| Create `config/` | §4.1 config tree | **rejected — divergent-by-design** — `STRUCTURE.md` §2 rule 7: **env-only** config/secrets, never in repo. `STRUCTURE.md` §6 carries the env inventory. A `config/` tree would contradict an approved hard rule |
| Create `infra/` | §4.1 infra tree | **rejected** — `deployments/compose/` is the existing equivalent (`STRUCTURE.md` §1). Renaming buys nothing |
| Create `docs/contracts/{api,events,schemas}` | §4.1 contract home | **rejected** — `docs/openapi/<module>.yaml` is the **declared** contract home (`STRUCTURE.md` §3). **Verified caveat: that directory does not exist yet** (no OpenAPI file is written until M5.2), so this is a *declared-but-uncreated* convention, not an occupied authority. Creating `docs/contracts/` now would pre-empt M5.2's own layout decision for no gain. Mapped in `docs/index.md` as "declared, not yet created" |
| Create `evals/` | §4.1 eval framework | **deferred** — genuinely absent, genuinely useful, but has **no consumer and no proof gate**. Per the priority check it does not belong in this change; §11 proposes it as its own later task (Part 7 / assurance) with a fixture format |
| Create `security/agent-permissions.md` | §4.1 agent permissions | **rejected** — Asmita's agent permissions are **enforced** in `.opencode/agents/*.md` frontmatter (`edit: deny` on both critics, scoped bash allow-lists) — strictly stronger than the blueprint's prose file, and the blueprint's own red flag is *"permissions that exist only in a prompt."* A prose copy would either drift or be a bare pointer. `AGENTS.md` already states the model; `docs/index.md` names the frontmatter as the authority |
| Create `security/dependency-policy.md` | §4.1 dependency policy | **rejected** — `STRUCTURE.md` §5 **is** the dependency policy (every dep justified, small-libs policy, chosen/deferred status), plus each `go.mod`. A third restatement would be a duplicate authority. Mapped in `docs/index.md` |
| Slim `AGENTS.md` (185 → navigator) | §4.1/§5 "point to detailed documents instead of embedding" | **rejected** — (a) it is **behaviour-affecting**: `opencode.json` injects `AGENTS.md` **and** `MILESTONES.md` as instructions into every session (`"instructions": ["AGENTS.md","MILESTONES.md"]`), so moving the workflow digest out changes what every future agent reads first; (b) it **is not actually failing** the skill's ~250-line heuristic (185 lines, verified); (c) Asmita *does* point (`STRUCTURE.md`, `MILESTONES.md`, designs) — it embeds only the rules *digest*, which is the correct content for a rules-critical file. **Note:** this rejects *moving the digest out*; it does **not** reject adding a one-line pointer to the new entry points — see §7 comment column and §12 F-M. Recorded **divergent-by-design** in `docs/index.md` |
| `CONTRIBUTING.md`, `CODEOWNERS`, `.editorconfig` | §4.1 root files | **deferred** — single-maintainer repo; `AGENTS.md` owns the working agreement; deferred until a second contributor exists or CI needs ownership rules |
| `.env.example` | §4.1 secrets hygiene | **deferred** — the env inventory is authoritative in `STRUCTURE.md` §6; an example file adds no information today. Revisit when the var count makes a copy useful |

---

## 4. Reasoning & best practices

- **Reconciliation, not replacement** (skill `references/brownfield.md`). Every §4.1 element is
  classified present / gap / duplicate-risk / divergent-by-design, with a reason, and recorded in
  `docs/index.md`. Cosmetic conformance — renaming directories, adding empty scaffolding, creating
  parallel documents so the tree *looks* like the reference — is the failure mode this design
  explicitly avoids.
- **One authority per kind of knowledge** (skill `references/reconciliation.md`). Every new file is
  either a **pointer** (links, carries no rules of its own) or **genuinely unhomed knowledge**.
  Nothing restates an existing authority.
- **Entry points must be executable.** `docs/index.md` and `ARCHITECTURE.md` are only useful if
  their links resolve. §9 adds a **link check** to `make check` — the smallest guard that fails on
  a real violation, satisfying §2.2 ("documentation is necessary but not sufficient") and the
  skill's step 5 ("make one boundary executable").
- **Minimal, additive diff** (`STRUCTURE.md` §2 rule 10). 9 new files + 3 one-line pointer
  additions. **No path is moved and no content is relocated** — but see §7: three *existing*
  files gain a **pointer line** so the new entry points are reachable and so the authoritative
  layout acknowledges them. A pointer line is not a restatement and does not create a second
  authority.
- **Security docs aggregate, never re-derive.** `security/threat-model.md` cites `007` §6,
  `016`/`023*`/`026*` attack-vector tables and the research root; it introduces no new mitigation
  claim. Where it must add (agent-threat surface, deliberately absent from `007` §6, which predates
  the agent workflow), it says so explicitly.

---

## 5. Standards adherence

| Standard / convention | How this design adheres | Where |
| --- | --- | --- |
| Blueprint §4.1 (reference structure) | 4 gaps adopted, 15 elements mapped/deferred/rejected with reasons | `docs/index.md` §"§4.1 reconciliation" |
| Blueprint §2.2 (docs not enough) | entry-point links made executable by a check | §9 link check |
| Blueprint §4.2 / §15.5 | `AGENTS.md` stays the agent navigator; security policy consolidated once | §7 |
| Blueprint §22.2 (harness changes are reviewed changes) | this doc + grill + user approval precedes any file creation | this doc |
| `ai-project-setup` skill `references/brownfield.md` | four-bucket classification applied element-by-element | §3 |
| `ai-project-setup` skill `references/reconciliation.md` | one authority per kind; no duplicates; guard added | §3, §9 |
| `STRUCTURE.md` §2 rule 10 (minimal code) | 8 additive files; no renames; no new deps | §7 |
| `STRUCTURE.md` §1 (layout is authoritative) | no path in §1 changes | §7 |
| `AGENTS.md` (design gate) | `DRAFT` until user flips `APPROVED`; no file created before that | header |

**Honest gaps:** the blueprint's §17 evidence format and §18 evaluation framework remain
unadopted (deferred with `evals/`, §11). §12.3 release/supply-chain controls remain M6.4/M6.5 work.

---

## 6. Attack vectors (design perspective)

This change is docs-only; the attack surface is the **harness**, not the product.

| # | Vector | Why it applies | Mitigation in this design | Residual risk |
| --- | --- | --- | --- | --- |
| 1 | **Second authority created by this change** — a new doc restating `007`/`STRUCTURE.md` rules, then drifting from them | the classic failure of "add §4.1 structure to an existing repo" | every new file is pointer-only except `data-flow`, `security-architecture`, `threat-model`; each names its source in a header; §9 adds a link check; §10 rollback is `git revert` | Low |
| 2 | **Stale entry point** — a link rots, an agent follows it and reads nothing | entry points are load-bearing for discovery | §9 executable link check in `make check` | Low |
| 3 | **Threat-model overclaim** — aggregate doc asserts a mitigation the design does not have | security docs are the highest-consequence place to be wrong | `threat-model.md` cites the owning design per row; introduces no new claim; reviewer checks citations | Low–Medium |
| 4 | **Prompt-injection surface widened** — new docs are agent-readable content | blueprint §15.4: repo content is untrusted input | new docs contain no instructions to agents (no "run X" directives); `AGENTS.md` remains the only instruction authority | Low |
| 5 | **PII/secret leakage into docs** | STRUCTURE rule 7 | no tenant/PII/secret data in any new file; `security/threat-model.md` recaps *classes* of data, never values | Low |

---

## 7. Exact files created / modified

**Created (9):**

| Path | Kind | Content contract |
| --- | --- | --- |
| `ARCHITECTURE.md` | root entry point, **pointer** | ≤120 lines. Component map (four planes + gateway + console, **linking** `007` §1 — not restating it), boundaries & dependency direction (**linking** `STRUCTURE.md` §2), storage/event/tenancy model (**linking** `STRUCTURE.md` §1–2), the config-first principle (**linking** `017`), main data flows (**linking** `docs/architecture/data-flow.md`), and a "read next" table → `STRUCTURE.md`, `MILESTONES.md`, `docs/index.md`, `docs/decisions/`, research root. **Carries no rule text of its own.** |
| `docs/index.md` | navigation + **reconciliation record** | The §4.1 reconciliation table (§8 below, verbatim). "How to find a decision / a design / a contract / a command" — each row a **pointer**, never a restated fact. Doc-directory map limited to *where to look*, explicitly deferring to `STRUCTURE.md` §3 for *where code goes* (see §8 collision note). |
| `docs/architecture/system-overview.md` | pointer | One line describing what Asmita is + deployment shape (one binary) + the four planes, each **linking** `007` §1 and the module `README.md`. No restated detail. |
| `docs/architecture/component-model.md` | pointer | Module table → owner, schema, status, **link to the module `README.md`** and `STRUCTURE.md` §1. No restated module descriptions. |
| `docs/architecture/dependency-rules.md` | pointer + **enforcement map** | **The allowed import edges are NOT re-listed** — one line + link to `STRUCTURE.md` §2 rules 1/4/5, which is the authority. What this file adds is the **enforcement map**: one row per rule → the executable guard (`scripts/check-boundaries.sh`, `modules/authn/firewall_test.go`, CI) → what it catches. That mapping exists nowhere today; the edge list does. |
| `docs/architecture/data-flow.md` | **new content** (§12 F-J schema below) | Five flows with **no single existing home**: (1) request→gateway→tenant resolution→module, (2) mutation→one tx (business + outbox + audit), (3) outbox→relay→inbox/consumer, (4) OIDC authorize→login→token→session, (5) tenant-config resolution (singleflight→cache→DB→fail-closed). **Per-flow schema:** `## Flow N — <name>`, `**Steps:**` mermaid `sequenceDiagram`,
`**Sources:**` a bulleted list of `file#section` anchors that own each step,
`**New here:**` what this doc states that no single source did before (may be "nothing"). |
| `docs/architecture/security-architecture.md` | **new content** (§12 F-J schema below) | **Per-section schema:** `## <Trust boundary>`, `**Boundary:**` what separates what,
`**Controls:**` bullets with the owning `file#section`,
`**Enforced by:**` the guard or a "none — design only" marker.
Sections: edge · tenant boundary · store · SPI seam · agent. Plus "where PEP/PDP sit" (linking `007` Q7) and secret/PII rules (**linking** `STRUCTURE.md` §2 rule 7, `007` §4 — not restating them). |
| `security/threat-model.md` | **aggregate** | **Fixed row schema:** `| ID | Threat | Asset | Vector | Mitigation | Owner (file#section) | Residual risk | Status |`. Sources: `007` §6 + the attack-vector tables of `016`, `023*`, `026*` + the blueprint's agent-threat list (§15.1). A `**Provenance:**` column marks each row **consolidated** (existed in an owner doc) or **new** (agent surface — stated as new). Adds no mitigation claim not present in an owner doc. |
| `scripts/check-docs-links.sh` | **new script** (§9) | POSIX `sh` (no Python/Node — CI installs neither). Rooted at `git rev-parse --show-toplevel` (matching `scripts/check-boundaries.sh`), falling back to `$(pwd)` outside a repo. See §9 T1–T5 for the exact contract. |

**Modified (3) — each a one-line pointer, no content moved:**

| Path | Change | Why this is not a duplicate authority |
| --- | --- | --- |
| `Makefile` | Add `docs-links` target → `scripts/check-docs-links.sh`; add `docs-links` to the `check` prerequisite list. | Executable wiring only. |
| `AGENTS.md` | Add **one entry** to the "read-first order" list pointing at `ARCHITECTURE.md` + `docs/index.md` (a pointer line). | This is **not** the rejected slim-down (which would *move* the workflow digest out). It adds one navigation line so the new entry points are reachable. Without it the change's stated value is unattainable — see §12 F-M. |
| `docs/STRUCTURE.md` | Add `docs/index.md`, `docs/architecture/`, `security/` to the §1 tree, and add two rows to §3 "Where does X go?" (architecture entry point → `ARCHITECTURE.md`; doc index → `docs/index.md`); extend §7's "Adding a module" step 6 to name the new entry points in its update list. | `STRUCTURE.md` is the **authoritative layout**; if it does not name the new files, this change *creates* the divergence it claims to prevent (§12 F-C, F-L). Registering them is the fix. |

**Explicitly NOT touched:** `MILESTONES.md`, `.opencode/**`, `README.md` layout table (see §8
collision resolution), `go.work`, every `go.mod`, every `modules/**`, `libs/**`, `plugins/**`,
`deployments/**`, `.github/**`, `docs/designs/README.md`, `docs/designs/TEMPLATE.md`,
`docs/research/**`, `docs/references/**`.

---

## 8. The §4.1 reconciliation table (goes into `docs/index.md`)

> **Verified against the filesystem 2026-10-21** (§12 round-2 critic required this). "Declared"
> means `STRUCTURE.md` names the path but it is not on disk yet — that is recorded honestly rather
> than as "present".

### 8.1 Collision resolution — "where does X live" already has three publishers

"Where does document X live" is currently published in **three** places: `docs/STRUCTURE.md` §3
("Where does X go?"), `README.md`'s "Repository layout" table (`STRUCTURE.md` §7 makes it a
*maintained* artifact), and `AGENTS.md`'s "Where things are" table. Rather than adding
`docs/index.md` as a **fourth**, this design assigns exactly one authority per *scope*:

| Knowledge | Single authority | The others become |
| --- | --- | --- |
| **Where code / schemas / migrations / contracts go** | `docs/STRUCTURE.md` §3 (unchanged) | `docs/index.md` **links** to it; `README.md` table stays as-is (it is code-layout, not doc-navigation) |
| **Which document is authoritative for which kind of knowledge** | `docs/index.md` §"One authority per kind" (**new — this knowledge had no home**) | — |
| **Root files an agent must read, in order** | `AGENTS.md` "read-first order" (unchanged; gains one pointer line) | `docs/index.md` links to it |
| **§4.1 element ↔ Asmita verdict** | `docs/index.md` §"§4.1 reconciliation" (**new**) | this design §8 is the source; the doc is the durable copy |
| **Module dossiers** | `docs/designs/README.md` + `docs/templates/module-readme.md` | `docs/index.md` links to both |

`docs/index.md` therefore **adds** the two kinds that had no home and **links** to the four that
do. It is explicitly **not** a fourth copy of the code-layout map — §12 F-E is closed by this
assignment.

### 8.2 Reconciliation table

| §4.1 element | Asmita verdict | Authority / reason |
| --- | --- | --- |
| `AGENTS.md` | present (divergent-by-design: embeds the rules digest, 185 lines, verified) | `AGENTS.md` — deliberately not slimmed (opencode.json injects `AGENTS.md` **+** `MILESTONES.md`; under the ~250-line heuristic). **Gains one pointer line** (§7) |
| `README.md` | present | `README.md` |
| `ARCHITECTURE.md` | **gap → created** | `ARCHITECTURE.md` (this design) |
| `CONTRIBUTING.md` | deferred | `AGENTS.md` working agreement; revisit at second contributor |
| `SECURITY.md` | deferred | `security/threat-model.md` (this design); reconsider with M6.4 |
| `CODEOWNERS`, `.editorconfig` | deferred | single maintainer |
| `.env.example` | deferred | env inventory is `STRUCTURE.md` §6 |
| `docs/index.md` | **gap → created** | this design (§8.1 scopes it against the three existing publishers) |
| `docs/product/` (vision, glossary, NFRs) | mapped | `README.md` (vision) · `docs/decisions/` (choices) · NFRs in `007` §5 + `MILESTONES.md` proof gates |
| `docs/architecture/` | **gap → created** | this design (5 files) |
| `docs/decisions/` | present | `docs/decisions/NNN-*.md` — ADRs `001`–`004` (4 files, verified) |
| `docs/decisions/README.md`, `docs/decisions/ADR-template.md` | absent (not a §4.1 item) | `docs/designs/README.md` is the lifecycle doc; an ADR README is optional — **not adopted**, noted here so the table is complete |
| `docs/designs/README.md` | present (**missed in draft 1** — §12 F-G) | `docs/designs/README.md` — design lifecycle + folder layout. Pointed at from `docs/index.md` |
| `docs/designs/TEMPLATE.md` | present (**missed in draft 1** — §12 F-G) | `docs/designs/TEMPLATE.md` — design doc template. Pointed at from `docs/index.md` |
| `docs/templates/module-readme.md` | present (**missed in draft 1** — §12 F-G) | module dossier template, referenced by `AGENTS.md`. Pointed at from `docs/index.md` |
| `docs/contracts/{api,events,schemas}` | mapped (**declared, not yet created**) | `docs/openapi/<module>.yaml` is *declared* in `STRUCTURE.md` §3 but **the directory does not exist** (no OpenAPI until M5.2). Not adopted: M5.2 owns that layout decision |
| `docs/development/` | mapped | `AGENTS.md` (commands) · `STRUCTURE.md` §6 (conventions, env) |
| `docs/operations/` | **declared, not yet created** (was wrongly "present" in draft 1 — §12 F-B) | `STRUCTURE.md` §1 declares it; **`docs/operations/` is not on disk** (M6 work). Recorded honestly |
| `docs/plans/` | rejected (duplicate-risk) | `MILESTONES.md` + design docs §10 (verify record). **Correction (§12 F-F):** `.harness/tasks/*.json` covers **M0 only** (7 files, `m0-*`) and is *not* cited as the plan authority for M1+ — the claim was overstated in draft 1 |
| `specs/` | rejected (duplicate-risk) | `docs/designs/<part>/NNN-*.md` (acceptance criteria, §8 decisions, §10 verify record — verified present in `016`/`023*`/`026*`) |
| `src/` | divergent-by-design | `cmd/`, `modules/`, `libs/`, `plugins/` + `go.work` |
| `test/` | divergent-by-design | in-module `*_integration_test.go` + `testdata/` |
| `evals/` | **deferred** | no consumer/proof gate; own later task (§11) |
| `scripts/` | present | `check-boundaries.sh`, `demo.sh`, `oidc-conformance.sh` + `check-docs-links.sh` (new); entry point is `make check` |
| `config/` | divergent-by-design | env-only config (`STRUCTURE.md` §2 rule 7) |
| `security/threat-model.md` | **gap → created** | this design |
| `security/dependency-policy.md` | mapped | `STRUCTURE.md` §5 |
| `security/agent-permissions.md` | rejected (duplicate-risk; frontmatter is stronger) | `.opencode/agents/*.md` frontmatter + `AGENTS.md` |
| `infra/` | mapped (different name) | `deployments/compose/compose.yaml` (verified present) |
| `.github/` | partial | `workflows/ci.yml` present; issue/PR templates deferred until contributors |
| `build-and-package-files/` | mapped | `go.mod` per module + `go.work` |

---

## 9. Test plan (every assertion)

**Critical finding applied (§12 F-D):** `AGENTS.md` and `README.md` contain **zero** Markdown
`](path)` links (verified: `grep -c '](' AGENTS.md README.md` → `0` / `0`). They reference paths as
**inline code** (`` `docs/STRUCTURE.md` ``). A link checker that only resolves `](path)` would
silently check nothing in the two most-read files. The checker therefore has **two reference
classes**, and both are assertions:

- **class L** — inline Markdown link `](target)`
- **class C** — inline-code path reference `` `path` `` where `path` looks like a repo path
  (starts with `docs/`, `modules/`, `libs/`, `plugins/`, `cmd/`, `scripts/`, `.opencode/`,
  `deployments/`, or is a bare known root file such as `MILESTONES.md`, `AGENTS.md`, `README.md`)

Both classes: strip a trailing `#anchor`, strip a trailing `/`, and **skip** any path containing a
placeholder token (`<`, `>`, `*`, `NNN`, `M<x>`, `YYYY`, `{`) — those are patterns, not paths.
Skip fenced code blocks entirely.

**Script assertions** — `scripts/check-docs-links.sh` (new, `make docs-links`):

| # | Test | Assertion |
| --- | --- | --- |
| T1 | Entry-point set is complete | exits 1 listing any missing file among the entry-point set: `AGENTS.md`, `README.md`, `ARCHITECTURE.md`, `docs/index.md`, `docs/architecture/{system-overview,component-model,dependency-rules,data-flow,security-architecture}.md`, `security/threat-model.md`, and — added by `UX.6` (2026-10-21) — `docs/designs/UX-design/spec.md` |
| T2a | class L resolves | for every `](target)` in the entry-point set: resolve relative to the linking file's directory; fail + list offenders if the target does not exist. Anchors (`#x`) stripped before resolution |
| T2b | class C resolves | for every inline-code path reference matching the path shape above in the entry-point set: resolve relative to **repo root**; fail + list offenders if it does not exist. Placeholder-bearing references are skipped (they are patterns) |
| T3 | External targets are not fetched | `http(s)://` targets are never fetched; the checker only asserts the scheme form (`^https?://`) — no network in CI. `mailto:` and bare `#anchor` targets are skipped |
| T4 | No placeholders in entry points | exits 1 if `[PLACEHOLDER]`, `TODO`, `FIXME`, or `TBD` appears in any entry-point file |
| T5 | Honest exit codes | prints `ok — <n> links checked` and exits 0 on success; prints the offending `file:line` list and exits 1 otherwise. **Never exits 0 when it checked zero links** (guards against a checker that silently matches nothing — the F-D failure mode) |
| T5b | Coverage floor | **Per-file** for the two all-class-C files: asserts `AGENTS.md` and `README.md` each yield **≥8** class-C references, so either file's format can break without the other masking it (implementation-critic finding 1 — a global sum let `AGENTS.md` drop to 0 undetected). Global floor `≥1` class L across the set, `≥8` class C across the set |

Class L is resolved **relative to the containing file** (a nested doc links the root as
`../ARCHITECTURE.md`; copying a root-style `](docs/…)` into a nested doc resolves to `docs/docs/…`
and fails — the convention is deliberate, documented in the script header).

A `<!-- docs-links:skip -->` … `<!-- docs-links:on -->` region exempts **class-C labels only** —
the reference-structure element names in the reconciliation table that this repo deliberately does
not create. **Class-L links are still checked inside the region**, so the escape hatch cannot hide
a dangling link (implementation-critic finding 3, verified: a ghost `](…)` inside the region exits
1). **Exactly one file (`docs/index.md`) may declare a region** — any other file that declares one
fails with `UNEXPECTED SKIP REGION` and its labels are still resolved, so the exemption is a
bounded, declared exception rather than a general escape hatch (user decision, 2026-10-21).

**Repo-level assertions:**

| # | Test | Assertion |
| --- | --- | --- |
| T6 | `make check` stays green | `docs-links` added to `check: fmt build vet lint boundary test docs-links`; every prior target unchanged |
| T7 | No import edge changed | `go list -deps -test` sets for every module are byte-identical to the pre-change baseline (`scripts/check-boundaries.sh` compares against the same rules; recorded as a diff of `make boundary` output before/after) — **not** a restatement of T6 |
| T8 | *(manual review item — not a script assertion; §12 F-H)* | `docs/index.md` §"One authority per kind" has exactly one authority per row, and §8.2 covers every §4.1 element. Recorded in §10's verify record by human/agent review, not by CI |
| T9 | Citation integrity | every `file#section` anchor in `docs/architecture/*.md` and `security/threat-model.md` resolves to an **existing file** (covered by T2b), and the cited section heading exists (review item, since `#section` headings are not machine-addressable today — recorded, not asserted) |
| T10 | Threat rows are owned | every row in `security/threat-model.md` has a non-empty `Owner` cell whose file part resolves (T2b covers the file) and a `Provenance` value of `consolidated`/`new` |
| T11 | No secrets/PII | review item: `git grep` the new files for the known dev passwords (`tenantlogin`, `systemlogin`), any `://user:pass@`, any token-shaped string, any tenant UUID literal |
| T12 | Docs-only diff | `git diff --stat` on the implementation commit touches **only**: the 9 created paths (§7) + `Makefile` + `AGENTS.md` + `docs/STRUCTURE.md`; asserts no `go.mod`, no `modules/**`, no `libs/**`, no `docs/designs/**`, no `docs/research/**` |

---

## 10. Verify, rollback, consequences

**Verify commands** (recorded in §10.1 on completion):

```sh
make docs-links        # T1–T5
make check             # T6, T7
make test-integration  # unchanged; proves nothing regressed
bash scripts/check-docs-links.sh   # direct run, exit code recorded
```

### 10.1 Verify record (2026-10-21)

Run after the build + the implementation-critic corrections, on branch
`skill/ai-project-setup-extensions`.

| Command | Result | Exit |
| --- | --- | --- |
| `make docs-links` | `ok — 298 links checked (class L: 17, class C: 281)` | 0 |
| `make check` | all stages green — build, vet, lint, `boundary OK (13 workspace modules)`, `docs-links`, tests | 0 |
| `make test-integration` | all packages ok (dev env up: postgres/redis/jaeger) | 0 |

**Negative assertions reproduced** (the checker genuinely fails when it should — the F-D failure
mode; each run restores the file afterward and re-verifies green):

| Injected fault | Observed | Exit |
| --- | --- | --- |
| invented Markdown link `](docs/totally-invented-qz.md)` in `ARCHITECTURE.md` | `DANGLING: ARCHITECTURE.md -> …` | 1 |
| invented inline-code path `` `docs/another-invented-qz/file.md` `` in `docs/index.md` | `DANGLING: docs/index.md -> …` | 1 |
| ghost Markdown link **inside** a `docs-links:skip` region | `DANGLING: docs/index.md -> …` (region no longer hides class-L) | 1 |
| `docs-links:skip` region injected into `ARCHITECTURE.md` (one-file rule, user decision §13 #6) | `UNEXPECTED SKIP REGION in ARCHITECTURE.md — only docs/index.md may declare one` **and** the label inside it still resolved | 1 |
| `AGENTS.md` emptied of all inline-code refs (per-file floor) | `COVERAGE: AGENTS.md yielded only 0 inline-code paths (expected >=8)` | 1 |
| `TODO` appended to an entry point | `PLACEHOLDER in <file>:<line>` | 1 |
| an entry-point file removed (`security/threat-model.md`) | `MISSING ENTRY POINT: security/threat-model.md` | 1 |
| declared-but-uncreated `docs/openapi/`, `docs/operations/` referenced | `ok — …` (accepted, as designed) | 0 |

**Portability** confirmed by the implementation critic: identical output under ubuntu/mawk 1.3.4
and gawk 5.2.1, so CI (no Python; Go + golangci-lint only) runs the check unchanged.

**Rollback:** pure documentation + one additive script/target. `git revert <commit>` restores the
prior state exactly; no data, no schema, no contract, no runtime state is involved.

**Becomes harder:** nothing operational. The cost is that the entry points must be kept current
when the architecture changes.

**Currency mechanism (fixed — §12 F-L).** Draft 1 relied on `STRUCTURE.md` §7's "Adding a module"
step 6, but that rule enumerates only *"this file + `MILESTONES.md` + README layout table + GitHub
issue"* — it would **not** fire for the new files. The mechanism is therefore made real in the same
change (§7): step 6 of the `STRUCTURE.md` checklist gains `ARCHITECTURE.md` + `docs/index.md` +
`docs/architecture/*` to its update list. Combined with T2a/T2b (a stale link fails CI), T4
(placeholder fails CI) and T5b (a silently-emptied checker fails CI), the flagship artifact has an
actual, tested currency rule rather than a referenced one that does not name it.

---

## 11. MILESTONES.md row (proposed — user decision)

`AGENTS.md`/`MILESTONES.md` say infra/DX work that is not required by a current proof gate defaults
to a later milestone, and that **only the user re-orders milestones**. This doc therefore proposes,
and does not assume:

| Option | Row | Part | Depends | Done when |
| --- | --- | --- | --- | --- |
| **A (recommended)** | `G2` — AI-native repo surface (§4.1 reconciliation) | Global cross-cutting | — | the 4 gaps exist, link check green in `make check`, `docs/index.md` reconciles every §4.1 element |
| B | fold into Part 7 (Assurance) alongside 6.1 (evidence bundle) | Part 7 | M5 | as above, delivered with the compliance evidence work |
| C | no row — treat as one-off hygiene, logged only here | — | — | as above |

`evals/` + the blueprint's §17 evidence format / §18 evaluation framework are proposed as a
**separate later task** (its own row when the user chooses), not part of this one — it has no
consumer today.

---

## 12. Grill verdict

### Round 1 — self-grill (`design-grill`), 2026-10-21

**Priority & scope check (skill §"Priority & scope check"):** Class = **infra/DX** (repo hygiene,
doc entry points). Initial-scope test = **not required** by any current part's proof gate ⇒ defaults
to a later/ops milestone. Criticality = low blast radius (nothing breaks; harness quality).
Overlap = **Part 7 (6.1 evidence bundle)** partially overlaps the threat-model consolidation and
fully owns `evals/`. **Decision: now, as a bounded hygiene task (§11 option A, recommended; user's
call), with `evals/` deferred.** Recorded, not silently ordered.

**§0 extensiveness + §0b extensibility filter:**

| §0 requirement | Status |
| --- | --- |
| Why-before-what preamble | ✅ §0 (problem · value · criticality) |
| Split into sub-designs | **N/A — single bounded concern** (doc entry points only; no modules/seams/contracts; one approval point). Small design ⇒ single doc per skill. |
| Precondition deep research | ⚠️ **deviation, declared**: this is not a technical/domain design — the "research" is the blueprint doc itself (`docs/references/ai-native-software-engineering-blueprint.md`), the extended skill's `references/brownfield.md`/`reconciliation.md`/`language-profiles.md`, and the existing Asmita authorities. No `docs/research/` report is warranted for choosing which doc entry points to add. Stated here rather than fabricated. |
| Restatement ≤5 lines | ✅ §1 |
| Constraints inherited (quoted) | ✅ §2 (quotes `007`, `017`, `STRUCTURE.md` §2) |
| Exact schema/contract text | **N/A** — no DDL, no contract, no signature. §7 gives the per-file content contract instead, which is the equivalent precision for a docs deliverable. |
| Implementation walkthrough (every file) | ✅ §7 (8 created, 2 modified, content contract each) |
| Complete test plan (every assertion) | ✅ §9 (T1–T12) |
| Alternatives with cost | ✅ §3 (one row per element family, with the rejection reason) |
| Consequences & rollback | ✅ §10 |
| Same-change docs | ✅ §8 (the table itself goes into `docs/index.md`); §7 lists exactly what is written |
| §0b seam check | **N/A — explicitly sealed**: this change introduces no extension point (no interface, no registry, no default). It touches no runtime code. Stating it rather than skipping. |
| §0b contract check | **No contract change** — no event subject, no OpenAPI file, no schema. |

**Answers 1–17:**

1. **Simplest version shipping the exit criteria?** The 4 adopted items are already the reduced
   set — my first pass proposed 6 and 4 dissolved on inspection. What can still be deleted:
   `security/threat-model.md` (defensible to defer: `007` §6 already carries the product threats)
   and `docs/architecture/security-architecture.md` (overlaps the threat model). **Keeping both**:
   the threat model is the one §4.1 element whose content genuinely has no single home, and §4.1
   treats threat-model as the `full`-profile security deliverable. If the user wants the smallest
   possible change, drop these two and adopt 2 items (`ARCHITECTURE.md`, `docs/index.md`).
2. **Two alternatives + cost?** (a) *Adopt all 26 §4.1 elements* — rejected: creates ≥6 duplicate
   authorities (`specs/`, `docs/plans/`, `docs/contracts/`, `security/dependency-policy.md`,
   `config/`, `infra/`) that will drift from `docs/designs/`, `MILESTONES.md`, `STRUCTURE.md` §5,
   `docs/openapi/`; cost = permanent sync debt + agent misdirection, for zero capability gain.
   (b) *Do nothing* — rejected: `ARCHITECTURE.md` is genuinely absent and §4.1's core promise
   ("one hop") is unmet; cost = every future task's discovery stage re-derives the layout.
   (c) *Adopt the 4 gaps* — chosen: max value, min duplication; cost = one link check to maintain.
3. **Breaks first at 10x?** The link check is O(files) over a fixed entry-point set — no scaling
   concern. The real 10x risk is **drift**: at 10× contributors, `docs/index.md` rots. Mitigated by
   T2/T4 (a stale link or leftover placeholder fails CI). At 10× docs, the entry-point set stays
   fixed by design (only 10 files are checked), so CI time does not grow.
4. **Contract/version impact?** **None.** No event subject, no envelope, no OpenAPI file, no DB.
5. **Anything becoming non-immutable/non-append-only?** **No.** Audit and identity lifecycle are
   untouched. Docs are not an immutability surface.
6. **Every new row/table carry `tenant_id` + `region`?** **N/A — no table, no row, no store.**
7. **PEP/PDP?** **N/A — no data path.** The doc-entry-point layer is not request-reachable. The
   *agent* trust boundary is documented in `security/threat-model.md` (§7) but is not a PEP.
8. **New secrets or PII paths?** **No new secrets.** PII: the new docs must contain no tenant/PII
   values — enforced by T11 (`git grep` review) and by §6 vector 5.
9. **Touches another service's DB?** **No** — no DB touched at all.
10. **Write + outbox + audit in ONE tx?** **N/A** — no write path.
11. **One `go.mod` per module + `go.work`?** **Holds — unchanged.** No `go.mod`, no `go.work` edit.
12. **Interface + registry where the plan says extensible?** **N/A — explicitly sealed**, see §0b
    row above. This is a docs change; the `STRUCTURE.md` §4 SPI seams are untouched.
13. **Every dependency justified?** **Zero new dependencies.** `check-docs-links.sh` is POSIX
    shell + `grep`/`awk` (stdlib-first; no Python, no Node). Note: the *repo* has no `python3`
    guarantee in CI (`.github/workflows/ci.yml` installs Go + golangci-lint only) — so a shell
    script, not a Python one, is the correct choice. **This is a real constraint I verified.**
14. **Lines of code — minimal diff?** **9 new files + 3 one-line pointer additions.** No code
    deleted (nothing to delete). This is the minimum that closes the 4 gaps.
15. **Demo/verify + rollback?** `make docs-links` (T1–T5) wired into `make check`; `make check` +
    `make test-integration` re-run; rollback = `git revert <commit>` (docs-only, no state).
16. **Which `MILESTONES.md` task?** **None today** — hence §11: the skill says *"if no task is
    served, stop"*, and `AGENTS.md` says only the user re-orders milestones. So the doc does **not
    assume** a row: it proposes `G2` (recommended), folding into Part 7, or a no-row hygiene task,
    and **asks the user**. This is the honest resolution of the "which task?" question rather than
    inventing a milestone id.
17. **Extensiveness — buildable from the doc alone?** **Yes, for the docs themselves**: §7 gives
    each file a content contract; §8 gives the reconciliation table verbatim; §9 gives every
    assertion; §7 names the exact script path and the Makefile change. **One thing an implementer
    would otherwise improvise:** the precise link-syntax the script must handle (inline
    `](path)` vs reference-style, and anchors). §9 T2 specifies: inline links, strip `#anchor`,
    resolve relative to the linking file, ignore `http(s)://`. Improvement applied below.

**Round-1 findings applied to this doc:**

- **F1 — research deviation must be declared, not omitted.** §12 now states why no dated
  `docs/research/` report applies (research = the blueprint doc + the skill references + existing
  authorities), instead of leaving the §0 precondition silently unmet. *(§0 requires the doc to
  cite its research; an unstated deviation would be a critic finding.)*
- **F2 — the link-check runtime could break CI.** Verified against `.github/workflows/ci.yml`:
  CI installs **Go + golangci-lint only — no Python**. The first draft implied a Python helper
  (mirroring the skill's scripts). Corrected: `scripts/check-docs-links.sh` is **POSIX shell**
  using `grep`/`awk`; zero new toolchain. *(Verified, not assumed.)*
- **F3 — "which MILESTONES task" was unanswerable as written.** §11 now frames it as three explicit
  options with a recommendation and keeps it a **user decision**, per `AGENTS.md` ("only the user
  may re-order milestones") and the skill's Q16. No invented milestone id. *(This is the doc's most
  important honesty fix.)*
- **F4 — the smallest-possible variant was not offered.** Q1 now names the 2-item variant
  (`ARCHITECTURE.md` + `docs/index.md`, dropping the threat model and security-architecture) so the
  user can choose a smaller change. *(§0/§3 require the option set behind a recommendation.)*
- **F5 — exact link syntax unspecified.** §9 T2 now pins the syntax handled and the anchor/
  relative-resolution rules. *(Q17 improvisation point closed.)*

**Round-1 verdict: `APPROVED WITH CHANGES`** — F1–F5 applied above. Direction (reconciliation over
conformance, 4 gaps, executable link check) is sound and consistent with the extended skill's
`references/brownfield.md`.

### Round 2 — independent critic (`design-critic`), 2026-10-21

**Verdict: `REWORK`** — correctness of the reconciliation table, not direction. The critic verified
every §8 verdict against the filesystem and found several false claims. I re-verified each finding
myself before applying it (a critic's finding is evidence, not proof). **All 8 required changes
applied.**

| # | Critic finding | My verification | Resolution |
| --- | --- | --- | --- |
| **F-A** | `docs/openapi/` called "the authority" but **does not exist** | `ls docs/openapi` → *No such file or directory* ✅ **false claim confirmed** | §3 + §8 now say **"declared, not yet created"**; the rejection is re-argued on the honest ground (M5.2 owns that layout decision) |
| **F-B** | `docs/operations/` called "present" but **does not exist** | `ls docs/operations` → *No such file or directory* ✅ **false claim confirmed** | §8 now **"declared, not yet created"** |
| **F-C** | The new files will be **absent from `STRUCTURE.md` §1/§3** — the design creates a divergence it claims to prevent | `grep 'index.md\|ARCHITECTURE\|docs/architecture' docs/STRUCTURE.md` → **(none)** ✅ confirmed | §7 now **modifies `docs/STRUCTURE.md`** (registers the paths + 2 §3 rows + §7 step 6); §2 states why |
| **F-D** | T2 resolves **zero** links in `AGENTS.md`/`README.md` — they use **inline code**, not `](path)` | `grep -c '](' AGENTS.md README.md` → **0 / 0** ✅ confirmed; they use `` `docs/...` `` | §9 rewritten: **two reference classes (L + C)**, path-shape rules, placeholder skip, plus **T5b coverage floor** so a checker cannot silently match nothing |
| **F-E** | `docs/index.md` is itself a **fourth** "where does X live" publisher, alongside `STRUCTURE.md` §3, `README.md`'s layout table, `AGENTS.md`'s "Where things are" | All three exist and overlap ✅ confirmed | **New §8.1 collision resolution**: one authority per *scope* — index adds the 2 kinds with no home and **links** the 4 that have one |
| **F-F** | `.harness/tasks/*.json` cited as plan authority but covers **M0 only** | `ls .harness/tasks/` → 7 files, all `m0-*` ✅ confirmed | §3 + §8 narrowed: the M1+ claim is **withdrawn**; authority is `MILESTONES.md` + design §10 |
| **F-G** | Reconciliation table **missed** `docs/designs/README.md`, `docs/designs/TEMPLATE.md`, `docs/templates/module-readme.md` | All three exist ✅ confirmed | §8.2 gains **three rows**; §8.1 assigns them in the authority map |
| **F-H** | T3/T7/T8 are not real assertions; T8 is a manual item mislabeled as a test | Confirmed — `make check: fmt build vet lint boundary test` already runs `boundary` ✅ | T7 re-specified as a **baseline diff**; T8 explicitly relabeled *manual review item*; T3 pinned to a scheme-form assertion only |
| **F-I** | `dependency-rules.md` re-listing "the allowed import edges" **is** a restatement of §2 | Confirmed — the edge list has an owner ✅ | §7: the file **links** to §2 and adds only the **enforcement map** (rule → guard → what it catches), which is genuinely new |
| **F-J** | The 3 "new content" files have **no row/section schema** — highest-consequence files, least specified | Confirmed ✅ | §7 gives each a **per-section/row schema** (`Flow N`/`**Sources:**`/`**New here:**`; boundary sections; threat row columns + `Provenance`) |
| **F-K** | §11 priority/scope handling **sound** (passes); nit: "Depends: —" vs "fold into Part 7 (depends M5)" | Confirmed sound | §11 B now notes the M5 dependency explicitly, so "Depends: —" (option A/C) is not contradictory |
| **F-L** | **No mechanism keeps `docs/index.md` current** — the cited checklist rule does not name it | `STRUCTURE.md` §7 step 6 enumerates only *this file + MILESTONES + README table + issue* ✅ confirmed | §10 "Currency mechanism" section + §7 modifies §7 step 6 to name the new files |
| **F-M** | **The claimed value is unattainable** under §7's own "AGENTS.md NOT touched" constraint | Confirmed — self-contradiction ✅ | **Sharpest finding.** §3 now distinguishes *slim-down* (rejected) from *one pointer line* (accepted); §7 + §2 updated. The distinction is now explicit |
| **F-N** | Missing HTML companion | Confirmed — `027.html` absent, peers have one | Produced at presentation time (this turn) |
| — | **Count inconsistency**: "8 created" vs 9; T12 path list | Confirmed ✅ | §7 → **Created (9) / Modified (3)**; T12 lists the real set |

**Round-2 result after corrections: all 8 required changes (R1–R8) + the count fix applied.** The
direction (reconciliation over conformance; 4 gaps; executable link guard; §11 milestone honesty)
was explicitly endorsed by the critic as sound — the REWORK was about factual precision in the
reconciliation table and internal contradiction, both now fixed.

**Re-grill of changed parts (skill rule: "re-grill only the changed part"):** the changed parts are
§1–§4 (verdict wording), §7 (files, schemas, counts), §8 (factual corrections, §8.1), §9 (test
plan), §10 (currency). Each is now internally consistent and consistent with the re-verified
filesystem state. **No new unknowns surfaced** — two consecutive passes (round-1 findings F1–F5
applied; round-2 R1–R8 applied) with the second pass resolving rather than adding unknowns.

**Combined verdict presented to the user: `APPROVED WITH CHANGES`** (round 1 `APPROVED WITH
CHANGES`, round 2 `REWORK` → all findings applied). No open §8 questions remain beyond §11's
milestone-row choice, which is the user's call by rule.

---

### Round 3 — independent implementation critic (`implementation-critic`), 2026-10-21

After the build froze, the `implementation-critic` agent reviewed the diff cold (generator ≠
evaluator) on both axes — best practices and integration/merge. Verdict:
**`APPROVED WITH CHANGES`** (8 findings, all in-scope; none blocked or changed the approved
design's intent).

Findings applied in the same change:

| # | Finding | Fix |
| --- | --- | --- |
| 1 | T5b coverage floor was **global**, not per-file — emptying all class-C refs from `AGENTS.md` still passed (`EXIT=0`); the exact F-D failure mode was undetected | floor is now **per-file** for `AGENTS.md` and `README.md` (≥8 each), verified: zeroing `AGENTS.md` → `COVERAGE: AGENTS.md yielded only 0 … EXIT=1` |
| 2 | `docs/STRUCTURE.md` §1 tree had two `└──` under `scripts/` (malformed) | first child now `├──`, last child `└──` |
| 3 | `docs-links:skip` region suppressed **all** checking, so a ghost `](…)` inside it passed | region now exempts **class-C labels only**; class-L still checked inside it — verified a ghost link in the region exits 1 |
| 4 | `docs/index.md` header claimed "exactly two kinds" while three tables overlap `AGENTS.md`'s *Where things are* | header corrected: names the two additions and states the tables are the ownership view, not a re-issue of the AGENTS.md lookup |
| 5 | §… supporting claim cited stale `AGENTS.md` step numbers (3/7) after this change renumbered them | corrected to step 4 / step 8 |
| 6 | `STRUCTURE.md` §1 CI comment omitted the new `docs-links` step | comment now `(fmt, build, vet, lint, boundary, docs-links, test)` |
| 7 | class-L file-relative convention undocumented; a nested doc copying root style fails with an unclear message | documented in the script header and §9 |
| 8 | `ARCHITECTURE.md` claimed it "carries no rule text of its own" while its storage table paraphrases rules | claim softened to "owns no rule … where a table paraphrases a rule, it cites the owner and the owner wins" |

The critic independently reproduced T1–T5 and T9–T12, confirmed every enforcement-map guard
exists and enforces what it claims (`check-boundaries.sh` authn firewall section,
`modules/authn/firewall_test.go`, `modules/directory/isolation_integration_test.go`), spot-checked
≥4 threat rows against their cited owners (all true), and ran the script under ubuntu/mawk 1.3.4
and gawk 5.2.1 — identical output, so the checker is portable to CI.

---

## 13. Counter-questions & corrections

> Record of the **user's** counter-questions and decisions (each with the resulting change to this
> doc). The agent's own confirmation questions are asked directly in chat — never planted here.

| # | Question (user, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| 1 | 2026-10-21 — the blueprint was already converted once into `ai-project-setup`; vendor, rewrite, or extend in place? | **Extend in place only** (no repo vendoring) | skill extension done outside this doc (3 new `references/`); this doc is unaffected |
| 2 | 2026-10-21 — how much of §4.1 to apply? | **The additive items, via the design gate** | this doc: 4 gaps adopted, 15 elements mapped/deferred/rejected with reasons (§3, §8) |
| 3 | 2026-10-21 — what to do with the untracked blueprint doc? | **Move to `docs/references/`** | moved to `docs/references/ai-native-software-engineering-blueprint.md` |
| 4 | 2026-10-21 — my recommendation on scope refinement (drop `AGENTS.md` slim-down, `agent-permissions.md`, `dependency-policy.md`; defer `evals/`) | **"go with recommendation"** | §3 records the slim-down as divergent-by-design; both security files rejected as duplicate-risk; `evals/` deferred to §11 |
| 5 | 2026-10-21 — approve the design (full 4-gap scope, milestone option A)? | **"approved"** | §14 approval record; `Status` → `APPROVED`; `G2` row added to `MILESTONES.md` §Global cross-cutting |
| 6 | 2026-10-21 — bound the `docs-links:skip` escape hatch? (A keep as-is · B one-file limit · C drop it) | **B — restrict the region to `docs/index.md`** ("go with recommended, should secure for future") | §9 + script header updated: only `docs/index.md` may declare a region; any other file fails `UNEXPECTED SKIP REGION` and its labels are still resolved |

---

## 14. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-21 | user | **APPROVED** — scope as presented, incl. milestone option A (`G2`) | chat: `approved` |

> Status flipped to `APPROVED` on this record. Per the repo rule the user owns the status flip;
> the approval above is the user's decision, recorded here as the durable artifact.
