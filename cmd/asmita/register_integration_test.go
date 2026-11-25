//go:build integration

package main

// 032ea §9 integration proofs for the registration surface (A6 → A7 → A8) and
// the two directory-owned seams behind it. Everything runs the REAL
// composition — gateway router → mount → Flows → directory UserWriter/Reader →
// Postgres — so the transaction shape, the RLS posture and the audit/outbox
// pair are the production ones, not a double.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// itStrongPassword satisfies the default tenant policy (min 15, deny-list on)
// and is not on the shipped common-password list.
const itStrongPassword = "correct-horse-battery-staple"

// oracleNonceRE matches the per-response CSP nonce, which is random by design
// and therefore never part of an oracle comparison.
var oracleNonceRE = regexp.MustCompile(`nonce="[^"]*"`)

// normalizeOracleBody strips the two things that legitimately differ between
// two renderings of the same rejection — the per-response CSP nonce and the
// email the form echoes back — so a response that leaked account existence
// would still show up as a difference.
func normalizeOracleBody(body, email string) string {
	return strings.ReplaceAll(oracleNonceRE.ReplaceAllString(body, `nonce="X"`), email, "<email>")
}

// registerEnv builds the production-posture env plus the directory admin API,
// so a proof can publish a real attribute schema through the real publish path
// instead of hand-writing schema rows.
func registerEnv(t *testing.T) *oidcEnv {
	t.Helper()
	return newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false, admin: true})
}

// a6 posts the registration form the way the browser does (D6 same-origin).
func (e *oidcEnv) a6(form url.Values) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/t/"+e.slug+"/register", e.browser(), form)
}

// regForm is a complete A6 body.
func regForm(email, name, method, password string) url.Values {
	return url.Values{
		"email": {email}, "name": {name}, "method": {method},
		"password": {password}, "confirm": {password},
	}
}

// regCookie returns the one cookie a registration response sets.
func regCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1, "a registration response sets exactly one cookie")
	return cookies[0]
}

// withSession sends the registration session cookie plus the same-origin
// header the flows surface requires.
func withSession(c *http.Cookie) map[string]string {
	return map[string]string{
		"Origin": "https://id.test",
		"Cookie": c.Name + "=" + c.Value,
	}
}

// postJSON drives the admin API (which takes a JSON body, not a form).
func (e *oidcEnv) postJSON(path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Host = "id.test"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

// publishSchema publishes one attribute-schema version for the env's tenant.
func (e *oidcEnv) publishSchema(t *testing.T, spec string) {
	t.Helper()
	rec := e.postJSON("/admin/v1/attribute-schema", `{"spec":`+spec+`}`)
	require.Equal(t, http.StatusCreated, rec.Code, "publish schema: %s", rec.Body.String())
}

// subjectOf returns the directory subject for a canonical email.
func (e *oidcEnv) subjectOf(t *testing.T, email string) string {
	t.Helper()
	var id string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT id::text FROM directory.users WHERE tenant_id = $1 AND email = $2`,
		e.tenantID, email).Scan(&id), "subject for %s", email)
	return id
}

// metadataOf reads one user's user_metadata bag verbatim.
func (e *oidcEnv) metadataOf(t *testing.T, subject string) string {
	t.Helper()
	var bag string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT user_metadata::text FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
		e.tenantID, subject).Scan(&bag))
	return bag
}

// appMetadataOf reads one user's app_metadata bag verbatim.
func (e *oidcEnv) appMetadataOf(t *testing.T, subject string) string {
	t.Helper()
	var bag string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT app_metadata::text FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
		e.tenantID, subject).Scan(&bag))
	return bag
}

// registerAccount runs A6 and returns (cookie, subject).
func (e *oidcEnv) registerAccount(t *testing.T, email, name, method, password string) (*http.Cookie, string) {
	t.Helper()
	rec := e.a6(regForm(email, name, method, password))
	require.Equal(t, http.StatusSeeOther, rec.Code, "A6: %s", rec.Body.String())
	require.Equal(t, "/t/"+e.slug+"/register/profile", rec.Header().Get("Location"))
	return regCookie(t, rec), e.subjectOf(t, email)
}

// userDeps builds the two self-service seams the way the composition root does.
func (e *oidcEnv) userDeps() directory.UserDeps {
	return directory.UserDeps{
		TenantPool: e.tenantPool, SystemPool: e.sys,
		Audit: audit.NewStore(e.owner), Log: testLog(),
	}
}

// --- I1 ---------------------------------------------------------------------

// I1 — A6 → A7 → session established; the account row is active.
func TestRegisterFlowEstablishesSession(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","writable_by":"self"}]}`)
	email := "i1-" + uuid.NewString()[:8] + "@example.com"

	cookie, _ := e.registerAccount(t, email, "I One", "password", itStrongPassword)

	rec := e.do(http.MethodGet, "/t/"+e.slug+"/register/profile", withSession(cookie), nil)
	require.Equal(t, http.StatusOK, rec.Code, "A7 GET: %s", rec.Body.String())

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.users WHERE tenant_id = $1 AND email = $2 AND status = 'active'`,
		e.tenantID, email))
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2`,
		e.tenantID, e.subjectOf(t, email)))
}

