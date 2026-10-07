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

	"github.com/VinodAtwal/Pramanik/libs/evbus"
	"github.com/VinodAtwal/Pramanik/modules/gateway/contract"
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

func TestProbeOneTxWritesAllRows(t *testing.T) {
	s := newITestStore(t)
	e, err := s.Probe(context.Background(), DemoConfig{TenantID: "t1", Region: "r1"}, ProbeInput{
		Route: "/v1/demo/probe", Actor: "probe", Action: "hit", Entity: "demo",
		CorrID: "corr-1", OpID: "op-1",
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	for _, c := range []struct{ table, col string }{
		{"demo_probes", "id"},
		{"outbox", "event_id"},
		{"audit_log", "id"},
	} {
		if n := countRows(t, s, c.table, c.col, e.EventID); n != 1 {
			t.Errorf("%s.%s=%s count=%d, want 1", c.table, c.col, e.EventID, n)
		}
	}
	// Relay not running here: row must still be pending (proves outbox stood in
	// as the durable record before delivery).
	if n := countRows(t, s, "outbox", "event_id", e.EventID); n != 1 {
		t.Errorf("outbox pending count=%d", n)
	}
}

func TestProbeAuditAppendOnly(t *testing.T) {
	s := newITestStore(t)
	e, err := s.Probe(context.Background(), DemoConfig{TenantID: "t2", Region: "r2"}, ProbeInput{
		Route: "/v1/demo/probe", Actor: "probe", Action: "hit", Entity: "demo",
		CorrID: "corr-2", OpID: "op-2",
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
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
	e, err := s.Probe(context.Background(), DemoConfig{TenantID: "t3", Region: "r3"}, ProbeInput{
		Route: "/v1/demo/probe", Actor: "probe", Action: "hit", Entity: "demo",
		CorrID: "corr-3", OpID: "op-3",
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	relay := NewRelay(s, NewInboxPublisher(s), 50*time.Millisecond, 100,
		slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// pump until the row is drained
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
	// published_at is set
	var published bool
	err = s.pool.QueryRow(context.Background(),
		"SELECT published_at IS NOT NULL FROM audit.outbox WHERE event_id=$1", e.EventID).Scan(&published)
	if err != nil {
		t.Fatalf("published_at check: %v", err)
	}
	if !published {
		t.Fatal("outbox row not marked published")
	}
	// Outbox-lag checker agrees (relay kept up).
	c := NewOutboxLagChecker(s)
	if res := c.Check(ctx); res.Status != contract.StatusPass {
		t.Errorf("outbox.lag after drain = %s (%s), want pass", res.Status, res.Detail)
	}
}

func TestRelayDedupesOnRedelivery(t *testing.T) {
	s := newITestStore(t)
	e, err := s.Probe(context.Background(), DemoConfig{TenantID: "t4", Region: "r4"}, ProbeInput{
		Route: "/v1/demo/probe", Actor: "probe", Action: "hit", Entity: "demo",
		CorrID: "corr-4", OpID: "op-4",
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	// simulate redelivery: the inbox publisher must dedupe on event_id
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

// TestConcurrentProbes race two writers claiming the same batch: no outbox row
// is lost or double-published (FOR UPDATE SKIP LOCKED).
func TestConcurrentRelaysNoDoubleDelivery(t *testing.T) {
	s := newITestStore(t)
	// self-contained: drop leftover rows from earlier runs of this test.
	// audit_log is append-only (it cannot be deleted; it is filtered by
	// corr_id prefix below instead).
	for _, q := range []string{
		"DELETE FROM audit.inbox WHERE corr_id LIKE 'conc-%'",
		"DELETE FROM audit.outbox WHERE corr_id LIKE 'conc-%'",
		"DELETE FROM audit.demo_probes WHERE corr_id LIKE 'conc-%'",
	} {
		if _, err := s.pool.Exec(context.Background(), q); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	}
	// seed 20 probes with a test-unique corr-id prefix
	for i := 0; i < 20; i++ {
		if _, err := s.Probe(context.Background(), DemoConfig{TenantID: "t5", Region: "r5"}, ProbeInput{
			Route: "/v1/demo/probe", Actor: "probe", Action: "hit", Entity: "demo",
			CorrID: fmt.Sprintf("conc-%d", i), OpID: fmt.Sprintf("conc-op-%d", i),
		}); err != nil {
			t.Fatalf("seed probe %d: %v", i, err)
		}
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
