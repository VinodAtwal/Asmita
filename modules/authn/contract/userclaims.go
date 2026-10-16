// Package contract is the authn module's public edge: zero cross-module deps
// (pure DTOs + interfaces). Other modules may import it without taking a
// dependency on authn internals.
package contract

import "context"

// UserInfo is the scope-gated claim set authn publishes for a subject.
type UserInfo struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// UserClaims resolves the claims for one subject within a tenant. The M2.1
// default is a seeded-subject stub; the directory-backed implementation lands
// at M2.5 (D016 §7.4b).
type UserClaims interface {
	Claims(ctx context.Context, tenantID, subject string, scopes []string) (UserInfo, error)
}
