// Package saml is the SAML 2.0 Service Provider (M2.6, design 031).
//
// It is a firewall package: github.com/crewjam/saml types never leave it
// (D031 D12). Everything the rest of modules/authn consumes is a plain Asmita
// type — IDPConfig, Identity, Tracker, URLs.
//
// Two flows share one ACS leg:
//
//   - SP-initiated: /saml/login mints an AuthnRequest/@ID plus a one-time
//     RelayState handle stored on the pending authn.auth_requests row; the ACS
//     claims that row before parsing anything (D5) and completes the request
//     through the same seam passkeys use (D15).
//   - IdP-initiated: no RelayState, opt-in per tenant (D4). It has no
//     auth-request row to claim, so it creates the session through
//     session.Store.Create in a caller-owned tx (D15).
//
// Validation is library-plus-explicit (D6): the library checks signature,
// Conditions, Audience, Issuer, Recipient and InResponseTo; Asmita adds the
// SAML Version, SubjectConfirmation/@Method, SessionNotOnOrAfter and
// AuthnContextClassRef checks, plus the per-tenant signature-algorithm
// allow-list (D7). The SP never fetches remote IdP metadata at request time
// (D14).
package saml
