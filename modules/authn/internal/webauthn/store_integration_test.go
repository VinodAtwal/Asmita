//go:build integration

package webauthn

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
)

// 026b §8: store-level proofs for the credential + ceremony model.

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

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type waEnv struct {
	tenant  tenancy.Tenant
	store   *PasskeyStore
	tenantP *pgxpool.Pool
	sysP    *pgxpool.Pool
	owner   *pgxpool.Pool
}

func newWAEnv(t *testing.T) *waEnv {
	t.Helper()
	dsn := testDSN(t)
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenantP, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sysP, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		tenantP.Close()
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(func() {
		tenantP.Close()
		sysP.Close()
		owner.Close()
	})
	e := &waEnv{
		tenant:  tenancy.Tenant{ID: uuid.NewString(), Region: "local"},
		store:   NewPasskeyStore(tenantP, auditstore.NewStore(tenantP), nil),
		tenantP: tenantP,
		sysP:    sysP,
		owner:   owner,
	}
	e.cleanup(t)
	t.Cleanup(func() { e.cleanup(t) })
	return e
}

func (e *waEnv) cleanup(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`DELETE FROM authn.webauthn_ceremonies WHERE tenant_id = $1`,
		`DELETE FROM authn.webauthn_credentials WHERE tenant_id = $1`,
		`DELETE FROM authn.webauthn_users WHERE tenant_id = $1`,
	} {
		if _, err := e.sysP.Exec(ctx, q, e.tenant.ID); err != nil {
			t.Logf("cleanup %q: %v", q, err)
		}
	}
}

func sampleCredential(id []byte) *webauthn.Credential {
	rk := true
	return &webauthn.Credential{
		ID:                id,
		PublicKey:         []byte{0x01, 0x02, 0x03, 0x04},
		AttestationType:   "none",
		AttestationFormat: "none",
		Transport:         []protocol.AuthenticatorTransport{protocol.Internal, protocol.Hybrid},
		Flags:             webauthn.NewCredentialFlags(protocol.FlagUserPresent | protocol.FlagUserVerified),
		Authenticator: webauthn.Authenticator{
			AAGUID:       []byte{0xde, 0xad, 0xbe, 0xef, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1},
			SignCount:    7,
			CloneWarning: false,
			Attachment:   protocol.CrossPlatform,
		},
		Extensions: webauthn.CredentialExtensions{RK: &rk},
	}
}

// 026b §8 #3/#4: handle minting is idempotent and distinct per subject.
func TestEnsureUserHandle(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	h1, err := e.store.EnsureUserHandle(ctx, e.tenant, rpID, "alice")
	if err != nil {
		t.Fatalf("EnsureUserHandle: %v", err)
	}
	h2, err := e.store.EnsureUserHandle(ctx, e.tenant, rpID, "alice")
	if err != nil {
		t.Fatalf("EnsureUserHandle again: %v", err)
	}
	if string(h1) != string(h2) {
		t.Errorf("handle changed between calls: %x vs %x", h1, h2)
	}
	if len(h1) != handleBytes {
		t.Errorf("handle length = %d, want %d", len(h1), handleBytes)
	}

	hb, err := e.store.EnsureUserHandle(ctx, e.tenant, rpID, "bob")
	if err != nil {
		t.Fatalf("EnsureUserHandle bob: %v", err)
	}
	if string(h1) == string(hb) {
		t.Error("distinct subjects got the same handle")
	}

	// Concurrent minting for one subject yields exactly one handle.
	const n = 10
	var wg sync.WaitGroup
	seen := make([][]byte, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			seen[i], errs[i] = e.store.EnsureUserHandle(ctx, e.tenant, rpID, "carol")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent EnsureUserHandle %d: %v", i, err)
		}
		if string(seen[i]) != string(seen[0]) {
			t.Errorf("concurrent handle %d differs: %x vs %x", i, seen[i], seen[0])
		}
	}
}

