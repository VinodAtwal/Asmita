package flows

// A15 / A16 — the error surfaces (032ed §10/§11, §13 U17–U24).

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/ui"
	authncontract "github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

// clientFor is the registered client the happy-path assertions use: its
// allow-list holds the stored redirect_uri EXACTLY.
func clientFor() authncontract.Client {
	return authncontract.Client{
		ClientID:     "client-1",
		DisplayName:  "Acme App",
		RedirectURIs: []string{"https://app.test/cb"},
	}
}

// withClients wires a ClientReader into the flows handler.
func withClients(cl authncontract.Client) func(Deps) Deps {
	return func(d Deps) Deps {
		d.Clients = &fakeClients{cl: cl}
		return d
	}
}

// terminal drives the terminalError* funnel exactly the way a production route
// does — through ui.SecurityHeaders, which mints the per-response nonce that
// ui.Render refuses to render without — so a direct call can assert on the
// page rather than on a bare 500.
func terminal(t *testing.T, noExit bool, status int, code, desc string) *httptest.ResponseRecorder {
	t.Helper()
	h := &handler{deps: Deps{
		Log:      testLogger(),
		Callback: func(context.Context, string) string { return "/cb" },
	}}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if noExit {
			h.terminalErrorNoExit(w, r, status, code, desc)
			return
		}
		h.terminalError(w, r, status, code, desc)
	})
	req := httptest.NewRequest(http.MethodGet, "/t/acme/login", nil)
	req = req.WithContext(issuer.WithPathPrefix(
		issuer.WithTenant(req.Context(), testTenant, testTenantSlug), "/t/"+testTenantSlug))
	rec := httptest.NewRecorder()
	ui.SecurityHeaders(next).ServeHTTP(rec, req)
	return rec
}

// --- U17 --------------------------------------------------------------------

// A live row whose stored redirect_uri is an exact member of the client's
// allow-list ⇒ the Return button carries THAT string, built from the row; the
// engine-supplied description stays inside the collapsed details block.
func TestErrorAttributableReturnLink(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, withClients(clientFor()), seedState("req-1"))

	rec := env.do(t, http.MethodGet,
		"/t/acme/error?error=access_denied&error_description=Denied.&authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusBadRequest)
	body := rec.Body.String()

	requireBody(t, rec,
		"<title>You can&#39;t sign in right now</title>",
		"Acme App couldn&#39;t complete the request.",
		`href="https://app.test/cb?error=access_denied&amp;state=st-1"`,
		"Return to Acme App",
		"<details>",
		"Denied.")
	// The description is OUR page's developer block only — never the link.
	href := hrefOf(t, body, "Return to Acme App")
	if strings.Contains(href, "error_description") || strings.Contains(href, "Denied.") {
		t.Fatalf("outbound href carries the description: %q", href)
	}
	if !strings.Contains(href, "error=access_denied") || !strings.Contains(href, "state=st-1") {
		t.Fatalf("outbound href = %q, want the known code + the stored state", href)
	}
}

// hrefOf pulls the href out of the <a> that follows needle.
func hrefOf(t *testing.T, body, needle string) string {
	t.Helper()
	i := strings.Index(body, needle)
	if i < 0 {
		t.Fatalf("%q not in body", needle)
	}
	seg := body[max(0, i-260):i]
	j := strings.LastIndex(seg, `href="`)
	if j < 0 {
		t.Fatalf("no href before %q", needle)
	}
	seg = seg[j+len(`href="`):]
	k := strings.Index(seg, `"`)
	if k < 0 {
		t.Fatalf("unterminated href before %q", needle)
	}
	return seg[:k]
}

// --- U18 --------------------------------------------------------------------

// Every input that breaks attribution renders the SAME unattributable page:
// generic headline, no outbound link, the description dropped entirely, and
// the raw code nowhere in the copy.
func TestErrorUnattributableIsByteIdentical(t *testing.T) {
	t.Parallel()

	expired := seedState("req-expired")
	expired.Expired = true
	consumed := seedState("req-consumed")
	consumed.Done = true
	badRedirect := seedState("req-bad-redirect")
	badRedirect.RedirectURI = "https://evil.example/cb"

	cases := []struct {
		name   string
		mutate func(Deps) Deps
		query  string
		states []opstorage.SignInState
	}{
		{name: "no id in scope", query: "?error=access_denied&error_description=Denied."},
		{name: "unknown row", query: "?error=access_denied&error_description=Denied.&authRequestID=req-nope",
			states: []opstorage.SignInState{seedState("req-1")}},
		{name: "expired row", query: "?error=access_denied&error_description=Denied.&authRequestID=req-expired",
			states: []opstorage.SignInState{expired}},
		{name: "consumed row", query: "?error=access_denied&error_description=Denied.&authRequestID=req-consumed",
			states: []opstorage.SignInState{consumed}},
		{name: "stored redirect not registered", query: "?error=access_denied&error_description=Denied.&authRequestID=req-bad-redirect",
			states: []opstorage.SignInState{badRedirect},
			mutate: withClients(clientFor())},
		{name: "client does not resolve", query: "?error=access_denied&error_description=Denied.&authRequestID=req-1",
			states: []opstorage.SignInState{seedState("req-1")},
			mutate: func(d Deps) Deps {
				d.Clients = &fakeClients{err: authncontract.ErrClientNotFound}
				return d
			}},
		{name: "no ClientReader seam at all", query: "?error=access_denied&error_description=Denied.&authRequestID=req-1",
			states: []opstorage.SignInState{seedState("req-1")}},
	}

	var first string
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, tc.mutate, tc.states...)
			rec := env.do(t, http.MethodGet, "/t/acme/error"+tc.query, nil, nil)
			requireStatus(t, rec, http.StatusBadRequest)
			body := stripNonce(rec.Body.String())

			requireBody(t, rec,
				"<title>Something went wrong</title>",
				"We couldn&#39;t complete that request.")
			requireNoBody(t, rec, "Return to", "<details>", "Denied.", "access_denied", "Acme App")

			if i == 0 {
				first = body
				return
			}
			if body != first {
				t.Fatalf("render differs from the no-id case (existence oracle):\n--- got ---\n%.600s\n--- want ---\n%.600s", body, first)
			}
		})
	}
}

