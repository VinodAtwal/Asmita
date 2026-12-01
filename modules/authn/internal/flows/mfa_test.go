package flows

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/ratelimit"
)

// --- fakes -----------------------------------------------------------------

// fakeMFA is an in-memory MFA seam recording every call.
type fakeMFA struct {
	enrolled     bool
	lookupErr    error
	verifyErr    error
	confirmErr   error
	issueErr     error
	hasCodes     bool
	lookupErrG   error
	issue        []string
	uri          string
	manual       string
	verifyCalls  int
	verifyMode   string
	issueCalls   int
	confirmCalls int
	beginCalls   int
	hasCalls     int
	// 033 §5.8–§5.10 seam knobs.
	totpStatus    mfa.TOTPStatus
	statusErr     error
	deleteErr     error
	deleteCalls   int
	saved         bool
	savedErr      error
	ackErr        error
	ackCalls      int
	rememberValue string
	rememberAge   time.Duration
	rememberErr   error
	rememberCalls int
	rememberUsed  bool
	usedCalls     int
}

func (f *fakeMFA) HasVerifiedSecret(_ context.Context, _ tenancy.Tenant, _ string) (bool, error) {
	f.hasCalls++
	return f.enrolled, f.lookupErr
}

func (f *fakeMFA) Verify(_ context.Context, _ tenancy.Tenant, _, _, mode string) error {
	f.verifyCalls++
	f.verifyMode = mode
	return f.verifyErr
}

func (f *fakeMFA) BeginEnrolment(_ context.Context, _ tenancy.Tenant, _, _ string) (string, string, error) {
	f.beginCalls++
	if f.uri == "" {
		f.uri = "otpauth://totp/Acme:alice@example.test?secret=JBSWY3DPEHPK3PXP&issuer=Acme"
		f.manual = "JBSW Y3DP EHPK 3PXP"
	}
	return f.uri, f.manual, nil
}

func (f *fakeMFA) ConfirmEnrolment(_ context.Context, _ tenancy.Tenant, _, _ string) error {
	f.confirmCalls++
	return f.confirmErr
}

func (f *fakeMFA) IssueBackupCodes(_ context.Context, _ tenancy.Tenant, _ string) ([]string, error) {
	f.issueCalls++
	if f.issueErr != nil {
		return nil, f.issueErr
	}
	if f.issue == nil {
		f.issue = []string{"11111111", "22222222", "33333333"}
	}
	return f.issue, nil
}

func (f *fakeMFA) HasBackupCodes(_ context.Context, _ tenancy.Tenant, _ string) (bool, error) {
	return f.hasCodes, f.lookupErrG
}

func (f *fakeMFA) TOTPStatus(_ context.Context, _ tenancy.Tenant, _ string) (mfa.TOTPStatus, error) {
	return f.totpStatus, f.statusErr
}

func (f *fakeMFA) DeleteTOTP(_ context.Context, _ tenancy.Tenant, _ string) error {
	f.deleteCalls++
	return f.deleteErr
}

func (f *fakeMFA) BackupCodesSaved(_ context.Context, _ tenancy.Tenant, _ string) (bool, error) {
	return f.saved, f.savedErr
}

func (f *fakeMFA) AckBackupCodes(_ context.Context, _ tenancy.Tenant, _ string) error {
	f.ackCalls++
	return f.ackErr
}

func (f *fakeMFA) RememberToken(_ context.Context, _ tenancy.Tenant, _ string) (string, time.Duration, error) {
	f.rememberCalls++
	if f.rememberErr != nil {
		return "", 0, f.rememberErr
	}
	return f.rememberValue, f.rememberAge, nil
}

func (f *fakeMFA) RememberUsed(_ context.Context, _ tenancy.Tenant, _, _ string) bool {
	f.usedCalls++
	return f.rememberUsed
}

// mfaEnv extends testEnv with an MFA fake.
type mfaEnv struct {
	*testEnv
	mfa *fakeMFA
}

func newTestEnvWithMFA(t *testing.T, fm *fakeMFA, pol tenantconfig.Effective, states ...opstorage.SignInState) *mfaEnv {
	t.Helper()
	env := newTestEnv(t, func(d Deps) Deps {
		d.MFA = fm
		d.MFALimiter = ratelimit.NewRateLimiter(10, 5*time.Minute)
		return d
	}, states...)
	env.eff = pol
	return &mfaEnv{testEnv: env, mfa: fm}
}

