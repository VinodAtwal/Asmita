package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	authncontract "github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/recovery"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/webauthn"
)

// --- 032ec fakes -------------------------------------------------------------

// fakePasskeys is B5's management seam (032ec §10).
type fakePasskeys struct {
	creds   []authncontract.PasskeyCredential
	listErr error
	lists   int

	removeExisted   bool
	removeRemaining int
	removeErr       error
	removeCalls     int
	lastRemoveRPID  string
	lastRemoveID    string

	renameExisted bool
	renameErr     error
	renameCalls   int
	lastRenameID  string
	lastRenameLbl string
}

func (f *fakePasskeys) ListCredentials(_ context.Context, _ tenancy.Tenant, _ string) ([]authncontract.PasskeyCredential, error) {
	f.lists++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.creds, nil
}

func (f *fakePasskeys) RemoveCredential(_ context.Context, _ tenancy.Tenant, rpID, _, id string) (bool, int, error) {
	f.removeCalls++
	f.lastRemoveRPID, f.lastRemoveID = rpID, id
	return f.removeExisted, f.removeRemaining, f.removeErr
}

func (f *fakePasskeys) RenameCredential(_ context.Context, _ tenancy.Tenant, _, id, label string) (bool, error) {
	f.renameCalls++
	f.lastRenameID, f.lastRenameLbl = id, label
	return f.renameExisted, f.renameErr
}

// fakeCodes is B4's confirmation-code engine (032ec §9.2/§9.3).
type fakeCodes struct {
	issueCalls  int
	issueErr    error
	lastIssueTo string
	lastIssueTp string

	notifyCalls  int
	notifyErr    error
	lastNotifyTo string

	applyCalls   int
	applyRemoved string
	applyErr     error
	lastApplyTp  string
}

func (f *fakeCodes) IssueIdentifierChangeCode(_ context.Context, _ tenancy.Tenant, _, typ, to, _ string) error {
	f.issueCalls++
	f.lastIssueTp, f.lastIssueTo = typ, to
	return f.issueErr
}

func (f *fakeCodes) NotifyIdentifierTaken(_ context.Context, _ tenancy.Tenant, _, to string) error {
	f.notifyCalls++
	f.lastNotifyTo = to
	return f.notifyErr
}

func (f *fakeCodes) ApplyIdentifierChange(_ context.Context, _ tenancy.Tenant, _, typ, _ string) (string, error) {
	f.applyCalls++
	f.lastApplyTp = typ
	return f.applyRemoved, f.applyErr
}

// fakeAccountAudit is B3's authn-side audit seam.
type fakeAccountAudit struct {
	calls   int
	subject string
	err     error
}

func (f *fakeAccountAudit) PasswordChanged(_ context.Context, _ tenancy.Tenant, subject string) error {
	f.calls++
	f.subject = subject
	return f.err
}

// fakeSessionRead is contract.SessionReader (B1's posture row, B8's list, B9's
// grants). It records the current-session marker flows puts on the context so
// the "This device" wiring (032ed §15 C17) is provable.
type fakeSessionRead struct {
	sessions []authncontract.SessionSummary
	err      error

	grants   []authncontract.GrantSummary
	grantErr error

	lastCurrent string
}

func (f *fakeSessionRead) ListSessions(ctx context.Context, _ string) ([]authncontract.SessionSummary, error) {
	f.lastCurrent = session.CurrentSessionID(ctx)
	return f.sessions, f.err
}

func (f *fakeSessionRead) ListGrants(context.Context, string) ([]authncontract.GrantSummary, error) {
	return f.grants, f.grantErr
}

// fakeSessionWriter is contract.SessionWriter (B3/B4 revocation + B8/B9).
type fakeSessionWriter struct {
	revokeOthers int
	lastSubject  string
	lastKeep     string
	err          error

	revokes      int
	lastRevokeID string
	revokeErr    error

	grantRevokes   int
	lastGrantID    string
	lastGrantSubj  string
	grantRevokeErr error
}

func (f *fakeSessionWriter) Revoke(_ context.Context, subject, id string) error {
	f.revokes++
	f.lastSubject, f.lastRevokeID = subject, id
	return f.revokeErr
}

func (f *fakeSessionWriter) RevokeAllOthers(_ context.Context, subject, current string) error {
	f.revokeOthers++
	f.lastSubject, f.lastKeep = subject, current
	return f.err
}

