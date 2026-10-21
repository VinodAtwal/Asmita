# Documentation index

> **Which document is authoritative for what.** This page adds two things that had no home —
> *"which document owns which kind of knowledge"* and *"the reference-structure reconciliation"* —
> and otherwise **links** to the authorities that already exist. It is **not** a second copy of the
> code-layout map (that is `docs/STRUCTURE.md` §3) nor of the need→file lookup (that is
> `AGENTS.md`'s *Where things are* — the tables below are the ownership view, not a re-issue of
> that lookup).
>
> **Start at [`ARCHITECTURE.md`](../ARCHITECTURE.md)** for the system shape, and `AGENTS.md` for
> the agent workflow.

## One authority per kind of knowledge

Each kind of knowledge has exactly **one** authoritative home. Everything else points at it.

| Kind of knowledge | Single authority | Notes |
| --- | --- | --- |
| **Where code / schemas / migrations / contracts go** | `docs/STRUCTURE.md` §1, §3 | This index links to it; it is not repeated here |
| **Hard rules the whole repo obeys** | `docs/STRUCTURE.md` §2 | Golden rules 1–10 |
| **Dependency policy** (every dep justified) | `docs/STRUCTURE.md` §5 + each `go.mod` | Small-libs policy |
| **Conventions & env inventory** | `docs/STRUCTURE.md` §6 | |
| **What is being built, order, status, proof gates** | `MILESTONES.md` | Tasks, parts, `[x]` status |
| **Architecture decisions (one page each)** | `docs/decisions/NNN-<slug>.md` | ADRs 001–004 today |
| **Design proposals, acceptance criteria, verify records** | `docs/designs/<part>/NNN-<slug>.md` | Approved before code; §8 decisions, §10 verify |
| **Design lifecycle & template** | `docs/designs/README.md`, `docs/designs/TEMPLATE.md` | How designs are written and approved |
| **Module dossiers (agent-facing)** | `modules/<name>/README.md` | Template: `docs/templates/module-readme.md` |
| **System shape (entry point)** | `ARCHITECTURE.md` | Pointer layer over `007` |
| **Edge API contracts** | `docs/openapi/<module>.yaml` | *Declared* in `STRUCTURE.md` §3 — first file lands at M5.2 |
| **Event contracts** | `libs/evbus` (+ module `README.md` per subject) | Envelope + subjects |
| **Research background (dated)** | `docs/research/` | Read-only source material |
| **Agent workflow, read-first order, guard rails** | `AGENTS.md` | Root files an agent must read, in order |
| **Agent permissions** | `.opencode/agents/*.md` frontmatter | **Enforced** scopes (`edit: deny`, bash allow-lists) — stronger than prose |
| **Commands (build, test, dev, demo)** | `AGENTS.md` + `Makefile` | `make check` is the entry point |
| **User-facing HTML views** | `docs/views/<slug>-<YYYY-MM-DD>.html` | Markdown stays the source of truth |
| **Design-doc HTML companions** | same dir, same base name (`NNN-x.md` → `NNN-x.html`) | Ad-hoc, per design |

## Documentation map

| Directory | Contents |
| --- | --- |
| `docs/STRUCTURE.md` | Layout, hard rules, dependency inventory, conventions, checklists |
| `docs/architecture/` | Entry-point set: system overview, component model, dependency rules, data flows, security architecture |
| `docs/designs/` | Approved designs (`00-global/` + one folder per part) |
| `docs/decisions/` | One-page ADRs |
| `docs/research/` | Dated research reports (read-only) |
| `docs/references/` | Reference material, incl. the AI-native engineering blueprint |
| `docs/templates/` | Templates (module README) |
| `docs/views/` | Committed HTML views of Markdown sources |
| `docs/operations/` | Runbooks, drills — *declared* in `STRUCTURE.md` §1, lands at M6 |
| `security/` | Threat model |

## How to find a decision, a design, a contract, a command

