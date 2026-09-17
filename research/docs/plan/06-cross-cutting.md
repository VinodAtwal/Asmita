# plan/06 — Cross-Cutting Concerns

## 6.1 Multi-tenancy

- Every row carries `tenant_id` + `region` from day one (even before enforcement).
- **Control plane**: tenant catalog, cells, config, keys, quotas (shared, read-mostly).
- **Cells**: full service stack per region; data plane only. Okta-style cells.
- **Tiers** (AWS silo/pool/bridge model): default tier is **bridge** (pooled DB, RLS-vector of
  tenants); opt-in **silo** tier gives a dedicated DB/hectare. Gateway routes by tenant.
- Enforcement grows: service-layer checks (Section 1) → RLS + cells (Section 5).

## 6.2 Event contracts

- Envelope schema in `libs/evbus`: `event_id, type, source, subject, tenant_id, region, time, data`.
- Subject naming: `domain.vN.event` (e.g. `forms.v1.definition.published`).
- Stream `FORMA` covers all subjects; schema registry for envelopes (Section 1).
- At-least-once delivery; consumers dedupe on `event_id`. Poison messages → `forma.dlq`.

## 6.3 Telemetry & observability

- Correlation: `X-Request-ID` generated at gateway, propagated everywhere, stored in rows,
  combined with `event_id` for trail reconstruction.
- Logs: `slog` JSON with correlation id in every line.
- OTel export (traces/metrics) is a Section 0 exit criterion; span links to event ids.

## 6.4 Security

- OIDC caller-identity in the gateway/auth layer (Section 4 wires decisions).
- PEP in front of every data service; PDP is the only decision-maker.
- Consent records travel with attribute releases; audit is append-only.
- Secrets via environment only; no secrets in repos.

## 6.5 Data & continuity

- Postgres per service; `golang-migrate` embedded migrations, `expand → migrate → contract`
  zero-downtime pattern.
- Backups: WAL/PITR, sync + async replication, pooled connections.
- DR target: **RPO ≤ 5 min, RTO ≤ 30 min** per cell; DR runbook in Section 8.
- Outbox is the recovery unit for consistency (event log survives partial failures).

## 6.6 Observability → audit pipeline

All services → outbox → bus → `audit` appends to ledger. Full request→event trail is always
reconstructible without changing prod behaviour.