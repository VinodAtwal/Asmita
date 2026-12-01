//go:build integration

package saml_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	crewjam "github.com/crewjam/saml"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/saml"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

const (
	samlTestSlug      = "acme"
	samlIssuerBase    = "https://asmita.test"
	samlIDPEntity     = "https://idp.test/metadata"
	samlIDPSSO        = "https://idp.test/sso"
	samlTestSubject   = "alice@example.com"
	samlTestPrincipal = "user-123"
)

func samlIntegrationEnabled(t *testing.T) string {
	t.Helper()
	// The repo-wide pattern: skip only when there is no database to talk to.
	// CI runs `make test-integration` against a Postgres service, so these
	// proofs must run there — the SAML IdP fixture is fully in-process.
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type idpFixture struct {
	key     *rsa.PrivateKey
	cert    *x509.Certificate
	certPEM string
	entity  string
	ssoURL  string
}

func newIDPFixture(t *testing.T) *idpFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("idp key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "idp.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("idp cert: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse idp cert: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return &idpFixture{key: key, cert: cert, certPEM: string(pemBytes), entity: samlIDPEntity, ssoURL: samlIDPSSO}
}

func mustURL(t *testing.T, s string) url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("url parse: %v", err)
	}
	return *u
}

// respOpt mutates the assertion before it is signed. It is the seam for the
// malformed-document proofs: a document that is correctly signed but omits an
// element the library dereferences without a nil check (D6, §5.8).
type respOpt func(*crewjam.Assertion)

// omitConditions drops the Conditions element (a nil-pointer hazard in the
// library's own assertion validation).
func omitConditions() respOpt { return func(a *crewjam.Assertion) { a.Conditions = nil } }

// omitSubject drops the Subject element (a nil-pointer hazard).
func omitSubject() respOpt { return func(a *crewjam.Assertion) { a.Subject = nil } }

// omitConfirmationData drops SubjectConfirmationData (a nil-pointer hazard).
func omitConfirmationData() respOpt {
	return func(a *crewjam.Assertion) {
		if a.Subject != nil && len(a.Subject.SubjectConfirmations) > 0 {
			a.Subject.SubjectConfirmations[0].SubjectConfirmationData = nil
		}
	}
}