// 026b §8 #5: SaveCredential round-trips a library credential.
func TestSaveCredentialRoundTrip(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	credID := []byte("credential-one")

	id, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential(credID), 0)
	if err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if id == "" {
		t.Fatal("SaveCredential returned empty id")
	}

	creds, err := e.store.CredentialsForSubject(ctx, e.tenant, rpID, "alice")
	if err != nil {
		t.Fatalf("CredentialsForSubject: %v", err)
	}
	if len(creds) != 1 {
		t.Fatalf("got %d credentials, want 1", len(creds))
	}
	c := creds[0]
	if string(c.ID) != string(credID) {
		t.Errorf("credential id = %x, want %x", c.ID, credID)
	}
	if string(c.PublicKey) != string([]byte{0x01, 0x02, 0x03, 0x04}) {
		t.Errorf("public key = %x", c.PublicKey)
	}
	if c.Authenticator.SignCount != 7 {
		t.Errorf("sign count = %d, want 7", c.Authenticator.SignCount)
	}
	if !c.Flags.UserVerified || !c.Flags.UserPresent {
		t.Error("flags not round-tripped (UP/UV)")
	}
	if len(c.Transport) != 2 || c.Transport[0] != protocol.Internal {
		t.Errorf("transport = %v", c.Transport)
	}
	if c.Extensions.RK == nil || !*c.Extensions.RK {
		t.Error("discoverable (credProps.rk) not round-tripped")
	}
	if len(c.Authenticator.AAGUID) != 16 {
		t.Errorf("aaguid = %x, want 16 bytes", c.Authenticator.AAGUID)
	}

	// CredentialByID resolves and returns the owner.
	got, subject, err := e.store.CredentialByID(ctx, e.tenant, rpID, credID)
	if err != nil {
		t.Fatalf("CredentialByID: %v", err)
	}
	if subject != "alice" {
		t.Errorf("subject = %q, want alice", subject)
	}
	if string(got.ID) != string(credID) {
		t.Errorf("CredentialByID id = %x", got.ID)
	}

	// 026b §8 #14: attestation is NULL for a none-attestation credential.
	var attestation []byte
	if err := e.sysP.QueryRow(ctx,
		`SELECT attestation FROM authn.webauthn_credentials WHERE tenant_id = $1 AND id = $2`,
		e.tenant.ID, id).Scan(&attestation); err != nil {
		t.Fatalf("read attestation: %v", err)
	}
	if attestation != nil {
		t.Errorf("attestation = %x, want NULL", attestation)
	}

	// 026 §2 / 026d §7.8: the audit action is the approved taxonomy name.
	var action string
	if err := e.owner.QueryRow(ctx,
		`SELECT action FROM audit.audit_log WHERE tenant_id = $1 AND subject = $2 ORDER BY occurred_at DESC LIMIT 1`,
		e.tenant.ID, id).Scan(&action); err != nil {
		t.Fatalf("read audit action: %v", err)
	}
	if action != "authn.webauthn.registered" {
		t.Errorf("audit action = %q, want authn.webauthn.registered", action)
	}
}

// 026b §8 #6/#7: credential uniqueness within an RP scope, and not-found.
func TestCredentialUniquenessAndMiss(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	credID := []byte("duplicate-cred")

	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential(credID), 0); err != nil {
		t.Fatalf("first SaveCredential: %v", err)
	}
	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential(credID), 0); err == nil {
		t.Fatal("duplicate (tenant, rp_id, credential_id) accepted")
	}

	if _, _, err := e.store.CredentialByID(ctx, e.tenant, rpID, []byte("unknown")); !errors.Is(err, ErrNoCredential) {
		t.Errorf("unknown credential err = %v, want ErrNoCredential", err)
	}
	if _, _, err := e.store.CredentialByID(ctx, e.tenant, "other.example.com", credID); !errors.Is(err, ErrNoCredential) {
		t.Errorf("wrong-RP credential err = %v, want ErrNoCredential", err)
	}
}

