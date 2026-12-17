# Asmita — Task Milestones

> **Project**: Asmita — enterprise IAM platform (Go, modular monolith, multi-tenant).
> **Sources of truth**: this file for tasks/status · `docs/research/` for research (root for
> architecture: `docs/research/2026-10-07-technical-iam-rearchitecture.md`, dated 2026-10-07)
> · `docs/designs/` for approved design proposals (status field must be `APPROVED` before build)
> · `docs/STRUCTURE.md` for layout & libs · `.harness/tasks/*.json` per-task acceptance.
> **Status**: M0.1–0.8 foundation tasks **done** (M0.4–0.5 via D004/D005 approvals + live Jaeger
> proof; M0.6–0.7 via D006 approval + live `make demo` proof; M0.8 repo rename to **Asmita**
> via issue #69, pushed after close). D007 (architecture)
> is the APPROVED design gate for M1; counter-questions Q1–Q10 answered by user (2026-10-07).
> **D008 (identity & directory, M1.1–M1.8) `APPROVED` 2026-10-08** — Part 2 design gate complete;
> region/GDPR/residency + registration-extensibility research track logged (research note
> 2026-10-08). **M1.1 `[x]` 2026-10-08** — pooled+RLS foundation: `tenant_app`/`system_batch`
> role matrix, `SET LOCAL` `TenantCtx` wrapper, `tenants` namespace root, RLS proof (misused
> pooler `SET` overridden) + schema-per-tenant escalation ADR (`docs/decisions/001`).
> **D009 (directory data model, M1.2) `APPROVED` + M1.2 `[x]` 2026-10-08** — approved after
> deep-research (ORY Kratos + Keycloak) + 2 grill rounds + option decisions A4/B1/C1/D2/E1/F3/G3;
> migration `000002` (users/groups/memberships) with up/down/up replay + two-tenant
> schema-conformance proof, email uniqueness code-enforced (decision A).
> **D010 (attribute schema, M1.3) `APPROVED` + M1.3 `[x]` 2026-10-08** — approved after Q&A
> (Q12 region signature, Q13 2048 hard ceiling, Q14 254 dropped); `000003` migration
> (`schema_versions` append-only + `schema_config` pointer, grant-split immutability),
> `attributeschema` compiler/validator + `attributeschemastore` (row-lock publish, isolate,
> integrity + drift deny-closed) all green on `make check` + `make test-integration`, recorded
> in 010 §10.
> **M1.7 `[x]` 2026-10-12** — directory-owned transactional outbox (`directory.outbox`,
> migration `000006`): `recordMutation` writes outbox + `audit_log` sharing one `event_id`
> on the mutation tx; module relay (`FOR UPDATE SKIP LOCKED`, `attempts<10`,
> `ORDER BY recorded_at,event_id`) publishes all nine `iam.v1.*` subjects via `libs/spi.Publisher`
> (default inbox, dedupe on `event_id`), `system_batch` pool wired in `cmd`; design 013
> APPROVED + e2e dedupe/no-PII proof in `cmd/asmita/events_integration_test.go`; §10 verify
> record green on `make check` + `make test-integration`.
> **M1.6 `[x]` 2026-10-13** — isolation matrix + RLS-bypass hardening (design 014): migrations
> `000007` (tenant-inclusive composite FKs — reverts 009 D2, ADR 002) + `000008` (non-superuser
> app login roles), catalog-driven matrix + non-superuser bypass suite
> (`modules/directory/isolation_integration_test.go`), `asmita provision-logins` (Q2=A→C:
> login-role passwords from env), per-pool DSN wiring (`TENANT_DATABASE_URL`/`SYSTEM_DATABASE_URL`)
> + Makefile/CI env plumbing; §10 verify record green on `make check` + `make test-integration`.
> **M1.8 deferred 2026-10-14** (user decision) — backup + PITR continuity for the directory store
> is an infra/ops concern with no product capability and overlaps M6.2's DR drill; moved out of
> Part 2 into **Part 7 (M6.2)**. Part 2 now closes at M1.1–M1.7. Design `015-backup-pitr.md` retained.
> **Design approvals**: D004 (gateway) `APPROVED` 2026-10-06 · **D005 (observability/IDs)
> `APPROVED` 2026-10-07** (two-id model, OTel stub, postgres checker) · **D007 (architecture)
> `APPROVED` 2026-10-07** after counter-question rewrite (Q1–Q10 all answered in §8).
> **UX design track added 2026-10-08** (user decision) — dedicated Product & UX design part
> (milestone UX, tasks UX.0–UX.6) feeding M2.5 authN flows + M5.1 admin console; runs
> design-first in parallel with Part 2; `ux-design` skill vendored.
> **UX.0 `[x]` 2026-10-16** — page inventory & IA (`docs/designs/UX-design/019-page-inventory-and-ia.md`),
> 56 pages / 5 families incl. operator Family E; Q1–Q12 answered.
> **UX.1 `[x]` 2026-10-16** — design tokens & base components: four-doc set `020` (umbrella/S1–S7/`libs/ui`
> layout) + `020a` (tokens/theming, OKLCH, branding seam, custom-CSS spec) + `020b` (base components) +
> `020c` (layout shells) + ADR `003`; 2 grill rounds (self + independent `design-critic` REWORK → all 22
> findings applied); all 6 open questions resolved (four-doc split · 9 branding keys · custom-CSS opt-in
> off · §3 component inventory · htmx 4 + `hx-csp` · distinct operator shell); md + HTML companions clean.
> **UX.3 + UX.4 + UX.5 `[x]` 2026-10-20** — self-service (`022*`), console (`024*`) and audit/state
> (`025*`) wireframe sets: 15 design docs (`022`/`022a`–`022c`, `024`/`024a`–`024g`, `025`/`025a`/`025b`)
> grilled (self + independent `design-critic` REWORK/APPROVED WITH CHANGES, all findings applied) and
> user-approved; all 29 open questions answered one at a time (UX.3 Q1–Q10 · UX.4 Q1–Q12 · UX.5 Q1–Q7)
> and the four deviations applied to md + HTML companions (UX.3 Q1 grace/restore B10 `022`/`022c`;
> UX.4 Q4 config-driven onboarding picker C4 `024`/`024a`; UX.5 Q4 custom range + amendment A4, Q5 CSV
> export, Q7 suspended-tenant D6s `025`/`025a`/`025b`). Prerequisites carried: M1.2 pending-deletion +
> `restore_until`, D017/G1 grace-length + onboarding-picker keys, M5.1 audit read-seam + CSV streaming.
> UX tasks are MILESTONES-only (no GitHub issues). Next: **UX.6 handoff spec** unblocks M2.5/M5.1.
> **D016 (OIDC OP core, M2.1) `APPROVED` 2026-10-14** — approved at v6 after 4 `design-critic`
> rounds (firewall, `NewProvider` wiring, JOSE substrate §7.14, per-tenant `tenant_token_policy`,
> pin `zitadel/oidc v3.51.14`); Q1–Q13 resolved. **Q13** (sender-constrained/DPoP+mTLS tokens):
> engine OP has **zero** PoP support ⇒ **reserved seam now / build later** (issuance M2.x, validation
> M3.3 PEP, mTLS ingress/M6). **Standing constraint — self-implementation fallback (§7.13):** if the
> engine blocks structural/extensibility/configurability adherence, the agent proposes self-implementing
> the OIDC OP at that time (bounded rewrite of 3 firewalled packages).
> **D017 (tenant configuration & compliance, global) `APPROVED` 2026-10-14** — config-first
> per-tenant capability/policy/compliance model (`00-global/017`); Q1–Q8 stand as recommended.
> **Grill debt cleared 2026-10-14** — full self-grill (F1–F10) + independent critic (REWORK→17
> findings applied) done in-doc (§11/§12); research `2026-10-14-technical-tenant-configuration-models.md`.
> **G1 `[x]` 2026-10-17** — tenant configuration & compliance model built (design `00-global/017`):
> `libs/tenantconfig` registry + profiles + `Effective` fail-closed resolution, `directory.tenant_config`
> (+`_history`, migration `000010`) + `tenantconfigstore` + `contract.ConfigReader`, `cmd/asmita`
> resolution middleware + `internal/confres` (singleflight/TTL/fail-closed) with `libs/cache` +
> `plugins/cache-redis` (design `018`), authn wired to `Effective` (D4-A); independent
> `implementation-critic` REWORK→applied (017 §12); verify green on `make check` + `make test-integration`
> (017 §10.1/§10.2). First consumer (authn token policy `access_token_format`) enforced in M2.1.
> **G2 `[x]` 2026-10-21** — AI-native repository surface built (design `00-global/027`, APPROVED):
> root `ARCHITECTURE.md` (pointer layer over D007), `docs/index.md` (one authority per kind + §4.1
> reconciliation), `docs/architecture/` (5 entry-point docs), `security/threat-model.md` (16 product
> + 4 agent-surface threats, each owner-linked), `scripts/check-docs-links.sh` wired into `make check`
> (`docs-links` target); `AGENTS.md`/`docs/STRUCTURE.md`/`Makefile` updated same change; moved the
> untracked blueprint to `docs/references/`. Independent `implementation-critic`
> APPROVED WITH CHANGES → 8 findings applied (per-file coverage floor, skip-region class-L, malformed
> tree line, index header, stale step refs, CI comment, link convention, ARCHITECTURE wording).
> Verify green on `make docs-links` + `make check` (027 §10).
> **M2.1 `[x]` 2026-10-17** — OIDC OP core (design `016`): firewalled `modules/authn` packages
> (config/issuer/jose/keystore/opstorage/provider/token/mount/loginstub), `Provider` is an `http.Handler`,
> path-mode issuer `/t/{tenant}`, auth-code+PKCE+refresh, per-tenant token policy from `tenantconfig.Effective`,
> opaque access tokens, JWS-only discovery, keystore (Generate/Rotate, `signing_keys` active/next/retiring/retired),
> migration `000001`; pin `zitadel/oidc v3.51.14` + `scripts/oidc-conformance.sh`; independent
> `implementation-critic` REWORK→applied (016 §13); verify green on `make check` + `make test-integration`
> (016 §14). GH issue #78 closed. **Open item (016 §13 #17):** keystore "one active key" invariant
> ambiguity — pending user decision before M2.8 rotation DDL.
> **D023 (sessions & tokens, M2.2) `APPROVED` 2026-10-17** — umbrella `023` + sub-designs `023a`
> (session data model), `023b` (refresh rotation + reuse eraser), `023c` (revocation & logout),
> `023d` (access-token strategy); after deep-research (2026-10-17 report) + **10 independent
> `design-critic` rounds** (1–5 REWORK · 6–8 APPROVED WITH CHANGES · 9–10 APPROVED — two consecutive
> clean, gate met); Q1–Q14 + §8.1 #1–#8 all resolved; md + HTML companions clean.
> **M2.2 `[x]` 2026-10-20** — built across all four sub-designs: **`023a`** session/device/grant store
> (`authn.sessions`, `session_devices`, `session_clients`, `grants`; purge + PII redaction;
> `contract.SessionReader/SessionWriter`; migration `000002` with up/down/up replay); **`023b`**
> refresh rotation with a one-live-per-family invariant, `grace_seconds` retry window measured from
> `first_used_at` (never sliding) and a reuse eraser (`authn.token.reuse_detected` → denylist →
> revoke → end sessions, one tx); **`023c`** revocation & logout — RP-initiated `/end_session`,
> SSRF-guarded back-channel logout fan-out (`authn.logout.{skipped,delivered,delivery_failed}`,
> after-commit, non-blocking), denylist-first containment on every revoke path, `sid` binding in the
> id_token, `contract.GlobalRevoker`, `contract.LocationResolver` seam; **`023d`** access-token
> strategy — `access_token_format` widened to a **set** ⊆ `{opaque,jwt}` (default `{opaque}`),
> confidential-clients-only JWT ATs hard-capped at 5m (`authn.token.policy_clamped` on clamp), a
> `jwt_denylist` enforced at **both** introspection and userinfo, and an opt-in positive-only
> introspection cache (default off, ≤60s, write-through invalidation). Independent
> `implementation-critic` = **APPROVED WITH CHANGES** (5 findings, all in-scope, applied: manifest
> `replace`, STRUCTURE env inventory, grant read-model `Scopes`, §11 record corrections). Verify green
> on `make check` + `make test-integration`; §11 records + §8.1 deviations in `023a`–`023d`; GH issue
> #79. Open item carried forward: keystore "one active key" invariant (016 §13 #17) before M2.8.
> **M2.3 `[x]` 2026-10-21** — passkeys/WebAuthn (designs `026`/`026a`–`026d` + ADR `004`, APPROVED
> 2026-10-20). **Built + verified; closed.** Foundation (prior increment):
> the `023a` §7.8 seam widening (`aal int` + `authn.sessions.acr`), `026a` (per-tenant RP-ID `Deriver`
> + memoised `Manager` + `PasskeyPolicy`/`FromEffective` fail-closed posture), `026b` (credential +
> ceremony store, read model `contract.PasskeyReader`, migration `000003_authn_webauthn`, `go-webauthn
> v0.18.2` firewall). **`026c` + `026d`:** `/webauthn/*` handler + all ceremonies
> (registration + discoverable/allow-list login) mounted via `mount.Deps.WebAuthn` after tenant
> seeding; `SessionResolver` seam (deny-closed `DenyAllSessions` in prod, M2.5 injects the real
> middleware — §8.1 #1); AUM (`amr`/`aal`/`acr`) via the widened `SetAuthRequestAuthorized`; `026d`
> policy registry keys + validators + `FromEffective` + AAGUID name map; in-tx audits
> `authn.webauthn.{registered,authenticated,clone_warning,registration_failed,removed}`; conditional-UI
> hint; under-tx `credential_max`. **`026c` §8.1 #4 resolved (user, 2026-10-21 — option A, extensible)
> + built:** ceremony↔auth-request binding runs through a narrow `Deps.Requests AuthRequestChecker`
> seam (`opstorage.IsPending`; deny-closed when unset), `loginBegin` validates + persists the id on the
> ceremony row, `loginFinish` completes the ceremony-bound id and ignores client input; migration
> `000003` adds `auth_request_id` (idempotent `ALTER`). **Two independent `implementation-critic`
> rounds:** REWORK→applied (anti-oracle random allow-list + structural-equality test; the three
> mandated audits; restored `AUTHN_LOGIN_STUB` error guard; conditional-UI; under-tx credential cap),
> then APPROVED WITH CHANGES→applied (9 findings incl. §7.8-correct audit fields + `TestAuditTaxonomyExactFields`,
> §8 #15 `internal/mount` route-wiring test, `session.DeviceInputFrom` dedup, `libs/tenantconfig`
> shared policy decoders, `RemoveCredential` RP+subject scoping, `loginFinish` ordering,
> `Manager.For` `eff` documented deviation, doc fixes) — `026c` §12. Verify green on `make check`
> (exit 0) + `make test-integration` (exit 0); 15/15 `TestCeremony*` ceremony proofs
> (`descope/virtualwebauthn`, test-only dep justified in `STRUCTURE.md` §5); authn migration
> down→up→up replay green. Commit `182b9bb`. Open item carried forward: keystore "one active key"
> invariant (`016` §13 #17) before M2.8.
> **M2.6 `[x]` 2026-10-22** — SAML-SP login (design `031`, APPROVED 2026-10-22; deep research
> `docs/research/2026-10-22-technical-saml-sp/`; self-grill F1–F17 + independent `design-critic`
> C1–C13 applied; Q1–Q5 + **Q6/Q7** answered by the user 2026-10-22). **Built + verified; closed.**
> `modules/authn/internal/saml` (`doc.go`, `tracker.go`, `store.go`, `assertion.go`, `sp.go`,
> `handlers.go`, `ratelimit.go`, `subject.go`) — SP metadata/login/ACS on the flows router
> (`/saml/metadata`, `/saml/login`, `/saml/acs`), SP-initiated + **opt-in** IdP-initiated
> (`idp_initiated_enabled`, default false), correlation on `authn.auth_requests`
> (`saml_request_id`/`saml_relay_state`/`saml_issuer`/`saml_consumed_at`), one-time claim **before**
> identity work, `amr=["saml"]`, AAL2 only on a recognised MFA context, per-tenant signature-algorithm
> allow-list (SHA-256 default; SHA-1 by audited opt-in, digests included), six `authn.saml.*` audit
> actions, `crewjam/saml` v0.5.1 + `goxmldsig` v1.6.1 (CVE floor, test I12) + `beevik/etree`
> confined by the import firewall, ADR `docs/decisions/005-saml-patch-vigilance.md`. Migrations
> `000005_saml` (IdP registration), `000006_saml_tracking`, **`000007_saml_sp_key`**
> (`signing_keys.purpose` — the SP has its **own** RSA key, D13a), **`000008_saml_name_id`**
> (`saml_idps.name_id_attribute` — the per-tenant NameID mapping, D11a). **Q6:** the SP key is a
> separate row with its own lifecycle (`asmita saml-sp-key -tenant <slug> [-rotate]`); the tenant's
> OIDC key keeps its algorithm and the JWKS never publishes the SP key. **Q7:** the NameID resolves
> through the directory's **generic** subject-key lookup (`directory/contract.UserResolver`,
> `directory.NewSubjectResolver`) over trusted identity only — the canonical email, the login
> identifiers, the admin-owned `app_metadata`; the user-editable `user_metadata` is never searched.
> Tests: unit U1–U29 (`internal/saml/saml_test.go`, `internal/saml/subject_test.go`), integration
> I1–I17 (`internal/saml/saml_integration_test.go`, `internal/opstorage/tracker_integration_test.go`,
> `internal/keystore/keystore_integration_test.go`, `modules/directory/internal/subjectresolver`,
> `cmd/asmita/saml_integration_test.go` — the **production** wiring), migration replay
> (`cmd/asmita/internal/migrate/authn_migration_integration_test.go`). Independent
> `implementation-critic` (read-only): 21 findings, all in-scope ones applied — the SHA-1 **digest**
> hole in the allow-list, an unbounded rate-limit table, the SP-initiated path proven against a test
> double instead of the real OIDC seam, the metadata endpoint requiring an IdP registration that had
> not happened yet, no injection point for the subject resolver, untested production wiring, the CI
> skip pattern that kept the proofs out of CI, and more; its session hit the provider's usage limit
> before emitting the formatted verdict — every confirmed finding is recorded with its file:line
> evidence in `031` §11.7. Verify green on `make check` (exit 0) + `make test-integration` (exit 0).
> **Open items carried forward:** the `app_metadata` subject-key lookup has no index (a
> directory-side performance task — `031` §11.6); the keystore "one active key" invariant
> (`016` §13 #17) before M2.8.
> **M2.4 + M2.5 REOPENED `[x]` → `[~]` 2026-10-22 (user decision)** — both rows were ticked done,
> but a re-audit against the rows' own *Done when* and against `spec.md` §5.1 found the Done-when
> unmet and the Part 3 proof gate undemonstrable. Nothing was lost: the foundations exist, the gaps
> are enumerated, and the scope is re-planned rather than dropped.
> - **M2.4** — `internal/mfa` is a **dead package** (zero importers); `mfa.FromEffective` hardcodes
>   `Required: false` and **no `mfa.*` policy key exists** in the tenant-config registry (only
>   webauthn's `mfa.passkey.uv`); no MFA challenge exists in any flow; `030` §6 lists 6 integration
>   tests, all unchecked. **Migration `000004_mfa` is structurally defective** — it is the only
>   authn migration with **no** `IF NOT EXISTS` (STRUCTURE rule 11), it types `tenant_id` as `uuid`
>   where every other authn table uses `text NOT NULL CHECK (tenant_id <> '')`, and it has **no RLS
>   (not even ENABLE/FORCE), no `region` column, and no grants** for `tenant_app`/`system_batch`
>   (rules 4 + 8) — so its own store queries cannot run.
> - **M2.5** — `internal/flows` has **zero test files**; `register`/`consent`/`recover`/`reauth`/
>   `logout`/`account` all return `501 not_implemented`; `loginSubmit` carries `TODO: integrate with
>   real credential validation` and authorizes a **fixed seed subject**; `029`'s `.md` still says
>   `Status: DRAFT` while its HTML badge says APPROVED. **The `/login` route is unreachable in
>   production posture**: `mount.go` dispatches the login path to Flows only when the *login stub*
>   is mounted (`AUTHN_LOGIN_STUB=1`), and the stub is the only handler that sets `d.Login`.
>   **Missing seams** (needed by both tasks): no credential verifier and no identifier→user lookup
>   reachable across the module boundary (the directory's stores are `internal/`), no attribute-
>   schema reader behind `flows.AttrSchema` (the interface has **no implementation**),
>   `authn.Deps.Claims` is never set by `cmd/asmita` (so claims stay `stubClaims`), and `libs/ui`
>   (specified by `020` §0c) **does not exist** — no tokens, no `a-*` components.
> - **User decisions (2026-10-22):** (1) order = finish M2.4 + M2.5 → M2.7 → M2.8 (M2.7 audits the
>   real events, not `501` stubs); (2) the **directory owns credentials + identifiers** — two new
>   `directory/contract` seams (`CredentialVerifier`, `IdentifierResolver`), the MFA secret stays
>   in authn (an authN factor, not identity data).
> - **Planned as four independently shippable slices** (each: design → grill → independent critic →
>   user approval → build → implementation-critic → verify → close): **S1** the cross-module seams
>   + `libs/ui` + the `020b`/`020c` amendments; **S2** sign-in (A1–A5) incl. the `/login` mount-gate
>   fix; **S3** MFA (A4/A9/A10/B6/B7) incl. a corrected `000004`; **S4** registration + self-service
>   (A6/A7/A11–A16/B1–B5/B8–B10). Research in flight:
>   `docs/research/2026-10-22-technical-authn-credential-mfa-seams.md`.
> - **S1a `[x]` 2026-10-22 (first slice closed)** — design `032a` (identity seams) APPROVED; built
>   (`directory/contract` `CredentialVerifier` + `IdentifierResolver`, `internal/loginverify`,
>   `@` username write-guard, no-credential timing fix via `credentials.ErrNoCredential` —
>   §8 Q4 option A); 2 independent critic rounds (design `design-critic` REWORK→applied; build
>   `implementation-critic` REWORK → BLOCKER + 9 findings → all applied, `032a` §10.2); verify
>   green (`make check` exit 0 · `make test-integration` exit 0, 39 ok; timing proof I5 0.06s /
>   I11 0.06s equal) recorded in `032a` §11. Remaining: S1b (`032b` `libs/ui` + `020b`/`020c`
>   amendments), S2–S4 — M2.4/M2.5 stay `[~]`.
> - **S1b `[x]` 2026-10-25 (second slice closed)** — design `032b` (UI foundation) APPROVED
>   (user 2026-10-24; Q1=A, Q2=A, Q3=B, then Q4=A 2026-10-25). Built `libs/ui` (zero runtime Go
>   deps beyond `libs/tenantconfig`): `base.css`/`components.css` token + component layers, the 5
>   layout shells (`shell-auth/account/console/operator/bare`) + 46 `a-*` partials, the component
>   gallery, `RenderStyle` fail-closed branding over the 9 `ui.branding.*` keys (F9 hex-then-
>   `@supports` emission), `asset()` hashed URLs, and `SecurityHeaders` (S6 CSP + Trusted Types +
>   `hx-csp` + `no-referrer`/`no-store`) with a per-response nonce; `cmd/asmita` grew `ui.go`
>   (chi `ui.Routes`) + `ui_test.go`. The `020b`/`020c` amendments A1/A3/A4/F4 landed in the same
>   change (incl. `shell-bare`), and the **responsive collapse was built now** (§8 Q4) as a
>   hamburger `data-a-nav-toggle` disclosure driving the existing `ui.js` machinery — no new
>   component, so `020b` §10 Q1's M5.1 `a-drawer` deferral stands. 2 independent critic rounds
>   (design `design-critic` REWORK → 9 findings applied; build `implementation-critic` → verdict
>   APPROVED WITH CHANGES, 6 findings F1–F6 grep-verified and applied, `032b` §11). Verify green
>   (`make check` exit 0 · `make test-integration` exit 0, 41 ok · `go test -race ./...` exit 0 ·
>   `go test -tags dev` axe 0 violations · §11 M1–M3: live axe 13/13 `{"violations":[]}`, `hx-csp`
>   nonce-mismatch strip proof, 320px reflow clean on all 5 shells + reduced-motion `0ms`) with 13
>   screenshots in `.playwright-mcp/design-walkthrough/`. Companion HTML synced across
>   `032b`/`032`/`020a`/`020b`/`020c`/`028` (6 docs) and `make docs-links` green (471 links).
>   Remaining: S2 (`032c`) → S3/S4 (`032d`/`032e`) — M2.4/M2.5 stay `[~]`.
> - **S2 `[x]` 2026-10-29 (third slice closed)** — design `032c` (sign-in step machine) APPROVED
>   (user 2026-10-28, Q1–Q7 all at their recommended options; Q7 = A fixed the exit-link loop the
>   build probe found — live-aware `Back to sign in`, `terminalErrorNoExit` on load failures).
>   Built: migration `000009_authn_signin_steps` (six step-machine columns + `clients.display_name`),
>   `opstorage.SignInStore` seam, `internal/ratelimit` (10/5 min per tenant‖identifier), the
>   `/login` **Flows-first mount gate** (D4), `libs/ui` `LoginPage`/`ConsentPage` + `RenderPartial`,
>   `ui.SecurityHeaders` wrap on the flows handler, real `directory/contract.CredentialVerifier`
>   verification, PRG everywhere, `020b` amendments **A5** (`.a-form`) + **A6** (`.a-identity`),
>   origin defence (D6: no `Origin`/`Referer` ⇒ 403), prompt=none pre-store + read guard (D19/D28),
>   consent memory via `session.GrantCovers` (nil ⇒ ask). **Independent `implementation-critic`
>   REWORK (6 findings) → all in-scope ones applied** (`032c` §12): the consent `Expired ⇒ 404`
>   guard (F1), `handleError` → no exit link (F2), the conformance-script comment refresh (F3 —
>   the mount gate is behaviour-preserving for it; the stub was already unreachable at HEAD), the
>   stale `saml/ratelimit.go` README row (F4), the `clearSeedSubject` cross-tenant delete documented
>   (F5 — global user PK), `TestLoginFlowPlaceholder` not reproducible (F6), `template.go`'s
>   `.html`-guard justification recorded (F7). Tests: **U1–U63 + 2 new** unit + **I1–I16**
>   integration (`cmd/asmita/signin_integration_test.go`) + migration replay I9/I13, §11 verify
>   record green on `make check` (exit 0) + `make test-integration` (exit 0, no FAIL) +
>   `make docs-links`. §13 docs applied (authn/`libs/ui` READMEs, `020b` A5/A6, `016` §7.6/§7.6a/
>   §7.9b, `STRUCTURE` §5 module edge, `021a` S2 build note, `spec.md` §7 + `025b` D-b10 deviation).
>   Remaining: S3 (`032d`) → S4 (`032e`) — M2.4/M2.5 stay `[~]`.
>   Carry-forwards unchanged: M1.2 pending-deletion + `restore_until`; D017 grace-length key +
>   purge job; A13 step-up set (→ `032e`); `authn.login.identifier_label` key (M5.1); the `025b`
>   D2/D3/D4 port onto `error.html` (M5.1); session-cookie bootstrap for the A2 "Stay signed in"
>   checkbox. Keystore "one active key" invariant (`016` §13 #17) still pending before M2.8.
>   **Blocked prerequisites carried forward** (`spec.md` §7, not dropped): M1.2 pending-deletion +
>   `restore_until` (blocks B10); the D017 grace-length key + purge job; ~~`ui.branding.*` keys
>   registered~~ and ~~the `020b`/`020c` amendments A1/A3/A4/F4~~ — **both landed in S1b** — plus
>   the A13 step-up set extension (→ `032e`). The M5.1-only prerequisites (A2 no-data lists, the
>   real `custom_css` sanitizer + emission-time re-validation, CI axe wiring, `a-drawer`) are
>   recorded in `032b` §11.
> - **S3 `[x]` 2026-11-03 (third slice closed)** — design `032d` (TOTP MFA + backup codes,
>   APPROVED 2026-10-31: Q1=A · Q2=sibling session-bootstrap slice · Q3=A all 8 `mfa.*` keys ·
>   Q4=A ACR from achieved AAL; D1–D14) **built + verified**. Built: corrected MFA schema
>   (`000004` rewritten per research R4.1 + idempotent `000010` corrective drop-then-create),
>   `internal/mfa` service/store/policy (deny-closed `FromEffective` over 8 registry keys, sealed
>   TOTP secrets, argon2id-hashed `dddd-dddd` backup codes), A4 challenge (`/mfa` — TOTP + backup
>   mode as hidden form state), A9a/A9b enrolment (`/register/mfa` — QR + manual key + verify),
>   A10 backup codes (`/register/backup-codes` — display-once behind a mandatory ack), the shared
>   10/5-min second-factor limiter (tenant‖subject across A4/A9b/A10), in-tx `authn.mfa.*` audits,
>   `urn:asmita:acr:pwd`/`:mfa` from achieved AAL, the `libs/ui` MFA page trio + `a-qr` +
>   `data-a-download` hook, and `skip2/go-qrcode` (STRUCTURE §5). **Independent
>   `implementation-critic` REWORK (A1 BLOCKER + A2–A10, B1–B4) → all applied or dispositioned**
>   (`032d` §12): A1 hidden `mode`/`authRequestID` inputs + `FormValue` + `withMode` (backup mode
>   reachable end-to-end), A2 issued-state ack checkbox + summary, A3 acr capture, U28 dispatch
>   rows, B1–B4 docs — plus two self-found fixes (D6 `dddd-dddd` display; backup input
>   `maxlength=9`/`pattern=[0-9-]*` so 8-digit codes are typeable). Tests: **U1–U35** unit +
>   **I1–I14** integration (form-driven I8, I11 payload-equality mapping) + migration replay;
>   §11 verify record green on `make check` (exit 0) + `make test-integration` (exit 0, no FAIL) +
>   `make docs-links` (exit 0, 482 links). §13 docs applied (authn/`libs/ui` READMEs, `021a` A4
>   note, `021b` A9/A10 notes, `STRUCTURE` §5, HTML companion). **§8 Q2: the S3 milestone line is
>   NOT edited** — B6/B7 stay in the M2.4 row, delivered by the sibling session-bootstrap design
>   (`033-session-bootstrap.md`, next free number — added by the user's call). Remaining: S4
>   (`032e` registration + self-service) — M2.4/M2.5 stay `[~]`.
> - **S3.5 `[x]` 2026-11-10 (sibling slice of `032d`, closed)** — design `033`
>   (session bootstrap: browser session cookie + account surface + step-up + remember-device),
>   `APPROVED` by the user 2026-11-05 (§8 Q1–Q9 all at recommended option **A**: A13-minimal
>   step-up · 5-min `stepUpFreshness` · HMAC remember envelope + A4 opt-in · B7 count = policy
>   default 10 · persist `acknowledged_at` · A2 cookie persistence only · A14-lite logout ·
>   **no new milestone row** · cookie at all four completion sites D21). Built per `033` §5:
>   migration `000011` (`auth_requests.remember_session`, `backup_codes.acknowledged_at`),
>   `session/{cookie,resolver,store}`, cookie `Secure` matrix + `Insecure` inversion fix
>   (4 files), `opstorage` `RememberSession`, consent-finalize + SAML/WebAuthn cookie sites,
>   `flows` `stepup`/`reauth`/`account`/B6/B7 + A2 remember, `libs/ui` account shell +
>   `StepUpModal`/`SetupWizard`, `directory/contract.VerifyPasswordForSubject` (D23). §6 test plan
>   U1–U19 + I1–I22 all green; §13 same-change docs applied (authn/directory READMEs, `032` slice
>   map, `032d` Q2a/Q3/D11/A10, `032c` Q5, `020c` A4, `020b` A7, `021a` A2/A4, `021c` A13/A14,
>   `019` B1, `022b` B6/B7, `STRUCTURE` §5, HTML companions). **Independent critic** — the
>   `implementation-critic` subagent aborted twice on provider limits (2026-11-10), so the review
>   ran **in-session** at the user's choice: verdict **APPROVED WITH CHANGES**, 8 findings
>   (F1–F8) — 6 applied (design-sample `Secure` inversion, `.a-check-wrap` CSS, `020b` A7 (4)–(5)
>   inventory, five unread struct fields, `stepUpModal` unknown-action guard), 2 dispositioned
>   (D7 touch-fault logging, webauthn cookie-before-touch) — `033` §12. **Verify green** (2026-11-10,
>   `033` §11): `make check` exit 0 (37 pkgs, 0 FAIL) · `make test-integration` exit 0 (43 pkgs,
>   0 FAIL) · `make docs-links` exit 0 (483 links). **Q8 = A ⇒ no new MILESTONES row**;
>   M2.4/M2.5 stay `[~]`, S4 (`032e`) is the remaining slice. Open item carried: keystore
>   "one active key" invariant (`016` §13 #17) before M2.8.
> - **S4a `[x]` 2026-11-17 (first slice of S4, closed)** — design set `032e` (index + `032ea`–`032ed`)
>   `APPROVED` by the user 2026-11-12; **`032ea` (seams + registration) built + verified**.
>   Directory side: `contract.AttributeSchema`/`UserWriter`/`UserReader` (+ `FieldErrors`,
>   `ErrNoActiveSchema`) over one `internal/users.Service` that also **owns the single create/update
>   spine** — `internal/httpapi`'s admin handlers now delegate to it (no second copy of the
>   sequence); password-policy verdict hoisted ahead of every existence signal
>   (`credentials.CheckPasswordPolicyTx`, so A6 is not an enumeration oracle). Authn side:
>   `GET/POST /register` (A6), `/register/profile` (A7 — the form is *generated* from the active
>   attribute schema, server-side validation the only authority), `/register/passkey` (A8, gated on
>   `Passkeys.Enabled`), the A6→A7→A8→exit machine, the uniform duplicate response (identical 303 +
>   `Location` + body + cookie shape, one decoy argon2), 422 buffered re-renders, `LoginPage.Alternate`
>   on A1, `authn.login.require_verified_identifier` registered (default `false`, gate deferred).
>   `libs/ui` A6/A7/A8 pages + the `data-a-passkey-create` hook; **no migration** (Q8=A).
>   20 §8 questions all answered (Q16–Q20 = A on 2026-11-15); §11 C1–C45 + build decisions
>   C46–C61; independent `implementation-critic` (run **in-session**, subagent unavailable) =
>   **APPROVED WITH CHANGES**, F1–F3 all applied (stale U11 comment, duplicated `UserDeps`
>   literals, A8 reachable with passkeys disabled + new `TestPasskeyStepUnreachableWhenDisabled`).
>   **Verify green** (`032ea` §10): `make check` exit 0 (37 pkgs, 0 FAIL, 0 lint issues) ·
>   `make test-integration` exit 0 (43 pkgs, 0 FAIL) · `make docs-links` exit 0 (484 links) ·
>   **live M2.5 walk** on a real binary: A6 `200` → `303` + session cookie → A7 `200` with the
>   schema's rows → invalid POST `422` naming both attributes → valid POST `303` →
>   `user_metadata = {"department":"Platform","employee_number":4242}` (number encoded as a JSON
>   number), email identifier `verified=false`, audit rows metadata-only. Remaining: **S4b
>   (`032eb` recovery) ∥ S4c (`032ec` account centre)**, then S4d (`032ed` sessions & danger) —
>   M2.4/M2.5 stay `[~]`.
> - **S4b `[x]` 2026-11-18 (second slice of S4, closed)** — `032eb` (password recovery A11/A12 +
>   containment) built + verified. `modules/authn/internal/notify` (the `Notifier` seam: log default
>   that prints only a 12-hex `recipient_fp`, opportunistic-STARTTLS `net/smtp` sink — **no new Go
>   dependency**), `modules/authn/internal/recovery` (HMAC-keyed one-time Crockford codes,
>   `codeTTL = 1h`, `recoveryRetention = 24h` sweep on the **existing** session-purge ticker,
>   claim → password → release-on-failure ordering so a committed password can never coexist with a
>   live code), migration `000012_authn_recovery` (RLS FORCE + grants, one-live-code partial unique
>   index; up/down/up replay green), the `/recover`, `/recover/confirm`, `/recover/revoke` surface
>   (750 ms uniform floor on both A11 branches, action-bound 15-min revoke envelope, two independent
>   10/5-min limiters, issuer-derived link), `libs/ui` A11/A12/done pages, Mailpit always-on in
>   `make dev` **and** a `mailpit` service in CI so I4's round-trip runs there. `authn` gained a
>   directory-side `UserWriter.SetPassword` call only (no new seam). **In-session
>   `implementation-critic`** (subagent unavailable — provider limit): **APPROVED WITH CHANGES**,
>   10 findings all applied (`code_hash` = keyed HMAC not sha256; `expires_at` 1 h not 24 h;
>   `authn.recovery.requested` = the miss path; `code_rejected` = unknown/expired/used; the done
>   page's revoke button hidden when the token mint fails; action-bound envelope wording; audit
>   assertions scoped to the subject; the `000011` replay made head-relative; errcheck + gofmt).
>   **Verify green** (`032eb` §11): `make check` exit 0 (39 pkgs, 0 FAIL, 0 lint issues) ·
>   `make test-integration` exit 0 (45 pkgs, 0 FAIL) · `make docs-links` exit 0 (484 links) ·
>   **live `A-recovery` walk** on a real binary with real SMTP: A11 `200` (uniform copy, 770 ms) →
>   Mailpit message carrying the code + issuer link → A12 `200` → replay `422` (one copy) → revoke
>   `303`/tampered `403` → old password `303` + “is incorrect.”, new password `303 → /consent`;
>   audit rows metadata-only, `recovery_codes` `used_at` set with a `01:00:00` TTL, and a log-sink
>   run that leaks **zero** occurrences of the address. Remaining: **S4d (`032ed` sessions &
>   danger)** — M2.4/M2.5 stay `[~]`.
> - **S4c `[x]` 2026-11-18 (third slice of S4, closed)** — `032ec` (account centre B1–B5) built +
>   verified. **B1** `/account` identity line + posture strip (each reader failing independently ⇒
>   that row degrades, the hub never blanks) + six panels. **B2** `/account/profile`: one form per
>   group, admin-only attributes read-only with their reason, sign-in identifiers read-only with the
>   `Change in identifiers` link, and the `name` group editable through the new
>   `directory/contract.UserWriter.UpdateName` (one tx → outbox `iam.v1.user.updated` + audit
>   `user.update` `{"field":"name"}` — never the value; user decision 2026-11-18, option A). **B3**
>   `/account/password` step-up gated, policy-sourced length copy (no second copy of the rules),
>   `RevokeAllOthers`, no password value ever re-rendered. **B4** `/account/identifiers`
>   (+`/confirm`) verify-before-change as a **genuine two-row pending change for every type incl.
>   username** — directory migration `000011_pending_username` swaps `ux_identifiers_one_username`
>   for two partial indexes (verified / unverified), the pending value resolves until confirmed, the
>   code goes to the new value when it is an email and to the subject's current email otherwise, and
>   both branches leave with the byte-identical `303 ?pending=` (user decisions 2026-11-18, options
>   C + code-delivery). **B5** `/account/passkeys` (+`/create`,`/rename`,`/remove`) step-up gated,
>   label rename (`credentials.label`, authn `000013`), `credential_max` cap, and a lock-out strip
>   that only renders when a passkey exists. Purpose-scoped sealed codes (`recovery_codes.purpose`,
>   authn `000014`) let the same engine serve recovery and identifier change without cross-purpose
>   reuse. `libs/ui` B1–B5 pages + `ui.Input.MaxLength` (**`020b` amendment A8**). **In-session
>   `implementation-critic`** (subagent unavailable — provider limit): **APPROVED WITH CHANGES**, 8
>   findings all applied (`032ec` §15 Round 3; build decisions C7–C23 in §14). Tests **U1–U22** +
>   **I1–I8/I13–I15** (+ webauthn **I9–I11**, migration replays for `000011`/`000013`/`000014`).
>   **Verify green** (`032ec` §13): `make check` exit 0 (37 pkgs, 0 lint issues) ·
>   `make test-integration` exit 0 (45 pkgs) · `cmd/asmita -count=1` `ok 47.9s` · `make docs-links`
>   exit 0 (484 links) · **live A6→A7→B1–B5 walk** on a real binary (tenant `walk`, real Postgres +
>   Mailpit): A6 `200`/`303`+cookie → A7 schema-generated `department` → B1 identity + posture →
>   B2 `name` save (`{"field":"name"}`, no value) + over-long value `422` inline on
>   `id="department-error"` → B3 form + policy hint → B4 email change `303 ?pending=email`, code
>   `4A63-QQPP` to the **new** address, confirm `303 ?changed=email` (one verified row, canonical
>   column moved) → B4 username change, code `MRG6-CEK9` to the **current email**, confirm
>   `?changed=username` → B5 unavailable + empty state, **no** lock-out strip. Audit + outbox
>   metadata-only. §16 same-change docs applied (`modules/authn`/`modules/directory` READMEs, `020b`
>   A8, `022a` B3/B4 + `022b` B5 deviation notes, HTML companions). Remaining: **S4d (`032ed`
>   sessions & danger)** — M2.4/M2.5 stay `[~]`.
> - **S4d `[x]` 2026-11-19 (fourth slice of S4, closed)** — design `032ed` (sessions & danger)
>   `APPROVED` by the user 2026-11-12 (one of the five `032e` docs; §18 Q1–Q6 all A, Q3 = A′,
>   Q5 builds `ActionTOTPSetup`, Q6 builds A15 un-fed). **Built + verified.** B8 `/account/sessions`
>   (list with `Current`/`This device ●`, `City, Country` location + the fixed note, per-row revoke
>   **without** step-up, `Revoke all other sessions` **with** step-up — E26/A added
>   `ActionSessionsRevokeAll` + its checker row + title), B9 `/account/apps` (grants list with the
>   `ClientName`→`ClientID` fallback, revoke ⇒ `GrantCovers` false, `authn.grant.revoked` audited),
>   B10 `/account/danger` (**Deactivate only**, E28/A — no Delete copy anywhere; status write commits
>   **before** containment, deny-closed), A14 `/logout` (three escalating actions + the N-aware count
>   line, C36), A15 auth-error (attributable vs unattributable, Q3 = A′: `error` + stored `state`,
>   never `error_description`), A16 session-expired/continue; nav order (Danger last), four more
>   step-up titles, `TestStepUpDoneNoticeRendersOnSlicePages`. Tests **U1–U27** + **I1–I17**
>   (migration replay: none — §5 ships no migration). **Live walk** on a real binary (tenant `walk`,
>   real Postgres; `.tmp/walk-032ed.log` + `.tmp/s4d-*.html`): B8 two browsers → revoke → victim
>   dead at `/error?error=login_required` with `end_reason=revoked`; B9 grant from the sign-in
>   exchange → revoke → empty state + grants 0 + one audit row + **consent re-asked**; A14
>   others/here/everywhere each distinct incl. the **N=1 singular** line; B10 full ladder
>   (stale → modal → reauth → `?stepup=done` → notice → deactivate → `status=disabled`, active 0,
>   exactly 1 outbox + 1 audit, metadata-only, 0 address leaks, correct-password sign-in refused
>   with 0 sessions), server log 0 ERROR / 0 panic. The walk exposed a real **D14 conformance gap**
>   (**§15 C37**): all three step-up-gated pages dropped the `?stepup=done` confirmation notice —
>   fixed at the three render sites + **U27** regression. Independent critic = in-session (sub-agents
>   unavailable; precedent 033 §12): Round 3 **APPROVED WITH CHANGES**, F1–F3 applied (§16).
>   **Verify green post-fix** (`032ed` §14): `make check` exit 0 (0 lint issues) ·
>   `make test-integration` exit 0 (0 `FAIL`) · `make docs-links` exit 0 (484 links) · live walk
>   evidence above. §17 same-change docs applied (10 edits: `021c`, `033`, `022b`, `032c`, `032ec`,
>   `022c`, both READMEs, `spec.md` §5.1) with HTML companions; `032ed` HTML regenerated.
>   **F3 accepted by the user 2026-11-19** — the one judgment call (C36) touching a closed `033` test
>   (`session_bootstrap_integration_test.go:293`); S4d approved the same day (§18 review outcome).
>   **M2.4 + M2.5 closed `[x]` 2026-11-21** (all four slices S1–S4d done + verified; GH #81/#82
>   closed with evidence); next: **M2.7** (already `[~]`), then **M2.8** (user-set order; keystore
>   "one active key" invariant `016` §13 #17 still pending before M2.8).
> **M2.7 designs `034` (umbrella) + `034a` (slice 1) + `034b` (slice 2) `APPROVED` 2026-11-25**
> (commits `25fa7f1`/`27c314a`); deep research `2026-11-24` + grills recorded in-doc.
> **M2.7 slice 1 (`034a`) `[x]` 2026-11-28** — authN outbox built + verified: migration `000015`
> (`authn.outbox` RLS), `internal/outbox` (store/relay/lag checker), emissions **E1–E10** in-tx
> (shared `event_id` with the audit row), `appendLogoutDeliveries` pre-commit at the seven
> session-end sites (replaces the post-commit notifier), provider `DeliverLogout` seam +
> `typ=logout+jwt` (Q-A11), `AUTHN_RELAY_POLL_MS`/`AUTHN_RELAY_BATCH` wiring. In-session
> `implementation-critic` (subagent unavailable) **APPROVED WITH CHANGES → F1–F4 applied**
> (`034a` §12; F4 = test-harness cleanup registered before `OPRoutes` after F1's `validate`
> change leaked the shared `SeedSubject`'s tenant). Verify green 2026-11-28 (`034a` §10):
> `make check` exit 0 · `make test-integration` exit 0 (46 pkgs, cmd 71.3s incl. E1+E2) ·
> `make docs-links` exit 0 (485 links). Commit `4c6fb3c`; **GH #84 closed with evidence**.
> **M2.7 slice 2 (`034b`) `[x]` 2026-12-01 — M2.7 CLOSED** — login taxonomy + PII boundary
> built + verified: `opstorage` seams (`FailSignInAttempt`/`RecordLoginFailure`/`updateSignInTx`,
> in-tx actor resolution), F1–F7 taxonomy (`invalid_credentials`/`rate_limited`/`invalid_code`),
> the §3.1 success hook in `SetAuthRequestAuthorized` (one fact per session creation),
> outbox subjects `authn.v1.login.{succeeded,failed}` (E11/E12), ACR unification to
> `urn:asmita:aal1|aal2` (zero-grep clean in `*.go` + authn README), `cmd/asmita/log.go`
> `ReplaceAttr` deny-set scrub + Layer-2 `LogValuer` convention, PII canary K1–K8 over the
> three stores + negative control, `RecordRateLimited` SH-D4 override, migration
> `000003_audit_index` (viewer index, up/down/up replay). §5 same-change docs across
> `016`/`032d`/`032ea`/`033`/`025` (§4b + §4.2)/UX `022`/`024` wording + both READMEs.
> In-session `implementation-critic` (subagent unavailable) found 6 findings, all applied
> (`034b` §10: orphan comment, in-tx list, §4.2 rows, `acr_test.go` literal, 3 stale
> `UpdateSignIn` seam assertions, gofmt) — no design change. Verify green 2026-12-01
> (`034b` §10): `make check` exit 0 (40 pkgs, 0 lint issues) · `make test-integration` exit 0
> (47 pkgs) · `make docs-links` exit 0 (485 links) · canary K1–K6 + control PASS ·
> I7 replay PASS · taxonomy T1–T8 PASS · ACR grep 0/0. Commit `23a6db6`.
> **GH #84** (closed at slice 1) commented with the slice-2 evidence.
> **M2.8 `[x]` 2026-12-03** — token/JWKS security review (design `035`, APPROVED 2026-12-02
> after 5 grill rounds + Q1–Q5): invariant A shipped as migration `000016` (partial unique
> `(tenant_id, algorithm) WHERE state='active' AND purpose='oidc'` + a reconciliation CTE that
> demotes legacy duplicates — **discharges `016` §13 #17**); family-scoped `Generate`/`Rotate`
> (`alg=""` rotates every family in one tx); in-tx `authn.signing_key.rotated` audit rows
> (`000004` `system_batch` grants); `AUTHN_JWKS_CACHE_TTL` default `300s` → **`0`**
> (`envDurationAllowZero`, Q1/Q5) so a rotation is visible on the first `/keys` fetch; the
> §3.7 conformance-script key fix (gitignored source-or-create env file, mode 600).
> Independent critic ran **in-session** (the `implementation-critic` subagent aborted twice —
> timeout + provider limit, precedent `033` §12): Round 1 **REWORK** (F1 BLOCKER scoped-mint +
> regression I10, F2 dispositioned as-designed, F3 I7 `make_interval` fixture fix) → Round 2
> **APPROVED**. Verify green (`035` §10): `make check` exit 0 (0 lint issues) ·
> `make test-integration` exit 0 (47 pkgs; one outbox-replay down-loop fix for HEAD=16) ·
> `make docs-links` exit 0 (487 links) · **W1 live walk** on a real binary (TTL unset = shipped
> default): grace overlap + new-key signing + scoped family isolation + forced containment on
> the first fetch + 8 metadata-only audit rows + 0 ERROR/panic · **A1 hardcoded-key audit
> zero (a)-class hits** (P1 1 · P2 3 · P3 12 · P4 13 — all (b)/(c)/(d)/false positives).
> Build commit `286392f`; GH #85 closed with evidence.
> Carry-forwards unchanged (`authn.login.identifier_label` → M5.1; `031` §11.6
> `app_metadata` index). ~~keystore "one active key" `016` §13 #17 before M2.8~~ **discharged
> by `035`/M2.8** (invariant A).
> **M3.1 `[x]` 2026-12-05** — permission catalog built (design `036`/`036a` + ADR `006`;
> design commit `d0a71d4`, build commit `d0ed0f1`): `modules/authz` (migration `000001` —
> RLS FORCE ×7 + `GRANT USAGE` + tenant-inclusive composite FK — one-tx write + `policy_version`
> bump + metadata-only audit, data-only seed of 25 builtin permissions + `tenant-admin` +
> `policy_state` v1, 12 admin routes), `libs/idempotency` (D-idem store moved from
> `directory/internal/idempotencystore`, hash still canonical-JSON), directory
> `contract.PrincipalReader` seam (`internal/principals`), `cmd` `wireAuthz` (deny-closed on
> `DIRECTORY_TENANT_ID`) + seed hook; independent `implementation-critic` F1–F3 applied
> (036a §11.1). Verify green (036a §10): `make check` exit 0 (0 FAILs) ·
> `make test-integration` exit 0 (51 pkgs; one environmental E2 incident — a leftover
> `.tmp/asmita-walk035` process was polling `authn.outbox` and stealing E2's deliver rows;
> reproduced at HEAD with zero M3.1 changes, killed → green, not a regression) ·
> `make docs-links` exit 0 (488 links) · **Done-when live walk ALL STEPS OK** (real binary:
> pv trail 1→2→4→6→7, byte-identical idempotent replay + 409 reuse-diff with no bump,
> 6 `authz.*` audit rows metadata-only/zero-PII, cross-tenant role 404 + empty list,
> tenant B own pv=1). GH #86 closed with evidence.
> **M3.2 `[x]` 2026-12-09** — Check seam + default PG PDP built (design `036b`, APPROVED
> 2026-12-08; build commit `ab77f5a`): `libs/tenancy` ctx helpers, `authz/contract`
> (`Principal`/`Resource`/`Decision`/`Checker` + named factory registry,
> `DefaultChecker="postgres"`), `internal/pdp` (deny-closed — `AUTHZ_CHECK_TIMEOUT` at every
> step, version-keyed decision cache allow+deny over `libs/cache` with Q6=a `MaxEntries`,
> in-module singleflight), `catalog.Store.Granted` eval, sealed
> `directory/contract.MembershipReader` (`internal/memberships`, one round trip,
> **tombstoned groups excluded**), `cmd/asmita` `wireAuthzChecker` (+5 `AUTHZ_CHECK_*` env
> rows, TTL/timeout/max clamps). Independent `implementation-critic` **APPROVED WITH CHANGES**
> → F1/F5/F6 applied, **F2 → user Q8 = (a)** (seam SQL excludes deleted groups) applied,
> F4 accepted, F3 docs (`036b` §8/§11). Verify green (`036b` §10): `make check` exit 0
> (0 lint issues) · `make test-integration` exit 0 (55 pkgs, 0 FAIL) · `make docs-links`
> exit 0 (490 links) · **Done-when**: U8/U9 + I7 timeout-deny PASS · U13/U14 + I4/I5
> cache-invalidation PASS · I10/I12 live seam PASS. **GH #87 closed with evidence.**
> Unblocks M3.3–M3.5 (#88–#90).
> **M3.3 `[x]` 2026-12-13** — deny-closed gateway PEP built (design `036c`, APPROVED
> 2026-12-10; commits `fc5866a` design+research · `df4d94f` build): `gateway.NewRouter(log,
> checks, pepCfg, routes...)` wraps **every** route at registration (D1a), additive
> `Route.Permission`/`Exempt` classification (D2a — both ⇒ `ambiguous_route`, neither ⇒
> `unclassified_route`, nil PEP ⇒ `pep_unavailable`), gate order classify → `tenancy.WithTenant`
> → principal → `authz/contract.Check` under `AUTHZ_PEP_TIMEOUT` (200ms), 401 `unauthenticated`
> (+`WWW-Authenticate`) vs 403 `access_denied`, problem body = type/title/status/code only,
> never 5xx/fail-open; `authn.NewPrincipalResolver` session seam; `authz.EnsureUserAssignment`
> (one tx, idempotent) + `BuiltinPermissions`; `asmita authz-grant` first-admin CLI (Q1=A);
> 19 directory + 12 authz routes classified, exempt = health×3 + `/assets/*` + `/t/{tenant}/*`;
> unit U1–U17 + integration **I1–I12** incl. chi coverage walk + PDP-down 403 + idempotency
> under PEP. Independent `implementation-critic` **APPROVED WITH CHANGES** → all 7 findings
> applied (F1 §10 test names/401 · **F2 `019` §8 Q2 re-mount narrowed to M5.1/M5.2** · F3–F5
> docs/comments/threat-model · F6 nil-deps guard + test · F7 admin-only row wording). Verify
> green (`036c` §10): `make check` exit 0 · `make test-integration` exit 0 (55 pkgs, 0 FAIL) ·
> `make docs-links` exit 0 (492 links) · **Done-when live walks**: `make demo` green through the
> PEP (re-run post-critic) · no session ⇒ 401 problem+json · granted ⇒ 200 ·
> `AUTHZ_CHECK_TIMEOUT=1ns` ⇒ **403** `access_denied`, 0 rows written. **GH #88 closed with
> evidence.** Unblocks M3.4/M3.5 (#89/#90).
> **M3.5 `[x]` 2026-12-17** — decision audit built (design `036e`, APPROVED; commit `fb224b5`,
> GH #90 closed with evidence): `audit/contract.DecisionAuditor` + `Store.RecordDecision`
> (shared `insertAuditRow`/`deriveOutcome`, write-time outcome), migration `000005_audit_outcome`
> (NOT NULL + CHECK + backfill + index), gateway `Principal.SessionID` (Q8=b) + principal ctx
> seam, `pep.decide()` post-principal rows (100 ms bounded, log-and-continue), actor sites take
> the mutation actor from the principal; U1–U15 + I1–I9 (allow/deny/timeout/zero-rows/replay/
> actor/PII canary/migration down-walk); independent `implementation-critic` APPROVED WITH
> CHANGES → 5 findings applied (`036e` §11); verify green (`036e` §10): `make check` /
> `make test-integration` (55 pkgs) / `make docs-links` exit 0 + live walk ALL STEPS OK.
> **M3.4 `[x]` 2026-12-17** — attribute visibility built (design `036d`, APPROVED 2026-12-15;
> commit `9fce547`, GH #89 closed with evidence): `directory/internal/httpapi/visibility.go`
> per-request schema-driven projection at all six `userDTO` sites (Q1=a — admin path renders
> only `readable_by == admin`; undeclared keys dropped; unparseable/NULL/no-schema → `{}` deny-
> closed; fault → opaque 500), `Deps.Decider` `user.read` redaction audit via `036e`'s
> `DecisionAuditor` (Q2=a — one row per rendered user with ≥1 withheld key, payload names-only
> `outcome:"denied"`; inline on reads, post-commit on mutations; nil Decider ⇒ zero rows
> everywhere else), `AdminRoutes` +1 decider param; unit T1–T6 + integration I1–I7 (I1 = the
> Done-when pair); admin write-path `writable_by` gap recorded as follow-up (Q4=a §3.6 item 5);
> build critic F3 → user decision: buffered-writer long-term design recorded §3.6 item 6.
> Independent `implementation-critic` APPROVED WITH CHANGES → F1–F4 dispositions applied
> (`036d` §11); verify green (`036d` §10): `make check` / `make test-integration` (55 pkgs) /
> `make docs-links` (494 links) exit 0 + **live walk WALK OK** — admin GET `attr_admin` only
> vs self profile `attr_self` only, 2 `user.read` rows `outcome=denied` names-only, 0 ERROR.
> **Part 4 rows 3.1–3.5 all `[x]`** — the Part 4 proof-gate demo (RBAC-gated release/action +
> deny path + PDP-down + decision audit) awaits the human walkthrough.

## GitHub tracking

- **Milestones**: M0–M6 + **UX** = GitHub milestones; every task is an issue in its milestone.
- **Project board**: [Mimoto Build](https://github.com/users/VinodAtwal/projects/2) — board title; issues carry milestone by table id.
- Issue title = table id (`M0.1 Go workspace…`) — **table id, issue title and harness task id stay in sync**.
- Labels: `Task` always; category labels (`SPI/Extension`, `Events`, `DB/Migrations`, `Security/PII`, `CI/DX`) where relevant.

## How to work a task (skills & agents)

1. **Read** — task row (*Depends* → *Done when*) + the part's proof gate (+ `.harness/tasks/<id>.json` if present).
2. **Design — grills run 2 times, then you review.** Draft the proposal in
   `docs/designs/<part-folder>/NNN-*.md`, then **grill it twice**:
   round 1 = self-grill with **`design-grill`** (answers 1–17 + the §2b failure-mode probes), round 2 = independent critic
   (**`design-critic`**, generator ≠ evaluator, every finding quote-backed). Apply corrections,
   then **present the doc + both verdicts and wait — answer your questions until you are
   satisfied**, and only the user flips status → `APPROVED`. Tech/market/unknowns →
   **`deep-research`** first (report → `docs/research/`).
3. **Build** — `scaffolder` agent implements only the agreed scope, per **`asmita-structure`** +
   `docs/STRUCTURE.md`, minimal code; Go quality via **`go-ultimate`** / **`golang-*`**;
   UX/UI pages via **`ux-design`** (token contract first, WCAG 2.2 AA, anti-slop audit);
   architecture via **`software-architecture`** / **`microservices-architect`**.
4. **Critique the implementation — one independent critic, after it exists (generator ≠ evaluator).**
   The **`implementation-critic`** agent reviews the diff cold on two axes: (A) best practices
   (structure/boundaries, Go quality, idempotent SQL, tx/audit/outbox, minimal code) and (B)
   **integration/merge** with the whole project (contract/event compatibility, no duplication,
   cross-module impact, same-change docs, regressions). Verdict APPROVED / APPROVED WITH CHANGES /
   REWORK with `file:line` findings. Apply in-scope corrections; anything that changes the approved
   design goes back to the user as a question.
5. **Verify** — `make check` green **and** the row's *Done when* proof demonstrated.
6. **Close** — tick the row, close the GitHub issue with evidence, log counter-questions/corrections
   in the design doc (**`milestone-workflow`** holds the checklist).

**Status legend**: `[ ]` todo · `[~]` in progress · `[x]` done & verified · `[-]` dropped/deferred by user decision

**Reading the Depends column**: `—` = no predecessor, **parallel-safe** (multiple agents can take
these at once); `M0.1` = blocked until that task is `[x]`.

---

## Development parts (stages of delivery)

Delivery is sliced into **parts that end in proof gates (demos)**, not layers. A part is done
only when its proof has been shown to the human. Design docs for a part must be `APPROVED`
before its build tasks start.

| Stage | Part | Milestones | Goal (user story) | Proof gate (demo) | Retires risk | Design gate |
| --- | --- | --- | --- | --- | --- | --- |
| **A. Foundation** | 1 — Skeleton & traced proof | M0 | As a dev: `make demo` shows one traced request logged → audited in-tx; dev env reproducible | curl request → outbox+audit row, traced end-to-end; env up/down reproducible | dev loop, IDs/correlation, outbox-in-tx, audit | D004 ✓ + D007, STRUCTURE.md ✓ |
| **B. Identity core** | 2 — Directory & tenancy | M1 | As an admin: CRUD users/groups/attributes; tenants cannot see each other | two tenants isolated incl. RLS-bypass attempts; attribute schema versioned | tenancy model, directory schema, attribute schema, credentials | D008 ✓ + D007 |
| | **UX — Product & UX design** | UX | As a designer: wireframes for every user-facing page family APPROVED before their builds | walkthrough of approved wireframes (auth + self-service + console), user sign-off | UI/product/A11y risk | UX design doc(s) per family APPROVED |
| **C. Authentication** | 3 — AuthN engines | M2 | As a user: log in with passkey or password, MFA by tenant policy; OIDC apps log in | OIDC login round-trip w/ passkey+MFA; attribute collection during registration | OIDC OP, sessions, passkeys, MFA policy, federation | OIDC OP doc (small-libs ADR) |
| | 4 — Authorization | M3 | As an admin: grant roles; a decision is denied unless permitted; PDP-down ⇒ denied | RBAC allow/deny demo; attribute-level visibility; every decision audited | authz correctness, deny-closed, Check seam | authorization doc (AuthZEN seam ADR) |
| **D. Interop & product** | 5 — Interoperate | M4 | As an integrator: import legacy users + SCIM round-trip | import dry-run → live; `../Users` mapped read-back; outbound provisioned | SCIM/interop, importer mapping | SCIM mapping doc |
| | 6 — Console & API | M5 | As an admin: manage all of it in the UI with audit, integrate via SDK/webhook | admin completes user/group/role/attribute-schema flows in UI; SDK example runs | console/SDK/webhook contracts | console & API doc |
| **E. Assurance** | 7 — Assure | M6 | As an operator: evidence pack, DR drill, SLOs under load | compliance pack + DR drill + SLO met | production/compliance | — |

Cross-part dependency spine: **Part 1 → 2 → UX → 3 → 4 → 5 → 6 → 7** (M0 is the only hard
prerequisite; within-part parallelism per *Depends*; later re-ordering only by user decision —
logged in the design doc §8). **UX** is a design-first track: its pages are approved before
the M2/M5 builds that consume them (2.5, 5.1); it may start in parallel with Part 2.

---

## Part 1 — M0 FOUNDATION (skeleton & traced proof)

**Purpose**: repo + dev loop + one end-to-end traced request (log → outbox → audit in one tx)
and the component skeleton the architecture (**D007**) fills in.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 0.0 | Structure & extensibility blueprint re-aligned to the IAM platform: directory layout, dependency inventory (**small-libs policy**), SPI seams, conventions → `docs/STRUCTURE.md` | — | `docs/STRUCTURE.md` rewritten + **user-approved**; matches `asmita-structure` skill | [x] |
| 0.1 | Go workspace: `go.work` + `cmd/asmita` + `libs/evbus` (one `go.mod` per module) | 0.0 | every module `go build ./...` + `go vet ./...` clean; `libs/evbus` `Event`/`NewEvent` test green; `make check` runs build+vet+lint+boundary+test | [x] |
| 0.2 | Lint/format/pre-commit CI **+ module-boundary test (`go list` import-graph guard)** | 0.1 | golangci-lint + gofmt + boundary test run in CI; violations fail the build | [x] |
| 0.3 | Gateway skeleton (chi): routing, corr-id injection, health checks (incl. extended matrix) | 0.1 | gateway starts; `/healthz` + `/readyz` + `/health/details`; `X-Request-ID` injected, echoed, in every log line | [x] |
| 0.4 | Dev env: Postgres 16 + golang-migrate (embedded) + docker compose; per-schema migrations | 0.1 | `make dev` brings env up; migrate up → down → up reproducible per schema (**NATS out of compose** — added only when a consumer exists) | [x] |
| 0.5 | Distributed IDs (UUIDv7), correlation middleware, `slog` JSON logging, OTel export stub | 0.3, 0.4 | every log line carries uuidv7 + corr-id; OTel stub emits a span visible in the local collector | [x] |
| 0.6 | Outbox table + append-only audit in one module (proof): business write + outbox + audit row in ONE tx | 0.4, 0.5 | relay stub publishes with **`Nats-Msg-Id` = `event_id`** (or just inbox when no broker); redelivery deduped on `event_id`; audit row never mutated | [x] |
| 0.7 | Makefile dev loop + integration test proving traced request → outbox → audit row | 0.5, 0.6 | `make demo`: curl request → audited row, request traced; test green in CI | [x] |
| 0.8 | Rename repository to **Asmita** (plain ASCII — searchable; GitHub slug + every path/module reference) | 0.1 | repo shows Asmita; module-path decision (keep legacy import paths vs rename repo-wide) implemented; docs/scripts/remote/CI references updated; `make check` green; run **standalone** (no other in-flight tasks) | [x] |

**Proof gate**: curl request logged → outbox → audited row, traced; env reproducible; `make check` green.
**Parallel-safe**: {0.2, 0.3, 0.4, 0.5} after 0.1; {0.6, 0.7} in sequence after 0.5; 0.8 standalone.

---

## Part 2 — M1 IDENTITY & DIRECTORY (directory & tenancy)

**Purpose**: tenancy/isolation model, users/groups/attributes, credential hashing, admin CRUD.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 1.1 | Tenancy & isolation foundation: pooled `tenant_id`+`region` + Postgres RLS (`SET LOCAL`/`FORCE`/`NOBYPASSRLS`), schema-per-tenant escalation path (ADR in `docs/decisions/`) | M0.7 | RLS enforced even after a misused pooler `SET`; escalation design documented | [x] |
| 1.2 | Directory data model: users, groups, memberships, account lifecycle/status; migrations schema v1 | 1.1 | schema migrates up/down/up; model matches identity directory doc | [x] |
| 1.3 | Attribute schema: per-tenant declarative user-profile schema (validation, requiredness, sensitivity, read-only; `user_metadata` vs `app_metadata` trust split), versioned | 1.2 | schema versioned; listing + validation handled server-side as the only authority | [x] |
| 1.4 | Credentials: password hashing (argon2id via `golang.org/x/crypto`), never stored/logged in plaintext; per-tenant password policy | 1.2 | hash+verify tests; policy enforced; plaintext never in memory/logs beyond entry | [x] |
| 1.5 | Admin CRUD APIs (users/groups/attributes) through the gateway + contract interface; idempotency; audit on every mutation (in-tx) | 1.3, 1.4 | CRUD round-trip; replayed idempotency key returns same result; audit row per mutation | [x] |
| 1.6 | Isolation matrix tests: two tenants isolated on one deployment incl. RLS-bypass attempts | 1.1 | cross-tenant read/write fails in CI; bypass attempts denied | [x] |
| 1.7 | Events `iam.v1.user.created/updated/…` via outbox; consumers dedupe on `event_id` | 1.5 | events published in-tx; stub consumer dedupes on `event_id` | [x] |
| 1.8 | Backup + PITR continuity for the directory store — **moved to Part 7 (M6.2)**: infra/ops concern, not initial scope (user decision 2026-10-14); design `015-backup-pitr.md` retained | 1.2 | backup/restore rehearsed; RPO/RTO recorded | [-] |

**Proof gate**: two tenants isolated on one deployment (incl. RLS bypass attempts denied);
attribute schema versioned and validated; CRUD audited. **Human review gate**: directory data
model approved before Part 3.
**Parallel-safe**: {1.1, 1.4} early; {1.2, 1.3} chain; {1.6} after 1.1/1.2.

---

## UX — PRODUCT & UX DESIGN (wireframes & page families)

**Purpose**: design every user-facing surface (auth/user flows + admin console) as approved
wireframes *before* the builds that render them (2.5 authN flows, 5.1 admin console). No
page gets built on an unapproved wireframe. Design = wireframes + page inventory + flows,
produced with the **`ux-design`** skill (token contract first, WCAG 2.2 AA). Artifacts land
in `docs/designs/UX-*/NNN-*.md` and consolidate into the handoff spec
`docs/designs/UX-design/spec.md` (the project-level `DESIGN.md` token contract per page family
is generated as part of each page's design doc, not at the repo root).

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| UX.0 | Page inventory & IA: every page + route, mapped to owner (auth flow / self-service / console / operator / error) | — | inventory table approved; URL/route map complete; every existing M-task mapping audited | [x] |
| UX.1 | Design tokens & base components: colors, type, spacing, focus/a11y, layout shells | UX.0 | token spec + component inventory in `docs/designs/UX-design/`; matches small-libs/self-host aesthetic | [x] |
| UX.2 | Auth-flow wireframes: login, registration + attribute collection, passkey/MFA enrollment, recovery | UX.0, UX.1 | wireframes for each page approved; feeds 2.3, 2.4, 2.5 | [x] |
| UX.3 | Self-service wireframes: profile/attributes view-edit, sessions list/revoke, password change | UX.0, UX.1 | wireframes approved; feeds 2.5 | [x] |
| UX.4 | Console wireframes: users, groups, memberships, roles/permissions, attribute schema config, tenant settings/branding, provisioning (SCIM) + compliance, **operator/platform console** | UX.0, UX.1 | wireframes approved; feeds 5.1 + 5.5 | [x] |
| UX.5 | Audit viewer + error/empty/loading states: audit log UI, 403/404, empty tables | UX.0 | wireframes + states approved; feeds 5.1 | [x] |
| UX.6 | Handoff spec: consolidated wireframe set + interaction notes, reviewable as one doc | UX.2, UX.3, UX.4, UX.5 | `docs/designs/UX-design/spec.md` created (design `028` APPROVED 2026-10-21); added to `ENTRY_POINTS`; build tasks in 2.5/5.1 blocked until then | [x] |

> **UX.1 amended 2026-10-26** — design `020d` (Apple-standard palette + Liquid Glass material)
> `APPROVED`; **no new row** (020d §8 Q4: amend UX.1 in place). It re-points the `020a` ramp/radii/
> semantics, adds the `--a-glass-*` material tokens + the ≥48rem sticky-glass header, and lands the
> `libs/ui` T13/T14/T17 contracts. Research: `docs/research/2026-10-25-technical-apple-theme-liquid-glass.md`.

**Proof gate**: user walks the approved wireframe set (auth + self-service + console + audit +
errors) — the handoff spec is the "design done" signal for 2.5 and 5.1.
**Parallel-safe**: {UX.0, UX.1} in sequence first (foundation), then {UX.2, UX.3, UX.4, UX.5}
in parallel after UX.1; UX.6 last. Design-first track alongside Part 2; UI builds in Part 3
(2.5) and Part 6 (5.1) depend on UX.6.

---

## Part 3 — M2 AUTHENTICATION (authN engines)

**Purpose**: OIDC OP, sessions/tokens, passkeys, TOTP + MFA policy, registration/login flows
with attribute collection, SAML-SP.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 2.1 | OIDC OP core: authorize/token/userinfo, authorization code + PKCE, refresh; conformance target (OIDC) | M1 | OIDC login round-trip against a test client; token defaults secure (aud/iss/exp, no HS\* blindly) | [x] |
| 2.2 | Sessions & tokens: short-lived access, expiring refresh, revocation, all-sessions logout | 2.1 | sessions listable/revocable; refresh rotation enforced | [x] |
| 2.3 | Passkeys/WebAuthn (small lib or stdlib-assist): enrollment + login, resident keys | 2.1 | enroll → login round-trip; recovery path | [x] |
| 2.4 | TOTP MFA (legacy fallback) + per-tenant MFA policy (off/required) | 2.1 | policy enforced; TOTP verify + backup codes | [x] |
| 2.5 | Registration / login / account flows incl. **attribute collection** (the secondary-forms surface): render contract consumed by our own UI, server-side validation as the only authority | UX.6, 1.3, 2.2 | flows collect profile attributes per schema; validation rejections are server-side and safe | [x] |
| 2.6 | Federation: SAML-SP login (small lib, patch vigilance) | 2.1 | IdP-initiated + SP-initiated flows; metdata exchange fixtures | [x] |
| 2.7 | Session & authentication audit events + PII boundary (authN events never expose secrets) | 2.2 | events audited in-tx; no token material in logs/audit | [x] |
| 2.8 | Token/JWKS security review: rotation drill, key storage, key-id handling | 2.1 | JWKS rotation exercised; no hardcoded keys in repo/docs | [x] |

**Proof gate**: OIDC login round-trip with passkey + MFA by tenant policy; registration collects
attributes per schema; SAML-SP fixture passes. **Human review gate**: OIDC OP design approved
before Part 4 (small-libs ADR for the OIDC library).
**Parallel-safe**: {2.3, 2.4} after 2.1; {2.6, 2.8} after 2.1; 2.5 after 1.3.

---

## Part 4 — M3 AUTHORIZATION (authorization)

**Purpose**: RBAC permission catalog, AuthZEN-shaped `Check` seam, deny-closed PEP, decision audit.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 3.1 | Permission catalog: roles, permissions, assignments (relational, in Postgres), tenant-scoped; RBAC management APIs | M2 | roles assignable; CRUD audited; catalog tenant-scoped | [x] |
| 3.2 | Check seam: narrow `Check(ctx, principal, action, resource)` interface + registry + default PG-backed PDP; cache w/ TTL + timeout ⇒ deny; SpiceDB/OpenFGA deferred (ADR) | 3.1 | all checks deny on timeout; cache invalidation test | [x] |
| 3.3 | PEP at the gateway for **admin** endpoints (Q-U2(a) — admin-only; no citizen API exists); deny-closed default | 3.2 | PEP in all data paths; PDP-down ⇒ denied shown live | [x] |
| 3.4 | Attribute-level visibility: sensitive/full-control attributes render only per policy (user-editable vs admin-only vs access-impacting) | 3.2, 1.3 | unauthorized caller gets redacted/excluded attribute; authorized sees it | [x] |
| 3.5 | Decision audit: every allow/deny logged with principal, resource, action, policy version | 3.2 | audit shows allow/deny w/ policy version; replay safe | [x] |

**Proof gate**: release/action decision gated by RBAC in a live demo; deny path proves data never
returned; PDP-down ⇒ denied; every decision audited. **Human review gate**: authZ design approved
(authZEN seam ADR).
**Parallel-safe**: {3.4, 3.5} after 3.2.

---

## Part 5 — M4 INTEROPERABILITY (interoperate)

**Purpose**: SCIM 2.0 (v1.1 parity), inbound/outbound provisioning, legacy importers.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 4.1 | SCIM 2.0 service: `/Users`, `/Groups`, `/Schemas`, `/ServiceProviderConfig`, `/ResourceTypes`, `/Bulk` (RFC 7643/7644) | M3 | conformance fixtures green; endpoints validate against schemas | [ ] |
| 4.2 | Schema-driven attribute mapping: identity attribute schema ↔ SCIM attrs; custom schema extensions per tenant | 1.3, 4.1 | mapping generated from schema; round-trip test | [ ] |
| 4.3 | Inbound import jobs: chunked, resumable, dry-run first, audited | 4.2 | kill → resume at chunk boundary; dry-run writes nothing | [ ] |
| 4.4 | Outbound provisioning: idempotent upsert by `externalId`; webhook on failure | 4.2 | re-run creates no duplicates; failure fires webhook + audit entry | [ ] |
| 4.5 | Legacy importers via Mapper SPI: ZITADEL, Keycloak, Kratos, Casdoor | 4.2 | at least one importer runs dry-run → live against fixture data | [ ] |
| 4.6 | Sync history + reconciliation (diff report source ↔ destination) | 4.3, 4.4 | diff lists added/changed/missing; stored in sync history | [ ] |

**Proof gate**: import from one legacy system (dry-run → live) and SCIM round-trip; `/Users`
read-back mapped; outbound provisioned to mock target; failure paths logged.
**Parallel-safe**: {4.3, 4.4, 4.5} after 4.2.

---

## Part 6 — M5 ADMIN CONSOLE & API (console & API)

**Purpose**: admin console over the M1/M3 surfaces, OpenAPI contracts + SDKs, webhooks, self-serve onboarding.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 5.1 | Admin console: users, groups, roles/permissions, attribute-schema config, tenant settings (+ **branding/custom-CSS**), audit viewer, **provisioning (SCIM) + compliance consoles** | UX.6, M4 | admin completes the flows in the UI; audit viewer shows every mutation; SCIM + compliance consoles render | [ ] |
| 5.2 | OpenAPI contracts for admin APIs + client SDK generation + getting-started docs/examples | 1.5 | SDK generated from contract; example app runs against dev env | [ ] |
| 5.3 | Webhooks + retries + dedupe (outbox-backed, `event_id` de-dupe) | 0.6 | delivery retried w/ backoff; duplicate suppressed by `event_id` | [ ] |
| 5.4 | Self-serve tenant onboarding: provision tenant → RLS policies → seeds in one audited call | 1.1 | provision → usable tenant; everything audited | [ ] |
| 5.5 | **Operator console** (`ops.{host}/platform/*`, own origin; UX.0/`019` Family E): tenant list/detail, create-tenant (onboarding), platform health, platform audit; separate operator identity | UX.6, 5.4 | operator completes tenant list/detail + onboarding in the UI; platform health + audit render; never reachable from a tenant session | [ ] |

**Proof gate**: an admin manages a tenant's users/groups/roles/attribute schema in the UI and
sees it in the audit log — through console and SDK; an operator manages tenants across the
platform in the `ops` console (added 2026-10-16, approved UX.0 Q10).
**Parallel-safe**: {5.2, 5.3, 5.4, 5.5} after their deps; 5.1 tracks all.

---

## Part 7 — M6 ASSURANCE (assure)

**Purpose**: compliance evidence, DR, load, security, observability, release automation.

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| 6.1 | Compliance & audit export API; NIST 800-63-4 + ASVS 5.0 + GDPR-aligned retention mapping; evidence bundle | M5 | evidence bundle produced; export API demonstrated | [ ] |
| 6.2 | DR runbook + drills (regional failover, PITR restore) — **absorbs the deferred M1.8 directory-store backup + PITR baseline** (design `015-backup-pitr.md`), extending it to prod posture: RPO ≤ 5 min / RTO ≤ 30 min | M5 | drill executed end-to-end; measured RPO/RTO recorded | [ ] |
| 6.3 | Load/perf: authn p99, `Check` latency with cache; circuit breakers / bulkheads tuned | M5 | p99 targets met; breaker thresholds documented from results | [ ] |
| 6.4 | Security hardening: OWASP in CI, JWKS rotation drill, secret scanning, no-secrets-in-repo audit | 6.3 | findings triaged; OWASP checks green; no secrets in repo | [ ] |
| 6.5 | Observability dashboards + SLOs finalized; error-budget alerting; release automation | 6.4 | dashboards live; SLO alerts fire in test; release pipeline automated | [ ] |

**Proof gate**: compliance pack + DR drill report; failover runbook executed end-to-end; SLOs met
under load; assessment-ready evidence bundle produced.

---

## Global cross-cutting tasks

Tasks that span parts and are consumed by several milestones (design `docs/designs/00-global/`).

| # | Task | Depends | Done when | Status |
|---|------|---------|-----------|--------|
| G1 | Tenant configuration & compliance model (`00-global/017`): `libs/tenantconfig` registry + profiles, `directory.tenant_config` (+`tenant_config_history`, outbox `iam.v1.tenant_config.updated`), `directory/contract.ConfigReader`, `cmd/asmita` resolution middleware + cache; **authn wired to `Effective` (D4-A unification)** | M1.1 | `017` §9 tests green + `make check`/`make test-integration`; first consumer (authn token policy) reads `Effective`, `access_token_format` enforced; `016`/`017` docs reconciled | [x] |
| G2 | AI-native repository surface (`00-global/027`): reconcile the docs/agent surface against the blueprint's reference structure — root `ARCHITECTURE.md`, `docs/index.md` (one authority per kind + §4.1 reconciliation), `docs/architecture/` (5 entry-point docs), `security/threat-model.md` (consolidated catalog owner-links the existing vectors), `scripts/check-docs-links.sh` guard wired into `make check` | — | `027` §9 tests green + `make docs-links`/`make check`; no duplicate authority (every new doc points at its owner); checker fails on a dangling/placeholder/missing entry point and passes for declared-but-uncreated paths; §10 verify record | [x] |

**Proof gate (G1)**: a tenant's effective config resolves fail-closed across layers (defaults ⊂ profile ⊂
tenant ⊂ client); a config write is atomic (config + history + outbox + audit, one tx); authn token
policy reads `Effective` and enforces `access_token_format`.
**Parallel-safe**: after M1.1; must land **before** M2.1's policy enforcement.

**Proof gate (G2)**: every entry point exists and every path reference resolves (`make docs-links`),
`make check` is green with the new target wired in, and no new doc is a second authority — each
points at the owner it cites. **Parallel-safe**: `—` (docs/script only; no module or schema change).

---

## Sequencing & delivery rules

Enforced by the `asmita-structure` skill and checked at every task closeout:

- One `go.mod` per bounded-context module + per shared lib, glued by `go.work` (`go.work` is a
  committed architectural artifact, not a convenience).
- **Module boundaries are law**: no module imports another module's code; integration = contract
  interfaces (in-process, consumer-defined) or versioned events — enforced by the CI boundary test.
- One owner per data store (schema-per-module today → own database on extraction, D007); never
  read another module's tables; no cross-schema FK/JOIN.
- DB change + outbox insert happen in ONE local transaction; outbox rows written in-tx; relay
  publishes with `Nats-Msg-Id` = `event_id` **when a broker exists** (none today — NATS only
  when a consumer requires it, per research); delivery at-least-once; consumers dedupe on `event_id`.
- **Audit is append-only**: an audit row is written in the same tx as the mutation and never updated.
- Gateway owns correlation (`X-Request-ID)`; services log and store it; audit appends every envelope.
- Events are the contract — never call another module's data store.
- M0 is the only hard prerequisite; later re-ordering only by user decision (logged in design §8).
- Every milestone ends with: docs updated, tests green, Makefile target runs cleanly.

## Definitions of Done (global, per part)

- [ ] All tasks in the part checked `[x]` here **and** issues closed on GitHub
- [ ] Part design docs in `docs/designs/` are `APPROVED`; counter-questions logged
- [ ] Proof gate demonstrated (demo-able to a human, approved by the user)
- [ ] CI green: build, lint, boundary test, unit + integration (`make check`)
- [ ] Docs updated; audit/event contracts versioned; no secrets in the repo