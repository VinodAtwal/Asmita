# Market Research & Solutioning: Form Builder for IAM (Go)

Date: 2026-09-13
Status: Research phase complete — ready for solutioning

---

## 1. Objective

Design and build an **enterprise-grade form-builder solution for IAM** in Go, from scratch.
This is not a hobby project: it must meet enterprise scale, governance, auditability,
and external standards compliance out of the box.
It must solve the existing problems in today's IAM form handling and be usable:

- **Globally** — multi-region / multi-locale (i18n, regional legal/format rules).
- **Region-wise internally** — per-team / per-region form variants under one system.
- **External to the team** — surfaced as a reusable product/API for other teams.
- **Multi-tenant** — one system serves many tenants (orgs/teams/regions) with isolated,
  inheritable form definitions, data, and governance (AWS silo/pool/bridge + Okta model).
- **Policy-driven & fine-grained authz** — Zanzibar-class relationship authorization (ReBAC)
  for *who can act on what*, plus OPA (Rego) for *attribute/rule policies* (region gates,
  field conditions, publish approvals, compliance) — a real policy checker, not ad-hoc checks.
- **Standards & trust-framework compliant** — oriented to Kantara IAF / NIST SP 800-63
  (IAL/AAL), SCIM 2.0, OIDC/OAuth 2.0, WebAuthn, GDPR consent — so it can be assessed and adopted.
- **Highly extensible** — any user/team can extend the project and modify it with
  minimal effort, without touching core code (SPI/plugin-first mindset).
- Follow **standard protocols and conventions** so it can be reasoned about, reviewed, and extended.

Research question: how do existing IAM platforms and form-builder platforms model
forms, and what gaps do they leave that a from-scratch Go solution should close?

---

## 2. Standard to follow

The de-facto industry standard for describing form data is **JSON Schema**
(draft-07 and draft-2020-12) plus a **UI Schema** layer for presentation
(JSON Forms / RJSF model). Our solution should be **schema-first and
protocol/API-first**, following the OpenAPI/REST conventions used by the
cloned systems.

---

## 3. Repos analyzed

Cloned (shallow) into `research/repos/`. Kept 7 high-value repos; 3 removed:

### Kept

