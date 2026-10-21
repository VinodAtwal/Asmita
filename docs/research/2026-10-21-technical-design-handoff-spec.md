---
topic: "Design handoff spec — consolidation, single-source-of-truth, traceability, and gate-doc governance"
type: "technical"
goals: "Evidence for the UX.6 handoff-spec design doc: what a handoff spec is and contains vs. what belongs elsewhere; failure modes of consolidation docs that restate owned decisions; structure for an index/umbrella doc (link vs restate; normative vs informative); engineer-facing traceable implementation checklists; server-rendered multi-tenant SaaS token/component handoff + WCAG 2.2 AA acceptance criteria; governance of an 'approved design gate' doc."
date: "2026-10-21"
methodology: "Parallel web research via sub-agents. Citations inline per references/citations.md. Confidence levels: High / Medium / Low. Source tiers: Primary / Established / Low. Dual output: flat report + per-axis notes in research/2026-10-21-technical-design-handoff-spec/."
---

# Research Report — Design handoff spec (consolidation doc for the Asmita UX track)

> **Type:** technical | **Date:** 2026-10-21 | **Constraints:** evidence must be usable for an internal
> docs discipline (docs-as-code, Markdown-in-git, one-authority-per-kind rule), not a Figma-based
> commercial design-ops process. Focused, not exhaustive — one report, max 4 open questions.
>
> **Goals:**
> - What does "design handoff / handoff spec" mean to practitioners, and what does a good one contain vs. what belongs elsewhere?
> - What is the documented failure mode of a consolidation doc that restates owned decisions (competing source of truth)?
> - What structure works for an index/umbrella doc over authoritative sub-docs (link vs restate; normative vs informative)?
> - How to build an engineer-facing implementation checklist that is traceable and does not rot.
> - Handoff of token/component contracts in server-rendered per-tenant-themed SaaS, incl. WCAG 2.2 AA acceptance criteria.
> - How teams keep an "approved design gate" doc from over-riding the detailed docs, and how they version it.

**Assumptions (inferred from the brief, stated per skill autonomy rule):** type = technical; the
consumer is a build engineer reading Markdown in git; the repo's governing constraint is
`docs/index.md` — "one authority per kind of knowledge"; scope is the Asmita UX track
(`docs/designs/UX-design/`, ~24 docs across `019`, `020`/`020a`–`020c`, `021`/`021a`–`021c`,
`022`/`022a`–`022c`, `024`/`024a`–`024g`, `025`/`025a`–`025b`), not commercial design-tool workflows.

**Methodology note:** six research axes, each searched and source-fetched directly. Where a source is
a design-tool vendor with a commercial interest in "handoff" (Figma, Miro, MockFlow, Storyflow,
Magic Patterns), that bias is flagged. Primary sources prioritised: W3C (WCAG 2.2, RFC 2119), ISO/IEC
Directives Part 2, Diátaxis, GOV.UK Design System, Atlassian Design System, Google style guide,
Wikipedia's Summary-style guideline, Nygard/Fowler ADR guidance.

---

## Why We're Researching This

### Problem Statement

The Asmita UX track is an approved design-first track of ~24 Markdown docs, each independently
approved and each the source of truth for its own concern. The final task, **UX.6**, must produce a
single consolidated doc, `docs/designs/UX-design/spec.md`, that a build engineer walks as the
"design done" gate for two downstream build tasks (registration/login/account flows; admin console).
The repo's own rule is "no duplicate authorities — one source of truth per kind of knowledge"
(`docs/index.md`). The unresolved design question is therefore: *how do you build one consolidated
handoff doc over two dozen already-authoritative docs without (a) restating them into a competing
source of truth, (b) producing a document that rots the moment any owner doc changes, or (c) letting
the gate doc be read as a spec that overrides the detailed docs it summarises?*

### Value

Answering this turns UX.6 from a prose summary into a **governed index + traceable acceptance
checklist**. It protects the whole UX track's single-authority discipline, gives M2.5 and M5.1 an
unambiguous "design done" test they can cite per page, and bakes WCAG 2.2 AA acceptance criteria into
the gate so they are checked at handoff rather than retrofitted. It feeds the MILESTONES.md **UX.6**
row (*Depends:* UX.2, UX.3, UX.4, UX.5 · *Done when:* `docs/designs/UX-design/spec.md` approved by
user; build tasks in 2.5/5.1 blocked until then).

### Criticality & Priority

Moderate-to-high blast radius. A weak UX.6 doc that restates decisions creates a second authority the
repo explicitly forbids and, per the documented drift failure mode (below), will silently diverge from
the owner docs — the exact failure the "one authority" rule exists to prevent. Getting it right is
UX.6's whole *Done when*, and it gates two build tasks; getting it wrong is cheap to detect but
expensive to unwind once M2.5/M5.1 have coded against a drifted summary. Priority is last-in-track
(UX.6 depends on all four wireframe families) but it is on the critical path to Part 3 and Part 6.

---

## Findings by Question

### Q1 — What "design handoff / handoff spec" means, and what belongs in it

Practitioner and design-system sources converge on a definition that is *not* "a file of redlines"
but "the intent + constraints + the parts a static frame cannot show." Miro draws the cleanest
distinction: "A prototype demonstrates how the product should look and feel. A handoff includes the
specifications and logic required to build it. Prototypes show intent. Handoff documentation explains
how to implement that intent." ([Miro](https://miro.com/software-development/developer-designer-handoff) (accessed 2026-10-21, confidence: Medium, tier: Established — vendor with a collaboration-tool interest, flagged)).

The recurring anatomy across sources is three layers. Storyflow names them explicitly: "Layer one is
the *what*: screens, specs, assets, and tokens… Layer two is the *rules*: every state, transition,
breakpoint, and edge case that a static frame cannot show, including empty, loading, error,
long-content, and permission variants. Layer three is the *why*: the intent behind each decision, and
which parts are non-negotiable versus which are preferences" ([Storyflow](https://storyflow.so/blog/design-handoff-checklist) (accessed 2026-10-21, confidence: Medium, tier: Low — vendor blog, flagged)). Miro independently lists the same three: design specs ("link to the design system and tokens where possible"), interaction/behavior (hover, focus, active, disabled; click, transitions, keyboard nav), and flows/logic ([Miro](https://miro.com/software-development/developer-designer-handoff) (accessed 2026-10-21, confidence: Medium, tier: Established)).