// mfaPolicy builds an Effective carrying the given mfa.* overrides.
func mfaPolicy(overrides map[tenantconfig.Key]any) tenantconfig.Effective {
	eff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{}}
	for k, v := range overrides {
		eff.Policies[k] = v
	}
	return eff
}

func requiredPolicy() tenantconfig.Effective {
	return mfaPolicy(map[tenantconfig.Key]any{mfa.KeyRequired: "required"})
}

// seedCredState is the A2 row: credential step, no subject yet.
func seedCredState(id string) opstorage.SignInState {
	st := seedState(id)
	st.Step = "credential"
	st.Identifier = "alice@example.test"
	return st
}

// seedMFAState is a credential-step row that already passed A2 (subject set).
func seedMFAState(id, step string) opstorage.SignInState {
	st := seedState(id)
	st.Step = step
	st.Subject = "user-1"
	st.Identifier = "alice@example.test"
	st.AMR = []string{"pwd"}
	st.AAL = 1
	at := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	st.AuthTime = &at
	return st
}

func mfaForm(id string, extra map[string]string) map[string]string {
	form := map[string]string{"authRequestID": id, "code": "123456"}
	for k, v := range extra {
		form[k] = v
	}
	return form
}

// --- U17/U18/U19/U20: verifyStep interposition ------------------------------

func TestVerifyStepPolicyOffGoesToConsent(t *testing.T) {
	env := newTestEnv(t, nil, seedCredState("req-1"))
	env.eff = tenantconfig.Effective{} // policy defaults to off
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); got != "/t/acme/consent?authRequestID=req-1" {
		t.Fatalf("Location = %q, want /t/acme/consent", got)
	}
	if len(env.signin.proofs) != 1 || env.signin.proofs[0].NextStep != "consent" {
		t.Fatalf("proofs = %+v, want one NextStep=consent", env.signin.proofs)
	}
}

func TestVerifyStepRequiredEnrolledGoesToMFA(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(), seedCredState("req-1"))
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); got != "/t/acme/mfa?authRequestID=req-1" {
		t.Fatalf("Location = %q, want /t/acme/mfa", got)
	}
	if env.signin.proofs[0].NextStep != "mfa" || env.signin.proofs[0].AAL != 1 {
		t.Fatalf("proof = %+v, want NextStep=mfa AAL=1", env.signin.proofs[0])
	}
}

func TestVerifyStepRequiredUnenrolledInterposesEnrolment(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: false}, requiredPolicy(), seedCredState("req-1"))
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); got != "/t/acme/register/mfa?authRequestID=req-1" {
		t.Fatalf("Location = %q, want /t/acme/register/mfa", got)
	}
}

func TestVerifyStepRequiredNilSeamIs500NoProof(t *testing.T) {
	env := newTestEnv(t, nil, seedCredState("req-1"))
	env.eff = requiredPolicy() // seam stays nil
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
	if len(env.signin.proofs) != 0 {
		t.Fatalf("proof written under nil seam: %+v", env.signin.proofs)
	}
}

func TestVerifyStepRequiredLookupErrorIs500NoProof(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{lookupErr: errors.New("db down")}, requiredPolicy(), seedCredState("req-1"))
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
	if len(env.signin.proofs) != 0 {
		t.Fatal("proof written on enrolment lookup error")
	}
}

func TestVerifyStepMisconfigRequiredButDisabledIs500(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true},
		mfaPolicy(map[tenantconfig.Key]any{mfa.KeyRequired: "required", mfa.KeyTOTPEnabled: false}),
		seedCredState("req-1"))
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
	if len(env.signin.proofs) != 0 {
		t.Fatal("proof written under required&&!enabled")
	}
}

// --- U30: config-absence is deny-closed -------------------------------------

func TestVerifyStepAbsentEffectiveIs500NeverMFAOff(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: false}, requiredPolicy(), seedCredState("req-1"))
	env.noEffective = true // mount left the ctx unset (confres outage)
	rec := env.do(t, http.MethodPost, "/t/acme/login?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "password": "pw", "action": "verify"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
	if len(env.signin.proofs) != 0 {
		t.Fatal("absent Effective decoded as MFA off (proof written)")
	}
}