// 026b §8 #8: SubjectByHandle resolves the owner; unknown handle is not found.
func TestSubjectByHandle(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	handle, err := e.store.EnsureUserHandle(ctx, e.tenant, rpID, "alice")
	if err != nil {
		t.Fatalf("EnsureUserHandle: %v", err)
	}
	subject, err := e.store.SubjectByHandle(ctx, e.tenant, rpID, handle)
	if err != nil {
		t.Fatalf("SubjectByHandle: %v", err)
	}
	if subject != "alice" {
		t.Errorf("subject = %q, want alice", subject)
	}
	if _, err := e.store.SubjectByHandle(ctx, e.tenant, rpID, []byte("no-such-handle")); !errors.Is(err, ErrNoCredential) {
		t.Errorf("unknown handle err = %v, want ErrNoCredential", err)
	}
}

// 026b §8 #9: TouchCredential advances the counter and is monotone on UV.
func TestTouchCredentialMonotoneUV(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	credID := []byte("touch-cred")

	c := sampleCredential(credID)
	c.Flags = webauthn.NewCredentialFlags(protocol.FlagUserPresent | protocol.FlagUserVerified)
	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", c, 0); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}

	// A later login with UV=false must not clear user_verified.
	c.Authenticator.SignCount = 9
	c.Flags = webauthn.NewCredentialFlags(protocol.FlagUserPresent)
	if err := e.store.TouchCredential(ctx, e.tenant, rpID, "alice", c, []string{"webauthn", "hwk"}, 1, false); err != nil {
		t.Fatalf("TouchCredential: %v", err)
	}

	var signCount int64
	var userVerified bool
	var lastUsed *time.Time
	if err := e.sysP.QueryRow(ctx, `
SELECT sign_count, user_verified, last_used_at FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND credential_id = $3`,
		e.tenant.ID, rpID, credID).Scan(&signCount, &userVerified, &lastUsed); err != nil {
		t.Fatalf("read credential: %v", err)
	}
	if signCount != 9 {
		t.Errorf("sign_count = %d, want 9", signCount)
	}
	if !userVerified {
		t.Error("user_verified was cleared by a UP-only login (uvInitialized must be monotone)")
	}
	if lastUsed == nil {
		t.Error("last_used_at not set")
	}
}

// 026d §8 #9/#5 and §7.8: a successful login emits `authenticated`; a
// non-increasing counter emits `clone_warning` and still succeeds (never blocks).
func TestTouchCredentialAuditsAndCloneWarning(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	credID := []byte("audit-cred")

	c := sampleCredential(credID)
	c.Authenticator.SignCount = 5
	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", c, 0); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}

	// Authenticated login advances the counter: no clone warning.
	c.Authenticator.SignCount = 6
	if err := e.store.TouchCredential(ctx, e.tenant, rpID, "alice", c, []string{"webauthn", "hwk"}, 2, true); err != nil {
		t.Fatalf("TouchCredential: %v", err)
	}

	countAction := func(action string) int {
		var n int
		if err := e.owner.QueryRow(ctx,
			`SELECT count(*) FROM audit.audit_log WHERE tenant_id = $1 AND action = $2`,
			e.tenant.ID, action).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", action, err)
		}
		return n
	}
	if n := countAction("authn.webauthn.authenticated"); n != 1 {
		t.Errorf("authenticated audit rows = %d, want 1", n)
	}
	if n := countAction("authn.webauthn.clone_warning"); n != 0 {
		t.Errorf("clone_warning rows = %d, want 0 after a counter increase", n)
	}

	// A non-increasing counter signals a clone; the login still succeeds.
	c.Authenticator.SignCount = 6
	if err := e.store.TouchCredential(ctx, e.tenant, rpID, "alice", c, []string{"webauthn", "hwk"}, 2, false); err != nil {
		t.Fatalf("TouchCredential (non-increase): %v", err)
	}
	if n := countAction("authn.webauthn.clone_warning"); n != 1 {
		t.Errorf("clone_warning rows = %d, want 1 after a non-increase", n)
	}
	if n := countAction("authn.webauthn.authenticated"); n != 2 {
		t.Errorf("authenticated rows = %d, want 2 (both logins recorded)", n)
	}
}

