package flows

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/recovery"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// fakeRecovery is the 032eb engine seam. The handler's job is the response
// shape (uniformity, status, copy, no cookie, no auto-login), so the fake
// records what the handler asked for and answers what a test needs.
type fakeRecovery struct {
	requestErr  error
	requested   []string // addresses, in order
	confirmURLs []string
	floors      int

	rateLimited []string // A11 throttles, in order (034b §3.1 F7)

	consumeSubject string
	consumeErr     error
	consumes       []string

	revokes   int
	revokeErr error
	envOK     bool
}

func (f *fakeRecovery) Request(_ context.Context, _ tenancy.Tenant, email, confirmURL string, equalize func()) error {
	f.requested = append(f.requested, email)
	f.confirmURLs = append(f.confirmURLs, confirmURL)
	if equalize != nil {
		f.floors++
		equalize()
	}
	return f.requestErr
}

func (f *fakeRecovery) Consume(_ context.Context, _ tenancy.Tenant, code, _ string) (string, error) {
	f.consumes = append(f.consumes, code)
	if f.consumeErr != nil {
		return "", f.consumeErr
	}
	return f.consumeSubject, nil
}

func (f *fakeRecovery) Revoke(context.Context, tenancy.Tenant, string) error {
	f.revokes++
	return f.revokeErr
}

func (f *fakeRecovery) RevokeEnvelope(tenancy.Tenant, string) (string, error) {
	return "v1.1700000000.mac", nil
}

func (f *fakeRecovery) CheckRevokeEnvelope(tenancy.Tenant, string, string) bool { return f.envOK }

func (f *fakeRecovery) RecordRateLimited(_ context.Context, _ tenancy.Tenant, email string) error {
	f.rateLimited = append(f.rateLimited, email)
	return nil
}

// recoverEnv is one flows handler with the recovery seams wired.
type recoverEnv struct {
	*testEnv
	rec     *fakeRecovery
	reqLim  *staticLimiter
	confLim *staticLimiter
}

const testConfirmURL = "https://id.test/t/acme/recover/confirm"

func newRecoverEnv(t *testing.T, mutate func(Deps) Deps) *recoverEnv {
	t.Helper()
	rec := &fakeRecovery{consumeSubject: "user-1", envOK: true}
	reqLim := &staticLimiter{allow: true}
	confLim := &staticLimiter{allow: true}
	env := newTestEnv(t, func(d Deps) Deps {
		d.Recovery = rec
		d.RecoverURL = func(context.Context) string { return testConfirmURL }
		d.RecoveryRequestLimiter = reqLim
		d.RecoveryConfirmLimiter = confLim
		if mutate != nil {
			d = mutate(d)
		}
		return d
	})
	return &recoverEnv{testEnv: env, rec: rec, reqLim: reqLim, confLim: confLim}
}

func recoverURL() string { return "/t/" + testTenantSlug + "/recover" }

func confirmURL() string { return "/t/" + testTenantSlug + "/recover/confirm" }

func revokeURL() string { return "/t/" + testTenantSlug + "/recover/revoke" }

// --- A11 --------------------------------------------------------------------

// A11 GET renders the form and marks the recovery link current (so shell-auth
// does not offer "Forgot your password?" from the recovery page itself).
func TestRecoverGETRendersForm(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodGet, recoverURL(), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `name="email"`, "Send reset link")
	if strings.Contains(rec.Body.String(), "Forgot your password?") {
		t.Error("the recovery page must not link to itself")
	}
}