// --- U21/U22/U23/U24: A4 challenge ------------------------------------------

func TestMFAGetWrongStepRedirects(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
		seedMFAState("req-1", "credential"))
	rec := env.do(t, http.MethodGet, "/t/acme/mfa?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/login") {
		t.Fatalf("Location = %q, want /login redirect", got)
	}
}

func TestMFAGetUnenrolledRedirectsToEnrolment(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: false}, requiredPolicy(),
		seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodGet, "/t/acme/mfa?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/register/mfa") {
		t.Fatalf("Location = %q, want /register/mfa", got)
	}
}

func TestMFAGetRendersChallenge(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, hasCodes: false}, requiredPolicy(),
		seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodGet, "/t/acme/mfa?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec,
		`autocomplete="one-time-code"`,
		`Codes change every 30 seconds.`,
		`action="/t/acme/mfa?authRequestID=req-1"`,
		`maxlength="6"`, // the TOTP input stays at the policy's digits
	)
}

func TestMFAPostSuccessPreservesAuthTimeAndSetsAAL2(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
		seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/consent") {
		t.Fatalf("Location = %q, want /consent", got)
	}
	p := env.signin.proofs[0]
	if p.AAL != 2 {
		t.Fatalf("AAL = %d, want 2", p.AAL)
	}
	if len(p.AMR) != 2 || p.AMR[0] != "pwd" || p.AMR[1] != "otp" {
		t.Fatalf("AMR = %v, want [pwd otp]", p.AMR)
	}
	st := seedMFAState("", "mfa")
	if !p.AuthTime.Equal(*st.AuthTime) {
		t.Fatalf("AuthTime moved: %v, want %v", p.AuthTime, st.AuthTime)
	}
}

func TestMFAPostWrongCodeIncrementsAttempts(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, verifyErr: mfa.ErrFactorRejected},
		requiredPolicy(), seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusSeeOther) // PRG
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/mfa") {
		t.Fatalf("Location = %q, want PRG back to /mfa", got)
	}
	// 034b F2: the rejected code goes through FailSignInAttempt (patch +
	// login row in one tx), never UpdateSignIn.
	if len(env.signin.failures) != 1 || env.signin.failures[0].reason != "invalid_code" ||
		env.signin.failures[0].attempts != 1 {
		t.Fatalf("failures = %+v, want one invalid_code attempt=1", env.signin.failures)
	}
	if len(env.signin.updates) != 0 {
		t.Fatalf("updates = %+v, want none (F2 replaced UpdateSignIn)", env.signin.updates)
	}
}

func TestMFAPostLimiterIs429NoAttemptsWrite(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
		seedMFAState("req-1", "mfa"))
	env.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := issuer.WithTenant(r.Context(), testTenant, testTenantSlug)
		ctx = issuer.WithPathPrefix(ctx, "/t/"+testTenantSlug)
		ctx = tenantconfig.WithEffective(ctx, env.eff)
		r = r.WithContext(ctx)
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/t/"+testTenantSlug)
		inner := Handler(Deps{
			Callback:     func(_ context.Context, id string) string { return "https://op.test/cb?id=" + id },
			Log:          testLogger(),
			Credentials:  env.creds,
			SignIn:       env.signin,
			Grants:       env.grants,
			LoginLimiter: env.lim,
			MFA:          env.mfa,
			MFALimiter:   &staticLimiter{allow: false},
		})
		ui.SecurityHeaders(inner).ServeHTTP(w, r)
	})
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusTooManyRequests)
	if rec.Header().Get("Retry-After") != "300" {
		t.Fatalf("Retry-After = %q, want 300", rec.Header().Get("Retry-After"))
	}
	if env.mfa.verifyCalls != 0 {
		t.Fatal("Verify called despite limiter denial")
	}
	if len(env.signin.updates) != 0 {
		t.Fatal("attempts written despite limiter denial")
	}
}

