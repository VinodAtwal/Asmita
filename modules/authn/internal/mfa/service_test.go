package mfa

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
)

var (
	testTenant  = tenancy.Tenant{ID: "t-mfa-1", Region: "eu"}
	testSubject = "user-1"
	testAccount = "alice@example.com"
)

// fakeTx stands in for the audit-only verify transaction (032d §5.7 F6):
// recordVerified/recordAuditPayload reach only Commit and Rollback.
type fakeTx struct {
	pgx.Tx
	committed bool
}

func (f *fakeTx) Commit(context.Context) error   { f.committed = true; return nil }
func (f *fakeTx) Rollback(context.Context) error { return nil }

// fakeAudit captures the entries the store/service append in-tx.
type fakeAudit struct {
	entries []auditcontract.Entry
	txs     []pgx.Tx
	failErr error // knob: RecordAudit failure (033 U11 — audit fault ⇒ deny)
}

func (f *fakeAudit) RecordAudit(_ context.Context, tx pgx.Tx, e auditcontract.Entry) error {
	if f.failErr != nil {
		return f.failErr
	}
	f.entries = append(f.entries, e)
	f.txs = append(f.txs, tx)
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

type storedSecret struct {
	sealed     string
	verified   bool
	verifiedAt time.Time
}

// fakeStore mirrors the PostgresStore contract (store.go) in memory: SaveTOTP
// is ON CONFLICT DO NOTHING, absent rows are ErrNotFound, a double-spend is
// ErrCodeUsed, and each mutation writes the same audit row through the
// production recordAuditPayload helper (production SQL sites are proven by
// I11/I13 — here the helper's Entry shape and the metadata-only payload are
// under test).
type fakeStore struct {
	secrets      map[string]storedSecret
	hashes       map[string][]string
	usedHashes   map[string]bool // user \x00 hash
	acknowledged map[string]bool // user \x00 hash — B7 "saved" ack (033 D17)
	audit        auditcontract.AuditRecorder
	useErr       error // knob: force UseBackupCode to fail (the U11 double-spend)
}

func newFakeStore(audit auditcontract.AuditRecorder) *fakeStore {
	return &fakeStore{
		secrets:      map[string]storedSecret{},
		hashes:       map[string][]string{},
		usedHashes:   map[string]bool{},
		acknowledged: map[string]bool{},
		audit:        audit,
	}
}

func (f *fakeStore) GetTOTPSecret(_ context.Context, _ tenancy.Tenant, userID string) (string, bool, error) {
	s, ok := f.secrets[userID]
	if !ok {
		return "", false, ErrNotFound
	}
	return s.sealed, s.verified, nil
}

func (f *fakeStore) SaveTOTP(_ context.Context, _ tenancy.Tenant, userID, sealed string) error {
	if _, ok := f.secrets[userID]; ok {
		return nil // ON CONFLICT DO NOTHING — refresh must not rotate the QR
	}
	f.secrets[userID] = storedSecret{sealed: sealed}
	return nil
}

func (f *fakeStore) MarkTOTPVerified(ctx context.Context, t tenancy.Tenant, userID string) error {
	s, ok := f.secrets[userID]
	if !ok {
		return ErrNotFound
	}
	s.verified = true
	s.verifiedAt = time.Now()
	f.secrets[userID] = s
	if f.audit == nil {
		return nil
	}
	return recordAuditPayload(ctx, f.audit, nil, &fakeTx{}, t, userID, "authn.mfa.enrolled",
		outbox.SubjectMFAEnrolled, map[string]any{"method": "totp"})
}

func (f *fakeStore) SaveBackupCodes(ctx context.Context, t tenancy.Tenant, userID string, hashes []string) error {
	f.hashes[userID] = append([]string(nil), hashes...)
	if f.audit == nil {
		return nil
	}
	return recordAuditPayload(ctx, f.audit, nil, &fakeTx{}, t, userID, "authn.mfa.backup_codes_issued",
		"", map[string]any{"count": len(hashes)})
}

func (f *fakeStore) GetUnusedBackupCodeHashes(_ context.Context, _ tenancy.Tenant, userID string) ([]string, error) {
	out := []string{}
	for _, h := range f.hashes[userID] {
		if !f.usedHashes[userID+"\x00"+h] {
			out = append(out, h)
		}
	}
	return out, nil
}

func (f *fakeStore) UseBackupCode(ctx context.Context, t tenancy.Tenant, userID, hash string) error {
	if f.useErr != nil {
		return f.useErr // concurrent double-spend: 0 rows ⇒ rollback (no audit)
	}
	key := userID + "\x00" + hash
	if f.usedHashes[key] {
		return ErrCodeUsed
	}
	f.usedHashes[key] = true
	if f.audit == nil {
		return nil
	}
	return recordAuditPayload(ctx, f.audit, nil, &fakeTx{}, t, userID, "authn.mfa.verified",
		outbox.SubjectMFAVerified, map[string]any{"method": "backup"})
}

// GetTOTPStatus mirrors the real read: absent or pending (unverified) reads as
// off; a verified row carries its verified_at.
func (f *fakeStore) GetTOTPStatus(_ context.Context, _ tenancy.Tenant, userID string) (TOTPStatus, error) {
	s, ok := f.secrets[userID]
	if !ok || !s.verified {
		return TOTPStatus{}, nil
	}
	at := s.verifiedAt
	return TOTPStatus{Enabled: true, VerifiedAt: &at}, nil
}

// DeleteTOTP mirrors the real write: absent row ⇒ nil and NO audit.
func (f *fakeStore) DeleteTOTP(ctx context.Context, t tenancy.Tenant, userID string) error {
	if _, ok := f.secrets[userID]; !ok {
		return nil
	}
	delete(f.secrets, userID)
	if f.audit == nil {
		return nil
	}
	return recordAuditPayload(ctx, f.audit, nil, &fakeTx{}, t, userID, "authn.mfa.removed",
		outbox.SubjectMFARemoved, map[string]any{"method": "totp"})
}

// BackupCodesSaved mirrors the real read: an active set exists and every
// active row is acknowledged.
func (f *fakeStore) BackupCodesSaved(_ context.Context, _ tenancy.Tenant, userID string) (bool, error) {
	active := 0
	for _, h := range f.hashes[userID] {
		key := userID + "\x00" + h
		if f.usedHashes[key] {
			continue
		}
		active++
		if !f.acknowledged[key] {
			return false, nil
		}
	}
	return active > 0, nil
}

// AckBackupCodes acknowledges the surviving (unused) rows — idempotent, no
// audit (033 D17).
func (f *fakeStore) AckBackupCodes(_ context.Context, _ tenancy.Tenant, userID string) error {
	for _, h := range f.hashes[userID] {
		key := userID + "\x00" + h
		if !f.usedHashes[key] {
			f.acknowledged[key] = true
		}
	}
	return nil
}

func testMaster() keystore.MasterKey {
	var m keystore.MasterKey
	m[0], m[1], m[2] = 1, 2, 3
	return m
}

// effectiveCtx resolves a policy from the given keys (D4-A): every Service
// call reads Effective off the ctx, deny-closed when absent.
func effectiveCtx(policies map[tenantconfig.Key]any) context.Context {
	return tenantconfig.WithEffective(context.Background(),
		tenantconfig.Effective{Policies: policies})
}

// harness is the U10–U16 rig: one recording auditor shared by the fake store
// and the Service (store-side audits and service-side audits land in the same
// recorder, as they would in one audit table), a nil pool with beginTx
// overridden to hand out the assertable tx, the seeded argon2id hasher, and a
// discard log.
type harness struct {
	store  *fakeStore
	rec    *fakeAudit
	svc    *Service
	tx     *fakeTx
	hasher spi.PasswordHasher
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	rec := &fakeAudit{}
	store := newFakeStore(rec)
	svc := NewService(store, nil, testMaster(), seedArgon2id(t), rec, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	tx := &fakeTx{}
	svc.beginTx = func(context.Context, tenancy.Tenant) (pgx.Tx, error) { return tx, nil }
	return &harness{store: store, rec: rec, svc: svc, tx: tx, hasher: seedArgon2id(t)}
}

// seedSecret seals secret into the store as a pending or verified row.
func (h *harness) seedSecret(t *testing.T, secret string, verified bool) {
	t.Helper()
	sealed, err := keystore.Seal(testMaster(), []byte(secret))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	ss := storedSecret{sealed: sealed, verified: verified}
	if verified {
		ss.verifiedAt = time.Now()
	}
	h.store.secrets[testSubject] = ss
}

func uriSecret(t *testing.T, uri string) string {
	t.Helper()
	parsed, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse otpauth uri %q: %v", uri, err)
	}
	secret := parsed.Query().Get("secret")
	if secret == "" {
		t.Fatalf("otpauth uri %q has no secret", uri)
	}
	return secret
}

// U10 — Verify("totp"): pending-only secret rejected even with a valid code;
// verified + wrong code rejected; verified + valid code ⇒ nil and one
// audit-only row (fake recorder) on the injected tx.
func TestVerifyTOTP(t *testing.T) {
	secret, err := GenerateSecretKey()
	if err != nil {
		t.Fatalf("GenerateSecretKey: %v", err)
	}
	code := genTOTP(t, secret, time.Now())
	ctx := effectiveCtx(nil)

	t.Run("pending-only", func(t *testing.T) {
		h := newHarness(t)
		h.seedSecret(t, secret, false)
		if err := h.svc.Verify(ctx, testTenant, testSubject, code, "totp"); !errors.Is(err, ErrFactorRejected) {
			t.Fatalf("Verify(pending) err = %v, want ErrFactorRejected", err)
		}
		if len(h.rec.entries) != 0 {
			t.Fatalf("got %d audit rows, want 0", len(h.rec.entries))
		}
	})

	t.Run("verified-wrong-code", func(t *testing.T) {
		h := newHarness(t)
		h.seedSecret(t, secret, true)
		wrong := genTOTP(t, secret, time.Now().Add(-2*time.Minute))
		if err := h.svc.Verify(ctx, testTenant, testSubject, wrong, "totp"); !errors.Is(err, ErrFactorRejected) {
			t.Fatalf("Verify(wrong) err = %v, want ErrFactorRejected", err)
		}
		if len(h.rec.entries) != 0 {
			t.Fatalf("got %d audit rows, want 0", len(h.rec.entries))
		}
	})

	t.Run("verified-right-code", func(t *testing.T) {
		h := newHarness(t)
		h.seedSecret(t, secret, true)
		if err := h.svc.Verify(ctx, testTenant, testSubject, code, "totp"); err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if len(h.rec.entries) != 1 {
			t.Fatalf("got %d audit rows, want 1 (audit-only tx)", len(h.rec.entries))
		}
		e := h.rec.entries[0]
		if e.Action != "authn.mfa.verified" {
			t.Errorf("action = %q, want authn.mfa.verified", e.Action)
		}
		if string(e.Payload) != `{"method":"totp"}` {
			t.Errorf("payload = %s, want {\"method\":\"totp\"}", e.Payload)
		}
		if e.TenantID != testTenant.ID || e.Actor != testSubject || e.Source != "authn.mfa" {
			t.Errorf("entry envelope = tenant %q actor %q source %q", e.TenantID, e.Actor, e.Source)
		}
		if len(h.rec.txs) != 1 || h.rec.txs[0] != h.tx {
			t.Fatal("audit row did not share the injected verify tx")
		}
		if !h.tx.committed {
			t.Error("audit-only tx not committed")
		}
	})
}

// U11 — Verify("backup"): exhausted set rejected (0 hashes, fast path);
// a double-spend the store reports as ErrCodeUsed rejected; success ⇒ nil +
// one authn.mfa.verified row with {"method":"backup"} and no code/hash.
func TestVerifyBackup(t *testing.T) {
	ctx := effectiveCtx(nil)

	t.Run("exhausted", func(t *testing.T) {
		h := newHarness(t)
		if err := h.svc.Verify(ctx, testTenant, testSubject, "12345678", "backup"); !errors.Is(err, ErrFactorRejected) {
			t.Fatalf("Verify(exhausted) err = %v, want ErrFactorRejected", err)
		}
	})

	t.Run("used-again", func(t *testing.T) {
		h := newHarness(t)
		code := "48217739"
		hash, err := h.hasher.HashPassword([]byte(code))
		if err != nil {
			t.Fatalf("HashPassword: %v", err)
		}
		h.store.hashes[testSubject] = []string{hash}
		h.store.useErr = ErrCodeUsed // the store's concurrent double-spend signal
		if err := h.svc.Verify(ctx, testTenant, testSubject, code, "backup"); !errors.Is(err, ErrFactorRejected) {
			t.Fatalf("Verify(used) err = %v, want ErrFactorRejected", err)
		}
		if len(h.rec.entries) != 0 {
			t.Fatalf("got %d audit rows, want 0 (rejected verify never persists)", len(h.rec.entries))
		}
	})

	t.Run("success", func(t *testing.T) {
		h := newHarness(t)
		code := "11112222"
		hash, err := h.hasher.HashPassword([]byte(code))
		if err != nil {
			t.Fatalf("HashPassword: %v", err)
		}
		h.store.hashes[testSubject] = []string{hash}
		// Display formatting (dddd-dddd) must survive normalisation.
		if err := h.svc.Verify(ctx, testTenant, testSubject, "1111-2222", "backup"); err != nil {
			t.Fatalf("Verify(backup): %v", err)
		}
		entries := h.rec.byAction("authn.mfa.verified")
		if len(entries) != 1 {
			t.Fatalf("got %d authn.mfa.verified rows, want 1", len(entries))
		}
		payload := string(entries[0].Payload)
		if payload != `{"method":"backup"}` {
			t.Errorf("payload = %s, want {\"method\":\"backup\"}", payload)
		}
		if strings.Contains(payload, code) || strings.Contains(payload, hash) {
			t.Errorf("payload leaks the code or hash: %s", payload)
		}
		if !h.store.usedHashes[testSubject+"\x00"+hash] {
			t.Error("matched hash not marked used")
		}
	})
}

// U12 — an unknown verify mode is a non-sentinel error (never a uniform
// rejection flows would render as a wrong-code copy).
func TestVerifyUnknownMode(t *testing.T) {
	h := newHarness(t)
	err := h.svc.Verify(effectiveCtx(nil), testTenant, testSubject, "12345678", "u2f")
	if err == nil {
		t.Fatal("Verify(unknown mode) err = nil")
	}
	if errors.Is(err, ErrFactorRejected) {
		t.Fatal("unknown mode returned the uniform rejection sentinel")
	}
	if !strings.Contains(err.Error(), "unknown verify mode") {
		t.Errorf("err = %v, want the unknown-mode error", err)
	}
}

// U13 — BeginEnrolment creates the pending secret (URI carries scheme, account
// and secret), reuses it on refresh (stable QR), and refuses a verified row
// with a non-sentinel error.
func TestBeginEnrolment(t *testing.T) {
	ctx := effectiveCtx(nil)
	h := newHarness(t)

	uri1, manual1, err := h.svc.BeginEnrolment(ctx, testTenant, testSubject, testAccount)
	if err != nil {
		t.Fatalf("BeginEnrolment: %v", err)
	}
	if !strings.HasPrefix(uri1, "otpauth://totp/") {
		t.Errorf("uri = %q, want otpauth://totp/ prefix", uri1)
	}
	if !strings.Contains(uri1, url.QueryEscape(testAccount)) {
		t.Errorf("uri %q does not contain the account %q", uri1, testAccount)
	}
	secret := uriSecret(t, uri1)
	if !strings.Contains(uri1, "secret="+secret) {
		t.Errorf("uri %q does not carry the secret", uri1)
	}
	// Manual key: 20 bytes ⇒ 32 base32 chars grouped into 8 blocks of 4.
	if compact := strings.ReplaceAll(manual1, " ", ""); compact != secret {
		t.Errorf("manual key %q does not match the secret", manual1)
	} else if n := strings.Count(manual1, " "); n != 7 {
		t.Errorf("manual key has %d separators, want 7", n)
	}

	uri2, _, err := h.svc.BeginEnrolment(ctx, testTenant, testSubject, testAccount)
	if err != nil {
		t.Fatalf("BeginEnrolment (refresh): %v", err)
	}
	if got := uriSecret(t, uri2); got != secret {
		t.Errorf("refresh rotated the secret: %q != %q", got, secret)
	}

	h.seedSecret(t, secret, true)
	if _, _, err := h.svc.BeginEnrolment(ctx, testTenant, testSubject, testAccount); err == nil {
		t.Fatal("BeginEnrolment on a verified row: err = nil")
	} else if errors.Is(err, ErrFactorRejected) {
		t.Errorf("verified-row error is the uniform sentinel: %v", err)
	}
}

// U14 — issuer fallback: policy issuer wins over branding; branding when the
// policy key is empty; "Asmita" when both are absent.
func TestBeginEnrolmentIssuerFallback(t *testing.T) {
	cases := []struct {
		name     string
		policies map[tenantconfig.Key]any
		want     string
	}{
		{"policy issuer wins over branding", map[tenantconfig.Key]any{
			KeyTOTPIssuer:       "Contoso ID",
			brandingProductName: "Branded App",
		}, "Contoso ID"},
		{"branding fallback", map[tenantconfig.Key]any{
			brandingProductName: "Contoso",
		}, "Contoso"},
		{"default issuer", map[tenantconfig.Key]any{}, "Asmita"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			uri, _, err := h.svc.BeginEnrolment(effectiveCtx(c.policies), testTenant, testSubject, testAccount)
			if err != nil {
				t.Fatalf("BeginEnrolment: %v", err)
			}
			want := url.QueryEscape(c.want)
			if !strings.Contains(uri, want) {
				t.Errorf("uri %q does not contain issuer %q", uri, want)
			}
		})
	}
}

