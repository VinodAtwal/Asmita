---
topic: "Region as the GDPR/PII/data-residency lever; extensible registration; region-scoped clients and auth flows"
type: "technical"
goals: |
  - Capture the user's direction (2026-10-08): the `region` dimension on every row is not only
    an isolation key — it is the future lever for PII handling and GDPR compliance
    (data residency, lawful-hold, retention locality).
  - Registration is an extension point: an org must be able to extend how identities are
    onboarded (attribute collection, verification steps, hooks) without forking core.
  - Scoping can also apply to clients (an OIDC client may be region-bound) and to auth flows
    (a flow may be region-based); decide whether region joins the principal/tenant context.
  - Provide research background BEFORE M2 (authn/OIDC doc) and M6.1 (GDPR erase-vs-retain) so
    those designs can be written against evidence, not front-run.
date: "2026-10-08"
methodology: "Direction captured from the user at D008 (identity & directory) approval. This note is a research seed: it frames the questions and points at the existing compliance evidence (2026-10-07 study) plus the places this design will consume the answers. Sources already on file, not re-fetched this pass."
---

# Research note — Region, GDPR, registration extensibility (2026-10-08)

> **Type:** technical (research track) | **Date:** 2026-10-08 | **Status:** open track, feeds M2 + M5.4 + M6.1
>
> **Origin:** user decision at D008 approval (§8 Q6): "this region could help us to handle PII
> data and GDPR things and while user registration we can take PII data but hold it based on
> GDPR and registration also extensible even client also could be region based or auth flow
> region based — should be part of research right now."

## Why this is separate from M1

D008 is approved and builds M1 with a **single region** (`region` column present, no
residency/routing automation — documented honest gap; service still dev-only admin path). None
of the ideas below change M1 scope. They are upstream design input for the parts that will
actually own them:

- **M2 authn** — client configuration (region-scoped clients), auth-flow scoping, registration
  flows with attribute collection (MILESTONES 2.5).
- **M5.4** — onboarding / tenant settings hierarchy (region as a first-class tenant dimension).
- **M6.1** — GDPR erase-vs-retain, retention locality, data-residency export.

## 1. Region as the GDPR / PII lever

### Current state (facts on file)

- Every Asmita store row carries `tenant_id` + `region` (STRUCTURE rule 8; D007 §7.6; D008 §1).
- Today `region` is a recorded label; there is **no** residency logic, no cross-region routing,
  no regional encryption boundary. D008 §5 labels this an honest gap and defers automation.
- The compliance baseline already exists in the 2026-10-07 study: `security-compliance.md`
  documents the GDPR articles that bind an IAM (Art. 5 minimisation/purpose/storage-limitation,
  Art. 17 erasure with legal-obligation/legitimate-interest exceptions, Art. 30 RoPA, Art. 33/34
  breach notification, Art. 32 security incl. encryption/pseudonymisation) and the
  deletion-vs-audit resolution pattern deployed by leading OSS IAMs (time-bounded, admin-managed,
  optionally content-truncated stores; audit retained on a justified schedule, primary identity
  erased/pseudonymised).

### The design lever (direction to research)

`region` is the natural key on which GDPR/residency policy can be *expressed and enforced*:

1. **Residency locality** — a region can mean "data physical/logical home" (EU vs US vs IN...).
   A row's `region` is then the handle for "which retention schedule, which lawful basis
   evidence, which export/erasure jurisdiction applies".
2. **GDPR erase-vs-retain (M6.1)** — region-scoped retention schedules: audit rows kept on a
   region-justified schedule; primary identity rows erased/pseudonymised per Art. 5(1)(e);
   backup overwrite disclosed per ICO erasure guidance (backup retention acceptable if
   disclosed + low-risk). The `region` column lets a single store carry per-region policies
   that sales/compliance must answer for.
3. **PII classification already exists** — M1.3 sensitivity marking on attributes is the
   per-field PII surface; region then answers "where/how long may this sensitivity-class live".
4. **Lawful-hold** — a region-scoped hold flag (court order / legal-claim exemption Art. 17(3)(e))
   is a natural extension of a region+policy row, before hardening = M6.1.

### Open questions for research

- Q-R1: Should region be the **single** residency axis, or region × tenant both? (tenant_id is
  the business namespace; region the physical/home axis.) Recommend: both columns already exist;
  policy keys on (region, sensitivity-class) first, tenant overrides later (M5.4 hierarchy).
- Q-R2: What does "hold based on GDPR" mean operationally at registration time — consent
  record per region, purpose-limitation tag on each PII attribute, or both? (Art. 6 basis
  capture alongside Art. 5 minimization.)
- Q-R3: Region-scoped **encryption** boundary (KMS per region / field-level encryption for
  sensitive classes) — research whether this belongs at M6 or earlier for regulated tenants.
- Q-R4: Multiplexing `system_batch`/pool per region, or one shared pool? Deepens D008's role
  matrix if regional isolation of plumbing is needed later.