// U8/U9 (HTTP half): an unknown address and a delivered code are the SAME
// response — same status, same bytes once the caller's own input and the
// per-response CSP nonce are normalised — and neither is a redirect.
func TestRecoverPOSTIsUniformAcrossBranches(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	unknown := e.do(t, http.MethodPost, recoverURL(), map[string]string{"email": "nobody@example.com"}, originOK)
	known := e.do(t, http.MethodPost, recoverURL(), map[string]string{"email": "alice@example.com"}, originOK)

	requireStatus(t, unknown, http.StatusOK)
	requireStatus(t, known, http.StatusOK)
	got := normalisePage(unknown.Body.String(), "nobody@example.com")
	want := normalisePage(known.Body.String(), "alice@example.com")
	if got != want {
		t.Fatalf("the two branches render differently:\nunknown=%.600s\nknown=%.600s", got, want)
	}
	requireBody(t, known, "If an account exists for that email")
	if loc := known.Header().Get("Location"); loc != "" {
		t.Fatalf("A11 must not redirect, got Location %q", loc)
	}
	if got := len(e.rec.requested); got != 2 {
		t.Fatalf("engine calls = %d, want 2", got)
	}
	if e.rec.confirmURLs[0] != testConfirmURL {
		t.Fatalf("confirmURL = %q, want the issuer-derived value", e.rec.confirmURLs[0])
	}
}

// normalisePage removes the two things that legitimately differ between two
// responses: the per-response CSP nonce and the address the caller typed.
func normalisePage(body, email string) string {
	if email != "" {
		body = strings.ReplaceAll(body, email, "ADDR")
	}
	return nonceRE.ReplaceAllString(body, `nonce="N"`)
}

var nonceRE = regexp.MustCompile(`nonce="[^"]*"`)

// U10: both branches pay the duration floor.
func TestRecoverPOSTPaysTheFloor(t *testing.T) {
	e := newRecoverEnv(t, nil)
	old := recoveryFloor
	recoveryFloor = 80 * time.Millisecond
	t.Cleanup(func() { recoveryFloor = old })

	for _, email := range []string{"nobody@example.com", "alice@example.com"} {
		start := time.Now()
		rec := e.do(t, http.MethodPost, recoverURL(), map[string]string{"email": email}, originOK)
		requireStatus(t, rec, http.StatusOK)
		if elapsed := time.Since(start); elapsed < recoveryFloor {
			t.Fatalf("%s returned in %s, want ≥ %s (E14/A floor)", email, elapsed, recoveryFloor)
		}
	}
	if e.rec.floors != 2 {
		t.Fatalf("equalize calls = %d, want 2 (both branches)", e.rec.floors)
	}
}

// U11: the throttle answers with the exact copy, no retry count, and the
// sign-in escape is still on the page.
func TestRecoverPOSTThrottled(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, func(d Deps) Deps {
		d.RecoveryRequestLimiter = &staticLimiter{allow: false}
		return d
	})
	rec := e.do(t, http.MethodPost, recoverURL(), map[string]string{"email": "alice@example.com"}, originOK)
	requireStatus(t, rec, http.StatusTooManyRequests)
	requireBody(t, rec, recoveryThrottle, "Back to sign-in")
	if strings.Contains(rec.Body.String(), "second") || strings.Contains(rec.Body.String(), "attempts left") {
		t.Error("the throttle copy must not leak a retry count")
	}
	if len(e.rec.requested) != 0 {
		t.Fatal("a throttled request must not reach the engine")
	}
}

// A malformed address is a 422 with the field error, and never reaches the
// engine (so it can never differ in timing from a real one).
func TestRecoverPOSTRejectsMalformedAddress(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	for _, bad := range []string{"", "no-at-sign", "two@@example.com", "a@b@c.test", "spaces in@example.com"} {
		rec := e.do(t, http.MethodPost, recoverURL(), map[string]string{"email": bad}, originOK)
		requireStatus(t, rec, http.StatusUnprocessableEntity)
		requireBody(t, rec, recoveryBadEmailCopy)
	}
	if len(e.rec.requested) != 0 {
		t.Fatalf("engine calls = %d, want 0 for malformed input", len(e.rec.requested))
	}
}

// A POST with no Origin/Referer is refused (D6 origin defence).
func TestRecoverPOSTWithoutOriginIs403(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, recoverURL(), map[string]string{"email": "alice@example.com"}, nil)
	requireStatus(t, rec, http.StatusForbidden)
	if len(e.rec.requested) != 0 {
		t.Fatal("a cross-origin POST must not reach the engine")
	}
}

