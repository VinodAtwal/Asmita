# Axis 2 — Profile & attribute (schema-driven) view/edit (B2)

## Findings

The governing problem: the fields a user sees are **not** a fixed set but a per-tenant schema
(`M1.3`, `docs/designs/identity/010-attribute-schema.md`), where each attribute carries
**editable / read-only / hidden**, **sensitivity**, and **requiredness** semantics. Every mature
directory exposes exactly this as a per-attribute **access/rights** model, and it is the single
most reused idea in this axis:

- **Authgear** documents user-profile attributes each with a *"hidden / editable / read-only"*
  access right and a per-attribute rule system
  ([Authgear — User Profile](https://docs.authgear.com/concepts/authentication/user-profile),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Okta** lets admins set each base and custom attribute to *Hide / Read Only / Read-Write* for
  end users ([Okta — Allow users to edit their attributes](https://help.okta.com/en-us/content/topics/users-groups-profiles/usgp-allow-users-to-edit-attributes.htm),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Keycloak** distinguishes *managed* (schema-defined, with validators, required, read-only) from
  *unmanaged* attributes, and hides admin-only ones from the account console
  ([Keycloak — User Profile](https://www.keycloak.org/docs/latest/server_admin/index.html#user-profile),
  accessed 2026-10-17, confidence: High, tier: Primary).
- **Moodle** profile fields carry *required*, *locked*, *unique*, and *visible-to-user/others*
  flags ([Moodle — User profiles](https://docs.moodle.org/en/User_profiles), accessed 2026-10-17,
  confidence: Medium, tier: Primary).

The **editable vs trustworthy** split maps directly onto Asmita's `user_metadata` (user-editable,
untrusted) vs `app_metadata` (admin-controlled, not user-editable) design (`010`). Auth0 is the
canonical statement of this boundary: `user_metadata` is *"edited by the user … shouldn't be used
for authorization decisions"*, while `app_metadata` *"can't be edited by the user"* and is the
trusted store
([Auth0 — Metadata](https://auth0.com/docs/manage-users/user-accounts/metadata), accessed
2026-10-17, confidence: High, tier: Primary); see also the Auth0 engineering write-up on the same
split ([Auth0 Blog — User Metadata vs App Metadata](https://auth0.com/blog/using-metadata-to-store-user-data/),
accessed 2026-10-17, confidence: Medium, tier: Established).

Practical render rules that recur:

1. **Render by schema, not by hand.** The form is generated from the resolved schema for the
   tenant (Field type → input; validators → client hints + server authority). This mirrors Okta's
   profile editor driving the self-service view.
2. **Read-only and hidden are distinct.** Read-only shows a value with no control (and a short
   reason — "managed by your organisation" / "verified identifier"); hidden is simply absent.
   Authgear/Keycloak both require this separation; Okta's three-state model is the clean naming.
3. **Group long schemas** and mark sensitive attributes with an inline note; the generic patterns
   set calls for logical grouping and per-section feedback rather than one giant form
   ([UX Patterns — Account Settings](https://uxpatterns.dev/patterns/authentication/account-settings),
   accessed 2026-10-17, confidence: Medium, tier: Established).
4. **One save affordance per logical group** with inline validation and a live success region,
   avoiding the all-or-nothing mega-submit (same source; and NN/g progressive disclosure already
   captured in the UX.2 sibling report).

Sensitivity interacts with **authorization** (M3.4 attribute-level visibility): an attribute the
user may read but not write, or write but not read back in full (e.g. partial masking), is a policy
decision surfaced here. The field-level "why is this locked" affordance is worth standardising.

> Conflicts noted: Okta uses Hide/Read-Only/Read-Write; Keycloak uses managed/unmanaged + required
> + read-only; Authgear uses hidden/editable/read-only. Asmita's schema already owns an equivalent
> model (`010`), so the design should map — not adopt — a vendor vocabulary.
> Gaps: no vendor documents the UX when a *required* attribute is admin-only (the user cannot
> satisfy it); Asmita must decide the empty/required-blocked state explicitly.
