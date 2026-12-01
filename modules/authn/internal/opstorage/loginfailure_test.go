//go:build integration

// 034b §4 T1/T2/T5 — the sign-in failure seams (§3.1) against the real
// Postgres: the attempt patch, the audit row and the paired fact row in ONE
// transaction (T1); RecordLoginFailure touching no attempt column while the
// actor resolves from the row's own subject (T2); and §3.2's taxonomy as a
// data test — the full action→outcome table plus the login family executed
// against the real writers (T5).
package opstorage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// errInjected is the fault the injected seams return (T1); the panic variant
// unwinds through the caller's tx so its deferred Rollback runs (T2).
var errInjected = errors.New("lf: injected seam failure")

// lfFaultAudit is an auditcontract.AuditRecorder that always fails.
type lfFaultAudit struct{ err error }

func (f lfFaultAudit) RecordAudit(context.Context, pgx.Tx, auditcontract.Entry) error {
	return f.err
}

// lfFaultOutbox is an EventAppender that fails, or panics when asked.
type lfFaultOutbox struct {
	err     error
	panicky bool
}

func (f lfFaultOutbox) Append(context.Context, pgx.Tx, evbus.Event) error {
	if f.panicky {
		panic("lf: injected outbox panic")
	}
	return f.err
}

// lfEnv is the failure-seam harness: the bare signinEnv (tenant + SPA client)
// plus a Storage wired for BOTH seams and three fault-injected twins over the
// same pools, plus the owner pool for audit/fact reads.
type lfEnv struct {
	*signinEnv
	owner         *pgxpool.Pool
	stOut         *Storage // real audit + real authn.outbox
	stFailAudit   *Storage
	stFailOutbox  *Storage
	stPanicOutbox *Storage
}

func newLFEnv(t *testing.T) *lfEnv {
	t.Helper()
	base := newSigninEnv(t)
	ctx := context.Background()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
	}
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	t.Cleanup(func() { owner.Close() })

	tenantPool := base.st.deps.Pool
	audit := auditstore.NewStore(tenantPool)
	fact := outbox.NewStore(base.sysPool)
	mk := func(a auditcontract.AuditRecorder, o EventAppender) *Storage {
		return New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
			Deps{Pool: tenantPool, Audit: a, Log: noopLogger(), Outbox: o,
				Sessions: session.New(tenantPool, audit, nil, nil, nil)})
	}
	e := &lfEnv{
		signinEnv:     base,
		owner:         owner,
		stOut:         mk(audit, fact),
		stFailAudit:   mk(lfFaultAudit{err: errInjected}, fact),
		stFailOutbox:  mk(audit, lfFaultOutbox{err: errInjected}),
		stPanicOutbox: mk(audit, lfFaultOutbox{panicky: true}),
	}
	t.Cleanup(func() {
		// children first — a leftover pending fact row would reach a later relay
		if _, err := base.sysPool.Exec(ctx, `DELETE FROM authn.outbox WHERE tenant_id = $1`, base.tenantID); err != nil {
			t.Logf("cleanup authn.outbox: %v", err)
		}
		if _, err := base.sysPool.Exec(ctx, `DELETE FROM authn.sessions WHERE tenant_id = $1`, base.tenantID); err != nil {
			t.Logf("cleanup authn.sessions: %v", err)
		}
	})
	return e
}

// lfAuditRow is one audit row as the test reads it (owner pool — audit_log
// carries no RLS; tenant_app holds INSERT only).
type lfAuditRow struct {
	id      string
	actor   string
	payload map[string]any
}