// --- U19 --------------------------------------------------------------------

// Declining consent is a valid choice: access_denied is amber, not red.
func TestErrorAccessDeniedIsWarningVariant(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil, seedState("req-1"))

	rec := env.do(t, http.MethodGet, "/t/acme/error?error=access_denied", nil, nil)
	requireStatus(t, rec, http.StatusBadRequest)
	requireBody(t, rec, `class="a-alert a-alert--warning"`)
	requireNoBody(t, rec, `a-alert--danger`)

	rec = env.do(t, http.MethodGet, "/t/acme/error?error=server_error", nil, nil)
	requireStatus(t, rec, http.StatusBadRequest)
	requireBody(t, rec, `class="a-alert a-alert--danger"`)
}

// --- U20 --------------------------------------------------------------------

// A16: a live id offers the continuation and the stored-step line; without one
// there is no primary button and no Cancel — a bare /login 404s, so a link
// there would recreate the dead-end loop (§15 C3).
func TestErrorSessionExpiredBranches(t *testing.T) {
	t.Parallel()

	t.Run("live id", func(t *testing.T) {
		t.Parallel()
		st := seedState("req-1")
		st.Step = "credential"
		env := newTestEnv(t, withClients(clientFor()), st)
		rec := env.do(t, http.MethodGet, "/t/acme/error?error=login_required&authRequestID=req-1", nil, nil)
		requireStatus(t, rec, http.StatusUnauthorized)
		requireBody(t, rec,
			"<title>Your session has expired</title>",
			"Sign in again to continue where you left off.",
			"You were about to: sign in",
			"Sign in and continue",
			`href="/t/acme/login?authRequestID=req-1"`,
			"Cancel")
		requireNoBody(t, rec, "login_required")
	})

	t.Run("no live id", func(t *testing.T) {
		t.Parallel()
		env := newTestEnv(t, withClients(clientFor()), seedState("req-1"))
		rec := env.do(t, http.MethodGet, "/t/acme/error?error=login_required", nil, nil)
		requireStatus(t, rec, http.StatusUnauthorized)
		requireBody(t, rec,
			"<title>Your session has expired</title>",
			"Sign in again to continue where you left off.",
			"Return to the app you were using and try again.",
			"Need help? Contact your administrator.")
		requireNoBody(t, rec, "Sign in and continue", "Cancel", "You were about to")
	})
}

// --- U21 --------------------------------------------------------------------

// flows/templates/error.html is gone: the error page is a libs/ui page, so the
// human-headline rule, the help slot and the branded shell hold for every one
// of the 108 terminalError* call sites rather than only for /error.
func TestErrorPageIsALibUIPage(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("templates/error.html"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("flows/templates/error.html still exists (err = %v)", err)
	}

	rec := terminal(t, false, http.StatusInternalServerError, "server_error", tryAgain)

	requireStatus(t, rec, http.StatusInternalServerError)
	body := rec.Body.String()
	requireBody(t, rec, "<title>Something went wrong</title>", tryAgain,
		"Need help? Contact your administrator.", `<html lang="en"`)
	requireNoBody(t, rec, "server_error")
	if !strings.Contains(body, "data-theme=") {
		t.Fatal("the error page does not render through the branded shell")
	}
}

// --- U22 --------------------------------------------------------------------

// An internal terminal error keeps its CALLER's status and shows its own
// constant description as the body (032ed §10's last row).
func TestTerminalErrorKeepsCallerStatus(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status int
		code   string
		desc   string
		want   string
	}{
		{http.StatusNotFound, "invalid_request", invalidOrExpired, invalidOrExpired},
		{http.StatusForbidden, "access_denied", "Request blocked.", "Request blocked."},
		{http.StatusBadRequest, "invalid_request", "Unknown action.", "Unknown action."},
		{http.StatusInternalServerError, "server_error", tryAgain, tryAgain},
	}
	for _, tc := range cases {
		rec := terminal(t, true, tc.status, tc.code, tc.desc)
		requireStatus(t, rec, tc.status)
		requireBody(t, rec, tc.want)
	}
}

