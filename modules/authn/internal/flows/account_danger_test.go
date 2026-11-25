package flows

// B10 — danger zone (032ed §8, §13 U10–U13).

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// --- U10 --------------------------------------------------------------------

// The deferred Delete flow has no field, no card and no copy on this page
// (E28/A, 032e Q4): nothing may promise a flow that does not exist.
func TestDangerZoneHasNoDeleteOrRestore(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())

	rec := env.do(t, http.MethodGet, accountURL("/danger"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()

	for _, forbidden := range []string{"Delete", "restore_until", "Restore"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("danger zone renders %q — the deferred delete/restore flow is not built", forbidden)
		}
	}
	// The one card that does ship.
	requireBody(t, rec, "Deactivate account", "Deactivate is reversible")
	// The fixed help slot (022c §B10 wireframe, 032ed §8 step 5).
	requireBody(t, rec, "Need help? Contact your admin")
}

// --- U11 --------------------------------------------------------------------

// The intro copy promises nothing about a deferred feature: no grace period,
// no purge, no scheduled deletion.
func TestDangerZoneIntroPromisesNothingDeferred(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())

	rec := env.do(t, http.MethodGet, accountURL("/danger"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	for _, phrase := range []string{"grace period", "purge"} {
		if strings.Contains(rec.Body.String(), phrase) {
			t.Errorf("danger zone intro mentions %q", phrase)
		}
	}
}

// --- U12 --------------------------------------------------------------------

// Ordering: the directory status change commits BEFORE containment, so a
// revocation fault cannot leave an active account with no sessions — and a
// Deactivate failure short-circuits entirely: no revocation, no cookie sweep,
// 500, account still active.
func TestDangerDeactivateFailureShortCircuits(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.writer.deactivateErr = errors.New("directory down")

	rec := env.do(t, http.MethodPost, accountURL("/danger"),
		map[string]string{"action": "deactivate"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)

	if env.writer.deactivations != 1 {
		t.Fatalf("Deactivate called %d times, want 1", env.writer.deactivations)
	}
	if env.global.calls != 0 {
		t.Fatal("RevokeAllForSubject ran although the account is still active")
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatal("the session cookie was swept although sign-out never happened")
	}
	requireNoBody(t, rec, "signed_out")
}

// --- U13 --------------------------------------------------------------------

// Deactivate is a step-up action: without fresh auth the handler redirects to
// the modal and the directory is never written to.
func TestDangerDeactivateNeedsStepUp(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, staleSession())

	rec := env.do(t, http.MethodPost, accountURL("/danger"),
		map[string]string{"action": "deactivate"}, originOK)
	requireRedirect(t, rec, accountURL("/danger")+"?stepup="+ActionAccountDeactivate)

	if env.writer.deactivations != 0 {
		t.Fatal("Deactivate ran without a fresh step-up")
	}
	if env.stepUp.lastAction != ActionAccountDeactivate {
		t.Fatalf("step-up action = %q, want %q", env.stepUp.lastAction, ActionAccountDeactivate)
	}
}

// --- happy path: status change, containment, sweep ---------------------------

// The committed sequence: the account is disabled, its sessions are contained
// subject-wide, the cookie pair is swept and the user lands on the signed-out
// state (§8).
func TestDangerDeactivateSucceeds(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())

	rec := env.do(t, http.MethodPost, accountURL("/danger"),
		map[string]string{"action": "deactivate"}, originOK)
	requireRedirect(t, rec, "/t/acme/logout?state=signed_out")

	if env.writer.deactivations != 1 || env.writer.lastDeact != "user-1" {
		t.Fatalf("Deactivate calls = %d (subject %q), want 1 (user-1)",
			env.writer.deactivations, env.writer.lastDeact)
	}
	if env.global.calls != 1 || env.global.subject != "user-1" {
		t.Fatalf("RevokeAllForSubject calls = %d (subject %q), want 1 (user-1)",
			env.global.calls, env.global.subject)
	}
	if cookie := rec.Header().Get("Set-Cookie"); !strings.Contains(cookie, "Max-Age=0") {
		t.Fatalf("session cookie not swept: Set-Cookie = %q", cookie)
	}
}

// A revocation fault after a committed Deactivate still answers as a completed
// deactivate: the account IS disabled, and pretending it failed would leave the
// user signed in on an account they just disabled (§15 C22).
func TestDangerDeactivateContainmentFaultStillSignsOut(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.global.err = errors.New("revocation down")

	rec := env.do(t, http.MethodPost, accountURL("/danger"),
		map[string]string{"action": "deactivate"}, originOK)
	requireRedirect(t, rec, "/t/acme/logout?state=signed_out")

	if env.writer.deactivations != 1 {
		t.Fatal("the account must be disabled regardless of the containment fault")
	}
}
