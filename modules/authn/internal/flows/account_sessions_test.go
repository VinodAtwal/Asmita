package flows

// B8 — sessions (032ed §6, §13 U1–U6).

import (
	"net/http"
	"strings"
	"testing"
	"time"

	authncontract "github.com/VinodAtwal/Asmita/modules/authn/contract"
)

// formBlock returns the markup of the one <form> whose id matches, so a test
// can assert what a row's action actually submits without matching text that
// also appears in a dialog or a sibling row.
func formBlock(body, formID string) string {
	i := strings.Index(body, `id="`+formID+`"`)
	if i < 0 {
		return ""
	}
	j := strings.Index(body[i:], "</form>")
	if j < 0 {
		return ""
	}
	return body[i : i+j]
}

// sessionRows is the two-session fixture B8's assertions share.
func sessionRows() []authncontract.SessionSummary {
	return []authncontract.SessionSummary{
		{
			ID: "sess-1", Current: true,
			Device:     authncontract.DeviceInfo{Family: "Chrome", OS: "Windows"},
			Location:   &authncontract.Location{City: "Berlin", Country: "DE"},
			LastActive: time.Now().Add(-2 * time.Hour),
		},
		{
			ID:         "sess-2",
			Device:     authncontract.DeviceInfo{Family: "Safari", OS: "iOS"},
			LastActive: time.Now().Add(-30 * time.Minute),
		},
	}
}

// --- U1 ---------------------------------------------------------------------

// The "This device" marker lands on exactly the current row, and that row's
// action is sign-out rather than revoke: revoking your own session IS signing
// out, so the label must say so (022b §B8).
func TestSessionsCurrentRowIsSignOut(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.sessions = sessionRows()

	rec := env.do(t, http.MethodGet, accountURL("/sessions"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()

	if n := strings.Count(body, "This device ●"); n != 1 {
		t.Fatalf("This-device marker appears %d times, want exactly 1", n)
	}
	if got := formBlock(body, "revoke-session-sess-1"); !strings.Contains(got, `value="sign_out"`) {
		t.Fatalf("current row form = %q, want action=sign_out", got)
	}
	if got := formBlock(body, "revoke-session-sess-2"); !strings.Contains(got, `value="revoke"`) {
		t.Fatalf("other row form = %q, want action=revoke", got)
	}
	// C17: flows is the M2.5 middleware, so it is the only place that can mark
	// the caller's own id for the read model.
	if env.sessRead.lastCurrent != "sess-1" {
		t.Fatalf("current-session marker = %q, want sess-1", env.sessRead.lastCurrent)
	}
	// Device strings come from the read model, never from the request.
	if !strings.Contains(body, "Chrome · Windows") || !strings.Contains(body, "Safari · iOS") {
		t.Fatalf("device cells missing:\n%.600s", body)
	}
	// The fixed help slot (022b §B8 wireframe, 032ed §6 step 5).
	requireBody(t, rec, "Need help? Contact your admin")
}

// --- U2 / U2a ---------------------------------------------------------------

// Location renders "City, Country" when the read model had one and "Unknown"
// otherwise — never a blank cell. The read model yields nil both when the
// tenant disabled the existing authn.session.location.enabled key and when the
// headers were absent (§18 Q4 = A), so nil is the only case to render.
func TestSessionsLocationRendering(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		loc  *authncontract.Location
		want string
	}{
		{"city and country", &authncontract.Location{City: "Berlin", Country: "DE"}, "Berlin, DE"},
		{"city only", &authncontract.Location{City: "Berlin"}, "Berlin"},
		{"country only", &authncontract.Location{Country: "DE"}, "DE"},
		{"nil (disabled or absent headers)", nil, "Unknown"},
		{"empty struct", &authncontract.Location{}, "Unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := newCentreEnv(t, liveSession())
			env.sessRead.sessions = []authncontract.SessionSummary{{
				ID: "sess-1", Current: true, Location: tc.loc,
				Device: authncontract.DeviceInfo{Family: "Chrome", OS: "Windows"},
			}}
			rec := env.do(t, http.MethodGet, accountURL("/sessions"), nil, nil)
			requireStatus(t, rec, http.StatusOK)
			body := rec.Body.String()
			if !strings.Contains(body, ">"+tc.want+"</td>") {
				t.Fatalf("location cell %q missing:\n%.800s", tc.want, body)
			}
			// Never an empty cell: a blank location reads as "we know nothing
			// about this device" while looking like a rendering bug.
			if strings.Contains(body, `<td class="a-table__td"></td>`) {
				t.Fatal("an empty table cell was rendered")
			}
			// The approximate-location note survives in every case (E25/A).
			if !strings.Contains(body, "Location is approximate (from IP).") {
				t.Fatal("the approximate-location note is missing")
			}
		})
	}
}

