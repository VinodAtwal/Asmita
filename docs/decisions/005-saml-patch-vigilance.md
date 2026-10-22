# 005 — SAML library posture: `crewjam/saml` frozen, `goxmldsig` floor, swap criteria

- **Status**: accepted (M2.6) <!-- proposed · accepted · superseded -->
- **Date**: 2026-10-22
- **Owners**: M2.6 SAML-SP design (`docs/designs/M2-authentication/031-saml-sp.md`)
- **Related**: `docs/STRUCTURE.md` §5 (deps `crewjam/saml`, `russellhaering/goxmldsig`, `beevik/etree`); `docs/designs/M2-authentication/031-saml-sp.md` §3.1, §3.4, §4 D1, §8.1 Q3; `docs/research/2026-10-22-technical-saml-sp/` §`patch-vigilance`; `docs/decisions/004-webauthn-rp-id-subdomain.md`

## Context

Asmita ships a SAML 2.0 **Service Provider** (M2.6). The only mature Go SAML SP library is
`github.com/crewjam/saml`. Its posture is the problem this ADR makes explicit and bounds:

1. **`v0.x`** — breaking changes are permitted by the module's own contract.
2. **Upstream is frozen** — `crewjam/saml`'s `main` has seen no commit since 2025-05-09.
3. **It cannot deliver its own security fix.** Every published version (v0.4.14, v0.5.0, v0.5.1)
   *and* its unreleased `main` pins a `goxmldsig` inside the affected range of
   **CVE-2026-33487 / GHSA-479m-364c-43vc** (`GO-2026-4753`, CVSS 8.1, CWE-347/CWE-682,
   published 2026-03-18). The defect: `validateSignature` takes the address of a range loop
   variable, so the verified `Reference` always resolves to the **last** reference in
   `SignedInfo` — an attacker can substitute the content of one signed element for another and
   the signature still validates. The upstream fix PR (`crewjam/saml#662`) is open and cannot
   land on a frozen branch.
4. **A fork is not a mitigation.** Teleport forked `crewjam/saml` and is *still* exposed at
   `goxmldsig` v1.4.0.

The fix lives in `goxmldsig` **v1.6.0+**. Asmita therefore cannot rely on
`crewjam/saml`'s own dependency resolution: it must carry the floor itself.

## Decision

1. **Pin `github.com/crewjam/saml` v0.5.1** as a **direct** dependency of `modules/authn`.
2. **Pin `github.com/russellhaering/goxmldsig` v1.6.1** as a **direct** dependency of
   `modules/authn` — a `require`, **not** a `replace`. Minimal version selection only ever
   *raises* a version, so the floor survives any later `go mod tidy` or a `go get` of a lower
   version; and it stays visible in our own `go.mod`, so `govulncheck`, `go list -m all` and every
   other scanner sees it. (A `replace` would hide the floor from the module graph.)
3. **Confine the SAML/XML surface to `modules/authn/internal/saml`.** The import firewall in
   `scripts/check-boundaries.sh` rejects `github.com/crewjam/saml*`,
   `github.com/russellhaering/goxmldsig*` **and** `github.com/beevik/etree*` in any other package;
   the rule is negative-tested in `modules/authn/firewall_test.go`. A security bump or a
   protocol-library swap therefore touches exactly one package. `etree` is in the rule because we
   parse the untrusted document ourselves (algorithm allow-list + structural pre-check) with the
   same XML library the SAML layer uses; it was already in the module graph via `crewjam/saml`, so
   making it a **direct** dependency adds no new module to the tree.
4. **Gate the floor with a test, not a scanner.** Test I12
   (`modules/authn/internal/saml/saml_integration_test.go`) resolves the module the way the build
   does (`go list -m -f '{{.Version}}' github.com/russellhaering/goxmldsig` in the module
   directory) and fails below **v1.6.0**. It is deterministic, offline and gating; it cannot be
   satisfied by a `replace`/indirect indirection.
5. **Do not fork.** The override is the ecosystem pattern (Grafana, ZITADEL and StackRox all pin
   the fixed `goxmldsig` directly). A fork would add a permanent maintenance surface to a
   repository that has no upstream cadence to track.

### Transitive-override invariant

**Invariants** (a change that breaks one of them is a regression, not a cleanup):

- The resolved `goxmldsig` version in `modules/authn` is **≥ v1.6.0** at all times.
- `modules/authn/go.mod` carries `github.com/russellhaering/goxmldsig v1.6.1` as a **direct**
  `require`. It is never demoted to an indirect dependency.
- No `replace` directive points at `goxmldsig` or `crewjam/saml`. A `replace` hides the version
  from `go list -m` in some shapes and defeats the scanners the ADR relies on.
- Test I12 stays green.

### Monitoring signals

