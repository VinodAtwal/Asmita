# Axis 3 — Password change (B3)

## Findings

The normative rules for password *content* are settled by NIST SP 800-63B-4 (final,
2025-07-15). The relevant requirements for a change screen:

- **No composition rules** and **no periodic rotation**; require a minimum length (≥ 8 for a
  memorised secret, and if it is the only factor, verifiers SHOULD require ≥ 15) and check new
  passwords against a **blocklist** of compromised/common values
  ([NIST SP 800-63B-4 §3.1.1.2](https://pages.nist.gov/800-63-4/sp800-63b.html), accessed
  2026-10-17, confidence: High, tier: Primary).
- **Allow paste** and password-manager input; offer an optional **show-password** toggle and a
  strength meter *without* forcing composition
  ([NIST SP 800-63B-4 §3.1.1.2](https://pages.nist.gov/800-63-4/sp800-63b.html), accessed
  2026-10-17, confidence: High, tier: Primary; see also Login.gov's show-password pattern,
  confidence: Medium, tier: Primary).
- **Re-authentication (step-up) before the change** is the universal self-service requirement: the
  user re-enters the current password (or completes the tenant's step-up factor) before a new one
  is accepted. The patterns set lists *"sensitive operations without re-authentication"* as a
  named anti-pattern and prescribes re-auth for password, email, and 2FA changes
  ([UX Patterns — Account Settings](https://uxpatterns.dev/patterns/authentication/account-settings),
  accessed 2026-10-17, confidence: Medium, tier: Established); OWASP's Authentication Cheat Sheet
  requires re-authentication for security-sensitive changes
  ([OWASP — Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html),
  accessed 2026-10-17, confidence: High, tier: Primary).

For Asmita this screen is the **A13 step-up** surface already designed in UX.2 (sibling report
§passkey/step-up): the change flow is *current credential re-entry → new password (+ confirm) →
blocklist/length validation server-side → success state*, with the password-policy limits resolved
from the **tenant effective config** (`D017`/`017`, `access_token_format`-style policy reading).
The tenant policy may tighten (min length, blocklist source) but must not reintroduce composition
rules; `M1.4` already owns policy + argon2id hashing.

UX specifics supported by evidence:

1. **Show current-password field first**, then new + confirm; never reveal or store the old
   password in page state.
2. **Strength feedback is advisory**, not a gate — gate only on the policy (length/blocklist), per
   NIST.
3. **Success must state side-effects.** Providers either keep or revoke other sessions on password
   change; Asmita should choose and say so — e.g. *"Your other sessions will be signed out."*
   This ties to B8 (sessions) and the A14 logout semantics.
4. **No composition messaging.** Avoid "must contain upper/lower/number/symbol" copy; use
   "too short", "found in a data breach" style reasons.

> Conflicts noted: many legacy products still enforce rotation/composition; NIST supersedes them
> and Asmita's own tenant policy model lets a tenant tighten length but the design should refuse
> composition rules as a supported option.
> Gaps: NIST does not mandate a strength meter (SHOULD only); Asmita should decide whether the
> meter is shadcn-style client JS (allowed under `020a` custom-CSS-off posture).