func (f *idpFixture) signedResponse(t *testing.T, acsURL, audience string, inResponseTo string, ctxClass string, nameID string, sessionNotOnOrAfter *time.Time, attrs map[string][]string, signWith *rsa.PrivateKey, opts ...respOpt) string {
	t.Helper()
	now := time.Now().UTC()
	notOnOrAfter := now.Add(5 * time.Minute)
	signKey := f.key
	if signWith != nil {
		signKey = signWith
	}
	var sessionNOA *time.Time
	if sessionNotOnOrAfter != nil {
		v := sessionNotOnOrAfter.UTC()
		sessionNOA = &v
	}
	assertion := crewjam.Assertion{
		ID:           "_" + uuid.NewString(),
		IssueInstant: now,
		Version:      "2.0",
		Issuer:       crewjam.Issuer{Format: "urn:oasis:names:tc:SAML:2.0:nameid-format:entity", Value: f.entity},
		Subject: &crewjam.Subject{
			NameID: &crewjam.NameID{Format: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", Value: nameID},
			SubjectConfirmations: []crewjam.SubjectConfirmation{{
				Method: "urn:oasis:names:tc:SAML:2.0:cm:bearer",
				SubjectConfirmationData: &crewjam.SubjectConfirmationData{
					NotOnOrAfter: notOnOrAfter,
					Recipient:    acsURL,
					InResponseTo: inResponseTo,
				},
			}},
		},
		Conditions: &crewjam.Conditions{
			NotBefore:    now.Add(-time.Minute),
			NotOnOrAfter: notOnOrAfter,
			AudienceRestrictions: []crewjam.AudienceRestriction{
				{Audience: crewjam.Audience{Value: audience}},
			},
		},
		AuthnStatements: []crewjam.AuthnStatement{{
			AuthnInstant:        now,
			SessionIndex:        "_" + uuid.NewString(),
			SessionNotOnOrAfter: sessionNOA,
			AuthnContext: crewjam.AuthnContext{
				AuthnContextClassRef: &crewjam.AuthnContextClassRef{Value: ctxClass},
			},
		}},
	}
	if len(attrs) > 0 {
		as := crewjam.AttributeStatement{}
		for name, values := range attrs {
			attr := crewjam.Attribute{Name: name}
			for _, v := range values {
				attr.Values = append(attr.Values, crewjam.AttributeValue{Type: "xs:string", Value: v})
			}
			as.Attributes = append(as.Attributes, attr)
		}
		assertion.AttributeStatements = append(assertion.AttributeStatements, as)
	}
	for _, opt := range opts {
		opt(&assertion)
	}

	assertionEl := assertion.Element()
	signCtx, err := dsig.NewSigningContext(signKey, [][]byte{f.cert.Raw})
	if err != nil {
		t.Fatalf("signing context: %v", err)
	}
	// Exclusive canonicalisation (exc-c14n) is what real IdPs emit for an
	// assertion signature: the canonical form depends only on the visibly
	// utilised prefixes, so it survives being embedded in the Response.
	signCtx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	signedEl, err := signCtx.SignEnveloped(assertionEl)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	sigEl := signedEl.Child[len(signedEl.Child)-1]
	assertion.Signature = sigEl.(*etree.Element)
	finalAssertionEl := assertion.Element()

	respEl := etree.NewElement("samlp:Response")
	respEl.CreateAttr("xmlns:saml", "urn:oasis:names:tc:SAML:2.0:assertion")
	respEl.CreateAttr("xmlns:samlp", "urn:oasis:names:tc:SAML:2.0:protocol")
	respEl.CreateAttr("xmlns:xs", "http://www.w3.org/2001/XMLSchema")
	respEl.CreateAttr("ID", "_"+uuid.NewString())
	respEl.CreateAttr("Version", "2.0")
	respEl.CreateAttr("IssueInstant", now.Format(time.RFC3339))
	respEl.CreateAttr("Destination", acsURL)
	if inResponseTo != "" {
		respEl.CreateAttr("InResponseTo", inResponseTo)
	}
	respIssuer := crewjam.Issuer{Value: f.entity}
	respEl.AddChild(respIssuer.Element())
	respStatus := crewjam.Status{StatusCode: crewjam.StatusCode{Value: crewjam.StatusSuccess}}
	respEl.AddChild(respStatus.Element())
	respEl.AddChild(finalAssertionEl)

	doc := etree.NewDocument()
	doc.SetRoot(respEl)
	rawXML, err := doc.WriteToBytes()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return base64.StdEncoding.EncodeToString(rawXML)
}

// authCall is one recorded call of the session-completion seam.
type authCall struct {
	authRequestID string
	subject       string
	amr           []string
	acr           string
	aal           int
	authTime      time.Time
}

// recordingAuthorizer records the arguments AND delegates to the REAL
// `opstorage.SetAuthRequestAuthorized` seam (D031 D15). The SP-initiated path
// must complete a session through that seam — "one session path, not two" —
// so the proof has to exercise it, not a test double: the session row the
// test then reads was written by the production code path.
type recordingAuthorizer struct {
	real  *opstorage.Storage
	calls []authCall
}

func (a *recordingAuthorizer) SetAuthRequestAuthorized(ctx context.Context, t tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) (session.Session, error) {
	cp := make([]string, len(amr))
	copy(cp, amr)
	a.calls = append(a.calls, authCall{authRequestID: id, subject: subject, amr: cp, acr: acr, aal: aal, authTime: authTime})
	return a.real.SetAuthRequestAuthorized(ctx, t, id, subject, amr, acr, aal, authTime, device)
}

type fakeSubjects struct {
	byNameID map[string]string
}

func (f *fakeSubjects) ResolveSubject(ctx context.Context, t tenancy.Tenant, nameID string) (string, error) {
	if f == nil {
		return "", contract.ErrUnknownSubject
	}
	s, ok := f.byNameID[nameID]
	if !ok {
		return "", contract.ErrUnknownSubject
	}
	return s, nil
}

type samlEnv struct {
	tenant   tenancy.Tenant
	tenantP  *pgxpool.Pool
	sysP     *pgxpool.Pool
	owner    *pgxpool.Pool
	audit    *auditstore.Store
	store    *saml.PostgresIDPStore
	tracker  *opstorage.PostgresTracker
	handler  http.Handler
	resolver *issuer.Resolver
	idp      *idpFixture
	auth     *recordingAuthorizer
	subjects *fakeSubjects
	master   keystore.MasterKey
}

// failingAudit is an audit recorder that always fails. It is the injection
// point for the transaction-atomicity proofs (D031 I8/I13): the row that fails
// decides whether the whole IdP-initiated transaction rolls back.
type failingAudit struct{ err error }

func (f failingAudit) RecordAudit(ctx context.Context, tx pgx.Tx, e auditcontract.Entry) error {
	return f.err
}

// samlEnvOpts tunes the environment for a specific proof.
type samlEnvOpts struct {
	// failSAMLAudit makes the handler's own audit write fail — the LAST
	// statement of the IdP-initiated transaction.
	failSAMLAudit bool
	// failSessionAudit makes the session store's audit write fail — the
	// MIDDLE statement of the same transaction.
	failSessionAudit bool
}

func newSAMLEnv(t *testing.T) *samlEnv {
	t.Helper()
	return newSAMLEnvWith(t, samlEnvOpts{})
}

func newSAMLEnvWith(t *testing.T, opts samlEnvOpts) *samlEnv {
	t.Helper()
	dsn := samlIntegrationEnabled(t)
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenantP, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sysP, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		tenantP.Close()
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(func() { tenantP.Close(); sysP.Close(); owner.Close() })

	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	var master keystore.MasterKey
	copy(master[:], []byte("0123456789abcdef0123456789abcdef"))
	// The tenant's OIDC key keeps the platform default (EdDSA) and the SAML SP
	// has its OWN RSA key (D031 D13 as amended 2026-10-22) — the two
	// lifecycles are independent, which this env proves by construction.
	if _, err := keystore.Generate(ctx, sysP, tenant, master, "EdDSA"); err != nil {
		t.Fatalf("keystore generate: %v", err)
	}
	if _, err := keystore.EnsureSAMLKey(ctx, sysP, tenant, master); err != nil {
		t.Fatalf("sp key generate: %v", err)
	}

	resolver, err := issuer.New(samlIssuerBase, "path", false)
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	idp := newIDPFixture(t)
	audit := auditstore.NewStore(tenantP)
	store := saml.NewPostgresIDPStore(tenantP, audit, nil)
	if err := store.Upsert(issuer.WithTenant(ctx, tenant, samlTestSlug), tenant, &saml.IDPConfig{
		EntityID:            idp.entity,
		SSOURL:              idp.ssoURL,
		CertificatePEM:      idp.certPEM,
		Enabled:             true,
		SignatureAlgorithms: []string{"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"},
		AttributeMapping:    map[string]string{"email": "email"},
	}); err != nil {
		t.Fatalf("idp upsert: %v", err)
	}

	tracker := opstorage.NewPostgresTracker(opstorage.Deps{Pool: tenantP, Audit: audit})
	subjs := &fakeSubjects{byNameID: map[string]string{samlTestSubject: samlTestPrincipal}}

	// The handler's audit seam (the authn.saml.* rows) and the session
	// store's audit seam (the authn.session.created row) are separate
	// recorders so a failure can be injected at either point of the one
	// IdP-initiated transaction.
	samlAudit := auditcontract.AuditRecorder(audit)
	if opts.failSAMLAudit {
		samlAudit = failingAudit{err: errors.New("saml audit write failed (test)")}
	}
	sessionAudit := auditcontract.AuditRecorder(audit)
	if opts.failSessionAudit {
		sessionAudit = failingAudit{err: errors.New("session audit write failed (test)")}
	}
	// 034a §3.3: the env runs the REAL outbox posture — both the session store
	// (session.created) and the storage (login.succeeded) append their facts in
	// the same tx as their audit rows (034b §4 I5/I6 assert the pairs).
	fact := outbox.NewStore(sysP)
	sessStore := session.New(tenantP, sessionAudit, nil, nil, fact)

	// The SP-initiated path completes through the REAL OIDC seam; the
	// recording wrapper only observes the arguments.
	auth := &recordingAuthorizer{real: opstorage.New(opstorage.Config{
		Master:          master,
		Login:           func(string, string) string { return "/login" },
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: time.Hour,
	}, opstorage.Deps{
		Pool:     tenantP,
		Audit:    audit,
		Outbox:   fact,
		Sessions: sessStore,
	})}

	h := saml.NewHandler(saml.Deps{
		Store:    store,
		Tracker:  tracker,
		Builder:  saml.NewBuilder(resolver, tenantP, master),
		Auth:     auth,
		Sessions: sessStore,
		Subjects: subjs,
		Audit:    samlAudit,
		Pool:     tenantP,
		Callback: func(context.Context, string) string { return "/oidc/callback" },
	})

	return &samlEnv{
		tenant: tenant, tenantP: tenantP, sysP: sysP, owner: owner, audit: audit,
		store: store, tracker: tracker, handler: h, resolver: resolver, idp: idp,
		auth: auth, subjects: subjs, master: master,
	}
}

func (e *samlEnv) withTenant(r *http.Request) *http.Request {
	ctx := issuer.WithTenant(r.Context(), e.tenant, samlTestSlug)
	return r.WithContext(ctx)
}

// idpConfig is the tenant's IdP registration against the test fixture IdP.
func (e *samlEnv) idpConfig(idpInitiated bool) *saml.IDPConfig {
	return &saml.IDPConfig{
		EntityID:            e.idp.entity,
		SSOURL:              e.idp.ssoURL,
		CertificatePEM:      e.idp.certPEM,
		Enabled:             true,
		IdPInitiatedEnabled: idpInitiated,
		SignatureAlgorithms: []string{"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"},
		AttributeMapping:    map[string]string{"email": "email"},
	}
}

func (e *samlEnv) createAuthRequest(t *testing.T, ctx context.Context) string {
	t.Helper()
	tx, err := tenancy.Begin(ctx, e.tenantP, e.tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	id := "_" + uuid.NewString()
	clientID := "_" + uuid.NewString()
	redirect := "https://client.test/callback"
	_, err = tx.Exec(ctx, `INSERT INTO authn.auth_requests
		(tenant_id, region, id, client_id, response_type, redirect_uri, state, nonce, scopes, expires_at)
		VALUES ($1,$2,$3,$4,'code',$5,'s','n','{}', now() + interval '10 minutes')`,
		e.tenant.ID, e.tenant.Region, id, clientID, redirect)
	if err != nil {
		t.Fatalf("insert auth request: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return id
}

func (e *samlEnv) countAudit(t *testing.T, ctx context.Context, action string) int {
	t.Helper()
	var c int
	err := e.owner.QueryRow(ctx, `SELECT count(*) FROM audit.audit_log WHERE action = $1 AND tenant_id = $2`, action, e.tenant.ID).Scan(&c)
	if err != nil {
		t.Fatalf("count audit: %v", err)
	}
	return c
}

func (e *samlEnv) countSessions(t *testing.T, ctx context.Context) int {
	t.Helper()
	var c int
	err := e.sysP.QueryRow(ctx, `SELECT count(*) FROM authn.sessions WHERE tenant_id = $1`, e.tenant.ID).Scan(&c)
	if err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	return c
}

func (e *samlEnv) getAuthRequest(t *testing.T, ctx context.Context, id string) (string, string, string) {
	t.Helper()
	var samlID, relay, issuer string
	err := e.sysP.QueryRow(ctx, `SELECT coalesce(saml_request_id,''), coalesce(saml_relay_state,''), coalesce(saml_issuer,'') FROM authn.auth_requests WHERE tenant_id = $1 AND id = $2`, e.tenant.ID, id).Scan(&samlID, &relay, &issuer)
	if err != nil {
		t.Fatalf("get auth request: %v", err)
	}
	return samlID, relay, issuer
}

func TestI1_Metadata(t *testing.T) {
	e := newSAMLEnv(t)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	req := httptest.NewRequest(http.MethodGet, urls.Metadata, nil)
	req = e.withTenant(req)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "samlmetadata") {
		t.Fatalf("content-type %q", ct)
	}
	if !strings.Contains(rec.Body.String(), urls.EntityID) {
		t.Fatalf("metadata missing entity id")
	}
	if !strings.Contains(rec.Body.String(), urls.ACS) {
		t.Fatalf("metadata missing acs")
	}
	// The SP must publish its signing certificate — the IdP administrator
	// needs it to validate our signed AuthnRequests (§6.2 I1).
	material, err := keystore.ActiveSigningMaterial(context.Background(), e.tenantP, e.tenant, e.master)
	if err != nil {
		t.Fatalf("signing material: %v", err)
	}
	if material.Cert == nil {
		t.Fatal("tenant has no sp certificate")
	}
	certB64 := base64.StdEncoding.EncodeToString(material.Cert.Raw)
	if !strings.Contains(rec.Body.String(), certB64) {
		t.Fatalf("metadata missing the signing certificate")
	}
}

func TestI2_LoginRedirect(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	arID := e.createAuthRequest(t, ctx)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	req := httptest.NewRequest(http.MethodGet, urls.EntityID[:len(urls.EntityID)-len("/saml/metadata")]+"/saml/login?authRequestID="+arID, nil)
	req = e.withTenant(req)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, samlIDPSSO) {
		t.Fatalf("location %q", loc)
	}
	if !strings.Contains(loc, "SAMLRequest=") {
		t.Fatalf("missing SAMLRequest: %q", loc)
	}
	if !strings.Contains(loc, "RelayState=") {
		t.Fatalf("missing RelayState: %q", loc)
	}
	samlID, relay, issuer := e.getAuthRequest(t, ctx, arID)
	if samlID == "" || relay == "" || issuer != samlIDPEntity {
		t.Fatalf("tracking not written: saml=%q relay=%q issuer=%q", samlID, relay, issuer)
	}
	_ = e.countAudit
}

func TestI4_ACSSuccessSPInitiated(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	arID := e.createAuthRequest(t, ctx)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	loginReq := httptest.NewRequest(http.MethodGet, urls.EntityID[:len(urls.EntityID)-len("/saml/metadata")]+"/saml/login?authRequestID="+arID, nil)
	loginReq = e.withTenant(loginReq)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, loginReq)
	if rec.Code != http.StatusFound {
		t.Fatalf("login status %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	parsed, _ := url.Parse(loc)
	relay := parsed.Query().Get("RelayState")
	samlReqID, _, _ := e.getAuthRequest(t, ctx, arID)
	if samlReqID == "" || relay == "" {
		t.Fatalf("missing tracking")
	}

	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, samlReqID, "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp) + "&RelayState=" + url.QueryEscape(relay))
	req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec2 := httptest.NewRecorder()
	e.handler.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusFound {
		t.Fatalf("acs status %d: %s", rec2.Code, rec2.Body.String())
	}
	if len(e.auth.calls) != 1 {
		t.Fatalf("authorizer calls %d", len(e.auth.calls))
	}
	call := e.auth.calls[0]
	if call.authRequestID != arID {
		t.Fatalf("auth request id %q", call.authRequestID)
	}
	if call.subject != samlTestPrincipal {
		t.Fatalf("subject %q", call.subject)
	}
	if len(call.amr) != 1 || call.amr[0] != "saml" {
		t.Fatalf("amr %#v", call.amr)
	}
	if call.aal != 1 {
		t.Fatalf("aal %d", call.aal)
	}
	// The seam that was called is the real one, so the session row exists:
	// "one session path, not two" (§6.2 I4 — "completes a session").
	if e.countSessions(t, ctx) != 1 {
		t.Fatalf("sessions %d", e.countSessions(t, ctx))
	}
	var (
		amr     []string
		aal     int
		acr     string
		subject string
	)
	if err := e.sysP.QueryRow(ctx, `SELECT amr, aal, acr, subject FROM authn.sessions WHERE tenant_id = $1`, e.tenant.ID).Scan(&amr, &aal, &acr, &subject); err != nil {
		t.Fatalf("read session: %v", err)
	}
	if subject != samlTestPrincipal {
		t.Fatalf("session subject %q", subject)
	}
	if len(amr) != 1 || amr[0] != "saml" {
		t.Fatalf("session amr %#v", amr)
	}
	if aal != 1 {
		t.Fatalf("session aal %d", aal)
	}
	if acr != "urn:asmita:aal1" {
		t.Fatalf("session acr %q", acr)
	}
	// 034b §4 I5/I6 — SAML leg: the ACS funnels through the real
	// SetAuthRequestAuthorized, so exactly one authn.login.succeeded row with
	// its audit twin exists, and the session.created payload carries the same
	// pair value as the session row.
	if n := e.countAudit(t, ctx, "authn.login.succeeded"); n != 1 {
		t.Fatalf("authn.login.succeeded rows = %d, want 1", n)
	}
	var pairs int
	if err := e.owner.QueryRow(ctx,
		`SELECT count(*) FROM authn.outbox o
		   JOIN audit.audit_log a ON a.id = o.event_id
		  WHERE o.tenant_id = $1 AND o.subject = 'authn.v1.login.succeeded'`,
		e.tenant.ID).Scan(&pairs); err != nil {
		t.Fatalf("pair count: %v", err)
	}
	if pairs != 1 {
		t.Fatalf("paired facts = %d, want 1", pairs)
	}
	var createdACR string
	if err := e.sysP.QueryRow(ctx,
		`SELECT payload->>'acr' FROM authn.outbox
		  WHERE tenant_id = $1 AND subject = 'authn.v1.session.created'`,
		e.tenant.ID).Scan(&createdACR); err != nil {
		t.Fatalf("read session.created acr: %v", err)
	}
	if createdACR != acr {
		t.Fatalf("session.created acr %q, want the session's %q", createdACR, acr)
	}
	// 033 I21b/D21: the ACS is a completion site, so the response mints the
	// browser-session cookie (no Max-Age — remember exists only on A2).
	assertSessionCookie(t, rec2)
}

// assertSessionCookie checks the 033 D2/D21 cookie shape on a completion
// response. The name is mode-dependent (path prefix ⇒ plain, host mode ⇒
// __Host-), so it matches either; the env runs secure (Insecure unset).
func assertSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	raw := strings.Join(rec.Header().Values("Set-Cookie"), "\n")
	var found *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == session.CookieName || c.Name == session.CookieNameHostPref {
			found = c
			break
		}
	}
	if found == nil {
		t.Fatalf("no session cookie in %q", raw)
	}
	if found.Value == "" {
		t.Fatalf("empty session cookie value in %q", raw)
	}
	if !found.Secure {
		t.Fatalf("cookie not Secure (Insecure unset ⇒ !Insecure): %q", raw)
	}
	if !found.HttpOnly {
		t.Fatalf("cookie not HttpOnly: %q", raw)
	}
	if found.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie SameSite %v, want Lax: %q", found.SameSite, raw)
	}
	if found.MaxAge != 0 || strings.Contains(raw, "Max-Age") {
		t.Fatalf("completion cookie must be a browser-session cookie: %q", raw)
	}
}

