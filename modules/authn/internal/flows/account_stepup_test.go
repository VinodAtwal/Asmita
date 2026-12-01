package flows

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// --- 033 U6 -----------------------------------------------------------------

// validResume accepts tenant-relative account paths only — never a scheme,
// host, backslash, "..", or a non-clean path (D15).
func TestValidResume(t *testing.T) {
	for _, p := range []string{"/account", "/account/authenticator", "/account/backup-codes"} {
		if !validResume(p) {
			t.Errorf("validResume(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"//evil", "/account/../../x", "https://evil", `/\evil`,
		"/accounts", "", "/account?x=..", "/account/", "/account/../x"} {
		if validResume(p) {
			t.Errorf("validResume(%q) = true, want false", p)
		}
	}
}

// --- 033 U7 -----------------------------------------------------------------

// DefaultStepUpChecker: deny-closed on nil/zero/unknown, 5-minute freshness
// window, AAL never a shortcut (AAL2 + stale still demands step-up).
func TestDefaultStepUpChecker(t *testing.T) {
	c := DefaultStepUpChecker{}
	ctx := context.Background()
	stale := time.Now().Add(-6 * time.Minute)
	fresh := time.Now().Add(-30 * time.Second)

	if need, err := c.Check(ctx, testTenant, nil, ActionTOTPDisable); err != nil || !need {
		t.Errorf("nil session: need=%v err=%v, want true,nil", need, err)
	}
	if need, err := c.Check(ctx, testTenant, &session.Session{AAL: 2}, ActionTOTPDisable); err != nil || !need {
		t.Errorf("zero AuthTime: need=%v err=%v, want true,nil", need, err)
	}
	if need, err := c.Check(ctx, testTenant, &session.Session{AuthTime: fresh}, "not_a_real_action"); err != nil || !need {
		t.Errorf("unknown action: need=%v err=%v, want true,nil", need, err)
	}
	if need, err := c.Check(ctx, testTenant, &session.Session{AuthTime: fresh}, ActionTOTPDisable); err != nil || need {
		t.Errorf("fresh: need=%v err=%v, want false,nil", need, err)
	}
	if need, err := c.Check(ctx, testTenant, &session.Session{AuthTime: fresh}, ActionBackupCodesRegen); err != nil || need {
		t.Errorf("fresh regen: need=%v err=%v, want false,nil", need, err)
	}
	if need, err := c.Check(ctx, testTenant, &session.Session{AuthTime: stale}, ActionBackupCodesRegen); err != nil || !need {
		t.Errorf("stale: need=%v err=%v, want true,nil", need, err)
	}
	if need, err := c.Check(ctx, testTenant, &session.Session{AuthTime: stale, AAL: 2, ACR: acrAAL2},
		ActionTOTPDisable); err != nil || !need {
		t.Errorf("AAL2+stale: need=%v err=%v, want true,nil (AAL is not a shortcut)", need, err)
	}
}

// --- 033 U8 -----------------------------------------------------------------

// stepUpTitles covers exactly the actions wired so far (033 B6/B7, 032ec
// B3/B4/B5, 032ed's A14/B8/B9/B10 + the TOTP-setup gate); an unknown key reads
// as no-modal-data, and readStepUp never maps unknown query input onto modal
// state (never reflected).
func TestStepUpTitlesAndReadStepUp(t *testing.T) {
	if len(stepUpTitles) != 11 {
		t.Fatalf("stepUpTitles has %d entries, want exactly 11", len(stepUpTitles))
	}
	for _, a := range []string{ActionTOTPDisable, ActionTOTPSetup, ActionBackupCodesRegen,
		ActionPasswordChange, ActionEmailPhoneChange, ActionPasskeyAdd, ActionPasskeyRemove,
		ActionSessionsRevokeAll, ActionConnectedAppsRevoke, ActionAccountDeactivate,
		ActionAccountDelete} {
		if stepUpTitles[a] == "" {
			t.Errorf("stepUpTitles[%q] = \"\", want the fixed header copy", a)
		}
	}
	// U25: the TOTP-setup gate is only usable because its title exists —
	// readStepUp renders no modal for an empty title, which would turn the new
	// gate into a redirect loop.
	if got := stepUpTitles[ActionTOTPSetup]; got != "before adding your authenticator app" {
		t.Errorf("stepUpTitles[ActionTOTPSetup] = %q, want the fixed copy", got)
	}
	if got := stepUpTitles["not_a_real_action"]; got != "" {
		t.Errorf("stepUpTitles[unknown] = %q, want \"\"", got)
	}

	cases := []struct {
		rawQuery string
		want     stepUpState
	}{
		{"", stepUpState{}},
		{"stepup=", stepUpState{}},
		{"stepup=evil", stepUpState{}},
		{"stepup=done", stepUpState{Notice: stepUpDoneNotice}},
		{"stepup=totp_disable", stepUpState{Action: ActionTOTPDisable}},
		{"stepup=backup_codes_regen&reauth_error=1",
			stepUpState{Action: ActionBackupCodesRegen, Failed: true}},
		{"stepup=done&reauth_error=1", stepUpState{Notice: stepUpDoneNotice}},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(http.MethodGet, "/account/authenticator?"+tc.rawQuery, nil)
		got := readStepUp(r)
		if got != tc.want {
			t.Errorf("readStepUp(%q) = %+v, want %+v", tc.rawQuery, got, tc.want)
		}
	}
}

// --- 033 U12 ----------------------------------------------------------------

// mfaRemembered is deny-closed: no cookie ⇒ false, nil seam ⇒ false; a valid
// cookie reaches the seam with its value (subject-bound inside the seam).
func TestMFARemembered(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "http://app.test/login", nil)
	if (&handler{}).mfaRemembered(r, testTenant, "user-1") {
		t.Error("no cookie ⇒ true, want false")
	}

	fm := &fakeMFA{rememberUsed: true}
	rWith := httptest.NewRequest(http.MethodPost, "http://app.test/login", nil)
	rWith.AddCookie(&http.Cookie{
		Name:  session.RememberCookieNameFor(rWith.Context(), true),
		Value: "v1.1700000000.abc123",
	})
	h := &handler{deps: Deps{MFA: fm}}
	if !h.mfaRemembered(rWith, testTenant, "user-1") {
		t.Error("valid cookie + seam ⇒ false, want true")
	}
	if fm.usedCalls != 1 {
		t.Errorf("RememberUsed calls = %d, want 1", fm.usedCalls)
	}

	// nil seam with a present cookie ⇒ false (never a skip through a hole).
	hNil := &handler{}
	if hNil.mfaRemembered(rWith, testTenant, "user-1") {
		t.Error("nil seam with cookie ⇒ true, want false")
	}
}

// --- 033 U13 ----------------------------------------------------------------

// The shipped nav is exactly the pages that exist, and every Path maps onto a
// dispatch case in handleAccount — a nav link without a route fails here (the
// dead-link guard, D11).
func TestAccountNavItemsMatchDispatch(t *testing.T) {
	items := accountNavItems()
	wantLabels := []string{"Overview", "Profile", "Password", "Identifiers", "Passkeys",
		"Authenticator app", "Backup codes", "Sessions", "Connected apps", "Danger zone"}
	if len(items) != len(wantLabels) {
		t.Fatalf("accountNavItems = %d items, want %d", len(items), len(wantLabels))
	}
	// The rest switch handleAccount dispatches on (TrimPrefix /account, TrimSuffix /).
	dispatched := map[string]bool{
		"": true, "/profile": true, "/password": true, "/identifiers": true,
		"/passkeys": true, "/authenticator": true, "/backup-codes": true,
		"/sessions": true, "/apps": true, "/danger": true,
	}
	for i, it := range items {
		if it.Label != wantLabels[i] {
			t.Errorf("items[%d].Label = %q, want %q", i, it.Label, wantLabels[i])
		}
		rest := strings.TrimSuffix(strings.TrimPrefix(it.Path, "/account"), "/")
		if !dispatched[rest] {
			t.Errorf("nav path %q maps to %q, which handleAccount does not dispatch", it.Path, rest)
		}
	}
}

// --- account env ------------------------------------------------------------

// fakeSessions is the account-surface SessionResolver (033 D5) for unit
// tests: a fixed session plus recording write seams.
type fakeSessions struct {
	sess        *session.Session
	resolveErr  error
	reauthErr   error
	endErr      error
	reauthCalls int
	endCalls    int
	endReasons  []string
}

func (f *fakeSessions) Resolve(*http.Request) (*session.Session, error) {
	return f.sess, f.resolveErr
}

func (f *fakeSessions) Reauthenticate(_ context.Context, id, action string) error {
	f.reauthCalls++
	_ = id
	_ = action
	return f.reauthErr
}

func (f *fakeSessions) EndSession(_ context.Context, _ string, reason string) error {
	f.endCalls++
	f.endReasons = append(f.endReasons, reason)
	return f.endErr
}

// accountEnv is a flows handler with the account seams wired: MFA fake,
// session resolver, default step-up checker (fresh ⇒ pass) and a counting
// reauth limiter.
type accountEnv struct {
	*testEnv
	mfa      *fakeMFA
	reLim    *staticLimiter
	resolver *fakeSessions
}

func newAccountEnv(t *testing.T, fm *fakeMFA, pol tenantconfig.Effective, sess *session.Session) *accountEnv {
	t.Helper()
	resolver := &fakeSessions{sess: sess}
	reLim := &staticLimiter{allow: true}
	env := newTestEnv(t, func(d Deps) Deps {
		d.MFA = fm
		d.Sessions = resolver
		d.StepUp = DefaultStepUpChecker{}
		d.ReauthLimiter = reLim
		return d
	})
	env.eff = pol
	return &accountEnv{testEnv: env, mfa: fm, resolver: resolver, reLim: reLim}
}

func liveSession() *session.Session {
	return &session.Session{
		ID: "sess-1", Subject: "user-1", Active: true,
		AuthTime: time.Now().UTC(), ExpiresAt: time.Now().Add(time.Hour).UTC(),
	}
}

// --- 033 U18 ----------------------------------------------------------------

// Lock-out guard on B6 Remove: only Required + verified enrolment + zero
// active codes refuses; every other combination reaches DeleteTOTP.
func TestAuthenticatorRemoveLockoutGuard(t *testing.T) {
	for _, tc := range []struct {
		name     string
		pol      tenantconfig.Effective
		status   mfa.TOTPStatus
		hasCodes bool
		wantPath string
		wantDels int
	}{
		{"required + verified + no codes refuses",
			requiredPolicy(), mfa.TOTPStatus{Enabled: true}, false,
			"error=last_factor", 0},
		{"policy off allows",
			tenantconfig.Effective{}, mfa.TOTPStatus{Enabled: true}, false,
			"done=removed", 1},
		{"codes exist allows",
			requiredPolicy(), mfa.TOTPStatus{Enabled: true}, true,
			"done=removed", 1},
		{"totp off allows",
			requiredPolicy(), mfa.TOTPStatus{}, false,
			"done=removed", 1},
	} {
		fm := &fakeMFA{totpStatus: tc.status, hasCodes: tc.hasCodes}
		env := newAccountEnv(t, fm, tc.pol, liveSession())
		rec := env.do(t, http.MethodPost, "/t/acme/account/authenticator",
			map[string]string{"action": "remove"}, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if got := rec.Header().Get("Location"); !strings.Contains(got, tc.wantPath) {
			t.Errorf("%s: Location = %q, want it to contain %q", tc.name, got, tc.wantPath)
		}
		if fm.deleteCalls != tc.wantDels {
			t.Errorf("%s: DeleteTOTP calls = %d, want %d", tc.name, fm.deleteCalls, tc.wantDels)
		}
	}
}

// --- 033 U19 ----------------------------------------------------------------

// renderStepUpError: invalid action or resume is a 404 with NO Location
// (unvalidated input is never a redirect target); a valid pair PRGs back with
// the fixed query only.
func TestRenderStepUpErrorValidated(t *testing.T) {
	h := &handler{}
	base := "http://app.test/account/authenticator"
	newReq := func(target string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, target, nil)
		return r.WithContext(issuer.WithPathPrefix(r.Context(), "/t/acme"))
	}

	rec := httptest.NewRecorder()
	h.renderStepUpError(rec, newReq(base), "evil_action", "/account")
	requireStatus(t, rec, http.StatusNotFound)
	if loc := rec.Header().Get("Location"); loc != "" {
		t.Errorf("unknown action: Location = %q, want empty", loc)
	}

	rec = httptest.NewRecorder()
	h.renderStepUpError(rec, newReq(base), ActionTOTPDisable, "https://evil")
	requireStatus(t, rec, http.StatusNotFound)
	if loc := rec.Header().Get("Location"); loc != "" {
		t.Errorf("invalid resume: Location = %q, want empty", loc)
	}

	rec = httptest.NewRecorder()
	h.renderStepUpError(rec, newReq(base), ActionTOTPDisable, "/account/authenticator")
	requireStatus(t, rec, http.StatusSeeOther)
	want := "/t/acme/account/authenticator?stepup=totp_disable&reauth_error=1"
	if loc := rec.Header().Get("Location"); loc != want {
		t.Errorf("Location = %q, want %q", loc, want)
	}
}

// --- 033 D14 -----------------------------------------------------------------

// stepUpModal carries the structured data the design reserves for tests (D14):
// the known action, the server-known resume path and the password row, plus
// the embedded Modal's server-rendered Open state and the fixed copy. An
// unknown action yields no modal at all — never reflected input.
func TestStepUpModalStructuredData(t *testing.T) {
	h := &handler{}
	// The mount strips the tenant prefix before flows sees the request
	// (mount.stripTenantPrefix), so the path is tenant-relative here too.
	newReq := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/account/authenticator", nil)
		return r.WithContext(issuer.WithPathPrefix(r.Context(), "/t/acme"))
	}

	if m, err := h.stepUpModal(newReq(),
		stepUpState{Action: "evil_action"}); err != nil || m != nil {
		t.Fatalf("unknown action: modal = %v, err = %v, want (nil, nil)", m, err)
	}
	if m, err := h.stepUpModal(newReq(),
		stepUpState{}); err != nil || m != nil {
		t.Fatalf("absent action: modal = %v, err = %v, want (nil, nil)", m, err)
	}

	m, err := h.stepUpModal(newReq(),
		stepUpState{Action: ActionTOTPDisable, Failed: true})
	if err != nil {
		t.Fatalf("stepUpModal: %v", err)
	}
	if m.Action != ActionTOTPDisable {
		t.Errorf("Action = %q, want %q", m.Action, ActionTOTPDisable)
	}
	if m.Resume != "/account/authenticator" {
		t.Errorf("Resume = %q, want %q", m.Resume, "/account/authenticator")
	}
	if m.Field.ID != "reauth-password" || m.Field.Label != "Password" {
		t.Errorf("Field = %+v, want the reauth password row", m.Field)
	}
	if m.ID != "stepup-modal" || !m.Open {
		t.Errorf("ID/Open = %q/%v, want stepup-modal/true (server-rendered open)", m.ID, m.Open)
	}
	if want := "Confirm it's you before removing your authenticator app"; m.Title != want {
		t.Errorf("Title = %q, want %q", m.Title, want)
	}
	body := string(m.Body)
	for _, want := range []string{
		"Check your password and try again.", // fixed D14 failure copy (no field echo)
		`name="action" value="` + ActionTOTPDisable + `"`,
		`name="resume" value="/account/authenticator"`,
		`action="/t/acme/reauth"`,
		`autofocus`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Body missing %q:\n%s", want, body)
		}
	}
}

