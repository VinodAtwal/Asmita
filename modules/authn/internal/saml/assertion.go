package saml

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/beevik/etree"
	crewjam "github.com/crewjam/saml"
	dsig "github.com/russellhaering/goxmldsig"
)

// Identity is the plain, library-free result of validating a SAML assertion
// (D031 D12: crewjam types never leave this package).
type Identity struct {
	Subject             string
	Attributes          map[string][]string
	AAL                 int
	ACR                 string
	AMR                 []string
	SessionNotOnOrAfter *time.Time
	AuthnInstant        time.Time
}

// ACR values Asmita asserts for a SAML session (D10).
const (
	ACRAAL1 = "urn:asmita:aal1"
	ACRAAL2 = "urn:asmita:aal2"
)

const subjectConfirmationBearer = "urn:oasis:names:tc:SAML:2.0:cm:bearer"

// mfaContextClasses are the AuthnContextClassRef values that assert a second
// factor. Only these grant AAL2 — never inferred from anything else (D10).
var mfaContextClasses = map[string]bool{
	"https://refeds.org/profile/mfa":                                     true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:TimeSyncToken":               true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:Smartcard":                   true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:SmartcardPKI":                true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:MobileTwoFactorContract":     true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:MobileTwoFactorUnregistered": true,
}

// Reason is the audit classification of a rejected ACS leg. It is a short
// enumerated code; it never carries assertion content (STRUCTURE rule 7).
type Reason string

const (
	ReasonSignature            Reason = "signature"
	ReasonConditions           Reason = "conditions"
	ReasonAudience             Reason = "audience"
	ReasonIssuer               Reason = "issuer"
	ReasonDestination          Reason = "destination"
	ReasonSubjectConfirmation  Reason = "subject_confirmation"
	ReasonVersion              Reason = "version"
	ReasonAuthnContext         Reason = "authn_context"
	ReasonUnknownSubject       Reason = "unknown_subject"
	ReasonRelayState           Reason = "relay_state"
	ReasonIDPInitiatedDisabled Reason = "idp_initiated_disabled"
	ReasonMalformed            Reason = "malformed"
	ReasonAssertion            Reason = "assertion"
)

// Error is a classified validation failure. It wraps the underlying cause for
// logs, never for the response body.
type Error struct {
	Reason Reason
	Msg    string
	Err    error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("saml %s: %s: %v", e.Reason, e.Msg, e.Err)
	}
	return fmt.Sprintf("saml %s: %s", e.Reason, e.Msg)
}

func (e *Error) Unwrap() error { return e.Err }

func fail(r Reason, msg string) *Error { return &Error{Reason: r, Msg: msg} }

// ReasonOf classifies err for the audit payload. A library rejection maps to
// ReasonAssertion — the library does not expose which of its checks failed.
func ReasonOf(err error) Reason {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	// The library reports every validation failure as an opaque
	// "Authentication failed"; the private cause is only inspected for the
	// one class an operator acts on — a signature that does not verify. A
	// change in the library's wording degrades the classification to
	// `assertion` (still a rejection), never to an acceptance.
	var invalid *crewjam.InvalidResponseError
	if errors.As(err, &invalid) && invalid.PrivateErr != nil &&
		strings.Contains(invalid.PrivateErr.Error(), "signature") {
		return ReasonSignature
	}
	return ReasonAssertion
}