func TestMFAPostEmptyCodeIsUniformFailure(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, verifyErr: mfa.ErrFactorRejected},
		requiredPolicy(), seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "code": ""}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if env.mfa.verifyCalls != 1 {
		t.Fatalf("verify calls = %d, want 1 (empty code still verifies)", env.mfa.verifyCalls)
	}
}

func TestMFAPostInfraErrorIs500(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, verifyErr: errors.New("keystore down")},
		requiredPolicy(), seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
}

// --- U24: A4 backup mode ----------------------------------------------------

func TestMFAGetBackupModeRendersBackupView(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, hasCodes: true}, requiredPolicy(),
		seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodGet, "/t/acme/mfa?authRequestID=req-1&mode=backup", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	// Label switches to the backup copy, the toggle drops mode (it must not
	// link back to itself), and both hidden inputs the design's §5.12 form
	// carries are present — mode travels with the POST either way.
	requireBody(t, rec,
		"Backup code",
		"Use an authenticator app code",
		`name="mode" value="backup"`,
		`name="authRequestID" value="req-1"`,
		// dddd-dddd needs 9 chars and a pattern that admits the hyphen —
		// the TOTP maxlength=6 would make an 8-digit code untypeable.
		`maxlength="9"`,
		`pattern="[0-9-]*"`,
		`action="/t/acme/mfa?authRequestID=req-1&amp;mode=backup"`)
	requireNoBody(t, rec, "Use a backup code")
}

func TestMFAPostBackupModeSelectsBackupVerify(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		form map[string]string
	}{
		{"hidden input — what the rendered form posts",
			"/t/acme/mfa?authRequestID=req-1",
			mfaForm("req-1", map[string]string{"mode": "backup"})},
		{"query carrier — the form action's RawQuery",
			"/t/acme/mfa?authRequestID=req-1&mode=backup",
			mfaForm("req-1", nil)},
	} {
		env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
			seedMFAState("req-1", "mfa"))
		rec := env.do(t, http.MethodPost, tc.path, tc.form, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if env.mfa.verifyMode != "backup" {
			t.Fatalf("%s: verify mode = %q, want backup", tc.name, env.mfa.verifyMode)
		}
	}
}

func TestMFAPostBackupEmptyCodeIsUniformFailure(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, verifyErr: mfa.ErrFactorRejected},
		requiredPolicy(), seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1&mode=backup",
		map[string]string{"authRequestID": "req-1", "code": ""}, originOK)
	requireStatus(t, rec, http.StatusSeeOther) // PRG, same as any wrong code
	if got := rec.Header().Get("Location"); !strings.Contains(got, "mode=backup") {
		t.Fatalf("Location = %q, want the mode preserved across PRG", got)
	}
	if len(env.signin.failures) != 1 || env.signin.failures[0].reason != "invalid_code" ||
		env.signin.failures[0].attempts != 1 {
		t.Fatalf("failures = %+v, want one invalid_code attempt=1 (uniform failure)", env.signin.failures)
	}
	if len(env.signin.updates) != 0 {
		t.Fatalf("updates = %+v, want none (F2 replaced UpdateSignIn)", env.signin.updates)
	}
}

// --- U31: origin defence on every MFA POST ----------------------------------

func TestMFAPostForeignOriginIs403BeforeVerify(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
		seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodPost, "/t/acme/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), map[string]string{"Origin": "https://evil.test"})
	requireStatus(t, rec, http.StatusForbidden)
	if env.mfa.verifyCalls != 0 {
		t.Fatal("Verify called for foreign origin")
	}
	if len(env.signin.updates) != 0 {
		t.Fatal("state written for foreign origin")
	}
}

func TestEnrolTOTPPostForeignOriginIs403(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{}, requiredPolicy(),
		seedMFAState("req-1", "enrol_totp"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), map[string]string{"Origin": "https://evil.test"})
	requireStatus(t, rec, http.StatusForbidden)
	if env.mfa.confirmCalls != 0 {
		t.Fatal("ConfirmEnrolment called for foreign origin")
	}
}

func TestEnrolCodesPostForeignOriginIs403(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{}, requiredPolicy(),
		seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/backup-codes?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "action": "generate"},
		map[string]string{"Origin": "https://evil.test"})
	requireStatus(t, rec, http.StatusForbidden)
	if env.mfa.issueCalls != 0 {
		t.Fatal("IssueBackupCodes called for foreign origin")
	}
}