// U15 — ConfirmEnrolment: a wrong code leaves the secret pending (verified_at
// NULL, no audit); a right code marks it verified with the enrolled audit row.
func TestConfirmEnrolment(t *testing.T) {
	secret, err := GenerateSecretKey()
	if err != nil {
		t.Fatalf("GenerateSecretKey: %v", err)
	}
	ctx := effectiveCtx(nil)
	h := newHarness(t)
	h.seedSecret(t, secret, false)

	wrong := genTOTP(t, secret, time.Now().Add(-2*time.Minute))
	if err := h.svc.ConfirmEnrolment(ctx, testTenant, testSubject, wrong); !errors.Is(err, ErrFactorRejected) {
		t.Fatalf("ConfirmEnrolment(wrong) err = %v, want ErrFactorRejected", err)
	}
	if h.store.secrets[testSubject].verified {
		t.Error("wrong code marked the secret verified")
	}
	if len(h.rec.entries) != 0 {
		t.Fatalf("got %d audit rows after a rejected confirm, want 0", len(h.rec.entries))
	}

	right := genTOTP(t, secret, time.Now())
	if err := h.svc.ConfirmEnrolment(ctx, testTenant, testSubject, right); err != nil {
		t.Fatalf("ConfirmEnrolment: %v", err)
	}
	if !h.store.secrets[testSubject].verified {
		t.Error("valid code did not mark the secret verified")
	}
	entries := h.rec.byAction("authn.mfa.enrolled")
	if len(entries) != 1 {
		t.Fatalf("got %d authn.mfa.enrolled rows, want 1", len(entries))
	}
	if string(entries[0].Payload) != `{"method":"totp"}` {
		t.Errorf("payload = %s, want {\"method\":\"totp\"}", entries[0].Payload)
	}
}