// An unwired engine fails closed — never a form that cannot work.
func TestRecoverPOSTUnwiredFailsClosed(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, func(d Deps) Deps {
		d.Recovery = nil
		return d
	})
	rec := e.do(t, http.MethodGet, recoverURL(), nil, nil)
	requireStatus(t, rec, http.StatusInternalServerError)
	requireBody(t, rec, "<html")
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want HTML", ct)
	}
}

// --- A12 --------------------------------------------------------------------

// U14: the confirm page pre-fills the code from the link and forbids referrer
// leakage of that query.
func TestConfirmGETPrefillsAndSuppressesReferrer(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodGet, confirmURL()+"?code=7k2p9q4m", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want no-referrer", got)
	}
	requireBody(t, rec, `value="7K2P-9Q4M"`, `name="password"`, `name="confirm"`, "Set new password")
}

// U13: a password under 15 characters is a 422 on the password field, and the
// engine is never called (a typo must not consume the code).
func TestConfirmPOSTShortPassword(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7K2P-9Q4M", "password": "short", "confirm": "short",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	requireBody(t, rec, recoveryShortCopy, `value="7K2P-9Q4M"`)
	if len(e.rec.consumes) != 0 {
		t.Fatal("a short password must not reach the engine")
	}
}

// U12: a mismatched confirmation is a 422 on the confirm field, values kept.
func TestConfirmPOSTMismatch(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7K2P-9Q4M", "password": "correct horse battery", "confirm": "correct horse batterY",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	requireBody(t, rec, recoveryMismatchCopy, `value="7K2P-9Q4M"`)
	if len(e.rec.consumes) != 0 {
		t.Fatal("a mismatch must not reach the engine")
	}
}

// An empty password says so, rather than reporting "too short".
func TestConfirmPOSTEmptyPassword(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7K2P-9Q4M", "password": "", "confirm": "",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	requireBody(t, rec, recoveryEmptyCopy)
}

// U15: invalid, expired, used and superseded are ONE response — the same
// status, the same copy, the same bytes (no which-state oracle).
func TestConfirmPOSTInvalidCodeIsOneResponse(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, func(d Deps) Deps { return d })
	e.rec.consumeErr = recovery.ErrCodeInvalid

	var first string
	for _, scenario := range []string{"invalid", "expired", "used", "superseded"} {
		rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
			"code": "7K2P-9Q4M", "password": "correct horse battery", "confirm": "correct horse battery",
		}, originOK)
		requireStatus(t, rec, http.StatusUnprocessableEntity)
		requireBody(t, rec, recoveryCodeInvalidCopy)
		body := normalisePage(rec.Body.String(), "")
		if first == "" {
			first = body
			continue
		}
		if body != first {
			t.Fatalf("%s renders differently from the first invalid code", scenario)
		}
	}
	if len(e.rec.consumes) != 4 {
		t.Fatalf("engine calls = %d, want 4", len(e.rec.consumes))
	}
}

// U16: a successful reset never establishes a session (no auto-login) and
// offers the two explicit post-reset actions.
func TestConfirmPOSTSuccessSetsNoCookie(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7k2p9q4m", "password": "correct horse battery", "confirm": "correct horse battery",
	}, originOK)
	requireStatus(t, rec, http.StatusOK)
	if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
		t.Fatalf("a reset must not set a cookie, got %v", got)
	}
	requireBody(t, rec, "Password updated", "Sign out other devices", "Not now", `name="token"`)
	if e.rec.consumes[0] != "7K2P-9Q4M" {
		t.Fatalf("the engine received %q, want the canonical 4-4 form", e.rec.consumes[0])
	}
}

// A directory policy rejection re-renders the form with the directory's own
// field messages (the policy stays the authority).
func TestConfirmPOSTPolicyRejectionRerenders(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	e.rec.consumeErr = fieldErrorsFixture()

	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7K2P-9Q4M", "password": "correct horse battery", "confirm": "correct horse battery",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	requireBody(t, rec, "too common")
}

