package flows

// The ActionTOTPSetup step-up gate (032ed §12/§18 Q5 = A, §13 U25a–c).

import (
	"errors"
	"net/http"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// totpGateEnv wires just the three seams the setup gate consults.
func totpGateEnv(t *testing.T, sess *session.Session, stepUp StepUpChecker) (*testEnv, *fakeMFA) {
	t.Helper()
	fm := &fakeMFA{}
	env := newTestEnv(t, func(d Deps) Deps {
		d.MFA = fm
		d.Sessions = &fakeSessions{sess: sess}
		d.StepUp = stepUp
		return d
	})
	return env, fm
}

// --- U25a --------------------------------------------------------------------

// The escalating action is gated exactly like its sibling remove: without
// fresh auth the handler redirects to the modal and the factor is NOT
// enrolled. Without the title row readStepUp would render no modal and the
// redirect would loop — asserted in TestStepUpTitlesAndReadStepUp.
func TestTOTPSetupGateNeedsStepUp(t *testing.T) {
	t.Parallel()
	env, fm := totpGateEnv(t, staleSession(), &countingStepUp{delegate: true})

	rec := env.do(t, http.MethodPost, accountURL("/authenticator"),
		map[string]string{"action": "verify", "code": "123456"}, originOK)
	requireRedirect(t, rec, accountURL("/authenticator")+"?stepup=totp_setup")

	if fm.confirmCalls != 0 {
		t.Fatal("ConfirmEnrolment ran although the session was stale")
	}
}

// --- U25b --------------------------------------------------------------------

// A fresh session proceeds: the factor is enrolled and the wizard PRGs to
// ?done=enrolled.
func TestTOTPSetupGateFreshSessionProceeds(t *testing.T) {
	t.Parallel()
	env, fm := totpGateEnv(t, liveSession(), &countingStepUp{delegate: true})

	rec := env.do(t, http.MethodPost, accountURL("/authenticator"),
		map[string]string{"action": "verify", "code": "123456"}, originOK)
	requireRedirect(t, rec, accountURL("/authenticator")+"?done=enrolled")

	if fm.confirmCalls != 1 {
		t.Fatalf("ConfirmEnrolment calls = %d, want 1", fm.confirmCalls)
	}
}

// --- U25c --------------------------------------------------------------------

// A step-up CHECK fault is a 500 — never "step-up not required" (033 D12): a
// broken gate must not silently admit the escalating action.
func TestTOTPSetupGateCheckFaultIs500(t *testing.T) {
	t.Parallel()
	env, fm := totpGateEnv(t, liveSession(), &countingStepUp{err: errors.New("step-up down")})

	rec := env.do(t, http.MethodPost, accountURL("/authenticator"),
		map[string]string{"action": "verify", "code": "123456"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)

	if fm.confirmCalls != 0 {
		t.Fatal("ConfirmEnrolment ran although the step-up check failed")
	}
}
