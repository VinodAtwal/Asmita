package main

import (
	"strings"
	"testing"
)

// 036c §4 U17: runAuthzGrant argument validation fails BEFORE any DB touch
// (flag parse → tenant → email/subject exclusivity → DATABASE_URL, in that
// order — the pool opens last).
func TestRunAuthzGrantArgValidation(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing -tenant", nil, "usage:"},
		{"both -email and -subject",
			[]string{"-tenant", "t1", "-email", "a@example.com", "-subject", "u1"},
			"exactly one"},
		{"neither -email nor -subject", []string{"-tenant", "t1"}, "exactly one"},
		{"missing DATABASE_URL",
			[]string{"-tenant", "t1", "-subject", "00000000-0000-7000-8000-000000000001"},
			"DATABASE_URL is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := runAuthzGrant(tc.args)
			if err == nil {
				t.Fatal("err = nil, want usage error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}