// --- I2 ---------------------------------------------------------------------

// I2 — the self-registered email identifier is created verified = false (D-E5).
func TestRegisterIdentifierStartsUnverified(t *testing.T) {
	e := registerEnv(t)
	email := "i2-" + uuid.NewString()[:8] + "@example.com"
	e.registerAccount(t, email, "I Two", "password", itStrongPassword)

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.identifiers
		  WHERE tenant_id = $1 AND type = 'email' AND normalized_value = $2 AND verified = false`,
		e.tenantID, email))
}

// --- I3 ---------------------------------------------------------------------

// I3 — a duplicate A6 takes the success exit: no second user row, no second
// session row, and a response identical to the success branch except the
// session id inside Set-Cookie (§8 Q5 A).
func TestRegisterDuplicateIsIndistinguishable(t *testing.T) {
	e := registerEnv(t)
	email := "i3-" + uuid.NewString()[:8] + "@example.com"

	first := e.a6(regForm(email, "I Three", "password", itStrongPassword))
	require.Equal(t, http.StatusSeeOther, first.Code, "first A6: %s", first.Body.String())
	second := e.a6(regForm(email, "I Three", "password", itStrongPassword))
	require.Equal(t, http.StatusSeeOther, second.Code, "duplicate A6: %s", second.Body.String())

	require.Equal(t, first.Code, second.Code)
	require.Equal(t, first.Header().Get("Location"), second.Header().Get("Location"),
		"the duplicate must not reveal itself through Location")
	require.Equal(t, first.Body.String(), second.Body.String(), "the body must be byte-identical")

	// One cookie each — the shape never varies with existence.
	regCookie(t, first)
	regCookie(t, second)

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.users WHERE tenant_id = $1 AND email = $2`,
		e.tenantID, email), "a duplicate must not create a second user")
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2`,
		e.tenantID, e.subjectOf(t, email)), "the duplicate branch mints no session row")
}

// --- I4 ---------------------------------------------------------------------

// I4 — an A7 value the active schema rejects answers 422 naming the exact
// pointer, and nothing is committed.
func TestRegisterProfileRejectsInvalidValue(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","writable_by":"self",
		 "rules":{"max_length":5}}]}`)

	email := "i4-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Four", "password", itStrongPassword)

	rec := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"department": {"far-too-long"}})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "A7 POST: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), `href="#department"`,
		"the summary must anchor on the rejected control")
	require.Equal(t, "{}", e.metadataOf(t, subject), "a rejected A7 must commit nothing")
}

// --- I5 ---------------------------------------------------------------------