// 026d §8 #10 and §7.8: the audit rows carry exactly the documented fields and
// none of the forbidden secrets (no key/challenge/handle bytes).
func TestAuditTaxonomyExactFields(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	credID := []byte("taxonomy-cred")

	c := sampleCredential(credID)
	c.Authenticator.SignCount = 5
	rowID, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", c, 0)
	if err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	// authenticated + clone_warning (non-increase).
	if err := e.store.TouchCredential(ctx, e.tenant, rpID, "alice", c, []string{"webauthn", "hwk"}, 2, true); err != nil {
		t.Fatalf("TouchCredential: %v", err)
	}
	// removed (with remaining).
	if _, _, err := e.store.RemoveCredential(ctx, e.tenant, rpID, "alice", rowID); err != nil {
		t.Fatalf("RemoveCredential: %v", err)
	}

	payloadOf := func(action string) map[string]any {
		var raw []byte
		if err := e.owner.QueryRow(ctx,
			`SELECT payload FROM audit.audit_log WHERE tenant_id = $1 AND action = $2 ORDER BY occurred_at DESC LIMIT 1`,
			e.tenant.ID, action).Scan(&raw); err != nil {
			t.Fatalf("read %s payload: %v", action, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("decode %s payload: %v", action, err)
		}
		return m
	}

	auth := payloadOf("authn.webauthn.authenticated")
	if auth["credential_id"] != rowID {
		t.Errorf("authenticated credential_id = %v, want %q", auth["credential_id"], rowID)
	}
	if auth["aal"] != float64(2) {
		t.Errorf("authenticated aal = %v, want 2", auth["aal"])
	}
	if auth["discoverable"] != true {
		t.Errorf("authenticated discoverable = %v, want true", auth["discoverable"])
	}

	removed := payloadOf("authn.webauthn.removed")
	if removed["credential_id"] != rowID {
		t.Errorf("removed credential_id = %v, want %q", removed["credential_id"], rowID)
	}
	if removed["remaining"] != float64(0) {
		t.Errorf("removed remaining = %v, want 0", removed["remaining"])
	}

	// No forbidden secret material (credential key / handle bytes) in any payload.
	for _, action := range []string{"authn.webauthn.authenticated", "authn.webauthn.removed"} {
		m := payloadOf(action)
		for _, forbidden := range []string{"public_key", "challenge", "handle", "secret"} {
			if _, ok := m[forbidden]; ok {
				t.Errorf("%s payload leaks forbidden field %q", action, forbidden)
			}
		}
	}
}

// 026d §8 #10 and §7.8: a rejected registration writes registration_failed.
func TestRegistrationFailedAudit(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	if err := e.store.RecordRegistrationFailed(ctx, e.tenant, "alice", "verification_failed"); err != nil {
		t.Fatalf("RecordRegistrationFailed: %v", err)
	}
	var action string
	if err := e.owner.QueryRow(ctx,
		`SELECT action FROM audit.audit_log WHERE tenant_id = $1 ORDER BY occurred_at DESC LIMIT 1`,
		e.tenant.ID).Scan(&action); err != nil {
		t.Fatalf("read audit action: %v", err)
	}
	if action != "authn.webauthn.registration_failed" {
		t.Errorf("audit action = %q, want authn.webauthn.registration_failed", action)
	}
}

// 026d §8 #4: the credential cap is enforced under the insert tx.
func TestCredentialLimitEnforced(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	for i, id := range []string{"cred-1", "cred-2"} {
		if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte(id)), 2); err != nil {
			t.Fatalf("SaveCredential %d: %v", i, err)
		}
	}
	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("cred-3")), 2); !errors.Is(err, ErrCredentialLimit) {
		t.Fatalf("third SaveCredential err = %v, want ErrCredentialLimit", err)
	}
}

