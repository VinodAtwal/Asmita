package flows

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// --- fakes -----------------------------------------------------------------

// fakeAttrs is the directory-owned AttributeSchema (032ea §4.1). Validate is
// never called by flows — UserWriter.UpdateProfile owns it — so the fake only
// has to satisfy the interface and record Fields reads.
type fakeAttrs struct {
	fields    []directorycontract.FieldDescriptor
	fieldsErr error
	fieldsN   int
}

func (f *fakeAttrs) Fields(context.Context, string) ([]directorycontract.FieldDescriptor, error) {
	f.fieldsN++
	if f.fieldsErr != nil {
		return nil, f.fieldsErr
	}
	return f.fields, nil
}

func (f *fakeAttrs) Validate(_ context.Context, _, _, _ string, input map[string]json.RawMessage) (map[string]json.RawMessage, []directorycontract.FieldError, error) {
	return input, nil, nil
}

// fakeWriter is the directory-owned UserWriter (032ea §4.2). create emulates
// the directory's own contract when set (the empty-name rule, a username
// collision); the default is a clean create.
type fakeWriter struct {
	subject   string
	create    func(directorycontract.CreateUserSelfRequest) (string, error)
	createErr error
	creates   int
	lastReq   directorycontract.CreateUserSelfRequest

	updateAccepted map[string]json.RawMessage
	updateErrs     []directorycontract.FieldError
	updateErr      error
	updates        int
	lastUpdate     map[string]json.RawMessage

	// 032ec B2/B4 self-service writes.
	nameErr   error
	names     int
	lastName  string
	addErr    error
	added     int
	lastAdd   [2]string
	applyErr  error
	applied   int
	lastApply string
	removed   string
	// 032ed B10 self-service deactivation.
	deactivateErr error
	deactivations int
	lastDeact     string
}

func (f *fakeWriter) CreateSelf(_ context.Context, _, _ string, req directorycontract.CreateUserSelfRequest) (string, error) {
	f.creates++
	f.lastReq = req
	if f.create != nil {
		return f.create(req)
	}
	if f.createErr != nil {
		return "", f.createErr
	}
	return f.subject, nil
}

func (f *fakeWriter) UpdateProfile(_ context.Context, _, _, _ string, input map[string]json.RawMessage) (map[string]json.RawMessage, []directorycontract.FieldError, error) {
	f.updates++
	f.lastUpdate = input
	return f.updateAccepted, f.updateErrs, f.updateErr
}

func (f *fakeWriter) SetPassword(context.Context, string, string, string, string) error { return nil }

func (f *fakeWriter) UpdateName(_ context.Context, _, _, _, name string) error {
	f.names++
	f.lastName = name
	return f.nameErr
}

func (f *fakeWriter) AddIdentifier(_ context.Context, _, _, _, typ, value string) error {
	f.added++
	f.lastAdd = [2]string{typ, value}
	return f.addErr
}

func (f *fakeWriter) ApplyIdentifierChange(_ context.Context, _, _, _, typ string) (string, error) {
	f.applied++
	f.lastApply = typ
	return f.removed, f.applyErr
}

func (f *fakeWriter) Deactivate(_ context.Context, _, _, subject string) error {
	f.deactivations++
	f.lastDeact = subject
	return f.deactivateErr
}

// directoryCreate models the directory's documented create contract: the name
// is required (032ea §8 Q3 — the same rule the admin path enforces), and a
// duplicate address answers ErrEmailTaken.
func directoryCreate(req directorycontract.CreateUserSelfRequest) (string, error) {
	if strings.TrimSpace(req.Name) == "" {
		return "", directorycontract.FieldErrors{{Pointer: "/name", Detail: "must not be empty"}}
	}
	if req.Email == "taken@example.com" {
		return "", directorycontract.ErrEmailTaken
	}
	return "user-new", nil
}

// fakeReader is the directory-owned UserReader (032ea §4.3).
type fakeReader struct {
	acct  directorycontract.AccountProfile
	err   error
	calls int
}

func (f *fakeReader) Account(context.Context, string, string) (directorycontract.AccountProfile, error) {
	f.calls++
	return f.acct, f.err
}

// fakeSessionCreate is the registration auto sign-in seam (032ea §8 Q6 = A).
type fakeSessionCreate struct {
	sess  session.Session
	err   error
	calls int
	last  session.NewSession
}

func (f *fakeSessionCreate) Start(_ context.Context, in session.NewSession) (session.Session, error) {
	f.calls++
	f.last = in
	if f.err != nil {
		return session.Session{}, f.err
	}
	return f.sess, nil
}

// --- harness ---------------------------------------------------------------

// registerEnv is one flows handler with the registration seams wired.
type registerEnv struct {
	*testEnv
	attrs    *fakeAttrs
	writer   *fakeWriter
	reader   *fakeReader
	creator  *fakeSessionCreate
	resolver *fakeSessions
	regLim   *staticLimiter
}

// newRegisterEnv wires A6/A7/A8 with a clean directory. sess == nil leaves the
// resolver answering "no session" (the D22 restart path, U12). mutate runs last
// so a test can flip one seam (the passkey gate, a fault).
func newRegisterEnv(t *testing.T, mutate func(Deps) Deps, attrs *fakeAttrs, writer *fakeWriter, reader *fakeReader, sess *session.Session) *registerEnv {
	t.Helper()
	if attrs == nil {
		attrs = &fakeAttrs{}
	}
	if writer == nil {
		writer = &fakeWriter{subject: "user-new", create: directoryCreate}
	}
	if reader == nil {
		reader = &fakeReader{}
	}
	resolver := &fakeSessions{sess: sess}
	creator := &fakeSessionCreate{sess: session.Session{ID: "sess-new", Subject: "user-new", Active: true}}
	regLim := &staticLimiter{allow: true}
	env := newTestEnv(t, func(d Deps) Deps {
		d.Attrs = attrs
		d.Users = writer
		d.Accounts = reader
		d.SessionCreate = creator
		d.Sessions = resolver
		d.RegisterLimiter = regLim
		if mutate != nil {
			d = mutate(d)
		}
		return d
	})
	return &registerEnv{
		testEnv: env, attrs: attrs, writer: writer, reader: reader,
		creator: creator, resolver: resolver, regLim: regLim,
	}
}