// --- U25: A9b confirm -------------------------------------------------------

func TestEnrolTOTPConfirmSuccessWithCodesGoesToEnrolCodes(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
		seedMFAState("req-1", "enrol_totp"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/register/backup-codes") {
		t.Fatalf("Location = %q, want /register/backup-codes", got)
	}
}

func TestEnrolTOTPConfirmSuccessZeroCodesGoesToConsent(t *testing.T) {
	pol := mfaPolicy(map[tenantconfig.Key]any{mfa.KeyRequired: "required", mfa.KeyBackupCodeCount: 0})
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, pol, seedMFAState("req-1", "enrol_totp"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/consent") {
		t.Fatalf("Location = %q, want /consent", got)
	}
}

func TestEnrolTOTPConfirmWrongCodePRGsToVerifyView(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, confirmErr: mfa.ErrFactorRejected},
		requiredPolicy(), seedMFAState("req-1", "enrol_totp"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/mfa?authRequestID=req-1",
		mfaForm("req-1", nil), originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.Contains(got, "verify=1") {
		t.Fatalf("Location = %q, want PRG back to verify=1", got)
	}
	if len(env.signin.updates) != 1 || *env.signin.updates[0].Attempts != 1 {
		t.Fatalf("updates = %+v, want attempts=1", env.signin.updates)
	}
}

// --- U26: A10 machine (M4) --------------------------------------------------

func TestEnrolCodesGetFirstIsGenerateEmptyState(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: false}, requiredPolicy(),
		seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodGet, "/t/acme/register/backup-codes?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `value="generate"`)
	requireNoBody(t, rec, `11111111`, `data-a-download-text`)
	if env.mfa.issueCalls != 0 {
		t.Fatal("codes issued on GET")
	}
}

func TestEnrolCodesPostGenerateRendersGridOnce(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: false, issue: []string{"11111111", "22222222"}},
		requiredPolicy(), seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/backup-codes?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "action": "generate"}, originOK)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, "11111111") || !strings.Contains(body, "22222222") {
		t.Fatal("generate render missing plaintext codes")
	}
	// html/template keeps a literal LF inside a quoted attribute (the attr
	// escaper does not emit &#10;); getAttribute returns it as one newline,
	// which is exactly the copy/download payload the UI expects.
	if !strings.Contains(body, "data-a-copy-text=\"11111111\n22222222\"") {
		t.Fatalf("copy payload missing; body:\n%s", body)
	}
	if !strings.Contains(body, "data-a-download-text=\"11111111\n22222222\"") {
		t.Fatal("download payload missing")
	}
	if !strings.Contains(body, `name="ack"`) {
		t.Fatal("ack checkbox missing on codes view")
	}
}

func TestEnrolCodesGetAgainIsPlaceholderNoPlaintext(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: true}, requiredPolicy(),
		seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodGet, "/t/acme/register/backup-codes?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `value="regenerate"`, `value="done"`)
	requireNoBody(t, rec, `data-a-download-text`)
	// The placeholder keeps 021b A10's mandatory gate: Done exists there, so
	// the ack checkbox does too (the missing-ack re-render lands here).
	requireBody(t, rec, `name="ack"`)
}

func TestEnrolCodesDoneWithoutAckReRendersWithError(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: true}, requiredPolicy(),
		seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/backup-codes?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "action": "done"}, originOK)
	requireStatus(t, rec, http.StatusOK) // re-render, not redirect
	if len(env.signin.updates) != 0 {
		t.Fatal("step written without ack")
	}
	// 032d §5.9 / U26: the re-render carries the D29 error summary.
	requireBody(t, rec, "Confirm your codes", "Tick the box to confirm you saved your codes.")
}

func TestEnrolCodesDoneWithAckGoesToConsent(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: true}, requiredPolicy(),
		seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/backup-codes?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "action": "done", "ack": "on"}, originOK)
	requireStatus(t, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); !strings.HasPrefix(got, "/t/acme/consent") {
		t.Fatalf("Location = %q, want /consent", got)
	}
}

