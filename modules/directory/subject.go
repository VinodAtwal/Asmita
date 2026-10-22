package directory

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/subjectresolver"
)

// NewSubjectResolver returns the directory's subject-key lookup: the generic
// "which user does this external identity belong to?" resolver (M2.6 D11).
// It is exposed from the module's root so the composition root can inject it
// into a consumer module (authn's SAML SP today; SCIM and the legacy
// importers in M4) without importing the directory's internals.
func NewSubjectResolver(pool *pgxpool.Pool) contract.UserResolver {
	return subjectresolver.New(pool)
}
