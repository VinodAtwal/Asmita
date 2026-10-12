//go:build integration

package outbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Integration tests for the directory outbox store/relay (design 013 §4.2).
// Run against compose Postgres after `make test-integration` migrated up
// (through 000006). Dedupe-through-the-real-inbox (013 §4.2 #11/#17) lives in
// cmd/asmita (the composition root): this module may not import modules/audit.

func outboxTestDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

type testEnv struct {
	sys    *pgxpool.Pool
	tenant *pgxpool.Pool
	store  *Store
	tid    string
}

func newTestEnv(t *testing.T) testEnv {
	t.Helper()
	dsn := outboxTestDSN(t)
	ctx := context.Background()
	sys, err := tenancy.NewSystemPool(ctx, dsn)
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenant, err := tenancy.NewTenantPool(ctx, dsn)
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenant.Close)
	tid, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	t.Cleanup(func() {
		_, _ = sys.Exec(context.Background(), `DELETE FROM directory.outbox WHERE tenant_id = $1`, tid)
	})
	return testEnv{sys: sys, tenant: tenant, store: NewStore(sys), tid: tid}
}

func (e testEnv) event(t *testing.T) evbus.Event {
	t.Helper()
	id, err := ids.New()
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	return evbus.Event{
		ID: id, Type: SubjectUserCreated, Source: Source,
		CorrID: "corr-1", OpID: "op-1", TenantID: e.tid, Region: "r1",
		Payload: []byte(`{"action":"user.create","resource_type":"user","resource_id":"u1"}`),
	}
}

// append commits one event on its own tenant_app tx.
func (e testEnv) append(t *testing.T, ev evbus.Event) {
	t.Helper()
	ctx := context.Background()
	tx, err := tenancy.Begin(ctx, e.tenant, tenancy.Tenant{ID: e.tid, Region: ev.Region})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := e.store.Append(ctx, tx, ev); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

func (e testEnv) clearOutbox(t *testing.T) {
	t.Helper()
	if _, err := e.sys.Exec(context.Background(), `DELETE FROM directory.outbox`); err != nil {
		t.Fatalf("clear outbox: %v", err)
	}
}

func findEvent(events []evbus.Event, id string) *evbus.Event {
	for i := range events {
		if events[i].ID == id {
			return &events[i]
		}
	}
	return nil
}

func TestAppendAndClaim(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t)
	e.append(t, ev)

	events, err := e.store.claimNext(ctx, 100)
	if err != nil {
		t.Fatalf("claimNext: %v", err)
	}
	got := findEvent(events, ev.ID)
	if got == nil {
		t.Fatalf("appended event %s not claimed", ev.ID)
	}
	if got.Type != SubjectUserCreated || got.Source != Source ||
		got.CorrID != "corr-1" || got.OpID != "op-1" ||
		got.TenantID != e.tid || got.Region != "r1" {
		t.Errorf("claimed event fields wrong: %+v", got)
	}
	if string(got.Payload) == "" || got.Time.IsZero() {
		t.Errorf("claimed event payload/time wrong: payload=%q time=%v", got.Payload, got.Time)
	}
}