func TestI5_BadSignature(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	arID := e.createAuthRequest(t, ctx)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	loginReq := httptest.NewRequest(http.MethodGet, urls.EntityID[:len(urls.EntityID)-len("/saml/metadata")]+"/saml/login?authRequestID="+arID, nil)
	loginReq = e.withTenant(loginReq)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, loginReq)
	loc := rec.Header().Get("Location")
	parsed, _ := url.Parse(loc)
	relay := parsed.Query().Get("RelayState")
	samlReqID, _, _ := e.getAuthRequest(t, ctx, arID)
	badKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	badCert := e.idp.cert
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, samlReqID, "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, nil, badKey)
	body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp) + "&RelayState=" + url.QueryEscape(relay))
	req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec2 := httptest.NewRecorder()
	e.handler.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", rec2.Code, rec2.Body.String())
	}
	if len(e.auth.calls) != 0 {
		t.Fatalf("authorizer should not be called")
	}
	if e.countAudit(t, ctx, saml.ActionLoginFailed) == 0 {
		t.Fatalf("missing failure audit")
	}
	_ = badCert
}

func TestI6_Replay(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	arID := e.createAuthRequest(t, ctx)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	loginReq := httptest.NewRequest(http.MethodGet, urls.EntityID[:len(urls.EntityID)-len("/saml/metadata")]+"/saml/login?authRequestID="+arID, nil)
	loginReq = e.withTenant(loginReq)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, loginReq)
	loc := rec.Header().Get("Location")
	parsed, _ := url.Parse(loc)
	relay := parsed.Query().Get("RelayState")
	samlReqID, _, _ := e.getAuthRequest(t, ctx, arID)
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, samlReqID, "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp) + "&RelayState=" + url.QueryEscape(relay))
	req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec2 := httptest.NewRecorder()
	e.handler.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusFound {
		t.Fatalf("first status %d", rec2.Code)
	}
	req2 := httptest.NewRequest(http.MethodPost, urls.ACS, strings.NewReader("SAMLResponse="+url.QueryEscape(resp)+"&RelayState="+url.QueryEscape(relay)))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req2 = e.withTenant(req2)
	rec3 := httptest.NewRecorder()
	e.handler.ServeHTTP(rec3, req2)
	if rec3.Code != http.StatusBadRequest {
		t.Fatalf("second status %d", rec3.Code)
	}
	if len(e.auth.calls) != 1 {
		t.Fatalf("authorizer calls %d", len(e.auth.calls))
	}
	if e.countAudit(t, ctx, saml.ActionRelayStateReplayed) == 0 {
		t.Fatalf("missing replay audit")
	}
	// T5 (034b §3.2 ⚠️ row, Q-B10=a): the replayed row carries the explicit
	// override — `replayed` alone derives Success, but this write is a denial.
	var raw []byte
	if err := e.owner.QueryRow(ctx,
		`SELECT payload FROM audit.audit_log
		 WHERE tenant_id = $1 AND action = $2 ORDER BY occurred_at DESC LIMIT 1`,
		e.tenant.ID, saml.ActionRelayStateReplayed).Scan(&raw); err != nil {
		t.Fatalf("read replay payload: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode replay payload: %v", err)
	}
	if payload["outcome"] != "denied" {
		t.Errorf("outcome = %v, want \"denied\"", payload["outcome"])
	}
}

