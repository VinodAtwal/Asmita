package saml

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	crewjam "github.com/crewjam/saml"
	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
)

// 031 §6.1: unit proofs for the SAML SP (U1-U20).

func testMaterial(t *testing.T) keystore.SigningMaterial {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "asmita test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	return keystore.SigningMaterial{
		KID:     "t1-test",
		Alg:     "RS256",
		Key:     key,
		Cert:    cert,
		CertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
	}
}

func testResolver(t *testing.T) *issuer.Resolver {
	t.Helper()
	r, err := issuer.New("https://idp.example.test", "path", false)
	if err != nil {
		t.Fatalf("issuer.New: %v", err)
	}
	return r
}

func testIDPConfig(t *testing.T) *IDPConfig {
	t.Helper()
	material := testMaterial(t)
	return &IDPConfig{
		EntityID:            "https://idp.example.test/metadata",
		SSOURL:              "https://idp.example.test/sso",
		CertificatePEM:      string(material.CertPEM),
		SignatureAlgorithms: DefaultSignatureAlgorithms,
		Enabled:             true,
	}
}

// U1: Build returns ErrNoIDP when the tenant has no enabled IdP row.
func TestBuildWithoutEnabledIdPReturnsErrNoIDP(t *testing.T) {
	b := &Builder{resolver: testResolver(t)}
	cfg := testIDPConfig(t)
	cfg.Enabled = false
	if _, err := b.Build(context.Background(), tenancy.Tenant{ID: "t1", Region: "local"}, cfg, false); err != ErrNoIDP {
		t.Fatalf("err = %v, want ErrNoIDP", err)
	}
	if _, err := b.Build(context.Background(), tenancy.Tenant{ID: "t1", Region: "local"}, nil, false); err != ErrNoIDP {
		t.Fatalf("err = %v, want ErrNoIDP", err)
	}
}