// auditRows returns every row for action, optionally filtered by the row's
// entity (audit_log.subject = Entry.Entity); entity "" reads all of them.
func (e *lfEnv) auditRows(t *testing.T, action, entity string) []lfAuditRow {
	t.Helper()
	q := `SELECT id::text, actor, payload FROM audit.audit_log
	      WHERE tenant_id = $1 AND action = $2`
	args := []any{e.tenantID, action}
	if entity != "" {
		q += ` AND subject = $3`
		args = append(args, entity)
	}
	q += ` ORDER BY occurred_at, id`
	rows, err := e.owner.Query(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("read audit %s: %v", action, err)
	}
	defer rows.Close()
	var out []lfAuditRow
	for rows.Next() {
		var r lfAuditRow
		var raw []byte
		if err := rows.Scan(&r.id, &r.actor, &raw); err != nil {
			t.Fatalf("scan audit %s: %v", action, err)
		}
		if err := json.Unmarshal(raw, &r.payload); err != nil {
			t.Fatalf("decode audit %s payload: %v", action, err)
		}
		out = append(out, r)
	}
	return out
}

// assertPaired proves SH-D2 (034 §3): the audit row's id IS the fact row's
// event_id, and the fact carries the expected subject.
func (e *lfEnv) assertPaired(t *testing.T, row lfAuditRow, wantSubject string) {
	t.Helper()
	var factSubject string
	var factPayload []byte
	if err := e.owner.QueryRow(context.Background(),
		`SELECT subject, payload FROM authn.outbox WHERE tenant_id = $1 AND event_id = $2`,
		e.tenantID, row.id).Scan(&factSubject, &factPayload); err != nil {
		t.Fatalf("paired fact row for event %s: %v", row.id, err)
	}
	if factSubject != wantSubject {
		t.Errorf("fact subject = %q, want %q", factSubject, wantSubject)
	}
	_ = factPayload
}