// validateAssertion applies the four checks crewjam does not make (D6):
// SAML Version, SubjectConfirmation/@Method, SessionNotOnOrAfter and the
// presence of an AuthnContextClassRef.
func validateAssertion(a *crewjam.Assertion, now time.Time) error {
	if a == nil {
		return fail(ReasonMalformed, "empty assertion")
	}
	if a.Version != "2.0" {
		return fail(ReasonVersion, "unsupported SAML version")
	}
	if a.Subject == nil || len(a.Subject.SubjectConfirmations) == 0 {
		return fail(ReasonSubjectConfirmation, "missing subject confirmation")
	}
	for _, sc := range a.Subject.SubjectConfirmations {
		if sc.Method != subjectConfirmationBearer {
			return fail(ReasonSubjectConfirmation, "subject confirmation method is not bearer")
		}
		if sc.SubjectConfirmationData == nil {
			return fail(ReasonSubjectConfirmation, "missing subject confirmation data")
		}
	}
	if len(a.AuthnStatements) == 0 {
		return fail(ReasonAuthnContext, "missing authn statement")
	}
	st := a.AuthnStatements[0]
	if st.AuthnContext.AuthnContextClassRef == nil || st.AuthnContext.AuthnContextClassRef.Value == "" {
		return fail(ReasonAuthnContext, "missing authn context class ref")
	}
	if st.SessionNotOnOrAfter != nil && !st.SessionNotOnOrAfter.After(now) {
		return fail(ReasonConditions, "session not on or after has passed")
	}
	return nil
}

// checkAssertionStructure rejects a document whose assertion is missing an
// element the library reads without a nil check. crewjam's
// `validateAssertion` dereferences `assertion.Issuer.Value`, `assertion.Subject`,
// `SubjectConfirmationData` and `assertion.Conditions` unconditionally, so a
// signed-but-incomplete assertion panics inside the library instead of being
// rejected. D6 and §5.8 require the absent-field case to be rejected, so the
// check runs on the raw document, before the library sees it.
//
// The lookup is namespace-agnostic (XPath local-name), so an IdP may use any
// namespace prefix for the SAML assertion vocabulary.
func checkAssertionStructure(rawXML []byte) error {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(rawXML); err != nil {
		return fail(ReasonMalformed, "unreadable saml document")
	}
	assertions := doc.FindElements("//*[local-name()='Assertion']")
	if len(assertions) == 0 {
		return fail(ReasonMalformed, "no assertion in the response")
	}
	for _, a := range assertions {
		if len(a.FindElements("./*[local-name()='Issuer']")) == 0 {
			return fail(ReasonIssuer, "assertion without an issuer")
		}
		if len(a.FindElements("./*[local-name()='Conditions']")) == 0 {
			return fail(ReasonConditions, "assertion without conditions")
		}
		subjects := a.FindElements("./*[local-name()='Subject']")
		if len(subjects) == 0 {
			return fail(ReasonSubjectConfirmation, "assertion without a subject")
		}
		confirmations := subjects[0].FindElements("./*[local-name()='SubjectConfirmation']")
		if len(confirmations) == 0 {
			return fail(ReasonSubjectConfirmation, "assertion without a subject confirmation")
		}
		for _, sc := range confirmations {
			if len(sc.FindElements("./*[local-name()='SubjectConfirmationData']")) == 0 {
				return fail(ReasonSubjectConfirmation, "subject confirmation without data")
			}
		}
	}
	return nil
}

// mapAttributes maps assertion attributes to directory attribute keys (D9).
// The key is the attribute Name only — FriendlyName is never a basis (SAML
// spec §8.4.2 / D9). Every mapped name is required: a mapping entry with no
// matching attribute rejects the login (do not authenticate a partial profile).
func mapAttributes(statements []crewjam.AttributeStatement, mapping map[string]string) (map[string][]string, error) {
	if len(mapping) == 0 {
		return map[string][]string{}, nil
	}
	out := make(map[string][]string, len(mapping))
	seen := make(map[string]bool, len(mapping))
	for _, st := range statements {
		for _, attr := range st.Attributes {
			key, ok := mapping[attr.Name]
			if !ok || key == "" {
				continue // unmapped attributes are ignored, never guessed
			}
			vals := make([]string, 0, len(attr.Values))
			for _, v := range attr.Values {
				vals = append(vals, v.Value)
			}
			out[key] = append(out[key], vals...)
			seen[attr.Name] = true
		}
	}
	// The check is per **assertion attribute name**, not per mapped key: two
	// assertion names may map to one directory attribute, and each of them is
	// required on its own (a partial profile is never authenticated).
	for name := range mapping {
		if !seen[name] {
			return nil, fail(ReasonAssertion, fmt.Sprintf("required attribute %q is absent", name))
		}
	}
	return out, nil
}