func TestEnrolCodesRegenerateReplacesSet(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: true, issue: []string{"99999999"}},
		requiredPolicy(), seedMFAState("req-1", "enrol_codes"))
	rec := env.do(t, http.MethodPost, "/t/acme/register/backup-codes?authRequestID=req-1",
		map[string]string{"authRequestID": "req-1", "action": "regenerate"}, originOK)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "99999999")
	if env.mfa.issueCalls != 1 {
		t.Fatalf("issue calls = %d, want 1", env.mfa.issueCalls)
	}
}

// --- A9a render -------------------------------------------------------------

func TestEnrolTOTPGetRendersQRAndManualKey(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{uri: "otpauth://totp/x", manual: "JBSW Y3DP EHPK 3PXP"},
		requiredPolicy(), seedMFAState("req-1", "enrol_totp"))
	rec := env.do(t, http.MethodGet, "/t/acme/register/mfa?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec,
		`data:image/png;base64,`,
		`JBSW Y3DP EHPK 3PXP`,
		`data-a-copy-text="JBSW Y3DP EHPK 3PXP"`,
		`verify=1`,
	)
}

func TestEnrolTOTPGetVerifyViewHasAlternateNoBackup(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{hasCodes: true}, requiredPolicy(),
		seedMFAState("req-1", "enrol_totp"))
	rec := env.do(t, http.MethodGet, "/t/acme/register/mfa?authRequestID=req-1&verify=1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `Use a different method`, `reenter=1`,
		// The confirm form must post to the enrol_totp route (/register/mfa),
		// never /mfa — a hardcoded /mfa loops through mfaPrologue's step
		// mismatch (step is enrol_totp here).
		`action="/t/acme/register/mfa?authRequestID=req-1&amp;verify=1"`)
	requireNoBody(t, rec, `Use a backup code`)
}

// --- U32: loginGET routing for the new steps ---------------------------------

func TestLoginGETNewStepsRedirectViaStepRoute(t *testing.T) {
	for _, tc := range []struct {
		step string
		want string
	}{
		{"mfa", "/t/acme/mfa"},
		{"enrol_totp", "/t/acme/register/mfa"},
		{"enrol_codes", "/t/acme/register/backup-codes"},
	} {
		env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true}, requiredPolicy(),
			seedMFAState("req-1", tc.step))
		rec := env.do(t, http.MethodGet, "/t/acme/login?authRequestID=req-1", nil, nil)
		requireStatus(t, rec, http.StatusSeeOther)
		if got := rec.Header().Get("Location"); !strings.HasPrefix(got, tc.want) {
			t.Fatalf("step %q: Location = %q, want prefix %q", tc.step, got, tc.want)
		}
	}
}

