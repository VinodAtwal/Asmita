package saml

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// ErrNoPendingRequest is returned by Claim when the RelayState is unknown or
// was already consumed (D031 D5).
var ErrNoPendingRequest = errors.New("saml: no pending saml request")

// Tracker correlates an in-flight SAML request with the pending OIDC
// authorization request (D2). It is the seam: internal/saml defines it, the
// concrete PostgresTracker lives in internal/opstorage, which already owns
// every authn.auth_requests read/write.
type Tracker interface {
	// Begin records the SAML request ID, the RelayState handle and the IdP
	// entity ID against the pending auth request. A request that is missing,
	// expired or already done is an error (no attribution to an unusable
	// request).
	Begin(ctx context.Context, t tenancy.Tenant, authRequestID, samlRequestID, relayState, idpEntityID string) error

	// Claim atomically marks the pending auth request consumed and returns
	// both its id and its SAML request ID. The UPDATE is conditional on
	// saml_consumed_at IS NULL, so a replay returns ErrNoPendingRequest.
	Claim(ctx context.Context, t tenancy.Tenant, relayState string) (authRequestID, samlRequestID string, err error)
}

const relayStateBytes = 32

// NewRelayState returns a fresh opaque, high-entropy RelayState handle (D3).
// It is random bytes — never derived from the auth request's primary key, and
// carrying no tenant or request identifier.
func NewRelayState() (string, error) {
	b := make([]byte, relayStateBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