func TestI7_CrossTenant(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	arID := e.createAuthRequest(t, ctx)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	loginReq := httptest.NewRequest(http.MethodGet, urls.EntityID[:len(urls.EntityID)-len("/saml/metadata")]+"/saml/login?authRequestID="+arID, nil)
	loginReq = e.withTenant(loginReq)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, loginReq)
	loc := rec.Header().Get("Location")
	parsed, _ := url.Parse(loc)
	relay := parsed.Query().Get("RelayState")
	samlReqID, _, _ := e.getAuthRequest(t, ctx, arID)
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, samlReqID, "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp) + "&RelayState=" + url.QueryEscape(relay))
	req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(issuer.WithTenant(req.Context(), tenancy.Tenant{ID: uuid.NewString(), Region: "local"}, "other"))
	rec2 := httptest.NewRecorder()
	e.handler.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec2.Code)
	}
}

func TestI9_IdPInitiatedEnabled(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	cfg := &saml.IDPConfig{
		EntityID:            e.idp.entity,
		SSOURL:              e.idp.ssoURL,
		CertificatePEM:      e.idp.certPEM,
		Enabled:             true,
		IdPInitiatedEnabled: true,
		SignatureAlgorithms: []string{"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"},
		AttributeMapping:    map[string]string{"email": "email"},
	}
	if err := e.store.Upsert(ctx, e.tenant, cfg); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, "", "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp))
	req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/" {
		t.Fatalf("location %q", rec.Header().Get("Location"))
	}
	if e.countSessions(t, ctx) == 0 {
		t.Fatalf("no session created")
	}
	if e.countAudit(t, ctx, saml.ActionLoginSucceeded) == 0 {
		t.Fatalf("missing success audit")
	}
	// 033 I21c/D21: the IdP-initiated ACS mints the same browser-session cookie.
	assertSessionCookie(t, rec)
}