func registerURL() string { return "/t/" + testTenantSlug + "/register" }

func profileURL() string { return "/t/" + testTenantSlug + "/register/profile" }

func passkeyURL() string { return "/t/" + testTenantSlug + "/register/passkey" }

// a6Form is a valid password registration body.
func a6Form() map[string]string {
	return map[string]string{
		"email": "new@example.com", "name": "New User",
		"method": "password", "password": "correct horse battery",
		"confirm": "correct horse battery",
	}
}

// formRequest builds a request whose form values readDescriptor can read.
func formRequest(t *testing.T, form map[string]string) *http.Request {
	t.Helper()
	vals := url.Values{}
	for k, v := range form {
		vals.Set(k, v)
	}
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(vals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := req.ParseForm(); err != nil {
		t.Fatalf("ParseForm: %v", err)
	}
	return req
}

// --- U1: kind → control -----------------------------------------------------

func TestDescriptorFieldKindMapping(t *testing.T) {
	cases := []struct {
		kind        string
		enum        []string
		wantMarkers []string
		wantLabel   bool // true ⇒ a-field wrapped (Label set)
	}{
		{"string", nil, []string{`type="text"`, `name="attr"`}, true},
		{"email", nil, []string{`type="email"`}, true},
		{"phone", nil, []string{`type="tel"`}, true},
		{"number", nil, []string{`type="number"`}, true},
		{"date", nil, []string{`type="date"`}, true},
		{"uri", nil, []string{`type="url"`}, true},
		{"boolean", nil, []string{`type="checkbox"`}, false},
		{"enum", []string{"a", "b"}, []string{`type="radio"`}, false},
		{"enum", []string{"a", "b", "c", "d", "e"}, []string{`<select`}, true},
		// Q16 = A: an array is one value per line in a textarea. The row is
		// self-wrapping — descriptorField renders the whole a-field into Body
		// (§11 C40), so Label stays empty and the label travels in Body.
		{"array", nil, []string{`<textarea`, `for="attr"`}, false},
	}
	for _, tc := range cases {
		t.Run(tc.kind+"/"+strings.Join(tc.enum, ""), func(t *testing.T) {
			row, err := descriptorField(directorycontract.FieldDescriptor{
				Name: "attr", Kind: tc.kind, Enum: tc.enum, DisplayName: "Attr",
			}, nil, "")
			if err != nil {
				t.Fatalf("descriptorField: %v", err)
			}
			body := string(row.Body)
			for _, m := range tc.wantMarkers {
				if !strings.Contains(body, m) {
					t.Errorf("body missing %q:\n%s", m, body)
				}
			}
			if got := row.Label != ""; got != tc.wantLabel {
				t.Errorf("Label set = %v, want %v (body:\n%s)", got, tc.wantLabel, body)
			}
		})
	}
}

// --- U2: enum cardinality picks radio vs select ------------------------------

func TestDescriptorFieldEnumCardinality(t *testing.T) {
	four, err := descriptorField(directorycontract.FieldDescriptor{
		Name: "attr", Kind: "enum", Enum: []string{"a", "b", "c", "d"},
	}, nil, "")
	if err != nil {
		t.Fatalf("descriptorField: %v", err)
	}
	if !strings.Contains(string(four.Body), `type="radio"`) {
		t.Errorf("4 options must render a radio group:\n%s", four.Body)
	}
	if four.Label != "" {
		t.Errorf("radio group is self-wrapping (Label must be empty)")
	}
	five, err := descriptorField(directorycontract.FieldDescriptor{
		Name: "attr", Kind: "enum", Enum: []string{"a", "b", "c", "d", "e"},
	}, nil, "")
	if err != nil {
		t.Fatalf("descriptorField: %v", err)
	}
	if !strings.Contains(string(five.Body), "<select") {
		t.Errorf("5 options must render a select:\n%s", five.Body)
	}
	if five.Label == "" {
		t.Errorf("select row must be a-field wrapped (Label set)")
	}
}

// --- U3: ReadOnly renders static text, never a disabled input ---------------

func TestDescriptorFieldReadOnlyIsStaticText(t *testing.T) {
	row, err := descriptorField(directorycontract.FieldDescriptor{
		Name: "department", Kind: "string", DisplayName: "Department", ReadOnly: true,
	}, []string{"Engineering"}, "")
	if err != nil {
		t.Fatalf("descriptorField: %v", err)
	}
	body := string(row.Body)
	if strings.Contains(body, "disabled") {
		t.Errorf("read-only row must not render a disabled control:\n%s", body)
	}
	if strings.Contains(body, "<input") {
		t.Errorf("read-only row must render no control at all:\n%s", body)
	}
	if !strings.Contains(body, "Engineering") {
		t.Errorf("read-only row must show the stored value:\n%s", body)
	}
	if !strings.Contains(body, readonlyHintCopy) {
		t.Errorf("read-only row must say who owns it:\n%s", body)
	}
}

// --- U4: Sensitive appends the description as the hint ----------------------

func TestDescriptorHintSensitive(t *testing.T) {
	if got := descriptorHint(directorycontract.FieldDescriptor{
		Sensitive: true, Description: "Your staff id",
	}); got != "Your staff id" {
		t.Errorf("described sensitive hint = %q, want the description", got)
	}
	if got := descriptorHint(directorycontract.FieldDescriptor{Sensitive: true}); got != sensitiveHintCopy {
		t.Errorf("undescribed sensitive hint = %q, want %q", got, sensitiveHintCopy)
	}
	if got := descriptorHint(directorycontract.FieldDescriptor{
		ReadOnly: true, Description: "Owned",
	}); got != "Owned "+readonlyHintCopy {
		t.Errorf("read-only hint = %q, want description + ownership", got)
	}
}

// --- U5: required → optional → sensitive, stable within a bucket ------------

func TestOrderDescriptorsBuckets(t *testing.T) {
	in := []directorycontract.FieldDescriptor{
		{Name: "sensitive-a", Sensitive: true},
		{Name: "optional-a"},
		{Name: "required-a", Required: true},
		{Name: "optional-b"},
		{Name: "required-b", Required: true},
		{Name: "sensitive-b", Sensitive: true},
	}
	got := make([]string, 0, len(in))
	for _, d := range orderDescriptors(in) {
		got = append(got, d.Name)
	}
	want := []string{"required-a", "required-b", "optional-a", "optional-b", "sensitive-a", "sensitive-b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if in[0].Name != "sensitive-a" {
		t.Errorf("orderDescriptors mutated its input")
	}
}

// --- U6: empty schema skips A7 entirely ------------------------------------

func TestProfileGETEmptySchemaSkips(t *testing.T) {
	env := newRegisterEnv(t, nil, &fakeAttrs{}, nil, nil, liveSession())
	rec := env.do(t, "GET", profileURL(), nil, nil)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/"+testTenantSlug+"/account" {
		t.Errorf("Location = %q, want /account", loc)
	}
	if env.reader.calls != 0 {
		t.Errorf("an empty schema must not read the account (%d calls)", env.reader.calls)
	}
}

