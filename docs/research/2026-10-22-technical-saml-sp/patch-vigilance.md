# Patch vigilance & security advisory landscape — SAML 2.0 Service Provider for Asmita (Go)

**Axis owner:** research subagent (patch vigilance). **Date:** 2026-10-22. **Scope:** the concrete
operational requirement that Asmita's SAML-SP ADR must encode — which signals are monitored, on what
cadence, how a finding escalates, what is pinned and overridden, when the library is swapped out, and
how the finding reaches CI. The advisory corpus studied is `github.com/crewjam/saml` and its dependency
tree (`github.com/russellhaering/goxmldsig`, `github.com/beevik/etree`,
`github.com/mattermost/xml-roundtrip-validator`, `github.com/jonboulle/clockwork`). **Companion
documents** in this folder: `library-landscape.md` (library choice and maintenance posture) and
`protocol-mechanics.md` (protocol). This document does not repeat the library-selection argument; it
assumes crewjam/saml is the candidate and asks what it costs to keep it safe.

**Method note.** Every version-range, fixed-version and CVE-id claim below was retrieved from the OSV
API (`api.osv.dev/v1/query`, `api.osv.dev/v1/vulns/{id}`), the GitHub advisory database raw JSON
(`github/advisory-database`), the Go vulnerability database (`vuln.go.dev`), the Go module proxy
(`proxy.golang.org`) and the upstream `go.mod` files. Where a claim could not be confirmed by two
independent sources, confidence is marked Low and the conflict is stated in §10.

---

## 1. Headline: the decision this axis forces on the design