Two findings matter most for Asmita's "one authority" constraint. First, sources are explicit that the
handoff **links to** the design system rather than reproducing it: "Link to the design system and
tokens where possible so implementation is kept consistent" ([Miro](https://miro.com/software-development/developer-designer-handoff) (accessed 2026-10-21, confidence: Medium, tier: Established)); Figma's own best-practice guide describes a designer whose "deep dive" doc "isn't a traditional handoff spec, as you won't find any redlines or callouts, because developers on her team are able to view all of the implementation details directly from Figma… Rather, it's a deep-dive into the relevant iterations, problem definitions" ([Figma](https://www.figma.com/best-practices/guide-to-developer-handoff) (accessed 2026-10-21, confidence: Medium, tier: Established — vendor with a tool interest, flagged)). Second, the canonical handoff content is **states and edge cases**, which is precisely what Asmita's owner docs already contain per family (the `025b` error/empty/loading states doc, the `024` state-triad and confirmation ladder).

What sources say belongs *elsewhere*: component usage rules, tokens, and accessibility specs belong in
the **design system documentation**, not in a feature handoff. One design-system documentation guide
lists the system-level reference as covering "usage rules, code examples, accessibility specs, content
guidelines, contribution models, and versioning history," distinct from feature-level specs
([Magic Patterns](https://www.magicpatterns.com/blog/design-system-documentation) (accessed 2026-10-21, confidence: Low, tier: Low — vendor blog, flagged)). Similarly, Figr separates project-level docs (README, design-system docs, architecture notes, API docs) from feature-level docs (design specs per screen, flows, edge-case docs, implementation notes), and component-level docs (usage examples, props/variants, do's/don'ts, accessibility notes) ([Figr](https://figr.design/blog/developer-handoff-playbook-tools-templates-and-best-practices-for-cross-functional-teams) (accessed 2026-10-21, confidence: Low, tier: Low — vendor blog, flagged)).

**Implication (inference, labelled):** For Asmita this maps cleanly — the *token/component/shell
contract already lives in `020a`/`020b`/`020c` and must not be restated in `spec.md`*; the per-page
wireframes and their states live in `021*`/`022*`/`024*`/`025*`; `spec.md` should carry only the
handoff-specific layer the owner docs do not: the reading order, the normative acceptance test per
page/flow, and the pointers.

> Conflicts noted: vendor sources (Figma, Miro, Storyflow, Magic Patterns, Figr, MockFlow) agree on
> anatomy, so anatomy is High confidence in aggregate, but each is commercially motivated toward a
> tool-mediated handoff; treat the *component* of their advice that pushes a specific tool as
> Low-confidence. No primary (non-vendor) design-system doc defines "handoff" as a first-class
> deliverable — Governance/contribution pages (GOV.UK, below) treat the *system* as continuously
> owned, which conflicts with the "one-shot handoff artifact" framing.
> Gaps: no standards body (W3C/ISO) defines "design handoff"; it is a practitioner term.

### Q2 — The documented failure mode of a consolidation doc that restates owned decisions

The single-source-of-truth literature is unusually consistent, and its core mechanism is exactly the
risk UX.6 faces: **a copy is not a reference, and copies drift.** Paligo states the contrast
directly: copy-paste reuse means "when source changes — copies NOT updated — manual hunt" and "over
time — copies drift apart," whereas true SSOT means "all references update automatically" and
"consistency enforced by design" ([Paligo](https://paligo.net/blog/content-reuse/what-is-single-source-of-truth-ssot) (accessed 2026-10-21, confidence: Medium, tier: Low — vendor blog, but the mechanism is corroborated, flagged)). Heretto's formulation is the actionable one: "to reuse means to link or reference, not copy and paste. To copy and paste is to undo all the progress" ([Heretto](https://www.heretto.com/blog/single-source-of-truth) (accessed 2026-10-21, confidence: Medium, tier: Low — vendor blog, flagged)). Calenco independently: "each piece of content is written once, stored in one place, and then reused by reference in every document that needs it… It eliminates copies, which eliminates divergence and repeated manual updates" ([Calenco](https://www.calenco.com/en/news/what-is-a-single-source-of-truth-in-technical-documentation) (accessed 2026-10-21, confidence: Medium, tier: Low — vendor blog, flagged)).

Wikipedia's Summary-style guideline is the strongest *primary-style* treatment of the exact case — a
summary of an already-authoritative article. It names the failure mode "synchronization" and gives it
its own section: "Sometimes editors will add details to a parent article without adding those facts to
the more detailed child article… If the child article changes considerably without updating the parent
article, the summary of the child article in the parent article will need to be rewritten to do it
justice" ([Wikipedia:Summary style](https://en.wikipedia.org/wiki/Wikipedia:Summary_style) (accessed 2026-10-21, confidence: High, tier: Established — Wikipedia guideline page; used as a primary-style governance document, not as a factual source)). Its prescribed fix is structural, not diligence: summary sections carry a `{{Main}}` hatnote to the child article, and "to keep articles synchronized, editors should first add any new material to the appropriate places in the child article, and, if appropriate, summarize the material in the parent" ([Wikipedia:Summary style](https://en.wikipedia.org/wiki/Wikipedia:Summary_style) (accessed 2026-10-21, confidence: High, tier: Established)). Wikipedia also offers a transclusion pattern (`{{Excerpt}}`) "to ensure that the content in the lead of a child article is perpetually synchronized with a summary-style section in its parent article" — i.e. the automatic-propagation alternative to manual summarisation.

Software-documentation practice adds the "documents lie" evidence. Documentation drift is defined as
"the gradual divergence between written documentation and the actual state of a product or codebase,
occurring when docs are not updated alongside development changes" ([Docsie](https://www.docsie.io/blog/glossary/documentation-drift) (accessed 2026-10-21, confidence: Medium, tier: Low — vendor glossary, flagged)). Mintlify attributes drift to asymmetry — "code changes have a required path to production, whereas doc updates often require a separate manual step. When only one of those steps is enforced, stale docs are included in the release" ([Mintlify](https://www.mintlify.com/library/how-to-stop-documentation-drift) (accessed 2026-10-21, confidence: Low, tier: Low — vendor blog, flagged)). Stack Overflow's developer survey coverage reports the same as a widely-felt pain: "Engineering docs get out-of-date pretty easily and it's hard to stay in sync with the code" ([Stack Overflow blog](https://stackoverflow.blog/2024/12/19/developers-hate-documentation-ai-generated-toil-work) (accessed 2026-10-21, confidence: Medium, tier: Established)).

The docs-as-code community frames the fix as Git-as-authority. Write the Docs defines the approach as
writing docs with the same tools as code — version control, code review, automated tests ([Write the Docs](https://www.writethedocs.org/guide/docs-as-code) (accessed 2026-10-21, confidence: High, tier: Established)); Kong adds "Git… as the single source of truth for your documentation" ([Kong](https://konghq.com/blog/learning-center/what-is-docs-as-code) (accessed 2026-10-21, confidence: Medium, tier: Established)). Google's style guide operationalises the anti-duplication rule at page level: "Generally, within a given page, don't provide duplicate links to the same destination… When you link, link to the most relevant page on a site. Link to the most relevant heading on a page. Avoid providing multiple links that do the same job" ([Google developer documentation style guide](https://developers.google.com/style/cross-references) (accessed 2026-10-21, confidence: High, tier: Primary)).

Diátaxis closes the loop by explaining *why* restating is harmful even when accurate: mixing content
types makes a document "confused, confusing documentation" — "reference material that breaks off from
describing the machinery in order to show how to do something… are typical examples of confused,
confusing documentation" ([Diátaxis](https://diataxis.fr) (accessed 2026-10-21, confidence: High, tier: Primary)). A summary that drifts from description into instruction/re-decision is exactly that mix.

**Implication (inference, labelled):** the documented failure mode is not "the summary is wrong
today" but "the summary becomes a second authority that diverges the moment any owner doc moves," and
the literature's remedies are all structural — link, don't copy; summarise only what the child does not
own; prefer transclusion/generation over manual sync where the tool allows.

> Conflicts noted: none substantive — vendor SSOT sources and the Wikipedia/GitHub/Google primary
> sources agree on mechanism. The only nuance is *degree*: structured-authoring sources (DITA/CCMS)
> assume automatic propagation (single-sourcing); lightweight docs-as-code has no such engine and must
> rely on convention + CI checks. Asmita is in the latter camp.
> Gaps: no rigorous empirical study found quantifying drift caused specifically by a consolidation doc;
> the evidence is mechanism-level and widely-agreed rather than measured.

### Q3 — Recommended structure for an index/umbrella doc that consolidates without copying

Four established patterns apply, and they do not conflict — they layer.

**(a) Parent/child summary with a "Main article" pointer.** Wikipedia's Summary style is the worked
pattern: the parent keeps "general summary information like a lead, and child articles… expand in more
detail on subtopics summarized in the parent"; each summary section opens with a `{{Main|Child}}`
hatnote; the parent "should contain a section with a summary of the subtopic's article as well as a
link to it, or an excerpt of it" ([Wikipedia:Summary style](https://en.wikipedia.org/wiki/Wikipedia:Summary_style) (accessed 2026-10-21, confidence: High, tier: Established)). Crucially, Wikipedia treats the lead as the model for the summary: "Since the lead of any article should be the best summary of the article, it can be convenient to use the child article's lead as the content in the summary section, with a {{main}} hatnote pointing to the child article." This gives a concrete rule: **a summary sentence should be at the level of detail already justified in the child's own lead — nothing deeper.**

**(b) Respect the structure of the machinery.** Diátaxis's reference principle: "the structure of the
documentation should mirror the structure of the product, so that the user can work their way through
them at the same time," and reference should "link to how-to guides, explanation and introductory
tutorials" rather than absorb them ([Diátaxis — Reference](https://diataxis.fr/reference/) (accessed 2026-10-21, confidence: High, tier: Primary)). An Asmita index should mirror the track's own structure: overview → tokens/components/shells → per-family page sets → states, each row pointing at its owner doc.

**(c) Denote normative vs informative explicitly.** ISO/IEC Directives Part 2 (the drafting rules for
standards) is the primary precedent. It defines the two classes precisely: "Normative annexes provide
additional normative text to the main body of the document… Informative annexes provide additional
information intended to assist the understanding or use of the document," and — the operative rule —
"An annex's normative status (as opposed to informative) shall be made clear by the way in which it is
referred to in the text, by an indication in the table of contents and under the heading of the
annex" ([ISO/IEC Directives Part 2](https://www.iso.org/sites/directives/current/part2/index.xhtml) (accessed 2026-10-21, confidence: High, tier: Primary)). ISO's house style adds the sharp test: "to be labelled 'normative' an annex needs to be clearly referenced as part of a requirement (see ISO/IEC Directives, Part 2, 2021, 20.2). If an annex is only mentioned in parentheses… it is labelled 'informative'" — and "it is the 'shall' that makes the annex normative" ([ISO House Style](https://www.iso.org/ISO-house-style.html) (accessed 2026-10-21, confidence: High, tier: Primary)). W3C uses the identical convention in WCAG 2.2: the Introduction is marked "*This section is non-normative*," the Understanding docs are headed "Informative explanations, not required to meet WCAG," and the success criteria plus §5.1 "Interpreting Normative Requirements" are normative ([W3C WCAG 2.2](https://www.w3.org/TR/WCAG22/) (accessed 2026-10-21, confidence: High, tier: Primary); [W3C Understanding Conformance](https://www.w3.org/WAI/WCAG22/Understanding/conformance) (accessed 2026-10-21, confidence: High, tier: Primary)).

For requirement *language*, RFC 2119 (updated by RFC 8174) is the canonical keyword convention:
"MUST," "SHALL," "REQUIRED" = absolute requirement; "SHOULD," "RECOMMENDED" = valid reasons to ignore
exist but implications must be weighed; "MAY," "OPTIONAL" = truly optional — with the standing caveat
that "Imperatives of the type defined in this memo must be used with care and sparingly… they MUST only
be used where it is actually required for interoperation or to limit behavior which has potential for
causing harm" ([RFC 2119](https://www.rfc-editor.org/rfc/rfc2119.html) (accessed 2026-10-21, confidence: High, tier: Primary)). The bare RFC convention requires a sentence near the top declaring the key words are to be interpreted per RFC 2119.

**(d) Index/hub = links + authority statement, not a re-issue.** The Asmita repo already implements
this exact pattern in `docs/index.md` ("Each kind of knowledge has exactly one authoritative home.
Everything else points at it"), and the blueprint reconciliation there even *rejects* proposed `specs/`
and `docs/plans/` directories as "duplicate-risk." This is the strongest structural precedent
available: `spec.md` should be built on the same ownership-table shape as `docs/index.md`.

**Implication (inference, labelled):** the recommended `spec.md` structure is (1) a why-preamble per
repo rule; (2) a "normative" section stating the acceptance gates in RFC-2119 keywords, scoped to what
the owner docs own; (3) an index table mirroring the track's structure, one row per page/flow, each
cell a link to the owning doc + section + a *one-line* summary at the child's-lead level of detail;
(4) explicitly-labelled *informative* reading-order/navigation guidance; (5) a WCAG 2.2 AA acceptance
checklist keyed to success criteria. The docs themselves carry "(normative)"/"(informative)" markers
the way ISO/W3C do.

> Conflicts noted: a "hub page" pattern from commercial docs tools tends to be a rich landing page with
> duplicated highlights; that conflicts with the ISO/Wikipedia discipline of keeping the parent at
> summary level and the child authoritative. Prefer the ISO/Wikipedia discipline.
> Gaps: no single standard defines "umbrella doc" for internal engineering docs; the four patterns
> above are assembled from standards-drafting + encyclopedia + documentation-framework precedent.

### Q4 — Engineer-facing traceable implementation checklists, and keeping them fresh

**Traceability is the formal answer to "requirement → owning doc+section → test."** The primary
standard is **ISO/IEC/IEEE 29148** (Systems and software engineering — Life cycle processes —
Requirements engineering), which "describes how to capture requirements using different requirements
specifications" and formalises traceability ([ReqView](https://www.reqview.com/blog/requirements-traceability-matrix) (accessed 2026-10-21, confidence: Medium, tier: Established)). The matrix practice is called the **Requirements Traceability Matrix (RTM)**: "a table form illustrating logical links between functional requirements and systems artifacts," mapping each requirement to "design elements, code modules, test cases, and verification activities" ([SodiusWillert](https://www.sodiuswillert.com/en/blog/implementing-requirements-traceability-in-systems-software-engineering) (accessed 2026-10-21, confidence: Medium, tier: Established); [Altium](https://resources.altium.com/p/requirements-traceability-matrix) (accessed 2026-10-21, confidence: Medium, tier: Established)).

Two independent sources stress **bidirectionality** and that it is what makes gaps visible. Jama:
"requirements run down the center column with upstream items on the left and downstream verification
items on the right, making coverage gaps visible in both directions at a glance," and lists ISO/IEC/IEEE
29148 and CMMI Level 2 as formalising the expectation ([Jama](https://www.jamasoftware.com/requirements-management-guide/requirements-traceability/bidirectional-traceability) (accessed 2026-10-21, confidence: Medium, tier: Established)). NASA's software engineering handbook (NPR 7150.2) is the most explicit mandated case — for Class A/B/C software "the project manager must record and maintain bidirectional traceability across six relationships: higher-level requirements to software requirements, requirements to system hazards, requirements to design components, design components to code, requirements to software verifications, and requirements to non-conformances" ([SIXE](https://sixe.eu/news/requirements-traceability-matrix) (accessed 2026-10-21, confidence: Medium, tier: Established)).

The failure mode of a *manual* matrix is itself documented and important: "traceability matrices are
typically elaborated using a spreadsheet or a word processor," so "the requirements remain unconnected
and independent of the artifacts… traceable links have to be manually established," which is why
practitioners "strongly recommend selecting a solution that automates bidirectional traceability… to
considerably reduce the risk of human error, and the time spent manually creating or maintaining these
traceable links" ([SodiusWillert](https://www.sodiuswillert.com/en/blog/implementing-requirements-traceability-in-systems-software-engineering) (accessed 2026-10-21, confidence: Medium, tier: Established)). This is the same copy-vs-reference problem from Q2, one level up: a hand-maintained RTM is a copy that drifts.

**Keeping the checklist from going stale.** The strongest concrete answer in the sources is the same
as Q2/Q3: make the derived artifact a *view*, and let the authority live elsewhere. Write the Docs'
docs-as-code list includes "automated tests" as a first-class practice ([Write the Docs](https://www.writethedocs.org/guide/docs-as-code) (accessed 2026-10-21, confidence: High, tier: Established)), and Wikipedia's `{{Excerpt}}` transclusion is the explicit "perpetually synchronized" pattern ([Wikipedia:Summary style](https://en.wikipedia.org/wiki/Wikipedia:Summary_style) (accessed 2026-10-21, confidence: High, tier: Established)). In Asmita specifically, the repo already has `scripts/check-docs-links.sh` wired into `make check` (the `docs-links` target) — a CI link-checker that would catch a `spec.md` link to a renamed/moved owner doc. That is the available "automated test" for the index.

The design-QA literature adds the QA-checklist shape: verify "Colors match design tokens / Typography
matches specified styles / Spacing and sizing match specs," check "different text sizes (OS
accessibility settings)," and run a defined process — "self-review by developer against checklist →
designer visual QA pass → file bugs with screenshots comparing design vs implementation" ([Design QA Checklist](https://www.skillsdirectory.com/skills/nvlabs-design-qa-checklist) (accessed 2026-10-21, confidence: Low, tier: Low — community skill listing, flagged)). Akilima cleanly separates the two artifacts Asmita is conflating: "Build a QA checklist for verifying that a build matches the design. Use at implementation review. For the spec engineers build from, use `handoff-spec`" ([Akilima](https://www.akilima.io/skills/owl-listener/designer-skills/design-qa-checklist) (accessed 2026-10-21, confidence: Low, tier: Low — vendor skill listing, flagged)) — i.e. spec (build from) and QA checklist (verify against) are *two* deliverables; Asmita's `spec.md` can play both roles but should mark them distinctly.

**Implication (inference, labelled):** an Asmita implementation checklist should be a three-column RTM
— `requirement/acceptance item` → `owning doc §` → `test/verification command or assertion` — scoped so
each row *points* at an owner doc rather than restating it, and gated by `make docs-links` so a moved
anchor fails CI. The columns map directly to the repo's existing verification culture (`§10 verify
record`, `make check`, `make test-integration`).

> Conflicts noted: requirements-management vendors (Jama, PTC, SodiusWillert, ReqView, Stell) all push
> tool automation for the RTM; the lightweight/docs-as-code sources push convention + CI. For Asmita's
> small-libs, Markdown-in-git context the convention+CI approach is the fitting one; treat vendor
> automation advice as commercially motivated.
> Gaps: ISO/IEC/IEEE 29148 is paywalled; its traceability clauses are cited here via established
> secondary sources (Jama, ReqView, SIXE, Parasoft), not read directly. Treat specific clause numbers
> as unverified.

### Q5 — Server-rendered, per-tenant-themed SaaS: token/component contracts + WCAG 2.2 AA acceptance

**Token/component handoff.** The design-token literature treats tokens as *the contract*, not the
implementation. Atlassian's foundations page states the framing directly: "Design tokens are the single
source of truth to name and store decisions about the user interface" ([Atlassian Design](https://atlassian.design/foundations) (accessed 2026-10-21, confidence: High, tier: Established)). Feature-Sliced Design calls them "the missing contract that keeps your UI from drifting into inconsistency as teams, features, and themes multiply," to be treated "as a first-class architectural artifact — alongside modularity, public APIs, and dependency boundaries" ([Feature-Sliced Design](https://feature-sliced.design/blog/design-tokens-architecture) (accessed 2026-10-21, confidence: Low, tier: Low — community blog, mechanism corroborated elsewhere, flagged)).

For **multi-brand/multi-tenant theming specifically**, Brad Frost's three-tier token architecture is
the reference model: core tokens (shared) + brand-theme tokens (per brand), where "the design system
team publishes the themes, and design system consumers would pull in the core tokens (which are shared
across all themes) and the appropriate brand theme into their product" ([Brad Frost](https://bradfrost.com/blog/post/the-many-faces-of-themeable-design-systems) (accessed 2026-10-21, confidence: Medium, tier: Established)). The NY State Design System — a live multi-agency example of exactly Asmita's per-tenant case — documents a three-layer token architecture and the operative consumer rule: "Use theme tokens (`--nys-color-theme-`) when a color should change with the agency theme… Use non-theme semantic tokens (`--nys-color-text`, `--nys-color-success`) for colors that should stay consistent regardless of theme," with theming switched by a single `data-theme` attribute ([NYS Design System](https://designsystem.ny.gov/foundations/tokens) (accessed 2026-10-21, confidence: High, tier: Primary — a government design system)). This is the closest published analogue to Asmita's per-tenant branding (`024d`, `020a` branding seam, the 9 branding keys).

The interoperable *format* for the handoff is now standardised: the W3C Design Tokens Community Group
specification "defin[es] how Design Tokens ought to be formatted for cross-tool and cross-platform
interoperability," reached its "first stable version 2025.10," and is backed by reference
implementations in Style Dictionary, Tokens Studio, and Terrazzo ([Design Tokens Community Group](https://www.designtokens.org) (accessed 2026-10-21, confidence: High, tier: Primary — W3C Community Group)). Style Dictionary — the tool Frost names — has "first-class support for the DTCG format" as of v4 ([Style Dictionary](https://styledictionary.com/info/dtcg) (accessed 2026-10-21, confidence: Medium, tier: Established)). The DTCG Format spec's normative rules (e.g. "token and group names MUST NOT begin with the `$` character") are RFC-2119-style ([DTCG Format Module 2025.10](https://www.designtokens.org/tr/drafts/format) (accessed 2026-10-21, confidence: High, tier: Primary)). Note: Asmita's approved `020a` already defines its token contract and branding seam, so `spec.md` should *reference* DTCG only if the design already aligns — not introduce it.

**WCAG 2.2 AA acceptance criteria in a handoff.** WCAG 2.2 is a W3C Recommendation (published 12
December 2024 as the current Recommendation; the "new-in-2.2" overview page dates the original
Recommendation to 5 October 2023) whose "success criteria are written as testable statements that are
not technology-specific" — explicitly designed "to be used where requirements and conformance testing
are necessary such as in design specification, purchasing, regulation, and contractual agreements"
([W3C WCAG 2.2](https://www.w3.org/TR/WCAG22/) (accessed 2026-10-21, confidence: High, tier: Primary)). That sentence is the licence to put WCAG success criteria into a design-spec acceptance checklist.

The 2.2-AA-relevant new criteria a handoff checklist must name are: **2.4.11 Focus Not Obscured
(Minimum) (AA)**, **2.5.7 Dragging Movements (AA)**, **2.5.8 Target Size (Minimum) (AA)**, and
**3.3.8 Accessible Authentication (Minimum) (AA)** — this last one being directly on-point for an IAM
product, since it requires that "a cognitive function test (such as remembering a password or solving
a puzzle) is not required for any step in an authentication process unless that step provides" an
alternative, a mechanism, object recognition, or personal content ([W3C — What's New in WCAG 2.2](https://www.w3.org/WAI/standards-guidelines/wcag/new-in-22/) (accessed 2026-10-21, confidence: High, tier: Primary)). AA conformance requires *all* Level A + AA criteria, not just the new ones ([W3C Understanding Conformance](https://www.w3.org/WAI/WCAG22/Understanding/conformance) (accessed 2026-10-21, confidence: High, tier: Primary)). WCAG also distinguishes testability modes — automated testing plus human evaluation — and says conformance is "for full web page(s) only, and cannot be achieved if part of a web page is excluded," with "complete processes" requiring every page in a flow to conform ([W3C Understanding Conformance](https://www.w3.org/WAI/WCAG22/Understanding/conformance) (accessed 2026-10-21, confidence: High, tier: Primary)). For Asmita's registration flow (M2.5) this means the checklist must treat the *whole multi-step process* as the conformance unit.

GOV.UK's contribution criteria show how a real design system encodes accessibility as a *gate* rather
than advice: a component must be **"Usable — It has been tested in user research and shown to work
with a representative sample of users, including those with disabilities,"** must have been "tested and
shown to work with a range of browsers, assistive technologies and devices," and must be
**"Consistent — It reuses existing styles and components in the Design System where relevant"**
([GOV.UK Design System — Contribution criteria](https://design-system.service.gov.uk/community/contribution-criteria/) (accessed 2026-10-21, confidence: High, tier: Primary)). GOV.UK's component-lifecycle-statuses page models how a *gate* is expressed as a status ([GOV.UK — Component lifecycle statuses](https://design-system.service.gov.uk/community/component-lifecycle-statuses/) (accessed 2026-10-21, confidence: High, tier: Primary, page exists per site nav)).

**Implication (inference, labelled):** the handoff clause for Asmita is: token/component/shell
contracts are *already* owned by `020*` and must be referenced (with the per-tenant theme-token vs
semantic-token distinction called out), and the WCAG 2.2 AA acceptance checklist is the one genuinely
new, testable normative content `spec.md` legitimately adds — keyed by SC number, scoped to the
whole-process conformance unit, and marked normative.

> Conflicts noted: WCAG 2.2's Recommendation date differs between the TR page (12 Dec 2024, "This
> version") and the WAI overview (5 Oct 2023). Resolution: 5 Oct 2023 was the original WCAG 2.2
> Recommendation; the TR "latest version" is a later revised Recommendation. Cite WCAG 2.2 as a
> Recommendation without asserting a single date, or cite the specific TR version URL.
> Gaps: no source found that defines an accessibility *handoff checklist format* (only what to check);
> the checklist shape is assembled from WCAG conformance + GOV.UK criteria + design-QA practice.

### Q6 — Governing an "approved design gate" doc; keeping it from overriding the detailed docs

**The gate-vs-detail distinction has a clean precedent in ADR practice.** Fowler: an ADR "is a short
document that captures and explains a single decision relevant to a product or ecosystem… Once an ADR
is accepted, it should never be reopened or changed — instead it should be superseded. That way we have
a clear log of decisions and how long they governed the work" ([Martin Fowler — ArchitectureDecisionRecord](https://www.martinfowler.com/bliki/ArchitectureDecisionRecord.html) (accessed 2026-10-21, confidence: High, tier: Established)). Nygard's original formulation: ADRs are "numbered sequentially and monotonically. Numbers will not be reused," and "If a decision is reversed, we will keep the old one around, but mark it as superseded. (It's still relevant to know that it was the decision, but is no longer the decision.)" ([Cognitect — Documenting Architecture Decisions](https://www.cognitect.com/blog/2011/11/15/documenting-architecture-decisions) (accessed 2026-10-21, confidence: High, tier: Primary — Nygard's original essay)). The ADR community distils the rule to one word — **immutable** — and, importantly for a *design gate*, separates it from the *spec*: "A design document describes the structure of a built system… Design documents are kept up to date as the system evolves; ADRs are immutable once accepted and are superseded by new ADRs rather than edited. Both are useful, and they answer different questions" ([Catio](https://www.catio.tech/blog/architecture-decision-record) (accessed 2026-10-21, confidence: Medium, tier: Low — vendor blog, mechanism corroborated, flagged); [ASDLC.io — The ADR](https://asdlc.io/patterns/the-adr) (accessed 2026-10-21, confidence: Low, tier: Low, flagged)).

**Translating that to a gate doc.** The mechanism that stops a gate from *overriding* detail is the
same one from Q3: state the gate's **scope and precedence** explicitly — it is an index + acceptance
checklist that *points at* authorities, and where it and an owner doc disagree, the **owner doc wins**.
ISO/W3C accomplish exactly this by marking the gate's *explanatory* content "informative" and reserving
"normative" for the requirements, so no reader can mistake a summary for a ruling ([ISO/IEC Directives Part 2](https://www.iso.org/sites/directives/current/part2/index.xhtml) (accessed 2026-10-21, confidence: High, tier: Primary); [W3C WCAG 2.2](https://www.w3.org/TR/WCAG22/) (accessed 2026-10-21, confidence: High, tier: Primary)). The repo already models precedence-fixing language in `docs/index.md` ("This index links to it; it is not repeated here") and marks its own reconciliation table as non-authoritative.

**Versioning/tracking the gate.** The design-system-governance sources add the operational half: "it
has a clear owner" and versioning discipline — GOV.UK requires a linked resource to have "a clear
owner" and to document "which version… it supports" and be "no more than 3 months behind the latest
version" ([GOV.UK — Contribution criteria](https://design-system.service.gov.uk/community/contribution-criteria/) (accessed 2026-10-21, confidence: High, tier: Primary)). UXPin's governance guide standardises "a component lifecycle: propose → review → build → document → release → measure adoption → deprecate" and demands a logged exception path "with an expiry date or migration plan" ([UXPin](https://www.uxpin.com/studio/blog/design-system-governance) (accessed 2026-10-21, confidence: Low, tier: Low — vendor blog, flagged)); Atlassian's design-system launch post stresses that the system is "never complete" and that a source of truth must be "easy to update, contribute to, and build upon" ([Atlassian — Designing Atlassian](https://medium.com/designing-atlassian/our-new-home-for-atlassian-design-system-7ec766cf36cd) (accessed 2026-10-21, confidence: Medium, tier: Established)). The practical versioning pattern in Asmita's own repo is already established: design docs carry a `Status` field, a `§8` decisions log, and a `§10` verify record; a gate doc should carry **the owner-doc version/status it was built against** and a "reviewed-when" rule.

**Implication (inference, labelled):** `spec.md` should (1) open with an explicit precedence clause —
"this doc indexes and gates; the owner doc is authoritative for its concern"; (2) separate its own
*normative* additions (the acceptance checklist) from *informative* navigation; (3) pin the gate to the
approved status/date of each owner doc so drift is visible; (4) be superseded-not-edited if the track
re-opens; and (5) rely on `make docs-links` + a CI check to fail when an owner doc moves.

> Conflicts noted: ADR immutability (supersede, never edit) is stricter than a living index wants — an
> index must be *updated* as docs are added, or it rots. Resolution: apply immutability to *decisions*
> (the acceptance criteria, once approved) and treat *links/coverage* as a maintained view. No single
> source prescribes this split for a "gate doc"; it is an inference from ADR + index patterns.
> Gaps: no source found that directly discusses an "approved design gate doc" as a distinct artifact
> type; the guidance is assembled from ADR + design-system-governance + ISO/W3C normative conventions.

---

## Key Findings

1. **A handoff spec is intent + constraints + the parts a static frame cannot show — not a copy of the
   design.** Multiple vendor and design-system sources converge on a three-layer anatomy (*what / the
   rules* — states, edge cases, permissions — *and the why*), and all are explicit that the handoff
   **links to** the design system and tokens rather than reproducing them ([Miro](https://miro.com/software-development/developer-designer-handoff); [Storyflow](https://storyflow.so/blog/design-handoff-checklist); [Figma](https://www.figma.com/best-practices/guide-to-developer-handoff)). For Asmita, the handoff-specific layer the owner docs do *not* own is the reading order, the per-page acceptance test, and the accessibility gate. (confidence: High for anatomy; Medium for "what belongs elsewhere" — vendor-heavy.)

2. **The documented failure mode of a restating consolidation doc is silent divergence, and the remedy
   is structural, not diligence.** The SSOT literature is unanimous that a copy is not a reference and
   drifts when the source moves ([Paligo](https://paligo.net/blog/content-reuse/what-is-single-source-of-truth-ssot); [Heretto](https://www.heretto.com/blog/single-source-of-truth); [Calenco](https://www.calenco.com/en/news/what-is-a-single-source-of-truth-in-technical-documentation)), and Wikipedia's Summary-style guideline gives the exact case a named failure ("synchronization") plus a structural fix — child owns the detail, parent summarises at lead level with a `{{Main}}` pointer, and transclusion is offered as the auto-sync alternative ([Wikipedia:Summary style](https://en.wikipedia.org/wiki/Wikipedia:Summary_style)). (confidence: High.)

3. **An index/umbrella doc should link, mirror the structure of the subject, and mark normative vs
   informative — the ISO/W3C way.** ISO/IEC Directives Part 2 and WCAG 2.2 both make the normative/
   informative split explicit in headings and table of contents, and tie normativity to the word
   "shall"/the criterion number ([ISO/IEC Directives Part 2](https://www.iso.org/sites/directives/current/part2/index.xhtml); [W3C WCAG 2.2](https://www.w3.org/TR/WCAG22/)); Diátaxis says reference should describe-and-link, mirror the machinery, and not absorb instruction/explanation ([Diátaxis](https://diataxis.fr/reference/)); RFC 2119 supplies the requirement keywords, with the caveat that they be used sparingly ([RFC 2119](https://www.rfc-editor.org/rfc/rfc2119.html)). The repo's existing `docs/index.md` is the in-house implementation of this exact pattern. (confidence: High.)

4. **A traceable implementation checklist is a bidirectional RTM (requirement → owning doc § → test),
   and the only durable way to keep it fresh is to make it a view gated by CI.** ISO/IEC/IEEE 29148 /
   CMMI formalise the RTM and bidirectional traceability ([Jama](https://www.jamasoftware.com/requirements-management-guide/requirements-traceability/bidirectional-traceability); [ReqView](https://www.reqview.com/blog/requirements-traceability-matrix)), NASA NPR 7150.2 mandates six bidirectional links for safety-critical software ([SIXE](https://sixe.eu/news/requirements-traceability-matrix)), but manual matrices are documented to drift ([SodiusWillert](https://www.sodiuswillert.com/en/blog/implementing-requirements-traceability-in-systems-software-engineering)); docs-as-code's answer is version control + automated tests ([Write the Docs](https://www.writethedocs.org/guide/docs-as-code)) — which Asmita already has as `make docs-links`. (confidence: High for the pattern; Medium for the ISO clause specifics, cited via secondary sources.)

5. **For per-tenant server-rendered SaaS, tokens are the contract and WCAG 2.2 AA is the acceptance
   gate — and the AA criteria most at risk in an IAM product are named.** The NYS Design System is a
   live primary example of per-agency theming via a three-layer token architecture and a
   theme-vs-semantic token rule ([NYS Design System](https://designsystem.ny.gov/foundations/tokens)); the W3C DTCG spec gives the interoperable token format ([Design Tokens Community Group](https://www.designtokens.org)); WCAG 2.2 is explicitly written for "design specification… and contractual agreements" and its new AA criteria include *Accessible Authentication (Minimum)*, *Target Size (Minimum)*, *Dragging Movements*, and *Focus Not Obscured* ([W3C — What's New in WCAG 2.2](https://www.w3.org/WAI/standards-guidelines/wcag/new-in-22/)). (confidence: High.)

6. **A gate doc is kept subordinate to its detail docs by an explicit precedence clause, a normative/
   informative split, and supersede-not-edit versioning — exactly as ADRs and standards do it.** ADRs
   are immutable and superseded, never edited ([Fowler](https://www.martinfowler.com/bliki/ArchitectureDecisionRecord.html); [Nygard](https://www.cognitect.com/blog/2011/11/15/documenting-architecture-decisions)), design-system governance requires a clear owner and version discipline ([GOV.UK](https://design-system.service.gov.uk/community/contribution-criteria/); [UXPin](https://www.uxpin.com/studio/blog/design-system-governance)), and ISO/W3C mark summary content informative so it cannot read as a ruling. (confidence: High for the mechanisms; Low for "gate doc as a named artifact" — assembled, not directly sourced.)

---

## Strategic Recommendations

1. **Build `spec.md` as an index + gate, not a summary.** Use the `docs/index.md` "one authority per
   kind of knowledge" shape: an ownership table where every row *links* to its owner doc + section and
   carries at most a one-line summary at the child's-lead level of detail. Restating tokens, components,
   shells, or per-page wireframe content would create the second authority the repo forbids. Evidence:
   [Wikipedia:Summary style](https://en.wikipedia.org/wiki/Wikipedia:Summary_style), [Diátaxis](https://diataxis.fr/reference/), internal `docs/index.md`.

2. **Mark normative vs informative explicitly, and state precedence in the first section.** Label the
   acceptance checklist "(normative)" and the navigation/reading-order content "(informative)"; open
   with "this doc indexes and gates; the owner doc is authoritative for its concern." Use RFC-2119
   keywords sparingly, only where conformance actually needs tightening. Evidence: [ISO/IEC Directives Part 2](https://www.iso.org/sites/directives/current/part2/index.xhtml), [W3C WCAG 2.2](https://www.w3.org/TR/WCAG22/), [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119.html).

3. **Carry a three-column traceability checklist** — `acceptance item` → `owning doc §` → `test /
   verify command` — scoped to what M2.5/M5.1 must prove, and gate it with the existing `make
   docs-links` so a renamed owner doc fails CI. Evidence: [Jama](https://www.jamasoftware.com/requirements-management-guide/requirements-traceability/bidirectional-traceability), [Write the Docs](https://www.writethedocs.org/guide/docs-as-code), internal `scripts/check-docs-links.sh`.

4. **Make the WCAG 2.2 AA acceptance checklist an explicit, normative part of the gate**, keyed by
   success-criterion number and scoped to whole flows (registration = one process, per WCAG
   "complete processes"). Name the four new AA criteria and the auth-specific 3.3.8. Evidence:
   [W3C — What's New in WCAG 2.2](https://www.w3.org/WAI/standards-guidelines/wcag/new-in-22/), [W3C Understanding Conformance](https://www.w3.org/WAI/WCAG22/Understanding/conformance), [GOV.UK contribution criteria](https://design-system.service.gov.uk/community/contribution-criteria/).

5. **Reference the `020*` token/component/shell contract rather than re-specifying it**, and if a
   per-tenant theming clause is added, phrase it as the theme-token-vs-semantic-token rule the NYS
   system documents. Set `spec.md`'s own version/status to record the owner-doc approval dates it was
   built against, and supersede (not edit) it if the track re-opens. Evidence: [NYS Design System](https://designsystem.ny.gov/foundations/tokens), [Brad Frost](https://bradfrost.com/blog/post/the-many-faces-of-themeable-design-systems), [Fowler ADR](https://www.martinfowler.com/bliki/ArchitectureDecisionRecord.html).

---

## Risks and Uncertainties

- **Vendor-source bias.** The richest "handoff anatomy" evidence is from design-tool vendors (Figma,
  Miro, Storyflow, MockFlow, Magic Patterns, Figr) with a commercial interest in a tool-mediated
  handoff. The anatomy is corroborated across them (so High in aggregate), but any *tool-specific*
  recommendation should be treated as Low confidence. Asmita's Markdown-in-git context does not need
  their tools.
- **Paywalled standard.** ISO/IEC/IEEE 29148 is not freely readable; its traceability expectations are
  cited here via established secondary sources (Jama, ReqView, SIXE, Parasoft). Treat specific clause
  numbers as unverified; the *existence and shape* of the RTM expectation is well-corroborated.
- **WCAG 2.2 publication-date conflict.** The TR page ("This version: 12 December 2024") and the WAI
  overview ("published as a W3C Recommendation… on 5 October 2023") disagree. Likely a revised
  Recommendation; cite WCAG 2.2 generically or pin the version URL.
- **No direct source for the "gate doc" artifact.** No standard or vendor doc names an "approved design
  gate doc" as a category; the governance guidance is assembled from ADR + design-system-governance +
  ISO/W3C conventions. This is the weakest-evidenced of the six answers and is labelled inference.
- **Empirical drift evidence is mechanism-level, not measured.** No rigorous study was found that
  quantifies divergence caused specifically by a consolidation doc; the SSOT/drift sources assert the
  mechanism (widely and consistently) rather than measuring it. Treat the *direction* as High and the
  *magnitude* as Unknown.

---

## Boundaries Respected / Does Not Re-Open

This report is background evidence for UX.6 only. It **does not re-open** any approved decision:

- It does **not** change the UX track's structure (~24 docs, umbrella + sub-design), the page
  inventory/IA (`019`), the token/component/shell contract (`020a`/`020b`/`020c` + ADR `003`), the
  per-family wireframes (`021*`/`022*`/`024*`/`025*`), or any `§8` decision already recorded in those
  docs. It assumes they are approved and treats them as the authorities `spec.md` must point at.
- It does **not** propose a new tool, dependency, or generator — the repo's HTML-companion rule is
  ad-hoc, no generator (`AGENTS.md`), and the small-libs policy governs dependencies. DTCG/Style
  Dictionary are cited as *landscape* only; adopting them would be a separate decision owned by `020a`.
- It does **not** move a milestone, flip a design status, or change the UX.6 *Done when*. It supplies
  evidence for the UX.6 design doc; the user owns approval.
- It does **not** assert that `spec.md` should be an ADR or an immutable artifact — it recommends
  supersede-not-edit for the *acceptance criteria* while keeping links/coverage as a maintained index.

## Open Questions for the User

1. **Single doc or two artifacts?** Practitioner sources distinguish the *handoff spec* engineers
   build from (Akilima) and the *QA checklist* reviewers verify against. Should UX.6 ship one
   `spec.md` playing both roles (simpler, matches the milestone wording), or one doc with two clearly
   separated sections (index/gate + acceptance checklist)? *Recommended: one doc, two labelled
   sections* — the milestone names a single path.

2. **How normative should the checklist be?** Should `spec.md`'s acceptance items use RFC-2119
   keywords ("MUST pass 3.3.8 for the registration process") and be treated as the M2.5/M5.1 *Done
   when* test, or stay advisory and defer all normativity to the owner docs? *Recommended: normative
   for the WCAG/acceptance rows only, informative everywhere else.*

3. **Does the gate pin owner-doc versions?** Should `spec.md` record the approval date/status of each
   owner doc it indexes (so drift is visible), given the owner docs use a `Status` field but the
   repo has no existing pin convention? *Recommended: yes — one line per family recording the approved
   date, mirroring the §10 verify-record habit.*

4. **Is WCAG 2.2 AA the right acceptance level to bake in?** `020` already commits to WCAG 2.2 AA. Do
   you want `spec.md` to enumerate the full AA success-criterion set per page family, or only the
   four 2.2-new AA criteria plus the auth-relevant 3.3.8? *Recommended: the 2.2-new AA criteria + 3.3.8
   explicitly, and a blanket "all A + AA criteria" conformance row.*

---

## Next Steps

- **Feeds:** the UX.6 design doc (`docs/designs/UX-design/spec.md`'s design proposal, or its umbrella
  design doc per the split rule) — use Findings Q1/Q3/Q6 for the document *structure* and Q4/Q5 for
  the *checklist + accessibility* content.
- **Decision this enables:** whether `spec.md` is an index+gate (recommended) or a restating summary
  — the recommendation is the former, on single-authority and drift grounds.
- **Follow-up research (optional, if the design wants it):** a dedicated pass on *per-tenant theming
  implementation* (theme-token vs semantic-token enforcement in server-rendered HTML, dark mode ×
  tenant theme interaction) since Q5 here covers the token *contract* but not the render-time theming
  mechanics; and a check of whether DTCG/Style Dictionary should be adopted for `020a` (separate,
  `020a`-owned decision).
- **Re-run window:** WCAG and DTCG are stable (Recommendation / stable spec); SSOT/drift and handoff
  practices are stable. No volatile dimensions — this report need not be re-run within 30 days.