// outboxCount counts this tenant's pending fact rows (pairing deltas).
func (e *lfEnv) outboxCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM authn.outbox WHERE tenant_id = $1`, e.tenantID).Scan(&n); err != nil {
		t.Fatalf("count authn.outbox: %v", err)
	}
	return n
}

// signInState reads the row through the store (RLS context included).
func (e *lfEnv) signInState(t *testing.T, id string) (attempts int, last string) {
	t.Helper()
	st, err := e.st.SignInState(e.ctx, e.tenant, id)
	if err != nil {
		t.Fatalf("SignInState %s: %v", id, err)
	}
	return st.Attempts, st.LastError
}

// T1 (034b §4): FailSignInAttempt writes the attempt patch, the
// authn.login.failed row and the paired authn.v1.login.failed fact in ONE
// transaction; identifier_fp is present with a fingerprint and its key is
// omitted for "" (Q-B9=a); and a fault on the audit OR the outbox insert
// rolls the whole transaction back — patch, audit row and fact row alike.
func TestFailSignInAttemptSingleTx(t *testing.T) {
	e := newLFEnv(t)

	// — happy path with a fingerprint.
	id := e.seedRow(t, `identifier, method`, "alice@acme.test", "password")
	if err := e.stOut.FailSignInAttempt(e.ctx, e.tenant, id, "invalid_credentials", 1, "fp0123456789ab"); err != nil {
		t.Fatalf("FailSignInAttempt: %v", err)
	}
	rows := e.auditRows(t, "authn.login.failed", id)
	if len(rows) != 1 {
		t.Fatalf("login.failed rows = %d, want 1", len(rows))
	}
	if attempts, last := e.signInState(t, id); attempts != 1 || last != "invalid_credentials" {
		t.Errorf("row state = attempts %d, last_error_code %q; want 1, invalid_credentials", attempts, last)
	}
	p := rows[0].payload
	if p["reason"] != "invalid_credentials" {
		t.Errorf("reason = %v, want invalid_credentials", p["reason"])
	}
	if n, ok := p["attempts"].(float64); !ok || int(n) != 1 {
		t.Errorf("attempts = %v, want 1", p["attempts"])
	}
	if p["identifier_fp"] != "fp0123456789ab" {
		t.Errorf("identifier_fp = %v, want fp0123456789ab", p["identifier_fp"])
	}
	// §3.2: the new pair derives — it never carries the override.
	if _, has := p["outcome"]; has {
		t.Errorf("outcome = %v present: authn.login.failed must derive (failed → Failed), not override", p["outcome"])
	}
	// The subject is unresolved at the credential step — the actor degrades to "system".
	if rows[0].actor != "system" {
		t.Errorf("actor = %q, want \"system\" (no subject yet)", rows[0].actor)
	}
	e.assertPaired(t, rows[0], outbox.SubjectLoginFailed)

	// — "" omits identifier_fp (Q-B9=a) and bumps the count again.
	if err := e.stOut.FailSignInAttempt(e.ctx, e.tenant, id, "invalid_credentials", 2, ""); err != nil {
		t.Fatalf("FailSignInAttempt #2: %v", err)
	}
	rows = e.auditRows(t, "authn.login.failed", id)
	if len(rows) != 2 {
		t.Fatalf("login.failed rows after the 2nd call = %d, want 2", len(rows))
	}
	if _, has := rows[1].payload["identifier_fp"]; has {
		t.Error("identifier_fp present for the empty fingerprint (Q-B9=a: the key is omitted)")
	}
	if attempts, _ := e.signInState(t, id); attempts != 2 {
		t.Errorf("attempts = %d, want 2", attempts)
	}

	// — audit-insert fault: the patch rolls back with everything else.
	id2 := e.seedRow(t, `identifier, method`, "bob@acme.test", "password")
	before := e.outboxCount(t)
	if err := e.stFailAudit.FailSignInAttempt(e.ctx, e.tenant, id2, "invalid_credentials", 7, "fp0123456789ab"); !errors.Is(err, errInjected) {
		t.Fatalf("FailSignInAttempt (audit fault) err = %v, want errInjected", err)
	}
	if attempts, _ := e.signInState(t, id2); attempts != 0 {
		t.Errorf("attempts = %d after the audit fault, want 0 (rolled back)", attempts)
	}
	if n := len(e.auditRows(t, "authn.login.failed", id2)); n != 0 {
		t.Errorf("audit rows survived the audit fault: %d", n)
	}
	if n := e.outboxCount(t); n != before {
		t.Errorf("outbox rows = %d after the audit fault, want %d", n, before)
	}

	// — outbox fault: the same rollback covers the audit row and the patch too
	// (one tx — the audit row is written first, the fact append last).
	id3 := e.seedRow(t, `identifier, method`, "carol@acme.test", "password")
	if err := e.stFailOutbox.FailSignInAttempt(e.ctx, e.tenant, id3, "invalid_credentials", 5, "fp0123456789ab"); !errors.Is(err, errInjected) {
		t.Fatalf("FailSignInAttempt (outbox fault) err = %v, want errInjected", err)
	}
	if attempts, _ := e.signInState(t, id3); attempts != 0 {
		t.Errorf("attempts = %d after the outbox fault, want 0 (rolled back)", attempts)
	}
	if n := len(e.auditRows(t, "authn.login.failed", id3)); n != 0 {
		t.Errorf("audit rows survived the outbox fault: %d", n)
	}
	if n := e.outboxCount(t); n != before {
		t.Errorf("outbox rows = %d after the outbox fault, want %d", n, before)
	}
}

// T2 (034b §4): RecordLoginFailure writes ONLY the audit row + its paired
// fact — the attempt columns (F3's post-429 audit) stay exactly as the handler
// left them — the actor resolves from the row's own in-tx subject, and a
// panic between the writes and the commit leaves NEITHER row.
func TestRecordLoginFailureLeavesAttemptsAlone(t *testing.T) {
	e := newLFEnv(t)

	// Preset the state a real limiter denial finds.
	id := e.seedRow(t, `subject, identifier, method`, "user-lf", "carol@acme.test", "password")
	attempts, last := 3, "invalid_credentials"
	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id,
		SignInStep{Attempts: &attempts, LastError: &last}); err != nil {
		t.Fatalf("UpdateSignIn preset: %v", err)
	}
	if err := e.stOut.RecordLoginFailure(e.ctx, e.tenant, id, "rate_limited", "fp0123456789ab"); err != nil {
		t.Fatalf("RecordLoginFailure: %v", err)
	}
	if got, gotLast := e.signInState(t, id); got != 3 || gotLast != "invalid_credentials" {
		t.Errorf("row state = attempts %d, last_error_code %q; want 3, invalid_credentials (untouched)", got, gotLast)
	}
	rows := e.auditRows(t, "authn.login.failed", id)
	if len(rows) != 1 {
		t.Fatalf("login.failed rows = %d, want 1", len(rows))
	}
	p := rows[0].payload
	if p["reason"] != "rate_limited" {
		t.Errorf("reason = %v, want rate_limited", p["reason"])
	}
	if p["identifier_fp"] != "fp0123456789ab" {
		t.Errorf("identifier_fp = %v, want fp0123456789ab", p["identifier_fp"])
	}
	if _, has := p["attempts"]; has {
		t.Errorf("attempts = %v present: RecordLoginFailure writes no attempt column", p["attempts"])
	}
	if _, has := p["outcome"]; has {
		t.Errorf("outcome present on authn.login.failed: the row derives (failed → Failed)")
	}
	if rows[0].actor != "user-lf" {
		t.Errorf("actor = %q, want \"user-lf\" (the row's own subject, R5-9)", rows[0].actor)
	}
	e.assertPaired(t, rows[0], outbox.SubjectLoginFailed)

	// "" omits identifier_fp here too (Q-B9=a).
	if err := e.stOut.RecordLoginFailure(e.ctx, e.tenant, id, "rate_limited", ""); err != nil {
		t.Fatalf("RecordLoginFailure #2: %v", err)
	}
	rows = e.auditRows(t, "authn.login.failed", id)
	if len(rows) != 2 {
		t.Fatalf("login.failed rows after the 2nd call = %d, want 2", len(rows))
	}
	if _, has := rows[1].payload["identifier_fp"]; has {
		t.Error("identifier_fp present for the empty fingerprint (Q-B9=a)")
	}

	// — a panic between the writes and the commit leaves NEITHER row: the fact
	// append panics after the audit insert, the deferred Rollback unwinds.
	id2 := e.seedRow(t, `subject, identifier, method`, "user-lf", "dave@acme.test", "password")
	attempts2, last2 := 4, "rate_limited"
	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id2,
		SignInStep{Attempts: &attempts2, LastError: &last2}); err != nil {
		t.Fatalf("UpdateSignIn preset #2: %v", err)
	}
	auditBefore := len(e.auditRows(t, "authn.login.failed", id2))
	outBefore := e.outboxCount(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected the injected outbox panic to surface")
			}
		}()
		_ = e.stPanicOutbox.RecordLoginFailure(e.ctx, e.tenant, id2, "rate_limited", "fp0123456789ab")
	}()
	if n := len(e.auditRows(t, "authn.login.failed", id2)); n != auditBefore {
		t.Errorf("audit rows = %d after the panic, want %d (rolled back)", n, auditBefore)
	}
	if n := e.outboxCount(t); n != outBefore {
		t.Errorf("outbox rows = %d after the panic, want %d (rolled back)", n, outBefore)
	}
	if got, _ := e.signInState(t, id2); got != 4 {
		t.Errorf("attempts = %d after the panic, want 4 (untouched)", got)
	}
}

// lfTaxonomy is 034b §3.2 as data: every audit action → the outcome 025 §4's
// S1 rule derives from the action's last segment → the outcome this design
// demands. `override` flags the rows that must carry payload.outcome because
// the derivation is wrong for them — exactly the three ⚠️ rows (Q-B10=a).
var lfTaxonomy = []struct {
	action   string
	s1       string // outcome the last-segment rule derives
	expected string // outcome the design demands
	override bool   // payload.outcome must be present and win
}{
	// session
	{"authn.session.created", "Success", "Success", false},
	{"authn.session.ended", "Success", "Success", false},
	{"authn.session.revoked", "Success", "Success", false},
	{"authn.session.logout", "Success", "Success", false},
	{"authn.session.step_up", "Success", "Success", false},
	{"authn.session.create_failed", "Failed", "Failed", false},
	{"authn.session.revoke_denied", "Denied", "Denied", false},
	// token
	{"authn.token.issued", "Success", "Success", false},
	{"authn.token.revoked", "Success", "Success", false},
	{"authn.token.refresh_rotated", "Success", "Success", false},
	{"authn.token.policy_clamped", "Success", "Success", false},
	{"authn.token.reuse_detected", "Denied", "Denied", false},
	// grant / consent / client
	{"authn.grant.revoked", "Success", "Success", false},
	{"authn.consent.denied", "Denied", "Denied", false},
	{"authn.client.auth_failed", "Failed", "Failed", false},
	// logout fan-out (034a E7–E9)
	{"authn.logout.delivered", "Success", "Success", false},
	{"authn.logout.skipped", "Success", "Success", false},
	{"authn.logout.delivery_failed", "Failed", "Failed", false},
	// mfa (032d)
	{"authn.mfa.enrolled", "Success", "Success", false},
	{"authn.mfa.verified", "Success", "Success", false},
	{"authn.mfa.removed", "Success", "Success", false},
	{"authn.mfa.backup_codes_issued", "Success", "Success", false},
	{"authn.mfa.remember_device_issued", "Success", "Success", false},
	{"authn.mfa.remember_device_used", "Success", "Success", false},
	// webauthn (026d + the new F5 row)
	{"authn.webauthn.registered", "Success", "Success", false},
	{"authn.webauthn.authenticated", "Success", "Success", false},
	{"authn.webauthn.removed", "Success", "Success", false},
	{"authn.webauthn.renamed", "Success", "Success", false},
	{"authn.webauthn.registration_failed", "Failed", "Failed", false},
	{"authn.webauthn.clone_warning", "Success", "Success", false},
	{"authn.webauthn.authentication_failed", "Failed", "Failed", false},
	// saml (031)
	{"authn.saml.login_succeeded", "Success", "Success", false},
	{"authn.saml.algorithm_opt_in", "Success", "Success", false},
	{"authn.saml.idp_config_changed", "Success", "Success", false},
	{"authn.saml.login_failed", "Failed", "Failed", false},
	{"authn.saml.idp_initiated_denied", "Denied", "Denied", false},
	{"authn.saml.relay_state_replayed", "Success", "Denied", true}, // ⚠️ Q-B10=a
	// recovery (032eb + the new F7 row)
	{"authn.recovery.code_issued", "Success", "Success", false},
	{"authn.recovery.reset", "Success", "Success", false},
	{"authn.recovery.revoked_all", "Success", "Success", false},
	{"authn.recovery.code_rejected", "Failed", "Failed", false},
	{"authn.recovery.reset_abandoned", "Success", "Success", false},
	{"authn.recovery.requested", "Success", "Failure", true},    // ⚠️ Q-B10=a (miss path)
	{"authn.recovery.rate_limited", "Success", "Failure", true}, // ⚠️ Q-B3=A, created with it
	// account (032ec)
	{"authn.account.identifier_added", "Success", "Success", false},
	{"authn.account.identifier_applied", "Success", "Success", false},
	{"authn.account.password_changed", "Success", "Success", false},
	// login (034b)
	{"authn.login.succeeded", "Success", "Success", false},
	{"authn.login.failed", "Failed", "Failed", false},
}

// T5a (034b §4): the taxonomy table's invariants — no duplicate action, every
// non-override row is S1-compliant, and exactly the three ⚠️ rows override.
func TestTaxonomyTableData(t *testing.T) {
	seen := map[string]bool{}
	var overrides []string
	for _, r := range lfTaxonomy {
		if seen[r.action] {
			t.Errorf("duplicate action %q in the §3.2 table", r.action)
		}
		seen[r.action] = true
		if r.override {
			overrides = append(overrides, r.action)
			if r.s1 == r.expected {
				t.Errorf("%s flagged override but S1 already derives %s", r.action, r.expected)
			}
			continue
		}
		if r.s1 != r.expected {
			t.Errorf("%s: S1 derives %s, design expects %s — flag it as an override row or fix the action", r.action, r.s1, r.expected)
		}
	}
	want := map[string]bool{
		"authn.saml.relay_state_replayed": true,
		"authn.recovery.requested":        true,
		"authn.recovery.rate_limited":     true,
	}
	if len(overrides) != len(want) {
		t.Errorf("override rows = %v, want exactly the three ⚠️ rows", overrides)
	}
	for _, a := range overrides {
		if !want[a] {
			t.Errorf("%s carries an unexpected override (Q-B10=a names exactly three rows)", a)
		}
	}
}

// T5b (034b §4): the login family executed against the real writers — both new
// rows carry NO payload.outcome (S1 already derives Success/Failed), and the
// success row lands paired on its fact.
func TestLoginFamilyTaxonomyExecuted(t *testing.T) {
	e := newLFEnv(t)
	ctx := e.ctx

	// login.succeeded via the one funnel (§3.1).
	id := e.seedRow(t, `subject, identifier, method`, "user-9", "alice@acme.test", "password")
	sess := session.SessionInput{Device: contract.DeviceInfo{
		Family: "Chrome", OS: "macOS", DeviceType: "desktop", Browser: "Chrome"}}
	if _, err := e.stOut.SetAuthRequestAuthorized(ctx, e.tenant, id, "user-9",
		[]string{"pwd"}, "urn:asmita:aal1", 1, time.Now().UTC(), sess); err != nil {
		t.Fatalf("SetAuthRequestAuthorized: %v", err)
	}
	succ := e.auditRows(t, "authn.login.succeeded", "")
	if len(succ) != 1 {
		t.Fatalf("login.succeeded rows = %d, want 1", len(succ))
	}
	p := succ[0].payload
	if _, has := p["outcome"]; has {
		t.Errorf("outcome present on authn.login.succeeded: the row derives (succeeded → Success)")
	}
	if p["client_id"] != "signin-spa" {
		t.Errorf("client_id = %v, want signin-spa", p["client_id"])
	}
	if n, ok := p["aal"].(float64); !ok || int(n) != 1 {
		t.Errorf("aal = %v, want 1", p["aal"])
	}
	if p["acr"] != "urn:asmita:aal1" {
		t.Errorf("acr = %v, want urn:asmita:aal1", p["acr"])
	}
	if amr, _ := p["amr"].([]any); len(amr) != 1 || amr[0] != "pwd" {
		t.Errorf("amr = %v, want [pwd]", p["amr"])
	}
	if succ[0].actor != "user-9" {
		t.Errorf("actor = %q, want user-9", succ[0].actor)
	}
	e.assertPaired(t, succ[0], outbox.SubjectLoginSucceeded)

	// login.failed via both seams (reasons differ; neither overrides).
	id2 := e.seedRow(t, `subject, identifier, method`, "user-9", "eve@acme.test", "password")
	if err := e.stOut.FailSignInAttempt(ctx, e.tenant, id2, "invalid_credentials", 1, "fp0123456789ab"); err != nil {
		t.Fatalf("FailSignInAttempt: %v", err)
	}
	if err := e.stOut.RecordLoginFailure(ctx, e.tenant, id2, "rate_limited", "fp0123456789ab"); err != nil {
		t.Fatalf("RecordLoginFailure: %v", err)
	}
	rows := e.auditRows(t, "authn.login.failed", id2)
	if len(rows) != 2 {
		t.Fatalf("login.failed rows = %d, want 2", len(rows))
	}
	for i, r := range rows {
		if _, has := r.payload["outcome"]; has {
			t.Errorf("row %d: outcome present — authn.login.failed derives (failed → Failed)", i)
		}
	}
}