// --- U7: any error other than ErrNoActiveSchema is terminal 500 ------------

func TestProfileGETSchemaFaultIsTerminal(t *testing.T) {
	env := newRegisterEnv(t, nil, &fakeAttrs{fieldsErr: errors.New("boom")}, nil, nil, liveSession())
	rec := env.do(t, "GET", profileURL(), nil, nil)
	requireStatus(t, rec, http.StatusInternalServerError)
	if strings.Contains(rec.Body.String(), "Tell us about yourself") {
		t.Errorf("a schema fault must not render A7")
	}
}

// --- U8: password mismatch preserves non-secret values ---------------------

func TestRegisterPOSTPasswordMismatch(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	form := a6Form()
	form["confirm"] = "different"
	rec := env.do(t, "POST", registerURL(), form, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	if !strings.Contains(body, "passwords do not match") {
		t.Errorf("summary must carry the mismatch copy:\n%s", body)
	}
	if !strings.Contains(body, `href="#confirm"`) {
		t.Errorf("the mismatch anchor must land on the confirm control:\n%s", body)
	}
	if !strings.Contains(body, `value="new@example.com"`) {
		t.Errorf("email must be preserved:\n%s", body)
	}
	if !strings.Contains(body, `value="New User"`) {
		t.Errorf("name must be preserved:\n%s", body)
	}
	if strings.Contains(body, "correct horse battery") || strings.Contains(body, "different") {
		t.Errorf("a rejected password must never round-trip:\n%s", body)
	}
	if env.writer.creates != 0 {
		t.Errorf("no CreateSelf call may happen before the verdicts")
	}
}

// --- U9: unknown method is rejected, never defaulted ----------------------

func TestRegisterPOSTUnknownMethod(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	form := a6Form()
	form["method"] = "magic"
	rec := env.do(t, "POST", registerURL(), form, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	if !strings.Contains(body, "choose how you would like to sign in") {
		t.Errorf("summary must carry the /method copy:\n%s", body)
	}
	if !strings.Contains(body, `href="#method"`) {
		t.Errorf("the /method anchor must resolve to the group wrapper:\n%s", body)
	}
	if !strings.Contains(body, `<div id="method">`) {
		t.Errorf("the radio group must be wrapped so #method is a real target:\n%s", body)
	}
	if env.writer.creates != 0 {
		t.Errorf("an unknown method must never reach CreateSelf")
	}
}

// --- U10: ErrEmailTaken is indistinguishable from success ------------------

func TestRegisterPOSTEmailTakenIsUniform(t *testing.T) {
	okEnv := newRegisterEnv(t, nil, nil, nil, nil, nil)
	ok := okEnv.do(t, "POST", registerURL(), a6Form(), originOK)

	dupWriter := &fakeWriter{create: directoryCreate}
	dupForm := a6Form()
	dupForm["email"] = "taken@example.com"
	dupEnv := newRegisterEnv(t, nil, nil, dupWriter, nil, nil)
	dup := dupEnv.do(t, "POST", registerURL(), dupForm, originOK)

	if ok.Code != http.StatusSeeOther || dup.Code != http.StatusSeeOther {
		t.Fatalf("both branches must be 303: success=%d duplicate=%d", ok.Code, dup.Code)
	}
	if ok.Header().Get("Location") != dup.Header().Get("Location") {
		t.Errorf("Location differs: %q vs %q", ok.Header().Get("Location"), dup.Header().Get("Location"))
	}
	if ok.Body.String() != dup.Body.String() {
		t.Errorf("body differs: %q vs %q", ok.Body.String(), dup.Body.String())
	}
	if dup.Body.Len() != 0 {
		t.Errorf("the 303 must carry no body, got %q", dup.Body.String())
	}
	okCookie, dupCookie := ok.Result().Cookies(), dup.Result().Cookies()
	if len(okCookie) != 1 || len(dupCookie) != 1 {
		t.Fatalf("both branches must set exactly one cookie: success=%d duplicate=%d", len(okCookie), len(dupCookie))
	}
	if okCookie[0].Name != dupCookie[0].Name {
		t.Errorf("cookie names differ: %q vs %q", okCookie[0].Name, dupCookie[0].Name)
	}
	// §8 Q4: the session ROW exists on the success branch only.
	if okEnv.creator.calls != 1 {
		t.Errorf("success must mint a session row (calls=%d)", okEnv.creator.calls)
	}
	if dupEnv.creator.calls != 0 {
		t.Errorf("the duplicate must mint no session row (calls=%d)", dupEnv.creator.calls)
	}
}

// --- U11: uniform password work — one decoy on the duplicate branch -------

func TestRegisterPOSTUniformTiming(t *testing.T) {
	okEnv := newRegisterEnv(t, nil, nil, nil, nil, nil)
	okEnv.do(t, "POST", registerURL(), a6Form(), originOK)

	dupEnv := newRegisterEnv(t, nil, nil, &fakeWriter{create: directoryCreate}, nil, nil)
	dupForm := a6Form()
	dupForm["email"] = "taken@example.com"
	dupEnv.do(t, "POST", registerURL(), dupForm, originOK)

	// The success branch's argon2 lives INSIDE CreateSelf (the directory
	// hashes); the duplicate branch runs exactly one decoy check so the two
	// branches do the same amount of work (032ea §8 Q5 A).
	if okEnv.creds.calls != 0 {
		t.Errorf("the success branch runs no decoy check, got %d", okEnv.creds.calls)
	}
	if dupEnv.creds.calls != 1 {
		t.Errorf("the duplicate branch must run exactly one decoy check, got %d", dupEnv.creds.calls)
	}
}

// --- U12: A7 without a session restarts at A6, never 500 ------------------

func TestProfileGETWithoutSessionRedirects(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil) // resolver answers nil
	rec := env.do(t, "GET", profileURL(), nil, nil)
	requireStatus(t, rec, http.StatusFound)
	if loc := rec.Header().Get("Location"); loc != "/t/"+testTenantSlug+"/register" {
		t.Errorf("Location = %q, want /register", loc)
	}
}

// --- U13: A7 preserves submitted values on field errors -------------------

func TestProfilePOSTPreservesValuesOnError(t *testing.T) {
	writer := &fakeWriter{
		updateErrs: []directorycontract.FieldError{{Pointer: "/given_name", Detail: "must not be empty"}},
	}
	reader := &fakeReader{acct: directorycontract.AccountProfile{
		UserMetadata: json.RawMessage(`{"department":"Engineering"}`),
	}}
	fields := []directorycontract.FieldDescriptor{
		{Name: "given_name", Kind: "string", DisplayName: "Given name", Required: true},
		{Name: "department", Kind: "string", DisplayName: "Department", ReadOnly: true},
	}
	env := newRegisterEnv(t, nil, &fakeAttrs{fields: fields}, writer, reader, liveSession())
	rec := env.do(t, "POST", profileURL(), map[string]string{"given_name": "Ada"}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	if !strings.Contains(body, "must not be empty") {
		t.Errorf("summary must carry the field verdict:\n%s", body)
	}
	if !strings.Contains(body, `href="#given_name"`) {
		t.Errorf("the anchor must land on the failed control:\n%s", body)
	}
	if !strings.Contains(body, `value="Ada"`) {
		t.Errorf("the submitted value must be preserved:\n%s", body)
	}
	if !strings.Contains(body, "Engineering") {
		t.Errorf("a read-only row must be restored from the stored bag:\n%s", body)
	}
}

// --- U14: next step — OIDC request present vs absent ----------------------

func TestNextAfterProfileOIDCBranch(t *testing.T) {
	sess := liveSession()
	reader := &fakeReader{acct: directorycontract.AccountProfile{Email: "new@example.com", PasswordSet: true}}
	env := newRegisterEnv(t, nil, nil, nil, reader, sess)
	st := seedState("req-1")
	env.signin.states["req-1"] = &st

	rec := env.do(t, "POST", profileURL()+"?authRequestID=req-1", map[string]string{}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/"+testTenantSlug+"/consent?authRequestID=req-1" {
		t.Errorf("Location = %q, want /consent", loc)
	}
	if len(env.signin.proofs) != 1 {
		t.Fatalf("expected one sign-in proof, got %d", len(env.signin.proofs))
	}
	proof := env.signin.proofs[0]
	if proof.NextStep != "consent" {
		t.Errorf("NextStep = %q, want consent", proof.NextStep)
	}
	if len(proof.AMR) != 1 || proof.AMR[0] != amrPassword {
		t.Errorf("AMR = %v, want [pwd] (PasswordSet)", proof.AMR)
	}
	if proof.Identifier == nil || *proof.Identifier != "new@example.com" {
		t.Errorf("Identifier must carry the canonical email")
	}
	// Q8 = A: session #1 is ended before /consent.
	if env.resolver.endCalls != 1 || env.resolver.endReasons[0] != "logout" {
		t.Errorf("session #1 must be ended with reason logout (calls=%d reasons=%v)",
			env.resolver.endCalls, env.resolver.endReasons)
	}
}

func TestNextAfterProfileStandaloneGoesToAccount(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, liveSession())
	rec := env.do(t, "POST", profileURL(), map[string]string{}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/"+testTenantSlug+"/account" {
		t.Errorf("Location = %q, want /account", loc)
	}
	if len(env.signin.proofs) != 0 {
		t.Errorf("no proof may be written without an auth request")
	}
	if env.resolver.endCalls != 0 {
		t.Errorf("no session may be ended on the standalone path")
	}
}

func TestNextAfterProfileConsumedRowIs404NoExit(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, liveSession())
	rec := env.do(t, "POST", profileURL()+"?authRequestID=gone", map[string]string{}, originOK)
	requireStatus(t, rec, http.StatusNotFound)
	requireNoBody(t, rec, `href="/t/`+testTenantSlug+`/login`)
}

