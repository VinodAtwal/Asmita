//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
)

// End-to-end events proof (013 §4.4): the real composition — tenant_app request
// pool + the real audit recorder + the directory outbox relay through the
// default inbox publisher — driven over HTTP. Lives in cmd/asmita because only
// the composition root may import both modules (013 §4.2 note).

func testLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// outboxRow returns the directory.outbox row sharing the audit row id for a
// resource (recordMutation writes both with one event_id — 013 §3.5).
func (e adminEnv) outboxRow(t *testing.T, resourceID string) (eventID, subject, tenantID, region, payload string) {
	t.Helper()
	err := e.owner.QueryRow(context.Background(), `
		SELECT o.event_id, o.subject, o.tenant_id, o.region, o.payload::text
		FROM directory.outbox o
		JOIN audit.audit_log a ON a.id = o.event_id
		WHERE a.subject = $1`, resourceID).
		Scan(&eventID, &subject, &tenantID, &region, &payload)
	if err != nil {
		t.Fatalf("read outbox row for %s: %v", resourceID, err)
	}
	return eventID, subject, tenantID, region, payload
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

// 14: POST /admin/v1/users writes exactly one event row + one audit row sharing
// event_id, carrying the configured tenant/region.
func TestUserCreateEmitsEventInTx(t *testing.T) {
	e := newAdminEnv(t)
	id := e.createUser(t, "evt-"+uuid.NewString()[:8]+"@example.com")

	eventID, subject, tenantID, region, _ := e.outboxRow(t, id)
	if subject != "iam.v1.user.created" {
		t.Errorf("subject=%q, want iam.v1.user.created", subject)
	}
	if tenantID != e.tid {
		t.Errorf("outbox tenant=%q, want %q", tenantID, e.tid)
	}
	if region != "r1" {
		t.Errorf("outbox region=%q, want r1", region)
	}
	if n := e.count(t, "directory.outbox", "event_id", eventID); n != 1 {
		t.Errorf("outbox rows=%d for event_id, want 1", n)
	}
	if n := e.count(t, "audit.audit_log", "id", eventID); n != 1 {
		t.Errorf("audit rows=%d sharing event_id, want 1", n)
	}
}

// 15: a mutation that fails a store invariant rolls back both the business and
// the event/audit rows (one tx).
func TestEventRowCountOnFailure(t *testing.T) {
	e := newAdminEnv(t)
	ok := e.do(http.MethodPost, "/admin/v1/groups", uuid.NewString(), `{"name":"dup"}`)
	if ok.Code != http.StatusCreated {
		t.Fatalf("group create status=%d body=%s", ok.Code, ok.Body.String())
	}
	before := e.count(t, "directory.outbox", "tenant_id", e.tid)
	beforeAudit := e.count(t, "audit.audit_log", "tenant_id", e.tid)

	dup := e.do(http.MethodPost, "/admin/v1/groups", uuid.NewString(), `{"name":"dup"}`)
	if dup.Code != http.StatusConflict {
		t.Fatalf("duplicate group status=%d, want 409", dup.Code)
	}
	if after := e.count(t, "directory.outbox", "tenant_id", e.tid); after != before {
		t.Errorf("failed mutation wrote an outbox row: before=%d after=%d", before, after)
	}
	if after := e.count(t, "audit.audit_log", "tenant_id", e.tid); after != beforeAudit {
		t.Errorf("failed mutation wrote an audit row: before=%d after=%d", beforeAudit, after)
	}
}

// newRelay builds the directory relay on the real inbox publisher.
func (e adminEnv) newRelay(ctx context.Context) {
	store := audit.NewStore(e.owner)
	relay := directory.NewOutboxRelay(e.sys, audit.NewInboxPublisher(store), 50*time.Millisecond, 100, testLog())
	go relay.Run(ctx)
}

// 16: the directory relay drains the outbox through the default inbox
// publisher and marks the row published.
func TestRelayPublishesToInbox(t *testing.T) {
	e := newAdminEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	id := e.createUser(t, "relay-"+uuid.NewString()[:8]+"@example.com")
	eventID, _, _, _, _ := e.outboxRow(t, id)

	e.newRelay(ctx)
	waitUntil(t, 5*time.Second, func() bool {
		var n int
		_ = e.owner.QueryRow(ctx, `SELECT count(*) FROM audit.inbox WHERE event_id = $1`, eventID).Scan(&n)
		return n == 1
	}, "event delivered to audit.inbox")

	var published *time.Time
	if err := e.sys.QueryRow(ctx,
		`SELECT published_at FROM directory.outbox WHERE event_id = $1`, eventID).Scan(&published); err != nil {
		t.Fatalf("read published_at: %v", err)
	}
	if published == nil {
		t.Error("outbox row not marked published")
	}
}

// 17: redelivery of the same event_id yields exactly one inbox row (Done-when
// proof: the consumer dedupes on event_id). A manually un-published row is
// re-delivered by the relay.
func TestConsumerDedupeOnEventID(t *testing.T) {
	e := newAdminEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	id := e.createUser(t, "dedupe-"+uuid.NewString()[:8]+"@example.com")
	eventID, _, _, _, _ := e.outboxRow(t, id)

	e.newRelay(ctx)
	publishedAtSet := func() bool {
		var p *time.Time
		_ = e.sys.QueryRow(ctx, `SELECT published_at FROM directory.outbox WHERE event_id = $1`, eventID).Scan(&p)
		return p != nil
	}
	waitUntil(t, 5*time.Second, publishedAtSet, "first delivery")

	// Force redelivery of the same event_id.
	if _, err := e.sys.Exec(ctx,
		`UPDATE directory.outbox SET published_at = NULL, attempts = 0 WHERE event_id = $1`, eventID); err != nil {
		t.Fatalf("reset outbox row: %v", err)
	}
	waitUntil(t, 5*time.Second, publishedAtSet, "redelivery")

	if n := e.count(t, "audit.inbox", "event_id", eventID); n != 1 {
		t.Errorf("inbox rows=%d after redelivery, want exactly 1 (dedupe on event_id)", n)
	}
}

// 11: the inbox publisher dedupes the same event_id directly (two Publish calls).
func TestInboxDedupeOnEventID(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	pub := audit.NewInboxPublisher(audit.NewStore(e.owner))
	ev := evbus.Event{
		ID: uuid.NewString(), Type: "iam.v1.user.created", Source: "directory",
		TenantID: e.tid, Region: "r1", CorrID: "c", OpID: "o", Payload: []byte(`{}`),
	}
	t.Cleanup(func() {
		_, _ = e.owner.Exec(context.Background(), `DELETE FROM audit.inbox WHERE event_id = $1`, ev.ID)
	})
	if err := pub.Publish(ctx, ev); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	if err := pub.Publish(ctx, ev); err != nil {
		t.Fatalf("second publish: %v", err)
	}
	if n := e.count(t, "audit.inbox", "event_id", ev.ID); n != 1 {
		t.Errorf("inbox rows=%d, want 1", n)
	}
}

// 18: event payloads carry metadata only — no PII values.
func TestNoPIIInPayload(t *testing.T) {
	e := newAdminEnv(t)
	uname := "pii" + uuid.NewString()[:8]
	email := uname + "@example.com"
	body := fmt.Sprintf(`{"email":%q,"name":"Secret Name","username":%q,"password":"correct-horse-battery-staple"}`,
		email, uname)
	rec := e.do(http.MethodPost, "/admin/v1/users", uuid.NewString(), body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	id := firstID(t, rec.Body.String())
	_, _, _, _, payload := e.outboxRow(t, id)

	for _, leak := range []string{email, "Secret Name", uname, "correct-horse-battery-staple", "argon2"} {
		if strings.Contains(payload, leak) {
			t.Errorf("outbox payload leaked %q: %s", leak, payload)
		}
	}
	if !strings.Contains(payload, "user.create") || !strings.Contains(payload, "resource_type") {
		t.Errorf("outbox payload shape unexpected: %s", payload)
	}
}

// 18b: subject mapping per §7 Q2 — PATCH(name)=updated, PATCH(status)=status_changed,
// DELETE=deleted, and a no-op re-DELETE writes no new event.
func TestUserSubjectMapping(t *testing.T) {
	e := newAdminEnv(t)
	id := e.createUser(t, "subj-"+uuid.NewString()[:8]+"@example.com")

	patchName := e.do(http.MethodPatch, "/admin/v1/users/"+id, uuid.NewString(), `{"name":"Renamed"}`)
	if patchName.Code != http.StatusOK {
		t.Fatalf("patch name status=%d body=%s", patchName.Code, patchName.Body.String())
	}
	patchStatus := e.do(http.MethodPatch, "/admin/v1/users/"+id, uuid.NewString(), `{"status":"disabled"}`)
	if patchStatus.Code != http.StatusOK {
		t.Fatalf("patch status status=%d body=%s", patchStatus.Code, patchStatus.Body.String())
	}
	del := e.do(http.MethodDelete, "/admin/v1/users/"+id, uuid.NewString(), "")
	if del.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", del.Code, del.Body.String())
	}
	before := e.count(t, "directory.outbox", "tenant_id", e.tid)
	_ = e.do(http.MethodDelete, "/admin/v1/users/"+id, uuid.NewString(), "")
	if after := e.count(t, "directory.outbox", "tenant_id", e.tid); after != before {
		t.Errorf("re-DELETE wrote a new event: before=%d after=%d", before, after)
	}

	subjects := map[string]bool{}
	rows, err := e.owner.Query(context.Background(), `
		SELECT o.subject FROM directory.outbox o
		JOIN audit.audit_log a ON a.id = o.event_id
		WHERE a.subject = $1`, id)
	if err != nil {
		t.Fatalf("query subjects: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan subject: %v", err)
		}
		subjects[s] = true
	}
	for _, want := range []string{"iam.v1.user.created", "iam.v1.user.updated", "iam.v1.user.status_changed", "iam.v1.user.deleted"} {
		if !subjects[want] {
			t.Errorf("missing subject %s (got %v)", want, subjects)
		}
	}
}