func TestClaimSkipLocked(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	locked := e.event(t)
	other := e.event(t)
	e.append(t, locked)
	e.append(t, other)

	// Hold a row lock on `locked` in a separate tx: claimNext must SKIP it.
	hold, err := e.sys.Begin(ctx)
	if err != nil {
		t.Fatalf("hold tx: %v", err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	var rowID string
	if err := hold.QueryRow(ctx,
		`SELECT event_id FROM directory.outbox WHERE event_id = $1 FOR UPDATE`, locked.ID).Scan(&rowID); err != nil {
		t.Fatalf("lock row: %v", err)
	}

	events, err := e.store.claimNext(ctx, 100)
	if err != nil {
		t.Fatalf("claimNext: %v", err)
	}
	if findEvent(events, locked.ID) != nil {
		t.Error("claimNext returned a row locked by another tx (SKIP LOCKED failed)")
	}
	if findEvent(events, other.ID) == nil {
		t.Error("claimNext skipped an unlocked row")
	}
}

func TestClaimOrdersByRecordedAtEventID(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	e.clearOutbox(t)

	base := time.Now().UTC().Add(-time.Hour)
	idA, _ := ids.New()
	idB, _ := ids.New()
	idC, _ := ids.New()
	// Insert scrambled; claim must come back ordered by (recorded_at, event_id).
	for _, r := range []struct {
		id string
		at time.Time
	}{
		{idC, base.Add(3 * time.Second)},
		{idA, base.Add(1 * time.Second)},
		{idB, base.Add(2 * time.Second)},
	} {
		if _, err := e.sys.Exec(ctx, `
			INSERT INTO directory.outbox
				(event_id, tenant_id, region, subject, source, corr_id, op_id, payload, recorded_at)
			VALUES ($1,$2,'r1',$3,'directory','c','o','{}',$4)`,
			r.id, e.tid, SubjectUserCreated, r.at); err != nil {
			t.Fatalf("insert raw: %v", err)
		}
	}

	events, err := e.store.claimNext(ctx, 100)
	if err != nil {
		t.Fatalf("claimNext: %v", err)
	}
	var mine []string
	for _, ev := range events {
		if ev.TenantID == e.tid {
			mine = append(mine, ev.ID)
		}
	}
	want := []string{idA, idB, idC}
	if len(mine) != 3 || mine[0] != want[0] || mine[1] != want[1] || mine[2] != want[2] {
		t.Errorf("claim order=%v, want %v", mine, want)
	}
}

func TestMarkPublishedRemovesFromClaim(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t)
	e.append(t, ev)
	if _, err := e.store.claimNext(ctx, 100); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if err := e.store.markPublished(ctx, ev.ID); err != nil {
		t.Fatalf("markPublished: %v", err)
	}
	events, err := e.store.claimNext(ctx, 100)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if findEvent(events, ev.ID) != nil {
		t.Error("published event was claimed again")
	}
}

func TestMaxAttemptsDeadLetter(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	e.clearOutbox(t)
	ev := e.event(t)
	if _, err := e.sys.Exec(ctx, `
		INSERT INTO directory.outbox
			(event_id, tenant_id, region, subject, source, corr_id, op_id, payload, attempts)
		VALUES ($1,$2,'r1',$3,'directory','c','o','{}',$4)`,
		ev.ID, e.tid, ev.Type, maxAttempts); err != nil {
		t.Fatalf("insert dead-lettered: %v", err)
	}

	events, err := e.store.claimNext(ctx, 100)
	if err != nil {
		t.Fatalf("claimNext: %v", err)
	}
	if findEvent(events, ev.ID) != nil {
		t.Error("row at maxAttempts was claimed (must be dead-lettered out)")
	}
	dead, err := e.store.DeadLetterCount(ctx)
	if err != nil {
		t.Fatalf("DeadLetterCount: %v", err)
	}
	if dead != 1 {
		t.Errorf("DeadLetterCount=%d, want 1", dead)
	}
	pending, err := e.store.PendingCount(ctx)
	if err != nil {
		t.Fatalf("PendingCount: %v", err)
	}
	if pending != 1 {
		t.Errorf("PendingCount=%d, want 1 (dead-lettered rows are still published_at IS NULL)", pending)
	}
}

func TestAppendRequiresTenantGUC(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	tx, err := e.tenant.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', NULL, true)`); err != nil {
		t.Fatalf("clear GUC: %v", err)
	}
	if err := e.store.Append(ctx, tx, e.event(t)); err == nil {
		t.Error("Append with no tenant GUC succeeded; want RLS WITH CHECK rejection")
	}
}

func TestAppendCrossTenantRejected(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	other, _ := ids.New()
	ev := e.event(t)
	ev.TenantID = other

	tx, err := tenancy.Begin(ctx, e.tenant, tenancy.Tenant{ID: e.tid, Region: "r1"})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := e.store.Append(ctx, tx, ev); err == nil {
		t.Error("Append of a cross-tenant row succeeded; want RLS WITH CHECK rejection")
	}
}