// 026b §8 #10/#11/#12: ceremony single-use, RP-ID binding, reaper (system pool).
func TestCeremonyLifecycle(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"
	challenge := []byte("challenge-abc")

	if _, err := e.store.PutCeremony(ctx, e.tenant, Ceremony{
		RPID: rpID, Subject: "alice", Kind: ceremonyRegistration,
		Challenge: challenge, SessionData: []byte("session-data"),
	}); err != nil {
		t.Fatalf("PutCeremony: %v", err)
	}

	// Wrong RP ID cannot consume it (D3).
	if _, err := e.store.TakeCeremony(ctx, e.tenant, "other.example.com", ceremonyRegistration, challenge); !errors.Is(err, ErrNoCeremony) {
		t.Fatalf("wrong-RP TakeCeremony err = %v, want ErrNoCeremony", err)
	}

	got, err := e.store.TakeCeremony(ctx, e.tenant, rpID, ceremonyRegistration, challenge)
	if err != nil {
		t.Fatalf("TakeCeremony: %v", err)
	}
	if string(got.SessionData) != "session-data" || got.Subject != "alice" {
		t.Errorf("ceremony = %+v", got)
	}

	// Single-use: a second take misses.
	if _, err := e.store.TakeCeremony(ctx, e.tenant, rpID, ceremonyRegistration, challenge); !errors.Is(err, ErrNoCeremony) {
		t.Fatalf("second TakeCeremony err = %v, want ErrNoCeremony", err)
	}

	// Expired row survives the reaper only until it expires.
	fresh := []byte("challenge-fresh")
	expired := []byte("challenge-expired")
	if _, err := e.store.PutCeremony(ctx, e.tenant, Ceremony{
		RPID: rpID, Subject: "alice", Kind: ceremonyAuthentication, Challenge: fresh, SessionData: []byte("sd"),
	}); err != nil {
		t.Fatalf("PutCeremony fresh: %v", err)
	}
	if _, err := e.store.PutCeremony(ctx, e.tenant, Ceremony{
		RPID: rpID, Subject: "alice", Kind: ceremonyAuthentication, Challenge: expired, SessionData: []byte("sd"),
	}); err != nil {
		t.Fatalf("PutCeremony expired: %v", err)
	}
	if _, err := e.sysP.Exec(ctx,
		`UPDATE authn.webauthn_ceremonies SET expires_at = now() - interval '1 minute' WHERE tenant_id = $1 AND challenge = $2`,
		e.tenant.ID, expired); err != nil {
		t.Fatalf("age ceremony: %v", err)
	}

	// Reaper runs on the system_batch pool (critic #2) — proving its grant.
	reaper := NewPasskeyStore(e.sysP, nil, nil)
	n, err := reaper.ReapCeremonies(ctx, e.tenant)
	if err != nil {
		t.Fatalf("ReapCeremonies: %v", err)
	}
	if n != 1 {
		t.Errorf("reaped %d rows, want 1", n)
	}
	if _, err := reaper.TakeCeremony(ctx, e.tenant, rpID, ceremonyAuthentication, fresh); err != nil {
		t.Errorf("fresh ceremony reaped: %v", err)
	}
}