// TestI8_SessionTxAtomicity proves the IdP-initiated transaction is atomic:
// when the authn.saml.login_succeeded row (the LAST statement) cannot be
// written, the session row written in the SAME transaction is rolled back
// with it. A half-written login must not exist.
func TestI8_SessionTxAtomicity(t *testing.T) {
	e := newSAMLEnvWith(t, samlEnvOpts{failSAMLAudit: true})
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	if err := e.store.Upsert(ctx, e.tenant, e.idpConfig(true)); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, "", "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	req := httptest.NewRequest(http.MethodPost, urls.ACS, strings.NewReader("SAMLResponse="+url.QueryEscape(resp)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if n := e.countSessions(t, ctx); n != 0 {
		t.Fatalf("session rows %d: the session survived the rolled-back transaction", n)
	}
	if n := e.countAudit(t, ctx, saml.ActionLoginSucceeded); n != 0 {
		t.Fatalf("login_succeeded rows %d: the audit row survived the rolled-back transaction", n)
	}
}

// TestI13_IdPInitiatedOneTx proves the IdP-initiated login writes the session
// row, its authn.session.created audit row and the authn.saml.login_succeeded
// row in ONE transaction: a failure in the middle (the session store's audit
// write) leaves none of the three behind.
func TestI13_IdPInitiatedOneTx(t *testing.T) {
	e := newSAMLEnvWith(t, samlEnvOpts{failSessionAudit: true})
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	if err := e.store.Upsert(ctx, e.tenant, e.idpConfig(true)); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, "", "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	req := httptest.NewRequest(http.MethodPost, urls.ACS, strings.NewReader("SAMLResponse="+url.QueryEscape(resp)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if n := e.countSessions(t, ctx); n != 0 {
		t.Fatalf("session rows %d: the session survived the rolled-back transaction", n)
	}
	if n := e.countAudit(t, ctx, "authn.session.created"); n != 0 {
		t.Fatalf("session.created rows %d: the audit row survived the rolled-back transaction", n)
	}
	if n := e.countAudit(t, ctx, saml.ActionLoginSucceeded); n != 0 {
		t.Fatalf("login_succeeded rows %d: the audit row survived the rolled-back transaction", n)
	}
}

