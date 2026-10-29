package opstorage

import (
	"errors"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

// D016 §8 #2: the engine-facing mappers are pure and unit-tested without a DB —
// client row → op.Client behaviour, auth-request row → op.AuthRequest, and the
// key wrappers → op.SigningKey/op.Key. "Public client ⇒ no secret" is enforced
// by hasSecret()/AuthMethod().

func TestClientDataApplicationType(t *testing.T) {
	tests := []struct {
		appType string
		want    op.ApplicationType
	}{
		{"web", op.ApplicationTypeWeb},
		{"native", op.ApplicationTypeNative},
		{"spa", op.ApplicationTypeUserAgent},
		{"", op.ApplicationTypeWeb},
	}
	for _, tt := range tests {
		t.Run(tt.appType, func(t *testing.T) {
			c := &clientData{clientRow: clientRow{appType: tt.appType}}
			if got := c.ApplicationType(); got != tt.want {
				t.Errorf("ApplicationType() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClientDataAuthMethodPublicNoSecret(t *testing.T) {
	none := "web"
	c := &clientData{clientRow: clientRow{appType: "spa", secretHash: nil}}
	if c.hasSecret() {
		t.Fatal("nil secret_hash must mean no secret")
	}
	if got := c.AuthMethod(); got != oidc.AuthMethodNone {
		t.Errorf("AuthMethod() = %v, want AuthMethodNone for a public client", got)
	}

	empty := ""
	c = &clientData{clientRow: clientRow{appType: "spa", secretHash: &empty}}
	if c.hasSecret() {
		t.Fatal("empty secret_hash must mean no secret")
	}

	hash := "argon2id$..."
	c = &clientData{clientRow: clientRow{appType: none, secretHash: &hash}}
	if !c.hasSecret() {
		t.Fatal("non-empty secret_hash must mean a secret")
	}
	if got := c.AuthMethod(); got != oidc.AuthMethodBasic {
		t.Errorf("AuthMethod() = %v, want AuthMethodBasic for a confidential client", got)
	}
}

func TestClientDataAccessTokenType(t *testing.T) {
	if got := (&clientData{clientRow: clientRow{accessTokenType: "jwt"}}).AccessTokenType(); got != op.AccessTokenTypeJWT {
		t.Errorf("AccessTokenType() = %v, want JWT", got)
	}
	for _, v := range []string{"opaque", "", "weird"} {
		if got := (&clientData{clientRow: clientRow{accessTokenType: v}}).AccessTokenType(); got != op.AccessTokenTypeBearer {
			t.Errorf("AccessTokenType(%q) = %v, want Bearer", v, got)
		}
	}
}

func TestClientDataScopeLifetimeLoginURL(t *testing.T) {
	c := &clientData{
		clientRow:       clientRow{scopes: []string{"openid", "email"}, clientID: "client-1"},
		idTokenLifetime: 5 * time.Minute,
		clockSkew:       2 * time.Second,
		loginURL:        func(id string) string { return "/login/" + id },
	}
	if !c.IsScopeAllowed("email") {
		t.Error("IsScopeAllowed(email) = false, want true")
	}
	if c.IsScopeAllowed("profile") {
		t.Error("IsScopeAllowed(profile) = true, want false")
	}
	if c.IDTokenLifetime() != 5*time.Minute {
		t.Errorf("IDTokenLifetime() = %v, want 5m", c.IDTokenLifetime())
	}
	if c.ClockSkew() != 2*time.Second {
		t.Errorf("ClockSkew() = %v, want 2s", c.ClockSkew())
	}
	if got := c.LoginURL("req-1"); got != "/login/req-1" {
		t.Errorf("LoginURL() = %q, want /login/req-1", got)
	}
	// A client with no login func (null-safe) returns "" rather than panicking.
	if got := (&clientData{}).LoginURL("x"); got != "" {
		t.Errorf("LoginURL() with nil func = %q, want empty", got)
	}
	if c.GetID() != "client-1" {
		t.Errorf("GetID() = %q, want client-1", c.GetID())
	}
}

func TestAuthRequestRowCodeChallenge(t *testing.T) {
	challenge := "abc123"
	plain := "plain"
	s256 := "S256"

	cases := []struct {
		name    string
		ch      *string
		method  *string
		wantNil bool
		want    oidc.CodeChallengeMethod
	}{
		{"nil challenge", nil, nil, true, ""},
		{"empty challenge", strptr(""), nil, true, ""},
		{"default s256", &challenge, nil, false, oidc.CodeChallengeMethodS256},
		{"explicit s256", &challenge, &s256, false, oidc.CodeChallengeMethodS256},
		{"explicit method preserved", &challenge, &plain, false, oidc.CodeChallengeMethod("plain")},
		{"empty method falls back s256", &challenge, strptr(""), false, oidc.CodeChallengeMethodS256},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := &authRequestRow{codeChallenge: tc.ch, codeChallengeMethod: tc.method}
			got := a.GetCodeChallenge()
			if tc.wantNil {
				if got != nil {
					t.Fatalf("GetCodeChallenge() = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("GetCodeChallenge() = nil, want non-nil")
			}
			if got.Method != tc.want {
				t.Errorf("Method = %q, want %q", got.Method, tc.want)
			}
		})
	}
}

func TestAuthRequestRowGetters(t *testing.T) {
	at := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	a := &authRequestRow{
		id:           "req-1",
		clientID:     "client-1",
		subject:      strptr("user-1"),
		scopes:       []string{"openid"},
		responseType: "code",
		redirectURI:  "https://rp.test/cb",
		state:        strptr("st"),
		nonce:        strptr("no"),
		acr:          strptr("acr-1"),
		amr:          []string{"pwd"},
		authTime:     &at,
		done:         true,
	}
	if a.GetID() != "req-1" || a.GetClientID() != "client-1" {
		t.Errorf("id/client getters wrong: %q/%q", a.GetID(), a.GetClientID())
	}
	if a.GetSubject() != "user-1" || a.GetState() != "st" || a.GetNonce() != "no" || a.GetACR() != "acr-1" {
		t.Error("string getters did not deref the pointers")
	}
	if a.GetAudience()[0] != "client-1" {
		t.Error("GetAudience() must be [clientID]")
	}
	if a.GetAuthTime() != at {
		t.Error("GetAuthTime() mismatch")
	}
	if !a.Done() {
		t.Error("Done() = false, want true")
	}
	if a.GetResponseType() != oidc.ResponseTypeCode {
		t.Errorf("GetResponseType() = %v, want code", a.GetResponseType())
	}

	// Nil pointers deref to "" and a nil auth_time to the zero time.
	empty := &authRequestRow{}
	if empty.GetSubject() != "" || empty.GetState() != "" || empty.GetNonce() != "" || empty.GetACR() != "" {
		t.Error("nil pointer getters must return empty strings")
	}
	if !empty.GetAuthTime().IsZero() {
		t.Error("GetAuthTime() with nil = non-zero, want zero time")
	}
}

func TestKeyWrappers(t *testing.T) {
	sk := signingKey{kid: "kid-1", alg: jose.EdDSA, key: "priv"}
	if sk.ID() != "kid-1" || sk.SignatureAlgorithm() != jose.EdDSA || sk.Key() != "priv" {
		t.Errorf("signingKey accessors wrong: %+v", sk)
	}
	pk := publicKey{kid: "kid-1", alg: jose.EdDSA, use: "sig", key: "pub"}
	if pk.ID() != "kid-1" || pk.Algorithm() != jose.EdDSA || pk.Use() != "sig" || pk.Key() != "pub" {
		t.Errorf("publicKey accessors wrong: %+v", pk)
	}
}

func TestNotFoundError(t *testing.T) {
	var err error = notFoundError{msg: "authn: nope"}
	if err.Error() != "authn: nope" {
		t.Errorf("Error() = %q", err.Error())
	}
	// The engine detects misses via the IsNotFound marker method.
	type notFound interface{ IsNotFound() }
	if _, ok := err.(notFound); !ok {
		t.Error("notFoundError must implement IsNotFound()")
	}
}

// U61 (032c C8): ErrAuthRequestNotFound is narrowed to auth-request misses, so
// a future flows call cannot mistake a client/key/code/token miss for
// "already completed" and silently treat it as a redirect.
func TestNotFoundErrorSentinelIsNarrowed(t *testing.T) {
	if !errors.Is(notFoundError{msg: "authn: auth request not found", authReq: true}, ErrAuthRequestNotFound) {
		t.Error("an auth-request miss must match ErrAuthRequestNotFound")
	}
	for _, msg := range []string{
		"authn: client x not found",
		"authn: auth code not found",
		"authn: signing key not found",
		"authn: refresh token not found",
	} {
		if errors.Is(notFoundError{msg: msg}, ErrAuthRequestNotFound) {
			t.Errorf("%q must NOT match ErrAuthRequestNotFound", msg)
		}
	}
}

func TestKeyCacheTTL(t *testing.T) {
	// Zero TTL disables the cache entirely (never a stale serve).
	off := &keyCache{entries: map[string]keyCacheEntry{}}
	off.put("t1", []op.Key{publicKey{kid: "k"}})
	if _, ok := off.get("t1"); ok {
		t.Error("ttl<=0 must not cache")
	}

	on := &keyCache{entries: map[string]keyCacheEntry{}, ttl: time.Minute}
	if _, ok := on.get("t1"); ok {
		t.Error("empty cache must miss")
	}
	on.put("t1", []op.Key{publicKey{kid: "k"}})
	keys, ok := on.get("t1")
	if !ok || len(keys) != 1 {
		t.Fatalf("cache hit = %v/%d, want true/1", ok, len(keys))
	}

	// An already-expired entry must miss.
	on.entries["t2"] = keyCacheEntry{keys: []op.Key{publicKey{kid: "k"}}, expires: time.Now().Add(-time.Second)}
	if _, ok := on.get("t2"); ok {
		t.Error("expired entry must miss")
	}
}

func strptr(s string) *string { return &s }
