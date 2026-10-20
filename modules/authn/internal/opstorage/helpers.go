// Helpers shared by the sid claim and the access-token strategy (023c §7.2,
// 023d §7.3): resolving the session behind a grant from our own stored rows.
package opstorage

import (
	"context"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

// sessionIDForAuthRequest resolves the session of the current grant from our
// own rows: the code grant from the auth request, the refresh grant from the
// presented refresh row (023c critic mn-8). The parameter is op.TokenRequest
// because that is what the engine's CanGetPrivateClaimsFromRequest hook hands
// over and op.IDTokenRequest (the userinfo hook type) satisfies it — so both
// call sites compile with one implementation. An empty string means "no
// session" (a login that pre-dates M2.2 or a non-interactive grant).
func (s *Storage) sessionIDForAuthRequest(_ context.Context, req op.TokenRequest) (string, error) {
	switch r := req.(type) {
	case *refreshTokenRow:
		if r.sessionID == nil {
			return "", nil
		}
		return *r.sessionID, nil
	case *authRequestRow:
		return r.sessionID, nil
	default:
		return "", nil
	}
}

// SetUserinfoFromRequest implements op.CanSetUserinfoFromRequest: it adds the
// `sid` claim to the id_token so a relying party can key back-channel logout on
// the session (023c §7.2). It is called only from CreateIDToken, so `sid` lands
// in the id_token and never in /userinfo or introspection. A missing session is
// not an error — the login simply gets no sid.
func (s *Storage) SetUserinfoFromRequest(ctx context.Context, userinfo *oidc.UserInfo, req op.IDTokenRequest, _ []string) error {
	sid, err := s.sessionIDForAuthRequest(ctx, req)
	if err != nil || sid == "" {
		return nil
	}
	if userinfo.Claims == nil {
		userinfo.Claims = map[string]any{}
	}
	userinfo.Claims["sid"] = sid
	return nil
}
