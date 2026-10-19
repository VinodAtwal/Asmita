# Axis 6 — Sessions & devices (B8)

## Findings

The established pattern is a **table/list of active sessions** (device, approximate location if
available, first/last activity, current-session marker) with a **per-row revoke** and a **revoke
all other sessions** action. Google's "see devices with account access" shows devices and sessions,
labels the **current** session, shows **last activity time**, exposes an **"Signed out"** indicator
for recently revoked sessions, and offers per-session **sign out**
([Google — See devices with account access](https://support.google.com/accounts/answer/13533394),
accessed 2026-10-17, confidence: High, tier: Primary). GitHub separates **web sessions** from
**mobile/other sessions**, provides a **"See more"** disclosure for metadata, and a **Revoke**
per row ([GitHub Docs — Viewing and managing your sessions](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/viewing-and-managing-your-sessions),
accessed 2026-10-17, confidence: High, tier: Primary). Nextcloud's *manage connected browsers and
devices* lists device passwords with **last activity** and a **trash/revoke** control
([Nextcloud — Manage connected browsers and devices](https://docs.nextcloud.com/server/latest/user_manual/en/session_management.html),
accessed 2026-10-17, confidence: Medium, tier: Primary). Auth0 offers a monitoring "sessions"
surface with revoke semantics tied to its session/token model
([Auth0 — Sessions](https://auth0.com/docs/manage-users/sessions), accessed 2026-10-17,
confidence: Medium, tier: Primary).

Security constraints that govern the copy:

- NIST SP 800-63B-4 recommends **short-lived session secrets** and **re-authentication** for
  sensitive changes; a session list is therefore a monitoring affordance, not a long-lived
  credential ([NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html), accessed
  2026-10-17, confidence: High, tier: Primary).
- **Revoking the current session** must sign the user out — a distinct, clearly-labelled action
  ("Sign out this device") from "revoke other sessions". Google's *"Signed out"* row state is the
  graceful treatment after revocation.

UX specifics for Asmita:

1. **Mark the current session** ("This device") and never let the user revoke it without an
   explicit, separate confirmation that states they will be signed out.
2. **"Revoke all other sessions"** is the high-value bulk action (matches "all-sessions logout" in
   `M2.2`).
3. **Columns:** device/browser (from User-Agent, truncated), last active (relative + absolute),
   created, coarse location **only if policy allows** (PII boundary — STRUCTURE rule 7).
4. **Empty/edge states:** no other sessions → encourage revocation after password change; revoked
   rows may show a transient "signed out" chip.
5. **Bulk vs per-row** both need confirmation; per-row can be a lightweight dialog, bulk a
   stronger confirm (axis 9).

> Conflicts noted: Google is somewhat prescriptive about location; other vendors omit it. Asmita
> should default to **no location** and make it policy-gated (privacy-by-default).
> Gaps: no vendor documents accessibility of the sessions table; treat as a standard data table
> with a caption and scoped headers.
