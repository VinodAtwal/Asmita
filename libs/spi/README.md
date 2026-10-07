# libs/spi — seam interfaces + registries

> Per docs/templates/module-readme.md. Small cross-cutting lib: no `migrations/`, no events.
> Rule: core code depends on interfaces in `libs/spi`, never on a concrete implementation;
> defaults live in owning modules; `cmd/pramanik` wires the registry.

## Role (one line)

Where the Pramanik SPI seams live: a narrow interface + a named registry + a default, so a
module (or `cmd/`) can swap an implementation without touching its consumers.

## Responsibilities

- `Publisher` (the outbox fan-out seam): `Publish(ctx, evbus.Event) error`. Consumers (e.g.
  `modules/audit.Relay`) depend only on this; the destination may be an inbox table (default),
  NATS, or a webhook without the relay changing (D006).
- `Register(name, impl)` / `SetDefault(name)` / `Default()`: thread-safe registry; registering
  a name twice or selecting an unregistered default fails loudly (no silent replacement).
  `DefaultPublisher = "inbox"`.

## Non-goals

- No implementations of the seams here (they live in owning modules — the inbox publisher is
  in `modules/audit`); no broker code; no config.

## Schema / DB

None — intentional shape exception (lib, not data-owning module).

## Contracts

- **Exposes**: `Publisher`, `DefaultPublisher`, `Register`/`SetDefault`/`Default`.
- **Consumes**: `libs/evbus.Event` (envelope). Resolved via `go.work`, not a `require`.

## Events

None.

## Dependencies

None (Pramanik-only; `evbus` via go.work). Inventory: `STRUCTURE.md` §5.

## Invariants

1. A seam never names its implementations; the registry names them.
2. Override test (`publisher_test.go`) proves: swap via `SetDefault`, consumer code unchanged
   — the STRUCTURE §1 line-33 requirement materialized.
3. Duplicate register = error; unregistered default = error.

## Paths

`libs/spi/publisher.go` (+ `publisher_test.go`).

## Milestones touched

M0.6 (spi scaffold + Publisher seam + override proof).