## 2. Extensible registration (identity onboarding as a seam)

### Direction

"While user registration we can take PII data but hold it based on GDPR and registration also
extensible." Two connected ideas:

1. **Registration is collection + verification + provisioning, not one hard-coded form.** M2.5
   already makes validation server-side-authoritative and defines attribute collection against
   M1.3 schema. "Extensible" means: an org can add onboarding steps (verification, acceptance,
   domain checks, hooks) and a PII-holding policy **without forking core** — the same
   interface + registry + default posture the repo already applies to SPI seams (D007 §7.12,
   `design-grill` §0 filter).
2. **PII held "based on GDPR"** at the point of collection: the registration flow must record
   the lawful basis + purpose + region-appropriate retention, not just store attributes. This
   makes the registration chain itself an extension surface carrying compliance metadata.

### Where the seam candidates live (already planned, D007 §7.12)

- provisioning **Mapper** (M4 / SCIM) — late-edge adapter, conscious of PII mapping.
- attribute **validators** (M1.3 compiled server-side — deliberately not a DSL).
- authN wrappers (OIDC/SAML) — M2.
- The D008 `plugins/` override-test pattern is the proof template: a custom registration
  step / PII-handling policy must swap in via registry with zero core change.

### Open questions for research

- Q-R5: Is "registration flow step" a seam by M2.5, or is a lighter form (schema-driven steps
  only, no custom logic) sufficient until a second consumer appears (rule 10)? Recommend:
  schema-driven steps ship first; step/custom-logic seam only on second concrete need.
- Q-R6: How do we reconcile "server-side validation as the only authority" (M2.5) with
  extension-provided validation? (Seam keeps validation compiled/authoritative; extension
  contributes rules through the existing validator registry, never eval.)

## 3. Region-scoped clients and auth flows

### Direction

"Even client also could be region based or auth flow region based." Two readings to research:

1. **A client is region-bound**: an OIDC client belongs to a region (or a set of regions) and
   the issuer/redirects/token handling are region-aware (e.g., EU clients resolve against EU
   identity data, requests pinned to a region). This is a client data model + resolution
   question for the M2 OIDC doc.
2. **An auth flow is region-based**: the *flow* an identity takes (method set allowed, MFA
   policy tier, PII collected, assurance level) varies by region — i.e., region joins the
   context the flow engine evaluates, alongside the verified token/binding (D008 §1 tenant
   context shape: `tenant_id, region, client_id, user_id`).

### Relationship to D008 context shape

D008 defines the pre-session stand-in and the M2 session/token-bound context as
`tenant_id, region, client_id, user_id` + membership. Region-scoped clients/flows slot into
that same context: at M2 the verified token carries client_id and region together, and the
client registry (M2.1) can carry region constraints. This is precisely why the region dimension
matured **now** rather than after M2 freezes its data model.

### Open questions for research

- Q-R7: Region-bound client = hard constraint on the registry row, or a policy evaluated at
  authorize-time? Recommend hard constraint on the client row (deny-closed), policy only as an
  MF.
- Q-R8: If flows vary by region, does flow selection become a **PDP input** at M3, or stay a
  pure M2 flow-engine concern? (Boundary with authorization; avoid two policy engines.)
- Q-R9: Issuer/audience handling for a region-scoped client (per-region issuer vs global) —
  decide in the OIDC ADR, small-libs ADR for the library.

## 4. What consumes this track (hand-offs)

| Consumer part | When | What it inherits from this note |
| --- | --- | --- |
| M2 OIDC doc (Part 3 design gate) | next part | region-scoped clients (Q-R7), auth-flow region context (Q-R8/R9), registration-as-seam shape (Q-R5) |
| M2.5 registration + attribute collection | Part 3 | extensible registration, PII-at-collection lawful-basis capture (Q-R2) |
| M5.4 onboarding / settings hierarchy | Part 5 | region as first-class tenant dimension, per-region policy overrides (Q-R1) |
| M6.1 GDPR erase-vs-retain + residency | Part 7 | regional retention schedules, lawful-hold, residency encryption boundary (Q-R3/R4) |
| D008 already approved — no M1 change | staged | region column stays; no routing/automation in M1 |

## 5. Gaps / not-yet-researched

- No regulatory deep-dive yet on *regional* data-residency regimes beyond GDPR (India DPDP,
  Brazil LGPD, Canada PIPEDA, US state laws) — needed when multi-region ships, not now.
- No decision on whether region is operator-assigned or tenant-claimed; the M0 env stand-in
  (`AUDIT_TENANT_ID`/`AUDIT_REGION`) and M1 seed path treat it as operator/config — confirm at
  M5.4.
- Registration-steps seam: no second consumer exists today — explicitly held per rule 10.

This note is **background, read-only** (like all of `docs/research/`); M2's OIDC design doc
must grill Q-R5/Q-R7/Q-R8 against it before approval.