**The single most important fact for Asmita's SAML-SP ADR is that `crewjam/saml` cannot deliver its own
security fix.** The library's latest release, `v0.5.1` (2025-04-14), pins
`github.com/russellhaering/goxmldsig v1.4.0` — a version that is inside the affected range of
CVE-2026-33487, a *signature-validation bypass* in the exact code path a SAML SP uses to verify an
assertion ([go.mod — crewjam/saml v0.5.1](https://github.com/crewjam/saml/blob/v0.5.1/go.mod) —
accessed 2026-10-22, confidence: High, tier: Primary; [go.mod — crewjam/saml main](https://github.com/crewjam/saml/blob/main/go.mod)
— accessed 2026-10-22, confidence: High, tier: Primary). The upstream branch `main` — frozen since
2025-05-09 — *still* pins `v1.4.0`, and the community PR that fixes it, **PR #662 "Upgrade goxmldsig to
v1.6.0 to fix CVE-2026-33487"** (19 commits, branch `retailnext/saml:fix/dependabot-4-goxmldsig-upgrade`),
is **open and unmerged** ([crewjam/saml PR #662](https://github.com/crewjam/saml/pull/662) — accessed
2026-10-22, confidence: High, tier: Primary). The older dependabot PR **#607** ("Bump
`github.com/russellhaering/goxmldsig` from 1.4.0 to 1.5.0") is likewise still open
([crewjam/saml PR #607](https://github.com/crewjam/saml/pull/607) — accessed 2026-10-22, confidence:
High, tier: Primary), and the tracking issue **#616** ("Upgrade goxmldsig from v1.4.0 to v.1.5.0", opened
2025-04-29) is still **Open**, unassigned and unlabelled, with the reporter noting it is blocked purely
on a *test-expectation* mismatch — goxmldsig v1.5.0 changed the error string from `"Signature could not
be verified"` to `"crypto/rsa: verification error"` — and pointing at PR #662, which relaxes those
assertions ([crewjam/saml issue #616](https://github.com/crewjam/saml/issues/616) — accessed 2026-10-22,
confidence: High, tier: Primary).

The consequence is stated plainly in §4: **upgrading `crewjam/saml` alone does not fix CVE-2026-33487,
and tracking `main` does not fix it either.** Asmita must carry an explicit transitive override. This
is the precedent every serious Go SAML consumer has already adopted (§5), and it is exactly the kind of
clause the ADR has to make binding rather than advisory.

---

## 2. The advisory corpus

### 2.1 `github.com/crewjam/saml` — five GitHub Security Advisories

The repository's "Security and quality" tab shows five advisories, and the OSV query for the package
returns eight records (four of the GHSAs are mirrored into the Go vulnerability database under `GO-…`
identifiers), de-duplicating to five distinct advisories ([GitHub security advisories API — crewjam/saml](https://api.github.com/repos/crewjam/saml/security-advisories)
— accessed 2026-10-22, confidence: High, tier: Primary; [OSV query — github.com/crewjam/saml](https://api.osv.dev/v1/query)
— accessed 2026-10-22, confidence: High, tier: Primary).

| GHSA | CVE / alias | Severity | CVSS v3.1 vector | Published | Affected → fixed | Attack in one line |
|---|---|---|---|---|---|---|
| [GHSA-4hq8-gmxx-h6w9](https://github.com/crewjam/saml/security/advisories/GHSA-4hq8-gmxx-h6w9) | CVE-2020-27846, GO-2021-0058 | CRITICAL | `AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H` | 2021-06-23 (GHSA) / 2020-12-14 (CVE) | introduced 0 → **fixed 0.4.3** | XML processing error: a crafted response defeats the round-trip/signature-wrap check, so a signature over one element validates a different element. |
| [GHSA-j2jp-wvqg-wc2g](https://github.com/crewjam/saml/security/advisories/GHSA-j2jp-wvqg-wc2g) | CVE-2022-41912, GO-2022-1129 | CRITICAL | `AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:N` | 2022-11-29 | introduced 0 → **fixed 0.4.9** | Response containing multiple `<Assertion>` elements lets an attacker smuggle an attacker-signed assertion alongside a legitimately signed one (authentication bypass). |
| [GHSA-5mqj-xc49-246p](https://github.com/crewjam/saml/security/advisories/GHSA-5mqj-xc49-246p) | CVE-2023-28119, GO-2023-1664 | HIGH | `AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:H` | 2023-03-22 | introduced 0 → **fixed 0.4.13** | Deflate decompression bomb: a small POST body inflates to exhaust memory (denial of service). |
| [GHSA-267v-3v32-g6q5](https://github.com/crewjam/saml/security/advisories/GHSA-267v-3v32-g6q5) | CVE-2023-45683, GO-2023-2114 | HIGH | `AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:L` | 2023-10-17 | introduced 0 → **fixed 0.4.14** | Missing `Binding` syntax validation: a malicious IdP-chosen binding string is reflected into generated HTML, yielding stored/reflected XSS in the SP's POST-binding form. |

(all rows: [OSV query — github.com/crewjam/saml](https://api.osv.dev/v1/query) + per-ID OSV records +
the Go vulnerability database index `https://vuln.go.dev/index/modules.json.gz` — accessed 2026-10-22,
confidence: High, tier: Primary, with the caveat on the fifth advisory recorded in §10)

**Every one of these four crewjam/saml CVEs predates `v0.5.1`** and is therefore fixed in the version
Asmita would adopt; the Go vulnerability database lists exactly these four `GO-` ids for the package
with fixed versions 0.4.3, 0.4.9, 0.4.13 and 0.4.14 ([Go vulnerability database index — github.com/crewjam/saml](https://vuln.go.dev/index/modules.json.gz)
— accessed 2026-10-22, confidence: High, tier: Primary). The historical pattern matters for the ADR
because it is a pattern of *repeated signature-verification defects in the same trust boundary*: two
signature bypasses (2020, 2022), one XML-processing bypass (2020), one XSS (2023), one DoS (2023) — four
of the five are in the assertion-validation path. A library with this defect density in its core
verification routine is precisely the dependency that a small-libs IAM project needs an explicit
patch-vigilance regime for.

### 2.2 `github.com/russellhaering/goxmldsig` — six advisories, one of them a live signature bypass

The OSV query for the package returns nine records de-duplicating to six distinct advisories
([OSV query — github.com/russellhaering/goxmldsig](https://api.osv.dev/v1/query) — accessed 2026-10-22,
confidence: High, tier: Primary).

| GHSA / GO id | CVE | Severity | CVSS v3.1 | Published | Affected → fixed | Attack in one line |
|---|---|---|---|---|---|---|
| [GHSA-479m-364c-43vc](https://github.com/russellhaering/goxmldsig/security/advisories/GHSA-479m-364c-43vc) | **CVE-2026-33487**, GO-2026-4753 | HIGH | `AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:H/A:N` | 2026-03-18 | introduced 0 → **fixed 1.6.0** (`last_known_affected_version_range: <= 1.5.0`) | `validateSignature` takes the address of a range loop variable, so the verified `Reference` always resolves to the *last* reference in `SignedInfo` — an attacker can substitute the content of one signed element for another and the signature still validates. CWE-347 / CWE-682. |
| [GHSA-q547-gmf8-8jr7](https://github.com/russellhaering/goxmldsig/security/advisories/GHSA-q547-gmf8-8jr7) | CVE-2020-15216, GO-2020-0050 | MODERATE | `AV:N/AC:H/PR:N/UI:R/S:U/C:N/I:H/A:N` | 2021-05-24 | introduced 0 → **fixed 1.1.0** | XML digital-signature validation bypass in goxmldsig. |
| [GHSA-m9hp-7r99-94h5](https://github.com/dexidp/dex/security/advisories/GHSA-m9hp-7r99-94h5) | CVE-2020-26290, CVE-2020-27847 | CRITICAL | `AV:N/AC:L/PR:N/UI:R/S:C/C:H/I:H/A:N` | 2021-12-20 | dex: introduced 0 → fixed 2.27.0; **goxmldsig: introduced 0 → fixed 1.1.0** | "Critical security issues in XML encoding" — filed against Dex, but the same advisory also declares goxmldsig < 1.1.0 affected. |
| [GHSA-mqqv-chpx-vq25](https://github.com/russellhaering/goxmldsig/security/advisories/GHSA-mqqv-chpx-vq25) / GHSA-prjq-f4q3-fvfr / GO-2020-0046 | CVE-2020-7711, CVE-2020-7731 | HIGH | `AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:H` | 2021-04-14 (GO), 2022-10-07 / 2022-11-15 (GHSA) | goxmldsig: introduced 0 → **fixed 1.1.1**; gosaml2: introduced 0 → fixed 0.7.0 | Nil-pointer dereference / panic on a malformed XML digital signature (CWE-476) — remote crash. |

(accessed 2026-10-22, confidence: High, tier: Primary — per-id OSV records, the GitHub advisory
database raw JSON, and the Go vulnerability database index all agree on the version boundaries)

The Go vulnerability database carries exactly three ids for goxmldsig — GO-2020-0046 (fixed 1.1.1),
GO-2020-0050 (fixed 1.1.0) and **GO-2026-4753 (fixed 1.6.0)** ([Go vulnerability database index — github.com/russellhaering/goxmldsig](https://vuln.go.dev/index/modules.json.gz)
— accessed 2026-10-22, confidence: High, tier: Primary). This matters operationally: govulncheck reads
the Go vulnerability database, and GO-2026-4753 is present, so **govulncheck will detect
CVE-2026-33487** if goxmldsig is in the build graph at a version < 1.6.0. That is verified empirically
in §8.

### 2.3 The other three dependencies have no advisory history at all

OSV queries for `github.com/beevik/etree`, `github.com/mattermost/xml-roundtrip-validator` and
`github.com/jonboulle/clockwork` each return **zero** vulnerability records
([OSV query — github.com/beevik/etree](https://api.osv.dev/v1/query),
[OSV query — github.com/mattermost/xml-roundtrip-validator](https://api.osv.dev/v1/query),
[OSV query — github.com/jonboulle/clockwork](https://api.osv.dev/v1/query) — accessed 2026-10-22,
confidence: High, tier: Primary; corroborated by their absence from the Go vulnerability database
module index). Absence of advisories is not absence of risk: `xml-roundtrip-validator` is the
XML-canonicalisation guard that defends against the CVE-2020-27846 class of attack, it has released
exactly one version ever (`v0.1.0`, 2020-12-19) and its repository's last commit is 2023-05-02
([Go module proxy — xml-roundtrip-validator](https://proxy.golang.org/github.com/mattermost/xml-roundtrip-validator/@latest)
— accessed 2026-10-22, confidence: High, tier: Primary). It is *frozen but stable and tiny*, which is a
defensible risk posture — but only if the ADR records it as a watched dependency rather than assuming
"no CVE" means "no maintenance needed".

---

## 3. CVE-2026-33487 / GHSA-479m-364c-43vc — the authoritative record

The full GitHub-reviewed advisory record (author **Tomas Illuminati**, published 2026-03-18T20:18:22Z,
last modified 2026-03-27) is reproduced in the advisory database
([GHSA-479m-364c-43vc.json — github/advisory-database](https://github.com/github/advisory-database/blob/main/advisories/github-reviewed/2026/03/GHSA-479m-364c-43vc/GHSA-479m-364c-43vc.json)
— accessed 2026-10-22, confidence: High, tier: Primary; mirrored by [OSV — GHSA-479m-364c-43vc](https://osv.dev/vulnerability/GHSA-479m-364c-43vc)
— accessed 2026-10-22, confidence: High, tier: Primary, and [NVD — CVE-2026-33487](https://nvd.nist.gov/vuln/detail/CVE-2026-33487)
— accessed 2026-10-22, confidence: High, tier: Primary).

**Affected versions:** `github.com/russellhaering/goxmldsig`, SEMVER range *introduced 0 → fixed 1.6.0*,
with `database_specific.last_known_affected_version_range: "<= 1.5.0"`. **Aliases:** `CVE-2026-33487`
and `GO-2026-4753`. **CVSS v3.1:** `AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:H/A:N` (network, no privileges, no user
interaction; integrity high, confidentiality none, availability none). **CWE:** CWE-347 (Improper
Verification of Cryptographic Signature) and CWE-682 (Incorrect Calculation). **NVD publish date:**
2026-03-26.

**Nature of the bypass.** `validateSignature` in `validate.go` iterates `signedInfo.References` looking
for the one whose `URI` matches the signed element's `ID`, and assigns `ref = &_ref` — the address of
the *loop variable*. Under Go's pre-1.22 loop-variable semantics (and whenever the module's `go.mod`
declares a language version older than 1.22) the compiler allocates that variable once, so every
pointer to it ends up aliasing the **last** iteration's value. The advisory's PoC signs two elements,
adds a second `Reference` to the same `SignedInfo`, mutates the first element to match the second, and
shows the signature still validating. The impact section is explicit: *"This vulnerability lets an
attacker get around integrity checks for certain signed elements by replacing their content with the
content from another element that is also referenced in the same signature."* The upstream fix (in
goxmldsig `v1.6.0`) rewrites the loop to index into the slice — `for i := range signedInfo.References { …
ref = &signedInfo.References[i]; break }` — and the release notes for `v1.6.0` (2026-03-18, the same day
as the advisory) list *"Security: Fix possible signature validation bypass caused by loop variable
capture in validateSignature (GHSA-479m-364c-43vc)"*, together with a bump of the minimum Go version
to 1.23 and new fuzz tests for XML signature validation and canonicalization
([goxmldsig releases — v1.6.0](https://github.com/russellhaering/goxmldsig/releases/tag/v1.6.0) —
accessed 2026-10-22, confidence: High, tier: Primary). Upstream's response time — advisory and fix on
the same day — is good; the problem is entirely in *distribution*, not in remediation (§4, §5).

**Downstream projects affected.** The GitHub advisory does not enumerate downstream consumers, so the
affected set was established empirically by reading each consumer's `go.mod` (§5). The affected
population is exactly "every Go project that pulls `crewjam/saml` or `russellhaering/gosaml2` without
an explicit goxmldsig floor". Concretely confirmed affected: **`crewjam/saml` itself at v0.4.14, v0.5.0,
v0.5.1 and `main`** (all pin goxmldsig ≤ v1.4.0) and **`gravitational/teleport`**, which pins
`github.com/crewjam/saml v0.4.14` + `github.com/russellhaering/goxmldsig v1.4.0`
([gravitational/teleport go.mod](https://github.com/gravitational/teleport/blob/main/go.mod) — accessed
2026-10-22, confidence: High, tier: Primary). Confirmed **not** affected: Grafana, ZITADEL, StackRox,
Dex and Teleport's own fork all pin goxmldsig ≥ v1.6.0 (§5).

**A second, quieter exposure inside goxmldsig itself.** The `v1.6.0` release also introduced a
*hardening* change worth knowing about: `v1.6.1` (2026-08-04) shipped *"etreeutils: enforce node limits
during canonicalization"* by ericchiang (a Dex maintainer), alongside the etree bump to v1.7.0
([goxmldsig releases — v1.6.1](https://github.com/russellhaering/goxmldsig/releases/tag/v1.6.1) —
accessed 2026-10-22, confidence: High, tier: Primary). A node limit during canonicalization is a
resource-exhaustion guard in the XML-DSig path — i.e. exactly the kind of defence an IAM platform wants
in front of an untrusted IdP. The ADR should therefore floor goxmldsig at **v1.6.1**, not v1.6.0.

---

## 4. Which `crewjam/saml` version pins which `goxmldsig` — and the answer to the override question

Reading the upstream `go.mod` at each tag (from the module proxy's `.mod` endpoint, cross-checked
against `raw.githubusercontent.com`) gives the complete pin map
([Go module proxy — crewjam/saml](https://proxy.golang.org/github.com/crewjam/saml/@v/list) and the
per-version `.mod` endpoints; [crewjam/saml main go.mod](https://github.com/crewjam/saml/blob/main/go.mod)
— accessed 2026-10-22, confidence: High, tier: Primary):

| crewjam/saml version | released | `goxmldsig` pinned | `beevik/etree` | `golang-jwt/jwt` | `xml-roundtrip-validator` | `jonboulle/clockwork` | Affected by CVE-2026-33487? |
|---|---|---|---|---|---|---|---|
| `v0.4.14` | 2023-10-14 | **v1.3.0** | v1.1.0 | jwt/v4 v4.4.3 | v0.1.0 | v0.2.2 | **YES** |
| `v0.5.0` | 2025-04-12 | **v1.4.0** | v1.5.0 | jwt/v4 v4.5.2 | v0.1.0 | v0.2.2 | **YES** |
| `v0.5.1` | 2025-04-14 | **v1.4.0** | v1.5.0 | jwt/v4 v4.5.2 | v0.1.0 | v0.2.2 | **YES** |
| `main` (unreleased) | last commit 2025-05-09 | **v1.4.0** | v1.5.0 | **jwt/v5 v5.2.2** | v0.1.0 | v0.2.2 | **YES** |

**Every published version of crewjam/saml, and its unreleased `main`, pins a vulnerable goxmldsig.**
The answer to the design question is therefore unambiguous:

> **Upgrading `crewjam/saml` alone does not fix CVE-2026-33487, and neither does tracking `main`.**
> Asmita must carry an explicit `require github.com/russellhaering/goxmldsig v1.6.1` (or a
> `replace` directive to the same version) in every module that transitively depends on
> `crewjam/saml`, and the ADR must make that override a *tested invariant* rather than a one-time
> edit.

This was verified empirically, not merely inferred. In a scratch module, `go get
github.com/crewjam/saml@v0.5.1` resolves to `github.com/russellhaering/goxmldsig v1.4.0`
(confirmed by the resolved `go.mod`), and `govulncheck ./...` then reports:

```
Vulnerability #15: GO-2026-4753
    Loop Variable Capture Signature Bypass in goxmldsig in
    github.com/russellhaering/goxmldsig
  Module: github.com/russellhaering/goxmldsig
    Found in: github.com/russellhaering/goxmldsig@v1.4.0
    Fixed in: github.com/russellhaering/goxmldsig@v1.6.0
```

with **exit code 3** (local reproduction on go1.26.3, govulncheck v1.9.0, 2026-10-22 — accessed
2026-10-22, confidence: High, tier: Primary). Adding the explicit override `go get
github.com/russellhaering/goxmldsig@v1.6.1` makes GO-2026-4753 disappear from the report entirely
(same local reproduction — accessed 2026-10-22, confidence: High, tier: Primary). Note the useful side
effect: goxmldsig `v1.6.1`'s own `go.mod` requires `beevik/etree v1.7.0` and `jonboulle/clockwork
v0.5.0` ([go.mod — goxmldsig v1.6.1](https://proxy.golang.org/github.com/russellhaering/goxmldsig/@v/v1.6.1.mod)
— accessed 2026-10-22, confidence: High, tier: Primary), so the single override modernises the whole
SAML transitive subtree from below (etree v1.5.0 → v1.7.0, clockwork v0.2.2 → v0.5.0) — and because
Go's minimal version selection only ever *raises* versions, the override can never be silently undone
by a future `go mod tidy` or by a `go get` of a *lower* version of another dependency. It *can* be
undone by a `go get` of a *higher* goxmldsig version, which is benign.

**Why `replace` is not needed.** Because Go's MVS selects the maximum of all requested versions, a
direct `require` of `v1.6.1` in the consuming module is sufficient and is preferable: it is visible in
the module's own `go.mod` (so `go mod graph`, `go list -m all` and every scanner see it), it survives
`go mod tidy`, and it does not fork the module's identity the way a `replace` to a mirror path does.
Every downstream consumer surveyed in §5 uses exactly this pattern — a direct `require` on
goxmldsig — rather than a `replace`. The one exception is Teleport, which uses `replace` because it
replaces *crewjam/saml itself* with its own fork, not to fix goxmldsig.

---

## 5. How downstream projects mitigated it — the precedent Asmita should follow

The ecosystem's revealed preference is unambiguous: **every serious Go SAML consumer pins goxmldsig
forward itself.** The quoted `go.mod` lines below are the concrete precedent to cite in Asmita's ADR.

**Grafana — direct `require`, plus a maintained fork of crewjam/saml.** Grafana does not use upstream
crewjam/saml at all; it uses its own fork pinned to a commit
(`github.com/grafana/saml v0.4.15-0.20260916103902-393394c6d16c`) and pins the fixed goxmldsig in *both*
its root module and its fork:

```
# grafana/grafana go.mod
github.com/grafana/saml v0.4.15-0.20260916103902-393394c6d16c // @grafana/identity-access-team
github.com/russellhaering/goxmldsig v1.6.1 // @grafana/grafana-backend-group
github.com/beevik/etree v1.8.0 // @grafana/grafana-backend-group
github.com/mattermost/xml-roundtrip-validator v0.1.0 // @grafana/identity-access-team
github.com/jonboulle/clockwork v0.5.0 // @grafana/identity-access-team

# grafana/saml go.mod (the fork)
module github.com/grafana/saml
require (
	github.com/russellhaering/goxmldsig v1.6.1
	github.com/beevik/etree v1.7.0
	github.com/mattermost/xml-roundtrip-validator v0.1.0
	github.com/jonboulle/clockwork v0.5.0 // indirect
)
```

([grafana/grafana go.mod](https://github.com/grafana/grafana/blob/main/go.mod) and [grafana/saml go.mod](https://github.com/grafana/saml/blob/main/go.mod)
— accessed 2026-10-22, confidence: High, tier: Primary). Grafana's fork is based on crewjam **v0.4.14**
— i.e. Grafana traded away crewjam's v0.5.x features (ECDSA SP support, `LogoutBindings`, the
`ValidateRequestID`/`ValidateAudienceRestriction` hooks, dependency cleanups) to gain control of the
dependency graph. **Asmita should not follow this half of Grafana's pattern**; it should follow the
`require` half.

**ZITADEL — direct `require` on goxmldsig, no `replace` for SAML.** ZITADEL is the closest
architectural peer to Asmita (a multi-tenant IAM that also implements the SAML **SP** role):

```
# zitadel/zitadel go.mod
github.com/crewjam/saml v0.5.1
github.com/russellhaering/goxmldsig v1.6.0
github.com/beevik/etree v1.6.0
github.com/jonboulle/clockwork v0.5.0
github.com/mattermost/xml-roundtrip-validator v0.1.0 // indirect
```

(verified against the local clone at `.refs/zitadel/go.mod` — accessed 2026-10-22, confidence: High,
tier: Primary; cross-checked against [zitadel/zitadel go.mod](https://github.com/zitadel/zitadel/blob/main/go.mod)
— accessed 2026-10-22, confidence: High, tier: Primary). ZITADEL's `go.mod` contains exactly one
`replace` directive in the whole file (`replace github.com/go-ini/ini => gopkg.in/ini.v1 v1.67.1`) — no
SAML-related replacement — confirming the "explicit `require`" pattern. Note ZITADEL sits on goxmldsig
**v1.6.0**, i.e. it has the security fix but *not* the v1.6.1 canonicalisation node-limit hardening;
Asmita should floor at v1.6.1.

**StackRox — direct `require` on goxmldsig, with `gosaml2` rather than crewjam:**

```
# stackrox/stackrox go.mod
github.com/russellhaering/gosaml2 v0.12.0
github.com/russellhaering/goxmldsig v1.6.1
```

([stackrox/stackrox go.mod](https://github.com/stackrox/stackrox/blob/master/go.mod) — accessed
2026-10-22, confidence: High, tier: Primary).

**Dex — direct `require`, no SAML library at all.** Dex hand-rolls the SP role on `goxmldsig` +
`etree`:

```
# dexidp/dex go.mod
github.com/beevik/etree v1.8.1
github.com/mattermost/xml-roundtrip-validator v0.1.0
github.com/russellhaering/goxmldsig v1.6.1
github.com/jonboulle/clockwork v0.5.0 // indirect
```

([dexidp/dex go.mod](https://github.com/dexidp/dex/blob/master/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary).

**Teleport — a fork, and a warning.** Teleport replaces crewjam/saml with its own fork *and* still
pins the vulnerable goxmldsig:

```
# gravitational/teleport go.mod
github.com/crewjam/saml v0.4.14
github.com/russellhaering/goxmldsig v1.4.0
replace github.com/crewjam/saml => github.com/gravitational/saml v0.4.15-teleport.1
```

and the fork itself (`github.com/gravitational/saml`, module path `github.com/crewjam/saml`) also pins
`github.com/russellhaering/goxmldsig v1.4.0`
([gravitational/teleport go.mod](https://github.com/gravitational/teleport/blob/main/go.mod) and
[gravitational/saml go.mod](https://github.com/gravitational/saml/blob/main/go.mod) — accessed 2026-10-22,
confidence: High, tier: Primary). **Teleport is currently exposed to CVE-2026-33487.** The lesson for
Asmita: forking a dependency transfers responsibility for *its whole* transitive graph, and a fork is
not automatically safer than an upstream pin. Asmita's small-libs policy should treat "we now maintain a
fork" as a red flag requiring an ADR, not as a mitigation.

**RetailNext — a fork that *does* carry the fix.** `github.com/retailnext/saml` is a fork whose
`go.mod` declares `module github.com/crewjam/saml` and pins `github.com/russellhaering/goxmldsig
v1.6.0` — this is the fork whose branch PR #662 is built from, i.e. the community has already done the
work and upstream has not merged it
([retailnext/saml go.mod](https://raw.githubusercontent.com/retailnext/saml/main/go.mod) — accessed
2026-10-22, confidence: Medium, tier: Established — read from the raw file; the repository's
relationship to upstream was inferred from PR #662's head branch and the shared module path).

**Summary of the precedent.** Three distinct patterns exist in the ecosystem, and the ADR should
explicitly choose among them:

1. **Explicit `require` on the fixed transitive version** (ZITADEL, Grafana, StackRox, Dex, RetailNext)
   — *recommended for Asmita*;
2. **Fork the SAML library** (Grafana's fork, Teleport's fork, RetailNext's fork) — high cost, transfers
   the whole transitive graph's maintenance onto Asmita, and (in Teleport's case) can actually *reduce*
   security;
3. **Do nothing and wait** (crewjam/saml upstream, PR #662) — not viable: the PR has been open since
   March 2026 and `main` has been frozen since May 2025.

---

## 6. Current versions, release dates and maintenance status (as of 2026-10-22)

| Dependency | Latest | Released | Last commit on default branch | Maintenance read | Evidence |
|---|---|---|---|---|---|
| `github.com/crewjam/saml` | **v0.5.1** | 2025-04-14 | **2025-05-09** (commit `34654031`, "update to jwt v5 (#614)") | **Frozen.** No release for 18+ months, no commit for 17+ months; 64 open issues + 26 open PRs; the goxmldsig security fix (PR #662) is unmerged. | [Go module proxy](https://proxy.golang.org/github.com/crewjam/saml/@latest) (accessed 2026-10-22, High, Primary); [commits atom feed](https://github.com/crewjam/saml/commits/main.atom) (accessed 2026-10-22, High, Primary) |
| `github.com/russellhaering/goxmldsig` | **v1.6.1** | 2026-08-04 | 2026-08-04 (the v1.6.1 tag) | **Actively maintained** — v1.6.0 shipped the CVE fix on the day of the advisory; v1.6.1 added canonicalisation node limits. | [Go module proxy](https://proxy.golang.org/github.com/russellhaering/goxmldsig/@latest) (accessed 2026-10-22, High, Primary); [releases](https://github.com/russellhaering/goxmldsig/releases) (accessed 2026-10-22, High, Primary) |
| `github.com/beevik/etree` | **v1.8.1** | 2026-09-23 | 2026-09-23 | **Actively maintained.** crewjam/saml pins v1.5.0 — three minors behind. | [Go module proxy](https://proxy.golang.org/github.com/beevik/etree/@latest) (accessed 2026-10-22, High, Primary); [commits atom feed](https://github.com/beevik/etree/commits/main.atom) (accessed 2026-10-22, High, Primary) |
| `github.com/mattermost/xml-roundtrip-validator` | **v0.1.0** | 2020-12-19 (only release ever) | **2023-05-02** | **Frozen but stable.** One version, ~10 KB of code, zero advisories. Acceptable risk *provided* the ADR records it as watched. | [Go module proxy](https://proxy.golang.org/github.com/mattermost/xml-roundtrip-validator/@latest) (accessed 2026-10-22, High, Primary); [commits atom feed](https://github.com/mattermost/xml-roundtrip-validator/commits/master.atom) (accessed 2026-10-22, High, Primary) |
| `github.com/jonboulle/clockwork` | **v0.5.0** | 2024-11-29 | 2024-11-29 | **Quietly maintained.** crewjam/saml pins v0.2.2 (indirect, test-only). | [Go module proxy](https://proxy.golang.org/github.com/jonboulle/clockwork/@latest) (accessed 2026-10-22, High, Primary) |
| `github.com/golang-jwt/jwt/v4` | v4.5.2 | 2025-03-21 | — | Used by crewjam/saml v0.5.1; v5 is the pending breaking change on upstream `main` (`jwt.RegisteredClaims`). | [Go module proxy](https://proxy.golang.org/github.com/golang-jwt/jwt/v4/@latest) (accessed 2026-10-22, High, Primary) |
| `github.com/golang-jwt/jwt/v5` | v5.3.1 | 2026-01-28 | — | The version upstream `main` moves to; Asmita should expect a compile break when crewjam releases it. | [Go module proxy](https://proxy.golang.org/github.com/golang-jwt/jwt/v5/@latest) (accessed 2026-10-22, High, Primary) |

**Reading:** the fragile link in the SAML subtree is not `goxmldsig`, `etree` or the round-trip
validator — it is **crewjam/saml itself**, which is frozen while its dependencies move. Asmita is
choosing to depend on a component whose upstream has effectively stopped, which is exactly why the ADR
must specify the override, the scan cadence and the swap criteria explicitly rather than trusting
"the maintainer will bump it".

---

## 7. What a patch-vigilance ADR should concretely say

The following is the analyst's synthesis — a proposed clause set, not sourced fact. Each clause is
annotated with the evidence that motivates it.

### (a) Signals monitored

Four signals, each with a named owner and a place where findings are recorded:

1. **OSV / GitHub Security Advisories** for the five named modules — the authoritative source. A
   query like `api.osv.dev/v1/query` against `github.com/crewjam/saml`,
   `github.com/russellhaering/goxmldsig`, `github.com/beevik/etree`,
   `github.com/mattermost/xml-roundtrip-validator`, `github.com/jonboulle/clockwork` is the exact
   mechanism used to produce §2 and is cheap enough to run by hand monthly.
2. **The Go vulnerability database** (`vuln.go.dev`), because that is what `govulncheck` consumes —
   and because it is *narrower* than OSV: it carries four ids for crewjam/saml and three for
   goxmldsig. A dependency that OSV knows about but the Go DB does not is invisible to govulncheck
   and needs a manual watch.
3. **Upstream release and commit feeds** for crewjam/saml and goxmldsig — specifically "did upstream
   merge a goxmldsig bump" (PR #662) and "did a new release land".
4. **deps.dev / OSV-Scanner** as the SBOM-level cross-check (see §7e).

### (b) Cadence

Weekly, automated, and *not* tied to release events, because the goxmldsig case shows the lag between
advisory and fix can be **zero** (fixed the same day) while the lag between fix and *downstream
consumption* is **unbounded** (crewjam/saml is still on the vulnerable pin 7 months later). Concretely:
a weekly Dependabot `gomod` lane for version updates, a weekly `osv-scanner`/`govulncheck` CI job,
and a **monthly human review** of the four upstream signals above recorded in the design doc's §8
open-questions table.

### (c) Escalation path

Because the CVE-2026-33487 case is a *signature bypass on an identity-federation trust boundary*, the
ADR should define severity bands with pre-agreed SLAs rather than leaving it to the implementer:

- **Band A — signature/identity bypass or authentication bypass in a dependency in the SAML/OIDC
  verification path** (e.g. GO-2026-4753): patch within **7 days**, or ship a compensating control
  (e.g. reject any assertion whose `SignedInfo` carries more than one `Reference` — a cheap, targeted
  mitigation for exactly this defect class) and patch within 30 days. Asmita's deny-closed posture
  makes such compensating controls idiomatic.
- **Band B — DoS / resource exhaustion reachable from an unauthenticated endpoint**: 14 days.
- **Band C — everything else (e.g. a vulnerability in a test-only or build-only dependency)**: next
  release, tracked in the design doc.

Every Band A and B finding must produce a GitHub issue in the milestone's tracker and a line in the
design doc's §10 verification record, mirroring how M2.2/M2.3 recorded their verification.

### (d) Pinned-version policy and explicit transitive overrides

This is the heart of the ADR. It should state, as an **invariant with a test**:

> `github.com/crewjam/saml` is pinned to `v0.5.1` **and** `github.com/russellhaering/goxmldsig` is
> pinned to `>= v1.6.1` by an explicit `require` in every module whose build graph contains
> `crewjam/saml`. `github.com/beevik/etree` is pinned to `>= v1.7.0` and
> `github.com/jonboulle/clockwork` to `v0.5.0` for the same reason (they come along with the goxmldsig
> override, and leaving them at crewjam's pins would keep a stale, unaudited XML DOM parser in the
> trust path). The pin is asserted by a test that reads `go list -m all` and fails if
> `goxmldsig < v1.6.1`.

That last clause — a *test*, not a review comment — is the difference between "we pinned it" and "the
pin survives". It is directly motivated by the empirical observation in §4 that a plain
`go get github.com/crewjam/saml@v0.5.1` silently produces the vulnerable pin, and by upstream's own
failure to merge the fix.

### (e) Swap criteria — when to replace the library

The ADR should pre-commit to replacement triggers, so that the decision is not re-litigated under
pressure during an incident:

- **Immediate swap evaluation** if a *new* signature-bypass or authentication-bypass CVE is published
  against `crewjam/saml` or `goxmldsig` and no fixed version is available within 30 days.
- **Mandatory swap evaluation** if upstream `main` remains unmerged for the security fix (PR #662)
  for **90 days after** the SAML-SP ships, or if crewjam/saml has no release for **12 months** — as of
  2026-10-22 that condition is already met on the release axis (last release 2025-04-14) and
  half-met on the PR axis (PR #662 open since March 2026). The named alternative is
  `github.com/russellhaering/gosaml2` (maintained, `v0.12.0`, `v2` in preparation) or the
  hand-rolled-on-goxmldsig route that Dex takes.
- **Forced swap** if the SAML-SP's *protocol* requirements exceed what crewjam/saml can express
  without patching upstream (the M2.6 gap list — `Version`, `SubjectConfirmation.Method`,
  `AuthnStatement.SessionNotOnOrAfter`, `AuthnContextClassRef` — is the current candidate list).
- **Not a swap trigger**: a new crewjam/saml *minor* release alone. v0.5.1 is already the newest and
  the v0.6.0 that follows will carry the `jwt/v5` `jwt.RegisteredClaims` migration — a compile break to
  absorb, not a security event.

### (f) How the finding reaches CI

The concrete recommendation, validated empirically in §8:

- **`govulncheck` in CI, run once per module**, added to the `check` target — *not* to M6.4. The
  argument for putting it in `make check` rather than deferring to the "security hardening" milestone
  is the CVE-2026-33487 timeline: the advisory was published 2026-03-18 and a vulnerable pin was
  *still reachable* from `crewjam/saml` in October. A check that only runs at M6.4 would have missed a
  7-month window during which Asmita would have shipped a federation SP.
- **A pin-invariant test** (§7d) as a unit test, so `make check` fails if the goxmldsig floor is
  dropped.
- **`osv-scanner` as a second, independent opinion** — it reads `go.mod` manifests (OSV-Scanner's
  supported-manifest table lists Go `go.mod`), has an SBOM mode (SPDX/CycloneDX), an offline mode, and
  a GitHub Action; its Go call analysis is built on the govulncheck library
  ([OSV-Scanner — project source scanning](https://google.github.io/osv-scanner/usage/scan-source) and
  [OSV-Scanner — supported artifacts and manifests](https://google.github.io/osv-scanner/supported-languages-and-lockfiles/)
  — accessed 2026-10-22, confidence: High, tier: Primary; current release `v2.7.0`, 2026-10-12 —
  [Go module proxy — google/osv-scanner/v2](https://proxy.golang.org/github.com/google/osv-scanner/v2/@latest)
  — accessed 2026-10-22, confidence: High, tier: Primary). Two caveats: OSV-Scanner extracts versions
  from `go.mod` on a "best-effort basis" (manifests "do not necessarily record the versions installed"),
  and its transitive dependency resolution is currently implemented for Maven `pom.xml` only — so for
  Go it is a **cross-check on the manifest**, not a replacement for govulncheck's build-graph analysis.
- **SBOM generation**: `cyclonedx-gomod` or `anchore/sbom-action` producing a CycloneDX SBOM per
  release, feeding the compliance evidence pack of M6.1. No source consulted for a Go-specific SBOM
  tool recommendation — treat the tool choice as open.

---

## 8. govulncheck in Go — mechanics, workspaces, exit codes, coverage, limitations

**What it is.** `govulncheck` (module `golang.org/x/vuln`, current release **v1.9.0**, published
2026-10-11) performs *reachability* analysis: it reports a vulnerability only if the vulnerable
function is actually called from the scanned code, which is what makes it low-noise
([pkg.go.dev — golang.org/x/vuln/cmd/govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck)
— accessed 2026-10-22, confidence: High, tier: Primary; [golang/vuln README](https://github.com/golang/vuln/blob/master/README.md)
— accessed 2026-10-22, confidence: High, tier: Primary). By default it fetches the vulnerability
database from `https://vuln.go.dev` on **every run** — the client is HTTP-only (there is no persistent
local cache of the DB in the v1.9.0 client) — so **CI needs network egress to `vuln.go.dev`**; the
`-db` flag accepts a `file://` URL for a mirrored/offline copy
([internal/client/client.go and internal/client/source.go — golang/vuln](https://go.googlesource.com/vuln/+/refs/heads/master/internal/client/client.go)
— accessed 2026-10-22, confidence: High, tier: Primary).

**Exit codes** (from the tool's own source, `internal/scan/errors.go`):

| Exit | Meaning |
|---|---|
| **0** | no vulnerabilities found — *or* the output format is `-json`, `-format sarif` or `-format openvex`, in which case the exit status is **0 regardless of findings** |
| **1** | a generic error (e.g. "no go.mod file") |
| **2** | usage error — invalid flags, no package patterns provided, or the patterns matched no packages |
| **3** | **vulnerabilities found** (the `errVulnerabilitiesFound` sentinel, explicitly "returns exit status 3 when running without the -json flag") |

([internal/scan/errors.go — golang/vuln](https://go.googlesource.com/vuln/+/refs/heads/master/internal/scan/errors.go)
— accessed 2026-10-22, confidence: High, tier: Primary; the `-json`/`-format` exemption is stated in
the [pkg.go.dev "Exit codes" section](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) — accessed
2026-10-22, confidence: High, tier: Primary). **Practical consequence for CI:** if Asmita wants a
machine-readable report *and* a failing build, it must either use the text/SARIF-with-explicit-check
form, or parse the JSON and fail the job itself — because `-json` alone will always exit 0.

**Workspaces: govulncheck must be run per module — this is the decisive operational constraint for
Asmita.** The source is unambiguous: `internal/scan/source.go` begins with

```go
if !gomodExists(dir) {
    return errNoGoMod
}
```

([internal/scan/source.go — golang/vuln](https://go.googlesource.com/vuln/+/refs/heads/master/internal/scan/source.go)
— accessed 2026-10-22, confidence: High, tier: Primary), and `errNoGoMod` is the message *"no go.mod
file — govulncheck only works with Go modules. Try navigating to your module directory."* This was
reproduced locally on a synthetic two-module workspace: running `govulncheck ./...` at the workspace
root (which has `go.work` but no `go.mod`) fails with exactly that message and **exit code 1**
(local reproduction, 2026-10-22 — accessed 2026-10-22, confidence: High, tier: Primary). Two
invocations that *do* work: `govulncheck -C ./appa ./...` from the workspace root, and `govulncheck
./...` executed with the module directory as the working directory (in both cases the `go` command
runs in workspace mode, so the *resolved* dependency versions are the workspace-wide ones — which is
exactly what Asmita wants).

This behaviour is a known, deliberate upstream design, not a bug. The Go team's guidance on the
v1.1.0 regression is explicit: *"we highly recommend that you invoke govulncheck multiple times for
more accurate results"* — because merging modules' information into one analysis degrades precision
(the underlying static analysis is an over-approximation)
([golang/go issue #66863 — "govulncheck v1.1.0: Fatal error when used in a workspace"](https://github.com/golang/go/issues/66863)
— accessed 2026-10-22, confidence: High, tier: Primary; the earlier v1.0.2 workspace regression is
tracked in [golang/go issue #65130](https://github.com/golang/go/issues/65130) — accessed 2026-10-22,
confidence: High, tier: Primary).

**The good news for Asmita:** Asmita's `Makefile` already has the exact loop shape needed. It defines
`MODULES := $(shell go list -m -f '{{.Dir}}')` and every target iterates `for d in $(MODULES); do (cd
"$$d" && …) || exit 1; done`. A govulncheck target is therefore a four-line addition in the existing
style, not a new mechanism (`Makefile` — accessed 2026-10-22, confidence: High, tier: Primary).

**Does it need the module cache populated?** Yes — govulncheck resolves and loads the *source* of every
package in the build graph (`packages.Load` with `NeedDeps`), so the dependency modules must be
downloadable in the job. In practice `go mod download` (or the `go build`/`go vet` steps that
precede it in `make check`) populates `$GOMODCACHE`; the CI job must therefore not run govulncheck
against a cold cache with no network. Additionally, govulncheck analyses the build configuration of
the *Go toolchain on `PATH`* — so the Go version pinned in CI determines which **standard-library**
advisories are reported.

**Does it cover transitive dependencies?** Yes, and it is strictly better than a manifest scan here: it
reports the vulnerability at the level of the *resolved build graph*, with a call stack from Asmita's
own code. In the local reproduction, GO-2026-4753 was reported with the trace
`main.go:6:2: appa.init calls samlsp.init, which calls goxmldsig.init` — i.e. the vulnerable module
was reached transitively through `samlsp`, exactly the transitive case the ADR cares about.

**Documented limitations** (from the tool's own documentation — all of them are relevant to how Asmita
should read a govulncheck report): function-pointer and interface calls are analysed conservatively
(false positives / inaccurate call stacks); calls made through `reflect` are invisible to the analysis
(reachable-only-through-reflect vulnerabilities are **not** reported in source mode); `unsafe` may cause
false negatives; binaries give no call graphs; and — critically for policy — **"there is no support for
silencing vulnerability findings"**
([pkg.go.dev — govulncheck, "Limitations"](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) —
accessed 2026-10-22, confidence: High, tier: Primary; the silencing gap is tracked at
[golang/go issue #61211](https://github.com/golang/go/issues/61211) — accessed 2026-10-22, confidence:
High, tier: Primary). **Asmita therefore cannot use a `#nosec`-style suppression to wave away a
finding** — every finding must be either fixed or accepted with a documented, dated risk decision in
the design doc. That is a good fit for Asmita's evidence-oriented process.

**One more property that matters for this axis:** the Go vulnerability database entry GO-2026-4753
carries **no `ecosystem_specific.symbols`** — it is a module-level advisory with no symbol list
([Go vulnerability database — GO-2026-4753](https://vuln.go.dev/ID/GO-2026-4753.json) — accessed
2026-10-22, confidence: High, tier: Primary). Empirically, govulncheck therefore reports it as an
**affected** vulnerability with package-level "Example traces found" rather than a symbol-level call
stack — it does *not* downgrade it to "informational". That is the right outcome for Asmita: the
finding is fatal to the build (exit 3) and cannot be waved away as unreachable.

---

## 9. What Asmita already has — repository audit (so the design does not duplicate it)

**What exists today.** The repository's entire CI surface is one workflow and one Makefile target set.
`.github/` contains exactly one file, `workflows/ci.yml`, which runs on push to `main` and on pull
requests, provisions a `postgres:16` service, installs `golangci-lint v2.14.0`, then runs `make check`
and `make test-integration` (`.github/workflows/ci.yml` — accessed 2026-10-22, confidence: High, tier:
Primary). The `check` target is `fmt build vet lint boundary docs-links test` (`Makefile` — accessed
2026-10-22, confidence: High, tier: Primary). The boundary and docs-link checks are shell scripts
(`scripts/check-boundaries.sh`, `scripts/check-docs-links.sh`); the other scripts are `demo.sh` and
`oidc-conformance.sh`.

**What does not exist.** There is **no** `govulncheck`, **no** `osv-scanner`, **no** `gosec`, **no**
`gitleaks`, **no** Trivy, **no** SBOM generation, **no** `.github/dependabot.yml`, **no**
`.github/dependabot.yml` or `dependabot.yaml`, and no scan-tool configuration file of any kind
(a filesystem search for `*gitleaks*`, `*trivy*`, `*gosec*`, `*dependabot*`, `*osv*` and `*.snyk`
outside `.refs/` returns nothing; `govulncheck` and `osv-scanner` are not installed on this machine —
accessed 2026-10-22, confidence: High, tier: Primary). The `.golangci.yml` file contains only
`version: "2"` — i.e. golangci-lint runs with **default linters only**, no `gosec` linter enabled
(`.golangci.yml` — accessed 2026-10-22, confidence: High, tier: Primary). M6.4 in `MILESTONES.md` is
the milestone that eventually owns "OWASP in CI, secret scanning, no-secrets-in-repo audit" — so the
ADR must be explicit about which of those clauses it takes *now* (the dependency-vulnerability check)
and which it leaves to M6.4 (secret scanning, OWASP), or the two will collide.

**Two pre-existing conditions that a patch-vigilance clause will immediately hit.**

First — and this is the sharpest finding for Asmita's SAML work — **`modules/authn/go.mod` already
carries stale indirect pins on the entire SAML dependency subtree, at versions *below* the CVE-2026-33487
fix line:**

```
github.com/beevik/etree v1.1.0 // indirect
github.com/crewjam/saml v0.4.14 // indirect
github.com/jonboulle/clockwork v0.2.2 // indirect
github.com/mattermost/xml-roundtrip-validator v0.1.0 // indirect
github.com/russellhaering/goxmldsig v1.3.0 // indirect
```

(`modules/authn/go.mod` — accessed 2026-10-22, confidence: High, tier: Primary). These arrive
transitively through `github.com/zitadel/oidc/v3 v3.51.14`. `go mod why -m` reports for both
`github.com/crewjam/saml` and `github.com/russellhaering/goxmldsig`: *"main module does not need
module …"*, and `go list -deps ./...` in `modules/authn` returns **no** goxmldsig, crewjam or
xml-roundtrip-validator package — so these are **build-graph-absent but manifest-present** pins. The
practical consequence for the ADR: they are currently *invisible to govulncheck* (which only reasons
over the build graph), they sit **below** the fix line (`goxmldsig v1.3.0` < `v1.6.0`), and they are
exactly the shape of latent risk the ADR must police — because the moment any Asmita module imports
`crewjam/saml` (M2.6) or any dependency starts importing `goxmldsig`, the pinned `v1.3.0` becomes live.
The M2.6 change must therefore *raise* these pins, not merely add a new one, and the pin-invariant
test should assert the floor across **all** modules, not just the one that imports SAML.

Second — **dependency hygiene automation is currently broken in this repository.** `go mod tidy -diff`
fails in `modules/authn`, `modules/directory` and `cmd/asmita` (all three verified locally, exit code 1
in each case). In `modules/authn` the failure is an *ambiguous import*:

```
github.com/VinodAtwal/Asmita/modules/audit/contract: ambiguous import: found package
github.com/VinodAtwal/Asmita/modules/audit/contract in multiple modules:
	github.com/VinodAtwal/Asmita/modules/audit      (…/modules/audit/contract)
	github.com/VinodAtwal/Asmita/modules/audit/contract (…/modules/audit)
```

caused by `modules/authn/go.mod` carrying `replace github.com/VinodAtwal/Asmita/modules/audit/contract
=> ../../modules/audit/contract` while `modules/audit/contract/go.mod` **does not exist** (the
`contract` package is a subpackage of the `modules/audit` module, and `go.work` lists only
`./modules/audit`). In `modules/directory` and `cmd/asmita` the failure is different: those modules
have **no** `replace` directives for their intra-repo dependencies, so `go mod tidy` — which ignores the
workspace — tries to fetch `github.com/VinodAtwal/Asmita/...` from the (private, unauthenticated)
origin and fails with *"could not read Username for 'https://github.com': terminal prompts disabled"*
(accessed 2026-10-22, confidence: High, tier: Primary, local repository inspection). **Any ADR clause
that depends on `go mod tidy` — including Dependabot's `gomod` updater, which runs `go get` + `go mod
tidy` per workspace member — will not function until this is fixed.** This is a prerequisite task, not
a patch-vigilance task, and it should be named as such.

Third — the toolchain itself is currently advisory-bearing. `govulncheck ./...` in `modules/authn`
reports **21 reachable standard-library vulnerabilities**, all because the repo's Go version is
go1.26.3 (`go.work` declares `go 1.26.3`; CI installs `go-version: "1.26"`, which floats to the newest
1.26.x — the local run used go1.26.3). The fixed versions required are **go1.26.10** for
`crypto/x509` (GO-2026-6809) and go1.26.9 for `net/http`, `crypto/tls`, `html/template` and
`net/textproto` (GO-2026-6617, GO-2026-6613, GO-2026-6612, GO-2026-6611, GO-2026-6608, GO-2026-6607,
GO-2026-6605, GO-2026-6603, GO-2026-6600, GO-2026-6599, GO-2026-6091, GO-2026-6090, GO-2026-6088),
go1.26.6 for `encoding/asn1`, `encoding/xml`, `net/url` (GO-2026-5972, GO-2026-6218), go1.26.5 for
`crypto/tls` (GO-2026-5856) and go1.26.4 for `net/textproto` (GO-2026-5039, GO-2026-5037) — the full
list of ids observed is GO-2026-6809, 6617, 6613, 6612, 6611, 6610, 6608, 6607, 6605, 6603, 6600, 6599,
6218, 6091, 6090, 6088, 5972, 5856, 5039, 5037, 5026 (local reproduction with govulncheck v1.9.0 on
go1.26.3, 2026-10-22 — accessed 2026-10-22, confidence: High, tier: Primary). **Consequence:** if
govulncheck is wired into `make check` with the current toolchain, CI goes red on the *standard
library* before it ever reaches the SAML tree. The ADR must therefore include a **toolchain floor
clause** ("CI must run a Go patch release whose `crypto/x509` is ≥ go1.26.10 at the time of writing")
or the check will be introduced already failing and will be disabled by the first person who sees it
red.

**A fourth, softer observation:** `docs/designs/00-global/007-iam-platform-architecture.md` already
states the principle this axis asks to operationalise — that narrow-purpose dependencies should be
*"patch-pinned (pin + advisory watch, `dependabot`-style), and swappable at a time"* (line 77) — but
there is no mechanism behind it anywhere in the repo (`docs/designs/00-global/007-iam-platform-architecture.md`
— accessed 2026-10-22, confidence: High, tier: Primary). The SAML-SP ADR should be the place where
that architectural sentence becomes a binding, testable rule, and `docs/STRUCTURE.md` §5 (the
dependency inventory, which already records per-dependency justification and a "chosen" verdict) is the
natural home for the resulting pin list.

---

## 10. Conflicts and caveats in the evidence

- **Conflicting fixed-versions for the crewjam/saml advisories.** The companion document
  `library-landscape.md` in this same folder states CVE-2020-27846 was fixed in **v0.4.2** and
  CVE-2022-41912 in **v0.4.8**. The OSV records and the Go vulnerability database both say
  **v0.4.3** and **v0.4.9** respectively ([OSV — GHSA-4hq8-gmxx-h6w9](https://api.osv.dev/v1/vulns/GHSA-4hq8-gmxx-h6w9),
  [OSV — GHSA-j2jp-wvqg-wc2g](https://api.osv.dev/v1/vulns/GHSA-j2jp-wvqg-wc2g), and the Go DB index
  — accessed 2026-10-22, confidence: High, tier: Primary). Two independent sources outvote one;
  **v0.4.3 / v0.4.9 are correct** and `library-landscape.md` should be corrected in the same change.
- **The fifth "crewjam/saml advisory" is misattributed.** The `library-landscape.md` doc lists
  GHSA-rrfw-hg9m-j47h / CVE-2020-15216 as a crewjam/saml advisory. The authoritative OSV record for
  GHSA-rrfw-hg9m-j47h declares its affected package as **`github.com/russellhaering/goxmldsig`**, with
  `introduced 0 → fixed 0.4.2` — a version number that exists for crewjam/saml, not for goxmldsig. The
  record is internally inconsistent (a data-quality artefact of the GitHub advisory database), and the
  Go vulnerability database's crewjam/saml index contains only four ids, not five. **CVE-2020-15216
  itself belongs to goxmldsig** (GHSA-q547-gmf8-8jr7 / GO-2020-0050, fixed in goxmldsig **v1.1.0**).
  Confidence in this conflict's resolution: Medium-High (the OSV record and the Go DB index agree; the
  GitHub advisory-database raw JSON for GHSA-479m-364c-43vc was read directly and is internally
  consistent, whereas the GHSA-rrfw-hg9m-j47h raw JSON was not re-read in this pass).
- **Advisory counts differ by database.** GitHub's advisories API returns 5 GHSAs for crewjam/saml;
  OSV returns 8 records for the same package because of the Go-DB `GO-…` mirrors; the Go vulnerability
  database index lists 4 ids for crewjam/saml and 3 for goxmldsig. Reconcilable, not contradictory —
  but it means *no single source is complete*, which is itself an argument for the multi-signal
  monitoring clause in §7a.
- **`crewjam/saml` "activity" is misleading.** The repository's `pushed_at` field reads 2026-01-29,
  which suggests recent activity, while the last commit on `main` is 2025-05-09 — the difference is
  Dependabot branch pushes that have never been merged. Two independent sources (the commits atom feed
  and the `go.mod` pin map) confirm the frozen state.
- **The Go vulnerability database has no symbol information for GO-2026-4753**, so govulncheck reports
  the finding at package level. This is confirmed empirically (§8) and is a *good* outcome, but the ADR
  should not assume govulncheck's "affected" bucket is always symbol-precise.
- **Dependabot's Go-workspace support is new and has open defects.** `go.work` support landed in
  dependabot-core on 2026-05-05 (PR #14909, commit `4231fc8`, released in v0.374.0) and closes the
  long-standing issue #6012 ([dependabot/dependabot-core PR #14909](https://github.com/dependabot/dependabot-core/pull/14909)
  — accessed 2026-10-22, confidence: High, tier: Primary; [commit 4231fc8](https://github.com/dependabot/dependabot-core/commit/4231fc81c5e4d1b74fe16a3c33d4a380c96bf35c)
  — accessed 2026-10-22, confidence: High, tier: Primary). But two issues remain open as of
  2026-10-09: **#16519** — *"go.work in a parent directory is not detected when the job directory is a
  workspace member (e.g. security updates)"* — and **#16518** — *"run go list -m all after workspace
  updates to stabilize committed go.work.sum on Go < 1.28"* — plus **#16519**'s companion report that
  workspace updates omit the `go.mod`/`go.sum` changes that `go work sync` produces in *other*
  workspace members ([dependabot/dependabot-core issue #16519](https://github.com/dependabot/dependabot-core/issues/16519),
  [issue #16518](https://github.com/dependabot/dependabot-core/issues/16518) — accessed 2026-10-22,
  confidence: High, tier: Primary). **Asmita's layout — a `go.work` at the repo root with modules in
  subdirectories and no root `go.mod` — is exactly the shape these open defects describe.** A
  Dependabot lane scoped to `directory: "/"` may therefore not raise security updates for Asmita's
  per-module `go.mod` files. The ADR must not assume Dependabot alone covers the gap; govulncheck in
  CI is the safety net, not the redundancy.
- **`go mod tidy` is currently broken repository-wide** (§9). Confidence: High (reproduced three
  times locally). The precise root cause differs between `modules/authn` (ambiguous import of
  `modules/audit/contract`) and `modules/directory`/`cmd/asmita` (missing `replace` directives +
  private origin) — the fix is a separate task.
- **Local toolchain drift.** The `govulncheck` runs reported here used go1.26.3, the same version the
  local `go.work` declares; CI pins only `"1.26"`, so CI will float to a newer 1.26.x and will produce
  a *different* (smaller) standard-library finding set on any given day. Any baseline the ADR
  records must state the Go version it was produced with.
- **Negative finding on a Go-specific SBOM tool.** No source was consulted that recommends a specific
  Go SBOM generator beyond the generic CycloneDX/SPDX formats that OSV-Scanner accepts; the ADR should
  treat the SBOM tool choice as an open question rather than a decided clause.

---

## 11. Sources

| # | Source | URL / path | Tier |
|---|---|---|---|
| 1 | OSV query — github.com/crewjam/saml | https://api.osv.dev/v1/query | Primary |
| 2 | OSV records — GHSA-4hq8-gmxx-h6w9, GHSA-j2jp-wvqg-wc2g, GHSA-5mqj-xc49-246p, GHSA-267v-3v32-g6q5, GHSA-rrfw-hg9m-j47h | https://api.osv.dev/v1/vulns/{id} | Primary |
| 3 | OSV query — github.com/russellhaering/goxmldsig | https://api.osv.dev/v1/query | Primary |
| 4 | OSV records — GHSA-479m-364c-43vc, GHSA-q547-gmf8-8jr7, GHSA-m9hp-7r99-94h5, GHSA-mqqv-chpx-vq25, GHSA-prjq-f4q3-fvfr, GO-2020-0046 | https://api.osv.dev/v1/vulns/{id} | Primary |
| 5 | GitHub advisory database raw JSON — GHSA-479m-364c-43vc | https://github.com/github/advisory-database/blob/main/advisories/github-reviewed/2026/03/GHSA-479m-364c-43vc/GHSA-479m-364c-43vc.json | Primary |
| 6 | NVD — CVE-2026-33487 | https://nvd.nist.gov/vuln/detail/CVE-2026-33487 | Primary |
| 7 | Go vulnerability database — module index | https://vuln.go.dev/index/modules.json.gz | Primary |
| 8 | Go vulnerability database — GO-2026-4753 | https://vuln.go.dev/ID/GO-2026-4753.json | Primary |
| 9 | Go module proxy — crewjam/saml (+ per-version `.mod`) | https://proxy.golang.org/github.com/crewjam/saml/@v/list | Primary |
| 10 | crewjam/saml go.mod — v0.4.14 / v0.5.0 / v0.5.1 / main | https://github.com/crewjam/saml/blob/{v0.4.14,v0.5.0,v0.5.1,main}/go.mod | Primary |
| 11 | crewjam/saml issue #616, PR #607, PR #662 | https://github.com/crewjam/saml/issues/616 · /pull/607 · /pull/662 | Primary |
| 12 | crewjam/saml commits atom feed | https://github.com/crewjam/saml/commits/main.atom | Primary |
| 13 | goxmldsig releases (v1.5.0, v1.6.0, v1.6.1) | https://github.com/russellhaering/goxmldsig/releases | Primary |
| 14 | goxmldsig go.mod — v1.5.0 / v1.6.0 / v1.6.1 | https://proxy.golang.org/github.com/russellhaering/goxmldsig/@v/{v}.mod | Primary |
| 15 | Go module proxy — beevik/etree, xml-roundtrip-validator, jonboulle/clockwork, golang-jwt/jwt/v4, golang-jwt/jwt/v5, google/osv-scanner/v2 | https://proxy.golang.org/… | Primary |
| 16 | etree / xml-roundtrip-validator / clockwork commits atom feeds | https://github.com/{beevik/etree,mattermost/xml-roundtrip-validator,jonboulle/clockwork}/commits/{main,master}.atom | Primary |
| 17 | grafana/grafana go.mod; grafana/saml go.mod | https://github.com/grafana/grafana/blob/main/go.mod · https://github.com/grafana/saml/blob/main/go.mod | Primary |
| 18 | zitadel/zitadel go.mod (+ local clone `.refs/zitadel/go.mod`) | https://github.com/zitadel/zitadel/blob/main/go.mod | Primary |
| 19 | stackrox/stackrox go.mod | https://github.com/stackrox/stackrox/blob/master/go.mod | Primary |
| 20 | dexidp/dex go.mod | https://github.com/dexidp/dex/blob/master/go.mod | Primary |
| 21 | gravitational/teleport go.mod; gravitational/saml go.mod | https://github.com/gravitational/teleport/blob/main/go.mod | Primary |
| 22 | retailnext/saml go.mod | https://raw.githubusercontent.com/retailnext/saml/main/go.mod | Established |
| 23 | govulncheck documentation (usage, exit codes, limitations) | https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck | Primary |
| 24 | golang/vuln source — internal/scan/errors.go, internal/scan/source.go, internal/client/* | https://go.googlesource.com/vuln/+/refs/heads/master/… | Primary |
| 25 | golang/go issue #66863 (workspace behaviour); #65130 (v1.0.2 regression); #61211 (no silencing) | https://github.com/golang/go/issues/66863 | Primary |
| 26 | OSV-Scanner docs — project source scanning; supported artifacts and manifests | https://google.github.io/osv-scanner/usage/scan-source | Primary |
| 27 | dependabot-core PR #14909 + commit 4231fc8; issues #16518, #16519 | https://github.com/dependabot/dependabot-core/pull/14909 | Primary |
| 28 | Asmita `Makefile` | `Makefile` | Primary |
| 29 | Asmita CI workflow | `.github/workflows/ci.yml` | Primary |
| 30 | Asmita golangci config | `.golangci.yml` | Primary |
| 31 | Asmita `go.work`, `go.work.sum`, `modules/authn/go.mod` | `go.work`, `modules/authn/go.mod` | Primary |
| 32 | Asmita architecture design 007 §"patch-pinned" statement | `docs/designs/00-global/007-iam-platform-architecture.md` (line 77) | Primary |
| 33 | Companion research doc — library landscape (contains the fixed-version conflicts of §10) | `docs/research/2026-10-22-technical-saml-sp/library-landscape.md` | Primary |
| 34 | Local govulncheck reproductions (scratch module; `modules/authn`; synthetic workspace) | local execution, 2026-10-22 | Primary |
