# plan/03 — Architecture

## Container diagram

```
┌──────────────────────────────────────────────────────────────────────────────┐
│                          CONTROL PLANE (shared)                               │
│                                                                              │
│   ┌──────────────┐   ┌──────────────────┐   ┌─────────────────┐             │
│   │  TENANT SVC   │   │  POLICY ENTRY    │   │  CATALOG         │             │
│   │ tenants, keys,│   │  PDP decisions   │   │  federated config│             │
│   │ quotas, cells │   │  (ReBAC + OPA)   │   │  (cells, themes) │             │
│   └──────────────┘   └──────────────────┘   └─────────────────┘             │
│                                                                              │
│   ╔══════════════════════════ EVENT BUS ════════════════════════════════╗   │
│   ║          NATS JetStream — stream FORMA                                ║   │
│   ║  forms.v1.>  submissions.v1.>  policy.v1.>  identity.v1.>  scim.v1.>  ║   │
│   ║  tenant.v1.>  audit.v1.>   (DLQ subject: forma.dlq)                    ║   │
│   ╚══════════════════════════════════════════════════════════════════════╝   │
└──────────────────────────────────────────────────────────────────────────────┘

┌────────────────────────────────── REGION CELL ──────────────────────────────────┐
│  end users ──▶ GATEWAY ──▶ PEP ──▶ AUTH(Z) ──▶ SERVICES ──▶ SERVICE DBs        │
│                         (chi)   (policy        (identify                     │
│                                  guard)         caller)                       │
│                                                                              │
│   SERVICES                                                                   │
│   form-definition (DB: formdef)   ← owns engine (docs 05)                    │
│   submission       (DB: subms)    ← owns submissions + consent                │
│   policy           (DB: policy)   ← PDP + tuples                              │
│   audit            (DB: audit)    ← append-only ledger, consumes all events   │
│   scim             (DB: scim)     ← SCIM 2.0 + importers                      │
│   notif/webhook    (DB: webhook)  ← outbound delivery + retries               │
│                                                                              │
│   ⚠ hardest rule: services NEVER read/write another service's DB.            │
└──────────────────────────────────────────────────────────────────────────────┘
```

## Service map

| Service | Owns | DB | Notes |
| --- | --- | --- | --- |
| `gateway` | routing, corr-id, tenant resolution | — | stateless, in Section 0 |
| `form-definition` | definitions, versions, publish, engine | `formdef` | Sections 0–2 |
| `submission` | submissions, drafts, PII flags, consent | `subms` | Section 3 |
| `policy` | ReBAC tuples, OPA bundles, decisions | `policy` | Section 4 |
| `audit` | append-only ledger of all envelopes | `audit` | Section 0 |
| `scim` | SCIM 2.0, importers, provisioning | `scim` | Section 6 |
| `notif/hook` | webhooks, retries, dedupe | `webhook` | Sections 6–7 |
| `tenant` | tenants, cells, quotas, keys | `control` | control plane, Section 5 |

## Tenant architecture (planned)

- **Control plane**: tenant catalog + config + policy entry (shared across cells, read-mostly).
- **Cells**: a full service stack per region; data plane only. Default bridge (pooled, RLS)
  tier; opt-in silo tier per tenant. Pattern mirrors Okta cells + AWS silo/pool/bridge.
  Detailed in doc 06.

## Deployment shape (dev)

- One Docker Compose (`deployments/compose`): Postgres 16 + NATS with JetStream.
- Services run locally via `go run`, joined by `go.work`. Production topology decided later,
  shaped by cells (Section 5).

## Key architectural rules

1. Every business change + outbox insert happens in ONE local transaction.
2. Events are at-least-once; consumers dedupe on `event_id`.
3. Gateway owns correlation; services log and store it.
4. PEP sits in front of all data-access services; PDP (policy) is the only place that decides.