func (f *fakeSessionWriter) RevokeGrant(_ context.Context, subject, clientID string) error {
	f.grantRevokes++
	f.lastGrantSubj, f.lastGrantID = subject, clientID
	return f.grantRevokeErr
}

// fakeGlobalRevoker is contract.GlobalRevoker (A14 "sign out everywhere", B10's
// containment).
type fakeGlobalRevoker struct {
	calls   int
	subject string
	err     error
}

func (f *fakeGlobalRevoker) RevokeAllForSubject(_ context.Context, subject string) error {
	f.calls++
	f.subject = subject
	return f.err
}

// fakeClients is contract.ClientReader for A15's attributable branch.
type fakeClients struct {
	cl    authncontract.Client
	err   error
	calls int
}

func (f *fakeClients) Client(_ context.Context, _ tenancy.Tenant, clientID string) (authncontract.Client, error) {
	f.calls++
	if f.err != nil {
		return authncontract.Client{}, f.err
	}
	if f.cl.ClientID != clientID {
		return authncontract.Client{}, authncontract.ErrClientNotFound
	}
	return f.cl, nil
}

// countingStepUp delegates to the production freshness checker by default (so
// every existing step-up test keeps its behaviour) while recording each call,
// so "the gate was not consulted" is assertable (U5) and a test can force the
// verdict or a fault.
type countingStepUp struct {
	delegate bool
	need     bool
	err      error

	calls      int
	lastAction string
	lastSess   *session.Session
}

func (c *countingStepUp) Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (bool, error) {
	c.calls++
	c.lastAction, c.lastSess = action, s
	if c.delegate {
		return DefaultStepUpChecker{}.Check(ctx, t, s, action)
	}
	return c.need, c.err
}

// --- harness ----------------------------------------------------------------

// centreEnv is the account centre with every 032ec seam wired.
type centreEnv struct {
	*testEnv
	mfa      *fakeMFA
	reader   *fakeReader
	writer   *fakeWriter
	attrs    *fakeAttrs
	passkeys *fakePasskeys
	codes    *fakeCodes
	audit    *fakeAccountAudit
	sessRead *fakeSessionRead
	revoker  *fakeSessionWriter
	resolver *fakeSessions
	global   *fakeGlobalRevoker
	clients  *fakeClients
	stepUp   *countingStepUp
}

func newCentreEnv(t *testing.T, sess *session.Session) *centreEnv {
	t.Helper()
	e := &centreEnv{
		mfa:      &fakeMFA{totpStatus: mfa.TOTPStatus{Enabled: true}, hasCodes: true},
		reader:   &fakeReader{},
		writer:   &fakeWriter{subject: "user-1"},
		attrs:    &fakeAttrs{},
		passkeys: &fakePasskeys{},
		codes:    &fakeCodes{},
		audit:    &fakeAccountAudit{},
		sessRead: &fakeSessionRead{},
		revoker:  &fakeSessionWriter{},
		resolver: &fakeSessions{sess: sess},
		global:   &fakeGlobalRevoker{},
		clients:  &fakeClients{},
		stepUp:   &countingStepUp{delegate: true},
	}
	e.testEnv = newTestEnv(t, func(d Deps) Deps {
		d.MFA = e.mfa
		d.Sessions = e.resolver
		d.StepUp = e.stepUp
		d.ReauthLimiter = &staticLimiter{allow: true}
		d.Attrs = e.attrs
		d.Users = e.writer
		d.Accounts = e.reader
		d.Passkeys = e.passkeys
		d.PasskeyGate = PasskeyDeps{Enabled: true}
		d.RPID = func(context.Context) (string, error) { return "id.test", nil }
		d.SessionRead = e.sessRead
		d.Revoker = e.revoker
		d.GlobalRevoker = e.global
		d.Clients = e.clients
		d.AccountAudit = e.audit
		d.IdentifierCodes = e.codes
		d.AccountIdentifiersURL = func(context.Context) string {
			return "https://id.test/account/identifiers"
		}
		return d
	})
	e.eff = tenantconfig.Effective{Policies: map[tenantconfig.Key]any{}}
	return e
}

func accountURL(route string) string { return "/t/" + testTenantSlug + "/account" + route }

func staleSession() *session.Session {
	s := liveSession()
	s.AuthTime = time.Now().Add(-10 * time.Minute).UTC()
	return s
}

// --- U1 ---------------------------------------------------------------------

