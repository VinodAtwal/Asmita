//go:build integration

package outbox

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// 034a §4 integration tests on real Postgres. Placement note: the SQL halves of
// the unit plan (U4 dead-row exclusion, U8's claim predicate) live in
// relay_integration_test.go next to the other claim proofs; U7's real count
// probes live here beside the checker's store.

func testDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func envOr(k, dflt string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return dflt
}

type testEnv struct {
	owner  *pgxpool.Pool
	tenant *pgxpool.Pool
	sys    *pgxpool.Pool
	store  *Store
	audit  *auditstore.Store
	tid    string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	dsn := testDSN(t)
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenant, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		tenant.Close()
		t.Fatalf("system pool: %v", err)
	}
	tid, err := ids.New()
	if err != nil {
		owner.Close()
		tenant.Close()
		sys.Close()
		t.Fatalf("ids.New: %v", err)
	}
	e := &testEnv{owner: owner, tenant: tenant, sys: sys,
		store: NewStore(sys), audit: auditstore.NewStore(tenant), tid: tid}
	t.Cleanup(func() {
		_, _ = sys.Exec(context.Background(), `DELETE FROM authn.outbox WHERE tenant_id = $1`, tid)
		owner.Close()
		tenant.Close()
		sys.Close()
	})
	return e
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// event builds a fact row for this env's tenant.
func (e *testEnv) event(t *testing.T, subject string) evbus.Event {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	return evbus.Event{
		ID: id, Type: subject, Source: Source,
		CorrID: "corr-1", OpID: "op-1", TenantID: e.tid, Region: "local",
		Payload: []byte(`{"client_id":"c1","amr":["pwd"],"aal":1,"acr":"urn:asmita:acr:pwd"}`),
	}
}

// entry mirrors what an emission site records alongside the event (SH-D2).
func entryFor(e evbus.Event) auditcontract.Entry {
	return auditcontract.Entry{
		EventID: e.ID, Subject: e.Type, Source: "authn.session",
		Entity: "sess-1", Action: "authn.session.created", Actor: "test",
		CorrID: e.CorrID, OpID: e.OpID, TenantID: e.TenantID, Region: e.Region,
		Payload: e.Payload,
	}
}