// 18c: all nine subjects are emitted (Q1 = emit all) — group, membership and
// attribute_schema families each produce their event.
func TestReservedFamiliesEmitted(t *testing.T) {
	e := newAdminEnv(t)
	uid := e.createUser(t, "fam-"+uuid.NewString()[:8]+"@example.com")

	grec := e.do(http.MethodPost, "/admin/v1/groups", uuid.NewString(), `{"name":"family"}`)
	if grec.Code != http.StatusCreated {
		t.Fatalf("group create status=%d body=%s", grec.Code, grec.Body.String())
	}
	gid := firstID(t, grec.Body.String())

	add := e.do(http.MethodPost, "/admin/v1/groups/"+gid+"/members", uuid.NewString(), fmt.Sprintf(`{"user_id":%q}`, uid))
	if add.Code != http.StatusCreated {
		t.Fatalf("add member status=%d body=%s", add.Code, add.Body.String())
	}
	spec := `{"attributes":[{"name":"department","bag":"user_metadata","kind":"string","writable_by":"admin"}]}`
	srec := e.do(http.MethodPost, "/admin/v1/attribute-schema", uuid.NewString(), fmt.Sprintf(`{"spec":%s}`, spec))
	if srec.Code != http.StatusCreated {
		t.Fatalf("publish schema status=%d body=%s", srec.Code, srec.Body.String())
	}

	seen := map[string]bool{}
	rows, err := e.sys.Query(context.Background(),
		`SELECT DISTINCT subject FROM directory.outbox WHERE tenant_id = $1`, e.tid)
	if err != nil {
		t.Fatalf("query subjects: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan subject: %v", err)
		}
		seen[s] = true
	}
	for _, want := range []string{
		"iam.v1.group.created", "iam.v1.membership.added", "iam.v1.attribute_schema.published",
	} {
		if !seen[want] {
			t.Errorf("missing reserved-family subject %s (got %v)", want, seen)
		}
	}
	// sanity: valid JSON payload
	var m map[string]string
	_, _, _, _, payload := e.outboxRow(t, uid)
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		t.Errorf("payload not valid JSON: %v", err)
	}
}

