# Dependency rules & enforcement

> **Pointer + enforcement map.** The *rules* are owned by `docs/STRUCTURE.md` §2 rules 1, 2, 4 and
> 6 — they are **not re-listed here**. What this page adds is the mapping from each rule to the
> **executable guard** that enforces it, so "the rule exists" and "the rule is checked" are the
> same statement. That mapping had no home before this file.

## Enforcement map

| Rule (owner: `docs/STRUCTURE.md` §2) | Guard | Runs in | What it catches |
| --- | --- | --- | --- |
| **1** — one `go.mod` per module/lib; only `cmd/` wires modules | `scripts/check-boundaries.sh` (`make boundary`) | `make check`, CI | A module importing another module's non-`contract/` package; a lib importing a module; a plugin importing `cmd/` |
| **2** — one owner per data store; no cross-schema access | `scripts/check-boundaries.sh` + isolation matrix tests (`modules/directory/isolation_integration_test.go`) | `make boundary`, `make test-integration` | Cross-module table access surfaces as a boundary or isolation-test failure |
| **4** — events are the contract; sync calls only through `contract/` | `scripts/check-boundaries.sh` | `make boundary`, CI | Any import of another module outside its `contract/` package (`go list -deps -test` graph) |
| **6** — extensibility = interface + registry + default; core never hard-codes a seam | Override tests + `plugins/<name>` (per seam) | `make test` | A seam with no shipped default, or a core that imports a specific provider |
| Engine firewall — the OIDC/JOSE/WebAuthn engines stay swappable | `scripts/check-boundaries.sh` (authn firewall section) **and** `modules/authn/firewall_test.go` (negative tests) | `make boundary`, `make test` | Any import of `zitadel/oidc`, `go-jose`, or `go-webauthn` outside the allow-listed packages |
| Workspace integrity — every module is reachable and builds | `make build` + `make vet` (iterating `go list -m`) | `make check`, CI | A module added to disk but not to the workspace, or a compile/vet failure |

## Why an enforcement map

A rule stated only in prose is a rule that erodes. `docs/STRUCTURE.md` §2 states *what* must hold;
this table states *which executable guard fails when it does not*. Each row is a guard that
already exists and runs in CI — no rule is listed as enforced without a guard that actually runs.

Owner of the guards: the files named in the **Guard** column. Owner of the rules: `docs/STRUCTURE.md` §2.