// B1 renders the identity line from AccountProfile and never echoes user text
// it does not control: the name is escaped and the status is mapped onto this
// package's own copy.
func TestAccountHomeIdentityLine(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.reader.acct = directorycontract.AccountProfile{
		Name:     `Ann <script>alert(1)</script>`,
		Username: "ann", Email: "ann@example.test", Region: "local",
		Status: "active", PasswordSet: true,
	}
	rec := env.do(t, http.MethodGet, accountURL(""), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("identity name rendered unescaped")
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("identity name missing/escaped wrong:\n%.600s", body)
	}

	env.reader.acct.Status = "<b>superuser</b>"
	rec = env.do(t, http.MethodGet, accountURL(""), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body = rec.Body.String()
	if strings.Contains(body, "superuser") {
		t.Fatal("unknown status echoed verbatim")
	}
	if !strings.Contains(body, "disabled") {
		t.Fatalf("non-active status must render the disabled marker:\n%.600s", body)
	}
}

// --- U2 ---------------------------------------------------------------------

// Each posture reader fails ALONE: its row degrades to the retry affordance
// while the other four still render (E17/A) — the hub never blanks.
func TestAccountHomePostureDegradesAlone(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	cases := []struct {
		name string
		arm  func(*centreEnv)
	}{
		{"password", func(e *centreEnv) { e.reader.err = boom }},
		{"authenticator", func(e *centreEnv) { e.mfa.statusErr = boom }},
		{"passkeys", func(e *centreEnv) { e.passkeys.listErr = boom }},
		{"backup codes", func(e *centreEnv) { e.mfa.lookupErrG = boom }},
		{"sessions", func(e *centreEnv) { e.sessRead.err = boom }},
	}
	labels := []string{"Password", "Authenticator app", "Passkeys", "Backup codes", "Active sessions"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCentreEnv(t, liveSession())
			env.reader.acct = directorycontract.AccountProfile{Name: "Ann", Status: "active"}
			tc.arm(env)
			rec := env.do(t, http.MethodGet, accountURL(""), nil, nil)
			requireStatus(t, rec, http.StatusOK)
			body := rec.Body.String()
			// html/template escapes the apostrophe in the fixed copy.
			if !strings.Contains(body, "load this row.") {
				t.Fatalf("%s: degraded row copy missing:\n%.600s", tc.name, body)
			}
			if !strings.Contains(body, accountRetryText) {
				t.Fatalf("%s: retry link missing", tc.name)
			}
			for _, l := range labels {
				if !strings.Contains(body, l) {
					t.Errorf("%s: row %q vanished with one failing reader", tc.name, l)
				}
			}
		})
	}
}

// --- U3/U4/U5 ---------------------------------------------------------------

func b2Attrs() *fakeAttrs {
	return &fakeAttrs{fields: []directorycontract.FieldDescriptor{
		{Name: "department", Kind: "string", Required: true, WritableBy: "self", DisplayName: "Department"},
		{Name: "employee_number", Kind: "string", WritableBy: "self", DisplayName: "Employee number"},
		{Name: "cost_centre", Kind: "string", Sensitive: true, WritableBy: "self", DisplayName: "Cost centre"},
		{Name: "manager_title", Kind: "string", ReadOnly: true, WritableBy: "none", DisplayName: "Title"},
	}}
}

