//go:build integration

package audit

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/modules/audit/contract"
	gatewaycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests need a Postgres with the audit schema migrated (make dev && make
// migrate). They skip when DATABASE_URL is unset so `make check` stays hermetic.

func newITestStore(t *testing.T) *Store {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewStore(pool)
}

func countRows(t *testing.T, s *Store, table, col, id string) int {
	t.Helper()
	var n int
	err := s.pool.QueryRow(context.Background(),
		fmt.Sprintf("SELECT count(*) FROM audit.%s WHERE %s=$1", table, col), id).Scan(&n)
	if err != nil {
		t.Fatalf("count %s.%s=%s: %v", table, col, id, err)
	}
	return n
}

// recordProbe writes one audit+outbox fact on its own tx (the shape a business
// module shares with the recorder seam, D006 §4).
func recordProbe(t *testing.T, s *Store, tenantID, region, corrID, opID string) contract.Entry {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	e := contract.Entry{
		EventID: id, Subject: "test.v1.probe.hit", Source: "audit.test",
		Entity: "probe", Action: "hit", Actor: "probe",
		CorrID: corrID, OpID: opID, TenantID: tenantID, Region: region,
		Payload: []byte("{}"),
	}
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := s.Record(ctx, tx, e); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("record: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return e
}

func TestRecordOneTxWritesAuditAndOutbox(t *testing.T) {
	s := newITestStore(t)
	e := recordProbe(t, s, "t1", "r1", "corr-1", "op-1")
	for _, c := range []struct{ table, col string }{
		{"outbox", "event_id"},
		{"audit_log", "id"},
	} {
		if n := countRows(t, s, c.table, c.col, e.EventID); n != 1 {
			t.Errorf("%s.%s=%s count=%d, want 1", c.table, c.col, e.EventID, n)
		}
	}
	if n := countRows(t, s, "outbox", "event_id", e.EventID); n != 1 {
		t.Errorf("outbox pending count=%d", n)
	}
}

func TestRecordAuditOnlyWritesNoOutbox(t *testing.T) {
	s := newITestStore(t)
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	e := contract.Entry{
		EventID: id, Entity: "user-1", Action: "user.create", Actor: "admin",
		TenantID: "t2", Region: "r2", Payload: []byte(`{"action":"user.create"}`),
	}
	if err := s.RecordAudit(ctx, tx, e); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("RecordAudit: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if n := countRows(t, s, "audit_log", "id", e.EventID); n != 1 {
		t.Errorf("audit_log rows=%d, want 1", n)
	}
	if n := countRows(t, s, "outbox", "event_id", e.EventID); n != 0 {
		t.Errorf("outbox rows=%d, want 0 (audit-only path)", n)
	}
}

func TestAuditAppendOnly(t *testing.T) {
	s := newITestStore(t)
	e := recordProbe(t, s, "t3", "r3", "corr-3", "op-3")
	for _, stmt := range []string{
		"UPDATE audit.audit_log SET action='tampered' WHERE id=$1",
		"DELETE FROM audit.audit_log WHERE id=$1",
	} {
		_, err := s.pool.Exec(context.Background(), stmt, e.EventID)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("expected append-only rejection, got err: %v", err)
		}
	}
}

func TestRelayPumpsOutboxToInbox(t *testing.T) {
	s := newITestStore(t)
	e := recordProbe(t, s, "t4", "r4", "corr-4", "op-4")
	relay := NewRelay(s, NewInboxPublisher(s), 50*time.Millisecond, 100,
		slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := relay.Pump(ctx); err != nil {
			t.Fatalf("Pump: %v", err)
		}
		if countRows(t, s, "inbox", "event_id", e.EventID) == 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n := countRows(t, s, "inbox", "event_id", e.EventID); n != 1 {
		t.Fatalf("inbox rows=%d, want 1", n)
	}
	if n := countRows(t, s, "outbox", "event_id", e.EventID); n != 1 {
		t.Fatalf("outbox retained=%d (row should be marked published)", n)
	}
	var published bool
	err := s.pool.QueryRow(context.Background(),
		"SELECT published_at IS NOT NULL FROM audit.outbox WHERE event_id=$1", e.EventID).Scan(&published)
	if err != nil {
		t.Fatalf("published_at check: %v", err)
	}
	if !published {
		t.Fatal("outbox row not marked published")
	}
	c := NewOutboxLagChecker(s)
	if res := c.Check(ctx); res.Status != gatewaycontract.StatusPass {
		t.Errorf("outbox.lag after drain = %s (%s), want pass", res.Status, res.Detail)
	}
}

func TestRelayDedupesOnRedelivery(t *testing.T) {
	s := newITestStore(t)
	e := recordProbe(t, s, "t5", "r5", "corr-5", "op-5")
	pub := NewInboxPublisher(s)
	ev := evbus.Event{ID: e.EventID, Type: e.Subject, Source: e.Source,
		TenantID: e.TenantID, Region: e.Region, CorrID: e.CorrID, OpID: e.OpID, Payload: []byte("{}")}
	if err := pub.Publish(context.Background(), ev); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	if err := pub.Publish(context.Background(), ev); err != nil {
		t.Fatalf("second publish (should dedupe): %v", err)
	}
	if n := countRows(t, s, "inbox", "event_id", e.EventID); n != 1 {
		t.Errorf("inbox rows after redelivery=%d, want 1", n)
	}
}

// TestConcurrentRelaysNoDoubleDelivery races writers claiming batches: no
// outbox row is lost or double-published (FOR UPDATE SKIP LOCKED).
func TestConcurrentRelaysNoDoubleDelivery(t *testing.T) {
	s := newITestStore(t)
	for _, q := range []string{
		"DELETE FROM audit.inbox WHERE corr_id LIKE 'conc-%'",
		"DELETE FROM audit.outbox WHERE corr_id LIKE 'conc-%'",
	} {
		if _, err := s.pool.Exec(context.Background(), q); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	}
	for i := 0; i < 20; i++ {
		recordProbe(t, s, "t6", "r6", fmt.Sprintf("conc-%d", i), fmt.Sprintf("conc-op-%d", i))
	}
	relay := NewRelay(s, NewInboxPublisher(s), 50*time.Millisecond, 5,
		slog.New(slog.NewTextHandler(os.Stderr, nil)))
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			for {
				if err := relay.Pump(ctx); err != nil {
					return
				}
				if ctx.Err() != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	var inbox, outbox int
	err := s.pool.QueryRow(context.Background(), `
		SELECT
		  (SELECT count(*) FROM audit.inbox WHERE corr_id LIKE 'conc-%'),
		  (SELECT count(*) FROM audit.outbox WHERE corr_id LIKE 'conc-%' AND published_at IS NULL)`).Scan(&inbox, &outbox)
	if err != nil {
		t.Fatalf("final counts: %v", err)
	}
	if inbox != 20 {
		t.Errorf("inbox rows=%d, want 20", inbox)
	}
	if outbox != 0 {
		t.Errorf("pending outbox rows=%d, want 0", outbox)
	}
}
