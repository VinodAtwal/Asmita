# SAML 2.0 SP Protocol Mechanics — research axis

**Study:** SAML 2.0 Service Provider implementation for the Asmita IAM platform (Go)
**Axis:** SP protocol mechanics — SP-initiated and IdP-initiated flows, metadata exchange, assertion validation requirements, and the security controls a correct SP must implement
**Date:** 2026-10-22
**Scope:** global, standards-focused. Vendor material is used only to characterise interop quirks.

> This document is one axis of a larger study. It covers protocol mechanics only — library selection, Go implementation strategy, schema design, and tenant modelling are out of scope here.

---

## 0. Source register

| # | Source | URL | Tier | Confidence |
|---|--------|-----|------|------------|
| S1 | OASIS SAML V2.0 Core | https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf | Primary | High |
| S2 | OASIS SAML V2.0 Bindings | https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf | Primary | High |
| S3 | OASIS SAML V2.0 Profiles | https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf | Primary | High |
| S4 | OASIS SAML V2.0 Metadata | https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf | Primary | High |
| S5 | OASIS SAML V2.0 Errata 05 (approved errata) | https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html | Primary | High |
| S6 | OASIS SAML V2.0 Security Considerations | https://docs.oasis-open.org/security/saml/v2.0/saml-sec-consider-2.0-os.pdf | Primary | High |
| S7 | OWASP SAML Security Cheat Sheet | https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html | Primary | High |
| S8 | Krawczyk, *Secure SAML validation to prevent XML signature wrapping attacks* (OWASP) | https://arxiv.org/pdf/1401.7483 | Established | High |
| S9 | Somorovsky, Mayer, Schwenk, Kampmann, Jensen, *On Breaking SAML: Be Whoever You Want to Be* (USENIX Security 2012) | https://www.usenix.org/system/files/conference/usenixsecurity12/sec12-final91-8-23-12.pdf | Primary | High |
| S10 | NIST SP 800-63C-4, *Digital Identity Guidelines: Federation and Assertions* (July 2025) | https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63c-4.pdf | Primary | High |
| S11 | NIST SP 800-63B-4, *Digital Identity Guidelines: Authentication and Authenticator Management* (July 2025) | https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63b-4.pdf | Primary | High |
| S12 | CERT/CC VU#475445 (SAML XML canonicalization/DOM traversal auth bypass, 2018) | https://www.kb.cert.org/vuls/id/475445/ | Primary | High |
| S13 | Cisco Duo PSA-2017-003 (CVE-2017-11427 analysis) | https://duo.com/learn/psa/duo-psa-2017-003 | Primary | High |
| S14 | Okta Developer — Application Integration Wizard SAML field reference | https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm | Primary | High |
| S15 | Okta Support — Additional Requestable SSO URLs | https://support.okta.com/help/s/article/How-to-add-additional-Requestable-SSO-URLs | Primary | High |
| S16 | Microsoft Learn — Single sign-on SAML protocol (Entra) | https://learn.microsoft.com/en-us/entra/identity-platform/single-sign-on-saml-protocol | Primary | High |
| S17 | Microsoft Learn — Enforce signed SAML authentication requests | https://learn.microsoft.com/en-us/entra/identity/enterprise-apps/howto-enforce-signed-saml-authentication | Primary | High |
| S18 | Microsoft Learn — Federation metadata (Entra) | https://learn.microsoft.com/en-us/entra/identity-platform/federation-metadata | Primary | High |
| S19 | Microsoft Learn — SAML 2.0 protocol requirements for a SAML IdP | https://learn.microsoft.com/en-us/entra/identity/hybrid/connect/how-to-connect-fed-saml-idp | Primary | High |
| S20 | Keycloak Server Administration Guide (SAML clients, SAML URIs) | https://www.keycloak.org/docs/latest/server_admin/ | Primary | High |
| S21 | PingIdentity — SP services / IdP protocol endpoints / importing SP metadata | https://docs.pingidentity.com/pingfederate/13.1/developers_reference_guide/pf_sp_services.html | Primary | High |
| S22 | OneLogin php-saml README + `settings_example.php` | https://github.com/SAML-Toolkits/php-saml | Primary | High |
| S23 | OneLogin SAMLTool.com (validate response, IdP simulator) | https://www.samltool.com/validate_response.php | Established | High |
| S24 | Canonical `saml-test-idp` (built on crewjam/saml) | https://github.com/canonical/saml-test-idp | Established | High |
| S25 | SAMLSecurity blog — ADFS metadata URL | https://blog.samlsecurity.com/post/matadata-location/ | Established | High |
| S26 | Microsoft Entra docs (GitHub) — direct federation with ADFS | https://github.com/MicrosoftDocs/entra-docs/blob/main/docs/external-id/direct-federation-adfs.md | Primary | High |
| S27 | Stack Overflow — ADFS `WantAuthnRequestsSigned` / `SignedSamlRequestsRequired` | https://stackoverflow.com/questions/43808902/ | Established | Medium |
| S28 | Keycloak blog — ADFS as brokered IdP (`CERT_SUBJECT` key-name quirk) | https://www.keycloak.org/2017/03/how-to-setup-ms-ad-fs-30-as-brokered | Established | High |
| S29 | ComponentSpace — SAML metadata docs (ACS/NameIDFormat defaults) | https://docs.componentspace.com/saml-for-asp-net-core/metadata/ | Established | Medium |
| S30 | OWASP Authentication Cheat Sheet (SAML section — no SAML content confirmed) | https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html | Primary | Low |

---

## 1. SP metadata — content, ownership, and URL placement