// U2: Build produces a ServiceProvider whose metadata names the tenant's ACS URL.
func TestBuildMetadataNamesACSURL(t *testing.T) {
	b := &Builder{
		resolver: testResolver(t),
		Material: func(context.Context, tenancy.Tenant) (keystore.SigningMaterial, error) {
			return testMaterial(t), nil
		},
	}
	ctx := issuer.WithTenant(context.Background(), tenancy.Tenant{ID: "t1", Region: "local"}, "acme")
	sp, err := b.Build(ctx, tenancy.Tenant{ID: "t1", Region: "local"}, testIDPConfig(t), false)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	urls := URLsFor(testResolver(t), "acme")
	if sp.AcsURL.String() != urls.ACS {
		t.Errorf("AcsURL = %q, want %q", sp.AcsURL.String(), urls.ACS)
	}
	if sp.EntityID != urls.EntityID {
		t.Errorf("EntityID = %q, want %q", sp.EntityID, urls.EntityID)
	}
	md := sp.Metadata()
	if md.EntityID != urls.EntityID {
		t.Errorf("metadata EntityID = %q, want %q", md.EntityID, urls.EntityID)
	}
	found := false
	for _, sso := range md.SPSSODescriptors {
		for _, acs := range sso.AssertionConsumerServices {
			if acs.Location == urls.ACS {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("metadata does not publish the ACS url %q", urls.ACS)
	}
}

// U3: the ValidateRequestID hook accepts an InResponseTo equal to the claimed
// request ID.
func TestRequestIDValidatorAcceptsMatchingRequestID(t *testing.T) {
	validate := requestIDValidator(false)
	if err := validate(crewjam.Response{InResponseTo: "id-123"}, []string{"id-123"}); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

// U4: the hook rejects an InResponseTo that is not the claimed request ID.
func TestRequestIDValidatorRejectsForeignRequestID(t *testing.T) {
	validate := requestIDValidator(false)
	if err := validate(crewjam.Response{InResponseTo: "id-other"}, []string{"id-123"}); err == nil {
		t.Fatal("err = nil, want rejection")
	}
}

// U5: the hook rejects an empty InResponseTo when IdP-initiated is disabled.
func TestRequestIDValidatorRejectsUnsolicitedWhenDisabled(t *testing.T) {
	validate := requestIDValidator(false)
	err := validate(crewjam.Response{}, nil)
	if err == nil {
		t.Fatal("err = nil, want rejection")
	}
	if ReasonOf(err) != ReasonIDPInitiatedDisabled {
		t.Errorf("reason = %q, want %q", ReasonOf(err), ReasonIDPInitiatedDisabled)
	}
}

// U6: the hook accepts an empty InResponseTo only when IdP-initiated is on.
func TestRequestIDValidatorAcceptsUnsolicitedWhenEnabled(t *testing.T) {
	validate := requestIDValidator(true)
	if err := validate(crewjam.Response{}, nil); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	// A response that answers a request can never be replayed as unsolicited.
	if err := validate(crewjam.Response{InResponseTo: "id-123"}, nil); err == nil {
		t.Fatal("err = nil, want rejection")
	}
}

func testAssertion() *crewjam.Assertion {
	return &crewjam.Assertion{
		ID:           "id-assertion",
		IssueInstant: time.Now().UTC(),
		Version:      "2.0",
		Issuer:       crewjam.Issuer{Value: "https://idp.example.test/metadata"},
		Subject: &crewjam.Subject{
			NameID: &crewjam.NameID{Value: "user@example.test"},
			SubjectConfirmations: []crewjam.SubjectConfirmation{{
				Method: subjectConfirmationBearer,
				SubjectConfirmationData: &crewjam.SubjectConfirmationData{
					NotOnOrAfter: time.Now().UTC().Add(5 * time.Minute),
				},
			}},
		},
		AuthnStatements: []crewjam.AuthnStatement{{
			AuthnInstant: time.Now().UTC(),
			AuthnContext: crewjam.AuthnContext{
				AuthnContextClassRef: &crewjam.AuthnContextClassRef{
					Value: "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport",
				},
			},
		}},
	}
}

// U7: an assertion with Version != "2.0" is rejected.
func TestValidateAssertionRejectsWrongVersion(t *testing.T) {
	a := testAssertion()
	a.Version = "1.1"
	if err := validateAssertion(a, time.Now().UTC()); err == nil {
		t.Fatal("err = nil, want rejection")
	} else if ReasonOf(err) != ReasonVersion {
		t.Errorf("reason = %q, want %q", ReasonOf(err), ReasonVersion)
	}
}

// U8: an assertion with SubjectConfirmation/@Method != bearer is rejected.
func TestValidateAssertionRejectsNonBearerSubjectConfirmation(t *testing.T) {
	a := testAssertion()
	a.Subject.SubjectConfirmations[0].Method = "urn:oasis:names:tc:SAML:2.0:cm:holder-of-key"
	err := validateAssertion(a, time.Now().UTC())
	if err == nil {
		t.Fatal("err = nil, want rejection")
	}
	if ReasonOf(err) != ReasonSubjectConfirmation {
		t.Errorf("reason = %q, want %q", ReasonOf(err), ReasonSubjectConfirmation)
	}
}

// U9: an assertion with an expired AuthnStatement/@SessionNotOnOrAfter is rejected.
func TestValidateAssertionRejectsExpiredSession(t *testing.T) {
	a := testAssertion()
	expired := time.Now().UTC().Add(-time.Minute)
	a.AuthnStatements[0].SessionNotOnOrAfter = &expired
	err := validateAssertion(a, time.Now().UTC())
	if err == nil {
		t.Fatal("err = nil, want rejection")
	}
	if ReasonOf(err) != ReasonConditions {
		t.Errorf("reason = %q, want %q", ReasonOf(err), ReasonConditions)
	}
}

func classRef(a *crewjam.Assertion, value string) {
	a.AuthnStatements[0].AuthnContext.AuthnContextClassRef = &crewjam.AuthnContextClassRef{Value: value}
}

// U10: an unknown AuthnContextClassRef maps to AAL 1, never AAL 2.
func TestIdentityFromUnknownContextIsAAL1(t *testing.T) {
	a := testAssertion()
	classRef(a, "urn:example:unknown-context")
	id, err := IdentityFrom(a)
	if err != nil {
		t.Fatalf("IdentityFrom: %v", err)
	}
	if id.AAL != 1 {
		t.Errorf("AAL = %d, want 1", id.AAL)
	}
	if id.ACR != ACRAAL1 {
		t.Errorf("ACR = %q, want %q", id.ACR, ACRAAL1)
	}
}

// U11: a recognised MFA AuthnContextClassRef maps to AAL 2 and urn:asmita:aal2.
func TestIdentityFromMFAContextIsAAL2(t *testing.T) {
	a := testAssertion()
	classRef(a, "https://refeds.org/profile/mfa")
	id, err := IdentityFrom(a)
	if err != nil {
		t.Fatalf("IdentityFrom: %v", err)
	}
	if id.AAL != 2 {
		t.Errorf("AAL = %d, want 2", id.AAL)
	}
	if id.ACR != ACRAAL2 {
		t.Errorf("ACR = %q, want %q", id.ACR, ACRAAL2)
	}
	if len(id.AMR) != 1 || id.AMR[0] != "saml" {
		t.Errorf("AMR = %v, want [saml]", id.AMR)
	}
}

func attribute(name, friendly string, values ...string) crewjam.Attribute {
	attr := crewjam.Attribute{Name: name, FriendlyName: friendly}
	for _, v := range values {
		attr.Values = append(attr.Values, crewjam.AttributeValue{Value: v})
	}
	return attr
}

// U12: attribute mapping keys on Name; an attribute matched only by
// FriendlyName is not mapped.
func TestMapAttributesKeysOnNameOnly(t *testing.T) {
	statements := []crewjam.AttributeStatement{{Attributes: []crewjam.Attribute{
		attribute("urn:oid:0.9.2342.19200300.100.1.3", "mail", "user@example.test"),
	}}}
	out, err := mapAttributes(statements, map[string]string{"urn:oid:0.9.2342.19200300.100.1.3": "email"})
	if err != nil {
		t.Fatalf("mapAttributes: %v", err)
	}
	if got := out["email"]; len(got) != 1 || got[0] != "user@example.test" {
		t.Errorf("email = %v, want [user@example.test]", got)
	}
	// A mapping keyed on the friendly name must not match.
	_, err = mapAttributes(statements, map[string]string{"mail": "email"})
	if err == nil {
		t.Fatal("err = nil, want a missing-attribute rejection")
	}
}

// U13: a multi-valued attribute maps to every value.
func TestMapAttributesKeepsEveryValue(t *testing.T) {
	statements := []crewjam.AttributeStatement{{Attributes: []crewjam.Attribute{
		attribute("groups", "", "admin", "auditor"),
	}}}
	out, err := mapAttributes(statements, map[string]string{"groups": "groups"})
	if err != nil {
		t.Fatalf("mapAttributes: %v", err)
	}
	if len(out["groups"]) != 2 {
		t.Fatalf("groups = %v, want two values", out["groups"])
	}
}

// U14: an unmapped assertion attribute is ignored.
func TestMapAttributesIgnoresUnmapped(t *testing.T) {
	statements := []crewjam.AttributeStatement{{Attributes: []crewjam.Attribute{
		attribute("email", "", "user@example.test"),
		attribute("phone", "", "+15550100"),
	}}}
	out, err := mapAttributes(statements, map[string]string{"email": "email"})
	if err != nil {
		t.Fatalf("mapAttributes: %v", err)
	}
	if _, ok := out["phone"]; ok {
		t.Error("phone was mapped but is not in the mapping")
	}
	if len(out) != 1 {
		t.Errorf("mapped %d attributes, want 1", len(out))
	}
}

// U15: a required mapped attribute absent from the assertion fails the mapping.
func TestMapAttributesRejectsMissingRequired(t *testing.T) {
	statements := []crewjam.AttributeStatement{{Attributes: []crewjam.Attribute{
		attribute("email", "", "user@example.test"),
	}}}
	if _, err := mapAttributes(statements, map[string]string{"email": "email", "groups": "groups"}); err == nil {
		t.Fatal("err = nil, want rejection")
	}
}

// U17/U18: the relay-state handle is unique per tenant, opaque and
// high-entropy: not a UUID/row-ID-shaped string, no tenant or request id.
func TestNewRelayStateIsOpaqueAndUnique(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		handle, err := NewRelayState()
		if err != nil {
			t.Fatalf("NewRelayState: %v", err)
		}
		if seen[handle] {
			t.Fatalf("duplicate relay state %q", handle)
		}
		seen[handle] = true
		if len(handle) < 32 {
			t.Fatalf("relay state %q is too short to be high-entropy", handle)
		}
		if strings.Contains(handle, "tenant-abc-123") || strings.Contains(handle, "req-0000-1111") {
			t.Fatalf("relay state %q carries a tenant or request identifier", handle)
		}
		if _, err := uuid.Parse(handle); err == nil {
			t.Fatalf("relay state %q is uuid-shaped", handle)
		}
	}
}

// U19: the ValidateAudienceRestriction hook rejects an assertion whose
// Audience is not the tenant's SP entity ID.
func TestAudienceValidatorRejectsForeignAudience(t *testing.T) {
	validate := audienceValidator("https://idp.example.test/t/acme/saml/metadata")
	a := &crewjam.Assertion{Conditions: &crewjam.Conditions{
		AudienceRestrictions: []crewjam.AudienceRestriction{{Audience: crewjam.Audience{Value: "https://other.example.test"}}},
	}}
	err := validate(a)
	if err == nil {
		t.Fatal("err = nil, want rejection")
	}
	if ReasonOf(err) != ReasonAudience {
		t.Errorf("reason = %q, want %q", ReasonOf(err), ReasonAudience)
	}
}

// U20: the hook accepts an assertion whose Audience equals the SP entity ID.
func TestAudienceValidatorAcceptsOwnAudience(t *testing.T) {
	validate := audienceValidator("https://idp.example.test/t/acme/saml/metadata")
	a := &crewjam.Assertion{Conditions: &crewjam.Conditions{
		AudienceRestrictions: []crewjam.AudienceRestriction{{Audience: crewjam.Audience{Value: "https://idp.example.test/t/acme/saml/metadata"}}},
	}}
	if err := validate(a); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

// The per-tenant algorithm allow-list is enforced on the raw document (D7).
func TestCheckSignatureAlgorithms(t *testing.T) {
	doc := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ` +
		`xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` +
		`<ds:Signature><ds:SignedInfo><ds:SignatureMethod Algorithm="` + AlgRSASHA1 + `"/>` +
		`</ds:SignedInfo></ds:Signature></samlp:Response>`)
	if err := checkSignatureAlgorithms(doc, DefaultSignatureAlgorithms); err == nil {
		t.Fatal("err = nil, want sha-1 rejection")
	}
	if err := checkSignatureAlgorithms(doc, []string{AlgRSASHA1}); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	unsigned := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol"/>`)
	if err := checkSignatureAlgorithms(unsigned, DefaultSignatureAlgorithms); err == nil {
		t.Fatal("err = nil, want an unsigned-response rejection")
	}
}

// A SHA-1 **digest** is a SHA-1 use: it is rejected unless the tenant opted
// into SHA-1 (D7). The signature method alone does not decide it.
func TestCheckSignatureAlgorithmsRejectsSHA1Digest(t *testing.T) {
	doc := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ` +
		`xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` +
		`<ds:Signature><ds:SignedInfo><ds:SignatureMethod Algorithm="` + AlgRSASHA256 + `"/>` +
		`<ds:Reference><ds:DigestMethod Algorithm="` + AlgDigestSHA1 + `"/></ds:Reference>` +
		`</ds:SignedInfo></ds:Signature></samlp:Response>`)
	if err := checkSignatureAlgorithms(doc, DefaultSignatureAlgorithms); err == nil {
		t.Fatal("err = nil, want a sha-1 digest rejection")
	}
	if err := checkSignatureAlgorithms(doc, []string{AlgRSASHA256, AlgRSASHA1}); err != nil {
		t.Fatalf("err = %v, want nil (the tenant opted into sha-1)", err)
	}
	secure := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ` +
		`xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` +
		`<ds:Signature><ds:SignedInfo><ds:SignatureMethod Algorithm="` + AlgRSASHA256 + `"/>` +
		`<ds:Reference><ds:DigestMethod Algorithm="` + AlgDigestSHA256 + `"/></ds:Reference>` +
		`</ds:SignedInfo></ds:Signature></samlp:Response>`)
	if err := checkSignatureAlgorithms(secure, DefaultSignatureAlgorithms); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	unknown := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ` +
		`xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` +
		`<ds:Signature><ds:SignedInfo><ds:SignatureMethod Algorithm="` + AlgRSASHA256 + `"/>` +
		`<ds:Reference><ds:DigestMethod Algorithm="http://example.test/unknown"/></ds:Reference>` +
		`</ds:SignedInfo></ds:Signature></samlp:Response>`)
	if err := checkSignatureAlgorithms(unknown, DefaultSignatureAlgorithms); err == nil {
		t.Fatal("err = nil, want an unknown-digest rejection")
	}
}

// The Destination check accepts what the library accepts (the request URL or
// the ACS URL) and rejects anything else with a classified reason.
func TestCheckResponseDestination(t *testing.T) {
	doc := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ` +
		`Destination="https://sp.test/t/acme/saml/acs"/>`)
	if err := checkResponseDestination(doc, "https://sp.test/t/acme/saml/acs", "/saml/acs"); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if err := checkResponseDestination(doc, "https://sp.test/t/acme/saml/acs", "https://sp.test/t/acme/saml/acs"); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	err := checkResponseDestination(doc, "https://sp.test/t/other/saml/acs", "/saml/acs")
	if err == nil {
		t.Fatal("err = nil, want a destination rejection")
	}
	if got := ReasonOf(err); got != ReasonDestination {
		t.Fatalf("reason = %q, want %q", got, ReasonDestination)
	}
	noDestination := []byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol"/>`)
	if err := checkResponseDestination(noDestination, "https://sp.test/t/acme/saml/acs", "/saml/acs"); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

// The rate limiter's table is bounded: an attacker-controlled key space must
// not grow the map without limit.
func TestRateLimiterTableIsBounded(t *testing.T) {
	l := NewRateLimiter(10, time.Minute)
	for i := 0; i < maxLimiterKeys*2; i++ {
		l.Allow("key-" + strconv.Itoa(i))
	}
	if got := len(l.seen); got > maxLimiterKeys {
		t.Fatalf("table holds %d keys, want at most %d", got, maxLimiterKeys)
	}
}

// Two assertion names may map to one directory attribute; each of them is
// required on its own (a partial profile is never authenticated).
func TestMapAttributesRequiresEachMappedName(t *testing.T) {
	stmts := []crewjam.AttributeStatement{{
		Attributes: []crewjam.Attribute{{
			Name:   "email",
			Values: []crewjam.AttributeValue{{Type: "xs:string", Value: "a@b.c"}},
		}},
	}}
	_, err := mapAttributes(stmts, map[string]string{"email": "mail", "alt_email": "mail"})
	if err == nil {
		t.Fatal("err = nil, want the absent mapped attribute to be rejected")
	}
	if got := ReasonOf(err); got != ReasonAssertion {
		t.Fatalf("reason = %q, want %q", got, ReasonAssertion)
	}
}

// The structural pre-check rejects an assertion that is missing an element
// the library dereferences without a nil check (D6, §5.8). The lookup is
// namespace-agnostic: any prefix for the SAML vocabulary is accepted.
func TestCheckAssertionStructure(t *testing.T) {
	const head = `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ` +
		`xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ` +
		`xmlns:saml2="urn:oasis:names:tc:SAML:2.0:assertion">` +
		`<saml2:Assertion Version="2.0" ID="_a1" IssueInstant="2026-01-01T00:00:00Z">`
	const tail = `</saml2:Assertion></samlp:Response>`
	const issuer = `<saml2:Issuer>https://idp.example.test</saml2:Issuer>`
	const conditions = `<saml2:Conditions NotBefore="2026-01-01T00:00:00Z" NotOnOrAfter="2026-01-02T00:00:00Z"/>`
	const subject = `<saml2:Subject><saml2:NameID>alice@example.com</saml2:NameID>` +
		`<saml2:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer">` +
		`<saml2:SubjectConfirmationData NotOnOrAfter="2026-01-02T00:00:00Z"/>` +
		`</saml2:SubjectConfirmation></saml2:Subject>`

	cases := []struct {
		name string
		body string
		want Reason
	}{
		{"complete", issuer + conditions + subject, ""},
		{"no issuer", conditions + subject, ReasonIssuer},
		{"no conditions", issuer + subject, ReasonConditions},
		{"no subject", issuer + conditions, ReasonSubjectConfirmation},
		{"no confirmation", issuer + conditions + `<saml2:Subject><saml2:NameID>a@b.c</saml2:NameID></saml2:Subject>`, ReasonSubjectConfirmation},
		{"no confirmation data", issuer + conditions + `<saml2:Subject><saml2:SubjectConfirmation Method="m"/></saml2:Subject>`, ReasonSubjectConfirmation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkAssertionStructure([]byte(head + tc.body + tail))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("err = nil, want %q", tc.want)
			}
			if got := ReasonOf(err); got != tc.want {
				t.Fatalf("reason = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("no assertion", func(t *testing.T) {
		err := checkAssertionStructure([]byte(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol"/>`))
		if err == nil {
			t.Fatal("err = nil, want a rejection")
		}
		if got := ReasonOf(err); got != ReasonMalformed {
			t.Fatalf("reason = %q, want %q", got, ReasonMalformed)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		if err := checkAssertionStructure([]byte("not xml")); err == nil {
			t.Fatal("err = nil, want a rejection")
		}
	})
}

// U21 (§5.8): an oversized ACS body is rejected with 413 before it is parsed.
func TestACSRejectsOversizedBody(t *testing.T) {
	h := NewHandler(Deps{})
	ctx := issuer.WithTenant(context.Background(), tenancy.Tenant{ID: "acme", Region: "eu"}, "acme")
	req := httptest.NewRequest(http.MethodPost, "/saml/acs",
		strings.NewReader("SAMLResponse="+strings.Repeat("A", maxACSBody+16)))
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
}