// --- U15: RegisterLimiter is a separate instance --------------------------

func TestRegisterLimiterSeparateFromLogin(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	env.regLim.allow = false
	rec := env.do(t, "POST", registerURL(), a6Form(), originOK)
	requireStatus(t, rec, http.StatusTooManyRequests)
	if got := rec.Header().Get("Retry-After"); got != loginRetryAfter {
		t.Errorf("Retry-After = %q, want %q", got, loginRetryAfter)
	}
	if env.lim.calls != 0 {
		t.Errorf("the login limiter must be untouched by a registration attempt (%d calls)", env.lim.calls)
	}
	if env.writer.creates != 0 {
		t.Errorf("a throttled attempt must never reach CreateSelf")
	}
}

// --- U16: the registration cookie is Secure = !Insecure -------------------

func TestRegisterCookieSecureMatrix(t *testing.T) {
	for _, tc := range []struct {
		name     string
		insecure bool
		want     bool
	}{
		{"secure", false, true},
		{"insecure", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newRegisterEnv(t, func(d Deps) Deps {
				d.Insecure = tc.insecure
				return d
			}, nil, nil, nil, nil)
			rec := env.do(t, "POST", registerURL(), a6Form(), originOK)
			requireStatus(t, rec, http.StatusSeeOther)
			cookies := rec.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("expected one cookie, got %d", len(cookies))
			}
			if cookies[0].Secure != tc.want {
				t.Errorf("Secure = %v, want %v", cookies[0].Secure, tc.want)
			}
		})
	}
}