// U3: one form per group, each with its own Save and Cancel (E18/A).
func TestAccountProfileOneFormPerGroup(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	*env.attrs = *b2Attrs()
	env.reader.acct = directorycontract.AccountProfile{Name: "Ann", Status: "active"}
	rec := env.do(t, http.MethodGet, accountURL("/profile"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if got := strings.Count(body, `name="group"`); got != 4 {
		t.Fatalf("group forms = %d, want 4 (name + required + additional + sensitive):\n%.800s", got, body)
	}
	for _, g := range []string{profileGroupName, profileGroupRequired, profileGroupAdditional, profileGroupSensitive} {
		if !strings.Contains(body, `value="`+g+`"`) {
			t.Errorf("missing form for group %q", g)
		}
	}
	if got := strings.Count(body, ">Save<"); got != 4 {
		t.Errorf("Save buttons = %d, want 4", got)
	}
	if got := strings.Count(body, ">Cancel<"); got != 4 {
		t.Errorf("Cancel links = %d, want 4", got)
	}
}

// U4: a writable_by=none attribute is static text WITH its reason and NO input
// control (O4).
func TestAccountProfileReadOnlyAttributeIsText(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	*env.attrs = *b2Attrs()
	env.reader.acct = directorycontract.AccountProfile{
		Name: "Ann", Status: "active",
		UserMetadata: []byte(`{"manager_title":"Staff Engineer"}`),
	}
	rec := env.do(t, http.MethodGet, accountURL("/profile"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, "Staff Engineer") {
		t.Fatalf("read-only value not rendered as text:\n%.800s", body)
	}
	if !strings.Contains(body, readonlyHintCopy) {
		t.Errorf("read-only reason %q missing", readonlyHintCopy)
	}
	if strings.Contains(body, `name="manager_title"`) {
		t.Error("read-only attribute rendered an input control")
	}
}

// U5: identifiers are read-only on B2 with one link to B4 (N9).
func TestAccountProfileIdentifiersAreReadOnly(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.reader.acct = directorycontract.AccountProfile{
		Name: "Ann", Status: "active",
		Identifiers: []directorycontract.IdentifierRow{
			{Type: "username", Value: "ann", Verified: true, Enabled: true},
		},
	}
	rec := env.do(t, http.MethodGet, accountURL("/profile"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, accountIdentifiersLink) {
		t.Fatalf("identifier change link missing:\n%.600s", body)
	}
	if !strings.Contains(body, `href="/t/acme/account/identifiers"`) {
		t.Error("identifier link does not point at B4")
	}
	if strings.Contains(body, `name="username"`) {
		t.Error("identifier rendered an editable input on B2")
	}
}

// --- U6/U7 ------------------------------------------------------------------

// U6: a rejected group POST re-renders with 422, the summary anchor, and the
// submitted value preserved.
func TestAccountProfilePOSTFieldError(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	*env.attrs = *b2Attrs()
	env.reader.acct = directorycontract.AccountProfile{Name: "Ann", Status: "active"}
	env.writer.updateErrs = []directorycontract.FieldError{
		{Pointer: "/employee_number", Detail: "must be at most 12 characters"},
	}
	rec := env.do(t, http.MethodPost, accountURL("/profile"), map[string]string{
		"group": profileGroupAdditional, "employee_number": "1234567890123",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	if !strings.Contains(body, "must be at most 12 characters") {
		t.Fatalf("field error missing:\n%.800s", body)
	}
	if !strings.Contains(body, `href="#employee_number"`) {
		t.Error("summary anchor does not point at the failing control")
	}
	if !strings.Contains(body, `value="1234567890123"`) {
		t.Error("submitted value not preserved on 422")
	}
	if env.writer.updates != 1 {
		t.Errorf("UpdateProfile calls = %d, want 1", env.writer.updates)
	}
}

// U7: B2 never names app_metadata — neither in the request type nor in what it
// submits to the directory.
func TestAccountProfileNeverTouchesAppMetadata(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeOf(accountProfileForm{})
	for i := 0; i < typ.NumField(); i++ {
		if strings.Contains(strings.ToLower(typ.Field(i).Name), "app") {
			t.Fatalf("accountProfileForm carries %q", typ.Field(i).Name)
		}
	}

	env := newCentreEnv(t, liveSession())
	*env.attrs = *b2Attrs()
	env.reader.acct = directorycontract.AccountProfile{Name: "Ann", Status: "active"}
	rec := env.do(t, http.MethodPost, accountURL("/profile"), map[string]string{
		"group":                profileGroupAdditional,
		"employee_number":      "4242",
		"app_metadata[secret]": "leak",
	}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if env.writer.updates != 1 {
		t.Fatalf("UpdateProfile calls = %d, want 1", env.writer.updates)
	}
	if len(env.writer.lastUpdate) != 1 {
		t.Fatalf("submitted keys = %v, want exactly the group's own", keysOf(env.writer.lastUpdate))
	}
	for k := range env.writer.lastUpdate {
		if strings.Contains(k, "app_metadata") {
			t.Fatalf("app_metadata reached the directory: %q", k)
		}
	}
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// --- U8/U9/U10/U11 ----------------------------------------------------------

// U8: B3 GET without fresh auth renders the A13 modal for the password change,
// and the change form is behind it.
func TestPasswordGETStepUpModal(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, staleSession())
	rec := env.do(t, http.MethodGet, accountURL("/password"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, `name="action" value="`+ActionPasswordChange+`"`) {
		t.Fatalf("step-up modal missing for %s:\n%.800s", ActionPasswordChange, body)
	}
	if !strings.Contains(body, `name="password"`) {
		t.Error("modal re-auth password control missing")
	}
	if !strings.Contains(body, "Confirm it&#39;s you before changing your password") {
		t.Errorf("modal title does not name the action")
	}
}

// U9: mismatch and short passwords are 422s anchored on the control the user
// sees.
func TestPasswordPOSTClientChecks(t *testing.T) {
	t.Parallel()
	t.Run("mismatch", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		rec := env.do(t, http.MethodPost, accountURL("/password"), map[string]string{
			"new_password": "correct horse battery", "password_confirm": "correct horse batteries",
		}, originOK)
		requireStatus(t, rec, http.StatusUnprocessableEntity)
		body := rec.Body.String()
		if !strings.Contains(body, passwordMismatchCopy) {
			t.Fatalf("mismatch copy missing:\n%.600s", body)
		}
		if !strings.Contains(body, `href="#password_confirm"`) {
			t.Error("mismatch not anchored on password_confirm")
		}
		if env.writer.updates != 0 {
			t.Error("mismatch reached the directory")
		}
	})
	t.Run("short", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		rec := env.do(t, http.MethodPost, accountURL("/password"), map[string]string{
			"new_password": "short", "password_confirm": "short",
		}, originOK)
		requireStatus(t, rec, http.StatusUnprocessableEntity)
		body := rec.Body.String()
		if !strings.Contains(body, passwordShortCopy) {
			t.Fatalf("short copy missing:\n%.600s", body)
		}
		if !strings.Contains(body, `href="#new_password"`) {
			t.Error("short verdict not anchored on new_password")
		}
	})
}

// U10: success revokes every OTHER session exactly once and the notice names
// the side-effect (E24/A).
func TestPasswordPOSTRevokesOthers(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	rec := env.do(t, http.MethodPost, accountURL("/password"), map[string]string{
		"new_password": "correct horse battery", "password_confirm": "correct horse battery",
	}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/acme/account/password?changed=1" {
		t.Fatalf("Location = %q", loc)
	}
	if env.revoker.revokeOthers != 1 {
		t.Fatalf("RevokeAllOthers calls = %d, want 1", env.revoker.revokeOthers)
	}
	if env.revoker.lastKeep != "sess-1" || env.revoker.lastSubject != "user-1" {
		t.Errorf("revoked with (%q, %q), want (user-1, sess-1)",
			env.revoker.lastSubject, env.revoker.lastKeep)
	}
	if env.audit.calls != 1 {
		t.Errorf("authn-side audit calls = %d, want 1", env.audit.calls)
	}

	rec = env.do(t, http.MethodGet, accountURL("/password")+"?changed=1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), passwordChangedCopy) {
		t.Errorf("success notice does not name the side-effect")
	}
}

// U11: B3 has no current-password control at all (E23/A) — not in the page
// type, not in the rendered form.
func TestPasswordPageHasNoCurrentPassword(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeOf(ui.AccountPasswordPage{})
	for i := 0; i < typ.NumField(); i++ {
		if strings.Contains(strings.ToLower(typ.Field(i).Name), "current") {
			t.Fatalf("AccountPasswordPage carries %q", typ.Field(i).Name)
		}
	}
	env := newCentreEnv(t, liveSession())
	rec := env.do(t, http.MethodGet, accountURL("/password"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if strings.Contains(body, `name="current_password"`) ||
		strings.Contains(body, `autocomplete="current-password"`) {
		t.Fatal("B3 renders a current-password control")
	}
}

// --- U12/U13/U14/U15 --------------------------------------------------------

func b4Account() directorycontract.AccountProfile {
	return directorycontract.AccountProfile{
		Name: "Ann", Status: "active", Email: "ann@example.test",
		Identifiers: []directorycontract.IdentifierRow{
			{Type: "username", Value: "ann", Verified: true, Enabled: true},
			{Type: "email", Value: "ann@example.test", Verified: true, Enabled: true},
		},
		EnabledIdentifierTypes: []string{"username", "email"},
	}
}

// U12: a fresh session reaches AddIdentifier; a stale one is sent to the
// step-up first and never touches the directory.
func TestIdentifiersChangeStepUpGate(t *testing.T) {
	t.Parallel()
	t.Run("fresh", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		env.reader.acct = b4Account()
		rec := env.do(t, http.MethodPost, accountURL("/identifiers"), map[string]string{
			"type": "email", "value": "new@example.test",
		}, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if loc := rec.Header().Get("Location"); loc != "/t/acme/account/identifiers?pending=email" {
			t.Fatalf("Location = %q", loc)
		}
		if env.writer.added != 1 {
			t.Fatalf("AddIdentifier calls = %d, want 1", env.writer.added)
		}
		if env.codes.issueCalls != 1 || env.codes.lastIssueTo != "new@example.test" {
			t.Errorf("code issued %d times to %q", env.codes.issueCalls, env.codes.lastIssueTo)
		}
	})
	t.Run("stale", func(t *testing.T) {
		env := newCentreEnv(t, staleSession())
		env.reader.acct = b4Account()
		rec := env.do(t, http.MethodPost, accountURL("/identifiers"), map[string]string{
			"type": "email", "value": "new@example.test",
		}, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if loc := rec.Header().Get("Location"); loc != "/t/acme/account/identifiers?stepup="+ActionEmailPhoneChange {
			t.Fatalf("Location = %q", loc)
		}
		if env.writer.added != 0 {
			t.Fatal("stale session reached the directory")
		}
	})
}

// U13: a taken value answers EXACTLY like a free one — same status, location
// and body — while the notice goes out on both branches and no code row is
// written for the taken value (§8 Q5 = A).
func TestIdentifiersTakenIsIndistinguishable(t *testing.T) {
	t.Parallel()
	free := newCentreEnv(t, liveSession())
	free.reader.acct = b4Account()
	taken := newCentreEnv(t, liveSession())
	taken.reader.acct = b4Account()
	taken.writer.addErr = directorycontract.ErrIdentifierTaken

	form := map[string]string{"type": "email", "value": "new@example.test"}
	recFree := free.do(t, http.MethodPost, accountURL("/identifiers"), form, originOK)
	recTaken := taken.do(t, http.MethodPost, accountURL("/identifiers"), form, originOK)

	requireStatus(t, recFree, http.StatusSeeOther)
	requireStatus(t, recTaken, http.StatusSeeOther)
	if a, b := recFree.Header().Get("Location"), recTaken.Header().Get("Location"); a != b {
		t.Fatalf("locations differ: free=%q taken=%q", a, b)
	}
	if !bytes.Equal(recFree.Body.Bytes(), recTaken.Body.Bytes()) {
		t.Fatalf("bodies differ:\nfree=%.300s\ntaken=%.300s",
			recFree.Body.String(), recTaken.Body.String())
	}
	if free.codes.issueCalls != 1 || free.codes.notifyCalls != 0 {
		t.Errorf("free branch: issue=%d notify=%d, want 1/0",
			free.codes.issueCalls, free.codes.notifyCalls)
	}
	if taken.codes.issueCalls != 0 || taken.codes.notifyCalls != 1 {
		t.Errorf("taken branch: issue=%d notify=%d, want 0/1",
			taken.codes.issueCalls, taken.codes.notifyCalls)
	}
}

// U14: the pending region says the old value stays valid and the old row is
// still listed as verified.
func TestIdentifiersPendingRegion(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.reader.acct = directorycontract.AccountProfile{
		Name: "Ann", Status: "active", Email: "ann@example.test",
		Identifiers: []directorycontract.IdentifierRow{
			{Type: "username", Value: "ann", Verified: true, Enabled: true},
			{Type: "email", Value: "ann@example.test", Verified: true, Enabled: true},
			{Type: "email", Value: "new@example.test", Verified: false, Enabled: true},
		},
		EnabledIdentifierTypes: []string{"username", "email"},
	}
	rec := env.do(t, http.MethodGet, accountURL("/identifiers"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, "old stays valid until you confirm") {
		t.Fatalf("pending note missing:\n%.800s", body)
	}
	if !strings.Contains(body, "Pending email change") {
		t.Error("pending region not rendered for the unverified row")
	}
	if !strings.Contains(body, "verified") || !strings.Contains(body, "pending") {
		t.Error("badges do not distinguish the verified row from the pending one")
	}
}

// U21: the registration identifier (032ea Q5: unverified, no code ever issued)
// is NOT a pending change — no code form and no "old stays valid" note, because
// there is no predecessor and nothing to confirm yet.
func TestIdentifiersRegistrationRowIsNotAPendingChange(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.reader.acct = directorycontract.AccountProfile{
		Name: "Ann", Status: "active", Email: "ann@example.test",
		Identifiers: []directorycontract.IdentifierRow{
			{Type: "email", Value: "ann@example.test", Verified: false, Enabled: true},
		},
		EnabledIdentifierTypes: []string{"email"},
	}
	rec := env.do(t, http.MethodGet, accountURL("/identifiers"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if strings.Contains(body, "Pending email change") {
		t.Fatalf("a registration row must not render a confirm form:\n%.800s", body)
	}
	if strings.Contains(body, "old stays valid until you confirm") {
		t.Error("the registration row has no predecessor to keep valid")
	}
	if !strings.Contains(body, "pending") {
		t.Error("the unverified row must still carry the pending badge")
	}
	if !strings.Contains(body, `name="type" value="email"`) {
		t.Error("the change form is still offered")
	}
}

// U15: an invalid confirmation code answers with the single uniform copy.
func TestIdentifiersConfirmInvalidCode(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.reader.acct = b4Account()
	env.codes.applyErr = recovery.ErrCodeInvalid
	rec := env.do(t, http.MethodPost, accountURL("/identifiers/confirm"), map[string]string{
		"type": "email", "code": "AAAA-BBBB",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), identifiersCodeInvalid) {
		t.Fatalf("uniform rejection copy missing:\n%.600s", rec.Body.String())
	}
}

// U22: a directory value verdict (its one /identifier_value pointer) is
// re-anchored onto the control that failed, so the 422 renders inline on the
// field and the summary never links at a missing anchor.
func TestIdentifiersInvalidValueAnchorsField(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.reader.acct = b4Account()
	env.writer.addErr = directorycontract.FieldErrors{
		{Pointer: "/identifier_value", Detail: "is not a valid value"},
	}
	rec := env.do(t, http.MethodPost, accountURL("/identifiers"), map[string]string{
		"type": "email", "value": "not-an-email",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	body := rec.Body.String()
	if !strings.Contains(body, `id="email-error"`) {
		t.Fatalf("the value verdict is not anchored on the field:\n%.800s", body)
	}
	if strings.Contains(body, "identifier_value") {
		t.Error("the summary still points at an anchor that does not exist")
	}
	if env.codes.issueCalls != 0 || env.codes.notifyCalls != 0 {
		t.Errorf("a rejected value issued mail: issue=%d notify=%d",
			env.codes.issueCalls, env.codes.notifyCalls)
	}
}

// --- U16/U17/U18/U19/U20 ----------------------------------------------------

func sampleCred(id, label, aaguidName string) authncontract.PasskeyCredential {
	return authncontract.PasskeyCredential{
		ID: id, Subject: "user-1", RPID: "id.test",
		Label: label, AAGUIDName: aaguidName,
		Transports: []string{"internal"}, BackupEligible: true,
		CreatedAt: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC),
	}
}

// U16: B5 remove behind the step-up never reaches the store before re-auth.
func TestPasskeyRemoveStepUpGate(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, staleSession())
	env.passkeys.creds = []authncontract.PasskeyCredential{sampleCred("cred-1", "", "YubiKey")}
	rec := env.do(t, http.MethodPost, accountURL("/passkeys/remove"),
		map[string]string{"id": "cred-1"}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/acme/account/passkeys?stepup="+ActionPasskeyRemove {
		t.Fatalf("Location = %q", loc)
	}
	if env.passkeys.removeCalls != 0 {
		t.Fatal("remove reached the store before re-auth")
	}
}

// U17: the lock-out strip warns when one method remains, and the Remove button
// stays enabled (E22/A) — a warning, never a block.
func TestPasskeyLockoutWarnsWithoutBlocking(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.mfa.totpStatus = mfa.TOTPStatus{}
	env.mfa.hasCodes = false
	env.passkeys.creds = []authncontract.PasskeyCredential{sampleCred("cred-1", "Laptop", "")}
	rec := env.do(t, http.MethodGet, accountURL("/passkeys"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, passkeysLockoutCopy) {
		t.Fatalf("lock-out strip missing:\n%.800s", body)
	}
	if !strings.Contains(body, `action="/t/acme/account/passkeys/remove"`) {
		t.Error("Remove form is not rendered — the warning blocked the action")
	}
	t.Run("no passkeys means nothing to lock out", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		env.mfa.totpStatus = mfa.TOTPStatus{}
		env.mfa.hasCodes = false
		rec := env.do(t, http.MethodGet, accountURL("/passkeys"), nil, nil)
		requireStatus(t, rec, http.StatusOK)
		if strings.Contains(rec.Body.String(), passkeysLockoutCopy) {
			t.Error("the removal warning renders on a page with no passkeys")
		}
	})
}

// U18: at credential_max the create CTA is disabled with the cap copy; below
// it, the ceremony hook renders.
func TestPasskeyCreateCapGuard(t *testing.T) {
	t.Parallel()
	t.Run("at cap", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		env.eff = tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
			webauthn.KeyCredentialMax: 2,
		}}
		env.passkeys.creds = []authncontract.PasskeyCredential{
			sampleCred("cred-1", "A", ""), sampleCred("cred-2", "B", ""),
		}
		rec := env.do(t, http.MethodGet, accountURL("/passkeys"), nil, nil)
		requireStatus(t, rec, http.StatusOK)
		body := rec.Body.String()
		if !strings.Contains(body, "Limit reached (2 of 2)") {
			t.Fatalf("cap copy missing:\n%.800s", body)
		}
		btn := buttonLine(body, "data-a-passkey-create")
		if !strings.Contains(btn, "disabled") {
			t.Errorf("create CTA not disabled at the cap: %q", btn)
		}
	})
	t.Run("below cap", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		env.eff = tenantconfig.Effective{Policies: map[tenantconfig.Key]any{
			webauthn.KeyCredentialMax: 2,
		}}
		env.passkeys.creds = []authncontract.PasskeyCredential{sampleCred("cred-1", "A", "")}
		rec := env.do(t, http.MethodGet, accountURL("/passkeys"), nil, nil)
		requireStatus(t, rec, http.StatusOK)
		btn := buttonLine(rec.Body.String(), "data-a-passkey-create")
		if btn == "" {
			t.Fatal("ceremony hook missing below the cap")
		}
		if strings.Contains(btn, "disabled") {
			t.Errorf("create CTA disabled below the cap: %q", btn)
		}
	})
}

// buttonLine returns the line carrying marker, or "".
func buttonLine(body, marker string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, marker) {
			return line
		}
	}
	return ""
}

// U19: the label falls back to the authenticator's name, then to "Passkey".
func TestPasskeyLabelFallback(t *testing.T) {
	t.Parallel()
	t.Run("aaguid name", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		env.passkeys.creds = []authncontract.PasskeyCredential{sampleCred("cred-1", "", "YubiKey 5 NFC")}
		rec := env.do(t, http.MethodGet, accountURL("/passkeys"), nil, nil)
		requireStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), "YubiKey 5 NFC") {
			t.Fatal("AAGUID name fallback missing")
		}
	})
	t.Run("generic", func(t *testing.T) {
		env := newCentreEnv(t, liveSession())
		env.passkeys.creds = []authncontract.PasskeyCredential{sampleCred("cred-1", "", "")}
		rec := env.do(t, http.MethodGet, accountURL("/passkeys"), nil, nil)
		requireStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), ">Passkey<") {
			t.Fatal("generic fallback missing")
		}
	})
}

// U20: the flow trims the submitted label, and an over-long one is a PRG
// notice — never a silent truncation and never a stored value.
func TestPasskeyRenameTrimsAndRejectsLongLabels(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.passkeys.creds = []authncontract.PasskeyCredential{sampleCred("cred-1", "Old", "")}
	env.passkeys.renameExisted = true
	rec := env.do(t, http.MethodPost, accountURL("/passkeys/rename"),
		map[string]string{"id": "cred-1", "label": "   Home key   "}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if env.passkeys.lastRenameLbl != "Home key" {
		t.Fatalf("stored label = %q, want trimmed %q", env.passkeys.lastRenameLbl, "Home key")
	}

	env.passkeys.renameErr = webauthn.ErrLabelTooLong
	rec = env.do(t, http.MethodPost, accountURL("/passkeys/rename"),
		map[string]string{"id": "cred-1", "label": strings.Repeat("x", webauthn.LabelMaxRunes+1)}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); loc != "/t/acme/account/passkeys?error=label_too_long" {
		t.Fatalf("Location = %q", loc)
	}

	rec = env.do(t, http.MethodGet, accountURL("/passkeys")+"?error=label_too_long", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), passkeysLabelTooLong) {
		t.Fatal("over-long label notice missing")
	}
}