func TestSystemPoolSeesAllTenants(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t)
	e.append(t, ev)

	// BYPASSRLS drain: the system pool claims a row written by a tenant_app tx.
	events, err := e.store.claimNext(ctx, 100)
	if err != nil {
		t.Fatalf("claimNext: %v", err)
	}
	if findEvent(events, ev.ID) == nil {
		t.Errorf("system pool did not see tenant %s's row (BYPASSRLS drain broken)", e.tid)
	}
}

func TestLagCheckerThresholds(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	checker := NewLagChecker(e.store)
	if checker.Name() != "directory.outbox.lag" || checker.Kind() != contract.KindSubsystem || checker.Critical() {
		t.Errorf("checker metadata wrong: name=%s kind=%s critical=%v",
			checker.Name(), checker.Kind(), checker.Critical())
	}

	e.clearOutbox(t)
	if res := checker.Check(ctx); res.Status != contract.StatusPass {
		t.Errorf("drained outbox status=%s, want pass", res.Status)
	}

	if _, err := e.sys.Exec(ctx, `
		INSERT INTO directory.outbox
			(event_id, tenant_id, region, subject, source, corr_id, op_id, payload)
		SELECT gen_random_uuid(), $1, 'r1', $2, 'directory', 'c', 'o', '{}'
		FROM generate_series(1, 1001)`, e.tid, SubjectUserCreated); err != nil {
		t.Fatalf("seed 1001 pending: %v", err)
	}
	if res := checker.Check(ctx); res.Status != contract.StatusDegraded {
		t.Errorf("1001 pending status=%s, want degraded", res.Status)
	}

	if _, err := e.sys.Exec(ctx, `
		UPDATE directory.outbox SET attempts = $1
		WHERE tenant_id = $2 AND ctid = (SELECT ctid FROM directory.outbox WHERE tenant_id = $2 LIMIT 1)`,
		maxAttempts, e.tid); err != nil {
		t.Fatalf("dead-letter one: %v", err)
	}
	if res := checker.Check(ctx); res.Status != contract.StatusFail {
		t.Errorf("dead-lettered row status=%s, want fail", res.Status)
	}
}

type recordingPublisher struct {
	mu     sync.Mutex
	events []evbus.Event
	fail   bool
}

func (p *recordingPublisher) Publish(_ context.Context, ev evbus.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail {
		return errors.New("publish failed")
	}
	p.events = append(p.events, ev)
	return nil
}

func (p *recordingPublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.events)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestPumpPublishesAndMarks(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t)
	e.append(t, ev)

	pub := &recordingPublisher{}
	relay := NewRelay(e.store, pub, time.Second, 100, testLogger())
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	if pub.count() != 1 {
		t.Fatalf("publisher saw %d events, want 1", pub.count())
	}
	if pub.events[0].ID != ev.ID {
		t.Errorf("published %s, want %s", pub.events[0].ID, ev.ID)
	}
	// Second pump: nothing left to publish.
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("second Pump: %v", err)
	}
	if pub.count() != 1 {
		t.Errorf("second pump republished: count=%d, want 1", pub.count())
	}
}

func TestPumpPublishFailureKeepsPending(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t)
	e.append(t, ev)

	pub := &recordingPublisher{fail: true}
	relay := NewRelay(e.store, pub, time.Second, 100, testLogger())
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	if pub.count() != 0 {
		t.Fatalf("failing publisher recorded %d events, want 0", pub.count())
	}
	var attempts int
	var published *time.Time
	if err := e.sys.QueryRow(ctx,
		`SELECT attempts, published_at FROM directory.outbox WHERE event_id = $1`, ev.ID).
		Scan(&attempts, &published); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if published != nil {
		t.Error("failed row was marked published")
	}
	if attempts < 1 {
		t.Errorf("attempts=%d, want >= 1 after a failed pump", attempts)
	}

	pub.fail = false
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("second Pump: %v", err)
	}
	if pub.count() != 1 {
		t.Errorf("recovered pump published %d, want 1", pub.count())
	}
}
