package loginverify

import (
	"reflect"
	"testing"
)

func TestCandidateTypes(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{"U1 email shape", "a@b.co", []string{"email", "username"}},
		{"U2 phoneish with space", "+1 555 0100", []string{"phone", "username"}},
		{"U2b raw E.164", "+15550100", []string{"phone", "username"}},
		{"U3 plain username", "jsmith", []string{"username"}},
		{"U4 empty", "", []string{"username"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := candidateTypes(tt.raw); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("candidateTypes(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestIsPhoneish(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want bool
	}{
		{"digits only", "123", true},
		{"contains a letter", "12a", false},
		{"plus alone", "+", false},
		{"E.164", "+15550100", true},
		{"spaced human form", "+1 555 0100", true},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isPhoneish(tt.s); got != tt.want {
				t.Errorf("isPhoneish(%q) = %v, want %v", tt.s, got, tt.want)
			}
		})
	}
}