// handleReauth: GET ⇒ 405; a non-stepUpTitles action is a 404 BEFORE the
// limiter spends any budget (D13 ordering); a valid pair runs the limiter and
// the verify seam and PRGs to ?stepup=done.
func TestReauthValidationOrdering(t *testing.T) {
	fm := &fakeMFA{}
	env := newAccountEnv(t, fm, tenantconfig.Effective{}, liveSession())

	// GET ⇒ 405 (no session, no limiter work needed for the answer).
	rec := env.do(t, http.MethodGet, "/t/acme/reauth", nil, originOK)
	requireStatus(t, rec, http.StatusMethodNotAllowed)

	// Unknown action ⇒ 404 with zero limiter spend (env.reLim.calls stays 0).
	rec = env.do(t, http.MethodPost, "/t/acme/reauth",
		map[string]string{"action": "evil_action", "resume": "/account"}, originOK)
	requireStatus(t, rec, http.StatusNotFound)
	if env.reLim.calls != 0 {
		t.Errorf("limiter calls after invalid action = %d, want 0 (validation first)", env.reLim.calls)
	}

	// Invalid resume ⇒ 404, still no limiter spend.
	rec = env.do(t, http.MethodPost, "/t/acme/reauth",
		map[string]string{"action": ActionTOTPDisable, "resume": "https://evil"}, originOK)
	requireStatus(t, rec, http.StatusNotFound)
	if env.reLim.calls != 0 {
		t.Errorf("limiter calls after invalid resume = %d, want 0", env.reLim.calls)
	}

	// Valid pair ⇒ exactly one limiter spend, verify by subject, PRG done.
	rec = env.do(t, http.MethodPost, "/t/acme/reauth",
		map[string]string{"action": ActionTOTPDisable, "resume": "/account/authenticator",
			"password": "hunter2"}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if env.reLim.calls != 1 {
		t.Errorf("limiter calls after valid reauth = %d, want 1", env.reLim.calls)
	}
	loc := rec.Header().Get("Location")
	if want := "/t/acme/account/authenticator?stepup=done"; loc != want {
		t.Errorf("Location = %q, want %q", loc, want)
	}
	if env.resolver.reauthCalls != 1 {
		t.Errorf("Reauthenticate calls = %d, want 1", env.resolver.reauthCalls)
	}
}

// --- 033 I20a ---------------------------------------------------------------

// The shipped default is DenyAllSessions (D5): a deployment that has not
// injected a session resolver (the 032c posture until M2.5 wired it) never
// renders the account surface — /account is the D22 error redirect, and every
// account sub-page is gated the same way.
func TestAccountWithoutSessionResolverDenies(t *testing.T) {
	env := newTestEnv(t, nil) // Deps.Sessions left nil ⇒ Handler installs DenyAllSessions
	env.eff = tenantconfig.Effective{}
	for _, target := range []string{
		"/t/acme/account",
		"/t/acme/account/authenticator",
		"/t/acme/account/backup-codes",
	} {
		rec := env.do(t, http.MethodGet, target, nil, nil)
		requireStatus(t, rec, http.StatusFound)
		loc := rec.Header().Get("Location")
		if !strings.Contains(loc, "/error?error=login_required") {
			t.Errorf("%s: Location = %q, want the login_required error page", target, loc)
		}
	}
}

// --- U27 --------------------------------------------------------------------

// D14 (033): the resume GET after a successful re-auth (?stepup=done) renders
// the fixed confirmation notice, never the modal — on every page this slice
// gates. All three were missing it until the live walk caught it (§15 C37).
func TestStepUpDoneNoticeRendersOnSlicePages(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())

	for _, route := range []string{"/danger", "/sessions", "/apps"} {
		rec := env.do(t, http.MethodGet, accountURL(route)+"?stepup=done", nil, nil)
		requireStatus(t, rec, http.StatusOK)
		requireBody(t, rec, "Confirmed. Continue your action.")
		requireNoBody(t, rec, "reauth-form") // done ⇒ notice, no modal
	}
}
