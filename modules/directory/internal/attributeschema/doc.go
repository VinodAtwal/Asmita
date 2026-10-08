// Package attributeschema is the compiled, server-side-only authority over the
// per-tenant attribute schema (010 M1.3, APPROVED). The tenant publishes a
// declarative spec document (010 §3.2); Compile turns it into a sealed,
// read-only Schema — the ONLY validation authority for the two jsonb bags on
// directory.users (user_metadata / app_metadata). There is no DSL eval and no
// pluggable engine (D008 §4 seals compiled): this package is deliberately NOT
// an SPI seam at M1.3 (010 §6, rule 10 — extract at second use).
//
// The package is stdlib-only. Every error is bag-agnostic and never contains
// attribute values (§5): names and rule verdicts only.
package attributeschema