// I5 — a valid A7 stores exactly the accepted merge; a blank required
// attribute is rejected with the field named.
func TestRegisterProfileStoresMerge(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","required":true,"writable_by":"self"},
		{"name":"team","bag":"user_metadata","kind":"string","writable_by":"self"}]}`)

	email := "i5-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Five", "password", itStrongPassword)

	rec := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"department": {"engineering"}, "team": {"core"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A7 POST: %s", rec.Body.String())

	var bag map[string]any
	require.NoError(t, json.Unmarshal([]byte(e.metadataOf(t, subject)), &bag))
	require.Equal(t, map[string]any{"department": "engineering", "team": "core"}, bag)

	// A fresh account leaving the required attribute blank is rejected.
	email2 := "i5b-" + uuid.NewString()[:8] + "@example.com"
	cookie2, subject2 := e.registerAccount(t, email2, "I Five B", "password", itStrongPassword)
	bad := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie2),
		url.Values{"team": {"core"}})
	require.Equal(t, http.StatusUnprocessableEntity, bad.Code, "blank required: %s", bad.Body.String())
	require.Contains(t, bad.Body.String(), `href="#department"`)
	require.Equal(t, "{}", e.metadataOf(t, subject2))
}

// --- I6 ---------------------------------------------------------------------

// I6 — one transaction: a failure AFTER the user row is inserted rolls the
// whole create back.
//
// Deviation recorded in 032ea §11 (C47): step 6 (SetPasswordTx) is unreachable
// as a failure once §8 Q17 = A hoists the SAME policy verdict into step 1a, so
// the deepest injectable failure is the step-5 identifiers arbiter. The claim
// under test — zero rows in users, identifiers, credentials, outbox and audit —
// is unchanged, and the credential step's own rollback is proven separately
// below through SetPassword.
func TestRegisterCreateIsAtomic(t *testing.T) {
	e := registerEnv(t)
	ctx := context.Background()
	writer := directory.NewUserWriter(e.userDeps())

	// A live user whose users.email differs from the identifier we are about to
	// seed, so FindActiveUserByEmail stays silent and the identifiers arbiter is
	// the first thing that fails — after InsertUser.
	owner := "i6-owner-" + uuid.NewString()[:8] + "@example.com"
	rec := e.postJSON("/admin/v1/users", `{"email":"`+owner+`","name":"Owner"}`)
	require.Equal(t, http.StatusCreated, rec.Code, "fixture user: %s", rec.Body.String())
	var created struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.NotEmpty(t, created.ID)

	colliding := "i6-dup-" + uuid.NewString()[:8] + "@example.com"
	_, err := e.sys.Exec(ctx, `
INSERT INTO directory.identifiers (id, tenant_id, region, user_id, type, value, normalized_value, verified)
VALUES ($1, $2, $3, $4::uuid, 'email', $5, $5, true)`,
		uuid.NewString(), e.tenantID, e.region, created.ID, colliding)
	require.NoError(t, err)

	before := struct{ users, creds, outbox, audit int }{
		users:  e.countAuthn(t, `SELECT count(*) FROM directory.users WHERE tenant_id = $1`, e.tenantID),
		creds:  e.countAuthn(t, `SELECT count(*) FROM directory.credentials WHERE tenant_id = $1`, e.tenantID),
		outbox: e.countAuthn(t, `SELECT count(*) FROM directory.outbox WHERE tenant_id = $1`, e.tenantID),
		audit:  e.countAudit(t, `SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1`, e.tenantID),
	}

	_, err = writer.CreateSelf(ctx, e.tenantID, e.region, directorycontract.CreateUserSelfRequest{
		Email: colliding, Name: "Collides", Password: itStrongPassword,
	})
	require.ErrorIs(t, err, directorycontract.ErrEmailTaken,
		"the identifiers arbiter must surface as ErrEmailTaken")

	require.Equal(t, before.users, e.countAuthn(t,
		`SELECT count(*) FROM directory.users WHERE tenant_id = $1`, e.tenantID),
		"the inserted user row must roll back")
	require.Equal(t, before.creds, e.countAuthn(t,
		`SELECT count(*) FROM directory.credentials WHERE tenant_id = $1`, e.tenantID))
	require.Equal(t, before.outbox, e.countAuthn(t,
		`SELECT count(*) FROM directory.outbox WHERE tenant_id = $1`, e.tenantID),
		"no outbox row may survive a rolled-back create")
	require.Equal(t, before.audit, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1`, e.tenantID),
		"no audit row may survive a rolled-back create")

	// The credential step's own atomicity: a policy-violating password writes
	// nothing at all.
	err = writer.SetPassword(ctx, e.tenantID, e.region, created.ID, "short")
	require.Error(t, err, "a policy-violating password must be rejected")
	require.Equal(t, before.creds, e.countAuthn(t,
		`SELECT count(*) FROM directory.credentials WHERE tenant_id = $1`, e.tenantID),
		"a rejected SetPassword must write no credential row")
}

// --- I7 ---------------------------------------------------------------------

// I7 — one outbox row and one audit row sharing one event_id, payload
// metadata-only.
func TestRegisterWritesOneOutboxAndAuditPair(t *testing.T) {
	e := registerEnv(t)
	email := "i7-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Seven", "password", itStrongPassword)

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.outbox WHERE tenant_id = $1 AND payload->>'resource_id' = $2`,
		e.tenantID, subject))

	var payload, eventID string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT payload::text, event_id::text FROM directory.outbox
		  WHERE tenant_id = $1 AND payload->>'resource_id' = $2`,
		e.tenantID, subject).Scan(&payload, &eventID))

	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND id = $2::uuid`,
		e.tenantID, eventID), "the audit row shares the outbox event_id")
	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND subject = $2`,
		e.tenantID, subject), "exactly one audit row per create")

	// Metadata only: the payload names the resource, never the person.
	require.NotContains(t, payload, email, "the audit/outbox payload must carry no email")
	require.NotContains(t, payload, "I Seven", "the audit/outbox payload must carry no name")
	require.Contains(t, payload, `"action"`)
}

