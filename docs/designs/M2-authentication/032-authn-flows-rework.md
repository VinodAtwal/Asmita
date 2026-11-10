# 032 — AuthN flows & MFA rework (M2.4 + M2.5, reopened) — umbrella index

> **Part:** 3 — AuthN engines (M2)
> **Tasks:** M2.4 `[~]`, M2.5 `[~]` (reopened 2026-10-22)
> **Status:** `APPROVED` (2026-10-22 — user approval in chat; umbrella index only — each child is still approved separately)
> **Owner module:** `modules/authn` (+ `modules/directory` for `032a`, `libs/ui` for `032b`)
> **Research:** `docs/research/2026-10-22-technical-authn-credential-mfa-seams.md` (axes 1–4, R1–R4)
> **Supersedes / reconciles:** `029` (registration/login/account flows) and `030` (TOTP MFA) — both are stale
>   relative to the reopen; their still-valid content is referenced by the children, and each child states
>   which `029`/`030` decisions it carries forward or amends. Neither `029` nor `030` may be built from as-is.
> **HTML companion:** `032-authn-flows-rework.html`

## 0. Why we're building this (preamble — required)

**Problem statement.** M2.4 (TOTP MFA) and M2.5 (registration / login / account flows) were ticked
`[x]` but the rows' own *Done when* is unmet and the Part 3 proof gate is undemonstrable:
`modules/authn/internal/mfa` is a dead package (no importer; `FromEffective` hardcodes
`Required: false`; no `mfa.*` tenant-config key exists); `internal/flows` has zero test files and
`register`/`consent`/`recover`/`reauth`/`logout`/`account` return `501 not_implemented`; `loginSubmit`
authorizes a **fixed seed subject** (`modules/authn/internal/flows/handler.go:131` TODO); the `/login`
route is unreachable in production posture (the mount dispatches it to Flows only when the login
*stub* is mounted); migration `000004_mfa` violates STRUCTURE rules 4/8/11 (no `IF NOT EXISTS`,
`uuid` tenant_id, no RLS, no region, no grants) so its own store queries cannot even run. On top of
that, the seams the flows need do not exist: authn cannot verify a password or resolve an identifier
across the module boundary (the directory's credential/identifier/attribute stores are `internal/`),
`flows.AttrSchema` has no implementation, and `authn.Deps.Claims` is never wired by `cmd/asmita`.

**Value.** This rework makes the authentication part real: a user can sign in with a password or
passkey against directory-owned credentials, MFA is enforced by tenant policy, registration collects
attributes per the tenant's schema with server-side validation as the only authority, and every
authN event is audited in-tx — which is exactly Part 3's user story and its proof gate ("OIDC login
round-trip with passkey + MFA by tenant policy; registration collects attributes per schema").

**Criticality & priority.** Blast radius if left as-is: the OP accepts logins that authenticate a
seed impostor, and M2.7 (session & authentication audit events) would audit events derived from
stubs — a correctness and security defect at the core of an IAM platform. Priority: this is the
blocking spine for M2.7 → M2.8 → Part 4 (M3 needs real authenticated principals). Task ids:
**M2.5** (*Depends* UX.6, 1.3, 2.2 → *Done when* "flows collect profile attributes per schema;
validation rejections are server-side and safe") and **M2.4** (*Depends* 2.1 → *Done when* "policy
enforced; TOTP verify + backup codes"). User decision (2026-10-22): finish M2.4 + M2.5 first, then
M2.7 → M2.8; the directory owns credentials + identifiers (two new `directory/contract` seams).

## 1. Why a split (sub-designs)

The reopened work spans several bounded concerns with independent approval points (STRUCTURE +
AGENTS.md split rule): a cross-module seam change in `modules/directory`, a new shared `libs/ui`
module, the auth-flow step machine, MFA, and registration/self-service. One monolithic doc would
mix an approved-today seam with a design still open. Each child is independently grillable,
approvable, implementable, and verifiable, and lands as its own shippable slice.

## 2. Slice map (each child = one independently shippable slice)

| Child | Slice | Bounded concern | Consumes / unblocks |
| --- | --- | --- | --- |
| [`032a-identity-seams.md`](032a-identity-seams.md) | **S1a** | `directory/contract` seams: `CredentialVerifier` + `IdentifierResolver` (uniform error, timing-equalized inside the directory) | unblocks `032c`; research axis 1 |
| [`032b-ui-foundation.md`](032b-ui-foundation.md) | **S1b** | `libs/ui` (design tokens, `a-*` components, layout shells) + the `020b`/`020c` amendments A1/A3/A4/F4 | unblocks the HTML render contract of `032c`/`032e`; UX.1 |
| [`032c-signin.md`](032c-signin.md) (**after 032a + 032b**) | **S2 — built + verified 2026-10-29** | sign-in step machine A1→A2→(A4)→A5, `/login` mount-gate fix, real credential verification, PRG, stored destination | unblocks `032d`/`032e`; research axis 3 |
| `032d-mfa.md` (**after 032c**) | **S3** | TOTP + backup codes, corrected `000004` migration, `mfa.*` policy keys, A4/A9/A10 | M2.4 *Done when*; research axis 2 |
| [`033-session-bootstrap.md`](033-session-bootstrap.md) (**sibling slice, before `032e`** — user 2026-11-04) | **S3.5** | browser-session cookie at all four completion points + resolver, account surface (B1/B6/B7), `POST /reauth` step-up, `/logout`, remember-device | unblocks `032e` (the account pages it extends) and M2.7 (real session events); delivers the `032d` carry-forwards B6/B7 |
| `032e-registration-selfservice.md` (**after 032c**) | **S4** | registration + attribute collection (A6/A7), self-service (A11–A16, B1–B10), `AttributeSchemaReader`/`UserWriter` seams | M2.5 *Done when*; research axis 4 |

Ordering constraint: **S1a and S1b are parallel-safe** (different modules); S2 needs both; S3 and S4
need S2. **S3.5 (`033`) sits between S3 and S4** — it delivers the session cookie the account pages
need and the `032d` carry-forwards (B6/B7), so `032e` extends a working surface instead of building
one. Only the user may re-order.

## 3. Shared decisions (normative across all children — not re-litigated)

- **D-S1 — directory owns credentials + identifiers** (user decision 2026-10-22): the two new seams
  live in `modules/directory/contract`; the MFA TOTP secret stays in `authn.totp_secrets` (an authN
  factor, not identity data).
- **D-S2 — uniform credential outcome**: every password failure (unknown identifier, wrong password,
  disabled/deleted user, no password credential) is one error value; the equalization work happens
  **inside** the directory implementation (research R1.1/R1.2) so a caller cannot learn the branch.
- **D-S3 — step state is server-side on `authn.auth_requests`** (additive columns), never a cookie;
  the stored destination is the existing `redirect_uri` (already validated against the client's
  registered URIs) — never an echoed `next=` (research R3.1/R3.2).
- **D-S4 — every policy decision reads `tenantconfig.Effective`** (G1/D4-A unification), registered
  through `libs/tenantconfig` the way `token.RegisterConfig` and the webauthn policy already are.
- **D-S5 — `000004_mfa` is rewritten in place** (same version, corrected shape) before M2.4 ships:
  text `tenant_id` + `CHECK`, `region`, `ENABLE`+`FORCE` RLS, tenant policy, grants, `IF NOT EXISTS`
  (research R4.1/R4.2; STRUCTURE rules 4/8/11). No consumer ever saw the old shape.
- **D-S6 — research is the cited authority**: `docs/research/2026-10-22-technical-authn-credential-mfa-seams.md`
  (findings F1.1–F4.4, recommendations R1–R4); upstream evidence from `.refs/zitadel`, `.refs/keycloak`,
  `.refs/kratos`.

## 4. Scope guard rails

- **Not in this umbrella**: rate-limit/lockout policy keys (S2 open question, not S1a); keystore
  "one active key" invariant (`016` §13 #17, M2.8); the `app_metadata` index (`031` §11.6, directory
  perf task); `authn.Deps.Claims` real wiring (owned by the child that first consumes claims).
- **Nothing here is code before approval**: each child needs its own user approval; `032a` is
  presented first.

## 5. Counter-questions (umbrella-level)

None outstanding — the umbrella restates decisions the user already made (reopen order, seam
ownership) and defers per-child questions to each child's §8.

## 6. Status

`APPROVED` (2026-10-22 — user approval in chat). Index only: approval of this umbrella is **not**
a build gate; each child is approved separately. `029`/`030` stay untouched until their
reconciling child is approved, then get a pointer note to `032`.
