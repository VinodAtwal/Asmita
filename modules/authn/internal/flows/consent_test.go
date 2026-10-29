package flows

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

// consentState is the row every consent test starts from: already proven,
// sitting at the consent step.
func consentState(id string) opstorage.SignInState {
	st := seedState(id)
	st.Step = "consent"
	st.Subject = "user-1"
	st.Identifier = "alice@acme.test"
	st.AMR = []string{"pwd"}
	st.AAL = 1
	return st
}

// --- U21/U22: no consent page without a proven subject (deny-closed) --------

func TestConsentGETWrongStepRedirectsToLogin(t *testing.T) {
	env := newTestEnv(t, nil, seedState("req-1")) // step=identifier
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")
	requireNoBody(t, rec, `class="a-scopes"`, "Allow")
}

func TestConsentGETEmptySubjectRedirectsToLogin(t *testing.T) {
	st := consentState("req-1")
	st.Subject = ""
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireRedirect(t, rec, "/t/acme/login?authRequestID=req-1")
	requireNoBody(t, rec, `class="a-scopes"`)
}

// --- U21a: an expired request at consent is a terminal 404 (032c §5.7) -------

func TestConsentGETExpiredRenders404NoExitLink(t *testing.T) {
	// An auth request that expires while sitting at the consent screen renders
	// the terminal 404 — not the A5 page (200). The exit link is omitted
	// (terminalErrorNoExit): the id is no longer live.
	st := consentState("req-1")
	st.Expired = true
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusNotFound)
	requireNoBody(t, rec, `class="a-scopes"`, "Allow", "Back to sign in")
}

// --- U23/U24: a covering grant skips A5 unless prompt=consent (D8) ----------

func TestConsentGETCoveringGrantSkipsPage(t *testing.T) {
	env := newTestEnv(t, nil, consentState("req-1"))
	env.grants.covers = true
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireRedirect(t, rec, "https://op.test/authorize/callback?id=req-1")
	requireNoBody(t, rec, `class="a-scopes"`, "Allow")
	// The request is completed on the skip path.
	if !env.signin.states["req-1"].Done {
		t.Fatal("a covering grant must finalize the request")
	}
}

func TestConsentGETPromptConsentRendersWithCoveringGrant(t *testing.T) {
	st := consentState("req-1")
	st.Prompt = []string{"consent"}
	env := newTestEnv(t, nil, st)
	env.grants.covers = true
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `class="a-scopes"`, "Allow", "Deny")
}

// --- U25: a GrantCovers error asks anyway ------------------------------------

func TestConsentGETGrantErrorAsks(t *testing.T) {
	env := newTestEnv(t, nil, consentState("req-1"))
	env.grants.err = errors.New("grants down")
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, `class="a-scopes"`)
	if !strings.Contains(env.logs.String(), "grant lookup failed") {
		t.Fatal("the grant failure must be logged")
	}
}

// --- U26/U27: A5 names the application and never drops a scope (D12/D13) ----

func TestConsentGETTitleFromDisplayNameOnly(t *testing.T) {
	st := consentState("req-1")
	st.ClientName = "Acme App"
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireBody(t, rec, "Acme App wants access")
	requireNoBody(t, rec, "client-1")

	st2 := consentState("req-1")
	st2.ClientName = ""
	env2 := newTestEnv(t, nil, st2)
	rec2 := env2.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireBody(t, rec2, "An application wants access")
	requireNoBody(t, rec2, "client-1")
}

func TestConsentGETRendersEveryScope(t *testing.T) {
	st := consentState("req-1")
	st.Scopes = []string{"openid", "email", "urn:acme:custom"}
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	requireBody(t, rec,
		"Confirm your identity",
		"See your email address",
		"urn:acme:custom", // an unknown scope keeps its raw name, never dropped
	)
}

// --- U51: A5's [Switch] targets /login, never /consent (F19) ----------------

func TestConsentGETSwitchTargetsLogin(t *testing.T) {
	env := newTestEnv(t, nil, consentState("req-1"))
	rec := env.do(t, http.MethodGet, consentURL("req-1"), nil, nil)
	// html/template escapes & in a URL attribute — the rendered href carries
	// `&amp;`, which the browser decodes back to & on parse.
	requireBody(t, rec, `href="/t/acme/login?authRequestID=req-1&amp;reenter=1"`)
	requireNoBody(t, rec, `href="/t/acme/consent?authRequestID=req-1&amp;reenter=1"`)
}