// --- I8 ---------------------------------------------------------------------

// I8 — two concurrent A6 posts for the same address leave exactly one user row
// and both callers take the uniform exit (never a 500).
func TestRegisterConcurrentDuplicate(t *testing.T) {
	e := registerEnv(t)
	email := "i8-" + uuid.NewString()[:8] + "@example.com"

	var wg sync.WaitGroup
	codes := make([]int, 2)
	locs := make([]string, 2)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := e.a6(regForm(email, "I Eight", "password", itStrongPassword))
			codes[i] = rec.Code
			locs[i] = rec.Header().Get("Location")
		}(i)
	}
	wg.Wait()

	for i, code := range codes {
		require.Equal(t, http.StatusSeeOther, code,
			"post %d must take the uniform exit, never a 5xx", i)
		require.Equal(t, "/t/"+e.slug+"/register/profile", locs[i])
	}
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.users WHERE tenant_id = $1 AND email = $2`,
		e.tenantID, email), "the losers' transactions must roll back, duplicate row and all")
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2`,
		e.tenantID, e.subjectOf(t, email)))
}

// --- I9 ---------------------------------------------------------------------

// I9 — a password below the tenant policy is rejected with the policy's own
// reason and no row is written.
func TestRegisterRejectsWeakPassword(t *testing.T) {
	e := registerEnv(t)
	email := "i9-" + uuid.NewString()[:8] + "@example.com"

	rec := e.a6(regForm(email, "I Nine", "password", "short"))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "weak password: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "password policy",
		"the policy's own reason must reach the summary")
	require.Contains(t, rec.Body.String(), `href="#password"`)

	require.Equal(t, 0, e.countAuthn(t,
		`SELECT count(*) FROM directory.users WHERE tenant_id = $1 AND email = $2`,
		e.tenantID, email))
}

// --- I10 --------------------------------------------------------------------

// I10 — UpdateProfile never reads or writes app_metadata.
func TestRegisterProfileNeverTouchesAppMetadata(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","writable_by":"self"}]}`)

	email := "i10-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Ten", "password", itStrongPassword)
	require.Equal(t, "{}", e.appMetadataOf(t, subject))

	rec := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"department": {"engineering"}, "app_metadata": {`{"roles":["admin"]}`}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A7 POST: %s", rec.Body.String())

	require.Equal(t, "{}", e.appMetadataOf(t, subject),
		"a self-service write must never reach app_metadata (D-E4)")
	require.Contains(t, e.metadataOf(t, subject), "engineering")
}

// --- I11 --------------------------------------------------------------------

// I11 — with require_verified_identifier at its default false, an unverified
// identifier still resolves through the directory's IdentifierResolver (D-E5).
func TestUnverifiedIdentifierStillResolves(t *testing.T) {
	e := registerEnv(t)
	email := "i11-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Eleven", "password", itStrongPassword)

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.identifiers
		  WHERE tenant_id = $1 AND normalized_value = $2 AND verified = false`,
		e.tenantID, email), "the fixture must be unverified for the proof to mean anything")

	got, err := directory.NewIdentifierResolver(e.tenantPool).ResolveSubject(
		context.Background(), e.tenantID, email)
	require.NoError(t, err)
	require.Equal(t, subject, got, "an unverified identifier resolves while the gate is off")
}

// --- I12 + I17 --------------------------------------------------------------

// I12/I17 — a freshly provisioned tenant with NO published schema completes
// A6, skips A7 with a 303, keeps its session, and attempts no attribute write.
//
// I12's literal "zero-attribute active schema" is unpublishable (compile
// rejects an empty attribute list — admin_integration_test.go
// TestAttributeSchemaPublish asserts the 422), so the realizable form is the
// no-schema tenant, which is exactly what EnsureTenant produces.
func TestRegisterWithoutPublishedSchema(t *testing.T) {
	e := registerEnv(t)
	email := "i17-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Seventeen", "password", itStrongPassword)

	rec := e.do(http.MethodGet, "/t/"+e.slug+"/register/profile", withSession(cookie), nil)
	require.Equal(t, http.StatusSeeOther, rec.Code, "A7 must skip, not render: %s", rec.Body.String())
	require.Equal(t, "/t/"+e.slug+"/account", rec.Header().Get("Location"))

	require.Equal(t, "{}", e.metadataOf(t, subject), "no attribute write may be attempted")
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2`,
		e.tenantID, subject), "the session survives the skipped step")
}

