# D026a — RP ID & multi-tenancy model (M2.3 sub-design)

| | |
| --- | --- |
| **Status** | `APPROVED` <!-- DRAFT · IN REVIEW · APPROVED · IMPLEMENTED · SUPERSEDED · REJECTED --> |
| **Task** | M2.3 — Passkeys/WebAuthn (issue #__) |
| **Author / date** | opencode, 2026-10-20 |
| **Approved by / date** | — |
| **Parent** | [`026-passkeys-webauthn.md`](026-passkeys-webauthn.md) — §5 shared decisions are normative |
| **Consumed by** | `026b`, `026c`, `026d`, ADR `004`, deploy runbook |
| **ADR** | [`docs/decisions/004-webauthn-rp-id-subdomain.md`](../../decisions/004-webauthn-rp-id-subdomain.md) |

## Why

**Problem.** WebAuthn binds every ceremony to an **RP ID that is a bare hostname** — path and port are
irrelevant to the ceremony, and the RP ID must equal or be a registrable suffix of the calling
origin. Asmita's shipped issuer is `path` mode: one host (`id.example.com`), many tenants at
`/t/{tenant}`. Under a single RP ID, (i) a tenant-A credential is structurally exercisable at
tenant-B's origin, and (ii) a WebAuthn authenticator stores **one discoverable credential per user
handle per RP ID**, so a user who is a member of two tenants can have one tenant's discoverable
passkey **silently overwritten** by the other's — a cryptographic-isolation failure that no
server-side check can fully repair. The W3C states "multiple independent applications on one host" is
**not a supported deployment pattern** ([w3c/webauthn #2457](https://github.com/w3c/webauthn/issues/2457);
research §4). This must be decided before any credential is ever created (you cannot migrate an RP ID
for an existing credential without losing it).

**Value.** This sub-design establishes the **scope boundary** for the entire M2.3 feature: it decides
the RP ID, the origin, the uniqueness key, and how the authentication manager is constructed per
tenant. It is what makes tenant isolation a **cryptographic** property (the browser/authenticator will
refuse to exercise a credential outside its RP ID) rather than a hand-maintained server invariant. It
feeds ADR `004` and the deploy prerequisite, and it is the precondition every other sub-design assumes
(`026b`'s `rp_id` column, `026c`'s origin binding, `026d`'s policy evaluation).

**Criticality & priority.** **Critical, now.** Blast radius if wrong: permanently unscopable
credentials and a silent cross-tenant credential-overwrite class. There is **no safe retro-fit** — the
RP ID is baked into every credential at registration. **Task id + Depends → Done when:** `026a` ·
`M2.1` → RP ID resolution returns `{slug}.{host}` per tenant in subdomain mode; path mode denies
WebAuthn; the manager is per-tenant and rejects a ceremony whose origin/RP ID differs. Product work,
now.

## 0. Preconditions
Parent `026` §0/§5. Specifically: `issuer.Resolver` already implements `mode="subdomain"`
(`New(base, mode, insecure)`, `Slug` = leftmost host label, `Issuer(slug)` =
`{scheme}://{slug}.{host}`, `LoginPath` = `/login`, `Mode()`); `AUTHN_ISSUER_MODE` is read in
`internal/config`; the gateway registers `/*` routes in subdomain mode (`mount.Deps.Routes`). Config
`AUTHN_ISSUER_BASE` is the base origin (`https://id.example.com`).

## 1. Scope
**In:** the RP-ID derivation (`RPID(slug)`, `Origin(slug)`, `RPName(slug)`), the per-tenant
`*webauthn.WebAuthn` construction policy (when to build, caching, origin list), the **deny-closed**
posture for `path` mode / non-registrable hosts, the `localhost` single-RP dev rule, validation that
the resolved RP ID is a valid registrable host, ADR `004`, and the documented deployment prerequisites.
**Out:** the credential schema (`026b`), the ceremony handlers (`026c`), policy keys (`026d`).

## 2. Fit in the global picture
One owner (`modules/authn`, new `internal/webauthn/tenant.go`). Extends `internal/issuer` **without
modifying it** (a sibling helper reads `Resolver.Mode()`/`Issuer(slug)` and derives the RP ID). ADR
`004` records the deployment-shape change; `STRUCTURE.md` §5 gains the `go-webauthn` pin. No module
boundary is crossed; the RP ID is derived purely from **already-verified** tenant resolution (the
issuer host/path), never from request headers or body.

## 3. Options considered

### 3.1 RP-ID strategy (Q1)
| Option | Trade-off | Evidence |
| --- | --- | --- |
| **R1 — subdomain-per-tenant RP ID** `{slug}.{host}` — **chosen** | Cryptographic per-tenant scoping; 016 ships the mode. Requires wildcard DNS + wildcard TLS + host resolution. | research §4; `issuer.go` |
| R2 — shared RP ID + invariants | No wildcard infra, but tenancy is an *application* invariant; needs five hand-maintained defences (challenge binds tenant; global credential-ID uniqueness; discoverable resolution + cross-tenant reject; audit tenant; no per-tenant RP name) and cannot stop the authenticator overwrite. | research §4 (fallback) |

**Chosen: R1** (user, 2026-10-20). This is the branch that removes a whole vulnerability class instead
of mitigating it.

### 3.2 Manager construction
| Option | Trade-off |
| --- | --- |
| One process-wide `*webauthn.WebAuthn` with origin list | Rejected: a single RP ID for all tenants — that *is* R2. |
| **Per-tenant manager derived from the RP ID, memoised** — chosen | One manager per `(slug, rp_id)`; built from `tenantconfig.Effective` (for RP name/attestation/UV later). Small, cacheable, no shared mutable state. |

### 3.3 Path-mode behaviour
| Option | Trade-off |
| --- | --- |
| Fall back to a shared RP ID (R2) silently | Rejected: silent tenancy downgrade; violates D1. |
| **Deny-closed: `/webauthn/*` 404, no passkey affordance** — chosen | Fail-closed per STRUCTURE rule 7; a path-mode deployment simply has no passkeys and says so (UX G-series/onboarding surfaces the disabled state). |

## 4. Reasoning & best practices
- Derive the RP ID from the **issuer**, not the request `Host` header, so a spoofed host cannot change
  the RP scope: `slug` comes from verified tenant resolution; `host` comes from `AUTHN_ISSUER_BASE`.
- Validate the derived RP ID is a plausible registrable host (no scheme/port/path, ≤ 253 chars,
  label-valid) at boot **and** per resolution; reject with a logged, fail-closed error otherwise.
- Keep `localhost` explicitly single-RP: in dev, `AUTHN_ISSUER_MODE=subdomain` with base
  `http://localhost:8080` is **not** valid (no subdomain), so dev uses **path mode + an explicit
  `AUTHN_WEBAUTHN_DEV_RPID=localhost` override for a single dev tenant**, clearly marked dev-only and
  **refused when `AUTHN_INSECURE` is false**. This preserves a usable dev loop without weakening prod.
- rpId/origin must be passed to the library via `WithRegistrationOrigin`/`WithLoginOrigin` (v0.18.2
  origin-binding) so a response collected at another origin cannot complete the ceremony.

## 5. Standards adherence
- **W3C WebAuthn L2/L3 §5.1.3 / §5.2.1**: RP ID is a valid domain string; origin must be equal to or
  a registrable-domain suffix of the RP ID.
- **W3C `RelatedOrigins` / origin binding** (v0.18.2): verify the ceremony origin against the
  configured origin, narrowed by `WithRegistrationOrigin`/`WithLoginOrigin` (research §1).
- **ADR `001`** (schema-per-tenant escalation) is the tenancy philosophy this mirrors at the
  cryptographic layer: isolation is structural, not conditional.

## 6. Attack vectors
| Vector | Mitigation |
| --- | --- |
| Attacker controls the request host and changes RP scope | RP ID derived from the issuer base + verified slug, never from `Host` |
| Subdomain takeover → attacker origin shares RP ID | Wildcard TLS + DNS are owned by the operator; document the takeover risk in ADR `004`/runbook (a wildcard cert alone does not grant DNS control; DNS takeover is the real risk and is an ops control) |
| Path-mode deployment accidentally serving WebAuthn under a shared RP ID | Deny-closed (§3.3): `/webauthn/*` 404 in path mode unless the explicit dev override is set |
| A ceremony response from another tenant's origin | Origin bound per ceremony; library rejects a mismatch (`026c` §7.4) |
| `localhost` override leaking to prod | Override refused unless `AUTHN_INSECURE=true`; startup warning logged |

## 7. Detailed design

### 7.1 Package layout (new file)
```
modules/authn/internal/webauthn/
  tenant.go        # RPID/Origin/RPName derivation + Manager cache (this doc)
  manager.go       # per-tenant *webauthn.WebAuthn construction (026c uses it)
  errors.go        # ErrWebAuthnDisabled, ErrInvalidRPID
```
`tenant.go`/`manager.go` import `go-webauthn/webauthn` — the **firewall boundary** (D12). Nothing
outside `internal/webauthn` (and its handler/glue) may import the library or `protocol` types.

### 7.2 The derivation API (exact signatures)
```go
package webauthn

import (
    "errors"
    "net/http"
)

var (
    // ErrWebAuthnDisabled is returned when the deployment cannot scope
    // credentials per tenant (path mode, or a non-registrable host).
    ErrWebAuthnDisabled = errors.New("authn/webauthn: disabled for this issuer configuration")
    // ErrInvalidRPID is returned when a derived RP ID is not a valid host.
    ErrInvalidRPID = errors.New("authn/webauthn: derived RP ID is not a valid host")
)

// Scope is the per-tenant WebAuthn scope derived from the issuer configuration
// and the verified tenant slug. Both fields are already validated.
type Scope struct {
    Slug   string // verified tenant slug (lowercase)
    RPID   string // bare hostname, e.g. "acme.id.example.com"
    Origin string // canonical origin, e.g. "https://acme.id.example.com"
    Name   string // human RP name shown in the passkey prompt (D7/026d; default = RPID)
}

// Deriver derives the WebAuthn scope for a tenant from the issuer resolver.
// It is constructed once at boot; Derive is safe for concurrent use.
type Deriver struct {
    mode        string // "path" | "subdomain"
    baseHost    string // host from AUTHN_ISSUER_BASE (no scheme/port)
    scheme      string
    devRPID     string // AUTHN_WEBAUTHN_DEV_RPID (dev only); "" in prod
    insecure    bool   // AUTHN_INSECURE
}

// NewDeriver validates the deployment and returns a Deriver. It returns
// ErrWebAuthnDisabled-free Deriver even in path mode (Derive then denies), so
// the composition root can always wire the package and let it fail closed.
func NewDeriver(mode, issuerBase, devRPID string, insecure bool) (*Deriver, error)

// Derive returns the scope for a verified tenant slug, or ErrWebAuthnDisabled
// when the deployment cannot scope credentials per tenant.
func (d *Deriver) Derive(slug string) (Scope, error)

// Enabled reports whether WebAuthn is servable at all for this deployment
// (subdomain mode, or a valid dev override). Used to decide whether to mount
// /webauthn/* and whether the login page offers the passkey affordance.
func (d *Deriver) Enabled() bool
```

`Derive` logic:
1. `slug` must match `issuer`'s slug regex (already validated upstream; re-check defensively).
2. If `d.devRPID != "" && d.insecure` → return `Scope{Slug: slug, RPID: d.devRPID,
   Origin: d.scheme + "://" + d.baseHost, Name: d.devRPID}` (dev single-RP).
3. Else if `d.mode != "subdomain"` → `ErrWebAuthnDisabled`.
4. Else if `d.baseHost` is not a registrable host with ≥ 2 labels (i.e. `localhost`, an IP, or a bare
   TLD) → `ErrWebAuthnDisabled`.
5. Else `RPID = slug + "." + baseHost`; validate host; `Origin = d.scheme + "://" + RPID`.

### 7.3 Per-tenant manager (used by `026c`)
```go
// Manager builds/returns the *webauthn.WebAuthn for a Scope. Built from the
// tenant's resolved Effective (RP name, attestation, UV, resident-key policy —
// 026d). Memoised by scope; safe for concurrent use.
type Manager struct { /* unexported cache */ }

func NewManager() *Manager

// For returns the configured WebAuthn instance for scope, building it from eff
// on first use. eff is the resolved tenant config (tenantconfig.Effective).
func (m *Manager) For(scope Scope, eff tenantconfig.Effective) (*webauthn.WebAuthn, error)
```
Construction maps to the library `Config` (v0.18.2):
```go
&webauthn.Config{
    RPID:          scope.RPID,
    RPDisplayName: scope.Name,          // from 026d policy; default scope.RPID
    RPOrigins:     []string{scope.Origin},
    AttestationPreference: attPolicy,   // protocol.PreferNoAttestation default (026d D6)
}
```
`RPOrigins` carries exactly one origin per tenant — no cross-tenant origin is ever in the list.

> **Build note (M2.3, 2026-10-21).** Per the build (and critic finding A7), the cached
> `*webauthn.WebAuthn` carries **only** the tenant-invariant, RP-ID-derived fields (`RPID`,
> `RPDisplayName`, `RPOrigins`). The per-tenant ceremony posture is applied **per ceremony**
> from the resolved policy, so a tenant-config change is never pinned by the memoisation
> cache. The policy plumbing (`PasskeyPolicy` + `FromEffective`, `026d` §7.2) lands now in
> `internal/webauthn/policy.go` with the shipped fail-closed defaults
> (UV/`residentKey`=`required`, attestation=`none`); `026d` adds the registry keys that
> populate it and the ceremony-time application.

### 7.4 Boot-time wiring (composition root)
- **WebAuthn availability is a global, boot-resolved deployment switch** (user clarification,
  2026-10-20): it follows `AUTHN_ISSUER_MODE` — wired under `subdomain`, deny-closed under `path`. It is
  resolved **once at construction**, never per-tenant or per-request.
- `cmd/asmita` constructs `webDeriver := webauthn.NewDeriver(cfg.IssuerMode, cfg.IssuerBase,
  os.Getenv("AUTHN_WEBAUTHN_DEV_RPID"), cfg.Insecure)` and passes it (or its absence) into
  `authn.OPRoutes`. `Deriver.Enabled()` is computed **once** from the mode + host + dev override; when
  it is `false`, the `/webauthn/*` handler is **not** wired into `mount.Deps.WebAuthn` (`026c` §7.6)
  and the login surface omits the passkey affordance.
- No new module, no new route prefix beyond `/webauthn/*` under the existing authn mount.

### 7.5 Deployment prerequisites (ops deliverable — Q14)
R1 requires, **in production**:
1. **Wildcard DNS** `*.id.example.com` → the gateway (so every `{slug}.id.example.com` resolves).
2. **Wildcard TLS** certificate for `*.id.example.com` (ACME DNS-01 or a wildcard cert).
3. **Host-based tenant resolution** exercised (subdomain mode) — already implemented in 016; the
   operator selects `AUTHN_ISSUER_MODE=subdomain`.
4. **Domain lock/registration-protection** on the base domain (subdomain-takeover control).

These are **infra/ops** (AGENTS priority check: not required by M2.3's *Done when*, which is an
enrol→login round-trip + recovery path). **DECIDED by the user 2026-10-20:** M2.3 ships the code +
this documented prerequisite + the `localhost` dev path; the wildcard infra is an **ops deliverable
attached to the deploy milestone adjacent to `M6.2`** (DR/prod posture), **not** M2.3. The
`AUTHN_ISSUER_MODE` switch that turns the feature on is the same global, boot-resolved configuration
described in §7.4 — enabling subdomain mode is what makes the wildcard infra *required*.

### 7.6 Same-change docs
`docs/decisions/004-webauthn-rp-id-subdomain.md`; `STRUCTURE.md` §5 (pin `go-webauthn v0.18.2`);
`modules/authn/README.md` (RP-ID/tenancy note); parent `026`/this doc + HTML companions.

## 8. Test plan (enumerated — every assertion)
1. `NewDeriver` rejects a base with scheme/port/path/userinfo (mirrors issuer `New`).
2. `Derive("acme")` in subdomain mode with base `https://id.example.com` ⇒
   `RPID=="acme.id.example.com"`, `Origin=="https://acme.id.example.com"`.
3. `Derive` in path mode ⇒ `ErrWebAuthnDisabled`; `Enabled()==false`.
4. `Derive` in subdomain mode with base `https://localhost` ⇒ `ErrWebAuthnDisabled` (no registrable
   suffix).
5. Dev override: `AUTHN_WEBAUTHN_DEV_RPID=localhost` + `insecure=true` + path mode ⇒
   `RPID=="localhost"`, `Origin=="http://localhost:8080"`, `Enabled()==true`.
6. Dev override **ignored** when `insecure==false` ⇒ `ErrWebAuthnDisabled`.
7. `Derive` uppercases/mixed-case slug ⇒ lowercased RP ID; invalid slug ⇒ error.
8. `Manager.For` returns the **same** instance for the same scope (memoisation) and **distinct**
   instances for two scopes (per-tenant isolation).
9. `Manager.For` sets `RPOrigins == [scope.Origin]` only (no cross-tenant origin).
10. A derived RP ID with a bad label (e.g. `-x.id.example.com`) ⇒ `ErrInvalidRPID`.
11. Concurrency: `go test -race` over parallel `For` on the same scope ⇒ single construction, no race.
12. **Global switch (Q3 clarification):** with `issuerMode=path` the composition root wires
    `mount.Deps.WebAuthn == nil` (handler not registered) ⇒ `/webauthn/*` 404s; with
    `issuerMode=subdomain` the handler is wired. Proves availability is a boot-time deployment
    decision, not a per-tenant one.

## 9. Verify commands
```
export PATH="$PATH:$(go env GOPATH)/bin"
go test ./modules/authn/internal/webauthn/... -race
make check
```
(Full-feature verify is in `026c` §9; this sub-design's proof is the unit suite above + ADR present.)

## 10. Consequences & rollback
**Consequences.** Passkeys become usable only on subdomain deployments; path-mode deployments have a
disabled feature (documented). ADR `004` records the deployment-shape change. **Rollback.**
Delete `internal/webauthn/tenant.go`+`manager.go` and the wiring; no persistent state is touched by
this sub-design (the store lands in `026b`).

## 11. Verify record
**2026-10-21 — `026a` built + verified.** `gofmt -l modules/authn` clean · `go build` / `go vet`
exit 0 · `go test -count=1 -race ./modules/authn/internal/webauthn/...` **ok** · `make check`
**exit 0** · `make test-integration` **exit 0**. `tenant_test.go` covers the §8 derivation matrix
(malformed base, unknown mode, subdomain/path/`localhost`/dev-override, slug + RP-ID validation,
manager per-scope isolation under concurrency). `policy_test.go` covers `FromEffective` fail-closed
defaults + overrides + enum mapping. The `Enabled()`-gated **route wiring** assertion (§8 #12) is
`026c`'s and remains open.

## 12. Grill verdict
**Round 1 (self-grill, 2026-10-20).** Verdict: **APPROVED**. RP ID derived from the verified issuer
(not the request host) — no header-spoof vector; `localhost` override refused unless `AUTHN_INSECURE`;
subdomain-takeover risk documented as an ops control; per-tenant manager memoised (concurrency test
included). Seam filter: this is config/wiring over the existing `issuer` resolver, explicitly sealed
(no second implementation). Corrections from this round: none beyond the cross-doc S3/S4 fixes recorded
in `026` §9.

**Round 2 (`design-critic`, 2026-10-20).** Verdict: **REWORK** (set-level; findings 1–3 live in
`026b`/`026c`) — **no findings against `026a` itself.** The critic confirmed the RP-ID/tenancy work and
ADR `004` are "sound and well-evidenced" (route collision, missing `region`, uniqueness, non-existent
library options all dropped as unsubstantiated). `026a` unchanged.

## 13. Approval record
| Role | Name | Decision | Date | Note |
| --- | --- | --- | --- | --- |
| Author | opencode | drafted | 2026-10-20 | — |
| Reviewer | user | **APPROVED** | 2026-10-20 | design set approved; build may start |
