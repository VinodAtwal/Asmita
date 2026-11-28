//go:build integration

package outbox

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
)

// 034a §4 claim proofs against real Postgres: I4 (SKIP LOCKED under
// concurrency), U4's dead-row exclusion and U8's $4 claim predicate — the SQL
// halves of the no-DB unit tests in outbox_test.go.

// inboxCountingPublisher wraps the REAL audit.inbox publisher and counts every
// Publish call per event id. The wrapper sees at-least-once (a double-publish
// out of the claim→mark window is structural — Q-A10=a); the inbox's
// UNIQUE(event_id) collapses it for the consumer.
type inboxCountingPublisher struct {
	inner *auditstore.InboxPublisher
	mu    sync.Mutex
	calls map[string]int
}

func (p *inboxCountingPublisher) Publish(ctx context.Context, e evbus.Event) error {
	p.mu.Lock()
	if p.calls == nil {
		p.calls = map[string]int{}
	}
	p.calls[e.ID]++
	p.mu.Unlock()
	return p.inner.Publish(ctx, e)
}

func (p *inboxCountingPublisher) snapshot() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]int, len(p.calls))
	for k, v := range p.calls {
		out[k] = v
	}
	return out
}

// I4 (034a §4, Q-A10=a): two concurrent Pumps over 50 rows. Every row ends up
// published (DB), every event reaches the publisher, and the CONSUMER sees
// each event exactly once — the real inbox publisher's UNIQUE(event_id)
// collapses any double-publish the claim→mark window produces (at-least-once
// delivery + consumer dedupe, STRUCTURE rule 3; the §3.4 claim SQL stays as
// pinned — no lease).
func TestI4ConcurrentPumpsInboxExactlyOnce(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	// The queue is global (system drain, no tenant filter): start from empty so
	// the exactly-50 assertions count only this test's rows — same full clear
	// U7 and directory's outbox test use (packages run sequentially, -p 1).
	if _, err := e.sys.Exec(ctx, `DELETE FROM authn.outbox`); err != nil {
		t.Fatalf("clear outbox: %v", err)
	}
	if _, err := e.sys.Exec(ctx, `
		INSERT INTO authn.outbox (event_id, tenant_id, region, subject, source, corr_id, op_id, payload)
		SELECT gen_random_uuid(), $1, 'local', $2, 'authn', 'c', 'o', '{}'
		FROM generate_series(1, 50)`, e.tid, SubjectSessionCreated); err != nil {
		t.Fatalf("seed 50 rows: %v", err)
	}

	pub := &inboxCountingPublisher{inner: auditstore.NewInboxPublisher(auditstore.NewStore(e.owner))}
	relayA := NewRelay(e.store, pub, nil, time.Second, 100, testLogger())
	relayB := NewRelay(e.store, pub, nil, time.Second, 100, testLogger())

	var wg sync.WaitGroup
	for _, r := range []*Relay{relayA, relayB} {
		wg.Add(1)
		go func(r *Relay) {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				if err := r.Pump(ctx); err != nil {
					t.Errorf("Pump: %v", err)
					return
				}
			}
		}(r)
	}
	wg.Wait()

	// 1) Every row was published (markPublished only follows a successful Publish).
	if n := e.count(t,
		`SELECT count(*) FROM authn.outbox WHERE tenant_id = $1 AND published_at IS NOT NULL`,
		e.tid); n != 50 {
		t.Errorf("published rows = %d, want 50 (none missed)", n)
	}
	// 2) Every event id reached the publisher at least once (≥50 calls total).
	calls := pub.snapshot()
	if len(calls) != 50 {
		t.Errorf("distinct events published = %d, want 50", len(calls))
	}
	total := 0
	for _, n := range calls {
		total += n
	}
	if total < 50 {
		t.Errorf("publish calls = %d, want >= 50 (at-least-once)", total)
	}
	// 3) The consumer sees each event exactly once: inbox rows == 50 despite
	//    any duplicated Publish calls above.
	if n := e.count(t, `SELECT count(*) FROM audit.inbox WHERE tenant_id = $1`, e.tid); n != 50 {
		t.Errorf("audit.inbox rows = %d, want exactly 50 (event_id UNIQUE dedupe)", n)
	}
	// 4) No published row is missing from the inbox (set equality).
	if n := e.count(t, `
		SELECT count(*) FROM authn.outbox o
		WHERE o.tenant_id = $1 AND o.published_at IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM audit.inbox i WHERE i.event_id = o.event_id)`,
		e.tid); n != 0 {
		t.Errorf("%d published rows have no inbox twin", n)
	}
}