// 026b §8 #13: RemoveCredential is idempotent and reports remaining.
func TestRemoveCredential(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	first, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("cred-a")), 0)
	if err != nil {
		t.Fatalf("SaveCredential a: %v", err)
	}
	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("cred-b")), 0); err != nil {
		t.Fatalf("SaveCredential b: %v", err)
	}

	existed, remaining, err := e.store.RemoveCredential(ctx, e.tenant, rpID, "alice", first)
	if err != nil {
		t.Fatalf("RemoveCredential: %v", err)
	}
	if !existed || remaining != 1 {
		t.Errorf("RemoveCredential = (%v, %d), want (true, 1)", existed, remaining)
	}
	existed, remaining, err = e.store.RemoveCredential(ctx, e.tenant, rpID, "alice", first)
	if err != nil {
		t.Fatalf("RemoveCredential again: %v", err)
	}
	if existed || remaining != 1 {
		t.Errorf("second RemoveCredential = (%v, %d), want (false, 1)", existed, remaining)
	}
}

// 026b §8 #15: the contract reader lists a subject's credentials only.
func TestPasskeyReader(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential([]byte("cred-alice")), 0); err != nil {
		t.Fatalf("SaveCredential alice: %v", err)
	}
	if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "bob", sampleCredential([]byte("cred-bob")), 0); err != nil {
		t.Fatalf("SaveCredential bob: %v", err)
	}

	creds, err := e.store.ListCredentials(ctx, e.tenant, "alice")
	if err != nil {
		t.Fatalf("ListCredentials: %v", err)
	}
	if len(creds) != 1 || creds[0].Subject != "alice" {
		t.Fatalf("ListCredentials = %+v, want one alice credential", creds)
	}
	if creds[0].AAGUID != "deadbeef-0000-0000-0000-000000000001" {
		t.Errorf("AAGUID = %q", creds[0].AAGUID)
	}
	if creds[0].RPID != rpID {
		t.Errorf("RPID = %q, want %q", creds[0].RPID, rpID)
	}
	if len(creds[0].Transports) != 2 {
		t.Errorf("transports = %v", creds[0].Transports)
	}

	n, err := e.store.CountCredentials(ctx, e.tenant, "alice")
	if err != nil {
		t.Fatalf("CountCredentials: %v", err)
	}
	if n != 1 {
		t.Errorf("CountCredentials = %d, want 1", n)
	}
}