A SAML Service Provider publishes a single XML document, an `<EntityDescriptor>` rooted at
`urn:oasis:names:tc:SAML:2.0:metadata`, describing itself as an SSO Service Provider. The metadata
specification defines `<EntityDescriptor>` as "metadata for a single SAML entity" carrying the
required `entityID` attribute plus optional `ID`, `validUntil` and `cacheDuration`; the concrete
roles it directly supports include "SSO Service Provider"
([SAML Metadata 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The SP's role is expressed by a child `<SPSSODescriptor>` element, whose type adds three things of
interest to an SP implementer: the boolean `AuthnRequestsSigned` attribute, the boolean
`WantAssertionsSigned` attribute, and one or more `<AssertionConsumerService>` elements. The
metadata spec is explicit that `<AssertionConsumerService>` is mandatory — "All service providers
support at least one such endpoint, by definition" — and that `WantAssertionsSigned` is "a
requirement for the `<saml:Assertion>` elements received by this service provider to be signed",
in addition to any profile/binding-derived requirement
([SAML Metadata 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

The full inventory of what an SP's metadata carries is therefore:

- `<EntityDescriptor entityID="…">` — the SP's stable, unique identifier. It is a URI; SAML Core
  §8.3.6 defines the `urn:oasis:names:tc:SAML:2.0:nameid-format:entity` identifier type as "a URI
  of not more than 1024 characters in length", and RECOMMENDS "that a system entity use a URL
  containing its own domain name to identify itself"
  ([SAML Core 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
  In practice the EntityID is what the IdP puts in `<Audience>` and what the SP compares against
  the incoming assertion's audience restriction, so it must be stable across renewals.
- `<SPSSODescriptor>` with `protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol"`,
  optionally `AuthnRequestsSigned="true"` and `WantAssertionsSigned="true"`.
- One or more `<AssertionConsumerService>` elements, each an `IndexedEndpointType` with `Binding`,
  `Location`, an optional `index` and an optional `isDefault`.
- Optional `<KeyDescriptor use="signing">` carrying `<ds:KeyInfo><ds:X509Data><ds:X509Certificate>`
  — the SP's public signing certificate (for verifying signed AuthnRequests) — and optional
  `<KeyDescriptor use="encryption">` carrying the SP's public encryption certificate and
  `<md:EncryptionMethod>` children
  ([SAML Metadata 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
  The `use` attribute is drawn from an enumeration of exactly `encryption` and `signing`.
- Optional `<SingleLogoutService>` endpoints (from the shared `SSODescriptorType`, `EndpointType`,
  not indexed), optional `<ArtifactResolutionService>` (indexed, `ResponseLocation` MUST be
  omitted), optional `<ManageNameIDService>`, and zero or more `<NameIDFormat>` elements
  enumerating the name-identifier formats the SP accepts
  ([SAML Metadata 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
- Optional `<AttributeConsumingService>` elements, each with a required `index`, a `ServiceName`,
  and one or more `<RequestedAttribute>` children carrying `Name`, optional `FriendlyName`,
  optional `NameFormat`, and optional `isRequired`
  ([SAML Metadata 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
  This is how the SP declares the attributes it wants, in a form the IdP can consume without
  out-of-band paperwork.
- Optional `<Organization>` and `<ContactPerson>` blocks, and optionally an embedded XML
  `<ds:Signature>` over the metadata document itself.

The asymmetry between "what the SP publishes" and "what the IdP consumes" is worth stating
plainly. The SP publishes a **complete description of its own endpoints and keys** so the IdP
knows where to POST assertions and which certificate to trust for signed requests; the IdP
consumes only the parts it needs — `EntityID` (as audience), the ACS `Location`/`Binding`/`index`,
the signing certificate (if it enforces signed AuthnRequests), and optionally the `NameIDFormat`
and `RequestedAttribute` preferences. In the reverse direction the SP consumes the IdP's
`<IDPSSODescriptor>`, which carries `<SingleSignOnService>` (where to send AuthnRequests),
`<SingleLogoutService>`, the IdP's `<KeyDescriptor use="signing">` (the IdP's verification
certificate), and optionally `WantAuthnRequestsSigned`
([SAML Profiles 2.0 §4.1.6](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary)).

On URL placement, the metadata spec defines two mechanisms. The **well-known location** mechanism
requires the entity to publish the document "at the location denoted by its unique identifier,
which MUST be in the form of a URL (rather than a URN)", strongly recommends https, permits an
HTTP 302 indirection, requires the content type `application/samlmetadata+xml`, and requires the
root element to be an `<EntityDescriptor>` whose `entityID` matches the location — an
`<EntitiesDescriptor>` MUST NOT be used for well-known publication
([SAML Metadata 2.0 §4.1.1](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The second mechanism is **DNS-based publication**, which the metadata spec defines in detail
(§4.2, including the `service` and `order`/`preference` flags)
([SAML Metadata 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
DNS-based publication is effectively unused in enterprise deployments; the practical pattern is the
well-known URL.

**Analysis (not sourced):** for Asmita the pragmatic choice is a single, stable, per-tenant SP
metadata endpoint — e.g. `https://<host>/saml/<tenant>/metadata` — whose `EntityID` equals that
URL, published with `application/samlmetadata+xml`. The alternative (a single global SP entity ID
shared across tenants) is what multi-tenant SaaS SPs do, but it forces every IdP partner to be
configured with per-tenant ACS URLs (Okta's "Requestable SSO URLs" feature exists precisely for
this) and complicates per-tenant key rotation. Given that Asmita is multi-tenant with per-tenant
IdP configuration (design `017`, tenant configuration model), a per-tenant EntityID is the
simpler and more defensible model; the trade-off is one IdP registration per tenant.

---

## 2. SP-initiated flow

The browser SSO profile is the target of this section: the profile identifier is
`urn:oasis:names:tc:SAML:2.0:profiles:SSO:browser`, and it uses the SAML V2.0 "bearer"
confirmation method `urn:oasis:names:tc:SAML:2.0:cm:bearer`
([SAML Profiles 2.0 §4.1.1](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Step 1 — user agent hits the SP.** The SP determines the IdP's SSO endpoint. The profile says
the SP "obtains the location of an endpoint at an identity provider for the authentication request
protocol that supports its preferred binding", and may use the SAML IdP discovery profile
([SAML Profiles 2.0 §4.1.3.1](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
In practice this is read from the cached IdP metadata's `<SingleSignOnService>`.

**Step 2 — SP builds the `<AuthnRequest>`.** The `<Issuer>` element MUST be present and MUST
contain the SP's unique identifier, with `Format` omitted or
`urn:oasis:names:tc:SAML:2.0:nameid-format:entity`
([SAML Profiles 2.0 §4.1.4.1](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
If the SP wants the IdP to mint a fresh identifier, it MUST include `<NameIDPolicy AllowCreate="true">`;
otherwise "only a principal for whom the identity provider has previously established an identifier
usable by the service provider can be authenticated successfully"
([SAML Profiles 2.0 §4.1.4.1](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E14 sharpens this: `AllowCreate` defaults to `false` if the attribute or the whole element
is omitted, and it is the *requester* that grants the IdP permission to create or associate an
identifier; E14 also states that requesters "SHOULD generally set it to 'true' to maximize
interoperability", and that it MUST NOT be used with the transient NameID format
([SAML Errata 05, E14](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Step 3 — SP transports the request to the IdP.** With the HTTP-Redirect binding the message is
carried in the query string of a `GET`. The binding spec's DEFLATE encoding procedure is
explicit: (1) remove any signature on the SAML protocol message itself, though a nested signed
assertion stays — but the spec adds that "the length of such a message after encoding essentially
precludes using this mechanism", so SAML protocol messages containing signed content SHOULD NOT
be encoded this way; (2) DEFLATE the remaining XML; (3) base64-encode and strip whitespace;
(4) URL-encode and place in a query parameter named `SAMLRequest` (or `SAMLResponse`); (5) place
any RelayState in a separate `RelayState` parameter; (6) if the original message was XML-signed,
attach a *new* signature over the encoded data via the `SigAlg` and `Signature` query parameters
([SAML Bindings 2.0 §3.4.4.1](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The signed-string construction is precisely ordered: `SAMLRequest=value&RelayState=value&SigAlg=value`
(or the `SAMLResponse` variant), with the caveat that "if there is no RelayState value, the entire
parameter should be omitted from the signature computation (and not included as an empty parameter
name)" ([SAML Bindings 2.0 §3.4.4.1](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Two further constraints matter for an implementer: URL-encoding is not canonical, so "the relying
party MUST therefore perform the verification step using the original URL-encoded values it received
on the query string" — re-encoding will break verification; and if the message is signed, "the
`Destination` XML attribute in the root SAML element of the protocol message MUST contain the URL
to which the sender has instructed the user agent to deliver the message", and the recipient MUST
verify it matches
([SAML Bindings 2.0 §3.4.4.1, §3.4.5.2](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The HTTP status when redirecting the browser MUST be 302 or 303, and the response SHOULD carry
`Cache-Control: no-cache, no-store` and `Pragma: no-cache`
([SAML Bindings 2.0 §3.4.5, §3.4.5.1](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

With the HTTP-POST binding the request is base64-encoded into a hidden form control named
`SAMLRequest` inside an XHTML form whose `action` is the IdP endpoint and whose `method` is `POST`,
with any RelayState in a separate hidden control
([SAML Bindings 2.0 §3.5.4](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**`RelayState`.** The binding spec caps `RelayState` at 80 bytes and says it SHOULD be integrity
protected by the creating entity independent of other protections; signing is "not realistic given
the space limitation", so a checksum or pseudo-random value is suggested
([SAML Bindings 2.0 §3.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E1 amended the Redirect-binding text to say the value should be integrity protected "either
via a digital signature (see Section 3.4.4.1) or by some independent means"
([SAML Errata 05, E1](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E90 adds the sanitisation requirement that OWASP repeats: implementations "MUST carefully
sanitize the URL schemes they permit (for example, disallowing anything but 'http' or 'https')",
and adds to Profiles §4.1.5 that unsolicited responses can lead to CSRF vulnerabilities and that
"Service providers SHOULD have a means of disabling the acceptance of unsolicited responses"
([SAML Errata 05, E90](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**`InResponseTo` — what it is and how it is tracked.** `InResponseTo` is the correlation
mechanism between an SP-initiated request and the IdP's response. SAML Core defines it on
`<Response>` as "a reference to the identifier of the request to which the response corresponds,
if any", and states that if the response is not generated in response to a request "then this
attribute MUST NOT be present. Otherwise, it MUST be present and its value MUST match the value of
the corresponding request's `ID` attribute"
([SAML Core 2.0 §3.2.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The `<AuthnRequest>`'s `ID` is `xs:ID` and MUST follow the identifier-uniqueness rules of Core
§1.3.4; the values of a request's `ID` and the response's `InResponseTo` MUST match
([SAML Core 2.0 §3.2.1](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The same correlation is repeated at the assertion level: the bearer `<SubjectConfirmationData>`
carries its own `InResponseTo`, defined as "the ID of a SAML protocol message in response to which
an attesting entity can present the assertion"
([SAML Core 2.0 §2.4.1.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary),
and Profiles §4.1.4.2 says that when the message is in response to an `<AuthnRequest>` "the
`InResponseTo` attribute MUST match the request's `ID`"
([SAML Profiles 2.0 §4.1.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
OWASP frames this as the primary defence against assertion injection: "the request `ID` attribute
must be returned in the response (`InResponseTo="<requestId>"`). `InResponseTo` helps guarantee
authenticity of the response from the trusted IdP. This was one of the missing attributes that left
Google's SSO vulnerable"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary);
the underlying incident is CERT/CC VU#612636, the Google Apps SSO MITM
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).

Tracking `InResponseTo` therefore requires the SP to persist, per outbound AuthnRequest, the
generated request ID, the tenant/IdP binding, the creation time, the intended post-login
destination, and a state flag; on ACS receipt the SP looks up the incoming `InResponseTo` and
requires it to exist, be unexpired, be unused, and belong to the current browser session.
OneLogin's toolkit does exactly this, storing `$auth->getLastRequestID()` in the PHP session and
passing it to `processResponse($requestID)`
([OneLogin php-saml](https://github.com/SAML-Toolkits/php-saml), accessed 2026-10-22, confidence: High, tier: Primary).

**Step 4 — the IdP authenticates and responds.** The IdP POSTs a `<Response>` to the SP's
Assertion Consumer Service. Per Profiles §4.1.3.5, the HTTP Redirect binding MUST NOT be used to
deliver the response "as the response will typically exceed the URL length permitted by most user
agents"; HTTP-POST or HTTP-Artifact must be used
([SAML Profiles 2.0 §4.1.3.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Step 5 — the SP consumes the response.** The normative processing rules are listed in §6 below.

---

## 3. IdP-initiated flow

An IdP may initiate the browser SSO profile directly. The profile text says plainly: "Note that an
identity provider can initiate this profile at step 5 and issue a message to a service provider
without the preceding steps"
([SAML Profiles 2.0 §4.1.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Profiles §4.1.5 defines the shape: "An unsolicited `<Response>` MUST NOT contain an `InResponseTo`
attribute, nor should any bearer `<SubjectConfirmationData>` elements contain one. If metadata as
specified in [SAMLMeta] is used, the `<Response>` or artifact SHOULD be delivered to the
`<md:AssertionConsumerService>` endpoint of the service provider designated as the default"
([SAML Profiles 2.0 §4.1.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The same section notes that the IdP MAY include a binding-specific `RelayState` "that indicates,
based on mutual agreement with the service provider, how to handle subsequent interactions with the
user agent", and that "the service provider SHOULD be prepared to handle unsolicited responses by
designating a default location to send the user agent subsequent to processing a response
successfully"
([SAML Profiles 2.0 §4.1.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**How the SP distinguishes the two flows.** The distinguishing signal is the presence of
`InResponseTo` on the `<Response>` and on the bearer `<SubjectConfirmationData>`. Profiles
§4.1.4.3 requires the SP to verify that `InResponseTo` "equals the ID of its original
`<AuthnRequest>` message, unless the response is unsolicited (see Section 4.1.5), in which case the
attribute MUST NOT be present"
([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
So the discriminator is not a separate flag but the *absence* of `InResponseTo` — and consequently
the *absence* of a corresponding SP-side request record. A response carrying an `InResponseTo` that
the SP cannot resolve to a live, matching request record is not "IdP-initiated"; it is invalid and
must be rejected. Conversely, a response with no `InResponseTo` is unsolicited and is only
acceptable if the SP has enabled unsolicited responses. Note that the IdP "MAY" include a
`RelayState` in the unsolicited case, so `RelayState` is not a reliable discriminator, and in an
IdP-initiated flow the SP typically has no `RelayState` to correlate and must fall back to a
configured default landing page.

**Security implications.** The core problem is that the SP cannot verify that the login was
intentionally initiated by the user. OWASP is explicit: "Unsolicited Response is inherently less
secure by design due to the lack of login CSRF protection. This limitation arises because the
Service Provider (SP) has no opportunity to create a pre-login session or verify that the
authentication request was intentionally initiated by the user"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).
The concrete attack is a login-CSRF / session-fixation variant: an attacker who obtains a valid
assertion for themselves (or a captured assertion for the victim) can cause the victim's browser
to POST it to the SP's ACS, so the victim's session is bound to the attacker's identity — or the
attacker captures the victim's assertion and replays it to the SP directly, obtaining a session as
the victim. The spec-level acknowledgement is errata E90's text: "the use of unsolicited responses
can lead to Cross-Site Request Forgery (CSRF) vulnerabilities due to the inability to ensure that a
request from the client originated the SAML profile transaction. Service providers SHOULD have a
means of disabling the acceptance of unsolicited responses if circumstances warrant"
([SAML Errata 05, E90](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

On the NIST side, the current SP 800-63C-4 is even stronger than the old SP 800-63B-3 guidance and
treats IdP-initiated flows as something to prohibit at higher assurance levels. At FAL1 "The
federation transaction SHOULD be initiated by the RP"; at FAL2 "The federation transaction SHALL be
initiated by the RP"
([NIST SP 800-63C-4 §2.2–2.3](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63c-4.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The mitigation catalogue in §3.11.1 is explicit and lists the prohibition among its recommended
controls: "Prohibiting IdP-initiated federation processes to prevent the RP from accepting
unsolicited assertions and assertion references from the IdP, though this prohibition does not
include processes in which an external party (e.g., the IdP or a federation authority) signals the
RP to start a federation process with the IdP, allowing the RP to begin the federation transaction
and securely await a response"
([NIST SP 800-63C-4 §3.11.1](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63c-4.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
That clause is important for Asmita's design: the NIST-blessed alternative to IdP-initiated SSO is
a **brokered/redirect-style flow where the SP still initiates**, not a ban on the IdP's "launch
pad" UX.

**Consequence for the replay cache.** Because an unsolicited response has no `InResponseTo`, the
SP can only enforce replay protection at the assertion level — by remembering the assertion IDs
it has consumed. Profiles §4.1.4.5 states this normatively for POST: "The service provider MUST
ensure that bearer assertions are not replayed, by maintaining the set of used ID values for the
length of time for which the assertion would be considered valid based on the `NotOnOrAfter`
attribute in the `<SubjectConfirmationData>`"
([SAML Profiles 2.0 §4.1.4.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Analysis (not sourced):** for Asmita the defensible posture is *SP-initiated only by default*,
with per-tenant opt-in for unsolicited responses for the customers who demand a "launchpad" (the
Microsoft 365 / Google Workspace IdP-initiated pattern). When enabled, the following must be true
simultaneously: the ACS is tenant-scoped so a response cannot cross tenants; the assertion-ID
replay cache is enforced across all unsolicited responses; `RelayState` is ignored or
allowlist-validated; and a per-tenant rate limit plus alert on unsolicited acceptance is emitted,
because unsolicited acceptance is exactly the signal of a login-CSRF campaign.

---

## 4. Assertion validation — the complete checklist

The normative baseline is Profiles §4.1.4.3, which lists what the SP MUST do "regardless of the
SAML binding used", plus the binding-specific §4.1.4.5, plus SAML Core's `<Conditions>` and
`<SubjectConfirmationData>` semantics, plus OWASP's hardening layer for XML signature handling
([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary);
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).

### 4.1 The normative MUST list

1. **Verify any signatures present on the assertion(s) or the response.** Under the POST binding,
   the enclosed assertion(s) MUST be signed
   ([SAML Profiles 2.0 §4.1.4.3, §4.1.4.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
   Errata E26 restates §4.1.4.5 as: "each assertion MUST be protected by a digital signature. This
   can be accomplished by signing each individual `<Assertion>` element or by signing the
   `<Response>` element"
   ([SAML Errata 05, E26](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
   OWASP's SP checklist additionally says "Ensure each Assertion or the entire Response element is
   signed"
   ([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).
2. **Verify the `Recipient` attribute in the bearer `<SubjectConfirmationData>` matches the ACS
   URL to which the `<Response>` or artifact was delivered**
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
   `<Recipient>` is defined as "a URI specifying the entity or location to which an attesting
   entity can present the assertion" — the spec's own justification is "in order to prevent an
   intermediary from redirecting it someplace else"
   ([SAML Core 2.0 §2.4.1.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
3. **Verify the `NotOnOrAfter` attribute in the bearer `<SubjectConfirmationData>` has not passed,
   subject to allowable clock skew**
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
   Errata E52 sharpens the wording from "limits the window during which the assertion can be
   delivered" to "confirmed by the relying party"
   ([SAML Errata 05, E52](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
4. **Verify the `InResponseTo` attribute in the bearer `<SubjectConfirmationData>` equals the ID
   of its original `<AuthnRequest>`** — unless the response is unsolicited, in which case the
   attribute MUST NOT be present
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
5. **Verify that any assertions relied upon are valid in other respects**
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
6. **Any assertion which is not valid, or whose subject confirmation requirements cannot be met
   SHOULD be discarded and SHOULD NOT be used to establish a security context**
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
7. **If the `<AuthnStatement>` used to establish a security context contains a
   `SessionNotOnOrAfter` attribute, the security context SHOULD be discarded once this time is
   reached**, unless the SP re-establishes the principal's identity by repeating the profile. Errata
   E26 adds: "if multiple `<AuthnStatement>` elements are present, the `SessionNotOnOrAfter` value
   closest to the present time SHOULD be honored"
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary);
   ([SAML Errata 05, E26](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
8. **If a bearer `<SubjectConfirmationData>` includes an `Address` attribute, the SP MAY check the
   user agent's client address against it** — note MAY, not MUST
   ([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

### 4.2 The `<Conditions>` element and clock skew

`<Conditions>` may carry `NotBefore` and `NotOnOrAfter`. Core §2.5.1.2 defines the semantics: if
either is omitted the interval is unbounded on that side; "If both attributes are present, the value
for `NotBefore` MUST be less than (earlier than) the value for `NotOnOrAfter`"; and the element "does
not guarantee that the statements in the assertion will be correct or accurate throughout the
validity period"
([SAML Core 2.0 §2.5.1.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The spec is explicit that a *missing* `NotOnOrAfter` is not automatically fatal — the interval is
simply unbounded — which means an SP that treats "no expiry" as valid has an unbounded replay
window unless it applies its own policy. Errata E92 supplies the official clock-skew guidance:
"SAML system entities SHOULD allow for reasonable clock skew between systems when interpreting time
instants and enforcing security policies based on them. Tolerances of 3-5 minutes are reasonable
defaults, but allowing for configurability is a suggested practice in implementations"
([SAML Errata 05, E92](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
E92 also adds clock-skew cautions to the `IssueInstant`, `AuthnInstant` and `SessionNotOnOrAfter`
readings.

**Analysis (not sourced):** Asmita should adopt E92's 3–5 minute default as a *configurable*
per-tenant value rather than a compile-time constant, apply the skew **only** to the NotBefore
side (i.e. treat `NotBefore` as satisfied when `now + skew >= NotBefore`, and treat
`NotOnOrAfter` as expired only when `now - skew >= NotOnOrAfter`), and additionally impose its own
**maximum assertion lifetime** so an IdP that sends a 24-hour validity window cannot widen the
replay window beyond the configured bound. This aligns with NIST's requirement that the RP
"enforce replay protection mechanisms in the assertion to ensure that the same assertion is not
accepted by a given RP multiple times" at FAL1 and above
([NIST SP 800-63C-4 §2.2](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63c-4.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

### 4.3 `<AudienceRestriction>`

Core §2.5.1.4 defines `<AudienceRestriction>` as specifying "that the assertion is addressed to one
or more specific audiences identified by `<Audience>` elements", and the condition "evaluates to Valid
if and only if the SAML relying party is a member of one or more of the audiences specified". The
`<Audience>` value is "a URI reference that identifies an intended audience" and "MAY also contain
the unique identifier URI from a SAML name identifier"
([SAML Core 2.0 §2.5.1.4](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Profiles §4.1.4.2 requires the bearer assertion to "MUST contain an `<AudienceRestriction>`
including the service provider's unique identifier as an `<Audience>`"
([SAML Profiles 2.0 §4.1.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E46 corrected a wording slip in the OR/AND explanation: within a given
`<AudienceRestriction>` the `<Audience>` elements form a disjunction ("OR"), while multiple
`<AudienceRestriction>` elements form a conjunction ("AND")
([SAML Errata 05, E46](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

NIST reinforces audience restriction as a hard control: "Assertions SHALL use audience restriction
techniques to allow an RP to recognize whether it is the intended target of an issued assertion.
All RPs SHALL check that the audience of an assertion contains an identifier for their RP to
prevent the assertion injection and replay of an assertion generated for one RP at another RP. …
Restriction to a single audience is required at FAL2 and above"
([NIST SP 800-63C-4 §3.13.4](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63c-4.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

### 4.4 `<Issuer>` match

Each assertion's `<Issuer>` MUST contain the unique identifier of the issuing identity provider,
with `Format` omitted or `urn:oasis:names:tc:SAML:2.0:nameid-format:entity`; the `<Response>`'s
`<Issuer>` MAY be omitted but if present MUST carry the same identifier
([SAML Profiles 2.0 §4.1.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E17 makes the two levels correlate: the Response issuer identifies the "responding" IdP, and
errata E26 adds "this profile assumes a single responding identity provider, and all assertions in
a response MUST be issued by the same entity"
([SAML Errata 05, E17, E26](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
OWASP's SP checklist puts it as "Validate if signed by an authorized IdP"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).

### 4.5 `Destination` match

The `<Response>`'s `Destination` attribute is "a URI reference indicating the address to which
this response has been sent. This is useful to prevent malicious forwarding of responses to
unintended recipients … If it is present, the actual recipient MUST check that the URI reference
identifies the location at which the message was received. If it does not, the response MUST be
discarded"
([SAML Core 2.0 §3.2.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
OWASP tightens this into an unconditional rule rather than Core's conditional one: "Validate the
`Destination` attribute on `<samlp:Response>` exactly matches the SP's expected Assertion Consumer
Service (ACS) URL (SAML Core 2.0 §3.2.2.1). **Reject responses that are missing `Destination` or
where it does not match** — this prevents cross-SP assertion replay"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Conflict flagged:** Core makes `Destination` optional and the check conditional on presence
("If it is present"), while OWASP instructs the SP to *reject responses that are missing
`Destination`*. These are reconcilable only by policy choice, not by specification. For a
multi-tenant SP where ACS URLs are per-tenant, a missing `Destination` means the SP cannot detect
a cross-tenant replay, so the strict (OWASP) reading is safer. **Recommendation:** make
`Destination` mandatory in Asmita's profile, but be aware that some IdPs omit it — this must be
verified per-partner, and the strictness should be a per-tenant toggle rather than a global
constant.

### 4.6 `<SubjectConfirmationData>` — `InResponseTo`, `Recipient`, `NotOnOrAfter`

The bearer `<SubjectConfirmationData>` is where the per-assertion delivery constraints live. Core
§2.4.1.2 defines the optional attributes: `NotBefore`, `NotOnOrAfter`, `Recipient`, `InResponseTo`,
`Address`, plus arbitrary namespace-qualified attributes
([SAML Core 2.0 §2.4.1.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Profiles §4.1.4.2 sets the mandatory shape for the bearer method: the `<SubjectConfirmationData>`
"MUST contain a `Recipient` attribute containing the service provider's assertion consumer service
URL and a `NotOnOrAfter` attribute … It MAY contain an `Address` attribute limiting the client
address … It MUST NOT contain a `NotBefore` attribute"
([SAML Profiles 2.0 §4.1.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Note the asymmetry — `NotBefore` is forbidden in `<SubjectConfirmationData>` but present on
`<Conditions>`. An SP that conflates the two will mis-validate one of them.

### 4.7 Replay detection

Two levels are specified. The **request level** is `InResponseTo`: the SP looks up the request ID,
confirms it exists, was issued by this SP to this IdP, is within its own TTL, has not been
consumed, and is bound to the current browser session
([SAML Profiles 2.0 §4.1.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The **assertion level** is the used-assertion-ID set, which Profiles §4.1.4.5 makes mandatory for
POST delivery: "maintaining the set of used ID values for the length of time for which the assertion
would be considered valid based on the `NotOnOrAfter` attribute"
([SAML Profiles 2.0 §4.1.4.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
OWASP adds the `<OneTimeUse>` condition as a hardening measure — "Prefer `OneTimeUse` on the SAML
Response" — and Core defines `<OneTimeUse>` as meaning the assertion "SHOULD be used immediately by
the relying party and MUST NOT be retained for future use"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary);
([SAML Core 2.0 §2.5.1.5](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The relevant SAML Security threats are §6.4.1 "Stolen Assertion", §6.4.4 "Browser State Exposure"
and §6.4.5 "Replay"
([SAML Security Considerations 2.0](https://docs.oasis-open.org/security/saml/v2.0/saml-sec-consider-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Analysis (not sourced):** the assertion-ID replay cache must be durable and shared across SP
replicas (it is a stateful anti-replay store, not a per-process set). In Asmita's architecture this
maps onto a dedicated table in the authn schema with a uniqueness constraint on the assertion ID and
a TTL equal to the assertion's `NotOnOrAfter` plus skew — the same shape as the existing
"one live per refresh-token family" invariant in design `023b`. Because the assertion ID is
IdP-chosen and therefore attacker-visible, the uniqueness constraint is the security property, not
the query.

### 4.8 IdP certificate pinning / metadata trust

The SP must validate the signature using a key it obtained **out of band** from the IdP — not
from the document it is validating. OWASP: "Obtain the key directly from the identity provider,
store it in a local file and ignore any `KeyInfo` elements in the document", and separately "If you
expect more than one signing key, use `X509KeySelector` … Obtain these keys directly from the
identity providers, store them in local JKS and ignore any `KeyInfo` elements in the document"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).
The rationale is stated in the underlying OWASP paper: "The signed document will frequently contain
public keys. But as the whole purpose of signature validation is to validate a document coming
from an untrusted source, any keys embedded in the document must not be trusted"
([Krawczyk, *Secure SAML validation to prevent XML signature wrapping attacks*](https://arxiv.org/pdf/1401.7483), accessed 2026-10-22, confidence: High, tier: Established)).

On metadata as the pinning channel, OWASP's position is that metadata URLs are the ideal
mechanism: "Many IdPs publish a metadata URL that contains basic configuration information
including the SAML signing certificate. Many SPs can consume the data from the IdP, updating the
Signing certificate information in near real-time. Using these options is ideal. This model matches
exactly the intent of the Certificate and Public Key Pinning … The metadata URL should be protected
using TLS where the server certificate comes from a WebPKI CA that is widely trusted. The ideal
state of the IdP to SP relationship is that of using the metadata URLs, regardless of what type of
certificate is used. If metadata URLs are not used, great care must be taken to assure that an
attacker does not convince an SP to trust the wrong certificate. Avoid emailing certificates"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary)).
OWASP also warns that many SAML products do not support revocation checking, so "simply revoking
the certificate, without coordinated replacement, means an outage" — which is why the SP should
support *multiple* simultaneously-valid signing certificates per IdP.

KeyDescriptor multiplicity is explicitly supported: metadata spec errata E68 is titled "Use of
Multiple `<KeyDescriptor>` Elements" and E69 "Semantics of `<ds:KeyInfo>` in `<KeyDescriptor>`"
([SAML Errata 05](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
PingFederate's behaviour is a concrete illustration of the multi-certificate pattern: "If the
metadata contains multiple entries, select the desired partner from the Select Entity ID list",
and it automatically reconciles changed signing certificates and removes certificates the partner no
longer publishes, with a default reload frequency of daily
([PingIdentity — Importing SP metadata](https://docs.pingidentity.com/pingfederate/13.0/administrators_reference_guide/pf_importing_sp_metadata.html), accessed 2026-10-22, confidence: High, tier: Primary).
Keycloak does the same from the SP side, with a default SAML metadata cache TTL of 24 hours
governed by the `cacheDuration`/`validUntil` attributes in the descriptor
([Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/), accessed 2026-10-22, confidence: High, tier: Primary).

**Analysis (not sourced):** Asmita's tenant configuration model (`017`) already has a config
history table and an `Effective` resolver with a fail-closed posture. The SAML SP should reuse that
pattern: IdP metadata (including the trusted signing certificate set) is tenant configuration; the
SP resolves the effective IdP config, caches it with TTL, and fails closed when the IdP is
unconfigured or the metadata fetch fails. Certificate rotation is then a config write, not a code
change — and the multi-certificate `KeyDescriptor` set is what makes rotation non-breaking.

### 4.9 Rejecting assertions with no valid signature

The profile rule is "Verify any signatures present on the assertion(s) or the response" — which
read literally permits an unsigned response. But the POST-specific rule §4.1.4.5 (as amended by
E26) requires the assertion to be protected by a digital signature when the POST binding is used,
and the metadata-level `WantAssertionsSigned="true"` on the SP's own descriptor tells the IdP to
sign. Errata E7 makes the IdP's obligation explicit when the SP declares the requirement: "an
identity provider that receives an unsigned `<samlp:AuthnRequest>` message from a service provider
whose metadata contains this attribute with a value of true MUST return a SAML error response and
MUST NOT fulfill the request" — and, on the SP side, E7 states that "an enclosing signature at the
SAML binding or protocol layer does not suffice to meet this requirement, for example signing a
`<samlp:Response>` containing the assertion(s) or a TLS connection"
([SAML Errata 05, E7](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Conflict flagged:** E7's "an enclosing signature at the SAML binding or protocol layer does not
suffice" directly contradicts E26's "This can be accomplished by signing each individual
`<Assertion>` element or by signing the `<Response>` element". The reconciliation is that E7
governs the *metadata attribute* `WantAssertionsSigned` (a strict declaration of "assertions must
each be signed") while E26 governs the *profile requirement* under POST (a signature covering the
assertion, whether directly or via the enclosing Response). Microsoft Entra's own B2C documentation
reproduces the E26-style semantics: "When your application expects the SAML assertion section to be
signed, make sure the SAML service provider set the `WantAssertionsSigned` to `true`. If it's set
to `false` or doesn't exist, the assertion section won't be signed"
([Microsoft Learn — Configure SAML service provider options](https://learn.microsoft.com/en-us/azure/active-directory-b2c/saml-service-provider-options), accessed 2026-10-22, confidence: High, tier: Primary).
**Recommendation:** Asmita should accept a signature on the Response that covers the assertion
(per E26), *and* set `WantAssertionsSigned="true"` in its published metadata (per E7's literal
wording) — and, when validating, require that the signed content actually includes the assertion
being consumed (see §4.10). Advertising `WantAssertionsSigned="true"` while validating
E26-style is the industry norm (Okta, Entra, Keycloak all do one or the other); the strict-E7
reading is the safer default and should be the per-tenant posture.

### 4.10 XML Signature Wrapping (XSW) and the parsing rules that defeat it

**What XSW is.** The canonical description comes from Somorovsky et al.: the original assertion is
moved to a wrapper node and a new, malicious assertion is added (for example one saying "no longer
Alice but Eve is authorised to use the secret service"). "Because the original assertion's body was
not modified, the document will still pass digital signature validation. What happens next depends
fully on assumptions made by the programmers"
([Somorovsky et al., *On Breaking SAML: Be Whoever You Want to Be*, USENIX Security 2012](https://www.usenix.org/system/files/conference/usenixsecurity12/sec12-final91-8-23-12.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The exploitability mechanism is that the *validating* code and the *consuming* code select different
elements. Krawczyk's OWASP paper names the specific anti-patterns: code that uses
`getElementsByTagName` and takes `nodes.item(0)` ("exactly what makes the SAML wrapping attacks
possible"), and code that takes the *first* `<Signature>` element in the document while the
attacker has placed a second, attacker-signed one earlier
([Krawczyk, *Secure SAML validation to prevent XML signature wrapping attacks*](https://arxiv.org/pdf/1401.7483), accessed 2026-10-22, confidence: High, tier: Established)).

**The defence set** (OWASP and the OWASP paper agree):

- Always perform schema validation on the XML document before any security-relevant use, using
  **local, trusted copies** of the schemas; never allow automatic download of schemas from
  third-party locations; harden schemas to remove wildcard/relaxed processing
  ([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary);
  ([Krawczyk](https://arxiv.org/pdf/1401.7483), accessed 2026-10-22, confidence: High, tier: Established).
- Never use `getElementsByTagName` to select security-relevant elements; always use **absolute
  XPath** expressions to select elements unless a hardened schema is used for validation
  ([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).
- Use an explicit trust key source (`StaticKeySelector` for one key, `X509KeySelector` for several),
  obtained out of band, and **ignore `KeyInfo` elements in the document**
  ([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).
- The paper's own extra hardening: "Always use absolute XPath expressions to select elements,
  unless a hardened schema is used for validation", plus XPath hardening that replaces
  namespace-based references with element-and-namespace-pinned references (e.g.
  `/*[local-name()="Envelope" and namespace-uri()="…"][1]/*[local-name()="Body" and namespace-uri()="…"][1]`)
  ([Krawczyk](https://arxiv.org/pdf/1401.7483), accessed 2026-10-22, confidence: High, tier: Established).
- Errata E91 adds a spec-level rule: "The `<ds:Object>` element is not defined for use with SAML
  signatures, and SHOULD NOT be present. Since it can be used in service of an attacker by carrying
  unsigned data, verifiers SHOULD reject signatures that contain a `<ds:Object>` element"
  ([SAML Errata 05, E91](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**The signature-reference rule.** OWASP's modern checklist phrasing is the most operationally
useful: "Verify that the XML signature's `<ds:Reference URI>` resolves to the signed Assertion or
Response, and that the exact assertion used for authentication is protected by that validated
signature. SAML Core sections 5.3 and 5.4 define signature inheritance and references; approved
errata E93 permits Response signatures in the browser SSO profile. Reject assertions outside the
validated signed content and follow the signature-wrapping defenses"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Conflict flagged — the OWASP "E93" citation is wrong.** OWASP attributes the "Response
signatures are permitted" rule to "approved errata E93". In the actual errata document,
**E93 is "Mitigation for XML Encryption CBC deficiencies"**, and the rule that permits signing the
`<Response>` instead of each `<Assertion>` is **E26** ("Ambiguities Around Multiple Assertions and
Statements in the SSO Profile")
([SAML Errata 05](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
The *substance* of OWASP's rule is correct and verifiable in E26; only the erratum number is
misattributed. Any Asmita design doc that cites "E93" for signature inheritance should cite **E26**
and note E93 separately for the XML-Encryption CBC guidance (which is relevant to the
`EncryptedAssertion` path, not the signature path).

**Algorithm floor.** OWASP adds an explicit algorithm requirement not present in the SAML specs:
"Explicitly verify the signature algorithm is at least RSA-SHA-256 (or stronger). Reject SHA-1-based
algorithms (`http://www.w3.org/2000/09/xmldsig#rsa-sha1`, `...#hmac-sha1`) and
`<ds:DigestMethod Algorithm="...sha1">`. NIST SP 800-131A Rev. 2 disallows SHA-1 in digital
signatures"
([OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html), accessed 2026-10-22, confidence: High, tier: Primary).
Note the tension with legacy IdPs: the SAML Redirect binding spec's mandated algorithms are
`dsa-sha1` and `rsa-sha1`
([SAML Bindings 2.0 §3.4.4.1](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary),
and Microsoft's federation guidance says "The RSA-sha1 algorithm must be used as the DigestMethod.
Other digital signature algorithms aren't accepted" while also noting SHA-1 is deprecated
([Microsoft Learn — SAML 2.0 protocol requirements for a SAML IdP](https://learn.microsoft.com/en-us/entra/identity/hybrid/connect/how-to-connect-fed-saml-idp), accessed 2026-10-22, confidence: High, tier: Primary).
**Recommendation:** the algorithm allowlist must be per-tenant and configurable, with a
SHA-256-only default and a documented, audited escape hatch for legacy partners. A hard global
SHA-1 rejection will simply break ADFS-era partnerships.

**CVE-class evidence (2+ sources).** XSW and adjacent XML-signature-verification defects have a
substantial CVE history, which is why the defences above must be treated as non-negotiable:

- CERT/CC VU#475445 (2018-02-27) — "Multiple SAML libraries may incorrectly utilize the results of
  XML DOM traversal and canonicalization APIs in such a way that an attacker may be able to
  manipulate the SAML data without invalidating the cryptographic signature, allowing the attack to
  potentially bypass authentication to SAML service providers", CWE-287. Assigned CVEs include
  CVE-2017-11427 (OneLogin python-saml), CVE-2017-11428 (ruby-saml), CVE-2017-11429
  (saml2-js), CVE-2017-11430 (omniauth-saml), CVE-2018-0489 (Shibboleth openSAML C++) and
  CVE-2018-5387 (Wizkunde SAMLBase)
  ([CERT/CC VU#475445](https://www.kb.cert.org/vuls/id/475445/), accessed 2026-10-22, confidence: High, tier: Primary).
- Cisco Duo's PSA-2017-003 independently analyses the same defect class: "Comment nodes should have
  no effect — and indeed, due to the canonicalization of XML prior to signature verification,
  inserting an XML comment into a SAML message does not invalidate its signature. However, the
  'python-saml' code makes incorrect use of a DOM-traversal API, such that it fails to extract the
  full inner text of an XML element containing a comment"
  ([Duo PSA-2017-003](https://duo.com/learn/psa/duo-psa-2017-003), accessed 2026-10-22, confidence: High, tier: Primary).
- Okta's write-up of the same disclosure explains the canonicalization half of the bug: "most
  canonicalization algorithms also don't care about comments … the following two XML documents
  (while vastly different in parseability) will have identical cryptographic signatures", and
  recommends the two library-level mitigations: purge XML comments on parse, and "immediately bail
  out if you detect more than one child node exists for SAML nodes"
  ([Okta Developer Blog — A Breakdown of the New SAML Authentication Bypass Vulnerability](https://developer.okta.com/blog/2018/02/27/a-breakdown-of-the-new-saml-authentication-bypass-vulnerability), accessed 2026-10-22, confidence: High, tier: Established).
- Separately, CVE-2018-0489 is described as "Shibboleth XMLTooling-C before 1.6.4 … mishandles
  digital signatures of user data, which allows remote attackers to obtain sensitive information or
  conduct impersonation attacks via crafted XML data"
  ([CVE feed record for CVE-2018-0489](https://cvefeed.io/vuln/detail/CVE-2018-0489), accessed 2026-10-22, confidence: Medium, tier: Established).
- Older, structurally identical signature-validation-bypass CVEs exist in enterprise products —
  e.g. CVE-2012-3314 (IBM Tivoli Federated Identity Manager), whose three root causes are
  described as "SAML message components are supposed to be digitally signed … if an attacker sent a
  specially crafted SAML message with certain elements unsigned, TFIM would accept the message
  without checking the signature"; "a malicious XML message with digital signature elements can be
  crafted which causes TFIM to use the wrong node/element for validation"; and "the validation
  process is not correctly establishing the trust relationship by validating the certificate chain"
  ([IBM Security Bulletin CVE-2012-3314](https://www.ibm.com/support/pages/security-bulletin-tivoli-federated-identity-manager-multiple-protocol-xml-signature-validation-bypass-cve-2012-3314), accessed 2026-10-22, confidence: High, tier: Primary);
  and CVE-2013-2279 (CA SiteMinder Federation, CWE-20), "does not properly verify XML signatures
  for SAML statements, which allows remote attackers to spoof other users and gain privileges"
  ([CVE feed record for CVE-2013-2279](https://cvefeed.io/vuln/detail/CVE-2013-2279), accessed 2026-10-22, confidence: Medium, tier: Established).

**Analysis (not sourced) — implications for a Go implementation.** Go's `encoding/xml` is a
non-validating parser with no schema validation and no canonicalisation support, and it does not
preserve the "duplicate ID" or "single child" invariants that the XSW defences rely on. So a Go SP
must supply, from libraries: (a) a schema-validating XML parser (e.g. `libxml2`-backed) or a
hardened hand-rolled structural check; (b) an XML-DSig implementation with *reference-resolution*
semantics that binds the validated `<ds:Reference URI>` to the exact assertion node consumed;
(c) canonicalisation (exclusive C14N at minimum, and the parser must reject comments or the
consumer must ignore them). The "consume the validated object, do not re-parse" discipline is the
single most important implementation rule: consume the assertion node that the signature
validation was performed over, never a re-selected "first assertion in the document".

---

## 5. NameID formats

SAML Core §8.3 defines the format identifiers usable in the `Format` attribute of `<NameID>`,
`<NameIDPolicy>` and `<Issuer>`
([SAML Core 2.0 §8.3](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Unspecified** — `urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified`. Core's definition is
one sentence: "The interpretation of the content of the element is left to individual
implementations"
([SAML Core 2.0 §8.3.1](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
It is also the *default* when no `Format` is given: "Unless otherwise specified by an element based
on this type, if no `Format` value is provided, then the value
`urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified` … is in effect"
([SAML Core 2.0 §2.2.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E60 is titled "Incorrect URI for Unspecified NameID Format" — a correction to the URI, not
to the semantics
([SAML Errata 05, E60](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
ComponentSpace states the same default and its consequence: "The default is
`urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified`. This means that the interpretation of the
format of name identifiers is left to the application"
([ComponentSpace — SAML Metadata](https://docs.componentspace.com/saml-for-asp-net-core/metadata/), accessed 2026-10-22, confidence: Medium, tier: Established).

**Persistent** — `urn:oasis:names:tc:SAML:2.0:nameid-format:persistent`. Core: "the content of the
element is a persistent opaque identifier for a principal that is specific to an identity provider
and a service provider or affiliation of service providers. Persistent name identifiers generated by
identity providers MUST be constructed using pseudo-random values that have no discernible
correspondence with the subject's actual identifier (for example, username). The intent is to create
a non-public, pair-wise pseudonym to prevent the discovery of the subject's identity or activities.
Persistent name identifier values MUST NOT exceed a length of 256 characters." The `NameQualifier`,
if present, MUST contain the unique identifier of the identity provider that generated it; the
`SPNameQualifier` MUST contain the SP the identifier was generated for
([SAML Core 2.0 §8.3.7](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E78 ("Reassignment of persistent identifiers") and E86 ("Pseudorandom requirement for
persistent NameID format") refine this further
([SAML Errata 05](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Email address** — `urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress`. Core: "the content of
the element is in the form of an email address, specifically 'addr-spec' as defined in IETF RFC 2822
§3.4.1", with the constraint that an addr-spec "has no phrase (such as a common name) before it,
has no comment (text surrounded in parentheses) after it, and is not surrounded by '<' and '>'"
([SAML Core 2.0 §8.3.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Transient** — `urn:oasis:names:tc:SAML:2.0:nameid-format:transient`. Core defines transient
identifiers as valid only for the immediate session and prohibits the Name Identifier Management
protocol with them: "This protocol MUST NOT be used in conjunction with the
`urn:oasis:names:tc:SAML:2.0:nameid-format:transient` `<NameID>` Format", and `AllowCreate` "MUST
NOT be used and SHOULD be ignored" with transient identifiers because they "preclude any such state
in and of themselves"
([SAML Errata 05, E14](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
Other Core-defined formats exist but are rare in enterprise SSO: `X509SubjectName`,
`WindowsDomainQualifiedName` (`DomainName\UserName`), `kerberos`, and
`urn:oasis:names:tc:SAML:2.0:nameid-format:entity` (which per §8.3.6 identifies a *system entity*,
not a human subject — and whose `NameQualifier`, `SPNameQualifier` and `SPProvidedID` attributes
MUST be omitted)
([SAML Core 2.0 §8.3.3–§8.3.6](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Note that four of the surviving format URIs still carry the `SAML:1.1:` namespace prefix
(`unspecified`, `emailAddress`, `X509SubjectName`, `WindowsDomainQualifiedName`) even in SAML 2.0
— Core notes only that "several identifiers that were deprecated in SAML V1.1 have been removed for
SAML V2.0", so an implementation must match these URIs exactly rather than normalising them
([SAML Core 2.0 §8.3](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**Mapping to a local identity.** The protocol does not define a mapping to a local user store; that
is entirely an SP-side concern. The practical mapping rules follow from the format semantics:
`persistent` identifiers are the correct key for a federation relationship, because they are stable
per (IdP, SP) pair and opaque — so they are the natural key for a "federated identity" link table
rather than for the user's canonical record. `emailAddress` and `unspecified` identifiers carry
PII-adjacent content and are mutable, so they are best treated as *claims* that must be verified
against the directory, not as primary keys. `transient` identifiers change per session and are
therefore useless for account linking — they are only usable for the duration of one login.

**Analysis (not sourced):** Asmita's directory has a users table with an attribute schema and an
`app_metadata` vs `user_metadata` trust split. The natural mapping is a
*federated identity link* record: `(tenant_id, idp_entity_id, name_id_value, name_id_format,
name_qualifier, sp_name_qualifier) → user_id`. The `persistent` NameID is the join key; the
`emailAddress`/`unspecified` NameID is copied into a *directory attribute* subject to the
attribute schema's sensitivity classification, and never used as the join key. This mirrors what
Okta's developer documentation describes as the multi-tenant case: "Apps set up in a multi-tenant
fashion with domain information in the URL … can benefit from having an ACS URL endpoint for each
subdomain. It's a good option since the URL itself identifies the domain"
([Okta Developer — Understanding SAML](https://developer.okta.com/docs/concepts/saml/), accessed 2026-10-22, confidence: High, tier: Primary).

---

## 6. Attribute statements

`<AttributeStatement>` is a statement type carrying zero or more `<Attribute>` elements. Core §2.7.3.1
defines `<Attribute>` as having a required `Name` attribute, an optional `NameFormat`, an optional
`FriendlyName`, and zero or more `<AttributeValue>` children
([SAML Core 2.0 §2.7.3.1](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**`Name` vs `FriendlyName`.** `Name` is the machine-readable identifier — the QName that
identifies the attribute's meaning. `FriendlyName` is "a string that provides a more human-readable
form of the attribute's name, which may be useful in cases in which the actual Name is complex or
opaque, such as an OID or a UUID". Core then adds a normative prohibition that settles the
question outright: "**This attribute's value MUST NOT be used as a basis for formally identifying
SAML attributes**"
([SAML Core 2.0 §2.7.3.1](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
So: **never key on `FriendlyName`** — that is a spec requirement, not a stylistic preference. Key
on `Name` (+ `NameFormat`), and use `FriendlyName` only for display.

**`NameFormat`.** Core §8.2 defines three format identifiers:
`urn:oasis:names:tc:SAML:2.0:attrname-format:unspecified` (the **default** when no `NameFormat`
is given — "If no NameFormat value is provided, the identifier
`urn:oasis:names:tc:SAML:2.0:attrname-format:unspecified` … is in effect", and "the interpretation
of the attribute name is left to individual implementations"),
`urn:oasis:names:tc:SAML:2.0:attrname-format:basic` ("the class of strings acceptable as the
attribute name MUST be drawn from the set of values belonging to the primitive type `xs:Name`"), and
`urn:oasis:names:tc:SAML:2.0:attrname-format:uri` (URI reference, "for example as used in XACML
attribute identifiers"; "the interpretation of the URI content or naming scheme is
application-specific")
([SAML Core 2.0 §2.7.3.1, §8.2](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E49 ("Clarification on Attribute Name Format") and E89 ("NameFormat defaulting for
`<md:RequestedAttribute>`") refine the defaulting rules
([SAML Errata 05](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E87 clarifies the default rules for `<md:AttributeConsumingService>` — at most one may have
`isDefault="true"`, and it is permissible for none to
([SAML Errata 05, E87](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Multi-valued attributes.** Core §2.7.3.1: "It is RECOMMENDED that each value appear in its own
`<AttributeValue>` element. If more than one `<AttributeValue>` element is supplied for an
attribute, and any of the elements have a datatype assigned through `xsi:type`, then all of the
`<AttributeValue>` elements must have the same datatype"
([SAML Core 2.0 §2.7.3.1](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
An `<Attribute>` with no `<AttributeValue>` children means "the attribute is known but its value is
not disclosed" — a distinct semantic that an SP must not confuse with "attribute absent".

**`xsi:type` on `<AttributeValue>`.** Core §2.7.3.1.1: the `<AttributeValue>` element "supplies the
value of a specified SAML attribute" and is of type `anyType`; "If the data content of an
`<AttributeValue>` element is of an XML Schema simple type (such as `xs:integer` or `xs:string`),
the datatype MAY be declared explicitly by means of an `xsi:type` declaration". Structured data
carries an extension schema. A null value is expressed as an empty `<AttributeValue/>` with
`xsi:nil="true"`; "If a SAML attribute includes a 'null' value, the corresponding `<AttributeValue>`
element MUST be empty"
([SAML Core 2.0 §2.7.3.1.1](https://docs.oasis-open.org/security/saml/v2.0/saml-core-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E51 ("Schema Type of Contents of `<AttributeValue>`") further constrains this
([SAML Errata 05, E51](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
The canonical shape, as emitted in practice, is
`<saml:AttributeValue xsi:type="xs:string">value</saml:AttributeValue>`
([OneLogin — SAML Response examples](https://developers.onelogin.com/docs/saml/examples/response/), accessed 2026-10-22, confidence: High, tier: Primary).

**NameID vs AttributeStatement.** These are two distinct carriers of identity information and the
distinction is normative, not stylistic. The `<NameID>` inside `<Subject>` identifies the *subject
of the assertion* and is the value the SP uses to establish the security context. The
`<AttributeStatement>` carries *additional* facts about the subject — email, department, group
membership, entitlements. The profile allows the IdP discretion here: "Other statements MAY be
included in the bearer assertion(s) at the discretion of the identity provider. In particular,
`<AttributeStatement>` elements MAY be included. The `<AuthnRequest>` MAY contain an
`AttributeConsumingServiceIndex` XML attribute referencing information about desired or required
attributes in [SAMLMeta]. The identity provider MAY ignore this, or send other attributes at its
discretion"
([SAML Profiles 2.0 §4.1.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Note the last clause: **the IdP is not obliged to honour the requested attribute set.** So an SP
must treat every attribute as advisory — it cannot fail a login because a requested attribute is
missing, unless the SP has made a hard requirement in its own trust agreement.

**Analysis (not sourced):** Asmita already has a per-tenant declarative attribute schema
(`M1.3`) with validation, requiredness, sensitivity and read-only classification, plus the
`user_metadata` vs `app_metadata` trust split. The SAML attribute mapping should be expressed as a
per-tenant *attribute-mapping configuration* that binds SAML `Name`(+`NameFormat`) to Asmita
attribute keys, and the mapped values should be written into `user_metadata` (untrusted,
self-asserted-by-federation) rather than `app_metadata` (trusted, set by the directory). The
`NameID` is never written as a user attribute; it is the federation link key. Multi-valued SAML
attributes map to multi-valued directory attributes, and the "attribute present but value not
disclosed" case must map to an explicit *disclosed-but-empty* state rather than to "absent",
because "absent" and "present but withheld" have different security meanings.

---

## 7. Binding support

**What each binding is for.** The HTTP-Redirect binding "defines a mechanism by which SAML protocol
messages can be transmitted within URL parameters", and its own text warns that "Permissible URL
length is theoretically infinite, but unpredictably limited in practice. Therefore, specialized
encodings are needed to carry XML messages on a URL, and larger or more complex message content can
be sent using the HTTP POST or Artifact bindings"
([SAML Bindings 2.0 §3.4](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The HTTP-POST binding "defines a mechanism by which SAML protocol messages may be transmitted
within the base64-encoded content of an HTML form control"
([SAML Bindings 2.0 §3.5](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).

**The normative split for the browser SSO profile.** For the *request*, the profile allows "Either
the HTTP Redirect, HTTP POST, or HTTP Artifact binding … to transfer the message to the identity
provider through the user agent". For the *response*, "Either the HTTP POST, or HTTP Artifact
binding can be used … The HTTP Redirect binding MUST NOT be used, as the response will typically
exceed the URL length permitted by most user agents"
([SAML Profiles 2.0 §4.1.3.2, §4.1.3.5](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
So a conformant SP implements: **Redirect for the outbound AuthnRequest, POST for the inbound
Response.** The HTTP-Artifact binding is the third option for both directions.

**Which IdPs support which.** The Redirect binding for requests is near-universal. The
`SAMLRequest` may be transported via Redirect or POST — the binding spec says the two "MAY be
composed … to transmit request and response messages in a single protocol exchange using two
different bindings"
([SAML Bindings 2.0 §3.4](https://docs.oasis-open.org/security/saml/v2.0/saml-bindings-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Microsoft Entra ID is Redirect-in / POST-out: "The cloud service (the service provider) uses an
HTTP Redirect binding to pass an `AuthnRequest` … to Microsoft Entra ID (the identity provider).
Microsoft Entra ID then uses an HTTP post binding to post a `Response` element to the cloud service"
([Microsoft Learn — Single sign-on SAML protocol](https://learn.microsoft.com/en-us/entra/identity-platform/single-sign-on-saml-protocol), accessed 2026-10-22, confidence: High, tier: Primary).
For IdP-inbound federation, Microsoft requires: "HTTPS is the required transport. Microsoft Entra ID
requires HTTP POST for token submission during sign-in. Microsoft Entra ID uses HTTP POST for the
authentication request to the identity provider and REDIRECT for the sign out message"
([Microsoft Learn — SAML 2.0 protocol requirements for a SAML IdP](https://learn.microsoft.com/en-us/entra/identity/hybrid/connect/how-to-connect-fed-saml-idp), accessed 2026-10-22, confidence: High, tier: Primary).
Keycloak supports both directions for the request (`postBindingAuthnRequest` config option exists
in the IdP settings) and binds the response by POST
([Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/), accessed 2026-10-22, confidence: High, tier: Primary).
OneLogin's php-saml supports the request over Redirect and the response over POST only: "SAML
Toolkit supports this endpoint for the HTTP-POST binding only" for the ACS, and "supports the
HTTP-Redirect binding only for this endpoint" for SLO
([OneLogin php-saml `settings_example.php`](https://github.com/SAML-Toolkits/php-saml), accessed 2026-10-22, confidence: High, tier: Primary).

**Artifact binding complexity.** The HTTP-Artifact binding exchanges a short opaque artifact via the
front channel and dereferences it over a back channel using the SOAP-based Artifact Resolution
profile. Its cost is real: the SP must host an `<md:ArtifactResolutionService>` (a SOAP endpoint),
and the dereference "MUST be mutually authenticated, integrity protected, and confidential", with
the IdP ensuring "that only the service provider to whom the `<Response>` message has been issued
is given the message as the result of an `<ArtifactResolve>` request"
([SAML Profiles 2.0 §4.1.4.4](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E2 clarifies the metadata obligations: "Support for **receiving messages using** the HTTP
Artifact binding SHOULD be reflected by indicating URL endpoints … Support for **sending messages
using this binding SHOULD be accompanied by one or more indexed `<md:ArtifactResolutionService>`
endpoints for processing `<samlp:ArtifactResolve>` messages"
([SAML Errata 05, E2](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).
PingFederate's SP configuration guidance instructs operators to "clear the Artifact and Soap
checkboxes" on the Allowable SAML Bindings tab for a typical Browser SSO connection
([PingIdentity — Configuring a new SP connection](https://docs.pingidentity.com/solution-guides/single_sign_on_use_cases/htg_federate_p14e_pf_config_sp_pf.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Analysis (not sourced):** Asmita should implement **Redirect (request) + POST (response)** only.
Artifact binding adds a SOAP server, mutual authentication between SP and IdP, and an
`ArtifactResolve` request/response cycle — a large surface for a platform whose OIDC OP core
(Design `016`) already covers the equivalent need via the back channel. It also has essentially
zero demand in modern enterprise SSO. The one caveat: some legacy ADFS/PingFederate partners
offer Artifact as an option; if a specific partner requires it, that is a per-tenant negotiation
and should be explicitly out of the initial scope rather than half-built.

---

## 8. Single Logout (SLO)

The Single Logout profile is defined in Profiles §4.4, and its premise is that the IdP "may
subsequently issue assertions to service providers or other relying parties, based on this
authentication event; a relying party may use this to establish its own session with the
principal" — and later, "the principal may wish to terminate his or her session either with an
individual session participant, or with all session participants in a given session managed by the
session authority"
([SAML Profiles 2.0 §4.4](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
The profile supports two directions: SP-initiated (`<LogoutRequest>` from SP to IdP, §4.4.3.1) and
IdP-initiated (`<LogoutRequest>` from IdP to SP, §4.4.3.3), each with a `<LogoutResponse>`.
Both front-channel (HTTP-Redirect / HTTP-POST) and back-channel (SOAP) bindings are possible, and
the `<LogoutRequest>` carries `NameID`/`EncryptedID` plus a `SessionIndex` when the IdP supports
per-session logout
([SAML Profiles 2.0 §4.4.3](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Profile §4.1.4.2 makes the session link explicit: "If the identity provider supports the Single
Logout profile … any such authentication statements MUST include a `SessionIndex` attribute to
enable per-session logout requests by the service provider"
([SAML Profiles 2.0 §4.1.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary).
Errata E8 changes the default behaviour on name-identifier termination: "In general it SHOULD NOT
invalidate any active session(s) of the principal for whom the relationship of the name identifier
has been terminated"
([SAML Errata 05, E8](https://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Is SLO required for a minimum viable SP?** No source found stating that SLO is mandatory. The
evidence points the other way. The metadata spec treats `<SingleLogoutService>` as *zero or more*
([SAML Metadata 2.0 §2.4.2](https://docs.oasis-open.org/security/saml/v2.0/saml-metadata-2.0-os.pdf), accessed 2026-10-22, confidence: High, tier: Primary),
i.e. it is not a required element of SP metadata. Vendor practice confirms it is optional:
Keycloak's SAML client settings treat the SLO URL as a single optional field, and Okta gates it
behind an "Enable Single Logout" checkbox that "appears after you upload a Signature Certificate"
([Okta — SAML field reference](https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm), accessed 2026-10-22, confidence: High, tier: Primary).
OneLogin's toolkit supports SLO but treats it as an ordinary endpoint in the settings file
([OneLogin php-saml](https://github.com/SAML-Toolkits/php-saml), accessed 2026-10-22, confidence: High, tier: Primary).
Conversely, Microsoft's federation guidance requires the IdP to support SLO for Entra-as-RP
scenarios ("Microsoft Entra ID uses HTTP POST for the authentication request to the identity
provider and REDIRECT for the sign out message")
([Microsoft Learn — SAML 2.0 protocol requirements for a SAML IdP](https://learn.microsoft.com/en-us/entra/identity/hybrid/connect/how-to-connect-fed-saml-idp), accessed 2026-10-22, confidence: High, tier: Primary),
and PingFederate exposes SLO as a separately-enabled profile ("IDP-Initiated SLO", "SP-Initiated
SLO") alongside SSO
([PingIdentity — Configuring a new SP connection](https://docs.pingidentity.com/solution-guides/single_sign_on_use_cases/htg_federate_p14e_pf_config_sp_pf.html), accessed 2026-10-22, confidence: High, tier: Primary).

**Analysis (not sourced):** SLO is *not* required for a minimum viable SP, and it is genuinely
harder than it looks: front-channel SLO requires the IdP to POST a `<LogoutRequest>` to a
per-tenant SP endpoint, which means the SP must be able to identify and terminate the session
identified by `NameID` + `SessionIndex` — i.e. it needs the `SessionIndex` to be captured at
login and indexed. Asmita already has session management with per-session revocation (Design
`023a`/`023c`), so capturing `SessionIndex` at SAML login and indexing it is cheap; the expensive
part is the IdP-initiated direction, which needs a signed `<LogoutRequest>` endpoint and an
outbound back-channel fan-out to notify the IdP of the other SPs. **Recommendation:** implement
SP-initiated SLO first (the common enterprise requirement — the app asks the IdP to log the user
out), record `SessionIndex` at login regardless so the option is open, and defer IdP-initiated SLO
and back-channel fan-out to a later milestone. This mirrors the sequencing in Asmita's existing
plan, where the OIDC implementation shipped front-channel and back-channel logout in a dedicated
sub-design (`023c`).

---

## 9. Common IdP quirks

### 9.1 Microsoft Entra ID (Azure AD)

The AuthnRequest contract is narrow and explicitly enumerated by Microsoft: `ID` (required — Entra
sets the response's `InResponseTo` from it, and the ID "must not begin with a number", so the
recommended form is a string like `ID` prepended to a GUID), `Version` (required, `"2.0"`),
`IssueInstant` (required, UTC round-trip format — "Microsoft Entra ID expects a DateTime value of
this type, but doesn't evaluate or use the value"), `AssertionConsumerServiceURL` (optional — "if
provided, this parameter must match the `RedirectUri` of the cloud service"), `ForceAuthn`, and
`IsPassive`. Critically: "All other `AuthnRequest` attributes, such as `Consent`, `Destination`,
and `ProviderName` are ignored", and "Microsoft Entra ID also ignores the `Conditions` element in
`AuthnRequest`"
([Microsoft Learn — Single sign-on SAML protocol](https://learn.microsoft.com/en-us/entra/identity-platform/single-sign-on-saml-protocol), accessed 2026-10-22, confidence: High, tier: Primary).
The `<Issuer>` "must exactly match one of the ServicePrincipalNames in the cloud service in
Microsoft Entra ID. Typically, this is set to the App ID URI"
([Microsoft Learn — Single sign-on SAML protocol](https://learn.microsoft.com/en-us/entra/identity-platform/single-sign-on-saml-protocol), accessed 2026-10-22, confidence: High, tier: Primary).
On the response side, Entra sets `Destination` to the SP's `RedirectUri` and `InResponseTo` to the
AuthnRequest's `ID`
([Microsoft Learn — Single sign-on SAML protocol](https://learn.microsoft.com/en-us/entra/identity-platform/single-sign-on-saml-protocol), accessed 2026-10-22, confidence: High, tier: Primary).

Signed AuthnRequest enforcement is opt-in and strictly SP-initiated. "A `Signature` element in
`AuthnRequest` elements is optional. Microsoft Entra ID can be configured to enforce the
requirement of signed authentication requests. If enabled, only signed authentication requests are
accepted, otherwise the requestor verification is provided for by only responding to registered
Assertion Consumer Service URLs"
([Microsoft Learn — Single sign-on SAML protocol](https://learn.microsoft.com/en-us/entra/identity-platform/single-sign-on-saml-protocol), accessed 2026-10-22, confidence: High, tier: Primary).
The enforcement page adds the crucial caveat: "If `Require Verification certificates` is checked,
SAML Request Signature Verification will work for SP-initiated (service provider/relying party
initiated) authentication requests only … Enabling `Require Verification certificates` will not
allow IDP-initiated authentication requests (like SSO testing feature, MyApps or M365 app launcher)
to be validated as the IDP would not possess the same private keys as the registered application"
([Microsoft Learn — Enforce signed SAML authentication requests](https://learn.microsoft.com/en-us/entra/identity/enterprise-apps/howto-enforce-signed-saml-authentication), accessed 2026-10-22, confidence: High, tier: Primary).
Also: "Signature algorithm not allowed. Only RSA-SHA256 is supported", and when signed requests are
enabled, "the test experience is disabled as the service provider has to sign the request"
([Microsoft Learn — Enforce signed SAML authentication requests](https://learn.microsoft.com/en-us/entra/identity/enterprise-apps/howto-enforce-signed-saml-authentication), accessed 2026-10-22, confidence: High, tier: Primary).
The binding-mismatch failure mode is a named error code: AADSTS76021 (`ApplicationRequiresSignedRequests`)
occurs when "the application expects the signature in one location but the request uses another
binding type" — Redirect puts the signature in the query string, POST embeds it in the XML
([Microsoft Learn — Error AADSTS76021](https://learn.microsoft.com/en-us/troubleshoot/entra/entra-id/app-integration/error-code-aadsts76021-request-not-signed), accessed 2026-10-22, confidence: High, tier: Primary).

Entra's NameID format is constrained: "Microsoft Entra ID currently supports the following NameID
Format URI for SAML 2.0: `urn:oasis:names:tc:SAML:2.0:nameid-format:persistent`"
([Microsoft Learn — SAML 2.0 protocol requirements for a SAML IdP](https://learn.microsoft.com/en-us/entra/identity/hybrid/connect/how-to-connect-fed-saml-idp), accessed 2026-10-22, confidence: High, tier: Primary).
The IdP metadata URL for an Entra application is the "App Federation Metadata URL":
`https://login.microsoftonline.com/<tenant-id>/federationmetadata/2007-06/federationmetadata.xml?appid=<application-id>`
([Microsoft Learn — Federation metadata](https://learn.microsoft.com/en-us/entra/identity-platform/federation-metadata), accessed 2026-10-22, confidence: High, tier: Primary);
([Elastic — SAML with Microsoft Entra ID](https://www.elastic.co/docs/deploy-manage/users-roles/cluster-or-deployment-auth/saml-entra), accessed 2026-10-22, confidence: High, tier: Established).
Tenant-specific and tenant-independent (`common`) variants exist, with the entityID being
`https://sts.windows.net/<tenant-id>/`
([Microsoft Learn — Federation metadata](https://learn.microsoft.com/en-us/entra/identity-platform/federation-metadata), accessed 2026-10-22, confidence: High, tier: Primary).

**On "Entra ID strict mode":** *No sources found for a SAML-specific "strict mode" in Microsoft
Entra ID.* The well-known Entra "strict" claim-issuance mode is an **OIDC** feature
(`Strict` in the ID-token configuration), not a SAML one. The SAML-side analogue of "strict" is
the pair of controls described above: (a) **Require verification certificates** (mandatory signed
AuthnRequest, RSA-SHA256 only), and (b) exact-match `Reply URL` / `Identifier (Entity ID)` / exact
`Issuer` against a ServicePrincipalName. The SAML "strict" analogues are: exact `Destination` ==
`Reply URL`; `Audience` == `Identifier (Entity ID)`; `Issuer` == registered ServicePrincipalName;
and the `AudienceRestriction` must contain the SP's EntityID. This asymmetry between OIDC "strict"
and SAML control sets is itself worth calling out in a design doc so nobody goes looking for a
SAML "strict mode" toggle.

### 9.2 Okta

Okta's model is: the SP publishes metadata; Okta is configured with the **Single sign-on URL**
(which is the ACS URL and "is always used for Identity Provider (IdP) initiated sign-on requests"),
the **Audience URI (SP Entity ID)**, the **Name ID format**, and an optional **Default RelayState**
([Okta — SAML field reference](https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm), accessed 2026-10-22, confidence: High, tier: Primary).
Okta splits Recipient URL from Destination URL by default: "This setting uses the same URL for both
the recipient and destination URLs. If your integration requires different URLs, clear the
checkbox and provide values for the … Recipient URL … Destination URL …"
([Okta — SAML field reference](https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm), accessed 2026-10-22, confidence: High, tier: Primary).
That is the "Okta requires an ACS index" behaviour in practice: the ACS is identified by *URL*, not
by index, in the common configuration.

The **index** mechanic is Okta's multi-ACS feature. "Other Requestable SSO URLs — For use with
SP-initiated sign-in flows. Enter the ACS URLs for any other requestable SSO nodes used by your
app integration. This option enables apps to choose where to send the SAML Response. Specify a URL
and an index that uniquely identifies each ACS URL endpoint. Some SAML AuthnRequest messages don't
specify an index or URL. In these cases, the SAML Response is sent to the ACS specified in the
Single sign on URL field. When you enable Signed Requests, Okta deletes any previously defined
static SSO URLs and reads the SSO URLs from the signed SAML request instead. You can't have both
static SSO URLs and dynamic SSO URLs"
([Okta — SAML field reference](https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm), accessed 2026-10-22, confidence: High, tier: Primary).
Okta's support article frames the same mechanism for the multi-tenant case: "The specific ACS URL
request can either be made directly by specifying the URL in the request or by indexing. Some
vendors may exclusively support index-based requests … In essence, Requestable URLs are the service
provider's ACS URLs with varying domains and index values", and notes "Each of the Requestable SSO
URLs must have different index values"
([Okta Support — Additional Requestable SSO URLs](https://support.okta.com/help/s/article/How-to-add-additional-Requestable-SSO-URLs), accessed 2026-10-22, confidence: High, tier: Primary)).
Two operational constraints worth noting: the "Single sign-on URL can't contain underscores (`_`)"
([Okta — SAML field reference](https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm), accessed 2026-10-22, confidence: High, tier: Primary);
and when "Signed Requests" is enabled, "the SAML Request must include a `NameIDPolicy`"
([Okta — SAML field reference](https://help.okta.com/oie/en-us/content/topics/apps/aiw-saml-reference.htm), accessed 2026-10-22, confidence: High, tier: Primary).
Okta's IdP metadata URL (when Okta is the IdP) is `https://{yourOktaDomain}/api/v1/idps/{idpId}/metadata.xml`
([Okta Developer — SAML IdP configuration](https://developer.okta.com/docs/guides/add-an-external-idp/saml2/main/), accessed 2026-10-22, confidence: High, tier: Primary);
Okta's own SP metadata URL (when Okta is the SP) is
`https://{yourOktaDomain}/app/{appId}/sso/saml/metadata`
([Okta Developer Forum](https://devforum.okta.com/t/okta-saml-api-integration/11724), accessed 2026-10-22, confidence: Medium, tier: Established).

### 9.3 ADFS (Active Directory Federation Services)

ADFS publishes IdP metadata at a fixed, well-known path:
`https://<adfs-server>/FederationMetadata/2007-06/FederationMetadata.xml`
([SAMLSecurity — ADFS SAML Metadata URL](https://blog.samlsecurity.com/post/matadata-location/), accessed 2026-10-22, confidence: High, tier: Established);
([Microsoft Entra docs — direct federation with ADFS](https://github.com/MicrosoftDocs/entra-docs/blob/main/docs/external-id/direct-federation-adfs.md), accessed 2026-10-22, confidence: High, tier: Primary).
Both sources agree on the path, and the Entra documentation uses the lowercase variant
`https://fs.iga.azure-test.net/federationmetadata/2007-06/federationmetadata.xml` in its worked
example, so path case should not be assumed to matter.

Signed AuthnRequest: ADFS supports two independent switches. Globally,
`Set-AdfsProperties -SignedSamlRequestsRequired $true` "Indicates whether the Federation Service
requires signed SAML protocol requests from the relying party. If you specify a value of $True, the
Federation Service rejects unsigned SAML protocol requests"; per relying-party,
`Set-AdfsRelyingPartyTrust -TargetIdentifier urn:test:app -SignedSamlRequestsRequired $true`
([Stack Overflow — ADFS `WantAuthnRequestsSigned`](https://stackoverflow.com/questions/43808902/), accessed 2026-10-22, confidence: Medium, tier: Established).
This implies **ADFS allows unsigned AuthnRequests by default**, and that the SP-side signal
`WantAuthnRequestsSigned="true"` in the ADFS metadata is not something ADFS sets — the Stack Overflow
question is precisely a request for that, and the answer says it is achieved with the PowerShell
switch instead. Practically: an SP must be able to sign its AuthnRequests, but must not assume the
IdP will require it, and must not assume the IdP's metadata advertises the requirement.

The ADFS-specific interop quirks that will bite:

- **Key-name hint.** ADFS expects the SAML signing key name hint to be the *subject* of the
  signing certificate: "the SAML Signature Key Name field that shows after enabling the Want
  AuthnRequests Signed option has to be set to CERT_SUBJECT as AD FS expects the signing key name
  hint to be the subject of the signing certificate"
  ([Keycloak — How to setup MS AD FS 3.0 as brokered IdP](https://www.keycloak.org/2017/03/how-to-setup-ms-ad-fs-30-as-brokered), accessed 2026-10-22, confidence: High, tier: Established).
  ADFS is also notoriously inconsistent about the *issuer* of the key name hint (subject vs issuer
  vs thumbprint) depending on version — this is a well-known source of "signature validation
  failed" with ADFS. The safe SP behaviour is to ignore `KeyInfo` entirely and pin the
  certificate, exactly as OWASP prescribes.
- **ADFS as a *relying party* (i.e. as the SP) is the reverse case.** The Entra docs give the
  required values from the other side: `AssertionConsumerService` = `https://login.microsoftonline.com/login.srf`,
  `Audience` = `urn:federation:MicrosoftOnline`, `Issuer` = the partner IdP's issuer URI, and the
  NameID format `urn:oasis:names:tc:SAML:2.0:nameid-format:persistent`
  ([Microsoft Entra docs — direct federation with ADFS](https://github.com/MicrosoftDocs/entra-docs/blob/main/docs/external-id/direct-federation-adfs.md), accessed 2026-10-22, confidence: High, tier: Primary).
  ADFS publishes its SP-side metadata at
  `https://nexus.microsoftonline-p.com/federationmetadata/saml20/federationmetadata.xml` in that
  topology
  ([Microsoft Entra docs](https://github.com/MicrosoftDocs/entra-docs/blob/main/docs/external-id/direct-federation-adfs.md), accessed 2026-10-22, confidence: High, tier: Primary).
  Note that ADFS's *own* IdP-initiated test page is `/adfs/ls/IdpInitiatedSignon.aspx`
  ([Simpplr — Salesforce SSO with ADFS as IdP](https://support.simpplr.com/hc/en-us/articles/4406907399571/Salesforce-Configure-SSO-to-Simpplr-using-Microsoft-ADFS-as-the-Identity-Provider), accessed 2026-10-22, confidence: Medium, tier: Established)
  — a handy interop test hook for the SP-initiated path.
- **SHA-1 digest.** ADFS-era deployments still negotiate `rsa-sha1` digests and signatures; the
  Salesforce/ADFS guide still recommends "Request Signature Method — Set this value to RSA-SHA-1"
  ([Simpplr](https://support.simpplr.com/hc/en-us/articles/4406907399571/Salesforce-Configure-SSO-to-Simpplr-using-Microsoft-ADFS-as-the-Identity-Provider), accessed 2026-10-22, confidence: Medium, tier: Established).
  Combined with Microsoft's own statement that SHA-1 is deprecated, this is exactly the case where
  a per-tenant algorithm allowlist (default SHA-256, opt-in SHA-1 for legacy tenants) is needed.

### 9.4 Keycloak

Keycloak's SP metadata URL for a realm client is
`https://<host>/realms/<realm>/protocol/saml/descriptor`, and the realm-level SAML base URL is
`http(s)://authserver.host/realms/{realm-name}/protocol/saml`
([Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/), accessed 2026-10-22, confidence: High, tier: Primary).
For a *brokered* IdP the SP descriptor is at
`https://host:port/realms/<realm>/broker/<alias>/endpoint/descriptor`
([Keycloak — ADFS as brokered IdP](https://www.keycloak.org/2017/03/how-to-setup-ms-ad-fs-30-as-brokered), accessed 2026-10-22, confidence: High, tier: Established).
The IdP-initiated entry point is a per-client "IDP Initiated SSO URL Name" producing
`root/realms/{realm-name}/protocol/saml/clients/{url-name}`, and "Leaving this empty will disable
IDP Initiated SSO"
([Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/), accessed 2026-10-22, confidence: High, tier: Primary).
Keycloak's "Client Signature Required" option mirrors the metadata `WantAssertionsSigned` idea on
the IdP side: "If **Client Signature Required** is enabled, documents coming from a client are
expected to be signed. Keycloak will validate this signature"
([Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/), accessed 2026-10-22, confidence: High, tier: Primary).
Two Keycloak behaviours are directly relevant to an SP that federates *with* Keycloak as IdP: the
"Valid Redirect URIs" / ACS override rule — "This URL is used for all SAML requests and the
response is directed to the SP. It is used as the Assertion Consumer Service URL and the Single
Logout Service URL … If login requests contain the Assertion Consumer Service URL then those login
requests will take precedence. This URL must be validated by a registered Valid Redirect URI
pattern"; and the metadata-driven certificate cache with a 24-hour default TTL, honouring the
descriptor's `cacheDuration`/`validUntil`
([Keycloak Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/), accessed 2026-10-22, confidence: High, tier: Primary).

### 9.5 PingFederate

PingFederate's SP-server endpoints are under `/sp/` — for example
`/sp/startSSO.ping`, which "is the path used to initiate SP-initiated single sign-on (SSO)" and
accepts `PartnerIdpId`, `TargetResource`, and a `Binding` parameter whose allowed values are the
SAML 2.0 bindings `HTTP-Artifact`, `HTTP-POST`, `HTTP-Redirect`; when `Binding` is not used, "the
first SSO Service URL configured for the IdP-partner connection is used"
([PingIdentity — SP services](https://docs.pingidentity.com/pingfederate/13.1/developers_reference_guide/pf_sp_services.html), accessed 2026-10-22, confidence: High, tier: Primary).
PingFederate's IdP-side endpoints are `/idp/SSO.saml2`, `/idp/SLO.saml2` and
`/idp/ARS.ssaml2` (the SOAP artifact-resolution endpoint)
([PingIdentity — IdP protocol endpoints](https://docs.pingidentity.com/pingfederate/13.1/administrators_reference_guide/help_idp_protocol_endpoints.html), accessed 2026-10-22, confidence: High, tier: Primary).
Its metadata endpoint for a partner connection is
`/pf/federation_metadata.ping?PartnerSpId=<entityId>` (optionally with `&vsid=` for virtual server
IDs), and it supports automatic metadata reloading with a daily default
([PingIdentity — IdP protocol endpoints](https://docs.pingidentity.com/pingfederate/13.1/administrators_reference_guide/help_idp_protocol_endpoints.html), accessed 2026-10-22, confidence: High, tier: Primary);
([PingIdentity — Importing SP metadata](https://docs.pingidentity.com/pingfederate/13.0/administrators_reference_guide/pf_importing_sp_metadata.html), accessed 2026-10-22, confidence: High, tier: Primary).
Two PingFederate-specific behaviours to plan for when it is the *IdP*: it supports both
IDP-Initiated SSO and SP-Initiated SSO as independently selectable SAML Profiles, and separately
IDP-Initiated SLO and SP-Initiated SLO
([PingIdentity — Configuring a new SP connection](https://docs.pingidentity.com/solution-guides/single_sign_on_use_cases/htg_federate_p14e_pf_config_sp_pf.html), accessed 2026-10-22, confidence: High, tier: Primary);
and it offers a **Trust Model** setting for signature verification ("Unanchored" vs "Anchored"),
which is a real interop decision for the SP because "Unanchored" trusts whatever key the message
carries
([PingIdentity — Configuring SAML SSO with Salesforce and PingFederate](https://docs.pingidentity.com/configuration_guides/salesforce/config_saml_salesforce_pf.html), accessed 2026-10-22, confidence: High, tier: Primary).
A PingFederate *SP* connection has a default ACS endpoint URL "generated from the metadata" and the
Allowable SAML Bindings tab can clear Artifact and SOAP
([PingIdentity — Configuring a new SP connection](https://docs.pingidentity.com/solution-guides/single_sign_on_use_cases/htg_federate_p14e_pf_config_sp_pf.html), accessed 2026-10-22, confidence: High, tier: Primary).

### 9.6 OneLogin

OneLogin is primarily an *IdP* vendor, so its SP-side documentation is the toolkit
`SAML-Toolkits/php-saml`. Its settings model is a useful reference for a Go SP because it names
exactly the fields an SP needs: `sp.entityId`, `sp.assertionConsumerService.{url,binding}`,
`sp.singleLogoutService.{url,binding}`, `sp.NameIDFormat`, `sp.x509cert` / `sp.privateKey`, plus
an optional `sp.x509certNew` for key rollover ("If you plan to update the SP x509cert and
privateKey you can define here the new x509cert and it will be published on your SP metadata so
Identity Providers can read them and get ready for rollover"), and the IdP-side
`idp.entityId`, `idp.singleSignOnService`, `idp.singleLogoutService`, `idp.x509cert`, and an
optional `idp.x509certMulti` with separate `signing` and `encryption` certificate sets "in order to
handle" IdPs "that are under key rollover phase"
([OneLogin php-saml `settings_example.php`](https://github.com/SAML-Toolkits/php-saml), accessed 2026-10-22, confidence: High, tier: Primary).
Two hardening details are worth borrowing. First, the toolkit's `strict` mode: "If 'strict' is
True, then the PHP Toolkit will reject unsigned or unencrypted messages if it expects them to be
signed or encrypted. Also it will reject the messages if the SAML standard is not strictly
followed: Destination, NameId, Conditions … are validated too"
([OneLogin php-saml](https://github.com/SAML-Toolkits/php-saml), accessed 2026-10-22, confidence: High, tier: Primary).
Second, the `certFingerprint` mechanism exists but is explicitly discouraged: "If a fingerprint is
provided, then the certFingerprintAlgorithm is required … Notice that if you want to validate any
SAML Message sent by the HTTP-Redirect binding, you will need to provide the whole x509cert", with
the rationale that fingerprint comparison "is exploitable by a collision attack"
([OneLogin php-saml `settings_example.php`](https://github.com/SAML-Toolkits/php-saml), accessed 2026-10-22, confidence: High, tier: Primary).
That is a concrete, sourced argument for Asmita's design choice of pinning the **full
certificate**, not a fingerprint. The toolkit's own ACS example also demonstrates the RelayState
open-redirect defence: "To avoid 'Open Redirect' attacks, before execute the redirection confirm the
value of `$_POST['RelayState']` is a trusted URL"
([OneLogin php-saml — `endpoints/acs.php`](https://github.com/SAML-Toolkits/php-saml/blob/master/endpoints/acs.php), accessed 2026-10-22, confidence: High, tier: Primary)).

### 9.7 Cross-vendor summary

| IdP | IdP metadata URL | Request binding | Response binding | Notes |
|-----|------------------|-----------------|------------------|-------|
| Entra ID | `login.microsoftonline.com/<tenant>/federationmetadata/2007-06/federationmetadata.xml?appid=<appId>` | Redirect | POST | Signed-request enforcement is SP-initiated only; RSA-SHA256 only; `Destination` == Reply URL; NameID must be `persistent` |
| Okta | `{domain}/api/v1/idps/{idpId}/metadata.xml` | Redirect | POST | ACS by URL (not index) by default; "Requestable SSO URLs" add indexed ACSes for multi-tenant; signed requests require `NameIDPolicy` |
| ADFS | `<adfs>/FederationMetadata/2007-06/FederationMetadata.xml` | Redirect or POST | POST | Unsigned requests accepted by default (`Set-AdfsProperties -SignedSamlRequestsRequired`); key-name hint quirks; legacy SHA-1 |
| Keycloak | `<host>/realms/<realm>/protocol/saml/descriptor` | Redirect or POST (configurable) | POST | Per-client IdP-initiated URL name; ACS override via Valid Redirect URIs; 24 h metadata cache TTL |
| PingFederate | `/pf/federation_metadata.ping?PartnerSpId=<entityId>` | Redirect / POST / Artifact | POST / Artifact | SSO and SLO independently selectable per profile; signature Trust Model Unanchored vs Anchored |
| OneLogin | IdP-side only; SP toolkit publishes its own metadata | Redirect | POST | Toolkit `strict` mode validates Destination/NameID/Conditions; full-cert pinning over fingerprint |

---

## 10. Cross-cutting conclusions for Asmita

**Analysis (not sourced).** The following are my synthesis of the sourced material, offered as
design input rather than as spec findings.

1. **Implement Redirect-out / POST-in only.** This is what the profile mandates for the response
   and what every major IdP supports for the request. Artifact binding adds a SOAP server,
   mutual authentication, and an `ArtifactResolve` cycle for near-zero demand.
2. **Make the replay cache a first-class data structure, not a cache.** The assertion-ID used-set
   is a MUST under POST and is the only replay defence available in the IdP-initiated case. It must
   be durable, shared across replicas, and TTL'd to the assertion's `NotOnOrAfter` plus skew.
   This maps onto the same pattern as the existing refresh-token-family invariant in `023b`.
3. **Consume the node the signature covered.** The single highest-value XSW defence is structural:
   the validation API must return the *validated* assertion element, and the consumer must use
   that object rather than re-querying the document. Everything else (schema validation, absolute
   XPath, `ds:Object` rejection, comment handling) is defence in depth around this.
4. **Separate "trust the IdP key" from "read the key from the message".** Ignore `KeyInfo`
   entirely; pin the certificate set from tenant configuration; support multiple certificates per
   IdP so rotation is not an outage.
5. **Make every strictness knob per-tenant, not global.** Destination presence, `NotBefore`
   handling, algorithm allowlist (SHA-256 default, SHA-1 opt-in), unsolicited-response acceptance,
   clock skew, and assertion max lifetime are all per-IdP-partner decisions in practice. A single
   global policy will fail against some partner; a per-tenant policy is the only thing that
   interoperates.
6. **Treat attributes as advisory and NameID as the link key.** The IdP may ignore
   `AttributeConsumingServiceIndex`; only `persistent` NameIDs are stable join keys; `emailAddress`
   and `unspecified` are mutable claims, not identities.
7. **Defer IdP-initiated SSO and IdP-initiated SLO, but capture `SessionIndex` from day one.**
   `SessionIndex` is the hook that makes SLO possible later; capturing it costs one column now
   and saves a migration later. NIST's FAL2 requirement ("the federation transaction SHALL be
   initiated by the RP") and errata E90's "SHOULD have a means of disabling the acceptance of
   unsolicited responses" both argue for SP-initiated default.

**Gaps and follow-ups.**

- *No sources found for a SAML-specific "Entra ID strict mode".* Treat the OIDC "strict" claim
  mode as inapplicable; the SAML analogues are signed-request enforcement plus exact
  Identifier/Reply URL/Issuer matching.
- *No sources found for a PingFederate SP-server metadata URL.* The `/pf/federation_metadata.ping`
  endpoint is the IdP-side view of an SP connection; the SP-server's own metadata endpoint was not
  located in the PingIdentity documentation reviewed. Flagged for the library/interop axis.
- *`samltool.org` did not respond* (transport error on 2026-10-22). The live equivalent is
  OneLogin's `samltool.com`, which provides a SAML Response validator (taking IdP EntityId, SP
  EntityId, ACS endpoint, Destination, Request ID, the IdP's X.509 certificate and the SP's
  private key) and a dummy-IdP simulator
  ([OneLogin SAMLTool](https://www.samltool.com/validate_response.php), accessed 2026-10-22, confidence: High, tier: Established).
  `samltool.io` is a browser-only decoder/verifier that explicitly does not record or transmit
  pasted tokens ([samltool.io](https://www.samltool.io/), accessed 2026-10-22, confidence: High, tier: Established).
  For automated interop testing, Canonical's `saml-test-idp` (built on crewjam/saml, shipping as
  a Docker image, with a Python helper that performs the SSO redirect and returns the POSTed
  response for inspection and mutation) is the strongest CI-friendly option found
  ([canonical/saml-test-idp](https://github.com/canonical/saml-test-idp), accessed 2026-10-22, confidence: High, tier: Established).
- *The NIST SP 800-63B-4 document contains no SAML-specific normative text* — the SAML-relevant
  requirements now live in SP 800-63C-4 (federation and assertions). Research on SP 800-63B-4
  surfaced no SAML mentions in its normative sections; the "SAML" hits in SP 800-63B are
  non-normative cross-references
  ([NIST SP 800-63B-4](https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-63b-4.pdf), accessed 2026-10-22, confidence: Medium, tier: Primary).
  Any design doc citing "NIST SP 800-63B" for SAML assertion validation should cite **SP 800-63C-4**
  (§§2.2–2.3, §3.11.1, §3.13.x, §4.11) instead. This is a correction to the common citation
  pattern and should be applied across the Asmita docs.
- *The OWASP Authentication Cheat Sheet* was reviewed for a SAML section but no SAML-specific
  content was confirmed in the retrieved copy; the SAML guidance lives in the dedicated
  [OWASP SAML Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/SAML_Security_Cheat_Sheet.html)
  ([OWASP Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html), accessed 2026-10-22, confidence: Low, tier: Primary).