func TestI10_IdPInitiatedDisabled(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	urls := saml.URLsFor(e.resolver, samlTestSlug)
	resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, "", "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport", samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil)
	body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp))
	req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = e.withTenant(req)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
	if e.countAudit(t, ctx, saml.ActionIDPInitiatedDenied) == 0 {
		t.Fatalf("missing denied audit")
	}
	if e.countSessions(t, ctx) != 0 {
		t.Fatalf("session should not be created")
	}
}

// TestI14_IncompleteAssertion proves a correctly signed but structurally
// incomplete assertion is REJECTED — with a failure audit row and without the
// authorizer being reached. The library dereferences the assertion's
// Conditions, Subject and SubjectConfirmationData without a nil check, so
// without the pre-flight structural check these documents panic inside it
// (D6, §5.8).
func TestI14_IncompleteAssertion(t *testing.T) {
	cases := []struct {
		name string
		opt  respOpt
	}{
		{"no conditions", omitConditions()},
		{"no subject", omitSubject()},
		{"no confirmation data", omitConfirmationData()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
			arID := e.createAuthRequest(t, ctx)
			urls := saml.URLsFor(e.resolver, samlTestSlug)
			loginReq := httptest.NewRequest(http.MethodGet, urls.EntityID[:len(urls.EntityID)-len("/saml/metadata")]+"/saml/login?authRequestID="+arID, nil)
			loginReq = e.withTenant(loginReq)
			rec := httptest.NewRecorder()
			e.handler.ServeHTTP(rec, loginReq)
			if rec.Code != http.StatusFound {
				t.Fatalf("login status %d", rec.Code)
			}
			loc := rec.Header().Get("Location")
			parsed, _ := url.Parse(loc)
			relay := parsed.Query().Get("RelayState")
			samlReqID, _, _ := e.getAuthRequest(t, ctx, arID)

			resp := e.idp.signedResponse(t, urls.ACS, urls.EntityID, samlReqID,
				"urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport",
				samlTestSubject, nil, map[string][]string{"email": {samlTestSubject}}, nil, tc.opt)
			body := strings.NewReader("SAMLResponse=" + url.QueryEscape(resp) + "&RelayState=" + url.QueryEscape(relay))
			req := httptest.NewRequest(http.MethodPost, urls.ACS, body)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = e.withTenant(req)
			rec2 := httptest.NewRecorder()
			e.handler.ServeHTTP(rec2, req)
			if rec2.Code != http.StatusBadRequest {
				t.Fatalf("status %d: %s", rec2.Code, rec2.Body.String())
			}
			if len(e.auth.calls) != 0 {
				t.Fatalf("authorizer should not be called")
			}
			if e.countAudit(t, ctx, saml.ActionLoginFailed) == 0 {
				t.Fatalf("missing failure audit")
			}
			if e.countSessions(t, ctx) != 0 {
				t.Fatalf("session should not be created")
			}
		})
	}
}

