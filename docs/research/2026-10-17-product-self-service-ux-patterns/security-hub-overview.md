# Axis 1 — Account overview / security hub (B1)

## Findings

Every major provider structures its account center around a **hub that leads with state, not
controls** — a summary of "what security is switched on" rendered above the editable panels. Google
routes the account centre through a *Security Checkup* and a consolidated security page that lists
sign-in methods, devices, and third-party access as status rows
([Google Account — Security](https://myaccount.google.com/security), accessed 2026-10-17,
confidence: High, tier: Primary); Microsoft's account dashboard surfaces "Sign-in options" and
"Security" as the primary tiles before any editing
([Microsoft Account — Security](https://account.microsoft.com/security), accessed 2026-10-17,
confidence: Medium, tier: Primary); GitHub's settings sidebar groups **Security** (password &
authentication, sessions, 2FA, security log) separately from profile/account settings
([GitHub Docs — Keeping your account and data secure](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure),
accessed 2026-10-17, confidence: High, tier: Primary). Okta's end-user dashboard is the platform
expression of the same idea — a landing surface from which the user manages their Okta account and
security, with app access and account management exposed as top-level affordances
([Okta — End-User Dashboard](https://help.okta.com/eu/en-us/Content/Topics/end-user/dashboard-overview.htm),
accessed 2026-10-17, confidence: Medium, tier: Primary). Keycloak's Account Console organises the
same content as **Account security / Signing in / Device activity / Applications / Groups** — a flat,
task-grouped nav rather than a settings dumping ground
([Red Hat — Keycloak Account Console](https://docs.redhat.com/en/documentation/red_hat_build_of_keycloak/26.4/html/server_administration_guide/account-service),
accessed 2026-10-17, confidence: High, tier: Primary).

The cross-provider pattern is a **status summary strip** ("password set · MFA on · 2 passkeys ·
3 active sessions") that reads as a health check, then deeper per-area panels. This is exactly the
principle `019` already fixed for Asmita: *"Show state before controls (a summary strip 'MFA on · 3
active sessions', then controls, then a clearly separated danger zone)"* and *"Security is its own
group"* (`docs/designs/UX-design/019-page-inventory-and-ia.md` §3.2, internal Primary). The
patterns catalogue generalises the same anatomy — a settings page with a **Settings Navigation**, a
**General** group, a **Security** group (password, 2FA, sessions, connected accounts), and a
**Danger Zone**, each with per-section save and feedback
([UX Patterns — Account Settings](https://uxpatterns.dev/patterns/authentication/account-settings),
accessed 2026-10-17, confidence: Medium, tier: Established). It also names the failure modes Asmita
must avoid: *information overload*, *sensitive operations without re-authentication*, *destructive
action without confirmation*, and *stale save states* (same source).

For Asmita's B1 the evidence supports a **hub that is a summary and a set of entry points**, not a
second form: each summary row (password, passkeys, authenticator app, backup codes, sessions,
connected apps) shows current status + last-changed/last-used metadata and links to its dedicated
page (B3–B9); the danger zone is visibly separated and linked to B10. The hub should also be the
landing page after sign-in for the account area (`019` — "Overview (security hub)" is first in the
account nav).

> Conflicts noted: Google/Microsoft do not publish a normative "hub anatomy" spec; their layout is
> observed product behaviour, so the shape is Established rather than Primary-as-spec.
> Gaps: no vendor publishes an accessibility contract for the hub specifically; WCAG criteria apply
> per component (see axis 9).
