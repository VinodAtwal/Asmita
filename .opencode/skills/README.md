# Asmita opencode skills

Source & license for vendored skills. Claude Code-specific frontmatter keys
(`allowed-tools`, `user-invocable`, `paths`) were stripped for opencode compatibility;
content otherwise unmodified.

## Precedence (on any conflict)

1. `design-grill`, `milestone-workflow` — project process (design → user approval → code → independent implementation review)
2. `asmita-structure` — Asmita layout and hard rules
3. `ux-design`, `html-artifact` — UI/UX (ux-design vendored, feeds the UX milestone track; html-artifact governs portable HTML artifacts)
4. `go-ultimate`, `golang-*` — generic Go/architecture guidance
5. Everything else

## Project-authored

| Skill | Purpose |
| --- | --- |
| `design-grill` | Grill a design before code; APPROVED / REWORK verdict, user gate; **§0 extensibility filter** — every proposal states its seams (interface+registry+default), shipped defaults, and deliberately-sealed surfaces (enterprise open source) |
| `asmita-structure` | Repo layout, module rules, SPI seams, where code goes; **extension filter** in the SPI-seams section |
| `milestone-workflow` | Task loop from `MILESTONES.md` through verification and closeout |
| `html-artifact` | Author Claude-style standalone HTML artifacts — one self-contained, double-click-openable `.html` file (inline CSS/JS, no build step) as a report, dashboard, explainer/diagram, small tool, or design reference. Router + `references/` (anatomy, design-language, patterns, explainers, quality-bar, templates). Supersedes the former vendored `html-effectiveness-docs` (same trigger surface); Markdown stays the source of truth. |

## Vendored — UI/UX design (MIT, [samber/cc-skills](https://github.com/samber/cc-skills))

- `ux-design` — strategy-first UI design: commit-to-words discovery → typography/color system →
  DESIGN.md token contract → craft layer (layout, components & states, motion) → WCAG 2.2 AA
  + anti-AI-slop audit. Renamed from upstream `frontend-design-deslop`; frontmatter keys stripped
  as noted above. Drives the UX milestone (UX.0–UX.6) page families (auth flows, self-service,
  admin console, audit viewer). Durable output is a single `DESIGN.md`.

## Vendored — Go (MIT, [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang))

`golang-code-style`, `golang-concurrency`, `golang-context`, `golang-database`,
`golang-dependency-management`, `golang-design-patterns`, `golang-error-handling`,
`golang-modernize`, `golang-naming`, `golang-observability`, `golang-project-layout`,
`golang-refactoring`, `golang-safety`, `golang-security`, `golang-structs-interfaces`,
`golang-testing`

## Vendored — Go architecture (MIT, [Djarvur/go-ultimate](https://github.com/Djarvur/go-ultimate))

`go-ultimate` — opinionated Go skill with `references/` (architecture, project layouts,
engineering policy, testing, code review).

## Vendored — software architecture (MIT, [keez97/claude-architecture-skills](https://github.com/keez97/claude-architecture-skills))

- `software-architecture` — Clean Architecture, SOLID, ADRs, decomposition, anti-over-engineering
- `microservices-architect` — service boundaries, event-driven, sagas, failure modes
- `describe-design` — reverse-engineer a codebase into architecture documentation

## Vendored — research (MIT, [samber/cc-skills](https://github.com/samber/cc-skills))

- `deep-research` — parallel multi-source web research: citations, confidence tracking,
  source-tier governance, cited report (11 types: technical, competitive, market…).
  Output redirected from `./research/` (reserved for plan source material) to
  `docs/research/{date}-{type}-{topic}.md`; frontmatter keys stripped as noted above.
