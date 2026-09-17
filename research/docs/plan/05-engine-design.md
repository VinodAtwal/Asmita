# plan/05 — Engine Design

The engine is the heart of the product and lives in `libs/engine`, owned by the
`form-definition` service but reused in-process by Console and client SDKs.

## 5.1 Definition model (what an admin authors)

```jsonc
{
  "id": "019...uuid7", "tenant_id": "acme", "region": "global",
  "slug": "employee-onboarding", "name": "Employee Onboarding",
  "status": "published", "version": 3,
  "definition": {
    "meta": {
      "category": "profile", "targets": ["user.attributes"],
      "access": { "groups": ["hr-admin"], "policy": "policy/hr:release" },
      "language": "en", "i18n": { "de": {} }
    },
    "dataSchema": {
      "type": "object",
      "properties": {
        "displayName": { "type": "string", "minLength": 1, "title": "Display name" },
        "department":  { "type": "string", "enum": ["eng", "hr"] },
        "manager":     { "type": "string", "format": "email" },
        "startDate":   { "type": "string", "format": "date" },
        "badgeAccess": { "type": "boolean" }
      },
      "required": ["displayName", "department"],
      "dependentRequired": { "badgeAccess": ["badgeZones"] }
    },
    "uiSchema": [
      { "id": "f1", "type": "text",     "path": "displayName",  "labelKey": "lbl.name" },
      { "id": "f2", "type": "select",   "path": "department",   "optionsKey": "opt.departments" },
      { "id": "f3", "type": "email",    "path": "manager" },
      { "id": "f4", "type": "date",     "path": "startDate",    "when": { "f2": "eng" } },
      { "id": "f5", "type": "checkbox", "path": "badgeAccess",  "when": { "f2": ["eng", "hr"] } },
      { "id": "f6", "type": "group",    "labelKey": "grp.identity", "children": ["f2", "f3", "f4"] }
    ],
    "rules": [
      { "if": { "path": "department", "eq": "eng" }, "then": { "show": ["f4"], "require": ["f4"] } }
    ],
    "security": { "pii": ["manager"], "fields": {} },
    "policy": { "release": "policy/release/v1", "approval": ["manager"] }
  }
}
```

## 5.2 Render & validation pipeline (single pass)

```
 dataSchema ──▶ validate schema shape (schema-of-schema)           [always on]
 uiSchema  ──▶ parse to typed component tree (groups, fields)
 rules     ──▶ build dependency graph (path → visible/required)

 inputs (draft)
     │
     ▼
  1. evaluate rules        → visible set + per-field errors
  2. validate data         → google/jsonschema-go (draft-2020-12)
  3. compute required      → merge schema required + rule-triggered requires
  4. classify              → PII-tags, consent-relevant fields
  5. normalize             → typed submission model (version pinned)
```

Deterministic: same input + same version → same result everywhere.

## 5.3 Validation choice (reuse, don't reinvent)

- Core: `google/jsonschema-go` (researched; draft-2020-12).
- Rules: our small deterministic DAG evaluator in `libs/engine`.
- No JS/expression eval; the rule DSL is closed and reviewed as part of Section 1.

## 5.4 Extension model — SPI seams

Core ships default implementations; each seam is an interface + registry.

| SPI | Extends | Default |
| --- | --- | --- |
| `FieldDefiner` | new UI field types (captcha, upload, …) | core set |
| `Validator` | custom validators beyond JSON Schema | schema + built-ins |
| `ValueTransformer` | normalize pre-store (SSN, phone, dates) | identity |
| `PolicyGate` | custom release/approval gates | PEP/OPA |
| `EventFilter`/`Handler` | react to lifecycle events | built-in list |
| `RenderHook` | custom headless/SDK rendering | JSON tree |
| `Mapper` | legacy import/export mapping | SCIM 2.0 |
| `Notifier` | delivery channels | webhook |

Rule: defaults work out of the box; any seam can be overridden without forking core.
A demo "plugin kit" sample is a Section 0 exit criterion.

## 5.5 Versioning & immutability

- Editing a published form forks a draft; publishing bumps `version` and freezes the JSON blob.
- Submissions pin `version`; replay is deterministic.
- `GET /definitions/:id/versions/:n` returns a byte-identical blob forever.
- Never mutate a published blob.