// E1 (034a §4): a password login through the production Flows /login posture
// (loginStub:false) writes authn.v1.session.created and authn.v1.token.issued
// to authn.outbox, every outbox row shares its event_id with an audit row
// (SH-D2), and the relay drains them into audit.inbox. A second pump publishes
// nothing new — the claim marks the row before the ack.
func TestE1LoginFactsFlowThroughOutbox(t *testing.T) {
	e := newOIDCEnvOpts(t, oidcEnvOpts{wireConfig: true, loginStub: false})
	ctx := context.Background()

	// The queue is global (the claim has no tenant filter): start empty so the
	// counts below are exactly this tenant's rows — same full clear as I4/U7.
	if _, err := e.sys.Exec(ctx, `DELETE FROM authn.outbox`); err != nil {
		t.Fatalf("clear authn outbox: %v", err)
	}

	// Real A1 → A2 → A5 sign-in over /login, then the code exchange.
	disc := e.discover(t)
	verifier := randomVerifier(t)
	code := e.authorize(t, disc, webClientID, verifier)
	if rec := e.exchangeCode(t, disc, webClientID, verifier, code); rec.Code != http.StatusOK {
		t.Fatalf("token status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Both login facts landed in the outbox...
	if n := e.countAuthn(t, `SELECT count(*) FROM authn.outbox
		WHERE tenant_id = $1 AND subject = 'authn.v1.session.created'`, e.tenantID); n < 1 {
		t.Errorf("session.created outbox rows = %d, want >= 1", n)
	}
	if n := e.countAuthn(t, `SELECT count(*) FROM authn.outbox
		WHERE tenant_id = $1 AND subject = 'authn.v1.token.issued'`, e.tenantID); n < 1 {
		t.Errorf("token.issued outbox rows = %d, want >= 1", n)
	}

	// ...and every outbox row shares its event_id with an audit row — proven
	// here on the real composition, not only at the store unit. Read on the
	// owner pool: the login roles have no grant on audit.audit_log.
	var total, withAudit int
	if err := e.owner.QueryRow(ctx, `
		SELECT count(*), count(a.id)
		FROM authn.outbox o
		LEFT JOIN audit.audit_log a ON a.id = o.event_id
		WHERE o.tenant_id = $1`, e.tenantID).Scan(&total, &withAudit); err != nil {
		t.Fatalf("shared-id join: %v", err)
	}
	if total < 2 {
		t.Fatalf("outbox rows = %d, want at least the two login facts", total)
	}
	if withAudit != total {
		t.Errorf("audit twins = %d of %d outbox rows; every row must share event_id", withAudit, total)
	}

	// The relay drains them into audit.inbox (the default consumer).
	relay := authn.NewOutboxRelay(e.sys, audit.NewInboxPublisher(audit.NewStore(e.owner)),
		nil, 50*time.Millisecond, 100, testLog())
	inbox := func() int {
		var n int
		_ = e.owner.QueryRow(ctx, `SELECT count(*) FROM audit.inbox WHERE tenant_id = $1`, e.tenantID).Scan(&n)
		return n
	}
	deadline := time.Now().Add(10 * time.Second)
	for inbox() < total {
		if err := relay.Pump(ctx); err != nil {
			t.Fatalf("pump: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("inbox rows = %d of %d facts after pumps", inbox(), total)
		}
	}

	// Second pump: this tenant's rows are all marked published already.
	before := inbox()
	if err := relay.Pump(ctx); err != nil {
		t.Fatalf("second pump: %v", err)
	}
	if after := inbox(); after != before {
		t.Errorf("second pump added %d inbox rows, want 0 (publish is idempotent)", after-before)
	}
}

// e2RP is the fake back-channel RP for E2: it records every logout_token it
// receives and answers 500 while failing, 204 once recovered.
type e2RP struct {
	mu      sync.Mutex
	tokens  []string
	failing bool
}

func newE2RP(t *testing.T) (*httptest.Server, *e2RP) {
	t.Helper()
	st := &e2RP{failing: true}
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("RP parse form: %v", err)
		}
		st.mu.Lock()
		st.tokens = append(st.tokens, r.Form.Get("logout_token"))
		failing := st.failing
		st.mu.Unlock()
		if failing {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(rp.Close)
	return rp, st
}

func (st *e2RP) received() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.tokens...)
}

// verifyLogoutEnvelope checks the RP-side contract of a delivered logout_token:
// signature vs the published JWKS, typ=logout+jwt (Q-A11), aud=[client], sid.
func verifyLogoutEnvelope(t *testing.T, e *oidcEnv, disc discovery, token, sid string) {
	t.Helper()
	e.verifyLogoutToken(t, disc, token)
	header, payload, _ := jwsSegments(t, token)
	var h struct {
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(decodeSegment(t, header), &h); err != nil {
		t.Fatalf("logout_token header: %v", err)
	}
	if h.Typ != "logout+jwt" {
		t.Errorf("typ = %q, want logout+jwt (Back-Channel Logout 1.0 §2.1, 034a §8 Q-A11)", h.Typ)
	}
	var claims struct {
		Aud []string `json:"aud"`
		Sid string   `json:"sid"`
	}
	if err := json.Unmarshal(decodeSegment(t, payload), &claims); err != nil {
		t.Fatalf("logout_token claims: %v", err)
	}
	if len(claims.Aud) != 1 || claims.Aud[0] != webClientID {
		t.Errorf("aud = %v, want [%s]", claims.Aud, webClientID)
	}
	if claims.Sid != sid {
		t.Errorf("sid = %q, want %q", claims.Sid, sid)
	}
}

// E2 (034a §4): back-channel logout over the outbox. The deliver row is
// written in the session-end tx (exactly one, before the redirect), the relay
// POSTs a fresh logout_token to the RP and marks the row published on 2xx. An
// RP 500 burns the pinned inner {1s,4s,16s} ladder, parks the row on the outer
// one (attempts >= 1, next_attempt_at in the future, published_at NULL), and a
// NEW relay instance claims it once due — restart persistence: the state lives
// in the DB, not in relay memory.
func TestE2LogoutDeliverOverRelay(t *testing.T) {
	login := func(t *testing.T) (*oidcEnv, discovery, string, string) {
		t.Helper()
		e := newOIDCEnv(t)
		if _, err := e.sys.Exec(context.Background(), `DELETE FROM authn.outbox`); err != nil {
			t.Fatalf("clear authn outbox: %v", err)
		}
		disc := e.discover(t)
		verifier := randomVerifier(t)
		code := e.authorize(t, disc, webClientID, verifier)
		tok := decodeTokens(t, e.exchangeCode(t, disc, webClientID, verifier, code))
		return e, disc, tok.IDToken, idTokenSid(t, tok.IDToken)
	}
	endSession := func(t *testing.T, e *oidcEnv, idToken string) {
		t.Helper()
		rec := e.do(http.MethodGet, "/t/"+e.slug+"/end_session?"+url.Values{
			"id_token_hint": {idToken},
		}.Encode(), nil, nil)
		if rec.Code != http.StatusFound {
			t.Fatalf("end_session status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	deliverCount := func(e *oidcEnv) int {
		return e.countAuthn(t, `SELECT count(*) FROM authn.outbox
			WHERE tenant_id = $1 AND subject = 'authn.v1.logout.deliver'`, e.tenantID)
	}
	readRow := func(e *oidcEnv) (attempts int, next time.Time, published *time.Time) {
		t.Helper()
		if err := e.sys.QueryRow(context.Background(), `
			SELECT attempts, next_attempt_at, published_at FROM authn.outbox
			WHERE tenant_id = $1 AND subject = 'authn.v1.logout.deliver'`, e.tenantID).
			Scan(&attempts, &next, &published); err != nil {
			t.Fatalf("read deliver row: %v", err)
		}
		return attempts, next, published
	}

	t.Run("delivered and published", func(t *testing.T) {
		rp, st := newE2RP(t)
		st.mu.Lock()
		st.failing = false
		st.mu.Unlock()

		e, disc, idt, sid := login(t)
		e.setClientURIs(t, webClientID, []string{"https://client.test/after-logout"}, rp.URL)
		endSession(t, e, idt)

		// Exactly one deliver row, written pre-commit in the session-end tx.
		if n := deliverCount(e); n != 1 {
			t.Fatalf("deliver rows after end_session = %d, want 1", n)
		}

		relay := authn.NewOutboxRelay(e.sys, nil, e.deliverer, 50*time.Millisecond, 100, testLog())
		if err := relay.Pump(context.Background()); err != nil {
			t.Fatalf("pump: %v", err)
		}

		got := st.received()
		if len(got) != 1 || got[0] == "" {
			t.Fatalf("RP received %d tokens, want exactly 1", len(got))
		}
		verifyLogoutEnvelope(t, e, disc, got[0], sid)

		_, _, published := readRow(e)
		if published == nil {
			t.Error("deliver row not marked published after a 204")
		}
	})

	t.Run("rp 500 parks the row; a new relay claims it once due", func(t *testing.T) {
		rp, st := newE2RP(t) // failing = true

		e, disc, idt, sid := login(t)
		e.setClientURIs(t, webClientID, []string{"https://client.test/after-logout"}, rp.URL)
		endSession(t, e, idt)

		relay1 := authn.NewOutboxRelay(e.sys, nil, e.deliverer, 50*time.Millisecond, 100, testLog())
		if err := relay1.Pump(context.Background()); err != nil {
			t.Fatalf("pump: %v", err)
		}

		// The POST happened (the pinned inner {1s,4s,16s} ladder ran its four
		// attempts against the 500) and carried a fresh, verifiable token.
		failed := st.received()
		if len(failed) == 0 {
			t.Fatal("RP never received a POST")
		}
		verifyLogoutEnvelope(t, e, disc, failed[0], sid)

		// The row is parked on the outer ladder, not published.
		attempts, next, published := readRow(e)
		if attempts < 1 {
			t.Errorf("attempts = %d, want >= 1 after the failed delivery", attempts)
		}
		if !next.After(time.Now()) {
			t.Errorf("next_attempt_at = %v, want in the future (outer ladder)", next)
		}
		if published != nil {
			t.Errorf("published_at = %v, want NULL after a failed delivery", *published)
		}

		// Restart persistence: the row outlives the relay. Simulate the 30s
		// rung elapsing, then a NEW relay instance claims and delivers it.
		if _, err := e.sys.Exec(context.Background(), `
			UPDATE authn.outbox SET next_attempt_at = now()
			WHERE tenant_id = $1 AND subject = 'authn.v1.logout.deliver'`, e.tenantID); err != nil {
			t.Fatalf("advance backoff: %v", err)
		}
		st.mu.Lock()
		st.failing = false // the RP recovered
		st.mu.Unlock()

		relay2 := authn.NewOutboxRelay(e.sys, nil, e.deliverer, 50*time.Millisecond, 100, testLog())
		if err := relay2.Pump(context.Background()); err != nil {
			t.Fatalf("second relay pump: %v", err)
		}

		recovered := st.received()
		if len(recovered) != len(failed)+1 {
			t.Fatalf("RP POSTs = %d, want %d (the new relay delivered exactly once)",
				len(recovered), len(failed)+1)
		}
		last := recovered[len(recovered)-1]
		if last == failed[0] {
			t.Error("the new relay replayed the old logout_token; every delivery mints fresh (U5)")
		}
		verifyLogoutEnvelope(t, e, disc, last, sid)

		if _, _, published := readRow(e); published == nil {
			t.Error("deliver row not published by the new relay instance")
		}
	})
}