| Repo | Language/Stack | Relevance to us |
|---|---|---|
| [ory/kratos](https://github.com/ory/kratos) | Go identity server | Canonical Go reference for **schema-first IAM**: identity "traits" as JSON Schema, self-service flows, schema→UI node model, error→field mapping |
| [keycloak/keycloak](https://github.com/keycloak/keycloak) | Java IAM (most adopted) | Reference for **flow/execution model (basic-flow/form-flow) + declarative user-profile config + role-gated attributes**; the conceptual benchmark for IAM forms |
| [casdoor/casdoor](https://github.com/casdoor/casdoor) | Go IAM + React UI | Shows the **hardcoded vs configurable** spectrum: admin-defined signup items but imperative rendering/validation |
| [zitadel/zitadel](https://github.com/zitadel/zitadel) | Go IAM (event-sourced) | Newest **JSON Schema draft-2020-12 identity schemas** (v3alpha), schema-as-data storage, but no schema→form rendering |
| [formio/formio](https://github.com/formio/formio) | Node.js form platform | The **classic form-builder architecture**: drag-drop builder, components as JSON, RBAC, conditional logic, submissions |
| [eclipsesource/jsonforms](https://github.com/eclipsesource/jsonforms) | TypeScript / React/Angular/Vue | The best **data-schema vs UI-schema separation** model (VerticalLayout, Categorization, Rules) |
| [google/jsonschema-go](https://github.com/google/jsonschema-go) | Go library (stdlib only) | Best **backend validation engine** building block: full draft-07/2020-12 validation, defaults, `$ref` |

### Removed (after analysis — low added value)

| Repo | Why removed |
|---|---|
| TobiEiss/go-jsonforms | Dormant (2024), single maintainer, no real validation, not production-grade |
| swaggest/jsonform-go | Niche, pulls heavy swaggest stack; rendering is legacy client-side JS |
| rjsf-team/react-jsonschema-form | Concept (schema + uiSchema) already covered by jsonforms; React-only renderer decision belongs to build phase |

---

## 4. How each solution models forms (comparison)

### 4.1 Ory Kratos — schema-first IAM
- Identity "traits" are a **JSON Schema** document: `contrib/quickstart/kratos/email-password/identity.schema.json`
  (properties, required, `additionalProperties:false`, plus a private `ory.sh/kratos` extension keyword).
- Extension keyword drives identifiers, password/webauthn recovery/verification: `schema/extension.go`.
- Forms are rendered from schema via a **UI node model**: `ui/node/node.go` — `Node{Type, Group, Attributes, Messages, Meta}`.
  `InputAttributes` (name, type, value, required, pattern, options, autocomplete) map schema `format`/`enum`/`title` → input.
- **Validation errors are mapped back to the field node** with i18n text messages: `ui/container/container.go` (`ParseError`).
- Self-service flows (registration/login/profile) are the lifecycle, hydrated from the same schema: `selfservice/strategy/...`.

### 4.2 Casdoor — hardcoded + admin-configurable list
- `form/auth.go`: hardcoded `AuthForm` struct (~40 fixed fields) as wire format.
- `User` has ~200 hardcoded struct columns plus a `Properties map[string]string` KV escape hatch (`object/user.go`) — but **the KV map is NOT wired into signup rendering or validation**.
- Signup items are admin-tunable (`object/application.go` `SignupItem`) but names are a **hardcoded allow-list of 27 strings**; rendering and validation are giant imperative `switch(item.name)` blocks in the React UI (`web/src/pages/auth/SignupPage.tsx`, `web/src/lib/signup-validation.ts`).
- Adding one real custom field needs edits in ~7 developer-coded places (form struct, user struct, controller mapping, React renderer, client validation, backend validation, item allow-list).

### 4.3 ZITADEL — JSON Schema identities, no renderer
- Identity/user schemas are full **JSON Schema draft-2020-12 documents** stored as data (`proto/zitadel/resources/userschema/v3alpha/user_schema.proto`), validated against a meta-schema via `santhosh-tekuri/jsonschema/v5`.
- Custom permission extension gates each field by role (`urn:zitadel:schema:permission`): `internal/domain/schema/permission.go`.
- Versioned via **event sourcing** (revision per update, recompiled on use).
- **Gap: no JSON-Schema → form rendering** anywhere — hosted login v1/v2 use hardcoded templates (register.html) and static columns; no UI schema, no conditions, no wizard/multi-page, no per-org/per-region form variants.

### 4.4 Form.io — the full form-builder platform
- Form = document with `title/name/path/components/access/submissionAccess/tags`; `components` stored as JSON (`src/models/Form.js`).
- Server is **schema-agnostic**: components validated loosely; component types come from the client renderer library.
- Submissions stored per-form with roles/access; strong **RBAC and field-match access**; conditional logic via condition operators; actions.
- **Gap for IAM**: ordering/weight is handled client-side only (server can't enforce layout), no i18n built-in, versioning only in paid edition.

### 4.5 JSON Forms — schema vs UI schema separation (user-usability model to adopt)
- **Data schema** (plain JSON Schema) + **UI schema** (layout vocabulary: `VerticalLayout`, `HorizontalLayout`, `Group`, `Categorization` tabs/stepper, `Control` bound by JSON Pointer `scope`).
- Rendering via **ranked testers** (`packages/core/src/testers/`) auto-select the best renderer.
- Auto-generate a default UI schema from data schema, then hand-tune — the "builder philosophy" (drag-drop builder is the commercial product).
- Strong conditional `Rule`s (SHOW/HIDE/ENABLE/READONLY).

### 4.6 google/jsonschema-go — validation core
- `Schema.Resolve()` → `Resolved.Validate(instance)`; reflection `For[T]`; defaults application; `$ref`/loader; stdlib-only.
- **This is the engine to reuse as a drop-in validation/generation core** (APACHE-2.0).

### 4.7 Keycloak — flow tree + declarative user-profile config (industry benchmark)
- **Authentication flows are a tree** (`AuthenticationFlowModel` node + `AuthenticationExecutionModel` edges with `parentFlow`/`flowId`/`authenticatorFlow`/`priority`/`requirement`). Flow types: `basic-flow` (sequential sub-flows), `form-flow` (one rendered page aggregating `FormAction`s), `client-flow`. Requirements: `REQUIRED` / `ALTERNATIVE` (one of set must pass) / `CONDITIONAL` (gated by a condition authenticator — e.g. how 2FA appears) / `DISABLED`. Seed flows: `server-spi-private/.../models/utils/DefaultAuthenticationFlows.java`.
- **FormAction SPI is two-phase** (`services/.../authentication/forms/`): `buildPage()` injects template attributes for rendering, `validate()` validates submitted data (per-field errors via `context.validationError(formData, errors)`), `success()` persists. `FormAuthenticationFlow.java` orchestrates.
- **Fields are rendered dynamically from declarative UserProfile config** — `user-profile-commons.ftl` loops `profile.attributes`; per-attribute metadata (`UserProfileMetadata`/`AttributeMetadata`) carries validators, `required` (per role/scope), `permissions` (view/edit roles), `annotations` (inputType/widget). Config is a JSON string in realm component config (`key` = `kc.user.profile.config`), mirroring a "form definition". Default: `services/src/main/resources/org/keycloak/userprofile/config/keycloak-default-user-profile.json`.
- **Themes**: copy `themes/.../theme/base/login` into a custom theme and edit FTL/CSS to restyle.
- **Gaps for us**: password/credential fields are injected **only in the template** (`register.ftl`), not configurable; no multi-page wizard in `form-flow`; conditions limited to roles/scopes + `conditional-*` authenticators (no expression engine); flow editor is a hand-built admin UI, user-profile editor is attribute-centric with no layout control.

---

## 5. Existing problems across all solutions (the gaps we must close)

1. **No true schema-driven IAM forms end-to-end**
   Kratos is closest, but ZITADEL has schemas with no renderer, Casdoor has a builder-less hardcoded model.

2. **No visual/no-code builder in open source IAM** — every platform requires hand-editing JSON or code
   (Kratos: edit `identity.schemas` + restart; ZITADEL: write schema JSON; Casdoor: edit 7 code sites).

3. **No UI-schema / layout layer in IAM** — field order, grouping, multi-page wizard, tabs are either
   declaration order (Kratos) or hardcoded templates (ZITADEL login).

4. **No conditional logic / visibility rules grounded in identity context** (roles, org, flow stage, authenticated vs anonymous).

5. **No region/locale-aware form variants** — one schema per instance; no per-region/legal rules
   (e.g., GDPR/CCPA difference, phone formats, regional required fields).

6. **No user-facing i18n built in** (labels/validation messages/help per locale).

7. **Validation errors lost or generic** — only Kratos maps errors back to fields with translated messages;
   ZITADEL validates only server-side on write; Casdoor's KV fields are unvalidated.

8. **Unsafe defaults** — `additionalProperties:false` discipline is needed; server must re-validate
   (never trust client), as Kratos does.

9. **No versioning/audit of form definitions** (ZITADEL has revisions but no readable registry; Form.io requires paid edition; Kratos none).

10. **No reusable/multi-tenant model** — need per-org/per-region/per-flow variants shared or forked, audited,
    deployable as an internal product AND an external standard API. Keycloak realms, ZITADEL instances/orgs,
    Kratos projects all isolate users, but none isolate form *definitions* with inheritance.

11. **No fine-grained authorization / policy plane** — none of the analyzed products expose a real
    policy decision engine. Permissions are coarse role checks (or client-side in Form.io). Enterprise
    needs: Zanzibar-class ReBAC for "who can act on which form/submission in which tenant", and OPA/Rego
    for attribute rules (region gates, field visibility, publish approval, compliance).

12. **No standards/assurance compliance story** — no operator can assert IAM/identity-assurance levels
    (NIST SP 800-63 IAL/AAL, Kantara IAF), SCIM 2.0, or auditable consent receipts (GDPR) for the forms
    that collect the identity data. Enterprise adoption requires this.

---

## 6. Recommended architecture (from-scratch Go)

Follow the **JSON Schema (data) + UI Schema (presentation) + Form/Flow lifecycle** model,
with the IAM-specific layers no current solution has.

### Layered design
```
┌────────────────────────────────────────────────────────────────────────┐
│ 1. Console / APIs (internal & external)                                  │
│    - REST / OpenAPI. Create, edit, version, publish forms               │
│    - Drag-drop schema editor (future; schema-first now)                 │
├────────────────────────────────────────────────────────────────────────┤
│ 2. Form Service (Go core — the new product)                             │
│    - FormDefinition (meta + dataSchema + uiSchema + policy + i18n)      │
│    - Versioning & audit (all mutations immutable/versioned)             │
│    - Rendering contract: JSON schema → typed form nodes                 │
├────────────────────────────────────────────────────────────────────────┤
│ 3. IAM binding layer                                                    │
│    - Flow contexts: registration, login, profile, admin                 │
│    - Identity-aware visibility + sensitive-field handling (PII)         │
├────────────────────────────────────────────────────────────────────────┤
│ 4. Validation engine (reuse, don't build)                               │
│    - google/jsonschema-go for server-side validation                    │
│    - Per-field error → localized messages (Kratos pattern)              │
├────────────────────────────────────────────────────────────────────────┤
│ 5. Rendering (multi-target)                                             │
│    - JSON contract (UI schema) for any frontend                         │
│    - Reference React renderer + server-rendered fallback                │
└────────────────────────────────────────────────────────────────────────┘
   ▲  ▲  ▲  │  ▲  ▲           6. Authorization & Policy plane (cross-cutting)
   │  │  │  ▼  │  │              - PEP in every layer / PDP: ReBAC + OPA
   └──┴──┴──┴──┴──┴────────────  - ReBAC (Zanzibar: OpenFGA/SpiceDB) → who can act on what
   +-----------+                 - OPA (Rego v1)               → region/compliance rules, field gates
   |  7. Data plane: bridge catalog + pooled RLS + silo tier   |
   +-----------------------------------------------------------+
   |  8. Control plane: tenants/cells, onboarding, placement    |
   +-----------------------------------------------------------+
```

### Key design decisions
- **Schema-first, versioned, immutable-on-publish.** A form definition = `{ meta, dataSchema, uiSchema, policy, i18n }`. Publishing creates a version; submissions pin to a version.
- **Extensible keyword namespace** like `ory.sh/kratos` / `urn:zitadel:schema:` — e.g. `iam:` prefix for sensitive, identifier, credential fields, region gating.
- **Conditions are part of the definition** (role/org/region/flow-aware show-hide-enable); simple conditions evaluate in-engine, **complex/attribute policies delegate to OPA**, enforceability always server-side (unlike Form.io).
- **Authorization is a named plane, not inline checks**: every mutation/read sits behind a PEP that queries a PDP (ReBAC store + OPA). No ad-hoc role checks scattered in handlers.
- **Server re-validates everything** client-side is presentation only.
- **i18n + regional rules first-class** at the field level (help, labels, validation messages, per-region required/format and legal gating).
- **Multi-tenant and region-scoped**: definitions live per org/region with inherited "base" templates (a partial solves localization/region variants — global default, region override, team override).
- **REST/OpenAPI external surface** so the service is consumable outside the team; every operation auditable.

### Reuse decisions (Apache-2.0, safe to vendor)
- **google/jsonschema-go** — validation engine (drop-in).
- **JSON Forms UI-schema vocabulary** — adopt as the presentation standard for cross-frontend rendering.
- **Zanzibar engine** — SpiceDB (mature, 7k★, Go/gRPC, caveats merging ABAC+ReBAC) or OpenFGA (CNCF, JSON model); decide in solutioning.
- **OPA v1 (Rego v1)** — `github.com/open-policy-agent/opa/v1/rego` embeds in-process, or sidecar; bundles + decision logs for audit.
- Kratos error→field→i18n message pattern — adopt in the form service.
- Form.io RBAC/permission and submission model — adopt shape, not implementation.
- Kantara IAF criteria + NIST SP 800-63 — adopt for assurance mapping (see §10).

---

## 7. Extensibility-first design (core requirement)

Goal: **any user can extend the project and modify it with less effort** — no source
edits, no forks to maintain. Every extension point is an interface + registry, so
external teams contribute without patching core.

### Extension points (each is a registered interface, not a switch statement)
| Extension point | What it lets users add | Interface shape (Go) |
|---|---|---|
| **Component/field types** | New input types (e.g. country select, consent checkbox, file picker) | `type FieldRenderer interface { Render(ctx, node, value) Node }` + builder metadata |
| **Validators** | New validation rules (regional format, cross-field, async) | `type Validator interface { Validate(ctx, field, value) []FieldError }` |
| **Conditions** | New visibility/enable logic in schema `if/else` + `iam:` extensions | `type Condition interface { Eval(ctx, instance, formContext) bool }` |
| **Mappers / transforms** | Transform submitted data → IAM user/identity fields (Kratos/Casdoor mapping is the pain point) | `type Mapper interface { Map(ctx, input, output) error }` |
| **Flows / steps** | New or custom flow contexts (login, register, profile, invite, admin, MFA) | `type FlowStep interface { Render, Validate, Success }` (Keycloak FormAction two-phase shape) |
| **Hooks / events** | Side effects on submit (webhooks, sync, notifications) | event bus + `type Hook interface { On(ctx, event) error }` |
| **Renderers (frontend)** | New UI renderer for the JSON form contract | UI-schema vocabulary + JSON node contract, any framework |
| **Storage backends** | DB, event-sourced, cache layers | `storage.Repository` interface |

### Extensibility rules that keep modifications cheap
- **Registry + SPI, not switch**: contribute via `Register(name, impl)` (cf. Keycloak `ProviderFactory`,
  Kratos strategy provider pattern). Core never hardcodes per-item logic (avoids Casdoor's 7-point edit problem).
- **Data over code**: a feature that can be expressed in the form definition JSON
  (conditions, layout, i18n, region gate) must not require code. Code is the last resort.
- **Semver-clear interface borders**: DB, HTTP, rendering, and validation interfaces are stable
  contracts so a change in one backend doesn't ripple.
- **Schema-of-schemas at every boundary**: third-party schemas are validated against a meta-schema
  on ingestion (Kratos `meta.schema.json`, ZITADEL metaschema pattern) → safe extension, fail-fast.
- **Extension versioning + audit**: each registered extension carries version and is audited.
- **Default-first, override-next**: extensions ship as defaults; tenants override via inheritance
  (never copy-paste forks).
- **Documentation-driven**: each extension point ships with a "how to add an X in 10 lines" doc +
  example, so external teams don't need core knowledge.
- **No restart to add an extension**: supported extension bundles load at runtime where possible;
  schema/data extensions never need a redeploy.

### What this avoids (evidence from clones)
- Casdoor: one custom field = edits in 7 hardcoded places (`form/auth.go`, `User` struct,
  controller mapping, React `switch(item.name)`, client validation, backend check, allow-list).
- Keycloak: password/credential fields can't be added declaratively (`register.ftl` only).
- Kratos/ZITADEL: adding a field = editing schema JSON + restart; no builder, no validation of extension quality.
- Form.io: component types live in the client bundle, not registered server-side.

---

## 8. Multi-tenancy design (core requirement)

One instance serves **many tenants**. A tenant is a scoping unit for form definitions,
submissions, settings, and governance — mapped onto the IAM realm/org/region model.
The isolation design follows **AWS SaaS Lens (silo / pool / bridge)** and the **Okta
model (control-plane/data-plane split + self-contained per-region cells)**.

### Tenant model (inheritance, not isolation-by-copy)
```
Global platform templates (canonical, minimal)
  └─ Region tenant (EU, US, APAC)          ← legal/format/required gates
       └─ Org tenant (team A, team B)       ← branding, field tweaks
            └─ Flow context (login, register, profile, admin)
```
- Every form definition is resolved as **global → region → org** (override wins), so
  "region-wise internally" and "external to the team" are the same mechanism.
- Tenants **inherit**; they do not fork. Inheritance = low effort to track and upgrade a base form.
- Tenant-scoped registries: definitions, submissions, i18n, audit trail all carry `tenant_id / region / org`.

### Isolation guarantees
- **Data isolation**: submissions and definitions never leak across tenants (tenant-scoped keys/indexes everywhere).
- **Governance isolation**: each tenant has its own RBAC admin model (who can edit/publish forms);
  global admins can't see tenant data without a governed privilege (Keycloak realm-admin ↔ master-admin model).
- **Config isolation**: per-tenant settings (storage, webhooks, renderer, compliance flags) resolved at runtime.
- **Audit isolation**: immutable audit log per tenant, with a global control plane of metadata only.

### Deployment/isolation patterns: AWS SaaS Lens (silo / pool / bridge)
AWS models multi-tenancy as three isolation tiers (AWS SaaS Builder Toolkit / Well-Architected SaaS Lens).
"Tenant as data" = a control plane provisions/logically partitions resources for tenants (vs "tenant as config").

| AWS model | Storage shape | Isolation | Cost/ops | Where we use it |
|---|---|---|---|---|
| **Silo** (dedicated) | DB/per-tenant | maximum, disjoint blast radius | high | premium / regulatory tenants; sovereign region cells |
| **Bridge** (hybrid) | shared DB, dedicated **schema per tenant** | logical, strong | medium | **default for us**: form *definitions* in a shared catalog (small, governance-heavy), each tenant's schema isolated |
| **Pool** (shared) | shared tables + `tenant_id` column | logical (row-level enforcement + RLS) | lowest | high-volume tenant *submissions* (forms data) with enforced `tenant_id` partition keys, RLS, and runtime-generated scoped policies (AWS token-vending/tenant-isolation-manager pattern) |

- Mix per service: AWS explicitly supports **per-service silo/pool** within one product. Form definitions tend to be **bridged** (a catalog), submissions **pooled** with RLS, and a **silo** tier for compliance tenants.
- Tier-based isolation: offer isolation as a tier (pooled default; paid/dedicated tier → silo), like AWS's silver/gold/private model.

### Okta model: control-plane/data-plane split + self-contained cells
Okta runs a fully multi-tenant service where the reference architecture is **cells** — each cell is a
self-contained instance of the whole service (edge: routers/load balancers/firewalls, app tier, DB tier).
- **Control plane** manages across all cells (onboarding, tenant placement/bin-packing, provisioning, rebalancing, secrets, index mgmt); **data plane** serves tenant requests and stores tenant data.
- **Cells give availability + data residency together**: a fault or deployment is contained in one cell; recovery at cell level. Okta runs geo cells (Europe, APAC) and compliance cells (HIPAA/FedRAMP) to guarantee *data stays within political borders*.
- Logical tenant segregation inside a cell via org-specific IDs + role-based access (Okta Data Segregation model).
- Cell-splitting scales capacity (bin-packing/stamps); canary/cell-by-cell rollout = zero planned downtime.

Mapping to us (IAM form-builder service):
```
Global control plane (small, pooled)
  regions / cells                 ← Okta cell: per-region cell with edge+app+db, geo/compliance cells
    form-definition catalog       ← AWS bridge (schema-per-tenant) + inheritance tree
      tenant submissions          ← AWS pool with RLS + tenant_id partition keys
        premium compliance tenants ← AWS silo (dedicated DB per tenant)
```
- `region`/`cell` becomes a routable first-class concept: tenant has a **home cell**; request routing resolves tenant → cell → isolated store (AWS "route to the right tenant isolation slice" pattern).
- Cell-scoped rollout = Okta's staged, rollback-per-cell deployment model.

### Recommended strategy (concrete)
1. **Defaults**: bridge catalog for definitions, pool+RLS for submissions.
2. **Identity/access**: a tenant-scoped JWT/request context carries `tenant_id/region/org/roles` end-to-end
   (tenant context propagation via runtime-scoped policies — AWS Token Vending/isolation-manager analog).
3. **Reshape without rewrite**: storage interfaces (`storage.Repository`) let any corner move silo↔bridge↔pool.
4. **Cells for global/compliance**: deploy per-region cells (Okta style) with control plane; data residency = cell placement.
5. **Isolation-as-tier**: busier/compliant tenants upgrade to bridge→silo without code change.

### Multi-region / locality
- `region` is a first-class dimension on definitions and settings (fields can be gated/required per region).
- Regional compliance (GDPR/CCPA/…) plugs in as extension `Condition`/`Validator` on the region tenant.
- Data residency is a **cell-placement** concern: deploy a cell per region/compliance profile and route the tenant's
  data into it (Okta geo/compliance cells) — keep the service schema-agnostic so relocation needs no code.

### Tenant table (reference)
| Aspect | Global | Region | Org |
|---|---|---|---|
| Base templates | ✓ canonical | inherit + legal gates | inherit + branding |
| i18n | default locale packs | locale overrides | locale overrides |
| Validation | defaults | regional formats (phone/ID) | team rules |
| Flow steps | canonical set | regional required steps | org steps |
| RBAC | platform admins | region admins | org admins |
| Audit | control metadata | region log | full org log |

---

## 9. Authorization & Policy Plane (Zanzibar + OPA) — the policy checker

Enterprise IAM is only credible when **who can do what** and **what rules apply** are explicit,
externalized, and auditable. No analyzed product has this plane — this is our differentiator.

### PDP / PEP split (standard model)
- **PEP (Policy Enforcement Point)** in every layer (console API, form service, rendering, submit path, publish).
  A PEP is a thin call: build a decision request → call PDP → enforce allow/deny.
- **PDP (Policy Decision Point)** = two engines, each owning what it's best at:
  - **Relationships (ReBAC — Google Zanzibar model)**: *"does subject S have relation R to object O?"*
    stores relation tuples `object#relation@user`, supports Check / Expand / Write, batch Check,
    and reverse queries (`list objects a user can act on`). Implementations: **SpiceDB** or **OpenFGA**.
  - **Attribute/rule policy (OPA, Rego v1)**: structured decisions over JSON input — region gates,
    publish approvals, field visibility, compliance rules. Runs **in-process Go SDK**
    (`github.com/open-policy-agent/opa/v1/rego`) or as a sidecar with **bundles** (versioned, signed,
    pulled over HTTP/S3) + durable **decision logs**.

### What lives where (examples in our domain)
| Decision | Engine | Tuple / rule |
|---|---|---|
| "user X can edit form definition F in org O" | ReBAC (Zanzibar) | `form-def:F#edit@org:O#member`, `org:O#member@user:X` |
| "S can publish F to region R" | ReBAC + OPA | ReBAC relationship + OPA checks approval policy |
| "field `tax_id` visible in region EU, flow=register, role=self" | OPA (Rego) | rule over `input.payload.region`, `input.flow`, `input.role` |
| "region APAC mandates `consent` field; else hidden/optional" | OPA (Rego) | rule returning field gates for the render step |
| "tenant may move silo→pool" | OPA | infrastructure/policy rule on tenant tier (AWS tier analog) |
| "who can read submissions of F" (reverse list) | ReBAC | `ListObjects(F, view, S)` (Form.io gap — server-enforceable) |

- **Caveated relationships** (SpiceDB) / **conditions** (OpenFGA / CEL) merge ABAC into ReBAC
  where a tuple's validity depends on attributes (e.g. time-boxed approval).
- **Consistency**: Zanzibar gives per-request consistency (fully/linearizable vs stale-tolerant);
  use stale-tolerant for render-time field gates, linearizable for publish/submit.

### Decision-driven rendering flow (how the plane plugs in)
```
render request (flow=register, region=EU, role=anonymous)
   │  1. ReBAC Check: subject→form:render_definition
   │  2. OPA eval:  region/compliance field gates (from policy bundle)
   │  3. Form service: dataSchema + uiSchema + resolved gates → typed nodes
   │  4. per-field authorizations (field:SSN visible only if role=admin)
   ▼
submission →
   │  5. ReBAC Check on submit + OPA decision log entry (GDPR/audit)
   │  6. server-side json-schema validation (independent of UI)
```
Every decision (allow/deny) is logged with input + policy version → decision log for audit
(Kantara/NIST audit evidence, see §10).

### Auditability
- OPA decision logs + ReBAC write/check logs + our immutable form-definition version log
  give a **full provenance chain**: who changed the form, under which policy version, who submitted what.

---

## 10. Standards & Trust Framework (Kantara / NIST SP 800-63 / SCIM/OIDC)

Enterprise adoption requires showing conformance to recognized identity standards and trust
frameworks — **Kantara Initiative** is the market reference for assurance of identity-proofing and
credential-management services (Identity Assurance Framework, IAF), closely aligned with
**NIST SP 800-63** levels (IAL / AAL). Our form-builder must make these provable.

### Assurance levels as first-class form policy
- **NIST SP 800-63** defines **IAL** (identity proofing level), **AAL** (authenticator strength),
  **FAL** (federation). Map them onto forms:
  - `ial` on a form/field → which proofing steps/evidence are required (e.g. `ial2` ⇒ document
    verification step, supervised vs remote, added by region policy — cf. IAL3 / SRIP).
  - `aal` on a flow → whether MFA/passkey is required before/after form submit (WebAuthn).
- Field attributes carry assurance metadata (`iam:ial`, `iam:aal`, `iam:sensitive`) so compliance
  is declarative, then enforced by the policy plane (§9) and the validator layer.

### Kantara IAF alignment (for service-assurance posture)
- Kantara IAF grants Approvals/CSP assessment against criteria like **KIAF 1410/1430** for
  identity proofing components at given levels (IAL2 etc.), with **Service Assessment Criteria (SAC)**.
- Implications for us (keep the design assessment-ready):
  - Identity proofing is an extensible **FlowStep/validator + region policy**, not hardcoded.
  - Audit trail per proofing/submission is immutable and exportable (assessment evidence).
  - Consent collection is explicit: **Kantara Consent Receipt** spec as the data model for
    consent collected on forms, with a receipt returned per consent event (GDPR-ready).

### Protocol & data standards to adopt
- **OAuth 2.0 / OpenID Connect** for Relying Party integration and admin login.
- **SCIM 2.0 (RFC 7643/7644)** — map form submissions to SCIM user objects (schemas/extensions)
  so captured identity data can sync to any identity directory; our schema-first model maps well.
- **SAML 2.0 / WebAuthn (FIDO2)** — flow steps for enterprise SSO and passwordless/MFA steps.
- **WCAG 2.1+ AA** — accessibility is a renderer contract requirement (labels, aria, keyboard), not a theme.

### Compliance evidence surface
- Decision logs (policy plane) + immutable audit log + versioned form definitions + consent receipts
  = the evidence bundle an IAF assessor or security team expects — exported via an audit API.

---

## 11. User usability approach

Three personas, designed from cloning analysis:

| Persona | Need | Solution |
|---|---|---|
| End-user (authenticates/registers) | Fast, localized, accessible form; clear per-field errors | Rendered from versioned definition; per-field i18n; condition-driven steps; server-mapped errors |
| Admin (IAM operator) | Change a form without code/release; preview; regional variant | Console + API; UI-schema editing; publish→version; preview before publish; per-region overrides |
| Developer (internal & external teams) | Stable API, SDK, docs, predictable behavior | OpenAPI-first service; SDK from spec; schema pinned to submissions; audit of all changes |

Usability rules derived from gaps:
- **Do not require restart / code change** to add a field (fixes Kratos, Casdoor, ZITADEL-login).
- **Preview & publish** so admins validate before impact (no system today).
- **Per-field translated errors attached to the exact node** (Kratos pattern), not form-level messages.
- **Progressive disclosure / multi-step** for long flows (GDPR-heavy onboarding) via UI-schema categorization.
- **Accessibility-first** rendered output (labels, aria, keyboard) as a core requirement, not a theme afterthought.

---

## 12. Build plan (part by part)

1. **Foundation**: Go module + REST/OpenAPI skeleton + storage (Postgres) + standard config/CI.
   _(solutioning doc next)_
2. **Form definition model**: `meta/dataSchema/uiSchema/policy/i18n`, JSON schema-of-schemas, validation, versioning, audit.
3. **Validation engine**: wrap google/jsonschema-go; pointer to field; i18n message mapping (Kratos pattern).
4. **Rendering contract**: schema+uiSchema → typed form nodes (JSON) for any frontend; reference React renderer; server-rendered fallback.
5. **IAM binding**: flow contexts (registration/login/profile/admin), role/org/region-aware conditions, sensitive-field handling.
6. **Extensibility skeleton**: SPI/registries for field types, validators, conditions, mappers, hooks + example extensions.
7. **Multi-tenancy**: tenant model + inheritance resolution (global→region→org); isolation via
   AWS silo/pool/bridge defaults and Okta-style control-plane + cells (deployment concern, not app code).
8. **Authorization & policy plane**: PEP wrapper; ReBAC store (SpiceDB or OpenFGA) with form/submission/tenant
   schema + tuples; OPA (Rego v1) bundles for field gates, region rules, publish approval; decision logging.
9. **Standards & assurance**: IAL/AAL-aware attributes, consent receipt model, SCIM/OIDC mapping, audit export API.
10. **Console + builder UX**: list/create/preview/publish/version; drag-drop on top of UI schema (later).
11. **Externalization**: SDKs, docs, multi-tenant/region registry, publishing.

---

## 13. Open questions for solutioning

- Single storage engine vs event-sourced (ZITADEL-style) vs plain versioned tables (Form.io-style)?
- Renderer scope: server-rendered Go templates first, or JSON contract + React first?
- Multi-tenant granularity: region > org > team override inheritance rules?
- Compliance requirements that hard-gate fields by region (who owns the regional policy data)?
- Tenant tree depth & override granularity: can orgs nest? Can a single field be overridden, or only whole forms?
- Tenant data residency: cells now (Okta geo/compliance cell per region) or single pool + relocate later?
- Isolation default & upgrade path: confirm bridge catalog + pooled RLS submissions, silo for premium/compliance tenants
  (AWS tier-based isolation); what triggers a tenant -> silo migration, and is migration automated by a control plane?
- How tenant routing works as cells multiply (global registry that maps tenant → cell → store)?
- **Zanzibar engine**: SpiceDB vs OpenFGA — schema DSL/readability vs JSON model; both Apache-2.0, both Go-embeddable.
  Consider SpiceDB (mature, caveats/ABAC+ReBAC) default, OpenFGA if JSON model preferred.
- **OPA deployment**: in-process Go SDK (`opa/v1/rego`) vs sidecar; where bundles are published/versioned/signed.
- **PEP granularity**: coarse (endpoint-level) vs fine (per-field) enforcement cost vs value — decision log size, latency.
- **Assurance scope for v1**: which IAL/AAL levels to fully support first (IAL2/AAL2 likely); which proofing steps are extensions.
- Extension lifecycle: pure in-process Registry (library) vs out-of-process plugin protocol (gRPC/host)?
  (In-process registry is far simpler in Go; plugins can be layered later.)
- How extensions are shipped to external teams: vendored module, release artifacts, or registry marketplace?

---

## 14. Traceability

- Kept: `research/repos/{kratos,keycloak,casdoor,zitadel,formio,jsonforms,google-jsonschema-go}`
- Removed (low value): go-jsonforms, swaggest-jsonform-go, react-jsonschema-form
- All repos cloned shallow (`--depth 1`) at research time.