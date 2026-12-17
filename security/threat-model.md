# Threat model

> **Aggregate.** This catalog consolidates threats that were already documented across
> `docs/designs/00-global/007-iam-platform-architecture.md` §6 and the per-design attack-vector
> tables (`016`, `023*`, `026*`), plus the **agent** threat surface, which is new here (the owner
> design `007` §6 predates the agent workflow).
>
> It **adds no mitigation claim** that an owner document does not already make. Every row carries
> an `Owner` link; every `Provenance` value is either `consolidated` (existed in an owner doc) or
> `new` (stated for the first time here).
>
> Trust boundaries and where controls live: [`../docs/architecture/security-architecture.md`](../docs/architecture/security-architecture.md).

## Product threats

| ID | Threat | Asset | Vector | Mitigation | Owner | Residual risk | Provenance | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| T1 | RLS bypass via pooled-connection `SET` | all tenant data | session-level `SET ROLE`/`SET LOCAL` leaking across reused connections | `FORCE ROW LEVEL SECURITY` + `NOBYPASSRLS` role + per-tx `SET LOCAL` wrapper; isolation matrix test in CI | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 1 | Medium — RLS is defense-in-depth; app-layer scoping is primary | consolidated | mitigated (M1.6) |
| T2 | Client-derived tenant context (`X-Tenant` header) | all tenant data | trusting a client-supplied tenant id | tenant taken only from verified session/token; gateway binds context after authN | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 2 | Low — self-service stays ownership-scoped (no client-derived tenant path) | consolidated | mitigated (M3.3 — deny-closed gateway PEP over `/admin/v1`; tenant from verified env/ctx) |
| T3 | Token/session material in logs/audit/events | access/refresh tokens | logging token payloads | authN events carry `event_id` + subject, never token payload; log scrub rule | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 3; `docs/designs/M2-authentication/023d-*.md` | Low | consolidated | mitigated (M2.2/M2.7) |
| T4 | Supply chain of borrowed libraries | the build | vulnerable/malicious transitive dependency | small-libs-only policy, patch-pinning, per-bump activity check, advisory watch; SAML behind a seam | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 4; `docs/STRUCTURE.md` §5 | Medium — standing monitoring item | consolidated | mitigated (M6.4 ongoing) |
| T5 | PDP fail-open | authorization decisions | PDP timeout/error mapping to allow | deny on timeout/error; decision logged with policy version | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 5 | Low | consolidated | mitigated (M3.2 deny-on-timeout seam + M3.3 PEP HTTP proof + M3.5 `036e`: every post-principal allow/deny/error writes an `authz.decision.{allow,deny}` row carrying `reason` + `policy_version`, bounded and never failing the request) |
| T6 | Cross-tenant read via index/JOIN/derived reads | all tenant data | pooled model + missing tenant-leading keys | `tenant_id`-leading composite indexes; no cross-module JOINs; boundary test; isolation matrix | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 6; `docs/decisions/002-tenant-inclusive-foreign-keys.md` | Low–Medium | consolidated | mitigated (M1.6) |
| T7 | Unbounded input into attribute schema / flows | profile-collection surface | oversized/deep user-profile payloads | server-side size/depth validation, compiled schema, requiredness/read-only enforced server-side | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 7 | Low | consolidated | mitigated (M1.3) |
| T8 | Audit tampering / retention overreach | compliance evidence | UPDATE/DELETE on the audit trail | append-only (no UPDATE path), erase-vs-retain split, export API | `docs/designs/00-global/007-iam-platform-architecture.md` §6 vector 8 | Low | consolidated | partial — export API is M6.1 |
| T9 | Refresh-token replay / reuse | session integrity | a stolen refresh token reused after rotation | rotation with one-live-per-family, grace window, reuse eraser (revoke family) + denylist | `docs/designs/M2-authentication/023b-*.md` (`authn.token.reuse_detected`) | Low | consolidated | mitigated (M2.2) |
| T10 | SSRF via back-channel logout fan-out | internal network | attacker-controlled logout target URL | SSRF-guarded outbound fan-out, after-commit, non-blocking | `docs/designs/M2-authentication/023c-*.md` | Low | consolidated | mitigated (M2.2) |
| T11 | WebAuthn credential cloning | account access | duplicated authenticator | clone-warning detection on sign count; AAGUID warnings | `docs/designs/M2-authentication/026c-*.md` (`authn.webauthn.clone_warning`) | Low | consolidated | mitigated (M2.3) |
| T12 | WebAuthn origin/RP-ID confusion | account access | credential enrolled for one origin used at another | per-tenant RP-ID derivation + subdomain isolation (ADR 004) | `docs/decisions/004-webauthn-rp-id-subdomain.md`; `docs/designs/M2-authentication/026a-*.md` | Low | consolidated | mitigated (M2.3) |

## Agent-surface threats

| ID | Threat | Asset | Vector | Mitigation | Owner | Residual risk | Provenance | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| A1 | Prompt injection via repository content | agent behaviour | untrusted text in a file the agent reads instructs it to act | `AGENTS.md` is the only instruction authority; repo content is treated as untrusted input | `AGENTS.md`; `.opencode/agents/*.md` | Medium — no automated injection scanner | **new** | documented |
| A2 | Over-broad agent permissions | repo integrity | an agent edits files it should only read | permissions enforced in `.opencode/agents/*.md` frontmatter (`edit: deny` on both critics, scoped bash allow-lists) — not prose | `.opencode/agents/*.md` | Low | **new** | enforced |
| A3 | Secrets committed by an agent | credentials | agent writes a secret into a doc/script | env-only secrets (`STRUCTURE.md` §2 rule 7); secret-scan item in CI review; no secrets in artifacts rule | `docs/STRUCTURE.md` §2 rule 7; `MILESTONES.md` M6.4 | Low–Medium | **new** | partial — automated scan is M6.4 |
| A4 | Agent-stated-but-unverified control | assurance | doc asserts a mitigation that does not exist | every row here carries an `Owner`; docs aggregate rather than re-derive; implementation critic is a separate agent (generator ≠ evaluator) | `AGENTS.md` (workflow gate); `docs/designs/00-global/027-ai-native-repo-surface.md` §6 vector 3 | Low | **new** | documented |

## Reading notes

- **`Status` is not a promise.** `not built` / `partial` rows are honest gaps, not oversights — the
  owning milestone is named in the mitigation/owner columns.
- **Owner links are the merge point.** A change to a mitigation must be made in the owner document
  and this table updated to cite it; the catalog carries no control text of its own.