// append commits one event on its own tenant_app tx (an emission site's shape).
func (e *testEnv) append(t *testing.T, ev evbus.Event) {
	t.Helper()
	ctx := context.Background()
	tx, err := tenancy.Begin(ctx, e.tenant, tenancy.Tenant{ID: e.tid, Region: ev.Region})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := e.store.Append(ctx, tx, ev); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("Append: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

func (e *testEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

// I2 (034a §4): one mutation tx writes the audit_log row and the authn.outbox
// row with the SAME event id, and a rollback drops both — no orphan either
// way (STRUCTURE rule 3 / SH-D2).
func TestI2SharedEventIDAndRollback(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()

	t.Run("commit shares one id", func(t *testing.T) {
		ev := e.event(t, SubjectSessionCreated)
		tx, err := tenancy.Begin(ctx, e.tenant, tenancy.Tenant{ID: e.tid, Region: ev.Region})
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		if err := e.store.Append(ctx, tx, ev); err != nil {
			t.Fatalf("Append: %v", err)
		}
		if err := e.audit.RecordAudit(ctx, tx, entryFor(ev)); err != nil {
			t.Fatalf("RecordAudit: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("Commit: %v", err)
		}
		joined := e.count(t, `
			SELECT count(*) FROM authn.outbox o
			JOIN audit.audit_log a ON a.id = o.event_id
			WHERE o.event_id = $1`, ev.ID)
		if joined != 1 {
			t.Fatalf("joined rows = %d, want 1 (audit_log.id = outbox.event_id)", joined)
		}
	})

	t.Run("rollback drops both", func(t *testing.T) {
		ev := e.event(t, SubjectSessionCreated)
		tx, err := tenancy.Begin(ctx, e.tenant, tenancy.Tenant{ID: e.tid, Region: ev.Region})
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		if err := e.store.Append(ctx, tx, ev); err != nil {
			t.Fatalf("Append: %v", err)
		}
		if err := e.audit.RecordAudit(ctx, tx, entryFor(ev)); err != nil {
			t.Fatalf("RecordAudit: %v", err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatalf("Rollback: %v", err)
		}
		if n := e.count(t, `SELECT count(*) FROM authn.outbox WHERE event_id = $1`, ev.ID); n != 0 {
			t.Errorf("outbox rows after rollback = %d, want 0", n)
		}
		if n := e.count(t, `SELECT count(*) FROM audit.audit_log WHERE id = $1`, ev.ID); n != 0 {
			t.Errorf("audit rows after rollback = %d, want 0", n)
		}
	})
}

// I3 (034a §4, mirrors 013 §4.2): WITH CHECK rejects a foreign tenant_id and a
// missing GUC; the system_batch drain sees tenant-written rows (rule 4).
func TestI3RLSAndSystemDrain(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()

	t.Run("cross-tenant insert rejected", func(t *testing.T) {
		ev := e.event(t, SubjectSessionCreated)
		foreign, err := ids.New()
		if err != nil {
			t.Fatalf("ids.New: %v", err)
		}
		ev.TenantID = foreign
		tx, err := tenancy.Begin(ctx, e.tenant, tenancy.Tenant{ID: e.tid, Region: ev.Region})
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := e.store.Append(ctx, tx, ev); err == nil {
			t.Error("cross-tenant Append succeeded; want WITH CHECK rejection")
		}
	})

	t.Run("no tenant GUC rejected", func(t *testing.T) {
		tx, err := e.tenant.Begin(ctx)
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', NULL, true)`); err != nil {
			t.Fatalf("clear GUC: %v", err)
		}
		if err := e.store.Append(ctx, tx, e.event(t, SubjectSessionCreated)); err == nil {
			t.Error("Append with no tenant GUC succeeded; want WITH CHECK rejection")
		}
	})

	t.Run("system drain sees tenant rows", func(t *testing.T) {
		ev := e.event(t, SubjectSessionCreated)
		e.append(t, ev)
		rows, err := e.store.claim(ctx, 10, true, true)
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		found := false
		for _, r := range rows {
			if r.ID == ev.ID {
				found = true
			}
		}
		if !found {
			t.Errorf("system pool did not claim tenant %s's row (BYPASSRLS drain broken)", e.tid)
		}
	})
}

// I5 (034a §4): a published fact lands in audit.inbox keyed by event_id, and a
// redelivery (re-publish) is swallowed by UNIQUE(event_id) — the consumer
// dedupe ledger both relays share (013 §4.2, STRUCTURE rule 3).
func TestI5InboxDedupe(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t, SubjectSessionCreated)
	e.append(t, ev)

	pub := auditstore.NewInboxPublisher(auditstore.NewStore(e.owner))
	relay := NewRelay(e.store, pub, nil, time.Second, 100, testLogger())
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit.inbox WHERE event_id = $1`, ev.ID); n != 1 {
		t.Fatalf("inbox rows = %d, want 1", n)
	}
	// Redelivery (at-least-once): the second publish is swallowed.
	if err := pub.Publish(ctx, ev); err != nil {
		t.Fatalf("re-publish: %v", err)
	}
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("second Pump: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit.inbox WHERE event_id = $1`, ev.ID); n != 1 {
		t.Errorf("inbox rows after redelivery = %d, want 1 (event_id UNIQUE)", n)
	}
}

// U7's real-count half (034a §4): the lag checker status ladder against real
// counts (the pure ladder is outbox_test.go's TestU7LagCheckerStatuses).
func TestU7LagCheckerAgainstPostgres(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	// PendingCount/DeadLetterCount are global signs; make the baseline empty.
	if _, err := e.sys.Exec(ctx, `DELETE FROM authn.outbox`); err != nil {
		t.Fatalf("clear outbox: %v", err)
	}
	checker := NewLagChecker(e.store)
	if checker.Name() != "authn.outbox.lag" || checker.Kind() != contract.KindSubsystem || checker.Critical() {
		t.Errorf("checker metadata wrong: name=%s kind=%s critical=%v",
			checker.Name(), checker.Kind(), checker.Critical())
	}
	if res := checker.Check(ctx); res.Status != contract.StatusPass {
		t.Errorf("empty outbox status=%s, want pass", res.Status)
	}
	if _, err := e.sys.Exec(ctx, `
		INSERT INTO authn.outbox (event_id, tenant_id, region, subject, source, corr_id, op_id, payload)
		SELECT gen_random_uuid(), $1, 'local', $2, 'authn', 'c', 'o', '{}'
		FROM generate_series(1, 1001)`, e.tid, SubjectSessionCreated); err != nil {
		t.Fatalf("seed 1001 pending: %v", err)
	}
	if res := checker.Check(ctx); res.Status != contract.StatusDegraded {
		t.Errorf("1001 pending status=%s, want degraded", res.Status)
	}
	if _, err := e.sys.Exec(ctx, `
		UPDATE authn.outbox SET attempts = $1
		WHERE tenant_id = $2 AND ctid = (SELECT ctid FROM authn.outbox WHERE tenant_id = $2 LIMIT 1)`,
		maxAttempts, e.tid); err != nil {
		t.Fatalf("dead-letter one: %v", err)
	}
	if res := checker.Check(ctx); res.Status != contract.StatusFail {
		t.Errorf("dead-lettered row status=%s, want fail", res.Status)
	}
}