// IdentityFrom turns a validated assertion into a plain Identity.
func IdentityFrom(a *crewjam.Assertion) (Identity, error) {
	if a.Subject == nil || a.Subject.NameID == nil || a.Subject.NameID.Value == "" {
		return Identity{}, fail(ReasonUnknownSubject, "missing name id")
	}
	id := Identity{
		Subject:      a.Subject.NameID.Value,
		AMR:          []string{"saml"},
		Attributes:   map[string][]string{},
		AuthnInstant: a.IssueInstant,
	}
	st := a.AuthnStatements[0]
	if st.AuthnInstant != (time.Time{}) {
		id.AuthnInstant = st.AuthnInstant
	}
	id.SessionNotOnOrAfter = st.SessionNotOnOrAfter
	class := st.AuthnContext.AuthnContextClassRef.Value
	if mfaContextClasses[class] {
		id.AAL = 2
		id.ACR = ACRAAL2
	} else {
		id.AAL = 1
		id.ACR = ACRAAL1
	}
	return id, nil
}

// checkSignatureAlgorithms enforces the per-tenant XML-DSig allow-list (D7)
// over the raw response, before the library validates anything. Every
// SignatureMethod in the document must be allowed, and at least one signature
// must be present (an unsigned response is never accepted).
//
// The **digest** algorithm is checked as well: it is a second, independent
// algorithm choice (an IdP may sign with RSA-SHA256 and digest with SHA-1),
// and D7's rule — SHA-1 only by explicit per-tenant opt-in — applies to it
// too. A tenant that opted into a SHA-1 signature may also use a SHA-1
// digest; otherwise only SHA-256 and stronger are accepted.
func checkSignatureAlgorithms(rawXML []byte, allowed []string) error {
	if len(allowed) == 0 {
		allowed = DefaultSignatureAlgorithms
	}
	allow := make(map[string]bool, len(allowed))
	sha1Allowed := false
	for _, a := range allowed {
		allow[a] = true
		if IsSHA1(a) {
			sha1Allowed = true
		}
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(rawXML); err != nil {
		return &Error{Reason: ReasonMalformed, Msg: "response is not well-formed xml", Err: err}
	}
	found := 0
	for _, el := range doc.FindElements("//SignatureMethod") {
		alg := el.SelectAttrValue(dsig.AlgorithmAttr, "")
		found++
		if !allow[alg] {
			return fail(ReasonSignature, fmt.Sprintf("signature algorithm %q is not allowed", alg))
		}
	}
	if found == 0 {
		return fail(ReasonSignature, "response carries no signature")
	}
	for _, el := range doc.FindElements("//DigestMethod") {
		alg := el.SelectAttrValue(dsig.AlgorithmAttr, "")
		if alg == "" {
			return fail(ReasonSignature, "digest method without an algorithm")
		}
		if secureDigests[alg] {
			continue
		}
		if alg == AlgDigestSHA1 && sha1Allowed {
			continue
		}
		return fail(ReasonSignature, fmt.Sprintf("digest algorithm %q is not allowed", alg))
	}
	return nil
}

// checkResponseDestination mirrors the library's own `Destination` check so
// the rejection carries a classified reason instead of a generic one. It
// accepts exactly what the library accepts (the request URL or the SP's ACS
// URL) and never more.
func checkResponseDestination(rawXML []byte, acsURL, currentURL string) error {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(rawXML); err != nil {
		// The document was already parsed by the structural check; a parse
		// failure there is reported with a better reason.
		return nil
	}
	for _, el := range doc.FindElements("//Response") {
		dest := el.SelectAttrValue("Destination", "")
		if dest == "" {
			continue
		}
		if dest != currentURL && dest != acsURL {
			return fail(ReasonDestination, "response destination does not match the acs url")
		}
	}
	return nil
}
