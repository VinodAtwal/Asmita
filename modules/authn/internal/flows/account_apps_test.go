package flows

// B9 — connected apps (032ed §7, §13 U7–U9).

import (
	"net/http"
	"strings"
	"testing"
	"time"

	authncontract "github.com/VinodAtwal/Asmita/modules/authn/contract"
)

// grantRow is the one grant every B9 assertion starts from.
func grantRow(scopes []string) []authncontract.GrantSummary {
	used := time.Date(2025, time.November, 5, 0, 0, 0, 0, time.UTC)
	return []authncontract.GrantSummary{{
		ClientID:     "client-1",
		ClientName:   "Acme App",
		Scopes:       scopes,
		AuthorizedAt: time.Date(2025, time.July, 2, 0, 0, 0, 0, time.UTC),
		LastUsedAt:   &used,
	}}
}

// --- U7 ---------------------------------------------------------------------

// The connected-apps summary renders the SAME plain-language scope table consent
// used (E27/A): offline_access reads "Stay signed in", an unknown scope keeps
// its raw name with no description, and nothing is ever silently dropped — a
// shortened list would understate what an app was granted.
func TestAppsScopeRows(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.grants = grantRow([]string{"openid", "profile", "offline_access", "evil_scope"})

	rec := env.do(t, http.MethodGet, accountURL("/apps"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()

	requireBody(t, rec,
		`<span class="a-scope__name">offline_access</span><span class="a-scope__desc">Stay signed in</span>`,
		`<span class="a-scope__name">evil_scope</span><span class="a-scope__desc"></span>`)
	if n := strings.Count(body, `<li class="a-scope">`); n != 4 {
		t.Fatalf("rendered %d scope rows, want 4 (none dropped)", n)
	}
}

// --- U8 ---------------------------------------------------------------------

// Last used is an em dash when the grant has never been used — never a
// fabricated date, never the authorisation date in disguise.
func TestAppsLastUsed(t *testing.T) {
	t.Parallel()
	used := newCentreEnv(t, liveSession())
	used.sessRead.grants = grantRow([]string{"openid"})
	rec := used.do(t, http.MethodGet, accountURL("/apps"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "Last used 5 Nov 2025")

	never := newCentreEnv(t, liveSession())
	never.sessRead.grants = grantRow([]string{"openid"})
	never.sessRead.grants[0].LastUsedAt = nil
	rec = never.do(t, http.MethodGet, accountURL("/apps"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "Last used —")
	requireNoBody(t, rec, "Last used 5 Nov 2025")
}

// A client with no display_name renders its client_id as the heading — the
// fallback 032ed §7 step 2 mandates — never an empty title.
func TestAppsNameFallsBackToClientID(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.grants = grantRow([]string{"openid"})
	env.sessRead.grants[0].ClientName = ""

	rec := env.do(t, http.MethodGet, accountURL("/apps"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `<h2 class="a-panel__heading">client-1</h2>`)
}

// --- U9 ---------------------------------------------------------------------

// Revoking an app's access is a step-up action (E26-family): without fresh
// auth the handler redirects and the store is never asked.
func TestAppsRevokeNeedsStepUp(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, staleSession())
	env.sessRead.grants = grantRow([]string{"openid"})

	rec := env.do(t, http.MethodPost, accountURL("/apps"),
		map[string]string{"action": "revoke", "client_id": "client-1"}, originOK)
	requireRedirect(t, rec, accountURL("/apps")+"?stepup="+ActionConnectedAppsRevoke)

	if env.revoker.grantRevokes != 0 {
		t.Fatal("RevokeGrant ran without a fresh step-up")
	}
	if env.stepUp.lastAction != ActionConnectedAppsRevoke {
		t.Fatalf("step-up action = %q, want %q", env.stepUp.lastAction, ActionConnectedAppsRevoke)
	}
}

// --- ownership + happy path + empty state -----------------------------------

// A client the subject never granted is a 404 — the same cross-subject probe
// discipline B8 applies to session ids (I6).
func TestAppsRevokeForeignClientIs404(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.grants = grantRow([]string{"openid"})

	rec := env.do(t, http.MethodPost, accountURL("/apps"),
		map[string]string{"action": "revoke", "client_id": "client-other"}, originOK)
	requireStatus(t, rec, http.StatusNotFound)
	if env.revoker.grantRevokes != 0 {
		t.Fatal("RevokeGrant ran for a client the subject never granted")
	}
}

func TestAppsRevokeWithFreshAuth(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.grants = grantRow([]string{"openid"})

	rec := env.do(t, http.MethodPost, accountURL("/apps"),
		map[string]string{"action": "revoke", "client_id": "client-1"}, originOK)
	requireRedirect(t, rec, accountURL("/apps")+"?revoked=1")

	if env.revoker.grantRevokes != 1 || env.revoker.lastGrantID != "client-1" {
		t.Fatalf("RevokeGrant calls = %d (id %q), want 1 (client-1)",
			env.revoker.grantRevokes, env.revoker.lastGrantID)
	}
	if env.revoker.lastGrantSubj != "user-1" {
		t.Fatalf("revoked subject = %q, want the session's own subject", env.revoker.lastGrantSubj)
	}
	if env.stepUp.lastAction != ActionConnectedAppsRevoke {
		t.Fatalf("step-up action = %q, want %q", env.stepUp.lastAction, ActionConnectedAppsRevoke)
	}
}

// No grants at all is the empty state, not a blank page.
func TestAppsEmptyState(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())

	rec := env.do(t, http.MethodGet, accountURL("/apps"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "No apps have access to your account")
	requireNoBody(t, rec, "Revoke access")
	// The fixed help slot (022b §B9 wireframe).
	requireBody(t, rec, "Need help? Contact your admin")
}

// A list fault renders the error alert rather than an empty table that would
// read as "you granted nothing".
func TestAppsListFaultRendersAlert(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.grantErr = errStore

	rec := env.do(t, http.MethodGet, accountURL("/apps"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "We couldn&#39;t load this row.")
	requireNoBody(t, rec, "No apps have access to your account")
}
