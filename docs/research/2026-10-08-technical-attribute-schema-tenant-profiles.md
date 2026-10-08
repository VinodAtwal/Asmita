---
date: 2026-10-08
task: M1.3 — per-tenant declarative user-profile attribute schema (validation, requiredness, sensitivity, read-only; user_metadata vs app_metadata trust split; versioning)
status: research complete, feeds design 010
sources: axis notes in ./2026-10-08-technical-attribute-schema-tenant-profiles/ + local clones in .refs/ (kratos, keycloak, zitadel, fosite, keto, pinned 2026-10-08)
---

# Per-tenant declarative profile schemas: Keycloak vs Ory vs Okta/Auth0/Cognito

Research for the M1.3 attribute-schema design doc. Four axes written to dated notes;
this is the consolidated report.

## Methodology

Four parallel axes, each citation-backed (URL + access date 2026-10-08 + confidence + tier):
Keycloak user-profile declarative schema; Ory Kratos schemas + metadata trust split;
commercial per-tenant schemas (Auth0/Okta/Cognito); sensitivity/PII + versioning + validation
authority. Conflicts and gaps resolved per axis and inline. No option or decision is made here.

## Key findings

### 1. The declarative attribute record converges on ~6 independent axes
Across Keycloak (`UPAttribute.java`), Okta (`UserSchemaAttribute`), Kratos (webhook/webform),
Cognito (`SchemaAttributeType`) the per-attribute vocabulary separates — and Asmita must keep
separate too:
- **value constraints** — type, `pattern`, `enum`, `min/maxLength`, min/max (Okta, Keycloak
  validators, Cognito `AttributeDataType` + constraints);
- **requiredness** — per-context: Keycloak `required{roles,scopes}`; Okta `required` +
  enrollment-form propagation; Cognito `Required` (standard only);
- **write authority / mutability** — Keycloak `permissions.view/edit` per `user|admin`;
  Okta `permissions[principal=SELF].action` + `mutability` (IMMUTABLE/READ_ONLY/READ_WRITE/
  WRITE_ONLY); Cognito `Mutable` + app-client `WriteAttributes`; Kratos none — expressed by bag;
- **read visibility** — Okta `permissions`/Hide + `mutability`; Cognito `ReadAttributes`
  (absent from returned docs ≠ masked); Keycloak `permissions.view`;
- **provenance/mastering** — Okta `master`/`external`; Auth0 IdP-sourced root attrs;
- **sensitivity marker** — Okta Sensitive flag, Duo Private flag; absent in Keycloak/Auth0/
  Zitadel/Cognito, and nowhere encrypted at rest.

### 2. Trust split: per-bag (Auth0/Ory) vs per-attribute-per-context (Keycloak/Okta)
- **Auth0**: `user_metadata` (user-editable via scope `update:current_user_metadata`,
  "not a secure data store", ≥10 KB profile cap/16 kB practical) vs `app_metadata`
  (never user-editable, scope-gated, reserved-name blocklist). Container-level trust split,
  no per-field flags.