| Signal | Source | Meaning |
| --- | --- | --- |
| `GO-2026-4753` / CVE-2026-33487 | `govulncheck`, GitHub advisories | the reference-substitution bypass — **the** signal this ADR exists for |
| Any new advisory for `crewjam/saml` or `goxmldsig` | GitHub advisories, deps.dev, OSV | a new CVE in the pinned tree |
| Upstream `crewjam/saml` activity | the repository's commit feed | unfreezing re-opens the upgrade path |
| Upstream `crewjam/saml#662` | the open fix PR | the library-side fix landing; it would let us drop the override |
| `goxmldsig` releases | the module's release feed | a version bump that we evaluate on every release |
| `govulncheck` findings attributable to the SAML tree | CI | any finding that names our two modules |

### Cadence

- **Per release**: re-run `govulncheck ./...` per module and read the SAML-tree findings; bump
  `goxmldsig` when a newer version exists and the release notes are compatible.
- **Monthly**: check the advisories and the upstream activity signals above.
- **Immediately** on any advisory affecting either library: evaluate within one working day.

### Escalation

1. **Advisory with a fix in `goxmldsig`** → bump the direct `require` to the fixed version, run
   `make check` + `make test-integration` (I12 asserts the floor), merge. No code change.
2. **Advisory with no upstream fix** → assess exploitability against our usage. If the class
   touches signature validation, disable the SAML surface (the routes are unwired in one commit
   — `031` §7.3) until a mitigation exists.
3. **Upstream unfreezes** → re-evaluate the swap criteria below and plan the migration in a
   dedicated task (not inside a patch release).

### Swap criteria

`crewjam/saml` is replaced when **any** of the following holds:

- The library is abandoned **and** the affected surface (assertion validation, SP metadata) is
  needed in a release.
- A CVE in the SAML tree has **no** fix available in `goxmldsig`/`crewjam` and cannot be
  mitigated at our layer (the mitigation must not be "we validate the signature ourselves" —
  that is the bug class the library exists to prevent).
- A maintained alternative implements the **SP** role with a conformance suite we can run
  (`crewjam/saml` itself is the only mature Go SP; `zitadel/saml` is IdP-only and
  `gosaml2` is a different API surface).

A swap is a **bounded rewrite of one package** (`modules/authn/internal/saml`) because of the
firewall decision (D3): the protocol library is never imported outside it. The seam the rest of
the module sees is `saml.Deps` / `saml.IDPStore` / `saml.Tracker` / `saml.Authorizer` /
`saml.SessionCreator` — none of them mention `crewjam` types.

### CI gate

- **Gating today**: test I12 (the `goxmldsig` ≥ v1.6.0 floor) + the import firewall
  (`scripts/check-boundaries.sh`, negative-tested) + `make check` / `make test-integration`.
- **Not gating yet**: a `govulncheck` exit-code gate. The repo's `go1.26.3` toolchain carries **21
  reachable standard-library findings** (fixed by `go1.26.10`), so a repo-wide `govulncheck` gate
  is red for reasons unrelated to SAML. Raising the toolchain floor is a repo-wide task that the
  user deferred (Q4, `031` §8.1) — it is **not** M2.6 scope and was **not** silently moved.
  The gate becomes adoptable when that bump lands.

## Consequences

- (+) The known exploitable bypass (CVE-2026-33487) is closed **now**, by a pin we own, asserted
  by a test that cannot be satisfied by indirection.
- (+) The blast radius of a SAML-library problem is one package — proven by the firewall rule and
  its negative test.
- (+) The maintenance duty is written down (signals, cadence, escalation, swap criteria) instead
  of living in a maintainer's head.
- (−) We own a dependency whose upstream is frozen; the ADR's duty is the price of that.
- (−) The `govulncheck` gate cannot be green until the toolchain is bumped — a **known, recorded**
  gap, not an oversight.

## Alternatives considered

- **Fork `crewjam/saml` and patch the CVE** (rejected): a permanent maintenance surface on top
  of a frozen upstream, and the same class of work as the patch itself. Teleport's fork is still
  exposed.
- **Hand-roll the SP on `etree` + `goxmldsig`** (rejected): re-implementing XML-DSig reference
  resolution is exactly the bug class `CVE-2026-33487` lives in (`031` §3.1).
- **Defer SAML until a maintained SP library exists** (rejected by the user, Q3): M2.6 is in the
  Part 3 proof gate; the residual risk is bounded by the firewall, the floor and this ADR.
- **Use a `replace` directive for the floor** (rejected): it hides the version from the module
  graph in some shapes and makes the scanners the ADR relies on unreliable.
- **Vendor the fixed `goxmldsig`** (rejected): the repo policy (2026-10-14) is committed
  `go.mod`/`go.sum`, no vendoring.
