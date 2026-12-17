package httpapi

import (
	"context"
	"testing"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// U12 directory half (036e §4): recordMutation's Actor — the PEP-seeded
// principal wins when present, "admin" stays the fallback (CLI, seeds,
// non-gated flows). Outbox.Append and the recorder only forward the tx, so an
// embedded-nil stubTx with a no-op Exec is enough; both are faked.

type stubTx struct{ pgx.Tx } // Exec overridden below; nothing else is called

func (stubTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

type fakeRecorder struct {
	entries []auditcontract.Entry
}

func (f *fakeRecorder) RecordAudit(_ context.Context, _ pgx.Tx, e auditcontract.Entry) error {
	f.entries = append(f.entries, e)
	return nil
}

func TestRecordMutationActor(t *testing.T) {
	cases := []struct {
		name string
		ctx  func(context.Context) context.Context
		want string
	}{
		{"principal on ctx wins", func(ctx context.Context) context.Context {
			return gwycontract.WithPrincipal(ctx, gwycontract.Principal{Subject: "u-subject", SessionID: "ses-1"})
		}, "u-subject"},
		{"no principal → admin", func(ctx context.Context) context.Context { return ctx }, "admin"},
		{"empty subject → admin", func(ctx context.Context) context.Context {
			return gwycontract.WithPrincipal(ctx, gwycontract.Principal{Subject: ""})
		}, "admin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &fakeRecorder{}
			h := newHandler(Config{TenantID: "t1", Region: "r1"}, Deps{
				Outbox: outbox.NewStore(nil),
				Audit:  rec,
			})
			ctx := tc.ctx(context.Background())
			if err := h.recordMutation(ctx, stubTx{}, "user.update", "iam.v1.user.updated",
				"user", "u1"); err != nil {
				t.Fatalf("recordMutation: %v", err)
			}
			if len(rec.entries) != 1 {
				t.Fatalf("entries = %d, want 1", len(rec.entries))
			}
			if got := rec.entries[0].Actor; got != tc.want {
				t.Errorf("actor = %q, want %q", got, tc.want)
			}
		})
	}
}
