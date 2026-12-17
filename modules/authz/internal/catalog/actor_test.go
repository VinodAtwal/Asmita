package catalog

import (
	"context"
	"testing"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5"
)

// U12 (036e §4): recordMutation's Actor — the PEP-seeded principal wins when
// present, "admin" stays the fallback (CLI, seeds, non-gated flows). The tx is
// never touched by recordMutation itself (it is forwarded to the recorder), so
// an embedded-nil stubTx is enough; the recorder is faked.

type stubTx struct{ pgx.Tx } // recordMutation never calls it directly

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
			s := &Store{audit: rec}
			ctx := tc.ctx(context.Background())
			if err := s.recordMutation(ctx, stubTx{}, tenancy.Tenant{ID: "t1", Region: "r1"},
				"authz.role.create", "editor", map[string]any{"name": "editor"}); err != nil {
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
