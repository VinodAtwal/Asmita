# Axis 7 — Connected apps / OIDC grants (B9)

## Findings

This is the weakest-instrumented surface across vendors, and the academic evidence explains why.
The canonical UI is a **list of apps** the user has authorised (app name, logo, scopes/access
granted, when authorised, last used) with a **Revoke / Remove access** action:

- **Google** lists *"Third-party apps & services"* with account access, shows the granted scopes,
  and offers **Remove access**; it also documents that changing a password does not always revoke
  app access — revocation is explicit
  ([Google — Third-party apps & services](https://support.google.com/accounts/answer/3466521),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Google Workspace** explains how authorised access works and that admins/users can revoke per
  app ([Google Workspace — Control access to apps](https://support.google.com/a/answer/7281227),
  accessed 2026-10-17, confidence: Medium, tier: Primary).
- **GitHub** lists authorised OAuth apps with **Revoke** (and org/app distinctions)
  ([GitHub Docs — Authorizing OAuth apps](https://docs.github.com/en/apps/oauth-apps/using-oauth-apps/authorizing-oauth-apps),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Zoho** documents revoking/removing a connected app
  ([Zoho — Revoke access to a third-party app](https://www.zoho.com/accounts/help/third-party-apps.html),
  accessed 2026-10-17, confidence: Medium, tier: Primary).
- Fundamentally, revocation maps to **OAuth 2.0 token revocation (RFC 7009)** for the token side;
  the UI is the user-facing control over grants
  ([RFC 7009](https://datatracker.ietf.org/doc/html/rfc7009), accessed 2026-10-17, confidence:
  High, tier: Primary). Asmita's OIDC grant/consent model is `016` (OIDC OP core).

The **research study** by Balash et al. (USENIX/SOUPS-lineage) is the strongest source on *what
users want here*: users are largely unaware of OAuth grants; current permission views are
**all-or-nothing**; users **want recent-access tracking**, automatic revocation of **unused**
grants, and more granular permission controls
([Balash et al., "…OAuth permissions…"](https://www.usenix.org/conference/soups2019/presentation/balash),
accessed 2026-10-17, confidence: Medium, tier: Primary). This directly justifies two Asmita
design choices: show **last-used / last-active** per grant, and consider a **policy-driven
auto-revoke of dormant grants** (a directory/authn policy, surfaced in the UI as read-only
context).

UX specifics for Asmita:

1. **Card/row per app:** name, scopes in plain language (grouped, not raw scope strings),
   authorised date, last used (if known), **Revoke access**.
2. **Group scopes** ("Sign you in", "Read your profile", "Manage your data") rather than dumping
   scope IDs — the study's "all-or-nothing" criticism is partly a presentation failure.
3. **Revoking** should state consequences: *"The app will need to ask for access again; it may
   lose data it manages for you."*
4. **Empty state** for users with no grants; **no PII** in the list beyond app metadata.
5. **Tie to B8:** revoking a grant often should not touch sessions, but revoking sessions should
   optionally revoke grants — surface the relationship in copy, not silently.

> Conflicts noted: Google shows scopes in a fairly raw form; the academic evidence says group and
> explain. Asmita should explain.
> Gaps: last-used tracking requires the authn module to record per-grant usage — a build
> dependency (flag for UX.3/2.x), not just a UI concern.