// --- I13 --------------------------------------------------------------------

// I13 — UserReader.Account is the self-service read model: identity line,
// PasswordSet, the stored bag, and ErrUserNotFound for an unknown subject.
func TestUserReaderAccount(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","writable_by":"self"}]}`)

	email := "i13-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Thirteen", "password", itStrongPassword)
	reader := directory.NewUserReader(e.userDeps())

	acct, err := reader.Account(context.Background(), e.tenantID, subject)
	require.NoError(t, err)
	require.Equal(t, subject, acct.Subject)
	require.Equal(t, "I Thirteen", acct.Name)
	require.Equal(t, email, acct.Email)
	require.Equal(t, "active", acct.Status)
	require.Equal(t, e.region, acct.Region)
	require.True(t, acct.PasswordSet, "a password registration creates a credential")
	// The email row carries the tenant's login-policy verdict: the shipped
	// default enables only `username`, so the badge is false here (B4).
	require.Contains(t, acct.Identifiers, directorycontract.IdentifierRow{
		Type: "email", Value: email, Verified: false, Enabled: false,
	})

	// The bag is empty until A7 writes it, then reflects the merge.
	require.JSONEq(t, `{}`, string(acct.UserMetadata))
	e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"department": {"engineering"}})
	acct, err = reader.Account(context.Background(), e.tenantID, subject)
	require.NoError(t, err)
	require.JSONEq(t, `{"department":"engineering"}`, string(acct.UserMetadata))

	_, err = reader.Account(context.Background(), e.tenantID, uuid.NewString())
	require.ErrorIs(t, err, directorycontract.ErrUserNotFound,
		"an unknown subject is not-found, never a zero-valued profile")
}

// --- I14 --------------------------------------------------------------------

// I14 — dropping a required attribute is rejected with that field named and
// leaves the bag untouched (requiredness is evaluated on the merged bag, O5).
func TestRegisterProfileRequiredDropRejected(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","required":true,"writable_by":"self"}]}`)

	email := "i14-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Fourteen", "password", itStrongPassword)

	ok := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"department": {"engineering"}})
	require.Equal(t, http.StatusSeeOther, ok.Code, "first write: %s", ok.Body.String())
	before := e.metadataOf(t, subject)

	// Re-submitting without the required attribute must not clear it.
	bad := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{})
	require.Equal(t, http.StatusUnprocessableEntity, bad.Code, "drop required: %s", bad.Body.String())
	require.Contains(t, bad.Body.String(), `href="#department"`)
	require.Equal(t, before, e.metadataOf(t, subject), "a rejected merge must not rewrite the bag")
}

// --- I15 --------------------------------------------------------------------

// I15 — the passkey-only path commits the same tx shape minus the credential.
func TestRegisterPasskeyOnly(t *testing.T) {
	e := registerEnv(t)
	email := "i15-" + uuid.NewString()[:8] + "@example.com"
	_, subject := e.registerAccount(t, email, "I Fifteen", "passkey", "")

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.users WHERE tenant_id = $1 AND email = $2 AND status = 'active'`,
		e.tenantID, email))
	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM directory.identifiers
		  WHERE tenant_id = $1 AND user_id = $2::uuid AND type = 'email' AND verified = false`,
		e.tenantID, subject))
	require.Equal(t, 0, e.countAuthn(t,
		`SELECT count(*) FROM directory.credentials WHERE tenant_id = $1 AND user_id = $2::uuid`,
		e.tenantID, subject), "a passkey-only signup writes no credential")

	acct, err := directory.NewUserReader(e.userDeps()).Account(context.Background(), e.tenantID, subject)
	require.NoError(t, err)
	require.False(t, acct.PasswordSet)

	require.Equal(t, 1, e.countAuthn(t,
		`SELECT count(*) FROM authn.sessions WHERE tenant_id = $1 AND subject = $2`,
		e.tenantID, subject), "the session is established on the passkey-only path too")
}

// --- I16 --------------------------------------------------------------------

