package directory

import (
	"log/slog"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschemastore"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/credentials"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/identifiers"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/users"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserDeps are the collaborators the self-service seams (032ea) need. The
// composition root passes the pools it already built; Audit and Log come from
// the host. SystemPool is only used to construct the outbox store — the append
// itself always runs on the caller's transaction.
type UserDeps struct {
	TenantPool *pgxpool.Pool
	SystemPool *pgxpool.Pool
	Audit      auditcontract.AuditRecorder
	Log        *slog.Logger
}

// newUserSeam builds the ONE concrete type that satisfies contract.UserWriter,
// contract.UserReader and contract.AttributeSchema (the loginverify precedent —
// one implementation, three narrow views, so registration, account and the
// attribute validator can never disagree).
func newUserSeam(d UserDeps) *users.Service {
	return users.New(users.Deps{
		Pool:   d.TenantPool,
		Store:  store.New(),
		Schema: attributeschemastore.New(d.TenantPool),
		Ids:    identifiers.New(d.TenantPool),
		Creds:  credentials.New(d.TenantPool),
		Outbox: outbox.NewStore(d.SystemPool),
		Audit:  d.Audit,
		Log:    d.Log,
	})
}

// NewUserWriter returns the directory-owned self-service write surface (032ea
// §4.2). The composition root injects it into authn's flows without importing
// directory internals.
func NewUserWriter(d UserDeps) contract.UserWriter { return newUserSeam(d) }

// NewUserReader returns the directory-owned account read model (032ea §4.3):
// A7's pre-fill, B1's identity line and B2's editable bag all read through it.
func NewUserReader(d UserDeps) contract.UserReader { return newUserSeam(d) }