// U18: an invalid revoke envelope is a 403 and the revoker is never reached.
func TestRevokePOSTInvalidEnvelope(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	e.rec.envOK = false
	rec := e.do(t, http.MethodPost, revokeURL(), map[string]string{
		"subject": "user-1", "token": "v1.bogus.mac",
	}, originOK)
	requireStatus(t, rec, http.StatusForbidden)
	if e.rec.revokes != 0 {
		t.Fatal("an invalid envelope must never reach the revoker")
	}
}

// A valid envelope contains the subject and returns to sign-in.
func TestRevokePOSTValidEnvelope(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, revokeURL(), map[string]string{
		"subject": "user-1", "token": "v1.1700000000.mac",
	}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); !strings.HasSuffix(loc, "/login?recovered=1") {
		t.Fatalf("Location = %q, want the sign-in page", loc)
	}
	if e.rec.revokes != 1 {
		t.Fatalf("revoker calls = %d, want 1", e.rec.revokes)
	}
}

// A GET on the revoke route must never mutate (D25).
func TestRevokeGETIs405(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodGet, revokeURL(), nil, nil)
	requireStatus(t, rec, http.StatusMethodNotAllowed)
	if e.rec.revokes != 0 {
		t.Fatal("a GET must never revoke")
	}
}

// displayRecoveryCode groups the pasted code and folds Crockford aliases.
func TestDisplayRecoveryCode(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"7k2p9q4m":   "7K2P-9Q4M",
		"7K2P-9Q4M":  "7K2P-9Q4M",
		" 7k2p 9q4m": "7K2P-9Q4M",
		"IILL-OO12":  "1111-0012",
		"":           "",
		"short":      "SH0RT",
	}
	for in, want := range cases {
		if got := displayRecoveryCode(in); got != want {
			t.Errorf("displayRecoveryCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// validEmailAddress is the loose shape gate (the directory normaliser stays the
// authority).
func TestValidEmailAddress(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"a@b.test", "first.last+tag@example.co.uk"} {
		if !validEmailAddress(ok) {
			t.Errorf("%q rejected, want accepted", ok)
		}
	}
	for _, bad := range []string{"", "no-at", "@example.com", "a@", "a@b@c", "a b@c.test", "a@b\t.test"} {
		if validEmailAddress(bad) {
			t.Errorf("%q accepted, want rejected", bad)
		}
	}
}

// The confirm POST without Origin is refused.
func TestConfirmPOSTWithoutOriginIs403(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, nil)
	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7K2P-9Q4M", "password": "correct horse battery", "confirm": "correct horse battery",
	}, nil)
	requireStatus(t, rec, http.StatusForbidden)
	if len(e.rec.consumes) != 0 {
		t.Fatal("a cross-origin POST must not reach the engine")
	}
}

// The confirm throttle answers with the SAME expired/used summary, so a prober
// cannot tell a throttle from a dead code.
func TestConfirmPOSTThrottledLooksLikeAnInvalidCode(t *testing.T) {
	t.Parallel()
	e := newRecoverEnv(t, func(d Deps) Deps {
		d.RecoveryConfirmLimiter = &staticLimiter{allow: false}
		return d
	})
	rec := e.do(t, http.MethodPost, confirmURL(), map[string]string{
		"code": "7K2P-9Q4M", "password": "correct horse battery", "confirm": "correct horse battery",
	}, originOK)
	requireStatus(t, rec, http.StatusUnprocessableEntity)
	requireBody(t, rec, recoveryCodeInvalidCopy)
	if len(e.rec.consumes) != 0 {
		t.Fatal("a throttled confirm must not reach the engine")
	}
}

// fieldErrorsFixture is the directory's policy rejection shape: the pointer is
// the JSON-pointer form the shared spine produces, and the handler maps it back
// to the input id (register.go uiFieldErrors).
func fieldErrorsFixture() error {
	return directorycontract.FieldErrors{{Pointer: "/password", Detail: "too common"}}
}
