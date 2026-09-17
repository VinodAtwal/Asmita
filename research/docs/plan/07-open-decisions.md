# plan/07 — Open Decisions (to lock before Section 0 coding)

> Answer each; every locked answer becomes a one-page ADR in `docs/decisions/`.

## Decision list

1. **DB ownership**
   - [ ] one database per service strictly (recommended) vs. allow the gateway to touch a shared DB
2. **Engine reuse**
   - [ ] engine in `libs/engine`, shared in-process by console/SDK (recommended) vs. engine only server-side
3. **Rule DSL**
   - [ ] closed `if/then` declarative DSL (recommended, no JS) vs. expression strings (jq-style)
4. **Audit scope from day one**
   - [ ] audit consumes ALL `*.v1.*` events (recommended) vs. only forms/submissions initially
5. **Section order**
   - [ ] 1 (engine model) before 2 (validation/render) (recommended) vs. swap
6. **PII/consent timing**
   - [ ] fold into Section 3 (recommended) vs. pull earlier into Section 2
7. **Plugin-kit sample**
   - [ ] include a demo SPI plugin as Section 0 exit criterion (recommended) vs. defer
8. **Event subjects naming**
   - [ ] `domain.vN.event` (recommended) vs. prefer `domain.event` + separate versioning
9. **Postgres version / images**
   - [ ] Postgres 16 + `ghcr.io/golang-migrate/migrate` (recommended) vs. other
10. **Repo name / org**
    - [ ] module path `github.com/forma-iam/forma` (recommended, placeholder) vs. your own

## Decision log (ADRs)

| ADR | Date | Decision | Status |
| --- | --- | --- | --- |
| — | — | — | not started |

## Review checklist for each plan doc

- [ ] 00 Overview — index + workflow confirms how we review
- [ ] 01 Goals & scope — goals/non-goals/principles accepted
- [ ] 02 Roadmap — section order + exit criteria accepted
- [ ] 03 Architecture — services + ownership rules accepted
- [ ] 04 Flows — lifecycle, submission, pipeline, correlation accepted
- [ ] 05 Engine — definition model, pipeline, SPI seams accepted
- [ ] 06 Cross-cutting — multi-tenancy, events, telemetry, security accepted
- [ ] 07 Decisions — all items answered and locked