package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/notify"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

var svcTenant = tenancy.Tenant{ID: "t-rec-1", Region: "eu"}

// fakeTx satisfies the two methods every Service path reaches (Commit and
// Rollback); the code store is faked, so no SQL ever runs.
type fakeTx struct {
	pgx.Tx
	committed  bool
	rolledBack bool
}

func (f *fakeTx) Commit(context.Context) error   { f.committed = true; return nil }
func (f *fakeTx) Rollback(context.Context) error { f.rolledBack = true; return nil }

// fakeStore is the code store. It records the hashes it was handed and can be
// told to fail each method.
type fakeStore struct {
	issueErr   error
	consumeErr error
	releaseErr error
	issued     []string
	consumed   []string
	released   []string
	subject    string
}

func (f *fakeStore) Issue(_ context.Context, _ pgx.Tx, _, _, _, _, hash string, _ time.Duration) error {
	if f.issueErr != nil {
		return f.issueErr
	}
	f.issued = append(f.issued, hash)
	return nil
}

func (f *fakeStore) Consume(_ context.Context, _ pgx.Tx, _, _, hash string) (string, error) {
	f.consumed = append(f.consumed, hash)
	if f.consumeErr != nil {
		return "", f.consumeErr
	}
	return f.subject, nil
}

func (f *fakeStore) Release(_ context.Context, _ pgx.Tx, _, hash string) error {
	f.released = append(f.released, hash)
	return f.releaseErr
}

// fakeIDs is the directory-owned identifier lookup.
type fakeIDs struct {
	subject string
	err     error
	calls   int
	last    string
}

func (f *fakeIDs) ResolveSubject(_ context.Context, _, identifier string) (string, error) {
	f.calls++
	f.last = identifier
	if f.err != nil {
		return "", f.err
	}
	return f.subject, nil
}

// fakeUsers records the ONE directory write recovery performs.
type fakeUsers struct {
	err   error
	calls int
	last  string
}

func (f *fakeUsers) SetPassword(_ context.Context, _, _, subject, newPassword string) error {
	f.calls++
	f.last = subject + "|" + newPassword
	return f.err
}

// fakeApplier records the B4 directory promotion (032ec §9.3).
type fakeApplier struct {
	removed string
	err     error
	calls   int
	typ     string
}

func (f *fakeApplier) ApplyIdentifierChange(_ context.Context, _, _, subject, typ string) (string, error) {
	f.calls++
	f.typ = typ
	return f.removed, f.err
}

// fakeNotifier records outbound messages; the log sink's own redaction is
// proven in internal/notify (U1–U6).
type fakeNotifier struct {
	msgs []notify.Message
	err  error
}

func (f *fakeNotifier) Notify(_ context.Context, m notify.Message) error {
	f.msgs = append(f.msgs, m)
	return f.err
}

// fakeRevoker records the subject-wide containment.
type fakeRevoker struct {
	calls int
	err   error
}

func (f *fakeRevoker) RevokeAllForSubject(context.Context, string) error {
	f.calls++
	return f.err
}

// fakeAudit captures in-tx rows.
type fakeAudit struct {
	entries []auditcontract.Entry
	failErr error
}

func (f *fakeAudit) RecordAudit(_ context.Context, _ pgx.Tx, e auditcontract.Entry) error {
	if f.failErr != nil {
		return f.failErr
	}
	f.entries = append(f.entries, e)
	return nil
}