// TestI12_GoxmldsigVersion proves the resolved goxmldsig version is at least
// v1.6.0 — the fix for CVE-2026-33487 / GO-2026-4753 that D031 §2 pins. It
// resolves the module the way the build does (`go list -m`), not by reading
// go.mod, so a replace/require indirection cannot hide a stale version.
func TestI12_GoxmldsigVersion(t *testing.T) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Version}}", "github.com/russellhaering/goxmldsig")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -m: %v", err)
	}
	version := strings.TrimSpace(string(out))
	if !strings.HasPrefix(version, "v1.") {
		t.Fatalf("unexpected goxmldsig version %q", version)
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(version, "v%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("parse goxmldsig version %q: %v", version, err)
	}
	if major < 1 || (major == 1 && minor < 6) {
		t.Fatalf("goxmldsig %s is below the v1.6.0 floor (CVE-2026-33487)", version)
	}
}

// 034b §4 I4 (F6): the ACS limiter answers 429 BEFORE the assertion is parsed
// and writes the authn.saml.login_failed rate_limited row after the response
// stands (entity "" — the limiter fires before the AuthnRequest resolves).
// The limiter is acsRateLimit/acsRateWindow per tenant‖source; every httptest
// request shares the default RemoteAddr, so the count accumulates on one key.
func TestI15_ACSRateLimited(t *testing.T) {
	e := newSAMLEnv(t)
	ctx := issuer.WithTenant(context.Background(), e.tenant, samlTestSlug)
	urls := saml.URLsFor(e.resolver, samlTestSlug)

	var rec *httptest.ResponseRecorder
	attempts := 0
	for i := 0; i < 61; i++ {
		attempts++
		req := httptest.NewRequest(http.MethodPost, urls.ACS,
			strings.NewReader("SAMLResponse=&RelayState=x"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req = e.withTenant(req)
		rec = httptest.NewRecorder()
		e.handler.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			break
		}
	}
	if rec == nil || rec.Code != http.StatusTooManyRequests {
		code := 0
		if rec != nil {
			code = rec.Code
		}
		t.Fatalf("ACS attempt %d = %d, want 429 at the acsRateLimit", attempts, code)
	}

	// Exactly one rate_limited row, metadata-only (reason only, no payload PII).
	var n int
	if err := e.owner.QueryRow(ctx,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.saml.login_failed'
		    AND payload->>'reason' = 'rate_limited'`,
		e.tenant.ID).Scan(&n); err != nil {
		t.Fatalf("count rate_limited: %v", err)
	}
	if n != 1 {
		t.Fatalf("rate_limited rows = %d, want 1", n)
	}
	var payload []byte
	if err := e.owner.QueryRow(ctx,
		`SELECT payload FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.saml.login_failed'
		    AND payload->>'reason' = 'rate_limited'`,
		e.tenant.ID).Scan(&payload); err != nil {
		t.Fatalf("read rate_limited payload: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("decode rate_limited payload: %v", err)
	}
	if len(got) != 1 || got["reason"] != "rate_limited" {
		t.Fatalf("rate_limited payload = %v, want only {reason}", got)
	}
}
