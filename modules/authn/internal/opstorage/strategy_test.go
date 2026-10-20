package opstorage

import (
	"context"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/op"
)

// 023d §8 #3 — on the JWT access-token path the engine calls
// CanGetPrivateClaimsFromRequest (exclusively, instead of
// GetPrivateClaimsFromScopes); it must contribute only the session anchor `sid`
// and leave the standard claims (sub/aud/exp/jti) to the engine.
func TestGetPrivateClaimsFromRequestSid(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	subject := "u1"
	req := &authRequestRow{clientID: "c1", subject: &subject, sessionID: "sess-1"}

	claims, err := s.GetPrivateClaimsFromRequest(context.Background(), req, []string{"openid"})
	if err != nil {
		t.Fatalf("GetPrivateClaimsFromRequest: %v", err)
	}
	if len(claims) != 1 || claims["sid"] != "sess-1" {
		t.Errorf("claims = %v, want {sid: sess-1}", claims)
	}
	if _, ok := claims["sub"]; ok {
		t.Error("sub present: it is a standard claim the engine sets itself")
	}
}

// A sessionless grant contributes no claims at all, never an empty sid.
func TestGetPrivateClaimsFromRequestNoSession(t *testing.T) {
	t.Parallel()
	s := &Storage{}
	claims, err := s.GetPrivateClaimsFromRequest(context.Background(), fakeTokenRequest{}, nil)
	if err != nil {
		t.Fatalf("GetPrivateClaimsFromRequest: %v", err)
	}
	if len(claims) != 0 {
		t.Errorf("claims = %v, want empty", claims)
	}
}

// The optional engine hooks 023d relies on are implemented by the storage.
var (
	_ op.CanGetPrivateClaimsFromRequest = (*Storage)(nil)
	_ op.CanSetUserinfoFromRequest      = (*Storage)(nil)
)
