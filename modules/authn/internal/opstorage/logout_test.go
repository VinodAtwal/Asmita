package opstorage

import (
	"context"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

// 023c §8 #1: the sid claim lands on the id_token only, only when the login has
// a session, and never on the userinfo surface.

func TestSetUserinfoFromRequestAddsSid(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	ui := &oidc.UserInfo{}
	subject := "u1"
	req := &authRequestRow{clientID: "c1", subject: &subject, sessionID: "sess-1"}

	if err := s.SetUserinfoFromRequest(context.Background(), ui, req, []string{"openid"}); err != nil {
		t.Fatalf("SetUserinfoFromRequest: %v", err)
	}
	if got := ui.Claims["sid"]; got != "sess-1" {
		t.Errorf("sid claim = %v, want %q", got, "sess-1")
	}
}

func TestSetUserinfoFromRequestNoSessionNoClaim(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	ui := &oidc.UserInfo{}
	subject := "u1"
	req := &authRequestRow{clientID: "c1", subject: &subject}

	if err := s.SetUserinfoFromRequest(context.Background(), ui, req, []string{"openid"}); err != nil {
		t.Fatalf("SetUserinfoFromRequest: %v", err)
	}
	if _, ok := ui.Claims["sid"]; ok {
		t.Error("sid claim present for a sessionless login")
	}
}

// A refresh grant carries the family's session (023b §7.7); a non-interactive
// grant carries none.
func TestSessionIDForAuthRequestRefresh(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	sid := "sess-9"
	got, err := s.sessionIDForAuthRequest(context.Background(), &refreshTokenRow{sessionID: &sid})
	if err != nil || got != sid {
		t.Fatalf("sessionIDForAuthRequest = %q, %v; want %q", got, err, sid)
	}
	got, err = s.sessionIDForAuthRequest(context.Background(), &refreshTokenRow{})
	if err != nil || got != "" {
		t.Fatalf("sessionless refresh = %q, %v; want empty", got, err)
	}
}

func TestSessionIDForAuthRequestUnknownType(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	got, err := s.sessionIDForAuthRequest(context.Background(), fakeTokenRequest{})
	if err != nil || got != "" {
		t.Fatalf("unknown request type = %q, %v; want empty, nil", got, err)
	}
}

// fakeTokenRequest is the minimal op.TokenRequest the default arm falls to.
type fakeTokenRequest struct{}

func (fakeTokenRequest) GetSubject() string    { return "u" }
func (fakeTokenRequest) GetAudience() []string { return nil }
func (fakeTokenRequest) GetScopes() []string   { return nil }

var _ op.TokenRequest = fakeTokenRequest{}

func TestSidFromHintNilSafe(t *testing.T) {
	t.Parallel()
	if got := sidFromHint(nil); got != "" {
		t.Errorf("sidFromHint(nil) = %q, want empty", got)
	}
	if got := sidFromHint(&oidc.IDTokenClaims{SessionID: "s1"}); got != "s1" {
		t.Errorf("sidFromHint = %q, want s1", got)
	}
}

// The userinfo endpoint must never leak the sid (023c §8 #1).
func TestSetUserinfoFromScopesHasNoSid(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	ui := &oidc.UserInfo{}
	if err := s.SetUserinfoFromScopes(context.Background(), ui, "u1", "c1", []string{"openid"}); err != nil {
		t.Fatalf("SetUserinfoFromScopes: %v", err)
	}
	if _, ok := ui.Claims["sid"]; ok {
		t.Error("sid claim present on the userinfo surface")
	}
}
