# plan/04 — Flow Diagrams

## 4.1 Definition lifecycle (create → publish)

```
admin                  gateway            form-definition         DB(formdef)      outbox→bus
 │  POST /v1/definitions  │                    │                      │                 │
 ├───────────────────────▶│ (corr-id injected) │                      │                 │
 │                        ├───────────────────▶│ INSERT draft         │                 │
 │                        │                    ├─────────────────────▶│                 │
 │                        │                    │ ◀────────────────────┤ id              │
 │                        │ ◀── 201 {id, status: draft}                               │
 │  POST .../{id}/publish │                    │                      │                 │
 ├───────────────────────▶│───────────────────▶│ BEGIN tx             │                 │
 │                        │                    │  UPDATE status=       │                 │
 │                        │                    │    published, ver++   │                 │
 │                        │                    │  INSERT outbox        │                 │
 │                        │                    │    forms.v1.           │                 │
 │                        │                    │    definition.published                    │
 │                        │                    │ COMMIT                │                 │
 │ ◀── 200 {version: N}   │◀───────────────────│                      │  RELAY          │
 │                        │                    │                      │  poll→publish▶  │
```

Rule: **DB change + outbox write in the same tx.** Event cannot be lost; delivery is
at-least-once; consumers dedupe.

## 4.2 Submission lifecycle (end user)

```
user                gateway      PEP            submission svc        policy PDP
 │ GET /v1/forms/:id   │            │                 │                   │
 ├────────────────────▶│ resolve    │                 │                   │
 │                     ├───────────▶│ can(user,read,  │                   │
 │                     │            │  form/def-N)     │── ReBAC + OPA ──▶│
 │                     │            │◀──────────────── decision          │
 │                     │            │ allow + scope    │                   │
 │                     ├───────────▶│                 │ GET definition ver│
 │                     │            │◀────────────────│ (version pinned)  │
 │ ◀── 200 def + rules  │           │                 │                   │
 │ POST /v1/submissions │            │                 │                   │
 ├────────────────────▶│───────────▶│                 │ validate vs schema│
 │                     │            │                 │ evaluate rules    │
 │                     │            │                 │ classify PII      │
 │                     │            │                 │ write submission  │
 │                     │            │                 │ outbox submitted  │
 │ ◀── 202 {submission_id}          │                 │                   │
 │ POST /v1/submissions/:id/approve │                 │                   │
 ├────────────────────▶│───────────▶│                 │ request release   │
 │                     │            │                 ├─── decision ─────▶│
 │                     │            │                 │◀── allow/deny ────│
 │ ◀── 200 {decision, consent_id}   │                 │ attribute release │
```

PEP is the gate: nobody reaches data without a decision. Approvals carry consent records.

## 4.3 Event pipeline (outbox → bus → consumers)

```
Service A (tx)                NATS JetStream                     Service N
 ┌─────────────────┐   outbox row   ┌─────────────────────┐  consumer  ┌────────────────┐
 │  update table   │ ─────────────▶ │ stream FORMA         │──────────▶│ durable consumer│
 │  insert outbox  │   (pending)    │ subjects *.v1.>      │ fetch+ack │ dedupe event_id │
 └────────▲────────┘                └─────────────────────┘           └────────────────┘
          │ relay: poll pending → publish → mark published
          │ on publish error row stays pending, retried next tick
          │ poison msgs → forma.dlq after N nacks
```

## 4.4 Correlation & audit trail

```
HTTP request                     ─────────────────────────────────────────────▶
X-Request-ID (gen/forward @gateway)
   │
   ├─▶ headers into every service
   ├─▶ stored in DB rows (request_id)
   ├─▶ into envelope (event_id)
   └─▶ into log lines (slog)
audit service appends every envelope keyed by event_id (unique) → full trail
reconstructable: one request id → all events → all rows changed.
```

## 4.5 Version pin guarantee

A submission references `definition_id + version`. Later edits never mutate published blobs,
so replay/verify of a submit is deterministic even after many later versions exist.