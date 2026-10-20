# 004 — WebAuthn RP IDs are subdomain-per-tenant

- **Status**: accepted (M2.3) <!-- proposed · accepted · superseded -->
- **Date**: 2026-10-20
- **Owners**: M2.3 passkeys design (`docs/designs/M2-authentication/026`, `026a`)
- **Related**: `docs/STRUCTURE.md` §5 (dep `go-webauthn`); `docs/designs/M2-authentication/016-oidc-op-core.md` §3 D1 option B / §7.5 (issuer modes); `docs/research/2026-10-20-technical-webauthn-passkeys.md` §4; `docs/decisions/001-schema-per-tenant-escalation.md`

## Context

WebAuthn scopes every ceremony and every credential to a **Relying Party ID (RP ID)** that is a
**bare hostname**: paths and ports play no part in the ceremony, and the RP ID must equal or be a
registrable-domain suffix of the calling origin (W3C WebAuthn L2/L3 §5.1.3, §5.2.1).

Asmita's shipped issuer is `path` mode: **one host** (`id.example.com`) serves **many tenants** at
`/t/{tenant}` (`016` §3 D1, §7.5). Under a single shared RP ID this has two consequences that no
server-side check can fully repair:

1. A credential registered for tenant **A** is, structurally, a credential for the shared RP ID and
   is exercisable at tenant **B**'s origin (same RP ID, same host).
2. A WebAuthn authenticator stores **one discoverable credential per user handle per RP ID**. A user
   who is a member of two tenants can therefore have one tenant's discoverable passkey **silently
   overwritten** by the other tenant's registration — the user loses the first credential with no
   error, and re-registration cannot be distinguished from tampering after the fact.

The W3C project states plainly that "multiple independent applications on one host" is **not a
supported deployment pattern** and directs implementers to a federation protocol instead
([w3c/webauthn #2457](https://github.com/w3c/webauthn/issues/2457)). Asmita's own research reached the
same conclusion (research §4): the only way to make per-tenant credential scoping a **cryptographic**
property is to give each tenant its own RP ID, i.e. its own hostname.

`016` already implements subdomain mode: `issuer.New(base, mode, insecure)` accepts
`AUTHN_ISSUER_MODE=subdomain`, resolves the slug from the leftmost host label, builds the issuer as
`https://{slug}.{host}`, and the gateway registers `/*` (host-routed) instead of `/t/{tenant}/*`. So
adopting subdomain RP IDs is a **configuration/wiring** change, not a rewrite.

## Decision

1. **RP ID = `{slug}.{host}`**, origin = `https://{slug}.{host}`, where `{host}` is the host of
   `AUTHN_ISSUER_BASE` and `{slug}` is the tenant's verified slug. Each tenant thus has a distinct,
   cryptographically isolated WebAuthn scope. (`026a`.)
2. **Tenants are served on subdomains** when WebAuthn is used: the deployment selects
   `AUTHN_ISSUER_MODE=subdomain`. This is the R1 option chosen by the user (2026-10-20).
3. **WebAuthn is deny-closed in path mode.** A deployment that keeps `path` mode (or whose base host
   is not a registrable domain — `localhost`, an IP, a bare TLD) gets **no** WebAuthn: `/webauthn/*`
   returns `404` and the login surface offers no passkey affordance. A `localhost` **dev-only**
   single-RP override (`AUTHN_WEBAUTHN_DEV_RPID`, honoured only when `AUTHN_INSECURE=true`) preserves
   the local dev loop without weakening production.
4. **Uniqueness follows the scope**: credentials are unique per `(rp_id, credential_id)`; a user
   handle is unique per `(rp_id, user_id)` and per `(rp_id, handle)`. (`026b`.)
5. **Deployment prerequisites are an ops deliverable**, not part of M2.3's build: wildcard DNS
   `*.{host}`, wildcard TLS for `*.{host}`, host-based tenant resolution (already implemented), and
   domain registration protection against subdomain takeover. Destination milestone is an ops/deploy
   milestone (recommended: adjacent to `M6.2`); **the user owns that ordering**.

## Consequences

- (+) Tenant isolation for passkeys becomes a **cryptographic** property: the browser/authenticator
  itself refuses to exercise a credential outside its RP ID. The cross-tenant overwrite class is
  removed, not mitigated.
- (+) Reuses `016`'s existing subdomain mode; no issuer rewrite; path mode remains fully supported for
  non-WebAuthn deployments.
- (+) `026b`'s scoping key (`rp_id`) is meaningful and the store partitions cleanly.
- (+) Forward-compatible with per-tenant RP display names (branding, UX.1 seam).
- (−) Passkeys are **unusable** without wildcard DNS + wildcard TLS. Accepted by the user as R1; the
  code fails closed and says so.
- (−) Wildcard TLS introduces a **subdomain-takeover** surface (a dangling DNS record could let an
  attacker control `{slug}.{host}` and share the RP ID). Mitigated operationally: wildcard DNS plus
  registration protection and DNS hygiene are deployment controls documented in the runbook.
- (−) Multi-tenant SaaS deployments that intentionally share one hostname cannot enable passkeys;
  documented as a supported limitation.

## Alternatives considered

- **R2 — shared RP ID + server-side invariants** (rejected by user): keep `path` mode, one RP ID, and
  defend tenancy with five hand-maintained invariants (bind the challenge to `tenant_id+user_id+rp_id`;
  enforce global credential-ID uniqueness; resolve discoverable logins to exactly one account and
  reject cross-tenant combos; audit the tenant per ceremony; never show a per-tenant RP name). This
  needs no wildcard infra, but tenancy becomes an **application** invariant rather than a
  cryptographic one, and it **cannot** prevent the authenticator-level discoverable overwrite — the
  failure is in the user agent/authenticator, below the server. Rejected as strictly weaker.
- **One host with per-tenant ports** (rejected): ports are irrelevant to the WebAuthn ceremony; it is
  the same shared-RP-ID problem.
- **Self-implementing a WebAuthn layer that ignores RP IDs** (rejected): not conformant; browsers
  enforce the RP ID check regardless of the server.
- **Defer the decision** (rejected): the RP ID is baked into every credential at registration, so the
  choice cannot be changed for existing credentials without losing them — it must precede any code.