// --- U17: contract.FieldError marshals like the HTTP shape ---------------

func TestFieldErrorJSONShape(t *testing.T) {
	got, err := json.Marshal(directorycontract.FieldError{Pointer: "/email", Detail: "invalid"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(got) != `{"pointer":"/email","detail":"invalid"}` {
		t.Errorf("shape = %s", got)
	}
}

// --- U18: CreateUserSelfRequest cannot name app_metadata -----------------

func TestCreateUserSelfRequestHasNoAppMetadata(t *testing.T) {
	typ := reflect.TypeOf(directorycontract.CreateUserSelfRequest{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if strings.Contains(strings.ToLower(f.Name), "appmetadata") {
			t.Fatalf("CreateUserSelfRequest must not expose %q (032ea D-E4)", f.Name)
		}
		if tag := f.Tag.Get("json"); strings.Contains(tag, "app_metadata") {
			t.Fatalf("CreateUserSelfRequest must not tag %q as app_metadata", f.Name)
		}
	}
}

// --- U19: method → password fields, and the passkey option gate ----------

func TestRegisterMethodPasskeyOmitsPasswords(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	form := map[string]string{"email": "new@example.com", "name": "New User", "method": "passkey"}
	rec := env.do(t, "POST", registerURL(), form, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if env.writer.creates != 1 {
		t.Fatalf("CreateSelf calls = %d, want 1", env.writer.creates)
	}
	if env.writer.lastReq.Password != "" {
		t.Errorf("a passkey submission must carry no password, got %q", env.writer.lastReq.Password)
	}
	if len(env.creator.last.AMR) != 0 {
		t.Errorf("AMR = %v, want none for a passkey account", env.creator.last.AMR)
	}
	if env.creator.last.AuthMethod != "" {
		t.Errorf("AuthMethod = %q, want empty for a passkey account", env.creator.last.AuthMethod)
	}
}

func TestRegisterPagePasskeyOptionGate(t *testing.T) {
	t.Run("enabled", func(t *testing.T) {
		env := newRegisterEnv(t, func(d Deps) Deps {
			d.PasskeyGate = PasskeyDeps{Enabled: true}
			return d
		}, nil, nil, nil, nil)
		body := env.do(t, "GET", registerURL(), nil, nil).Body.String()
		if !strings.Contains(body, `value="passkey"`) {
			t.Errorf("passkey option must render when enabled:\n%s", body)
		}
		if strings.Index(body, `value="passkey"`) > strings.Index(body, `value="password"`) {
			t.Errorf("the passkey option is drawn first (021b §A6)")
		}
		if !strings.Contains(body, `value="password" checked`) {
			t.Errorf("the default method stays password:\n%s", body)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		env := newRegisterEnv(t, func(d Deps) Deps {
			d.PasskeyGate = PasskeyDeps{Enabled: false}
			return d
		}, nil, nil, nil, nil)
		body := env.do(t, "GET", registerURL(), nil, nil).Body.String()
		if strings.Contains(body, `value="passkey"`) {
			t.Errorf("passkey option must be absent when WebAuthn is unservable:\n%s", body)
		}
		if !strings.Contains(body, `value="password" checked`) {
			t.Errorf("the sole option must be checked:\n%s", body)
		}
	})
}

func TestRegisterMethodPasswordRendersBothPasswords(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	body := env.do(t, "GET", registerURL(), nil, nil).Body.String()
	for _, want := range []string{`name="password"`, `name="confirm"`, `autocomplete="new-password"`} {
		if !strings.Contains(body, want) {
			t.Errorf("password method must render %q:\n%s", want, body)
		}
	}
}

// --- U20: the name row lives on A6, never on A7 --------------------------

func TestRegisterNameRowPlacement(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	body := env.do(t, "GET", registerURL(), nil, nil).Body.String()
	if !strings.Contains(body, `name="name"`) {
		t.Errorf("A6 must render the Full name row:\n%s", body)
	}
	if !strings.Contains(body, "Full name") {
		t.Errorf("the label is pinned to \"Full name\" (032ea §8 Q3):\n%s", body)
	}

	// A7 renders the compiled bag only: `name` is reserved, so it can never
	// be a descriptor and a fixed Full-name row would be a second authority.
	fields := []directorycontract.FieldDescriptor{{Name: "given_name", Kind: "string", DisplayName: "Given name"}}
	env2 := newRegisterEnv(t, nil, &fakeAttrs{fields: fields}, nil, nil, liveSession())
	body2 := env2.do(t, "GET", profileURL(), nil, nil).Body.String()
	if strings.Contains(body2, `name="name"`) {
		t.Errorf("A7 must not render a fixed Full name row:\n%s", body2)
	}
	if !strings.Contains(body2, `name="given_name"`) {
		t.Errorf("A7 must render the compiled bag:\n%s", body2)
	}
}

func TestRegisterPOSTEmptyNameRejected(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	form := a6Form()
	form["name"] = ""
	rec := env.do(t, "POST", registerURL(), form, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	if !strings.Contains(body, "must not be empty") {
		t.Errorf("an empty name must be rejected by the directory:\n%s", body)
	}
	if !strings.Contains(body, `href="#name"`) {
		t.Errorf("the anchor must land on the name control:\n%s", body)
	}
}

// --- U21: ErrNoActiveSchema is the only error that means "empty" ---------

func TestRegistrationSchemaNoActiveSchema(t *testing.T) {
	env := newRegisterEnv(t, nil, &fakeAttrs{fieldsErr: directorycontract.ErrNoActiveSchema}, nil, nil, liveSession())
	if rec := env.do(t, "GET", registerURL(), nil, nil); rec.Code != http.StatusOK {
		t.Errorf("A6 must render with no published schema, got %d", rec.Code)
	}
	rec := env.do(t, "GET", profileURL(), nil, nil)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/"+testTenantSlug+"/account" {
		t.Errorf("Location = %q, want /account", loc)
	}
}

// --- U22: fixed verdict order method → presence → equality --------------

func TestRegisterPOSTVerdictOrder(t *testing.T) {
	t.Run("unknown method wins", func(t *testing.T) {
		env := newRegisterEnv(t, nil, nil, nil, nil, nil)
		form := a6Form()
		form["method"] = "magic"
		form["password"] = ""
		rec := env.do(t, "POST", registerURL(), form, originOK)
		requireStatus(t, rec, http.StatusUnprocessableEntity)
		body := rec.Body.String()
		if !strings.Contains(body, "choose how you would like to sign in") {
			t.Errorf("the method verdict must win:\n%s", body)
		}
		if strings.Contains(body, "must not be empty") {
			t.Errorf("no password verdict may be reached:\n%s", body)
		}
	})
	t.Run("empty password second", func(t *testing.T) {
		env := newRegisterEnv(t, nil, nil, nil, nil, nil)
		form := a6Form()
		form["password"] = ""
		form["confirm"] = ""
		rec := env.do(t, "POST", registerURL(), form, originOK)
		requireStatus(t, rec, http.StatusUnprocessableEntity)
		if !strings.Contains(rec.Body.String(), "must not be empty") {
			t.Errorf("the presence verdict must fire:\n%s", rec.Body.String())
		}
		if env.writer.creates != 0 {
			t.Errorf("no CreateSelf call may happen")
		}
	})
	t.Run("passkey forces both empty", func(t *testing.T) {
		env := newRegisterEnv(t, nil, nil, nil, nil, nil)
		form := map[string]string{
			"email": "new@example.com", "name": "New User", "method": "passkey",
			"password": "typed", "confirm": "different",
		}
		rec := env.do(t, "POST", registerURL(), form, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if env.writer.creates != 1 {
			t.Fatalf("CreateSelf calls = %d, want 1", env.writer.creates)
		}
		if env.writer.lastReq.Password != "" {
			t.Errorf("a passkey body must be forced to empty, got %q", env.writer.lastReq.Password)
		}
	})
}

// --- U23: the self-wrapping sentinel ------------------------------------

func TestDescriptorFieldSelfWrapping(t *testing.T) {
	selfWrapping := []directorycontract.FieldDescriptor{
		{Name: "flag", Kind: "boolean", DisplayName: "Flag"},
		{Name: "pick", Kind: "enum", Enum: []string{"a", "b"}, DisplayName: "Pick"},
		{Name: "tags", Kind: "array", DisplayName: "Tags"},
		{Name: "owner", Kind: "string", DisplayName: "Owner", ReadOnly: true},
	}
	for _, d := range selfWrapping {
		row, err := descriptorField(d, nil, "")
		if err != nil {
			t.Fatalf("%s: %v", d.Name, err)
		}
		if row.Label != "" {
			t.Errorf("%s (%s) must be self-wrapping: Label = %q", d.Name, d.Kind, row.Label)
		}
	}
	wrapped := []directorycontract.FieldDescriptor{
		{Name: "given", Kind: "string", DisplayName: "Given"},
		{Name: "mail", Kind: "email", DisplayName: "Mail"},
		{Name: "wide", Kind: "enum", Enum: []string{"a", "b", "c", "d", "e"}, DisplayName: "Wide"},
	}
	for _, d := range wrapped {
		row, err := descriptorField(d, nil, "")
		if err != nil {
			t.Fatalf("%s: %v", d.Name, err)
		}
		if row.Label == "" {
			t.Errorf("%s (%s) must be a-field wrapped", d.Name, d.Kind)
		}
	}
}

// --- U24: value encoding per kind ---------------------------------------

func TestReadDescriptorEncoding(t *testing.T) {
	cases := []struct {
		name  string
		desc  directorycontract.FieldDescriptor
		form  map[string]string
		want  string
		lines []string
	}{
		{"blank string is null", directorycontract.FieldDescriptor{Name: "a", Kind: "string"}, nil, "null", nil},
		{"blank number is null", directorycontract.FieldDescriptor{Name: "a", Kind: "number"}, nil, "null", nil},
		{"blank date is null", directorycontract.FieldDescriptor{Name: "a", Kind: "date"}, nil, "null", nil},
		{"string", directorycontract.FieldDescriptor{Name: "a", Kind: "string"},
			map[string]string{"a": " hi "}, `"hi"`, []string{"hi"}},
		{"number", directorycontract.FieldDescriptor{Name: "a", Kind: "number"},
			map[string]string{"a": "42"}, "42", []string{"42"}},
		{"boolean true", directorycontract.FieldDescriptor{Name: "a", Kind: "boolean"},
			map[string]string{"a": "true"}, "true", []string{"true"}},
		{"boolean unchecked", directorycontract.FieldDescriptor{Name: "a", Kind: "boolean"},
			nil, "false", []string{"false"}},
		{"array lines", directorycontract.FieldDescriptor{Name: "a", Kind: "array"},
			map[string]string{"a": " one \n\ntwo\n"}, `["one","two"]`, []string{"one", "two"}},
		{"array all blank", directorycontract.FieldDescriptor{Name: "a", Kind: "array"},
			map[string]string{"a": "\n  \n"}, "null", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines, raw := readDescriptor(tc.desc, formRequest(t, tc.form))
			if string(raw) != tc.want {
				t.Errorf("raw = %s, want %s", raw, tc.want)
			}
			if !reflect.DeepEqual(lines, tc.lines) {
				t.Errorf("lines = %v, want %v", lines, tc.lines)
			}
		})
	}
}

func TestProfileInputOmitsReadOnly(t *testing.T) {
	fields := []directorycontract.FieldDescriptor{
		{Name: "given", Kind: "string"},
		{Name: "owner", Kind: "string", ReadOnly: true},
	}
	input, submitted := profileInput(fields, formRequest(t, map[string]string{"given": "Ada", "owner": "tampered"}))
	if _, ok := input["owner"]; ok {
		t.Errorf("a read-only descriptor must never be written")
	}
	if _, ok := submitted["owner"]; ok {
		t.Errorf("a read-only descriptor must not be collected")
	}
	if string(input["given"]) != `"Ada"` {
		t.Errorf("given = %s, want \"Ada\"", input["given"])
	}
}

func TestDecodeStoredBag(t *testing.T) {
	bag := decodeStoredBag(json.RawMessage(`{"tags":["a","b"],"given":"Ada","n":3,"gone":null}`))
	if !reflect.DeepEqual(bag["tags"], []string{"a", "b"}) {
		t.Errorf("tags = %v", bag["tags"])
	}
	if !reflect.DeepEqual(bag["given"], []string{"Ada"}) {
		t.Errorf("given = %v", bag["given"])
	}
	if !reflect.DeepEqual(bag["n"], []string{"3"}) {
		t.Errorf("n = %v", bag["n"])
	}
	if bag["gone"] != nil {
		t.Errorf("gone = %v, want nil", bag["gone"])
	}
	if got := decodeStoredBag(nil); len(got) != 0 {
		t.Errorf("an absent bag must decode empty, got %v", got)
	}
	if got := decodeStoredBag(json.RawMessage(`not json`)); len(got) != 0 {
		t.Errorf("an unparsable bag must decode empty, got %v", got)
	}
}

// --- A8: passkey step transitions ---------------------------------------

func passkeyEnv(t *testing.T, sess *session.Session) *registerEnv {
	t.Helper()
	return newRegisterEnv(t, func(d Deps) Deps {
		d.PasskeyGate = PasskeyDeps{Enabled: true}
		return d
	}, nil, nil, nil, sess)
}

func TestPasskeySkipAndContinueBothExit(t *testing.T) {
	for _, action := range []string{"skip", "continue"} {
		t.Run(action, func(t *testing.T) {
			env := passkeyEnv(t, liveSession())
			rec := env.do(t, "POST", passkeyURL(), map[string]string{"action": action}, originOK)
			requireStatus(t, rec, http.StatusSeeOther)
			// Never back to A8 — that would loop (032ea §6.4a).
			if loc := rec.Header().Get("Location"); loc == "/t/"+testTenantSlug+"/register/passkey" {
				t.Errorf("A8 must never redirect to itself")
			}
		})
	}
}

func TestPasskeyUnknownActionRejected(t *testing.T) {
	env := passkeyEnv(t, liveSession())
	rec := env.do(t, "POST", passkeyURL(), map[string]string{"action": "later"}, originOK)
	requireStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "Unknown action") {
		t.Errorf("the terminal page must carry the copy:\n%s", rec.Body.String())
	}
}

func TestPasskeyPOSTRequiresSession(t *testing.T) {
	env := passkeyEnv(t, nil)
	rec := env.do(t, "POST", passkeyURL(), map[string]string{"action": "skip"}, originOK)
	requireStatus(t, rec, http.StatusFound)
}

// A8 is unreachable when the tenant cannot serve a ceremony: a direct GET or
// POST takes the terminal exit rather than rendering an offer with no route
// behind its create hook (in-session critic F3).
func TestPasskeyStepUnreachableWhenDisabled(t *testing.T) {
	disabled := func(d Deps) Deps {
		d.PasskeyGate = PasskeyDeps{Enabled: false}
		return d
	}
	t.Run("GET", func(t *testing.T) {
		env := newRegisterEnv(t, disabled, nil, nil, nil, liveSession())
		rec := env.do(t, "GET", passkeyURL(), nil, nil)
		requireStatus(t, rec, http.StatusSeeOther)
		if strings.Contains(rec.Body.String(), "Why a passkey?") {
			t.Errorf("a disabled tenant must not be offered A8:\n%s", rec.Body.String())
		}
	})
	t.Run("POST", func(t *testing.T) {
		env := newRegisterEnv(t, disabled, nil, nil, nil, liveSession())
		rec := env.do(t, "POST", passkeyURL(), map[string]string{"action": "skip"}, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if loc := rec.Header().Get("Location"); loc == "/t/"+testTenantSlug+"/register/passkey" {
			t.Errorf("A8 must never redirect to itself")
		}
	})
}

func TestPasskeyGETConfirmState(t *testing.T) {
	env := passkeyEnv(t, liveSession())
	plain := env.do(t, "GET", passkeyURL(), nil, nil).Body.String()
	if !strings.Contains(plain, "Why a passkey?") {
		t.Errorf("the offer state must render:\n%s", plain)
	}
	if !strings.Contains(plain, "data-a-passkey-create") {
		t.Errorf("the create hook must be present:\n%s", plain)
	}
	if !strings.Contains(plain, "Skip for now") {
		t.Errorf("Skip must be unconditional:\n%s", plain)
	}
	confirmed := env.do(t, "GET", passkeyURL()+"?created=1", nil, nil).Body.String()
	if !strings.Contains(confirmed, "Passkey created") {
		t.Errorf("the confirmation state must render:\n%s", confirmed)
	}
	if strings.Contains(confirmed, "data-a-passkey-create") {
		t.Errorf("the confirmation state must not offer the hook again:\n%s", confirmed)
	}
}

// --- A1: the create-account alternate ------------------------------------

func TestLoginPageOffersCreateAccount(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1"))
	body := env.do(t, "GET", loginURL("req-1"), nil, nil).Body.String()
	if !strings.Contains(body, "New here? Create an account") {
		t.Errorf("A1 must offer the registration link (032ea §8 Q13):\n%s", body)
	}
	if !strings.Contains(body, "/register?authRequestID=req-1") {
		t.Errorf("the link must preserve the request query:\n%s", body)
	}
}

// --- deny-closed: unwired seams -----------------------------------------

func TestRegisterPOSTDenyClosedWithoutSeams(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(Deps) Deps
	}{
		{"no writer", func(d Deps) Deps { d.Users = nil; return d }},
		{"no session creator", func(d Deps) Deps { d.SessionCreate = nil; return d }},
		{"no credential verifier", func(d Deps) Deps { d.Credentials = nil; return d }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newRegisterEnv(t, tc.mutate, nil, nil, nil, nil)
			rec := env.do(t, "POST", registerURL(), a6Form(), originOK)
			requireStatus(t, rec, http.StatusInternalServerError)
		})
	}
}

func TestRegisterGETDenyClosedWithoutSchema(t *testing.T) {
	env := newRegisterEnv(t, func(d Deps) Deps { d.Attrs = nil; return d }, nil, nil, nil, nil)
	requireStatus(t, env.do(t, "GET", registerURL(), nil, nil), http.StatusInternalServerError)
}

func TestProfileGETDenyClosedWithoutAccountReader(t *testing.T) {
	fields := []directorycontract.FieldDescriptor{{Name: "given", Kind: "string"}}
	env := newRegisterEnv(t, func(d Deps) Deps { d.Accounts = nil; return d },
		&fakeAttrs{fields: fields}, nil, nil, liveSession())
	requireStatus(t, env.do(t, "GET", profileURL(), nil, nil), http.StatusInternalServerError)
}

func TestRegisterPOSTSessionFaultIsTerminal(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	env.creator.err = errors.New("db down")
	rec := env.do(t, "POST", registerURL(), a6Form(), originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
}

func TestRegisterPOSTFieldErrorsFromDirectory(t *testing.T) {
	writer := &fakeWriter{createErr: directorycontract.FieldErrors{
		{Pointer: "/username", Detail: "already in use"},
	}}
	env := newRegisterEnv(t, nil, nil, writer, nil, nil)
	rec := env.do(t, "POST", registerURL(), a6Form(), originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), "already in use") {
		t.Errorf("the directory verdict must reach the summary:\n%s", rec.Body.String())
	}
}

func TestRegisterPOSTSameOriginRequired(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, nil)
	rec := env.do(t, "POST", registerURL(), a6Form(), nil)
	requireStatus(t, rec, http.StatusForbidden)
}

func TestProfilePOSTSameOriginRequired(t *testing.T) {
	env := newRegisterEnv(t, nil, nil, nil, nil, liveSession())
	rec := env.do(t, "POST", profileURL(), map[string]string{}, nil)
	requireStatus(t, rec, http.StatusForbidden)
}

// --- ui field error mapping ---------------------------------------------

func TestUIFieldErrorsTrimsPointer(t *testing.T) {
	got := uiFieldErrors([]directorycontract.FieldError{{Pointer: "/given_name", Detail: "bad"}})
	want := []ui.FieldError{{ID: "given_name", Message: "bad"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("uiFieldErrors = %+v, want %+v", got, want)
	}
}