func TestLoginGETCredentialNonPasswordStill404(t *testing.T) {
	st := seedState("req-1")
	st.Step = "credential"
	st.Method = "webauthn"
	env := newTestEnvWithMFA(t, &fakeMFA{}, requiredPolicy(), st)
	rec := env.do(t, http.MethodGet, "/t/acme/login?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusNotFound)
}

// --- U27: finalize ACR ------------------------------------------------------

func TestFinalizeACRFromAchievedAAL(t *testing.T) {
	for _, tc := range []struct {
		name string
		aal  int
		want string
	}{
		{"AAL1", 1, acrAAL1},
		{"AAL2", 2, acrAAL2},
	} {
		st := seedMFAState("req-1", "consent")
		st.AAL = tc.aal
		env := newTestEnvWithMFA(t, &fakeMFA{}, requiredPolicy(), st)
		env.grants.covers = true // finalize directly
		rec := env.do(t, http.MethodPost, "/t/acme/consent?authRequestID=req-1",
			map[string]string{"authRequestID": "req-1", "action": "allow"}, originOK)
		requireStatus(t, rec, http.StatusSeeOther)
		if len(env.signin.auths) != 1 {
			t.Fatalf("%s: auths = %+v", tc.name, env.signin.auths)
		}
		if got := env.signin.auths[0].acr; got != tc.want {
			t.Fatalf("%s: row-written acr = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// --- U28: route dispatch ----------------------------------------------------

func TestMFARouteDispatch(t *testing.T) {
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, hasCodes: false}, requiredPolicy(),
		seedMFAState("req-1", "mfa"), seedMFAState("req-2", "enrol_totp"),
		seedMFAState("req-3", "enrol_codes"))
	for _, tc := range []struct {
		method string
		path   string
		id     string
		form   map[string]string
		want   int
		calls  func(*fakeMFA) int
		wantN  int
	}{
		// GET dispatch: each route reaches its own handler (never 404/501).
		{http.MethodGet, "/t/acme/mfa", "req-1", nil, http.StatusOK, nil, 0},
		{http.MethodGet, "/t/acme/register/mfa", "req-2", nil, http.StatusOK,
			func(f *fakeMFA) int { return f.beginCalls }, 1},
		{http.MethodGet, "/t/acme/register/backup-codes", "req-3", nil, http.StatusOK, nil, 0},
		{http.MethodGet, "/x/t/acme/mfa", "req-1", nil, http.StatusOK, nil, 0}, // suffix match
		// POST dispatch: /mfa reaches handleMFA (Verify), /register/mfa
		// reaches handleEnrolTOTP (ConfirmEnrolment), /register/backup-codes
		// reaches handleEnrolCodes (IssueBackupCodes) — not handleLogin.
		{http.MethodPost, "/t/acme/mfa", "req-1", mfaForm("req-1", nil), http.StatusSeeOther,
			func(f *fakeMFA) int { return f.verifyCalls }, 1},
		{http.MethodPost, "/t/acme/register/mfa", "req-2", mfaForm("req-2", nil), http.StatusSeeOther,
			func(f *fakeMFA) int { return f.confirmCalls }, 1},
		{http.MethodPost, "/t/acme/register/backup-codes", "req-3",
			map[string]string{"authRequestID": "req-3", "action": "generate"}, http.StatusOK,
			func(f *fakeMFA) int { return f.issueCalls }, 1},
	} {
		var headers map[string]string
		if tc.method == http.MethodPost {
			headers = originOK
		}
		rec := env.do(t, tc.method, tc.path+"?authRequestID="+tc.id, tc.form, headers)
		if rec.Code != tc.want {
			t.Fatalf("%s %s: status = %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
		if tc.calls != nil {
			if got := tc.calls(env.mfa); got != tc.wantN {
				t.Fatalf("%s %s: handler call count = %d, want %d", tc.method, tc.path, got, tc.wantN)
			}
		}
	}
}

// --- helpers -----------------------------------------------------------------

func TestQRDataURI(t *testing.T) {
	uri, err := qrDataURI("otpauth://totp/Acme:alice@example.test?secret=JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("qrDataURI: %v", err)
	}
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("prefix = %q", uri[:30])
	}
	png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, "data:image/png;base64,"))
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	if len(png) < 4 || png[0] != 0x89 || png[1] != 0x50 || png[2] != 0x4E || png[3] != 0x47 {
		t.Fatalf("PNG magic bytes missing: % x", png[:4])
	}
}

// U17 (033 D18) — the A4 remember opt-in renders only when the window is
// open; the help copy names the window, singular at 1 hour and plural above.
func TestRenderMFAChallengeRememberOptIn(t *testing.T) {
	for _, tc := range []struct {
		name    string
		seconds int
		want    []string
	}{
		{"window open 2h", 7200, []string{"Remember this device", "up to 2 hours."}},
		{"singular 1h", 3600, []string{"up to 1 hour."}},
	} {
		env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, hasCodes: true},
			mfaPolicy(map[tenantconfig.Key]any{mfa.KeyRememberSeconds: tc.seconds}),
			seedMFAState("req-1", "mfa"))
		rec := env.do(t, http.MethodGet, "/t/acme/mfa?authRequestID=req-1", nil, nil)
		requireStatus(t, rec, http.StatusOK)
		requireBody(t, rec, tc.want...)
	}

	// Window closed ⇒ no opt-in at all (never a dead checkbox).
	env := newTestEnvWithMFA(t, &fakeMFA{enrolled: true, hasCodes: true},
		mfaPolicy(map[tenantconfig.Key]any{mfa.KeyRememberSeconds: 0}),
		seedMFAState("req-1", "mfa"))
	rec := env.do(t, http.MethodGet, "/t/acme/mfa?authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireNoBody(t, rec, "Remember this device")
}