- **Kratos**: traits (validated by schema, user-edit) / `metadata_public` (not validated,
  visible in `whoami`, "do not store sensitive info" per struct comment) / `metadata_admin`
  (not validated, admin-API-only, nilled out of default marshal). Per-attribute mutability is
  deliberately NOT in the schema (maintainer-closed #47/#2903 → metadata bags or blocking webhook).
- **Keycloak/Okta**: per-attribute permission matrix — Keycloak `view/edit` per user|admin with
  **new attributes admin-context-only until opened**; Okta SELF READ_WRITE/READ_ONLY/HIDE, and
  non-RW disables self-service. Directory-fed attributes are read-only by construction (Duo/Okta).

### 3. Server is the only validation authority everywhere
Kratos validates on every write in `identity/manager.go.ValidateIdentity`; Keycloak validates on
every attribute write with a defensive default (missing `length` ⇒ bound 2048); Okta returns
403 E0000077/E0000078 on read-only writes from the API; OWASP: validate server-side, declare
`required` and rejection of undeclared properties, refuse partial payloads; Cognito validates
data types and raises NotAuthorized. Build a single compiled validator reused by admin/self-
service/import/consumer write paths.

### 4. Unknown/unmanaged attribute names are a policy, default deny
Keycloak `unmanagedAttributePolicy`: DISABLED (default) / ADMIN_VIEW / ADMIN_EDIT; unsupported
names are silently skipped on write. Okta/Cognito: unknown names simply aren't in the schema.
Asmita should default deny-declared (only schema-listed attributes are stored).

### 5. Versioning: no shipped per-tenant versioning — the model is "new version, lazy migration"
- Kratos: `schema_id` persisted on the identity, `schema_url` re-derived from config each read;
  Network schemas **immutable, clone-to-version**, migration of old cohort is explicit admin
  work; new `schema_id` + flip `default_schema_id` affects only new identities.
- Keycloak: single unversioned document per realm, whole-doc `PUT`, admin-event audit.
- Cognito: append-only attributes; requiredness frozen; recreate pool to change.
- Okta: `#base` versioned by Okta, custom schema has `created`/`lastUpdated` only.
- **New-required-field strategy**: Keycloak `VerifyProfile` required action — enforce missing/
  invalid fields at next login (enabled by default; flat claim call exists at
  `DeclarativeUserProfileProvider`). Okta: attribute `defaultValue` so required doesn't block
  admin provisioning. Confluent compat ladder: additive fields OK, no type changes.
- Per-tenant dimension, per-tenant version-skew bound, and per-tenant enforcement switch have
  **no upstream precedent** (gaps flagged).

### 6. Sensitivity flag effects are consistent but weak (mask, never encrypt)
Okta "Sensitive" + Duo "Private": mask in admin console, deny writes to roles lacking the
permission, exclude from enrollment forms/identifier use, badge in listings. Nothing encrypts
profile attributes at rest in any surveyed product (credentials only). GDPR Article 9 special
categories are the regulatory driver for carrying classification in the schema. SCIM RFC 7643
lends `mutability` (readOnly/readWrite/immutable/writeOnly) + `returned` (always/default/never)
as the protocol vocabulary. Value of the flag = number of call sites that honour it.

### 7. Defaults worth copying
- Keycloak: new attribute admin-context-only; missing length validator ⇒ max 2048; `edit`
  implies `view`.
- Kratos: metadata never user-writable; keep identities lean (<15 fields) per best practices;
  drop unknown trait names unless policy says otherwise.
- Okta: max 5 unique attributes per user type; delete-block while referenced + 15–30 min rename
  cooldown; identifier attrs must be non-sensitive.
- Cognito: `dev:` developer-only attributes = admin-IAM-only writes.

## Design-relevant open questions (→ design 010 options)

1. Where does the per-tenant attribute schema live — a dedicated `identity_schema` table
   (versioned rows per tenant, `id/generation/hash`) vs one JSON document per tenant that is
   immutable and clone-on-edit? (No upstream precedent to copy; all candidates are worse.)
2. Reference semantics: do users point at a schema **version** (`schema_id + version`) like
   Kratos, or is per-tenant single-active-version with `VerifyProfile`-style lazy enforcement
   enough for M1.3? Earlier research established users are migrated in batch per tenant
   (schema-evolution notes); keycloak-user-profile + kratos-schema-metadata both answer with
   "next login / explicit admin migration", never backfill.
3. Which of Keycloak's per-context knobs (`required.for roles/scopes`, `permissions.view/edit`)
   are worth modelling vs collapsing to `readable_by`/`writable_by` enums
   (`self|tenant_admin|auditor|none`) + a per-context requiredness pair?
4. Where does the trust split land: three bags (traits/user_metadata, metadata_public/app-facing,
   metadata_admin/tenant-internal) vs a single validated bag + non-validated bags? The M1.2 data
   model (009) already separates directory/user tables from membership; schema must not call these
   "attributes" as one bag.
5. Per-field encryption at rest: every surveyed product skips it; recommend a
   `sensitivity: PII_SENSITIVE` classification consumed by read/export/audit paths now, defer
   encryption (cite the gap) — confirm with user.
6. Validation authority placement given the module boundary rules (SPI seam in the
   directory module owning its store; no cross-module schema reads) — the validator must be a
   self-contained seam with a default (pattern-aware small lib or stdlib-backed regex/type
   engine, consistent with small-libs policy).

## Boundaries respected from prior designs

009 decisions A4/B1/C1/D2/E1/F3/G3 carry forward unchanged (email code-uniqueness at M1.5 write
path; tenant-leading keys; constants → config; G3 identifiers table at M1.4). The profile schema
addresses *declarative shape* only; uniqueness enforcement stays where 009 put it.