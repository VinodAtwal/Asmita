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
| `design-grill` | Grill a design before code; APPROVED / APPROVED WITH CHANGES / REWORK verdict, user gate; **§0 extensibility filter** — every proposal states its seams (interface+registry+default), shipped defaults, and deliberately-sealed surfaces (enterprise open source); **§2b failure-mode probes** (P1 tenancy/RLS trace, P2 oracle/branch-equivalence, P3 error taxonomy, P4 call sites/tests, P5 read/write validation symmetry, P6 reconciliation) + BLOCKER/MAJOR/MINOR/NIT severity ladder |
| `asmita-structure` | Repo layout, module rules, SPI seams, where code goes; **extension filter** in the SPI-seams section |
| `milestone-workflow` | Task loop from `MILESTONES.md` through verification and closeout |
| `html-artifact` | Author Claude-style standalone HTML artifacts — one self-contained, double-click-openable `.html` file (inline CSS/JS, no build step) as a report, dashboard, explainer/diagram, small tool, or design reference. Router + `references/` (anatomy, design-language, patterns, explainers, quality-bar, templates). Supersedes the former vendored `html-effectiveness-docs` (same trigger surface); Markdown stays the source of truth. |

## Vendored — UI/UX design (MIT, [samber/cc-skills](https://github.com/samber/cc-skills))

- `ux-design` — strategy-first UI design: commit-to-words discovery → typography/color system →
  DESIGN.md token contract → craft layer (layout, components & states, motion) → WCAG 2.2 AA
  + anti-AI-slop audit. Renamed from upstream `frontend-design-deslop`; frontmatter keys stripped
  as noted above. Drives the UX milestone (UX.0–UX.6) page families (auth flows, self-service,
  admin console, audit viewer). Durable output is a single `DESIGN.md`.

## Vendored — Apple HIG design review ([dickwu/apple-design-skill](https://github.com/dickwu/apple-design-skill), pinned at `914b6a3`)

- `apple-design` — a UI/UX **review lens** grounded in Apple's Human Interface Guidelines
  (123 pages reproduced from `developer.apple.com`, 57 of them component pages) plus a
  design-craft lens: audits and improves mobile/desktop design (iOS, iPadOS, macOS, watchOS,
  visionOS), and translates Apple's vocabulary for Flutter / React Native / Tauri / Electron /
  SwiftUI / UIKit / AppKit. Ships `SKILL.md`, `references/` (`hig/` + `hig-lookup.md`,
  `liquid-glass.md`, `cross-platform.md`, `code-audit.md`) and `scripts/pull-hig.mjs` (the
  reference regenerator; not needed for reviews). Claude-Code-only frontmatter keys were stripped
  and `license` / `compatibility` / `metadata` were added, as with the other vendored skills;
  content otherwise unmodified.
- **License / origin**: the upstream project publishes **no license file** — its README states the
  skill, curated guide and script are "provided as they are; use them at your own discretion".
  The **guideline text belongs to Apple Inc.**, reproduced from the public Human Interface
  Guidelines for AI-assisted design review, with a source link at the top of every file. The
  project is **not affiliated with or endorsed by Apple** — the vendored copy says so nowhere, so
  this README carries the notice.
- **Where it applies in Asmita**: a **reviewer** for native or companion surfaces (a mobile
  authenticator app, a native admin client) and a HIG-grounded second opinion on the web console's
  ergonomics. It does **not** own the web token contract — `ux-design` owns the project's
  `DESIGN.md` token contract and the UX page families (UX.0–UX.6). On conflict, `ux-design`
  wins for the web console; `apple-design` wins only for Apple-platform surfaces.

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
