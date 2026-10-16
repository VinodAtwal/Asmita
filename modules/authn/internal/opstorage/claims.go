package opstorage

import (
	"context"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
)

// SeedSubject is the subject the conformance seed creates in the directory and
// the login stub authenticates as (D016 §7.6/§7.8).
const SeedSubject = "0192f9a0-0000-7000-8000-000000000001"

// stubClaims is the M2.1 UserClaims default (D016 §7.4b): it answers for the
// seeded subject only and never reads another module's store. The
// directory-backed implementation lands at M2.5.
type stubClaims struct{}

func (stubClaims) Claims(_ context.Context, _, subject string, _ []string) (contract.UserInfo, error) {
	if subject != SeedSubject {
		return contract.UserInfo{Subject: subject}, nil
	}
	return contract.UserInfo{
		Subject:       subject,
		Email:         SeedSubject + "@conformance.invalid",
		EmailVerified: true,
		Name:          "Conformance Subject",
	}, nil
}