// 026b §8 #2: RLS denies cross-tenant access even on the tenant_app pool.
func TestRLSIsolation(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	other := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM authn.webauthn_credentials WHERE tenant_id = $1`,
			`DELETE FROM authn.webauthn_users WHERE tenant_id = $1`,
		} {
			_, _ = e.sysP.Exec(ctx, q, other.ID)
		}
	})
	rpA := e.tenant.ID + ".id.example.com"
	rpB := other.ID + ".id.example.com"

	if _, err := e.store.SaveCredential(ctx, e.tenant, rpA, "alice", sampleCredential([]byte("cred-rls")), 0); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}

	// Tenant B (its own tx) cannot see tenant A's credential by id.
	if _, _, err := e.store.CredentialByID(ctx, other, rpB, []byte("cred-rls")); !errors.Is(err, ErrNoCredential) {
		t.Errorf("cross-tenant read err = %v, want ErrNoCredential", err)
	}
	// Tenant B's save of the same credential id under its own RP is allowed
	// (uniqueness is per tenant+rp), proving the rows are distinct.
	if _, err := e.store.SaveCredential(ctx, other, rpB, "carol", sampleCredential([]byte("cred-rls")), 0); err != nil {
		t.Errorf("tenant B save: %v", err)
	}

	// An explicit cross-tenant insert on the tenant pool is denied by the RLS
	// WITH CHECK (mismatched tenant_id).
	txB, err := tenancy.Begin(ctx, e.tenantP, other)
	if err != nil {
		t.Fatalf("begin tenant B: %v", err)
	}
	_, err = txB.Exec(ctx, `
INSERT INTO authn.webauthn_users (tenant_id, region, id, rp_id, subject, handle)
VALUES ($1, 'local', $2, $3, 'evil', '\x00')`, e.tenant.ID, uuid.NewString(), rpA)
	_ = txB.Rollback(ctx)
	if err == nil {
		t.Error("cross-tenant INSERT accepted by RLS")
	}
}

// 026b §8 #16: concurrent writes for one tenant are race-free.
func TestConcurrentStoreWrites(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()
	rpID := e.tenant.ID + ".id.example.com"

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			credID := []byte{byte('a' + i)}
			if _, err := e.store.SaveCredential(ctx, e.tenant, rpID, "alice", sampleCredential(credID), 0); err != nil {
				errs[i] = err
				return
			}
			c := sampleCredential(credID)
			c.Authenticator.SignCount = uint32(i + 1)
			errs[i] = e.store.TouchCredential(ctx, e.tenant, rpID, "alice", c, []string{"webauthn", "hwk"}, 1, false)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("goroutine %d: %v", i, err)
		}
	}
	n2, err := e.store.CountCredentials(ctx, e.tenant, "alice")
	if err != nil {
		t.Fatalf("CountCredentials: %v", err)
	}
	if n2 != n {
		t.Errorf("count = %d, want %d", n2, n)
	}
}

// T4 (034b §4): RecordAuthenticationFailed appends exactly one
// authn.webauthn.authentication_failed row per assertion failure — entity is
// the CEREMONY id (the forensics join back), actor is the subject or "system"
// when a discoverable login has not resolved one yet, and the payload carries
// {reason} only.
func TestRecordAuthenticationFailed(t *testing.T) {
	e := newWAEnv(t)
	ctx := context.Background()

	if err := e.store.RecordAuthenticationFailed(ctx, e.tenant, "ceremony-42", "alice", "verification_failed"); err != nil {
		t.Fatalf("RecordAuthenticationFailed: %v", err)
	}
	if err := e.store.RecordAuthenticationFailed(ctx, e.tenant, "ceremony-43", "", "verification_failed"); err != nil {
		t.Fatalf("RecordAuthenticationFailed (unknown subject): %v", err)
	}

	rowsFor := func(ceremony string) int {
		t.Helper()
		var n int
		if err := e.owner.QueryRow(ctx,
			`SELECT count(*) FROM audit.audit_log
			 WHERE tenant_id = $1 AND action = $2 AND subject = $3`,
			e.tenant.ID, "authn.webauthn.authentication_failed", ceremony).Scan(&n); err != nil {
			t.Fatalf("count %s rows: %v", ceremony, err)
		}
		return n
	}
	if n := rowsFor("ceremony-42"); n != 1 {
		t.Fatalf("rows for ceremony-42 = %d, want 1", n)
	}
	var actor string
	var raw []byte
	if err := e.owner.QueryRow(ctx,
		`SELECT actor, payload FROM audit.audit_log
		 WHERE tenant_id = $1 AND action = $2 AND subject = $3`,
		e.tenant.ID, "authn.webauthn.authentication_failed", "ceremony-42").Scan(&actor, &raw); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if actor != "alice" {
		t.Errorf("actor = %q, want alice (the resolved subject)", actor)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if len(payload) != 1 || payload["reason"] != "verification_failed" {
		t.Errorf("payload = %v, want {reason: verification_failed} only", payload)
	}
	if _, has := payload["outcome"]; has {
		t.Error("outcome present — the row derives (failed → Failed)")
	}

	if n := rowsFor("ceremony-43"); n != 1 {
		t.Fatalf("rows for ceremony-43 = %d, want 1", n)
	}
	if err := e.owner.QueryRow(ctx,
		`SELECT actor FROM audit.audit_log
		 WHERE tenant_id = $1 AND action = $2 AND subject = $3`,
		e.tenant.ID, "authn.webauthn.authentication_failed", "ceremony-43").Scan(&actor); err != nil {
		t.Fatalf("read unknown-subject row: %v", err)
	}
	if actor != "system" {
		t.Errorf("actor = %q, want \"system\" (subject unknown at loginFinish)", actor)
	}
}
