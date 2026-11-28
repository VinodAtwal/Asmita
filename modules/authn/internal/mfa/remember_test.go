package mfa

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// rememberCtx seeds the tenant Effective carrying remember_seconds (033 §5.10).
func rememberCtx(seconds int) context.Context {
	return tenantconfig.WithEffective(context.Background(), tenantconfig.Effective{
		Policies: map[tenantconfig.Key]any{KeyRememberSeconds: seconds},
	})
}

// newFaultyAuditService builds a Service whose audit recorder always fails —
// the F10 deny-closed probe (issue ⇒ error, use ⇒ false).
func newFaultyAuditService(t *testing.T) *Service {
	t.Helper()
	rec := &fakeAudit{failErr: errors.New("audit recorder down")}
	svc := NewService(newFakeStore(rec), nil, testMaster(), seedArgon2id(t), rec, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.beginTx = func(context.Context, tenancy.Tenant) (pgx.Tx, error) { return &fakeTx{}, nil }
	return svc
}

// U10 — a disabled window mints nothing; an enabled window mints
// v1.<exp>.<b64url(mac)> with maxAge == remember_seconds, exp ≈ now+seconds,
// and exactly one metadata-only remember_device_issued row.
func TestRememberTokenMintsEnvelope(t *testing.T) {
	h := newHarness(t)

	v, maxAge, err := h.svc.RememberToken(rememberCtx(0), testTenant, testSubject)
	if err != nil || v != "" || maxAge != 0 {
		t.Fatalf("disabled window: got (%q, %v, %v), want (\"\", 0, nil)", v, maxAge, err)
	}

	before := time.Now().Unix()
	v, maxAge, err = h.svc.RememberToken(rememberCtx(3600), testTenant, testSubject)
	if err != nil {
		t.Fatalf("RememberToken: %v", err)
	}
	if maxAge != 3600*time.Second {
		t.Errorf("maxAge = %v, want 1h", maxAge)
	}
	if ok, _ := regexp.MatchString(`^v1\.[0-9]+\.[A-Za-z0-9_-]+$`, v); !ok {
		t.Fatalf("value %q does not match ^v1\\.[0-9]+\\.[A-Za-z0-9_-]+$", v)
	}
	exp, err := strconv.ParseInt(strings.Split(v, ".")[1], 10, 64)
	if err != nil {
		t.Fatalf("exp parse: %v", err)
	}
	if exp < before+3600 || exp > time.Now().Unix()+3601 {
		t.Errorf("exp = %d, want ≈ now+3600 (before=%d)", exp, before)
	}

	issued := h.rec.byAction("authn.mfa.remember_device_issued")
	if len(issued) != 1 {
		t.Fatalf("remember_device_issued rows = %d, want 1", len(issued))
	}
	var payload map[string]any
	if err := json.Unmarshal(issued[0].Payload, &payload); err != nil {
		t.Fatalf("payload not JSON: %v", err)
	}
	if len(payload) != 1 || payload["seconds"] != float64(3600) {
		t.Errorf("payload = %v, want exactly {\"seconds\":3600}", payload)
	}
}

// U11 — the use matrix: valid ⇒ true (+used row); tampered mac, wrong subject,
// expired, policy-off, malformed ⇒ false; audit fault ⇒ false (F10).
func TestRememberUsedMatrix(t *testing.T) {
	h := newHarness(t)
	ctx := rememberCtx(3600)
	v, _, err := h.svc.RememberToken(ctx, testTenant, testSubject)
	if err != nil {
		t.Fatalf("RememberToken: %v", err)
	}

	if !h.svc.RememberUsed(ctx, testTenant, testSubject, v) {
		t.Fatal("valid envelope ⇒ false, want true")
	}
	used := h.rec.byAction("authn.mfa.remember_device_used")
	if len(used) != 1 {
		t.Fatalf("remember_device_used rows = %d, want 1", len(used))
	}
	var up map[string]any
	if err := json.Unmarshal(used[0].Payload, &up); err != nil || len(up) != 0 {
		t.Errorf("used payload = %v (err %v), want exactly {}", up, err)
	}

	parts := strings.Split(v, ".")
	tampered := parts[0] + "." + parts[1] + "." + flipB64Char(parts[2])
	if h.svc.RememberUsed(ctx, testTenant, testSubject, tampered) {
		t.Error("tampered mac ⇒ true, want false")
	}
	if h.svc.RememberUsed(ctx, testTenant, "user-other", v) {
		t.Error("wrong subject ⇒ true, want false")
	}

	// Expired envelope — white-box mint with an already-past exp.
	past := time.Now().Add(-10 * time.Second).Unix()
	expired := rememberPrefix + "." + strconv.FormatInt(past, 10) + "." +
		base64.RawURLEncoding.EncodeToString(h.svc.rememberSign(testTenant, testSubject, past))
	if h.svc.RememberUsed(ctx, testTenant, testSubject, expired) {
		t.Error("expired envelope ⇒ true, want false")
	}

	// Existing cookie dies the moment the window flips off (D18).
	if h.svc.RememberUsed(rememberCtx(0), testTenant, testSubject, v) {
		t.Error("policy 0 ⇒ true, want false (instant kill)")
	}

	for _, bad := range []string{"", "v1", "v1.notanumber.abc", "v2.123.abc", "v1.123", "garbage"} {
		if h.svc.RememberUsed(ctx, testTenant, testSubject, bad) {
			t.Errorf("malformed %q ⇒ true, want false", bad)
		}
	}
}

// U11 F10 — an audit-recorder fault denies both directions: no unaudited MFA
// skip, no unaudited issuance.
func TestRememberAuditFaultFailsClosed(t *testing.T) {
	svc := newFaultyAuditService(t)
	ctx := rememberCtx(3600)

	if svc.RememberUsed(ctx, testTenant, testSubject, "v1.99999999999.ABC") {
		// The mac must fail first for a made-up value; the point is the audit
		// path below — mint a REAL envelope through the same faulty service.
		t.Fatal("unexpected: made-up envelope accepted")
	}
	h := newHarness(t)
	v, _, err := h.svc.RememberToken(ctx, testTenant, testSubject)
	if err != nil {
		t.Fatalf("RememberToken: %v", err)
	}
	if svc.RememberUsed(ctx, testTenant, testSubject, v) {
		t.Error("audit fault on use ⇒ true, want false (deny-closed, F10)")
	}
	if _, _, err := svc.RememberToken(ctx, testTenant, testSubject); err == nil {
		t.Error("audit fault on issue ⇒ nil error, want error (never an unrecorded token)")
	}
}

// flipB64Char changes one interior base64url char (keeps decodability, breaks
// the mac).
func flipB64Char(s string) string {
	b := []byte(s)
	if b[1] == 'A' {
		b[1] = 'B'
	} else {
		b[1] = 'A'
	}
	return string(b)
}