// I16 — with passkeys unservable (this env is path-mode, so the RP-ID deriver
// is disabled), A7 goes straight to the next-step destination and A8 is never
// interposed. The enabled half of the transition table is unit-covered
// (register_test.go), because enabling it here would need subdomain mode.
func TestRegisterProfileSkipsPasskeyStepWhenDisabled(t *testing.T) {
	e := registerEnv(t)
	email := "i16-" + uuid.NewString()[:8] + "@example.com"
	cookie, _ := e.registerAccount(t, email, "I Sixteen", "password", itStrongPassword)

	rec := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie), url.Values{})
	require.Equal(t, http.StatusSeeOther, rec.Code, "A7 POST: %s", rec.Body.String())
	require.Equal(t, "/t/"+e.slug+"/account", rec.Header().Get("Location"))
	require.NotEqual(t, "/t/"+e.slug+"/register/passkey", rec.Header().Get("Location"))
}

// --- I18 --------------------------------------------------------------------

// I18 — an array attribute round-trips through A7's textarea.
func TestRegisterProfileArrayRoundTrip(t *testing.T) {
	e := registerEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"tags","bag":"user_metadata","kind":"array","writable_by":"self",
		 "rules":{"max_items":4}}]}`)

	email := "i18-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Eighteen", "password", itStrongPassword)

	rec := e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"tags": {"alpha\n\nbeta\n"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "array write: %s", rec.Body.String())
	require.JSONEq(t, `{"tags":["alpha","beta"]}`, e.metadataOf(t, subject),
		"lines land as an ordered array, blanks dropped")

	// An all-blank resubmit posts the null sentinel, which the directory reads
	// as "absent" (010 §3.4 rule 6), so the key leaves the bag (§11 C49).
	rec = e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"tags": {"\n  \n"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "blank array: %s", rec.Body.String())
	require.JSONEq(t, `{}`, e.metadataOf(t, subject))

	// max_items is still the directory's to enforce.
	rec = e.do(http.MethodPost, "/t/"+e.slug+"/register/profile", withSession(cookie),
		url.Values{"tags": {"a\nb\nc\nd\ne"}})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "max_items: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), `href="#tags"`)
}

// --- I19 --------------------------------------------------------------------

// I19 — the oracle invariant at the A6 boundary: for a fixed submission the
// response never varies with account existence.
func TestRegisterPasswordVerdictIsExistenceBlind(t *testing.T) {
	e := registerEnv(t)
	taken := "i19-" + uuid.NewString()[:8] + "@example.com"
	first := e.a6(regForm(taken, "I Nineteen", "password", itStrongPassword))
	require.Equal(t, http.StatusSeeOther, first.Code, "seed account: %s", first.Body.String())

	free := "i19-free-" + uuid.NewString()[:8] + "@example.com"

	weakOnTaken := e.a6(regForm(taken, "I Nineteen", "password", "short"))
	weakOnFree := e.a6(regForm(free, "I Nineteen", "password", "short"))

	require.Equal(t, http.StatusUnprocessableEntity, weakOnTaken.Code,
		"a weak password must be answered on its own terms, never hidden behind the uniform exit: %s",
		weakOnTaken.Body.String())
	require.Equal(t, weakOnTaken.Code, weakOnFree.Code)
	require.Equal(t, normalizeOracleBody(weakOnTaken.Body.String(), taken),
		normalizeOracleBody(weakOnFree.Body.String(), free),
		"the same weak password must produce an identical rejection for a taken and a free address")

	// A policy-valid password against the taken address takes the uniform exit.
	validOnTaken := e.a6(regForm(taken, "I Nineteen", "password", itStrongPassword))
	require.Equal(t, http.StatusSeeOther, validOnTaken.Code)
	require.Equal(t, "/t/"+e.slug+"/register/profile", validOnTaken.Header().Get("Location"))
	regCookie(t, validOnTaken)
}

// --- deny-closed wiring -----------------------------------------------------

// The production env must carry the three registration seams; a nil seam is a
// deny-closed 500, so the proofs above would silently pass on a stub. This
// asserts the wiring itself.
func TestRegisterSeamsAreWired(t *testing.T) {
	e := registerEnv(t)
	email := "wired-" + uuid.NewString()[:8] + "@example.com"
	rec := e.a6(regForm(email, "Wired", "password", itStrongPassword))
	require.Equal(t, http.StatusSeeOther, rec.Code, "A6: %s", rec.Body.String())

	reader := directory.NewUserReader(e.userDeps())
	_, err := reader.Account(context.Background(), e.tenantID, e.subjectOf(t, email))
	require.NoError(t, err)
	require.False(t, errors.Is(err, directorycontract.ErrUserNotFound))
}
