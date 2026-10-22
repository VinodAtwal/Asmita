# Go SAML Service Provider library landscape — comparison, security posture, maintenance status, patch-vigilance requirements

**Axis owner:** research subagent (library landscape). **Date:** 2026-10-22. **Scope:** Go libraries that
implement the SAML 2.0 **Service Provider** role, with emphasis on `github.com/crewjam/saml`, as an input to
Asmita milestone **M2.6** (SAML-SP login).

---

## 1. The landscape: who actually implements the SP role in Go

The Go SAML ecosystem is small and, in practice, splits into three tiers.

**Tier 1 — general-purpose libraries with a first-class SP role.** `github.com/crewjam/saml` is the
de-facto standard: 1,118 stars, 483 forks, BSD-2-Clause, and it is the only Go library indexed on
pkg.go.dev that offers a *batteries-included* SP (metadata generation, middleware, session cookie, request
tracking) alongside the raw protocol types ([crewjam/saml](https://github.com/crewjam/saml) — accessed
2026-10-22, confidence: High, tier: Primary; [pkg.go.dev — crewjam/saml](https://pkg.go.dev/github.com/crewjam/saml)
— accessed 2026-10-22, confidence: High, tier: Primary). `github.com/russellhaering/gosaml2` is the
second credible general library ("Pure Go implementation of SAML 2.0", Apache-2.0, 370 stars, 67 open
issues, last push 2026-09-02, latest tagged `v0.12.0` released 2026-08-05) and implements both SP and
IdP roles ([russellhaering/gosaml2](https://github.com/russellhaering/gosaml2) — accessed 2026-10-22,
confidence: High, tier: Primary; [Go module proxy — gosaml2](https://proxy.golang.org/github.com/russellhaering/gosaml2/@v/list)
— accessed 2026-10-22, confidence: High, tier: Primary). A `v2` module path exists but is **untagged** —
only a pseudo-version `v2.0.0-...-a1bb210` published 2026-09-02 — so gosaml2 has no stable v2 release
([pkg.go.dev — gosaml2/v2](https://pkg.go.dev/github.com/russellhaering/gosaml2/v2) — accessed 2026-10-22,
confidence: High, tier: Primary).

**Tier 2 — protocol substrate, not a library.** `github.com/russellhaering/goxmldsig` (XML-DSig) and
`github.com/beevik/etree` (XML DOM) are the two primitives every Go SAML implementation is built on, and
`github.com/mattermost/xml-roundtrip-validator` is the XML-canonicalisation guard used by both crewjam/saml
and dex. Building a SP on these directly is a real, exercised option — see §7 — but it means writing the
SAML profile semantics yourself.

**Tier 3 — one-off, integration-specific, or effectively abandoned.** A pkg.go.dev package search for
`saml` returns a long tail of small or personal packages, among them
`github.com/RobotsAndPencils/go-saml` (a pseudo-version `v0.0.0-...-2902052`, i.e. never properly tagged;
ZITADEL's own README describes it as "Only SP side, developed for several specific integrations with
different IDPs, not an implementation for general SAML" —
[RobotsAndPencils/go-saml](https://pkg.go.dev/github.com/RobotsAndPencils/go-saml) — accessed 2026-10-22,
confidence: High, tier: Primary; [zitadel/saml README](https://github.com/zitadel/saml) — accessed
2026-10-22, confidence: High, tier: Primary), `github.com/ucarion/saml` (v0.1.2, last published
2020-06-06, 64 stars, MIT — a deliberately minimal two-function API: `Verify` plus metadata parsing —
[ucarion/saml](https://pkg.go.dev/github.com/ucarion/saml) — accessed 2026-10-22, confidence: High, tier:
Primary; [ucarion/saml](https://github.com/ucarion/saml) — accessed 2026-10-22, confidence: High, tier:
Established), `github.com/pressly/saml` (v0.15.2, last published 2018-11-22 — dormant —
[pkg.go.dev — pressly/saml](https://pkg.go.dev/github.com/pressly/saml) — accessed 2026-10-22, confidence:
High, tier: Primary), and `github.com/nthsky/saml2` (explicitly "clone from crewjam/saml", last push
2022-07-13 — [nthsky/saml2](https://github.com/nthsky/saml2) — accessed 2026-10-22, confidence: Medium,
tier: Established).

**Two names in the brief do not exist.** There is no `github.com/macaron/saml` (GitHub API returns 404),
no `github.com/boxyhq/saml` (404), and no `github.com/georgh/weisuth` (404) — "weisuth" appears to be a
misspelling, possibly of Weizmann Institute or of the "weisuth" SAML term, but no such Go module was found
(accessed 2026-10-22, confidence: High, tier: Primary, via GitHub repository API 404 responses). BoxyHQ's
SAML product (Jackson, now **Ory Polis**) exists but is a **Node/TypeScript** SAML→OAuth bridge, not a Go
library ([ory/polis README](https://github.com/ory/polis) — accessed 2026-10-22, confidence: High, tier:
Established; [BoxyHQ SAML Jackson npm](https://www.npmjs.com/package/@boxyhq/saml-jackson) — accessed
2026-10-22, confidence: High, tier: Established). Its relevance to Asmita is architectural rather than
library-level: it is the reference for a *sidecar bridge* (SAML in, OAuth/OIDC out) instead of an
in-process SAML SP.

**One genuinely new entrant.** `github.com/go-authn/saml` (BSD-3-Clause, created 2026-09-29, `v0.4.1`
published 2026-10-11, **0 stars**, 2 open issues) is a from-scratch SAML 2.0 *service provider* built for
research-and-education federations such as RENATER and eduGAIN. Its published API is `saml.Federation`,
`saml.SP` with `SP.Request(idp, relayState, opts)` and `SP.Accept(samlResponse, pending)`, and it documents
a deliberately refusal-oriented posture (refuses unsigned metadata, refuses metadata valid longer than 28
days, requires a pinned metadata-signing certificate rather than fetching it alongside the document)
([pkg.go.dev — go-authn/saml](https://pkg.go.dev/github.com/go-authn/saml) — accessed 2026-10-22,
confidence: High, tier: Primary; [go-authn/saml](https://github.com/go-authn/saml) — accessed 2026-10-22,
confidence: High, tier: Primary). With zero adoption and a three-week-old release line it is not a
credible dependency today, but its *design* — signed-metadata federation trust, explicit "what it refuses"
contract — is directly relevant to Asmita's deny-closed posture.

Finally, the three handler names in the brief — `HandleStartAuthenticationFlow`,
`HandleFinishAuthenticationFlow`, `HandleAssertionConsumerService` — **do not exist in any Go SAML
package indexed on pkg.go.dev**: pkg.go.dev symbol searches for each returned no hits (accessed 2026-10-22,
confidence: Medium, tier: Primary; caveat: pkg.go.dev search is not exhaustive for un-indexed or
non-indexed repositories, so this is a negative finding at Medium confidence, not proof of absence). The
actual crewjam/saml names are `Middleware.HandleStartAuthFlow`, `Middleware.ServeACS` and
`Middleware.ServeMetadata` (see §5). This naming mismatch should be resolved before any design doc
quotes those identifiers.

---

## 2. crewjam/saml: version, cadence, and maintenance status

The current release is **`v0.5.1`**, tagged 2025-04-14, and it is still the latest — the Go module proxy
reports `@latest` = `v0.5.1` with `Time` 2025-04-14T11:14:07Z, and pkg.go.dev shows the same version as
"Latest" ([Go module proxy — crewjam/saml](https://proxy.golang.org/github.com/crewjam/saml/@latest) —
accessed 2026-10-22, confidence: High, tier: Primary; [pkg.go.dev — crewjam/saml](https://pkg.go.dev/github.com/crewjam/saml)
— accessed 2026-10-22, confidence: High, tier: Primary). deps.dev independently lists the same publication
dates — 2025-04-12 (v0.5.0), 2025-04-14 (v0.5.1), and 2026-05-09's predecessor commit as a
pseudo-version ([deps.dev — crewjam/saml](https://api.deps.dev/v3alpha/systems/GO/packages/github.com%2Fcrewjam%2Fsaml)
— accessed 2026-10-22, confidence: High, tier: Primary).

The release cadence tells a clear story. Tags land on: 0.1.0 (2017-03-24), 0.2.0 (2017-05-22), v0.3.0
(2019-10-31), v0.3.1 (2019-11-20), v0.4.0 (2020-02-03), v0.4.1 (2020-08-12), v0.4.2 (2020-09-29),
v0.4.3–v0.4.5 (2020-12-14), v0.4.6 (2021-12-10), v0.4.7/v0.4.8 (2022-06-25), v0.4.9/v0.4.10 (2022-11-28),
v0.4.11/v0.4.12 (2023-01-12/14), v0.4.13 (2023-03-22), v0.4.14 (2023-10-14), **v0.5.0 (2025-04-12)** and
**v0.5.1 (2025-04-14)** ([GitHub tags API — crewjam/saml](https://api.github.com/repos/crewjam/saml/tags)
— accessed 2026-10-22, confidence: High, tier: Primary). Two gaps dominate: **19 months** between v0.4.14
and v0.5.0, and **18+ months** between v0.5.1 and the present date with no further release.

The last commit on `main` is **`34654031`, 2025-05-09, "update to jwt v5 (#614)"**; the commit before it is
`4664c86` (2025-04-14, a `go-cmp` bump), and `e3d0323` — the v0.5.1 tag itself — is
`Revert "fix: Improper namespace application in elementToBytes (#580)"` ([GitHub commits API —
crewjam/saml](https://api.github.com/repos/crewjam/saml/commits?sha=main) — accessed 2026-10-22,
confidence: High, tier: Primary). **There has been no commit to `main` in the 17 months since.** The
repository's `pushed_at` field reads 2026-01-29, which superficially contradicts this; the resolution is
that the only branches besides `main` are Dependabot branches
(`dependabot/go_modules/github.com/beevik/etree-1.6.0`,
`dependabot/go_modules/github.com/golang-jwt/jwt/v5-5.3.1`,
`dependabot/go_modules/github.com/russellhaering/goxmldsig-1.5.0`,
`dependabot/go_modules/golang.org/x/crypto-0.45.0` and `-0.47.0`) — none merged
([GitHub branches API — crewjam/saml](https://api.github.com/repos/crewjam/saml/branches) — accessed
2026-10-22, confidence: High, tier: Primary). **This is the conflict to flag: the repo appears "active"
by `pushed_at`, but `main` has been frozen since 2025-05-09 and every dependency bump sits unmerged.**

The backlog corroborates the maintenance picture. GitHub's own navigation shows **64 open issues and 26
open pull requests** (the repository API's `open_issues_count` of 90 is the sum of both)
([crewjam/saml issue #231 page](https://github.com/crewjam/saml/issues/231) — accessed 2026-10-22,
confidence: High, tier: Primary; [GitHub repository API — crewjam/saml](https://api.github.com/repos/crewjam/saml)
— accessed 2026-10-22, confidence: High, tier: Primary). Recent issues include a maintainer-complaint
thread, **#634 "Concerns about multiple pending PRs and lack of active reviews"** (opened 2025-08-09, still
open with 3 comments), and **#616 "Upgrade goxmldsig from v1.4.0 to v1.5.0"** (opened 2025-04-29, still
unmerged) ([issue #634](https://github.com/crewjam/saml/issues/634) — accessed 2026-10-22, confidence: High,
tier: Primary; [issue #616](https://github.com/crewjam/saml/issues/616) — accessed 2026-10-22, confidence:
High, tier: Primary). This is the single most important maintenance fact for Asmita: **the upstream
project is effectively in maintenance-only limbo with an active security-relevant backlog.**

One more release-hygiene datum worth carrying into the design: **PR #580, "fix: Improper namespace
application in elementToBytes"** (which fixed issues #527 and #578, where a default-namespace assertion
produced invalid `xmlns:=<URI>` output), was merged 2025-04-12 and then **reverted on 2025-04-14 — the
very commit that is tagged v0.5.1** ([PR #580](https://github.com/crewjam/saml/pull/580) — accessed
2026-10-22, confidence: High, tier: Primary). So the shipped v0.5.1 contains the namespace bug that #580
was written to fix, and the revert landed in the same window as the release tag.

---

## 3. Security posture: crewjam/saml's own vulnerability history

crewjam/saml has published **five GitHub Security Advisories** — the repository's "Security and quality (5)"
tab confirms the count, and the advisories API returns exactly five
([GitHub security advisories API — crewjam/saml](https://api.github.com/repos/crewjam/saml/security-advisories)
— accessed 2026-10-22, confidence: High, tier: Primary). OSV returns **eight records** for the package
because the Go vulnerability database mirrors four of the GHSAs under `GO-…` IDs; the de-duplicated set is
five distinct CVEs ([OSV query — github.com/crewjam/saml](https://api.osv.dev/v1/query) — accessed
2026-10-22, confidence: High, tier: Primary).

| GHSA | CVE | Severity | Published | Affected / fixed | Summary |
|---|---|---|---|---|---|
| [GHSA-rrfw-hg9m-j47h](https://github.com/crewjam/saml/security/advisories/GHSA-rrfw-hg9m-j47h) | CVE-2020-15216 | critical | 2020-09-29 | `v0.4.1` (package attribution ambiguous — see §10) | Signature validation bypass |
| [GHSA-4hq8-gmxx-h6w9](https://github.com/crewjam/saml/security/advisories/GHSA-4hq8-gmxx-h6w9) | CVE-2020-27846 | high | 2020-12-14 | `< 0.4.2` → v0.4.2 | XML processing / signature bypass |
| [GHSA-j2jp-wvqg-wc2g](https://github.com/crewjam/saml/security/advisories/GHSA-j2jp-wvqg-wc2g) | CVE-2022-41912 | critical | 2022-11-28 | `< 0.4.8` → v0.4.8 | Signature bypass via multiple `Assertion` elements |
| [GHSA-5mqj-xc49-246p](https://github.com/crewjam/saml/security/advisories/GHSA-5mqj-xc49-246p) | CVE-2023-28119 | medium | 2023-03-22 | `0.4.12` → v0.4.13 | DoS via deflate decompression bomb |
| [GHSA-267v-3v32-g6q5](https://github.com/crewjam/saml/security/advisories/GHSA-267v-3v32-g6q5) | CVE-2023-45683 | medium | 2023-10-14 | `< 0.4.14` → v0.4.14 | XSS via missing Binding syntax validation |

(accessed 2026-10-22, confidence: High, tier: Primary, for every row — advisories API + OSV + NVD-style
alias agreement.)

Two of these are *architecturally* instructive for Asmita's own design. **CVE-2022-41912** (multiple
`Assertion` elements → signature bypass) is the reason `parseResponse` in v0.5.1 parses *all* assertions,
collects per-assertion errors, and returns only the first one that validates, rejecting the response
outright if none do. **CVE-2020-27846** (XML processing) is the reason every raw response is passed through
`xrv.Validate` (the `mattermost/xml-roundtrip-validator` round-trip check) before any signature validation
— this is the XML-signature-wrapping defence.

The good news for the version Asmita would pin: **an OSV query for the exact version `v0.5.1` returns zero
vulnerabilities** ([OSV query — crewjam/saml v0.5.1](https://api.osv.dev/v1/query) — accessed 2026-10-22,
confidence: High, tier: Primary). v0.5.1 is not affected by any of the five historical CVEs.

The bad news is in the **transitive** tree, and it is the sharpest finding in this report.

---

## 4. The dependency tree, and a live signature-bypass CVE reachable through it

`github.com/crewjam/saml` v0.5.1's own `go.mod` is the authoritative dependency contract
([go.mod — crewjam/saml v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary; cross-checked against the module proxy's `.mod` endpoint, identical):

```
github.com/crewjam/saml v0.5.1 (go 1.22)
├── github.com/beevik/etree v1.5.0
├── github.com/golang-jwt/jwt/v4 v4.5.2
├── github.com/google/go-cmp v0.6.0            (test-only)
├── github.com/mattermost/xml-roundtrip-validator v0.1.0
├── github.com/russellhaering/goxmldsig v1.4.0   ← affected by CVE-2026-33487
├── golang.org/x/crypto v0.33.0
├── gotest.tools v2.2.0+incompatible             (test-only)
├── github.com/jonboulle/clockwork v0.2.2        (indirect, test-only)
├── github.com/pkg/errors v0.9.1                (indirect, test-only)
└── github.com/stretchr/testify v1.10.0         (indirect, test-only)
```

**`github.com/russellhaering/goxmldsig v1.4.0` is affected by CVE-2026-33487 / GHSA-479m-364c-43vc, "validateSignature Loop Variable Capture Signature Bypass in goxmldsig"**, published 2026-03-18, CVSS 3.1 `AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:H/A:N` (integrity high, confidentiality none). The advisory's SEMVER range is *introduced 0, fixed 1.6.0*, with `last_known_affected_version_range: "<= 1.5.0"`
([OSV — GHSA-479m-364c-43vc](https://osv.dev/vulnerability/GHSA-479m-364c-43vc) — accessed 2026-10-22,
confidence: High, tier: Primary; [NVD — CVE-2026-33487](https://nvd.nist.gov/vuln/detail/CVE-2026-33487)
— accessed 2026-10-22, confidence: High, tier: Primary). Per-version OSV queries confirm the boundary
exactly: **v1.4.0 → affected, v1.5.0 → affected, v1.6.0 → clean, v1.7.0 → clean**
([OSV query API — goxmldsig](https://api.osv.dev/v1/query) — accessed 2026-10-22, confidence: High, tier:
Primary). The current upstream release is **`v1.6.1`, published 2026-08-04**
([Go module proxy — goxmldsig](https://proxy.golang.org/github.com/russellhaering/goxmldsig/@latest) —
accessed 2026-10-22, confidence: High, tier: Primary).

This is not theoretical for Asmita. Because Go's minimal version selection resolves to the *highest*
requested version, a plain `go get github.com/crewjam/saml@v0.5.1` yields **goxmldsig v1.4.0** — i.e. a
**signature-validation bypass inside the SAML assertion-verification path**. The only mitigations are
(a) an explicit `require github.com/russellhaering/goxmldsig v1.6.1` in Asmita's `go.mod`, or (b) using a
fork that already pins it. Tracked upstream as issue **#616**, opened 2025-04-29 and still open — and the
only Dependabot branch for goxmldsig targets **v1.5.0**, which is *still vulnerable*. **crewjam/saml's
`main` branch still pins `goxmldsig v1.4.0`** ([go.mod — crewjam/saml main](https://github.com/crewjam/saml/blob/main/go.mod)
— accessed 2026-10-22, confidence: High, tier: Primary; [issue #616](https://github.com/crewjam/saml/issues/616)
— accessed 2026-10-22, confidence: High, tier: Primary). This means **tracking `main` does not fix it
either**; only an explicit dependency override does.

The other transitives are materially healthier. `github.com/beevik/etree` has **zero known vulnerabilities**
across all versions (OSV query returns 0), is actively maintained (latest **v1.8.1**, 2026-09-23; 1,671
stars, 4 open issues), though crewjam pins the much older **v1.5.0** and has an unmerged Dependabot branch
for v1.6.0 ([OSV query — beevik/etree](https://api.osv.dev/v1/query) — accessed 2026-10-22, confidence:
High, tier: Primary; [Go module proxy — etree](https://proxy.golang.org/github.com/beevik/etree/@latest)
— accessed 2026-10-22, confidence: High, tier: Primary).
`github.com/mattermost/xml-roundtrip-validator` has **zero known vulnerabilities** and has only ever
released **v0.1.0** (2020-12-19), with the repository's last push on 2023-05-02 and 0 open issues — frozen
but stable and tiny in scope, which is an acceptable risk for a 10 KB XML round-trip checker
([OSV query — xml-roundtrip-validator](https://api.osv.dev/v1/query) — accessed 2026-10-22, confidence:
High, tier: Primary; [Go module proxy — xml-roundtrip-validator](https://proxy.golang.org/github.com/mattermost/xml-roundtrip-validator/@latest)
— accessed 2026-10-22, confidence: High, tier: Primary). `github.com/jonboulle/clockwork` v0.2.2 (indirect,
test-only) trails the latest **v0.5.0** (2024-11-29) and has no advisories. `github.com/golang-jwt/jwt/v4`
v4.5.2 is the latest v4 release (2025-03-21); v5's latest is **v5.3.1** (2026-01-28) — and crewjam's
unreleased `main` has already moved to jwt/v5, which is a *pending breaking change* (§6).

---

## 5. What crewjam/saml actually gives you for the SP role

Reading v0.5.1's `service_provider.go`, `samlsp/new.go`, `samlsp/middleware.go`, `samlsp/session.go` and
`samlsp/session_jwt.go` directly
([service_provider.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go) —
accessed 2026-10-22, confidence: High, tier: Primary;
[samlsp/new.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/new.go) — accessed 2026-10-22,
confidence: High, tier: Primary;
[samlsp/middleware.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/middleware.go) — accessed
2026-10-22, confidence: High, tier: Primary;
[samlsp/session.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/session.go) — accessed
2026-10-22, confidence: High, tier: Primary;
[samlsp/session_jwt.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/session_jwt.go) — accessed
2026-10-22, confidence: High, tier: Primary):

**The `saml.ServiceProvider` struct** carries: `EntityID`, `Key crypto.Signer`, `Certificate`,
`Intermediates`, `HTTPClient`, `MetadataURL`, `AcsURL`, `SloURL`, `IDPMetadata *EntityDescriptor`,
`IDPCertificateFingerprint` + `IDPCertificateFingerprintAlgorithm`, `IDPCertificate`,
`AuthnNameIDFormat`, `MetadataValidDuration`, `ForceAuthn *bool`, `RequestedAuthnContext`,
`AllowIDPInitiated bool`, `DefaultRedirectURI`, `SignatureVerifier SignatureVerifier`,
`SignatureMethod string`, `LogoutBindings []string`, `ValidateAudienceRestriction func(*Assertion) error`,
and `ValidateRequestID func(Response, []string) error`. The last three are **override hooks** — the
`SignatureVerifier` seam in particular lets a caller replace goxmldsig's validation entirely (which is how
one would escape the CVE-2026-33487 class of problem without patching the dependency).

**The middleware layer** provides `samlsp.New(samlsp.Options) (*Middleware, error)` plus
`DefaultServiceProvider`, `DefaultSessionProvider`, `DefaultSessionCodec`, `DefaultRequestTracker`,
`DefaultTrackedRequestCodec`, `DefaultAssertionHandler` and `DefaultOnError`. `Options` carries
`EntityID`, `URL`, `Key crypto.Signer`, `Certificate`, `Intermediates`, `HTTPClient`,
`AllowIDPInitiated`, `DefaultRedirectURI`, `IDPMetadata`, `SignRequest`, `UseArtifactResponse`,
`ForceAuthn`, `RequestedAuthnContext`, `CookieSameSite`, `CookieName`, `RelayStateFunc` and
`LogoutBindings`. The returned `Middleware` implements `http.Handler` and serves exactly two paths —
`MetadataURL.Path` (`ServeMetadata`) and `AcsURL.Path` (`ServeACS`) — with `RequireAccount(handler)` as the
auth gate, `HandleStartAuthFlow(w, r)` to begin the flow, and `CreateSessionFromAssertion` to finish it.
`HandleStartAuthFlow` prefers the **HTTP-Redirect** binding, falls back to **HTTP-POST**, and in the POST
case emits a hard-coded CSP (`default-src; script-src 'sha256-…'; reflected-xss block; referrer no-referrer;`)
around an auto-submitting form. Request tracking and session issuance are pluggable through the
`RequestTracker`, `SessionProvider`/`SessionCodec` and `AssertionHandler` interfaces — exactly the seams a
multi-tenant IAM needs.

**Protocol-level SP operations** are all present: `Metadata()` (generates the `EntityDescriptor`),
`MakeAuthenticationRequest(idpURL, binding, resultBinding)`, `AuthnRequest.Redirect`/`Post`,
`MakeRedirectAuthenticationRequest`, `MakePostAuthenticationRequest`, `SignAuthnRequest`,
`ParseResponse(req, possibleRequestIDs)`, `ParseXMLResponse`, `ParseXMLArtifactResponse` +
`MakeArtifactResolveRequest` (HTTP-Artifact binding), the full SLO set (`MakeLogoutRequest`,
`MakeRedirectLogoutRequest`, `MakePostLogoutRequest`, `MakeLogoutResponse`,
`ValidateLogoutResponseRequest/Form/Redirect`), and metadata helpers `samlsp.ParseMetadata(data)` /
`samlsp.FetchMetadata(ctx, client, url)`.

**Default validation performed** (all from `service_provider.go` v0.5.1):

- XML round-trip validation via `xrv.Validate` before parsing — the XML-wrapping defence from CVE-2020-27846.
- Response XML signature validation via `dsig` (`validationContext.Validate`), against certs taken from the IdP metadata, a pinned fingerprint, or an explicit certificate; `KeyInfo` is stripped when it carries no `X509Certificate` so verification falls back to the configured key.
- **Assertion signature requirement**: if the Response is signed, the assertion need not be; if the Response is unsigned, the Assertion **must** be signed.
- Response `Destination` must equal the current URL or `AcsURL` (checked when the response is signed or `Destination` is non-empty).
- Response `InResponseTo` must match one of the tracked request IDs — unless `AllowIDPInitiated` is set.
- Response `IssueInstant` within `MaxIssueDelay` (90 s) and `Issuer` equal to `IDPMetadata.EntityID`; `StatusCode` must be `StatusSuccess`.
- Assertion `IssueInstant` within `MaxIssueDelay` (90 s) and `Issuer` equal to `IDPMetadata.EntityID`.
- `SubjectConfirmationData.Recipient` must equal `AcsURL`; `SubjectConfirmationData.NotOnOrAfter` respected with `MaxClockSkew` (180 s).
- `Conditions.NotBefore` / `Conditions.NotOnOrAfter` respected with `MaxClockSkew` (180 s).
- `Conditions.AudienceRestriction` must contain the SP's `EntityID` (or `MetadataURL`) — an **absent** restriction list is treated as valid.
- Encrypted assertions are decrypted via the bundled `xmlenc` package (CBC and OAEP key transport).
- Decompression-bomb limit: flate inflation is capped at **10 MB** (`flateUncompressLimit` in `flate.go`), the fix for CVE-2023-28119.

**What it does NOT validate** — the gaps Asmita must close itself, each confirmed by absence in
`service_provider.go` v0.5.1:

- **The SAML `Version` attribute on the Response/Assertion is never checked.** `grep` over
  `service_provider.go` finds `Version` only where the library *sets* it on outgoing messages (lines 505,
  534, 1371, 1484); there is no inbound version check. This is the classic "SAML version confusion" class of
  attack described in the SAML 2.0 Technical Overview.
- **`SubjectConfirmation.Method`** (bearer vs holder-of-key) is never inspected.
- **`AuthnStatement.SessionNotOnOrAfter`** is never enforced, and the returned `AuthnStatement` carries no
  expiry semantics.
- **`AuthnContextClassRef`** is never validated against `RequestedAuthnContext`, even when the SP requests
  MFA-strength contexts — so a tenant's "require MFA" policy cannot be enforced at the SAML layer here.
- **`WantAssertionsSigned` in the generated metadata is hard-coded `true`**, while `AuthnRequestsSigned` is
  computed independently from `SignatureMethod` — the mismatch reported upstream in issue **#649**,
  "Default value of `WantAssertionsSigned` contradicts SAML Metadata Specification" (opened 2025-12-12,
  still open) ([issue #649](https://github.com/crewjam/saml/issues/649) — accessed 2026-10-22, confidence:
  Medium, tier: Primary — the issue body was not retrievable in full due to API rate limiting; the title
  and open state are confirmed via the issue-search API).
- **`samlsp` issues its session cookie as a JWT signed with the SAML signing key** — the same key that signs
  AuthnRequests — a key-reuse concern raised upstream as issue **#623**, "Signature key and encryption key
  should be different" (opened 2025-06-04, still open) ([issue #623](https://github.com/crewjam/saml/issues/623)
  — accessed 2026-10-22, confidence: Medium, tier: Primary).
- **`AllowIDPInitiated` disables `InResponseTo` checking entirely**, per the library's own long inline
  comment — i.e. it opens assertion-injection/CSRF surface, and Asmita must decide explicitly whether a
  tenant may enable it.
- **The default `CookieRequestTracker` keeps the pending request ID in a cookie**, which does not work
  across multiple instances or behind a load balancer without a shared store — a direct constraint on
  Asmita's deployment model.
- **IdP metadata is trusted as fetched.** `samlsp.ParseMetadata` does not verify a metadata signature; a
  compromised metadata endpoint yields a compromised SP.
- **No multi-tenant story.** One `Middleware` owns exactly one `ServiceProvider`; multi-tenancy means
  constructing N of them and routing by tenant yourself.

Finally, the library's own scope statement is worth quoting into any design: it "implements the most
commonly used subset of these features", supports the **Web SSO** profile, SP→IdP via **HTTP-Redirect** and
**HTTP-POST**, IdP→SP via **HTTP-POST** (plus HTTP-Artifact for responses), and explicitly notes that
**RelayState is not authenticated** and is limited to 80 bytes
([README — crewjam/saml v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/README.md) — accessed 2026-10-22,
confidence: High, tier: Primary).

---

## 6. Patch-vigilance posture: what Asmita is signing up for

The package is **pre-1.0 (`v0.x`)** and has broken its public API at least twice in ways that force
consumer changes.

**Break #1 — v0.4.0 (2020-02-03): the `samlsp` modular refactor.** The old API was a struct literal:
`type Middleware struct { ServiceProvider saml.ServiceProvider; AllowIDPInitiated bool; TokenMaxAge
time.Duration; ClientState ClientState; ClientToken ClientToken; Binding string }`
([samlsp/middleware.go — v0.3.1](https://github.com/crewjam/saml/blob/v0.3.1/samlsp/middleware.go) —
accessed 2026-10-22, confidence: High, tier: Primary). v0.4.0 replaced it with
`samlsp.New(samlsp.Options) (*Middleware, error)` returning
`Middleware{ServiceProvider, OnError, Binding, ResponseBinding, RequestTracker, Session,
AssertionHandler}` — the `RequestTracker` / `SessionProvider` / `OnError` seams
([samlsp/new.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/new.go) — accessed 2026-10-22,
confidence: High, tier: Primary). The migration is tracked in **issue #231**, "refactor samlsp middleware to
be more modular — Feedback requested", opened 2019-11-01 and closed 2019-11-22 by commit `695c7b1`, whose
body enumerates the affected consumers (Rancher, Subspace, Grafana, saml-proxy, ecs-deploy, cooper, vili)
and states plainly that the change "will require changes to the public interfaces, which although 'allowed'
by semver because we are < 1.0, might still be annoying" ([issue #231](https://github.com/crewjam/saml/issues/231)
— accessed 2026-10-22, confidence: High, tier: Primary). **Consequence for Asmita: `samlsp.Middleware` is a
constructor-produced value, not a configurable struct — you configure via `Options` and then mutate
`m.ServiceProvider`, `m.RequestTracker`, `m.Session`, `m.AssertionHandler` after construction.**

**Break #2 — v0.5.0 (2025-04-12): key type widened for ECDSA.** `samlsp.Options.Key` and
`samlsp.JWTSessionCodec.Key` changed from `*rsa.PrivateKey` to `crypto.Signer`
([samlsp/new.go — v0.4.14](https://github.com/crewjam/saml/blob/v0.4.14/samlsp/new.go) vs
[samlsp/new.go — v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/new.go) — accessed 2026-10-22,
confidence: High, tier: Primary; the feature landed as PR #602, "Add support for ECDSA in Service Providers",
and `saml.ServiceProvider.SignatureMethod` was added at the same time — [PR #602](https://github.com/crewjam/saml/pull/602)
— accessed 2026-10-22, confidence: Medium, tier: Primary). Note the *silent* aspect: v0.5.1's
`defaultSigningMethodForKey` **defaults RSA to `dsig.RSASHA1SignatureMethod`** when `SignRequest` is on,
i.e. SHA-1, unless the caller overrides `sp.ServiceProvider.SignatureMethod`.

**Pending Break #3 — unreleased `main`: the `jwt` migration.** `main` moves from `golang-jwt/jwt/v4` to
`golang-jwt/jwt/v5` (commit `34654031`, PR #614, 2025-05-09 — the last commit on `main`). In `main`,
`JWTSessionClaims` embeds **`jwt.RegisteredClaims`** instead of **`jwt.StandardClaims`**; `Audience`
becomes `jwt.ClaimStrings`; `IssuedAt`/`ExpiresAt`/`NotBefore` become `*jwt.NumericDate`
([samlsp/session_jwt.go — main](https://github.com/crewjam/saml/blob/main/samlsp/session_jwt.go) vs
[samlsp/session_jwt.go — v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/session_jwt.go) —
accessed 2026-10-22, confidence: High, tier: Primary; [PR #614](https://github.com/crewjam/saml/pull/614)
— accessed 2026-10-22, confidence: Medium, tier: Primary). **This is a live, dated landmine: the next
crewjam/saml release will break `JWTSessionClaims` consumers at compile time.** Upstream issue **#651**,
"Request to Update Transitive Dependency golang-jwt/jwt v4.5.0 Used via SAML Component" (opened
2026-01-12), tracks the same pressure from the other side ([issue #651](https://github.com/crewjam/saml/issues/651)
— accessed 2026-10-22, confidence: Medium, tier: Primary).

**The `Session` interface question.** In v0.4.0, v0.4.14 and v0.5.1 alike, `samlsp.Session` is
`type Session interface{}` — an empty interface — with `SessionWithAttributes` (adding
`GetAttributes() Attributes`) as the typed accessor and `SessionProvider.GetSession` returning
`(Session, error)` with `ErrNoSession` for "not logged in"
([samlsp/session.go v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/samlsp/session.go) — accessed
2026-10-22, confidence: High, tier: Primary). v0.3.1 had no `samlsp/session.go` at all — it used
`ClientState`/`ClientToken` instead. So the "Session interface change" in the brief is really the
v0.3→v0.4 `ClientState`/`ClientToken` → `Session`/`SessionProvider`/`SessionCodec` replacement, and the
practical implication is that **`Session` is untyped at the API boundary** — Asmita will want its own
session abstraction anyway (it already has one from M2.2), so this is a point of friction to plan for
rather than a blocker.

**Practical patch-vigilance requirement.** Because `main` has been frozen since 2025-05-09 and the
security-relevant Dependabot bumps are unmerged, **Asmita cannot rely on upstream to deliver dependency
security updates**. It must (a) pin `github.com/russellhaering/goxmldsig v1.6.1` explicitly to escape
CVE-2026-33487, (b) consider bumping `beevik/etree` to v1.8.x and `jonboulle/clockwork` to v0.5.0 itself,
and (c) add `govulncheck` to CI so that a future crewjam/saml release that *does* bump goxmldsig is caught
— and so that a future release which *reverts* an explicit override is caught too. Given Asmita's
small-libs policy and the fact that `crewjam/saml` is BSD-2-Clause (permissive), the pragmatic options are
either (i) depend on upstream with an explicit `goxmldsig` override and a `replace`-free pin, or (ii)
vendor a thin internal SP layer over `goxmldsig` + `etree` — but option (ii) means owning SAML profile
semantics, which is a large surface.

---

## 7. Forks and successor projects

There is **no crewjam/saml v2**. The `samlsp` sub-package split (core `saml` / `samlsp` / `samlidp` /
`logger` / `xmlenc`) is already the current layout in v0.5.1 and has been since v0.4.0; there is no
in-flight v2 module path on the proxy (`proxy.golang.org` lists only `v0.x` tags for
`github.com/crewjam/saml`) ([Go module proxy — crewjam/saml version list](https://proxy.golang.org/github.com/crewjam/saml/@v/list)
— accessed 2026-10-22, confidence: High, tier: Primary).

**The one credible maintained fork is `github.com/grafana/saml`** — a GitHub-flagged fork of crewjam/saml,
created 2019-10-24, last push 2026-09-16, 4 stars, 11 open issues, BSD-2-Clause
([grafana/saml](https://github.com/grafana/saml) — accessed 2026-10-22, confidence: High, tier: Primary).
Grafana consumes it as `github.com/grafana/saml v0.4.15-0.20260916103902-393394c6d16c` — a **pseudo-version
pinned to an unpinned commit**, i.e. Grafana tracks `main` of its fork
([grafana/grafana go.mod](https://github.com/grafana/grafana/blob/main/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary). Its `go.mod` pins **`goxmldsig v1.6.1`** (i.e. Grafana has already
escaped CVE-2026-33487), `etree v1.7.0`, `jwt/v4 v4.5.2` — and still carries the EOL
`github.com/crewjam/httperr v0.2.0`, `dchest/uniuri`, `kr/pretty` and `zenazn/goji` dependencies that
crewjam/saml itself deleted in v0.5.0
([grafana/saml go.mod](https://github.com/grafana/saml/blob/main/go.mod) — accessed 2026-10-22, confidence:
High, tier: Primary; the EOL concern is corroborated upstream as crewjam/saml issue **#640**,
"Request to upgrade EOL dependency github.com/crewjam/httperr:v0.2.0", opened 2025-10-07 —
[issue #640](https://github.com/crewjam/saml/issues/640) — accessed 2026-10-22, confidence: Medium,
tier: Primary). The fork is **based on crewjam v0.4.14**, i.e. it does *not* contain v0.5.0/v0.5.1's
ECDSA support, `LogoutBindings`, `ValidateRequestID`/`ValidateAudienceRestriction` hooks, or the
dependency cleanups. Adopting it means adopting an *older* crewjam baseline with Grafana-specific patches.

**`github.com/mattermost/gosaml2`** is a dormant fork of `russellhaering/gosaml2` (created 2019-11-07,
last push 2026-03-24, 1 star, 0 open issues, latest tag v0.10.0)
([mattermost/gosaml2](https://github.com/mattermost/gosaml2) — accessed 2026-10-22, confidence: High,
tier: Primary). The **upstream** gosaml2 is the one to watch: it was pushed to on 2026-09-02, released
**v0.12.0** on 2026-08-05, and has a `v2` module path in preparation (untagged).

A useful third fork is **`github.com/dchest/uniuri`**-era lineage and **`github.com/russellhaering/gosaml2`**
itself; and **`github.com/nthsky/saml2`** is a self-described crewjam clone frozen at 2022-07-13.

---

## 8. What comparable IAM projects actually use

**ZITADEL is the closest analogue and uses crewjam/saml.** Its `go.mod` pins
`github.com/crewjam/saml v0.5.1`, `github.com/russellhaering/goxmldsig v1.6.0`,
`github.com/beevik/etree v1.6.0`, and `github.com/zitadel/saml v0.4.1`
([zitadel/zitadel go.mod](https://github.com/zitadel/zitadel/blob/main/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary; corroborated by the local clone at `.refs/zitadel/go.mod`). ZITADEL's
SAML **SP** provider (`internal/idp/providers/saml`) uses `samlsp.Options` + `samlsp.New`, sets
`SignRequest = true`, parses IdP metadata with `samlsp.ParseMetadata`, overrides
`sp.ServiceProvider.SignatureMethod` after construction, and — critically — implements a **custom
`samlsp.RequestTracker`** that persists the pending SAML request ID in the database keyed by an
"intent ID" carried in the RelayState URL, instead of using the library's cookie tracker
([zitadel internal/idp/providers/saml/saml.go](https://github.com/zitadel/zitadel/blob/main/internal/idp/providers/saml/saml.go)
and `internal/idp/providers/saml/requesttracker/request_tracker.go` — accessed 2026-10-22, confidence:
High, tier: Primary; verified against the local clone at `.refs/zitadel/`). **This is the pattern Asmita
needs**: Asmita already has a server-side `authn.sessions` / request-tracking store and a multi-tenant
session model, so the cookie-based default is unusable as-is.

Note also that ZITADEL uses **two different SAML libraries for two different roles**: crewjam/saml for its
SAML *SP* provider, and `github.com/zitadel/saml` for its own SAML *IdP* server. `zitadel/saml` is an
**IdP-only** library built on `amdonov/xmlsig` + `beevik/etree` + `goxmldsig v1.6.0` — it has its own
signature implementation and **does not depend on crewjam/saml**
([zitadel/saml go.mod](https://github.com/zitadel/saml/blob/main/go.mod) — accessed 2026-10-22, confidence:
High, tier: Primary). **Flagged conflict:** `zitadel/saml`'s README advertises a
`/serviceprovider` package, but the released `v0.4.1` tarball and `main` both contain only `pkg/provider`
and `pkg/http` — the advertised SP package does **not** exist in the published code (verified by
downloading and inspecting both tarballs, accessed 2026-10-22, confidence: High, tier: Primary). Anyone
reading only the README would draw the wrong conclusion.

**Dex does not use crewjam/saml — it hand-rolls the SP.** `dexidp/dex`'s `go.mod` lists only
`github.com/beevik/etree v1.8.1` and `github.com/russellhaering/goxmldsig v1.6.1` (plus
`mattermost/xml-roundtrip-validator` in the connector), and `connector/saml/saml.go` implements the SP
role directly on `etree` + `goxmldsig` + `etreeutils` with its own `bindingRedirect`/`bindingPost`
constants and its own `samlConfig` struct
([dexidp/dex go.mod](https://github.com/dexidp/dex/blob/master/go.mod) and
[connector/saml/saml.go](https://github.com/dexidp/dex/blob/master/connector/saml/saml.go) — accessed
2026-10-22, confidence: High, tier: Primary). Dex is the most-used SAML SP in the Go ecosystem by
installation count, and it deliberately owns the SAML protocol code. That is direct evidence that the
"build on goxmldsig + etree yourself" path is viable for a well-resourced team — but it also means Dex
must carry the entire SAML profile burden, which Asmita (already deep in OIDC OP territory) should not
duplicate without need.

**Grafana uses both**: `github.com/grafana/saml` (its fork) *and* `github.com/russellhaering/gosaml2
v0.12.1-0.20260805181527-c47eb2cf608a`, plus `goxmldsig v1.6.1` and `beevik/etree v1.8.0`
([grafana/grafana go.mod](https://github.com/grafana/grafana/blob/main/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary). **StackRox** uses `russellhaering/gosaml2 v0.12.0` + `goxmldsig v1.6.1`
([stackrox/stackrox go.mod](https://github.com/stackrox/stackrox/blob/master/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary). **Rancher** ships its own `pkg/auth/providers/saml` built on crewjam's
`samlsp` ([pkg.go.dev — rancher SAML provider](https://pkg.go.dev/github.com/rancher/rancher/pkg/auth/providers/saml)
— accessed 2026-10-22, confidence: Medium, tier: Primary).

**Keycloak** has a first-party Java SAML implementation with dedicated Maven modules `saml-core` and
`saml-core-api` (plus `keycloak-saml-adapter-*` and a WildFly subsystem), and supports both the IdP and
SP roles — verified in the local clone at `.refs/keycloak/pom.xml` (modules `saml-core-api`,
`saml-core`; artifacts `keycloak-saml-core`, `keycloak-saml-adapter-core`, `keycloak-saml-wildfly-subsystem`)
(accessed 2026-10-22, confidence: High, tier: Primary — local repository inspection).

**Kratos does not implement SAML at all.** The local clone contains
`selfservice/strategy/saml/{login,registration,settings}.go`, but each file contains **only swagger
model stubs** (`package saml; import "encoding/json"; type _ struct{...}`) with no protocol code, and
`grep -ci saml kratos/go.sum` returns **0** — there is no SAML dependency anywhere in Kratos's module
graph (verified against the local clone at `.refs/kratos/`, accessed 2026-10-22, confidence: High, tier:
Primary — local repository inspection). What Kratos *does* carry is a **placeholder for a commercial
(OEL) edition**: `identity.CredentialsTypeSAML = "saml"`, commented in `identity/credentials.go` as
"placeholder for the OEL version", plus config keys such as
`selfservice.methods.saml.config.base_redirect_uri` and a `SAMLRedirectURIBase` accessor in
`driver/config/config.go` — i.e. the *shape* of a SAML strategy exists, but the implementation does not
(same local inspection, accessed 2026-10-22, confidence: High, tier: Primary). **Ory's SAML offering is
Polis (formerly BoxyHQ Jackson), a separate service, not a Kratos strategy.**

**Summary of the ecosystem's revealed preference:** among production Go IAM products, the split is
*ZITADEL → crewjam/saml* (SP), *Grafana → its own crewjam fork*, *StackRox → gosaml2*, *Dex → hand-rolled
on goxmldsig/etree*, *Keycloak → first-party Java*, *Kratos → no SAML at all*. **crewjam/saml is the
default choice, and every serious consumer pins `goxmldsig` forward themselves.**

---

## 9. Analysis: implications for Asmita M2.6

This section is the analyst's synthesis, not sourced fact.

**The dependency choice is defensible but must be pinned and policed.** `crewjam/saml v0.5.1` is the only
Go library that gives a complete SP (metadata, middleware, session, request tracking) at a permissively
licensed price, and ZITADEL — the nearest architectural peer — uses exactly it. But Asmita would be
adopting a library whose `main` has been frozen for 17 months, whose only Dependabot branch targets a
still-vulnerable goxmldsig, and whose release tag sits on a commit that *reverted* a namespace fix.
Asmita's `docs/STRUCTURE.md` §5 dependency rule (new dep → justify in the same change) should record
explicitly: `github.com/crewjam/saml v0.5.1`, `github.com/russellhaering/goxmldsig v1.6.1` (**mandatory
override** — the library's own pin is vulnerable), `github.com/beevik/etree v1.8.x` (or v1.5.0 if
compatibility forces it), `github.com/mattermost/xml-roundtrip-validator v0.1.0` (frozen but
zero-advisory and tiny), `github.com/golang-jwt/jwt/v4` (until the next crewjam release forces v5).

**`govulncheck` in CI is non-negotiable here, not optional.** The goxmldsig CVE-2026-33487 is a
*signature-validation bypass* sitting directly in the assertion-verification path of a federation
protocol. It was published 2026-03-18 and is still reachable from the library's own pinned dependency.
Asmita's M6.4 ("secret scanning, no-secrets-in-repo audit") is the wrong home for this; the check belongs
in `make check` from the day the dependency lands.

**Do not use `samlsp`'s cookie session or cookie request tracker.** Asmita already has server-side
sessions from M2.2 (`authn.sessions`, refresh rotation, revocation). crewjam/saml's `samlsp.Session` is an
empty `interface{}` and its `CookieRequestTracker` stores the pending request ID in a cookie — the ZITADEL
pattern (a custom `samlsp.RequestTracker` backed by the database) is the correct template, and
`libs/spi`-style seams already exist in Asmita's `modules/authn` design. Asmita should implement
`AssertionHandler` and `SessionProvider` against its own session store, and treat crewjam's session
cookie as a reference implementation, not as production plumbing.

**The validation gaps map almost one-to-one onto Asmita's tenant policy model.** crewjam/saml does not
check the SAML `Version` attribute, `SubjectConfirmation.Method`, `AuthnStatement.SessionNotOnOrAfter`, or
`AuthnContextClassRef`. Asmita's per-tenant MFA policy (M2.4) and attribute policy (M1.3) therefore
**cannot** be enforced inside the library — they must be enforced in the `AssertionHandler` seam after
`ParseResponse` returns, with the SAML `AuthnContext`/`AuthnStatement` values surfaced. This should be an
explicit, enumerated deliverable of the M2.6 design, not an implicit expectation.

**IdP-initiated SSO must be off by default and tenant-gated.** `AllowIDPInitiated` disables `InResponseTo`
validation entirely — the library's own source comment acknowledges the ambiguity. For an enterprise IAM
where a tenant may federate to an arbitrary external IdP, that setting must be an explicit, audited,
per-tenant opt-in, and even then Asmita should compensate (e.g. by binding the ACS to a per-tenant
transaction record) rather than relying on the library.

**Metadata signing is a real gap.** crewjam/saml's `ParseMetadata` does not verify a metadata signature, so
trust in the IdP reduces to trust in the transport that fetched the metadata. `go-authn/saml`'s design
(pin the metadata-signing certificate out-of-band, refuse metadata valid longer than 28 days, refresh with
a last-known-good copy) is worth adopting as Asmita's *policy* even if Asmita keeps crewjam for the
protocol. This also interacts with Asmita's per-tenant IdP configuration: the metadata fetch and its
trust anchor belong in the tenant config store, not in a startup-time global.

**On the design docs' vocabulary.** The brief's `HandleStartAuthenticationFlow` /
`HandleFinishAuthenticationFlow` / `HandleAssertionConsumerService` do not exist in any indexed Go SAML
package. The real crewjam names are `samlsp.Middleware.HandleStartAuthFlow`, `Middleware.ServeACS` and
`Middleware.ServeMetadata`, and the `ServiceProvider` entry points are `MakeAuthenticationRequest`,
`ParseResponse` and `Metadata()`. Any Asmita design doc should use the real identifiers.

**Track the upstream.** Three upstream signals should be watched and recorded in the M2.6 design's
open-questions/§8 section: (i) whether crewjam/saml v0.6.0 is released with the jwt/v5
`jwt.RegisteredClaims` migration and a goxmldsig ≥ v1.6.0 bump; (ii) whether the pending PRs on #616
(goxmldsig bump) and #670/#672 (the `xmlenc` GCM defect, with a fix PR open since 2026-10-11) are merged;
and (iii) whether `russellhaering/gosaml2` v2.0.0 is tagged, which would give Asmita a
competitively-maintained alternative SP substrate on the same goxmldsig base.

**Note on the `xmlenc` GCM defect for completeness.** Issue #670 (opened 2026-09-16) reports that
`xmlenc.GCM.Encrypt` seals a fresh zero buffer instead of the plaintext and omits the nonce, so its own
`Decrypt` cannot read the output; PR #672 ("Seal the GCM plaintext and keep the nonce") was opened
2026-10-11 and remains open. The reporter explicitly scopes it as **off the default path** — the built-in
IdP hardcodes AES-128-CBC — and only affects callers that explicitly select AES128GCM
([issue #670](https://github.com/crewjam/saml/issues/670) and [PR #672](https://github.com/crewjam/saml/pull/672)
— accessed 2026-10-22, confidence: High, tier: Primary). For Asmita's SP role this is **not** on the
critical path (the SP decrypts, it does not encrypt assertions), but if Asmita ever adds an IdP role it
must avoid `AES128GCM` until #672 is merged and released.

---

## 10. Conflicts and caveats in the evidence

- **`pushed_at` vs `main` activity.** The crewjam/saml repository API reports `pushed_at` 2026-01-29,
  which would suggest recent activity, but the last commit on `main` is 2025-05-09; the difference is
  Dependabot branch pushes. The `main`-frozen reading is the correct one (two independent sources:
  commits API + branch list).
- **Advisory counts differ by database.** GitHub's advisories API returns 5 GHSAs for crewjam/saml;
  OSV returns 8 records for the same package because of the Go-DB `GO-…` mirrors; deps.dev lists 5
  published versions. These are reconcilable, not contradictory.
- **One of the five crewjam advisories (GHSA-rrfw-hg9m-j47h / CVE-2020-15216) is filed against
  `russellhaering/gosaml2`** as the affected package, which is why OSV's crewjam/saml query returns only
  four distinct CVEs while GitHub's repository tab shows five.
- **`zitadel/saml` README vs tree.** The README advertises a `/serviceprovider` package; the published
  v0.4.1 tarball and `main` contain only `pkg/provider` and `pkg/http`. The tree wins.
- **`github.com/go-authn/saml` version naming.** Its tags run v0.2.x → v0.4.1 for a repository created on
  2026-09-29 — an unusually fast version line for a three-week-old project. Treat its maturity claims
  sceptically.
- **Negative finding on the three handler names.** pkg.go.dev symbol search is not exhaustive; the absence
  of `HandleStartAuthenticationFlow` et al. is asserted at **Medium** confidence, though the positive
  identification of crewjam's real names is High confidence.

---

## Sources

| # | Source | URL | Tier |
|---|---|---|---|
| 1 | crewjam/saml repository | https://github.com/crewjam/saml | Primary |
| 2 | pkg.go.dev — github.com/crewjam/saml | https://pkg.go.dev/github.com/crewjam/saml | Primary |
| 3 | pkg.go.dev — github.com/crewjam/saml/samlsp | https://pkg.go.dev/github.com/crewjam/saml/samlsp | Primary |
| 4 | Go module proxy — crewjam/saml versions | https://proxy.golang.org/github.com/crewjam/saml/@v/list | Primary |
| 5 | Go module proxy — crewjam/saml @latest | https://proxy.golang.org/github.com/crewjam/saml/@latest | Primary |
| 6 | crewjam/saml go.mod (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/go.mod | Primary |
| 7 | crewjam/saml go.mod (main) | https://github.com/crewjam/saml/blob/main/go.mod | Primary |
| 8 | service_provider.go (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/service_provider.go | Primary |
| 9 | samlsp/new.go (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/samlsp/new.go | Primary |
| 10 | samlsp/middleware.go (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/samlsp/middleware.go | Primary |
| 11 | samlsp/session.go (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/samlsp/session.go | Primary |
| 12 | samlsp/session_jwt.go (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/samlsp/session_jwt.go | Primary |
| 13 | samlsp/session_jwt.go (main) | https://github.com/crewjam/saml/blob/main/samlsp/session_jwt.go | Primary |
| 14 | samlsp/middleware.go (v0.3.1) | https://github.com/crewjam/saml/blob/v0.3.1/samlsp/middleware.go | Primary |
| 15 | samlsp/new.go (v0.4.14) | https://github.com/crewjam/saml/blob/v0.4.14/samlsp/new.go | Primary |
| 16 | crewjam/saml README (v0.5.1) | https://github.com/crewjam/saml/blob/v0.5.1/README.md | Primary |
| 17 | GitHub tags API — crewjam/saml | https://api.github.com/repos/crewjam/saml/tags | Primary |
| 18 | GitHub commits API — crewjam/saml | https://api.github.com/repos/crewjam/saml/commits?sha=main | Primary |
| 19 | GitHub branches API — crewjam/saml | https://api.github.com/repos/crewjam/saml/branches | Primary |
| 20 | GitHub security advisories API — crewjam/saml | https://api.github.com/repos/crewjam/saml/security-advisories | Primary |
| 21 | GitHub repository API — crewjam/saml | https://api.github.com/repos/crewjam/saml | Primary |
| 22 | crewjam/saml issue #231 (samlsp refactor) | https://github.com/crewjam/saml/issues/231 | Primary |
| 23 | crewjam/saml issue #634 (no active reviews) | https://github.com/crewjam/saml/issues/634 | Primary |
| 24 | crewjam/saml issue #616 (goxmldsig bump) | https://github.com/crewjam/saml/issues/616 | Primary |
| 25 | crewjam/saml issue #670 (xmlenc GCM) | https://github.com/crewjam/saml/issues/670 | Primary |
| 26 | crewjam/saml PR #672 (xmlenc GCM fix) | https://github.com/crewjam/saml/pull/672 | Primary |
| 27 | crewjam/saml PR #580 (namespace fix, reverted) | https://github.com/crewjam/saml/pull/580 | Primary |
| 28 | crewjam/saml issue #649 (WantAssertionsSigned) | https://github.com/crewjam/saml/issues/649 | Primary |
| 29 | crewjam/saml issue #623 (key separation) | https://github.com/crewjam/saml/issues/623 | Primary |
| 30 | crewjam/saml issue #640 (EOL httperr dep) | https://github.com/crewjam/saml/issues/640 | Primary |
| 31 | crewjam/saml issue #651 (jwt/v4 update) | https://github.com/crewjam/saml/issues/651 | Primary |
| 32 | OSV query API — github.com/crewjam/saml | https://api.osv.dev/v1/query | Primary |
| 33 | OSV — GHSA-479m-364c-43vc (CVE-2026-33487) | https://osv.dev/vulnerability/GHSA-479m-364c-43vc | Primary |
| 34 | NVD — CVE-2026-33487 | https://nvd.nist.gov/vuln/detail/CVE-2026-33487 | Primary |
| 35 | OSV query API — goxmldsig / etree / xml-roundtrip-validator | https://api.osv.dev/v1/query | Primary |
| 36 | Go module proxy — goxmldsig | https://proxy.golang.org/github.com/russellhaering/goxmldsig/@latest | Primary |
| 37 | Go module proxy — etree / clockwork / jwt | https://proxy.golang.org/ | Primary |
| 38 | deps.dev — crewjam/saml | https://api.deps.dev/v3alpha/systems/GO/packages/github.com%2Fcrewjam%2Fsaml | Primary |
| 39 | russellhaering/gosaml2 | https://github.com/russellhaering/gosaml2 | Primary |
| 40 | pkg.go.dev — gosaml2/v2 | https://pkg.go.dev/github.com/russellhaering/gosaml2/v2 | Primary |
| 41 | mattermost/gosaml2 | https://github.com/mattermost/gosaml2 | Primary |
| 42 | grafana/saml | https://github.com/grafana/saml | Primary |
| 43 | grafana/saml go.mod | https://github.com/grafana/saml/blob/main/go.mod | Primary |
| 44 | grafana/grafana go.mod | https://github.com/grafana/grafana/blob/main/go.mod | Primary |
| 45 | zitadel/saml | https://github.com/zitadel/saml | Primary |
| 46 | zitadel/saml go.mod | https://github.com/zitadel/saml/blob/main/go.mod | Primary |
| 47 | zitadel/zitadel go.mod | https://github.com/zitadel/zitadel/blob/main/go.mod | Primary |
| 48 | zitadel SAML SP provider | https://github.com/zitadel/zitadel/blob/main/internal/idp/providers/saml/saml.go | Primary |
| 49 | dexidp/dex go.mod | https://github.com/dexidp/dex/blob/master/go.mod | Primary |
| 50 | dexidp/dex connector/saml/saml.go | https://github.com/dexidp/dex/blob/master/connector/saml/saml.go | Primary |
| 51 | stackrox/stackrox go.mod | https://github.com/stackrox/stackrox/blob/master/go.mod | Primary |
| 52 | go-authn/saml | https://github.com/go-authn/saml | Primary |
| 53 | pkg.go.dev — go-authn/saml | https://pkg.go.dev/github.com/go-authn/saml | Primary |
| 54 | pkg.go.dev — package search "saml" | https://pkg.go.dev/search?q=saml&m=package | Primary |
| 55 | ucarion/saml | https://github.com/ucarion/saml | Established |
| 56 | RobotsAndPencils/go-saml | https://pkg.go.dev/github.com/RobotsAndPencils/go-saml | Primary |
| 57 | pressly/saml | https://pkg.go.dev/github.com/pressly/saml | Primary |
| 58 | nthsky/saml2 | https://github.com/nthsky/saml2 | Established |
| 59 | Ory Polis (formerly BoxyHQ Jackson) | https://github.com/ory/polis | Established |
| 60 | BoxyHQ SAML Jackson npm package | https://www.npmjs.com/package/@boxyhq/saml-jackson | Established |
| 61 | Rancher SAML provider | https://pkg.go.dev/github.com/rancher/rancher/pkg/auth/providers/saml | Primary |
| 62 | local clone — `.refs/zitadel/` (ZITADEL SAML SP provider, go.mod) | file:// local | Primary |
| 63 | local clone — `.refs/kratos/` (SAML strategy stubs, go.sum) | file:// local | Primary |
| 64 | local clone — `.refs/keycloak/pom.xml` (saml-core modules) | file:// local | Primary |

All web sources accessed **2026-10-22**.
