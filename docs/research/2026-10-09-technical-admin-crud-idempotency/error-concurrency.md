# Error model, validation responses, and optimistic concurrency (admin CRUD, Go/Postgres)

> Axis of `docs/research/2026-10-09-technical-admin-crud-idempotency.md`.
> Sources cited inline; confidence ladder High/Medium/Low; tiers Primary/Established/Low.

The mainstream answer for HTTP API errors is now settled: RFC 9457 "Problem Details for HTTP APIs"
obsolesces RFC 7807 with an unchanged wire format and defines a small JSON object serialized as
`application/problem+json` ([RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html), Primary).
The standard members are `type` (URI identifying the problem kind, defaults to `about:blank`),
`title` (short human summary), `status` (the HTTP code, duplicated for convenience), `detail`
(occurrence-specific explanation), and `instance` (URI identifying this occurrence); any other
members are *extension members* that consumers must ignore if unknown
([RFC 9457 §3.1](https://datatracker.ietf.org/doc/html/rfc9457.html), Primary). The RFC's own
validation example uses an `errors` extension array whose members carry `detail` plus a JSON
Pointer `pointer` into the request body — this is the pattern most API guides independently
recommend ([apiguide.dev](https://apiguide.dev/specifications/problem-details/), Established).

The alternative family is Google's `google.rpc.Status` model (AIP-193), which requires a canonical
gRPC code plus an `ErrorInfo` detail carrying a stable `reason` (UPPER_SNAKE_CASE, ≤63 chars) and a
`domain`, with dynamic context in `ErrorInfo.metadata` so machine actors never parse prose
([AIP-193](https://google.aip.org/193), Primary). AIP-193's key transferable lesson is that the
machine-readable identifier (`reason`/`domain`) is the *contract* and must be stable, while the
human `message` must not leak internals. It also mandates "no partial errors" and the precedence
rule: check permission before existence, so an unauthorized caller gets 403/`PERMISSION_DENIED`
whether or not the resource exists — directly relevant to Asmita's deny-closed posture.

## Status mapping

RFC 9110 defines the semantics Asmita should map to ([RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html),
Primary): 400 is a malformed/unparseable request; 422 "Unprocessable Content" is a well-formed
request whose *semantics* are wrong (the natural home for field validation failures — RFC 9457's
own example pairs 422 with the `errors` array); 409 Conflict is for a request that conflicts with
the current resource state (duplicate unique key, concurrent edit via a business rule); 412
Precondition Failed is specifically a failed `If-Match`/`If-None-Match` precondition; 404 is
"no such resource". 428 Precondition Required exists so a server can *demand* conditional writes
to avoid lost updates, and is optional — clients cannot rely on it
([RFC 6585 §3](https://httpwg.org/specs/rfc6585.html), Primary). 429 with `Retry-After` is the
rate-limit signal; clients should not retry non-idempotent requests on 429/500 without an
idempotency key, which is exactly why the idempotency axis exists.

## Validation error representation

Field-level errors are conventionally returned as an array of `{detail, pointer}` objects using
JSON Pointer (RFC 6901) into the request body, as RFC 9457 itself demonstrates; query/form fields
are addressed with `parameter` and header failures with `header` in some APIs
([apiguide.dev](https://apiguide.dev/specifications/problem-details/), Established). JSON:API
takes the same shape with a `source.pointer` member ([JSON:API errors](https://jsonapi.org/format/#errors),
Primary). The security-relevant rule from OWASP API Security Top 10 is to avoid echoing
sensitive/invalid values back (API4: Unrestricted Resource Consumption and API8: Security
Misconfiguration include verbose-error/leakage guidance) — Asmita should report *which field* is
invalid and *why*, never the rejected secret or an internal DB error
([OWASP API Security Top 10 2023](https://owasp.org/API-Security/editions/2023/en/0x11-t10/),
Established). `detail` must not be a stack trace; `type` URIs should be stable API contract.

## Optimistic concurrency

The canonical mechanism is `ETag` + `If-Match`: the server emits an opaque checksum that is
guaranteed to change when the resource changes; on a modifying request the client sends the value
back and the server returns 412 if it no longer matches ([AIP-154](https://google.aip.dev/154),
Primary; [RFC 9110 §13](https://www.rfc-editor.org/rfc/rfc9110.html), Primary). AIP-154 also
defines the two governance choices: omit-the-ETag may be permitted (default) or *required* (reject
with 400), and `If-None-Match` on GET yields 304 when unchanged. For a Postgres-backed admin API
the practical implementation for a *strong* ETag is a monotonic `version` column (or the row's
`updated_at` at microsecond precision) folded into the resource representation; a bare
`updated_at` is weaker because two updates within the same transaction timestamp can collide,
whereas a `bigint version` incremented on every write is exact and cheap. Neither AIP nor RFC
prescribes the column; this is an implementation choice.

## Logging and leakage

Stable machine codes should be a small closed set (e.g. `invalid_request`, `validation_failed`,
`not_found`, `already_exists`, `idempotency_conflict`, `precondition_failed`, `internal`) mapped to
status codes in one place; the wire body carries the code + safe detail, while the full DB error
goes to `slog` only. This matches Asmita's STRUCTURE §6 logging rule (no token/secret material)
and OWASP's guidance ([OWASP API Security Top 10 2023](https://owasp.org/API-Security/editions/2023/en/0x11-t10/),
Established).

## Conflicts noted

- RFC 9457 vs `google.rpc.Status`: incompatible wire shapes. Asmita must pick one; RFC 9457 is the
  better fit (plain JSON + `net/http`, no protobuf runtime) while borrowing AIP-193's
  stable-machine-code discipline.
- 400 vs 422 for validation: RFC 9110 keeps both valid; the field-validation convention is 422,
  but some guides use 400. Pick 422 for body-field validation, 400 for unparseable JSON.

## Gaps

- No source prescribes a Go-specific implementation; mapping errors→problem objects is hand-rolled.
- AIP-154 does not say whether to prefer ETag or a `version` field for Postgres; that is our call.

## Recommendation for Asmita M1.5

Adopt RFC 9457 `application/problem+json` with a `code` extension (stable machine string) plus an
`errors[]` array of `{pointer, detail}` for validation, mapping malformed JSON→400,
validation→422, missing→404, duplicate/concurrent→409, and unknown errors→500 (never leaking DB
detail). For optimistic concurrency, **defer ETag/If-Match to a later milestone**: admin CRUD at
M1 operates on a single trusted (dev-only) actor and the role/version semantics are not yet
modelled; a `version` column added now would be speculative (STRUCTURE rule 10). Document the
deferral and the intended `version`-column approach so M3/lock-in can add it without a wire break.
