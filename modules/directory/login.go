package directory

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/loginverify"
)

// NewCredentialVerifier returns the directory-owned password check (032a). The
// composition root injects it into authn's flows (S2) without importing
// directory internals.
func NewCredentialVerifier(pool *pgxpool.Pool) contract.CredentialVerifier {
	return loginverify.New(pool)
}

// NewIdentifierResolver returns the directory-owned identifier→subject lookup
// (032a), same wiring pattern as NewSubjectResolver.
func NewIdentifierResolver(pool *pgxpool.Pool) contract.IdentifierResolver {
	return loginverify.New(pool)
}