// --- U52: consentTitle ------------------------------------------------------

func TestConsentTitle(t *testing.T) {
	if got := consentTitle("Acme"); got != "Acme wants access" {
		t.Errorf("consentTitle(Acme) = %q", got)
	}
	if got := consentTitle(""); got != "An application wants access" {
		t.Errorf("consentTitle(empty) = %q", got)
	}
	for _, name := range []string{consentTitle("Acme"), consentTitle("")} {
		if strings.Contains(name, "client-") {
			t.Errorf("consentTitle must never carry a client_id: %q", name)
		}
	}
}

// --- U28/U29: allow completes, deny deletes (D17/D18) -----------------------

func TestConsentPOSTAllowFinalizes(t *testing.T) {
	st := consentState("req-1")
	st.AuthTime = mustTime(t, "2026-10-28T09:00:00Z")
	env := newTestEnv(t, nil, st)
	rec := env.do(t, http.MethodPost, consentURL("req-1"),
		map[string]string{"action": "allow"}, originOK)
	requireRedirect(t, rec, "https://op.test/authorize/callback?id=req-1")

	calls := env.signin.auths
	if len(calls) != 1 {
		t.Fatalf("SetAuthRequestAuthorized calls = %d, want 1", len(calls))
	}
	c := calls[0]
	if c.subject != "user-1" || c.aal != 1 || len(c.amr) != 1 || c.amr[0] != "pwd" {
		t.Fatalf("finalize used the wrong proof: %+v", c)
	}
}

func TestConsentPOSTDenyDeletesRowAndBuildsErrorRedirect(t *testing.T) {
	env := newTestEnv(t, nil, consentState("req-1"))
	rec := env.do(t, http.MethodPost, consentURL("req-1"),
		map[string]string{"action": "deny"}, originOK)
	requireRedirect(t, rec, "https://app.test/cb?error=access_denied&state=st-1")

	if _, err := env.signin.SignInState(context.Background(), testTenant, "req-1"); !errors.Is(err, opstorage.ErrAuthRequestNotFound) {
		t.Fatalf("deny must delete the row; SignInState err = %v", err)
	}
	if len(env.signin.denies) != 1 || env.signin.denies[0] != "user_denied" {
		t.Fatalf("deny reason = %v, want [user_denied]", env.signin.denies)
	}
}

// --- U30: the consent POST carries the same origin defence ------------------

func TestConsentPOSTBadOriginIs403(t *testing.T) {
	env := newTestEnv(t, nil, consentState("req-1"))
	rec := env.do(t, http.MethodPost, consentURL("req-1"),
		map[string]string{"action": "deny"}, map[string]string{"Origin": "https://evil.test"})
	requireStatus(t, rec, http.StatusForbidden)
	if len(env.signin.denies) != 0 || env.signin.states["req-1"].Done {
		t.Fatal("a rejected-origin POST must not change the row")
	}
}

// --- U63: consentPOST loads state like consentGET (N6) ----------------------

func TestConsentPOSTLoadSplit(t *testing.T) {
	cases := []struct {
		name   string
		id     string
		mutate func(Deps) Deps
		inject func(*fakeSignIn)
		want   int
		noCopy bool
	}{
		{"missing id", "", nil, nil, http.StatusNotFound, false},
		{"not found", "nope", nil, nil, http.StatusNotFound, false},
		{"store down", "req-1", nil, func(f *fakeSignIn) { f.loadErr = errStore }, http.StatusInternalServerError, true},
		{"nil store", "req-1", func(d Deps) Deps { d.SignIn = nil; return d }, nil, http.StatusInternalServerError, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := newTestEnv(t, c.mutate, consentState("req-1"))
			if c.inject != nil {
				c.inject(env.signin)
			}
			rec := env.do(t, http.MethodPost, consentURL(c.id),
				map[string]string{"action": "allow"}, originOK)
			requireStatus(t, rec, c.want)
			if c.noCopy {
				requireNoBody(t, rec, invalidOrExpired)
			}
			// The allow branch never runs on a failed load.
			if len(env.signin.auths) != 0 {
				t.Fatal("allow must not run on a failed load")
			}
		})
	}
}

func mustTime(t *testing.T, s string) *time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return &ts
}
