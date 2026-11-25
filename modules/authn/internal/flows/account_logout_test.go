package flows

// A14 — sign out (032ed §9, §13 U14–U16).

import (
	"net/http"
	"strings"
	"testing"
)

// blockFrom returns the markup from needle to the closing </div>, so a test can
// assert what sits inside one alert block rather than anywhere on the page.
func blockFrom(body, needle string) string {
	i := strings.Index(body, needle)
	if i < 0 {
		return ""
	}
	j := strings.Index(body[i:], "</div>")
	if j < 0 {
		return ""
	}
	return body[i : i+j]
}

// --- U14 --------------------------------------------------------------------

// The sign-out confirm offers all three escalating actions, and "Sign out
// everywhere" sits inside its OWN warning block carrying the caveat copy —
// it is the only one that ends this session too.
func TestLogoutConfirmShowsAllThreeActions(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.sessRead.sessions = sessionRows()

	rec := env.do(t, http.MethodGet, "/t/acme/logout", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	body := rec.Body.String()

	for _, action := range []string{`value="sign_out"`, `value="sign_out_others"`, `value="sign_out_everywhere"`} {
		if !strings.Contains(body, action) {
			t.Errorf("sign-out confirm is missing action %s", action)
		}
	}
	block := blockFrom(body, `<div class="a-alert a-alert--warning" role="note">`)
	if block == "" {
		t.Fatal("Sign out everywhere has no warning block of its own")
	}
	requireBody(t, rec, "This can take a moment.")
	if !strings.Contains(block, "Sign out everywhere") || !strings.Contains(block, "This can take a moment.") {
		t.Fatalf("the warning block does not carry the everywhere action:\n%s", block)
	}
	// The count summary comes from the read model (§9).
	requireBody(t, rec, "You&#39;re signed in on 2 devices.")
	// The fixed help slot (021c §A14 wireframe, 032ed §9 slot table).
	requireBody(t, rec, "Need help? Contact your admin")
}

// --- U15 ---------------------------------------------------------------------

// Each action is genuinely distinct: here / others / everywhere (022c §A14).
func TestLogoutPostActions(t *testing.T) {
	t.Parallel()

	t.Run("sign_out_others keeps this session", func(t *testing.T) {
		t.Parallel()
		env := newCentreEnv(t, liveSession())
		env.sessRead.sessions = sessionRows()

		rec := env.do(t, http.MethodPost, "/t/acme/logout",
			map[string]string{"action": "sign_out_others"}, originOK)
		requireRedirect(t, rec, "/t/acme/account?notice=others_signed_out")

		if env.revoker.revokeOthers != 1 {
			t.Fatalf("RevokeAllOthers calls = %d, want 1", env.revoker.revokeOthers)
		}
		if env.revoker.lastSubject != "user-1" || env.revoker.lastKeep != "sess-1" {
			t.Fatalf("RevokeAllOthers(%q, %q), want (user-1, sess-1)",
				env.revoker.lastSubject, env.revoker.lastKeep)
		}
		if env.resolver.endCalls != 0 {
			t.Fatal("the caller's own session was ended by sign_out_others")
		}
		if rec.Header().Get("Set-Cookie") != "" {
			t.Fatal("sign_out_others must not sweep the caller's cookie")
		}
	})

	t.Run("sign_out_everywhere ends the subject's sessions", func(t *testing.T) {
		t.Parallel()
		env := newCentreEnv(t, liveSession())

		rec := env.do(t, http.MethodPost, "/t/acme/logout",
			map[string]string{"action": "sign_out_everywhere"}, originOK)
		requireRedirect(t, rec, "/t/acme/logout?state=signed_out")

		if env.global.calls != 1 || env.global.subject != "user-1" {
			t.Fatalf("RevokeAllForSubject calls = %d (subject %q), want 1 (user-1)",
				env.global.calls, env.global.subject)
		}
		if env.revoker.revokeOthers != 0 {
			t.Fatal("sign_out_everywhere ran the per-device sweep too")
		}
		if cookie := rec.Header().Get("Set-Cookie"); !strings.Contains(cookie, "Max-Age=0") {
			t.Fatalf("session cookie not swept: Set-Cookie = %q", cookie)
		}
	})

	t.Run("plain sign_out ends this session", func(t *testing.T) {
		t.Parallel()
		env := newCentreEnv(t, liveSession())

		rec := env.do(t, http.MethodPost, "/t/acme/logout",
			map[string]string{"action": "sign_out"}, originOK)
		requireRedirect(t, rec, "/t/acme/logout?state=signed_out")

		if env.resolver.endCalls != 1 {
			t.Fatalf("EndSession calls = %d, want 1", env.resolver.endCalls)
		}
		if got := env.resolver.endReasons[len(env.resolver.endReasons)-1]; got != "logout" {
			t.Fatalf("EndSession reason = %q, want logout", got)
		}
		if cookie := rec.Header().Get("Set-Cookie"); !strings.Contains(cookie, "Max-Age=0") {
			t.Fatalf("session cookie not swept: Set-Cookie = %q", cookie)
		}
	})
}

// An unknown action is a 400, never an implicit sign-out.
func TestLogoutPostUnknownActionIs400(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())

	rec := env.do(t, http.MethodPost, "/t/acme/logout",
		map[string]string{"action": "sign_out_everything"}, originOK)
	requireStatus(t, rec, http.StatusBadRequest)
	if env.resolver.endCalls != 0 || env.global.calls != 0 {
		t.Fatal("an unknown action mutated anything")
	}
}

// A store fault must never look like a successful sign-out: 500, no sweep
// (033 rule, carried into A14).
func TestLogoutPostResolveFaultIs500WithoutSweep(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, liveSession())
	env.resolver.resolveErr = errStore

	rec := env.do(t, http.MethodPost, "/t/acme/logout",
		map[string]string{"action": "sign_out"}, originOK)
	requireStatus(t, rec, http.StatusInternalServerError)
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatal("a fault swept the cookie, which would read as a completed sign-out")
	}
	if env.resolver.endCalls != 0 {
		t.Fatal("a fault ended the session")
	}
}

// --- U16 --------------------------------------------------------------------

// No live session ⇒ the shell-auth signed-out render, with no account nav
// (033 behaviour preserved).
func TestLogoutGetWithoutSessionIsSignedOut(t *testing.T) {
	t.Parallel()
	env := newCentreEnv(t, nil)

	rec := env.do(t, http.MethodGet, "/t/acme/logout", nil, nil)
	requireStatus(t, rec, http.StatusOK)
	requireBody(t, rec, "You have been signed out.")
	requireNoBody(t, rec, "Danger zone", "Connected apps", "Your sessions")
}