func (f *fakeAudit) byAction(action string) []auditcontract.Entry {
	var out []auditcontract.Entry
	for _, e := range f.entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

type harness struct {
	svc      *Service
	store    *fakeStore
	ids      *fakeIDs
	users    *fakeUsers
	applier  *fakeApplier
	notifier *fakeNotifier
	revoker  *fakeRevoker
	audit    *fakeAudit
	tx       *fakeTx
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		store:    &fakeStore{subject: "user-1"},
		ids:      &fakeIDs{subject: "user-1"},
		users:    &fakeUsers{},
		applier:  &fakeApplier{},
		notifier: &fakeNotifier{},
		revoker:  &fakeRevoker{},
		audit:    &fakeAudit{},
		tx:       &fakeTx{},
	}
	h.svc = NewService(h.store, nil, h.ids, h.users, h.applier, h.revoker, h.notifier,
		testMaster(t), h.audit, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.svc.beginTx = func(context.Context, tenancy.Tenant) (pgx.Tx, error) { return h.tx, nil }
	return h
}

func noFloor() {}

// U8: an unknown address answers with the same nil error as a delivered code,
// writes NO code, sends NO mail, and still pays the floor.
func TestRequestUnknownAddressIsUniformAndSilent(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.ids.err = directorycontract.ErrUserNotFound

	floored := 0
	if err := h.svc.Request(context.Background(), svcTenant, "nobody@example.com",
		"https://id.test/t/acme/recover/confirm", func() { floored++ }); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if len(h.store.issued) != 0 {
		t.Fatalf("unknown address issued %d codes, want 0", len(h.store.issued))
	}
	if len(h.notifier.msgs) != 0 {
		t.Fatalf("unknown address sent %d messages, want 0", len(h.notifier.msgs))
	}
	if floored != 1 {
		t.Fatalf("floor ran %d times on the miss branch, want 1", floored)
	}
	if got := h.audit.byAction("authn.recovery.requested"); len(got) != 1 {
		t.Fatalf("authn.recovery.requested rows = %d, want 1", len(got))
	} else if got[0].Actor != "system" {
		t.Fatalf("miss-branch actor = %q, want system (no subject is known)", got[0].Actor)
	}
}

// U9: a known address issues one code, sends exactly one message whose body
// carries the code, and answers the same nil error as the miss branch.
func TestRequestKnownAddressIssuesAndNotifies(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	floored := 0
	if err := h.svc.Request(context.Background(), svcTenant, "alice@example.com",
		"https://id.test/t/acme/recover/confirm", func() { floored++ }); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if len(h.store.issued) != 1 {
		t.Fatalf("issued %d codes, want 1", len(h.store.issued))
	}
	if h.store.issued[0] == "" || h.store.issued[0] == "alice@example.com" {
		t.Fatalf("stored hash %q is empty or the plaintext", h.store.issued[0])
	}
	if len(h.notifier.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(h.notifier.msgs))
	}
	msg := h.notifier.msgs[0]
	if msg.To != "alice@example.com" || msg.Type != "recovery_request" {
		t.Fatalf("message = %+v, want the recovery_request for alice", msg)
	}
	if !strings.Contains(msg.Body, "https://id.test/t/acme/recover/confirm?code=") {
		t.Fatalf("body has no confirm link:\n%s", msg.Body)
	}
	if !strings.Contains(msg.Body, "1 hour") {
		t.Fatalf("body does not state the TTL:\n%s", msg.Body)
	}
	if floored != 1 {
		t.Fatalf("floor ran %d times on the found branch, want 1", floored)
	}
	if !h.tx.committed {
		t.Fatal("the issue transaction was not committed")
	}
	if got := h.audit.byAction("authn.recovery.code_issued"); len(got) != 1 {
		t.Fatalf("authn.recovery.code_issued rows = %d, want 1", len(got))
	}
}

// A dropped transport must never change the answer (E10/A) — and the code is
// still committed, so the user can retry.
func TestRequestNotifyFailureIsSwallowed(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.notifier.err = errors.New("smtp: connection refused")

	if err := h.svc.Request(context.Background(), svcTenant, "alice@example.com",
		"https://id.test/t/acme/recover/confirm", noFloor); err != nil {
		t.Fatalf("a transport failure must not surface as an error, got %v", err)
	}
	if len(h.store.issued) != 1 {
		t.Fatalf("issued %d codes, want 1 (the row must survive the send failure)", len(h.store.issued))
	}
}

// A resolver fault (not ErrUserNotFound) is an infrastructure error — the
// handler answers 500 rather than pretending a link was sent.
func TestRequestResolverFaultIsAnError(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.ids.err = errors.New("directory down")

	if err := h.svc.Request(context.Background(), svcTenant, "alice@example.com",
		"https://id.test/c", noFloor); err == nil {
		t.Fatal("a resolver fault must return an error")
	}
	if len(h.notifier.msgs) != 0 {
		t.Fatal("a resolver fault must send nothing")
	}
}