// --- U3 ---------------------------------------------------------------------

// "Revoke all other sessions" is hidden — not disabled — when there is nothing
// else to end (022b §B8).
func TestSessionsRevokeAllVisibility(t *testing.T) {
	t.Parallel()
	one := newCentreEnv(t, liveSession())
	one.sessRead.sessions = sessionRows()[:1]
	rec := one.do(t, http.MethodGet, accountURL("/sessions"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireNoBody(t, rec, "Revoke all other sessions")

	two := newCentreEnv(t, liveSession())
	two.sessRead.sessions = sessionRows()
	rec = two.do(t, http.MethodGet, accountURL("/sessions"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "Revoke all other sessions")
}

// --- U4 ---------------------------------------------------------------------

// The bulk sweep is a step-up action (E26/A): without fresh auth the handler
// redirects to the modal and never touches the store.
func TestSessionsRevokeAllNeedsStepUp(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, staleSession())
	env.sessRead.sessions = sessionRows()

	rec := env.do(t, http.MethodPost, accountURL("/sessions"),
		map[string]string{"action": "revoke_all"}, originOK)
	requireRedirect(t, rec, accountURL("/sessions")+"?stepup="+ActionSessionsRevokeAll)

	if env.revoker.revokeOthers != 0 {
		t.Fatal("RevokeAllOthers ran without a fresh step-up")
	}
	if env.stepUp.lastAction != ActionSessionsRevokeAll {
		t.Fatalf("step-up action = %q, want %q", env.stepUp.lastAction, ActionSessionsRevokeAll)
	}
}

// --- U5 ---------------------------------------------------------------------

// The per-row revoke needs NO step-up (022b NEW-3) — it is a reducing action
// on a device the user still holds. The checker must not even be consulted.
func TestSessionsPerRowRevokeSkipsStepUp(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, staleSession())
	env.sessRead.sessions = sessionRows()

	rec := env.do(t, http.MethodPost, accountURL("/sessions"),
		map[string]string{"action": "revoke", "session_id": "sess-2"}, originOK)
	requireRedirect(t, rec, accountURL("/sessions")+"?revoked=1")

	if env.stepUp.calls != 0 {
		t.Fatalf("step-up consulted %d times on a per-row revoke, want 0", env.stepUp.calls)
	}
	if env.revoker.revokes != 1 || env.revoker.lastRevokeID != "sess-2" {
		t.Fatalf("Revoke calls = %d (id %q), want 1 (sess-2)", env.revoker.revokes, env.revoker.lastRevokeID)
	}
	if env.revoker.lastSubject != "user-1" {
		t.Fatalf("revoked subject = %q, want the session's own subject", env.revoker.lastSubject)
	}
}

// --- U6 ---------------------------------------------------------------------

// A session id the caller does not own is a 404 for everybody — and the store
// is never asked, because Revoke() on a foreign row is a silent no-op that
// would read as success (§16 P2).
func TestSessionsRevokeForeignIDIs404(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.sessions = sessionRows()

	rec := env.do(t, http.MethodPost, accountURL("/sessions"),
		map[string]string{"action": "revoke", "session_id": "sess-other"}, originOK)
	requireStatus(t, rec, http.StatusNotFound)
	if env.revoker.revokes != 0 {
		t.Fatal("Revoke ran for a session id the subject does not own")
	}
}

// --- deny-closed: a list fault is an error state, not an empty table --------

func TestSessionsListFaultRendersAlert(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.err = errStore

	rec := env.do(t, http.MethodGet, accountURL("/sessions"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "We couldn&#39;t load this row.")
	requireNoBody(t, rec, "Your sessions")
}
