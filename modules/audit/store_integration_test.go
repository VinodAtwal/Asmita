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

// mintID returns a fresh EventID per call: audit_log is append-only, so a
// fixed fixture id would collide on the second run against the same database
// (036e build lesson — same reason the migration fixtures mint per run).
func mintID(t *testing.T) string {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("mint id: %v", err)
	}
	return id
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

// TestRecordDecisionMintsAndPreserves is 036e U13 (§4): the decision path
// mints a uuidv7 EventID when empty and honors a caller-set one; Record /
// RecordAudit keep rejecting empty as before.
func TestRecordDecisionMintsAndPreserves(t *testing.T) {
	s := newITestStore(t)
	ctx := context.Background()

	// Minted when empty.
	if err := s.RecordDecision(ctx, contract.Entry{
		Entity: "user.read", Action: "authz.decision.allow", Actor: "u1",
		TenantID: "t7", Region: "r7", Payload: []byte(`{"reason":"granted"}`),
	}); err != nil {
		t.Fatalf("RecordDecision (mint): %v", err)
	}
	var minted string
	if err := s.pool.QueryRow(ctx, `
		SELECT id FROM audit.audit_log
		WHERE tenant_id='t7' AND action='authz.decision.allow'
		ORDER BY occurred_at DESC LIMIT 1`).Scan(&minted); err != nil {
		t.Fatalf("select minted: %v", err)
	}
	// uuidv7 shape: 36 chars, version nibble at index 14 = '7'.
	if len(minted) != 36 || minted[14] != '7' {
		t.Errorf("minted EventID = %q, want uuidv7", minted)
	}

	// Caller-set EventID preserved.
	callerID := mintID(t)
	if err := s.RecordDecision(ctx, contract.Entry{
		EventID: callerID, Entity: "user.write", Action: "authz.decision.deny", Actor: "u1",
		TenantID: "t7", Region: "r7", Payload: []byte(`{"reason":"no_matching_grant"}`),
	}); err != nil {
		t.Fatalf("RecordDecision (caller id): %v", err)
	}
	if n := countRows(t, s, "audit_log", "id", callerID); n != 1 {
		t.Errorf("caller-id rows=%d, want 1", n)
	}

	// Record / RecordAudit still reject an empty EventID.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.Record(ctx, tx, contract.Entry{TenantID: "t7", Region: "r7"}); err == nil {
		t.Error("Record with empty EventID: want error, got nil")
	}
	if err := s.RecordAudit(ctx, tx, contract.Entry{TenantID: "t7", Region: "r7"}); err == nil {
		t.Error("RecordAudit with empty EventID: want error, got nil")
	}
}

// TestOutcomeSetAndDerived is 036e U14 (§4): an explicit Entry.Outcome is
// honored verbatim; an empty one derives via the same S1 rule on both the
// RecordAudit and RecordDecision paths.
func TestOutcomeSetAndDerived(t *testing.T) {
	s := newITestStore(t)
	ctx := context.Background()
	write := func(e contract.Entry) string {
		t.Helper()
		if err := s.RecordDecision(ctx, e); err != nil {
			t.Fatalf("RecordDecision: %v", err)
		}
		var out string
		if err := s.pool.QueryRow(ctx,
			`SELECT outcome FROM audit.audit_log WHERE id=$1`, e.EventID).Scan(&out); err != nil {
			t.Fatalf("select outcome: %v", err)
		}
		return out
	}

	// Set → honored.
	explicit := mintID(t)
	if got := write(contract.Entry{
		EventID: explicit, Entity: "user.read", Action: "authz.decision.allow", Actor: "u1",
		TenantID: "t7", Region: "r7", Outcome: "denied", Payload: []byte(`{}`),
	}); got != "denied" {
		t.Errorf("explicit outcome = %q, want denied", got)
	}

	// Empty → derived, same value as the helper says for that action/payload.
	derived := mintID(t)
	if got := write(contract.Entry{
		EventID: derived, Entity: "user.read", Action: "authz.decision.deny", Actor: "u1",
		TenantID: "t7", Region: "r7", Payload: []byte(`{"reason":"no_matching_grant"}`),
	}); got != deriveOutcome("authz.decision.deny", []byte(`{"reason":"no_matching_grant"}`)) || got != "denied" {
		t.Errorf("derived outcome = %q, want denied", got)
	}

	// The RecordAudit path shares insertAuditRow: both explicit and derived
	// land the same values there too (036e U14 — both paths, one helper).
	for _, tc := range []struct {
		name, in, want string
	}{
		{"explicit-via-audit", "success", "success"},
		{"derived-via-audit", "", deriveOutcome("authz.decision.allow", []byte(`{"reason":"granted"}`))},
	} {
		atx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatalf("%s: begin: %v", tc.name, err)
		}
		e := contract.Entry{
			EventID: mintID(t),
			Entity:  "user.read", Action: "authz.decision.allow", Actor: "u1",
			TenantID: "t7", Region: "r7", Payload: []byte(`{"reason":"granted"}`),
		}
		if tc.in != "" {
			e.Outcome = tc.in
		}
		if err := s.RecordAudit(ctx, atx, e); err != nil {
			_ = atx.Rollback(ctx)
			t.Fatalf("%s: RecordAudit: %v", tc.name, err)
		}
		if err := atx.Commit(ctx); err != nil {
			t.Fatalf("%s: commit: %v", tc.name, err)
		}
		var got string
		if err := s.pool.QueryRow(ctx,
			`SELECT outcome FROM audit.audit_log WHERE id=$1`, e.EventID).Scan(&got); err != nil {
			t.Fatalf("%s: select outcome: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s outcome = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestDecisionRowReplaySafe is 036e I5 (§4): a decision row is append-only —
// UPDATE and DELETE are both rejected by audit_log_immutable.
func TestDecisionRowReplaySafe(t *testing.T) {
	s := newITestStore(t)
	ctx := context.Background()
	id := mintID(t)
	if err := s.RecordDecision(ctx, contract.Entry{
		EventID: id, Entity: "user.read", Action: "authz.decision.allow", Actor: "u1",
		TenantID: "t7", Region: "r7", Payload: []byte(`{"reason":"granted"}`),
	}); err != nil {
		t.Fatalf("RecordDecision: %v", err)
	}
	for _, stmt := range []string{
		"UPDATE audit.audit_log SET action='tampered' WHERE id=$1",
		"UPDATE audit.audit_log SET outcome='failure' WHERE id=$1",
		"DELETE FROM audit.audit_log WHERE id=$1",
	} {
		if _, err := s.pool.Exec(ctx, stmt, id); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: expected append-only rejection, got err: %v", stmt, err)
		}
	}
}