// Audit payloads are metadata-only: no address, no code, no link (E11).
func TestRequestAuditCarriesNoSecret(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if err := h.svc.Request(context.Background(), svcTenant, "alice@example.com",
		"https://id.test/t/acme/recover/confirm", noFloor); err != nil {
		t.Fatalf("Request: %v", err)
	}
	code := h.notifier.msgs[0].Body
	for _, e := range h.audit.entries {
		payload := string(e.Payload)
		for _, banned := range []string{"alice@example.com", "code=", "recover/confirm"} {
			if strings.Contains(payload, banned) {
				t.Fatalf("audit payload leaks %q: %s", banned, payload)
			}
		}
		if strings.Contains(code, payload) {
			t.Fatalf("audit payload carries the mail body: %s", payload)
		}
	}
}

// U19: Consume always calls the directory's SetPassword, so a subject with no
// credentials row (a passkey-only account) gets one created — the service never
// inspects "does this user have a password" first (§9 Q2 part 1).
func TestConsumeAlwaysSetsThePassword(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	subject, err := h.svc.Consume(context.Background(), svcTenant, "7K2P-9Q4M", "correct horse battery")
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if subject != "user-1" {
		t.Fatalf("subject = %q, want user-1", subject)
	}
	if h.users.calls != 1 {
		t.Fatalf("SetPassword calls = %d, want 1", h.users.calls)
	}
	if h.users.last != "user-1|correct horse battery" {
		t.Fatalf("SetPassword got %q", h.users.last)
	}
	if got := h.audit.byAction("authn.recovery.reset"); len(got) != 1 {
		t.Fatalf("authn.recovery.reset rows = %d, want 1", len(got))
	}
}

// I7b: a password-policy rejection releases the code so the same code can be
// retried, and appends the abandoned row.
func TestConsumePolicyFailureReleasesTheCode(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.users.err = directorycontract.FieldErrors{{Pointer: "/password", Detail: "too short"}}

	if _, err := h.svc.Consume(context.Background(), svcTenant, "7K2P-9Q4M", "short"); err == nil {
		t.Fatal("a policy rejection must return an error")
	}
	if len(h.store.released) != 1 {
		t.Fatalf("release calls = %d, want 1", len(h.store.released))
	}
	if h.store.released[0] != h.store.consumed[0] {
		t.Fatal("release must un-claim the exact row the consume claimed")
	}
	if got := h.audit.byAction("authn.recovery.reset_abandoned"); len(got) != 1 {
		t.Fatalf("authn.recovery.reset_abandoned rows = %d, want 1", len(got))
	}
}

// I7c: when the release itself faults the code STAYS consumed (fail closed) and
// the caller still receives the password error.
func TestConsumeReleaseFailureStaysConsumed(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.users.err = directorycontract.FieldErrors{{Pointer: "/password", Detail: "too short"}}
	h.store.releaseErr = errors.New("unique violation")

	_, err := h.svc.Consume(context.Background(), svcTenant, "7K2P-9Q4M", "short")
	var fes directorycontract.FieldErrors
	if !errors.As(err, &fes) {
		t.Fatalf("error = %v, want the directory's FieldErrors (the password fault)", err)
	}
	if got := h.audit.byAction("authn.recovery.reset_abandoned"); len(got) != 0 {
		t.Fatalf("an unaudited release must not record reset_abandoned (rows=%d)", len(got))
	}
}

// A wrong/expired/used code is ONE sentinel, audited as a rejection.
func TestConsumeInvalidCodeIsUniform(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.store.consumeErr = ErrCodeInvalid

	_, err := h.svc.Consume(context.Background(), svcTenant, "WRNG-CODE", "correct horse battery")
	if !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("err = %v, want ErrCodeInvalid", err)
	}
	if h.users.calls != 0 {
		t.Fatal("an invalid code must never reach SetPassword")
	}
	if got := h.audit.byAction("authn.recovery.code_rejected"); len(got) != 1 {
		t.Fatalf("authn.recovery.code_rejected rows = %d, want 1", len(got))
	}
	if !h.tx.committed {
		t.Fatal("the rejection audit must be committed")
	}
}

