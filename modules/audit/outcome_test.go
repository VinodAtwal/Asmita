package audit

import "testing"

// TestDeriveOutcome is 036e U11 (§4): the write-time 025 §3 S1 rule — payload
// override first, then the action token's last segment, failure before deny.
func TestDeriveOutcome(t *testing.T) {
	cases := []struct {
		name    string
		action  string
		payload string
		want    string
	}{
		{"payload override verbatim", "authz.decision.allow", `{"outcome":"denied"}`, "denied"},
		{"login failed", "authn.login.failed", `{}`, "failure"},
		{"decision deny", "authz.decision.deny", `{}`, "denied"},
		{"decision allow", "authz.decision.allow", `{}`, "success"},
		{"unknown token defaults success", "user.create", `{}`, "success"},
		{"failure before deny precedence", "x.error_denied", `{}`, "failure"},
		{"rejected token", "authn.recovery.code_rejected", `{}`, "failure"},
		{"detected token", "authn.token.reuse_detected", `{}`, "denied"},
		{"garbage payload ignored", "user.create", `not-json`, "success"},
		{"invalid override ignored", "user.create", `{"outcome":"bogus"}`, "success"},
		{"empty payload", "authn.mfa.challenge_failed", ``, "failure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveOutcome(tc.action, []byte(tc.payload)); got != tc.want {
				t.Errorf("deriveOutcome(%q, %s) = %q, want %q", tc.action, tc.payload, got, tc.want)
			}
		})
	}
}