// U4's SQL half (034a §4): a row at maxAttempts is dead-lettered out of the
// claim (attempts untouched by later pumps) and counted as dead.
func TestU4DeadRowsExcludedFromClaim(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ev := e.event(t, SubjectSessionCreated)
	if _, err := e.sys.Exec(ctx, `
		INSERT INTO authn.outbox (event_id, tenant_id, region, subject, source, corr_id, op_id, payload, attempts)
		VALUES ($1, $2, 'local', $3, 'authn', 'c', 'o', '{}', $4)`,
		ev.ID, e.tid, ev.Type, maxAttempts); err != nil {
		t.Fatalf("insert dead row: %v", err)
	}
	rows, err := e.store.claim(ctx, 10, true, true)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	for _, r := range rows {
		if r.ID == ev.ID {
			t.Error("row at maxAttempts was claimed (must be dead-lettered out)")
		}
	}
	var attempts int
	if err := e.sys.QueryRow(ctx,
		`SELECT attempts FROM authn.outbox WHERE event_id = $1`, ev.ID).Scan(&attempts); err != nil {
		t.Fatalf("read attempts: %v", err)
	}
	if attempts != maxAttempts {
		t.Errorf("attempts = %d, want %d (dead rows are never re-claimed)", attempts, maxAttempts)
	}
	if dead, err := e.store.DeadLetterCount(ctx); err != nil || dead != 1 {
		t.Errorf("DeadLetterCount = %d, %v; want 1, nil", dead, err)
	}
}

// U8's SQL half (034a §3.4/§4): with $4=factOK=false claim never selects a
// deliver row (attempts untouched), with $3=deliverOK=false never a fact row,
// and both guards false claims nothing — the flags reach the real predicate.
func TestU8ClaimGuardsAgainstPostgres(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	fact := e.event(t, SubjectSessionCreated)
	deliver := e.event(t, SubjectLogoutDeliver)
	e.append(t, fact)
	e.append(t, deliver)

	attemptsOf := func(id string) int {
		t.Helper()
		var n int
		if err := e.sys.QueryRow(ctx,
			`SELECT attempts FROM authn.outbox WHERE event_id = $1`, id).Scan(&n); err != nil {
			t.Fatalf("read attempts for %s: %v", id, err)
		}
		return n
	}

	// deliverOK=false: facts only; the work row is invisible and untouched.
	rows, err := e.store.claim(ctx, 10, false, true)
	if err != nil {
		t.Fatalf("claim(facts only): %v", err)
	}
	gotFact, gotDeliver := false, false
	for _, r := range rows {
		switch r.ID {
		case fact.ID:
			gotFact = true
		case deliver.ID:
			gotDeliver = true
		}
	}
	if !gotFact || gotDeliver {
		t.Errorf("claim(false,true) = fact:%v deliver:%v, want fact only", gotFact, gotDeliver)
	}
	if n := attemptsOf(deliver.ID); n != 0 {
		t.Errorf("deliver row attempts = %d with a nil deliverer, want 0 (never claimed)", n)
	}

	// factOK=false: deliver rows only.
	rows, err = e.store.claim(ctx, 10, true, false)
	if err != nil {
		t.Fatalf("claim(deliver only): %v", err)
	}
	gotFact, gotDeliver = false, false
	for _, r := range rows {
		switch r.ID {
		case fact.ID:
			gotFact = true
		case deliver.ID:
			gotDeliver = true
		}
	}
	if !gotDeliver || gotFact {
		t.Errorf("claim(true,false) = fact:%v deliver:%v, want deliver only", gotFact, gotDeliver)
	}
	if n := attemptsOf(deliver.ID); n != 1 {
		t.Errorf("deliver row attempts = %d after claim, want 1 (bumped in-tx)", n)
	}

	// Both guards false: nothing may be claimed (Pump short-circuits first,
	// and claim itself refuses).
	rows, err = e.store.claim(ctx, 10, false, false)
	if err != nil {
		t.Fatalf("claim(nothing): %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("claim(false,false) returned %d rows, want 0", len(rows))
	}
}