// I8 (unit half): Revoke contains the subject and audits it once.
func TestRevokeContainsAndAudits(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if err := h.svc.Revoke(context.Background(), svcTenant, "user-1"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if h.revoker.calls != 1 {
		t.Fatalf("revoker calls = %d, want 1", h.revoker.calls)
	}
	if got := h.audit.byAction("authn.recovery.revoked_all"); len(got) != 1 {
		t.Fatalf("authn.recovery.revoked_all rows = %d, want 1", len(got))
	}
}

// A containment fault is a real error (the caller shows 500), and an audit
// fault after a committed containment is logged, never a 500.
func TestRevokeFaults(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.revoker.err = errors.New("db down")
	if err := h.svc.Revoke(context.Background(), svcTenant, "user-1"); err == nil {
		t.Fatal("a containment fault must return an error")
	}

	h2 := newHarness(t)
	h2.audit.failErr = errors.New("audit down")
	if err := h2.svc.Revoke(context.Background(), svcTenant, "user-1"); err != nil {
		t.Fatalf("an audit fault after a committed revoke must not fail the request: %v", err)
	}
}

// Unwired seams fail closed rather than half-working.
func TestUnwiredSeamsFailClosed(t *testing.T) {
	t.Parallel()
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, testMaster(t), nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.Request(context.Background(), svcTenant, "a@b.test", "https://x/c", noFloor); err == nil {
		t.Fatal("Request with no resolver/store must error")
	}
	if _, err := svc.Consume(context.Background(), svcTenant, "AAAA-BBBB", "x"); err == nil {
		t.Fatal("Consume with no store/users must error")
	}
	if err := svc.Revoke(context.Background(), svcTenant, "user-1"); err == nil {
		t.Fatal("Revoke with no revoker must error")
	}
}

// T3 (034b §4): RecordRateLimited writes the SH-D4 override literally —
// authn.recovery.rate_limited with {recipient_fp, outcome:"failure"} — because
// `rate_limited` alone derives Success, and the raw address never reaches the
// payload (only its fingerprint).
func TestRecordRateLimitedCarriesOutcomeOverride(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if err := h.svc.RecordRateLimited(context.Background(), svcTenant, "alice@example.com"); err != nil {
		t.Fatalf("RecordRateLimited: %v", err)
	}
	rows := h.audit.byAction("authn.recovery.rate_limited")
	if len(rows) != 1 {
		t.Fatalf("authn.recovery.rate_limited rows = %d, want 1", len(rows))
	}
	var payload map[string]any
	if err := json.Unmarshal(rows[0].Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload["outcome"] != "failure" {
		t.Errorf("outcome = %v, want \"failure\" (rate_limited alone derives Success)", payload["outcome"])
	}
	if want := notify.Fingerprint("alice@example.com"); payload["recipient_fp"] != want {
		t.Errorf("recipient_fp = %v, want %s", payload["recipient_fp"], want)
	}
	if strings.Contains(string(rows[0].Payload), "alice@example.com") {
		t.Error("payload contains the raw address (PII stays out of the audit trail)")
	}
	if rows[0].Actor != "system" || rows[0].Entity != "tenant/"+svcTenant.ID {
		t.Errorf("actor/entity = %q/%q, want system/tenant/%s", rows[0].Actor, rows[0].Entity, svcTenant.ID)
	}
}

// T5 (034b §3.2 ⚠️ row, Q-B10=a): the recovery.requested MISS path carries the
// explicit override — every one of its rows means "no code issued", yet S1
// derives Success from `requested`.
func TestRecoveryRequestedMissOverridesOutcome(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.ids.err = directorycontract.ErrUserNotFound
	if err := h.svc.Request(context.Background(), svcTenant, "nobody@example.com",
		"https://id.test/t/acme/recover/confirm", func() {}); err != nil {
		t.Fatalf("Request: %v", err)
	}
	rows := h.audit.byAction("authn.recovery.requested")
	if len(rows) != 1 {
		t.Fatalf("authn.recovery.requested rows = %d, want 1", len(rows))
	}
	var payload map[string]any
	if err := json.Unmarshal(rows[0].Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload["outcome"] != "failure" {
		t.Errorf("outcome = %v, want \"failure\" (requested alone derives Success)", payload["outcome"])
	}
	if strings.Contains(string(rows[0].Payload), "nobody@example.com") {
		t.Error("payload contains the raw address (PII stays out of the audit trail)")
	}
}
