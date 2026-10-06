# D003 — FormDefinition OpenAPI contract (minimum CRUD)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M0.3 — artifact will be `docs/openapi/form-definition.yaml` |
| **Author / date** | opencode, 2026-10-06 |
| **Approved by / date** | user, 2026-10-06 |
| **Supersedes / superseded by** | — (extends the contract surface; M1.1 completes the model schema) |

## 1. Proposal (restate)

- **Goal**: one OpenAPI **3.1** file defining the minimum CRUD surface for FormDefinition:
  create draft, get, list, patch draft, delete draft, list versions, get pinned version —
  with error model, auth scheme, correlation header, and validation semantics documented.
- **Non-goal**: full definition model (`meta/dataSchema/uiSchema/policy/i18n`) — that lands in
  **M1.1** additively; lifecycle transitions (publish/archive/fork) — **M1.3**; nothing implemented here.
- **Contracts touched**: openapi: `docs/openapi/form-definition.yaml` (new) · events: none · db: none.

## 2. Key decisions

1. **OpenAPI 3.1.0** — full JSON Schema 2020-12 alignment (matches the validation engine).
2. **Endpoints**: `POST /v1/definitions` (201) · `GET /v1/definitions` (list, `limit`≤100 + `offset`) ·
   `GET /v1/definitions/{definitionId}` (latest) · `PATCH` (RFC 7396 merge-patch, **drafts only**) ·
   `DELETE` (**drafts only**, 204; published → 409; archive = M1.3) ·
   `GET /v1/definitions/{definitionId}/versions` · `GET …/versions/{version}` (immutable, forever).
3. **Errors**: RFC 9457 `application/problem+json` + `errors[]` with **JSON pointers**
   (feeds M2.1 pointer-to-field); 422 for schema violations, 409 conflicts, 404 unknown.
4. **Auth**: `bearerAuth` (JWT) security scheme declared; enforcement arrives with the gateway (M0.4/M4) —
   spec says `401` from day one so the contract is honest.
5. **Tenancy**: contract is tenant-agnostic; scoping is applied by the gateway (M5) — documented in
   the spec description, no invented headers yet.
6. **Correlation**: `X-Request-ID` response header documented (M0.6 exposes it).
7. **Model split**: M0.3 defines `FormDefinition` with core properties (`id`, `name`, `status`,
   `schemaVersion`, `createdAt/By`, `publishedVersion`) + `additionalProperties: false`;
   **M1.1 adds** `meta/dataSchema/uiSchema/policy/i18n` — additive, non-breaking.
8. **Spec validation in CI**: small Go test with `getkin/kin-openapi` parses+validates the YAML
   (Go-native, no Node/Python in CI) — new dep, justified in `STRUCTURE.md` §5 same change.

## 3. Alternatives considered

| Alternative | Why rejected |
| --- | --- |
| gRPC/protobuf-first | plan is HTTP/JSON + OpenAPI-first (plan/02 §10); console/SDK need JSON |
| One spec per major version file | path-versioned `/v1` + single file is boring; split only when v2 exists |
| Custom error envelope | RFC 9457 is the ecosystem default (problem+json), free tooling |
| offset pagination → cursor | cursor is more design; write volume is tiny now — revisit at M7 (noted) |
| Define full model now (fold M1.1 in) | violates task boundaries; M0.3 exit is CRUD-validating spec, model gets its own review gate |

## 4. Grill answers (Q1–16)

1. **Simplest**: 7 operations, 1 file, 1 validation test. Deletable: `versions` ops? No —
   M1.4's *Done when* (`GET …/versions/N` byte-identical) is unprovable without them.
2. **Alternatives**: §3, costs stated. ✓
3. **Breaks at 10x**: list offset scan → noted cursor revisit (M7); request size caps belong to
   gateway (M0.4), documented as such.
4. **Contract impact**: new file; `info.version` starts `0.1.0` (no stability promise until M8);
   additive evolution rule stated in spec description; events untouched.
5. **Published blobs**: `GET …/versions/{version}` contract exists precisely to guarantee
   byte-identity — PATCH/DELETE on published → **409** structurally, not by convention.
6. **Rows**: none new; when they land every row has `tenant_id`+`region` (rule 7).
7. **PEP/PDP**: gateway enforces via PEP from M4; spec documents 401/403 outcomes only.
8. **Secrets/PII**: none in contract; examples use fake data.
9. **Other module's DB**: N/A — contract is the edge; implementations must stay behind their module.
10. **One tx**: implementation concern (M1); outbox rules unchanged.
11. **Layout**: `docs/openapi/form-definition.yaml` (STRUCTURE §3 table). ✓
12. **SPI**: none touched. ✓
13. **Deps**: + `getkin/kin-openapi` (test-only, spec validation; stdlib has no OpenAPI parser).
14. **Minimal diff**: ~1 YAML + 1 small test + 1 §5 row. No runtime code.
15. **Proof**: validation test green in CI (`make check`); rollback = revert file (no consumers yet).
16. **Serves**: M0.3 exactly; unblocks M1.1 (model) and codegen (M7.4). ✓

## 5. Verdict

**`APPROVED WITH CHANGES` (self-grill)** — applied: (a) pinned `versions` ops into scope with
M1.4 justification, (b) `limit` cap ≤100, (c) `additionalProperties: false` on the object to
kill mass-assignment, (d) kin-openapi dep justified in §2.8/§4.13.

## 6. Counter-questions & corrections

| # | Question (who, date) | Answer | Resulting change |
| --- | --- | --- | --- |
| 1 | M0.3 says "CRUD minimum" but M1.1 is also an OpenAPI contract — overlap? | Split: M0.3 = surface (ops/errors/params/auth); M1.1 = document model properties (additive). Spec is one file both tasks touch. | §2.7 |
| 2 | | | |

## 7. Approval record

| Date | Who | Decision | Evidence |
| --- | --- | --- | --- |
| 2026-10-06 | user | **APPROVED** — 7-op CRUD surface, RFC 9457 errors, versions ops, kin-openapi test dep accepted | this conversation |

## 8. Consequences & rollback

- First artifact under `docs/openapi/`; once approved, M7.4 codegen and gateway handlers bind to it.
- kin-openapi joins the dep inventory (test-only — no runtime surface).
- Rollback: revert the YAML + test before any handler implements it (nothing does yet).
- **Done when**: user approves → spec written + validation test green in CI → M0.3 closed.