// --- U23 / U23a / U23b ------------------------------------------------------

// The destination comes from the stored row: a query carrying any other
// redirect_uri changes nothing, and the description never reaches the href.
func TestErrorReturnLinkIgnoresQueryInput(t *testing.T) {
	t.Parallel()
	base := "/t/acme/error?error=access_denied&error_description=Denied.&authRequestID=req-1"

	env := newTestEnv(t, withClients(clientFor()), seedState("req-1"))
	want := stripNonce(env.do(t, http.MethodGet, base, nil, nil).Body.String())

	// U23: a query-supplied redirect_uri must not move the destination.
	env2 := newTestEnv(t, withClients(clientFor()), seedState("req-1"))
	got := env2.do(t, http.MethodGet,
		base+"&redirect_uri=https://evil.example/", nil, nil)
	requireStatus(t, got, http.StatusBadRequest)
	if stripNonce(got.Body.String()) != want {
		t.Fatal("a query redirect_uri changed the render")
	}
	requireNoBody(t, got, "evil.example")

	// U23a: a script in the description lands in <details> only, never in href.
	env3 := newTestEnv(t, withClients(clientFor()), seedState("req-1"))
	rec := env3.do(t, http.MethodGet,
		"/t/acme/error?error=access_denied&error_description=<script>alert(1)</script>&authRequestID=req-1",
		nil, nil)
	requireStatus(t, rec, http.StatusBadRequest)
	body := rec.Body.String()
	requireBody(t, rec, "Return to Acme App")
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("the description rendered unescaped")
	}
	href := hrefOf(t, body, "Return to Acme App")
	if strings.Contains(href, "error_description") || strings.Contains(href, "script") {
		t.Fatalf("outbound href carries query text: %q", href)
	}
	if !strings.Contains(href, "state=st-1") {
		t.Fatalf("outbound href lost the stored state: %q", href)
	}

	// U23b: an unknown code is not a known RFC 6749 value ⇒ no button at all.
	env4 := newTestEnv(t, withClients(clientFor()), seedState("req-1"))
	rec = env4.do(t, http.MethodGet,
		"/t/acme/error?error=made_up_code&authRequestID=req-1", nil, nil)
	requireStatus(t, rec, http.StatusBadRequest)
	requireNoBody(t, rec, "Return to", "<details>", "made_up_code")
}

// --- U24 --------------------------------------------------------------------

// A16's Cancel is a declined interaction (error=access_denied), and it renders
// only when the stored redirect_uri is an exact registered member.
func TestErrorSessionExpiredCancel(t *testing.T) {
	t.Parallel()

	t.Run("registered redirect", func(t *testing.T) {
		t.Parallel()
		env := newTestEnv(t, withClients(clientFor()), seedState("req-1"))
		rec := env.do(t, http.MethodGet,
			"/t/acme/error?error=login_required&authRequestID=req-1", nil, nil)
		requireStatus(t, rec, http.StatusUnauthorized)
		href := hrefOf(t, rec.Body.String(), ">Cancel<")
		if !strings.Contains(href, "error=access_denied") {
			t.Fatalf("Cancel href = %q, want error=access_denied", href)
		}
		if strings.Contains(href, "login_required") {
			t.Fatalf("Cancel href = %q, must not echo the original code", href)
		}
		if !strings.Contains(href, "state=st-1") {
			t.Fatalf("Cancel href = %q, want the stored state", href)
		}
	})

	t.Run("unregistered redirect", func(t *testing.T) {
		t.Parallel()
		st := seedState("req-1")
		st.RedirectURI = "https://evil.example/cb"
		env := newTestEnv(t, withClients(clientFor()), st)
		rec := env.do(t, http.MethodGet,
			"/t/acme/error?error=login_required&authRequestID=req-1", nil, nil)
		requireStatus(t, rec, http.StatusUnauthorized)
		requireBody(t, rec, "Sign in and continue")
		requireNoBody(t, rec, ">Cancel<")
	})
}

// --- the title table serves only the internal-terminal shape ----------------

// The raw code never becomes the page's sentence, and an unknown code falls
// back to the generic headline.
func TestErrorHeadlinesAreHuman(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{
		"access_denied":   "Access denied",
		"not_found":       "Page not found",
		"invalid_request": "Something went wrong",
		"made_up_code":    "Something went wrong",
	} {
		rec := terminal(t, true, http.StatusBadRequest, code, "ignored")
		requireStatus(t, rec, http.StatusBadRequest)
		requireBody(t, rec, "<title>"+want+"</title>")
		requireNoBody(t, rec, "<title>"+code+"</title>")
	}
}