| I want… | Go to |
| --- | --- |
| a command (`make …`) | `AGENTS.md` → *Commands*, or the `Makefile` |
| the rule about X | `docs/STRUCTURE.md` §2 |
| a design decision (ADR) | `docs/decisions/` |
| the design for a task | `docs/designs/<part>/NNN-<slug>.md` |
| an edge API contract | `docs/openapi/<module>.yaml` (M5.2) |
| an event contract | `libs/evbus` + the owning module's `README.md` |
| a module's role/contract/events | `modules/<name>/README.md` |
| what to work on next | `MILESTONES.md` |

## Reference-structure reconciliation

This repository's layout is **reconciled** against the AI-native engineering blueprint's reference
structure (`docs/references/ai-native-software-engineering-blueprint.md` §4.1), not bent to match
it. Element-by-element verdict: **present · gap → created · mapped · deferred · rejected**.

<!-- docs-links:skip -->

> The table below names reference-structure elements that are deliberately **not** created in
> this repo (deferred / rejected / mapped verdicts). They are labels, not live pointers, so the
> link check does not resolve them.

| §4.1 element | Verdict | Authority / reason |
| --- | --- | --- |
| `AGENTS.md` | present (divergent-by-design: embeds the rules digest) | `AGENTS.md` — deliberately not slimmed (`opencode.json` injects it) |
| `README.md` | present | `README.md` |
| `ARCHITECTURE.md` | **gap → created** | `ARCHITECTURE.md` |
| `CONTRIBUTING.md` | deferred | `AGENTS.md` working agreement; revisit at a second contributor |
| `SECURITY.md` | deferred | `security/threat-model.md`; reconsider with M6.4 |
| `CODEOWNERS`, `.editorconfig` | deferred | single maintainer |
| `.env.example` | deferred | env inventory is `STRUCTURE.md` §6 |
| `docs/index.md` | **gap → created** | this file |
| `docs/product/` (vision, glossary, NFRs) | mapped | `README.md` (vision) · `docs/decisions/` · NFRs in `007` §5 + `MILESTONES.md` proof gates |
| `docs/architecture/` | **gap → created** | `docs/architecture/` (5 files) |
| `docs/decisions/` | present | `docs/decisions/NNN-*.md` (ADRs 001–004) |
| `docs/designs/README.md`, `docs/designs/TEMPLATE.md` | present | design lifecycle + template |
| `docs/templates/module-readme.md` | present | module dossier template |
| `docs/contracts/{api,events,schemas}` | mapped (*declared, not yet created*) | `docs/openapi/<module>.yaml` is declared in `STRUCTURE.md` §3; the directory does not exist until M5.2 |
| `docs/development/` | mapped | `AGENTS.md` (commands) · `STRUCTURE.md` §6 (conventions, env) |
| `docs/operations/` | *declared, not yet created* | `STRUCTURE.md` §1 declares it; lands at M6 |
| `docs/plans/` | rejected (duplicate-risk) | `MILESTONES.md` + design docs §10 |
| `specs/` | rejected (duplicate-risk) | `docs/designs/<part>/NNN-*.md` |
| `src/` | divergent-by-design | `cmd/`, `modules/`, `libs/`, `plugins/` + `go.work` |
| `test/` | divergent-by-design | in-module `*_integration_test.go` + `testdata/` |
| `evals/` | deferred | no consumer/proof gate; its own later task |
| `scripts/` | present | `check-boundaries.sh`, `demo.sh`, `oidc-conformance.sh`, `check-docs-links.sh` |
| `config/` | divergent-by-design | env-only config (`STRUCTURE.md` §2 rule 7) |
| `security/threat-model.md` | **gap → created** | `security/threat-model.md` |
| `security/dependency-policy.md` | mapped | `STRUCTURE.md` §5 **is** the policy |
| `security/agent-permissions.md` | rejected (duplicate-risk) | `.opencode/agents/*.md` frontmatter is enforced |
| `infra/` | mapped (different name) | `deployments/compose/` |
| `.github/` | partial | `workflows/ci.yml` present; templates deferred |
| `build-and-package-files/` | mapped | `go.mod` per module + `go.work` |

<!-- docs-links:on -->

Full reasoning, alternatives and the grill record:
`docs/designs/00-global/027-ai-native-repo-surface.md`.