// U16 — IssueBackupCodes returns plaintext matching the stored hashes; a
// second call replaces the set (old plaintexts no longer verify).
func TestIssueBackupCodes(t *testing.T) {
	ctx := effectiveCtx(nil)
	h := newHarness(t)

	first, err := h.svc.IssueBackupCodes(ctx, testTenant, testSubject)
	if err != nil {
		t.Fatalf("IssueBackupCodes: %v", err)
	}
	if len(first) != 10 {
		t.Fatalf("issued %d codes, want 10 (policy default)", len(first))
	}
	firstHashes := h.store.hashes[testSubject]
	if len(firstHashes) != 10 {
		t.Fatalf("stored %d hashes, want 10", len(firstHashes))
	}
	for i := range first {
		if ok, err := h.hasher.VerifyPassword(firstHashes[i], []byte(NormalizeBackupCode(first[i]))); err != nil || !ok {
			t.Errorf("stored hash[%d] does not verify plaintext[%d] (ok=%v, err=%v)", i, i, ok, err)
		}
	}

	second, err := h.svc.IssueBackupCodes(ctx, testTenant, testSubject)
	if err != nil {
		t.Fatalf("IssueBackupCodes (replace): %v", err)
	}
	if len(second) != 10 {
		t.Fatalf("re-issued %d codes, want 10", len(second))
	}
	secondHashes := h.store.hashes[testSubject]
	old := map[string]bool{}
	for _, hash := range firstHashes {
		old[hash] = true
	}
	for _, hash := range secondHashes {
		if old[hash] {
			t.Errorf("replacement kept a previous hash: %q", hash)
		}
	}
	for i, plain := range first {
		for j, hash := range secondHashes {
			if ok, err := h.hasher.VerifyPassword(hash, []byte(NormalizeBackupCode(plain))); err != nil || ok {
				t.Errorf("old plaintext[%d] still verifies against new hash[%d] (ok=%v, err=%v)", i, j, ok, err)
			}
		}
	}
	for i := range second {
		if ok, err := h.hasher.VerifyPassword(secondHashes[i], []byte(NormalizeBackupCode(second[i]))); err != nil || !ok {
			t.Errorf("new stored hash[%d] does not verify plaintext[%d] (ok=%v, err=%v)", i, i, ok, err)
		}
	}
}

// The audit payload contract (rule 3): metadata-only, JSON object — asserted
// through the shared helper both the Service and the store write with.
func TestRecordAuditPayloadMetadataOnly(t *testing.T) {
	recorder := &fakeAudit{}
	if err := recordAuditPayload(context.Background(), recorder, nil, &fakeTx{}, testTenant,
		testSubject, "authn.mfa.verified", "", map[string]any{"method": "backup"}); err != nil {
		t.Fatalf("recordAuditPayload: %v", err)
	}
	if len(recorder.entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(recorder.entries))
	}
	var payload map[string]any
	if err := json.Unmarshal(recorder.entries[0].Payload, &payload); err != nil {
		t.Fatalf("payload is not a JSON object: %v", err)
	}
	if len(payload) != 1 || payload["method"] != "backup" {
		t.Errorf("payload = %v, want exactly {\"method\":\"backup\"}", payload)
	}
}
