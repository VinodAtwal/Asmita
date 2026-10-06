# Deep research — modular architecture & delivery phasing for Pramanik

- **Type**: technical · **Date**: 2026-10-06 · **Requested by**: design of D001 (modular design) + milestone rewrite
- **Scope**: (a) how comparable form/IAM platforms modularize, (b) modular monolith vs
  microservices for a Go platform at our stage, (c) Go SPI/plugin patterns, (d) outbox/NATS
  delivery guarantees, (e) vertical-slice milestone phasing
- **Method**: parallel web search fan-out, multi-source validation; claims below carry source
  URLs and confidence. Conflicts flagged, not smoothed over.

---

## 1. Comparable platforms: how they actually ship

| Platform | Shape | Evidence |
| --- | --- | --- |
| **ZITADEL** (Go IAM) | **Single Go binary, modular internals** — `internal/{command,query,auth,authz,user,org,…}`; CQRS + event store; "All-in-One makes operating ZITADEL simple" | [zitadel.com/docs/concepts/architecture/software](https://zitadel.com/docs/concepts/architecture/software), [zitadel wiki](https://github.com/zitadel/zitadel/wiki/Software-Architecture), [kb.ekarisky.com](https://kb.ekarisky.com/secrets/zitadel/architecture/) — **High** |
| **Ory** (Kratos/Hydra/Keto) | Split headless Go services from day one | [kb.ekarisky.com identity comparison](https://kb.ekarisky.com/secrets/comparisons/identity-providers-comparison/) — Medium |
| **Keycloak** | One Java server, mature **Java SPI** ecosystem (interface + registry, compile-time) | same comparison — Medium |
| **Form.io** | Form = JSON document; core data-processing engine is a **separate isomorphic lib**; server validates against same schema client renders; sandboxed JS for untrusted logic | [formio/core](https://github.com/formio/core), [form.io schema architecture](https://form.io/features/form-from-json-schema/) — Medium |
| **JSON Forms** | **UI-framework-independent core** (`@jsonforms/core`) + thin renderer bindings + swappable renderer sets — the closest analogue to our `libs/engine` + SPI | [jsonforms.io/docs/architecture](https://jsonforms.io/docs/architecture) — High |
| **Orbeon** | Builder / Runner / XForms-processor separated; form definition versioning + lifecycle | [orbeon-forms](https://github.com/orbeon/orbeon-forms/) — Medium |

**Takeaways**: (1) Go IAM peers we admire (ZITADEL) ship **one binary with hard internal
modules**, not 8 processes; (2) extensibility = interface + registry compiled in (Keycloak SPI,
K8s admission/scheduler plugins, Telegraf) — not dynamic `.so`; (3) the engine must be a
UI/service-independent core with thin adapters — already our `libs/engine` plan; (4) Form.io's
public problems confirm our model choices: schema ≠ submission, versioned immutable
definitions, one schema driving client+server validation.

## 2. Modular monolith vs microservices (the central decision)

Converging guidance across sources (**High** confidence — many independent sources agree):

- **"Monolith first"** — split only when the pain of staying together outweighs splitting;
  premature microservices lock in boundaries you don't understand, and wrong boundaries cost
  far more across a network than across packages
  ([Go reference](https://go.ehabterra.com/cloud/microservices-basics/),
  [gofaq.org](https://www.gofaq.org/en/monolith-vs-microservices-in-go-when-to-split/),
  [daveamit.com](https://daveamit.com/posts/2026-02-13-modular-monolith/)).
- **Split for organizational/scaling reasons, not fashion.** Below a couple dozen engineers
  the distributed trade is rarely worth it ([daveamit.com](https://daveamit.com/posts/2026-02-13-modular-monolith/),
  [Fowler MonolithFirst](https://go.ehabterra.com/cloud/microservices-basics/)).
- **Go-specific middle ground that matches our repo**: multiple Go modules glued by `go.work`,
  **contract modules** (interfaces + DTOs only, zero deps), in-process calls now, network
  transport swapped in later — "compiler prevents boundary violations"; `go.work` is a
  **committed architectural artifact**, not a dev convenience
  ([pivaldi white paper](https://github.com/pivaldi/go-modular-monolith-white-paper)) — **High**.
- **Enforcement recipe for module boundaries in one process**: modules never import each
  other; composition root wires everything; nested `internal/` per module; schema-per-module,
  **no cross-module FKs or JOINs**; a `go list` test guards the import graph (Go does NOT
  enforce sibling-package boundaries on its own); interfaces belong to the *consumer*
  ([daveamit.com](https://daveamit.com/posts/2026-02-13-modular-monolith/),
  [clean-modularmonolith-go](https://github.com/rai-wtnb/clean-modularmonolith-go)) — **High**.
- Durability is **not** a later "swap": in-process events → real queue means idempotent
  handlers + outbox — **decide day one** (we already do: outbox + `event_id` dedupe) —
  [daveamit.com](https://daveamit.com/posts/2026-02-13-modular-monolith/) — **High**.
- Modular-monolith pitfalls to avoid: shared models across modules, direct DB access across
  module tables, circular deps, god modules, synchronous over-coupling
  ([alamrafiul.com](https://alamrafiul.com/posts/go-modular-monolith/)) — Medium.

**Conflict flagged**: our plan docs (03-architecture) specify **8 services, one DB each, from
day one**; research + ZITADEL's example + plan/02's own risk #11 ("over-distributing early")
argue for a **single deployable with module boundaries first**, extraction later. The Ory path
(proper microservices) remains valid for large teams — not our current stage. Resolution →
**D001** (`docs/designs/00-global/001-modular-design.md`, approved 2026-10-06).

## 3. Extensibility (SPI) in Go — what actually ships

Source-convergent (**High**): three real patterns —
([dev.to plugin patterns](https://dev.to/gabrielanhaia/building-a-plugin-system-in-go-without-plugin-3-patterns-that-actually-ship-133d)):

1. **Compile-time registration** (interface + `map` registry + `init()`/explicit `Register`,
   blank-import wiring): zero overhead, type-safe, auditable — *"boring, right answer"* when
   extensions are first-party. Used by **Telegraf** (global registries + `all.go` blank
   imports + factory funcs), **Kubernetes** (14 narrow scheduler extension-point interfaces,
   factory registry wired at startup), `database/sql` drivers, `go-extpoints`.
2. `go-plugin` subprocess/gRPC — only for third-party isolation.
3. WASM (wazero) — only for untrusted/sandboxed extensions.
4. stdlib `plugin` (`.so`) — **do not ship** (toolchain/OS restrictions, no sandbox).

Kubernetes lesson worth copying: **narrow ISP interfaces — 1–3 methods per seam**, plugins opt
in to only what they need via type assertion; that's why its extension model grows without
breaking ([panos-zamos.github.io](https://panos-zamos.github.io/go/docs/projects/kubernetes/interfaces/)).
This validates our 8 small SPI seams over one god-interface — confidence **High**.

## 4. Outbox + NATS JetStream delivery (confirming our rules)

From NATS official docs ([publishing](https://docs.nats.io/learn/jetstream/publishing.md),
[advanced publishing](https://docs.nats.io/learn/jetstream/advanced-publishing),
[JetStream concept](https://docs.nats.io/concepts/jetstream)) — **High** (primary source):

- `PubAck` = storage proof only, **not** delivery; storage ≠ delivery — never mark business
  outcome on publish ack.
- Retry after timeout **must** reuse a stable `Nats-Msg-Id` (dup window default **2 min**) or
  you store duplicates; consumers still dedupe on `event_id` (our rule) — belt and braces.
- Consumers: durable pull + explicit ack → at-least-once; redelivery on missing ack.
- Outbox relay + inbox/inbox-style dedupe table is the canonical Postgres+NATS pairing
  ([natsbox](https://github.com/ademboukabes/natsbox),
  [nats-pubsub inbox-outbox](https://github.com/attaradev/nats-pubsub/blob/main/docs/patterns/inbox-outbox.md)) — Medium (community, but matches NATS docs).

**Implication**: M0.7/M0.9 should assert `Nats-Msg-Id` = `event_id` in the relay — add to
"Done when".

## 5. Delivery phasing — vertical slices, not layer cakes

Convergent (**High**):

- **Decompose by feature slice, not technical layer**; every task must let a real user *do*
  more than before; "layer cake disguised as slices" is the named anti-pattern; first task =
  a **walking skeleton** (thinnest real end-to-end path, production-quality happy path)
  ([gsd-core planner](https://github.com/open-gsd/gsd-core/blob/next/gsd-core/references/planner-mvp-mode.md),
  [groundwork vertical-slice skill](https://github.com/etr/groundwork/blob/main/skills/vertical-slice/SKILL.md)).
- Roadmaps should be **proof gates**: each stage retires a specific risk and leaves artifacts
  that make the next stage cheaper; thin vertical slice before MVP launch
  ([wolf-tech.io](https://wolf-tech.io/blog/development-application-roadmap-from-mvp-to-scale)).
- Acceptance test for a plan: *"after Task N, can a real user do something they could not do
  after Task N-1?"* — else re-cut
  ([gsd-core](https://github.com/open-gsd/gsd-core/blob/next/gsd-core/references/planner-mvp-mode.md)).

**Implication for MILESTONES.md**: restructure into **development parts** — each part = goal
(user story) + proof gate (demo) + risk retired + required design docs; add per-task
**Depends** column so parallel-safe work is visible (multi-agent friendly); our M0.9
(`make demo`) is already a good tracer — keep and make the pattern explicit for every part.

---

## Synthesis — what we adopt

| # | Finding | Action |
| --- | --- | --- |
| 1 | One binary + hard modules first; extract on trigger (ZITADEL, Fowler, plan/02 risk #11) | design **D001** (approved 2026-10-06): modular monolith, contracts + events keep extraction cheap |
| 2 | `go.work` + contract modules + compiler-enforced boundaries | keep our multi-module layout; add boundary test (`go list`) in M0.2 |
| 3 | Schema-per-module, no cross-boundary FK/JOIN | replaces "8 databases on day one"; task M5.3 still owns tiering later |
| 4 | SPI = narrow interfaces + compile-time registry (K8s/Telegraf/Keycloak) | confirms the SPI-seam table (`pramanik-structure`); no dynamic loading |
| 5 | `Nats-Msg-Id` = `event_id`; dup window awareness | add to M0.7 / M0.9 *Done when* |
| 6 | Vertical slices + proof gates; anti layer-cake | milestone rewrite: Parts 1–9 with goals/proofs/depends |
