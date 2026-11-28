//go:build integration

package session

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
)

func envOr(k, dflt string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return dflt
}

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

type fixtures struct {
	tenantPool *pgxpool.Pool
	sys        *pgxpool.Pool
	owner      *pgxpool.Pool
	store      *Store
}

func newFixtures(t *testing.T) *fixtures {
	t.Helper()
	ctx := context.Background()
	dsn := testDSN(t)
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner pool: %v", err)
	}
	tenantPool, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		t.Fatalf("tenant pool: %v", err)
	}
	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		owner.Close()
		tenantPool.Close()
		t.Fatalf("system pool: %v", err)
	}
	f := &fixtures{
		tenantPool: tenantPool,
		sys:        sys,
		owner:      owner,
		store:      New(tenantPool, auditstore.NewStore(tenantPool), nil, nil, nil),
	}
	t.Cleanup(f.close)
	return f
}

func (f *fixtures) close() {
	f.tenantPool.Close()
	f.sys.Close()
	f.owner.Close()
}

// begin opens an RLS-scoped transaction for tenant (the only correct way to touch
// authn rows on the tenant_app pool).
func (f *fixtures) begin(ctx context.Context, t tenancy.Tenant) (pgx.Tx, error) {
	return tenancy.Begin(ctx, f.tenantPool, t)
}

// withTx runs fn on an RLS-scoped transaction — a raw query on the tenant pool
// has no tenant context, so RLS would filter every row out.
func (f *fixtures) withTx(ctx context.Context, tenant tenancy.Tenant, fn func(pgx.Tx) error) error {
	tx, err := f.begin(ctx, tenant)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (f *fixtures) exec(ctx context.Context, tenant tenancy.Tenant, sql string, args ...any) error {
	tx, err := f.begin(ctx, tenant)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// tenant clears any session state for id and seeds its client.
func (f *fixtures) tenant(t *testing.T, id string) tenancy.Tenant {
	t.Helper()
	tenant := tenancy.Tenant{ID: id, Region: "local"}
	ctx := context.Background()
	for _, q := range []string{
		`DELETE FROM authn.jwt_denylist WHERE tenant_id=$1`,
		`DELETE FROM authn.session_clients WHERE tenant_id=$1`,
		`DELETE FROM authn.session_devices WHERE tenant_id=$1`,
		`DELETE FROM authn.grants WHERE tenant_id=$1`,
		`DELETE FROM authn.sessions WHERE tenant_id=$1`,
		`DELETE FROM authn.access_tokens WHERE tenant_id=$1`,
		`DELETE FROM authn.refresh_tokens WHERE tenant_id=$1`,
		`DELETE FROM authn.auth_requests WHERE tenant_id=$1`,
		`DELETE FROM authn.clients WHERE tenant_id=$1`,
	} {
		if _, err := f.sys.Exec(ctx, q, tenant.ID); err != nil {
			t.Fatalf("cleanup %q: %v", q, err)
		}
	}
	if _, err := f.sys.Exec(ctx, `
		INSERT INTO authn.clients (tenant_id, region, client_id, app_type)
		VALUES ($1,$2,'sess-client','spa')
		ON CONFLICT (tenant_id, client_id) DO NOTHING`,
		tenant.ID, tenant.Region); err != nil {
		t.Fatalf("seed client: %v", err)
	}
	return tenant
}

func (f *fixtures) create(ctx context.Context, t *testing.T, tenant tenancy.Tenant, subject, clientID string) Session {
	t.Helper()
	tx, err := f.begin(ctx, tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	dev, hash := Parse("Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0 Safari/537.36")
	sess, err := f.store.Create(ctx, tx, NewSession{
		Subject: subject, AMR: []string{"pwd"}, AAL: 1, AuthMethod: "pwd",
		ClientID: clientID, Device: dev, UAHash: hash,
		IP: "203.0.113.5", Location: &contract.Location{Country: "DE", City: "Berlin"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return sess
}

// 023a §8 #2: the session id is server-minted uuidv7, never caller supplied.
func TestCreateMintsUUIDv7Session(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	sess := f.create(ctx, t, tenant, "user-1", "sess-client")
	if sess.ID == "" {
		t.Fatal("session id is empty")
	}
	parsed, err := uuid.Parse(sess.ID)
	if err != nil {
		t.Fatalf("session id %q not a uuid: %v", sess.ID, err)
	}
	if parsed.Version() != 7 {
		t.Errorf("session id version = %d, want 7 (uuidv7)", parsed.Version())
	}
	if !sess.Active || sess.AAL != 1 || sess.AuthMethod != "pwd" {
		t.Errorf("session = %+v, want active aal=1 method=pwd", sess)
	}
	got, err := f.store.Get(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Subject != "user-1" {
		t.Errorf("Get subject = %q, want user-1", got.Subject)
	}
}

// 023a §8 #5: Touch is a self-contained atomic UPDATE — no CAS argument, the
// version bumps, last-active advances and idle expiry moves to now+idle_ttl.
func TestTouchAdvancesSession(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	sess := f.create(ctx, t, tenant, "user-2", "sess-client")
	tx, err := f.begin(ctx, tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f.store.Touch(ctx, tx, sess.ID); err != nil {
		t.Fatalf("Touch #1: %v", err)
	}
	if err := f.store.Touch(ctx, tx, sess.ID); err != nil {
		t.Fatalf("Touch #2 (no CAS arg): %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	var version int64
	var lastActive, idleExp time.Time
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT version, last_active_at, idle_expires_at FROM authn.sessions
			WHERE tenant_id=$1 AND id=$2`, tenant.ID, sess.ID).Scan(&version, &lastActive, &idleExp)
	}); err != nil {
		t.Fatalf("read session: %v", err)
	}
	if version != 2 {
		t.Errorf("version = %d, want 2", version)
	}
	if lastActive.Before(sess.LastActiveAt) {
		t.Errorf("last_active_at went backwards: %v < %v", lastActive, sess.LastActiveAt)
	}
	if want := lastActive.Add(defaultIdleTTL); idleExp.Sub(want) > time.Minute {
		t.Errorf("idle_expires_at = %v, want ~%v", idleExp, want)
	}
}

// 023a §8 #6: List marks the caller's own session, honours the ended-history
// window, filters non-live rows out of the active view, and nils location when
// the tenant policy disables it.
func TestListSessionsHistoryAndCurrent(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	active := f.create(ctx, t, tenant, "user-3", "sess-client")
	ended := f.create(ctx, t, tenant, "user-3", "sess-client")
	if err := f.exec(ctx, tenant, `
		UPDATE authn.sessions SET active=false, ended_at=$1, end_reason='logout'
		WHERE id=$2`, time.Now(), ended.ID); err != nil {
		t.Fatalf("end recent: %v", err)
	}

	ctx = WithCurrentSessionID(ctx, active.ID)
	rows, err := f.store.List(ctx, "user-3", true)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	seen := map[string]contract.SessionSummary{}
	for _, r := range rows {
		seen[r.ID] = r
	}
	if _, ok := seen[active.ID]; !ok {
		t.Error("active session missing from List")
	}
	if _, ok := seen[ended.ID]; !ok {
		t.Error("ended session inside history_days missing from List")
	}
	if !seen[active.ID].Current {
		t.Error("current session not flagged")
	}
	if seen[ended.ID].Current {
		t.Error("ended session flagged current")
	}
	if seen[active.ID].Location == nil || seen[active.ID].Location.Country != "DE" {
		t.Errorf("location = %+v, want DE", seen[active.ID].Location)
	}
	if seen[active.ID].Device.Family == "" {
		t.Error("device family not joined")
	}

	// An idle-expired session is never shown as active.
	if err := f.exec(ctx, tenant, `UPDATE authn.sessions SET idle_expires_at=now() WHERE id=$1`, active.ID); err != nil {
		t.Fatalf("backdate idle: %v", err)
	}
	activeOnly := issuer.WithTenant(ctx, tenant, "t")
	activeOnly = WithCurrentSessionID(activeOnly, active.ID)
	if rows, err = f.store.List(activeOnly, "user-3", false); err != nil {
		t.Fatalf("List active: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("active list = %d rows, want none (the only session is idle-expired)", len(rows))
	}

	// location.enabled=false nils the location on every row.
	locOff := tenantconfig.Effective{Policies: map[tenantconfig.Key]any{keyLocationEn: false}}
	offStore := New(f.tenantPool, auditstore.NewStore(f.tenantPool), func(context.Context) (tenantconfig.Effective, error) {
		return locOff, nil
	}, nil, nil)
	if rows, err = offStore.List(issuer.WithTenant(context.Background(), tenant, "t"), "user-3", true); err != nil {
		t.Fatalf("List location off: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows for the location-disabled assertion")
	}
	for _, r := range rows {
		if r.Location != nil {
			t.Errorf("location = %+v, want nil when disabled", r.Location)
		}
	}
}

// 023a §8 #8: SweepExpired flips absolute- and idle-expired sessions to
// end_reason='expired' and List stops showing them as active.
func TestSweepExpired(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	live := f.create(ctx, t, tenant, "user-4", "sess-client")
	expired := f.create(ctx, t, tenant, "user-4", "sess-client")
	idle := f.create(ctx, t, tenant, "user-4", "sess-client")
	if err := f.exec(ctx, tenant, `UPDATE authn.sessions SET expires_at = now() - interval '1 hour' WHERE id=$1`, expired.ID); err != nil {
		t.Fatalf("backdate expiry: %v", err)
	}
	if err := f.exec(ctx, tenant, `UPDATE authn.sessions SET idle_expires_at = now() - interval '1 hour' WHERE id=$1`, idle.ID); err != nil {
		t.Fatalf("backdate idle expiry: %v", err)
	}

	n, err := f.store.SweepExpired(ctx)
	if err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if n < 2 {
		t.Errorf("SweepExpired swept %d, want >= 2", n)
	}
	for _, id := range []string{expired.ID, idle.ID} {
		var active bool
		var reason *string
		if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT active, end_reason FROM authn.sessions WHERE tenant_id=$1 AND id=$2`,
				tenant.ID, id).Scan(&active, &reason)
		}); err != nil {
			t.Fatalf("read: %v", err)
		}
		if active || reason == nil || *reason != "expired" {
			t.Errorf("session %s: active=%v reason=%v, want false/expired", id, active, reason)
		}
	}
	rows, err := f.store.List(ctx, "user-4", false)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, r := range rows {
		if r.ID != live.ID {
			t.Errorf("expired session %s shown as active", r.ID)
		}
	}
}

// 023a §8 #7: Purge redacts device PII past history_days, drops the denylist
// past expiry, and is idempotent on a second run.
func TestPurgeRedactsAndDeletes(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	purgeable := f.create(ctx, t, tenant, "user-5", "sess-client")
	keep := f.create(ctx, t, tenant, "user-5", "sess-client")

	// Age the purgeable session past history_days (30d default) while keeping it
	// inside the absolute retention bound (absolute_ttl + history_days).
	if err := f.exec(ctx, tenant, `
		UPDATE authn.sessions SET issued_at = now() - interval '45 days', expires_at = now() + interval '1 day'
		WHERE id=$1`, purgeable.ID); err != nil {
		t.Fatalf("age session: %v", err)
	}
	if _, err := f.sys.Exec(ctx, `
		INSERT INTO authn.jwt_denylist (tenant_id, region, jti, expires_at)
		VALUES ($1,$2,'stale-jti', now() - interval '1 day')`,
		tenant.ID, tenant.Region); err != nil {
		t.Fatalf("seed denylist: %v", err)
	}

	if _, err := f.store.Purge(ctx); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	var ip, cc, lc, hash *string
	var purgedAt *time.Time
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT ip_address, location_country, location_city, raw_ua_hash, pii_purged_at
			FROM authn.session_devices WHERE tenant_id=$1 AND session_id=$2`,
			tenant.ID, purgeable.ID).Scan(&ip, &cc, &lc, &hash, &purgedAt)
	}); err != nil {
		t.Fatalf("read device: %v", err)
	}
	if ip != nil || cc != nil || lc != nil || hash != nil {
		t.Errorf("device PII not redacted: ip=%v country=%v city=%v hash=%v", ip, cc, lc, hash)
	}
	if purgedAt == nil {
		t.Error("pii_purged_at not set")
	}

	var youngIP *string
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT ip_address FROM authn.session_devices WHERE tenant_id=$1 AND session_id=$2`,
			tenant.ID, keep.ID).Scan(&youngIP)
	}); err != nil {
		t.Fatalf("read young device: %v", err)
	}
	if youngIP == nil {
		t.Error("young session PII redacted, want retained")
	}
	var n int
	if err := f.sys.QueryRow(ctx, `
		SELECT count(*) FROM authn.jwt_denylist WHERE tenant_id=$1 AND jti='stale-jti'`,
		tenant.ID).Scan(&n); err != nil {
		t.Fatalf("count denylist: %v", err)
	}
	if n != 0 {
		t.Errorf("expired denylist rows = %d, want 0", n)
	}

	if _, err := f.store.Purge(ctx); err != nil {
		t.Fatalf("Purge #2: %v", err)
	}
	var stillIP *string
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT ip_address FROM authn.session_devices WHERE tenant_id=$1 AND session_id=$2`,
			tenant.ID, purgeable.ID).Scan(&stillIP)
	}); err != nil {
		t.Fatalf("read device after second purge: %v", err)
	}
	if stillIP != nil {
		t.Errorf("second purge moved data: %v", stillIP)
	}
}

// 023a §8 #10: tenant A never sees tenant B's session state — RLS holds on the
// tenant_app pool and the test role is NOBYPASSRLS.
func TestSessionsRLSIsolation(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	a := f.tenant(t, uuid.NewString())
	b := f.tenant(t, uuid.NewString())
	ctxA := issuer.WithTenant(ctx, a, "a")
	ctxB := issuer.WithTenant(ctx, b, "b")

	sessA := f.create(ctxA, t, a, "user-a", "sess-client")
	sessB := f.create(ctxB, t, b, "user-b", "sess-client")

	if rows, err := f.store.List(ctxA, "user-b", true); err != nil {
		t.Fatalf("List as A: %v", err)
	} else if len(rows) != 0 {
		t.Errorf("tenant A saw %d of tenant B's sessions", len(rows))
	}
	if rows, err := f.store.List(ctxB, "user-a", true); err != nil {
		t.Fatalf("List as B: %v", err)
	} else if len(rows) != 0 {
		t.Errorf("tenant B saw %d of tenant A's sessions", len(rows))
	}
	if _, err := f.store.Get(ctxA, sessB.ID); err == nil {
		t.Fatal("cross-tenant Get succeeded, want an error")
	}
	if _, err := f.store.Get(ctxB, sessA.ID); err == nil {
		t.Fatal("cross-tenant Get succeeded, want an error")
	}

	// A misused pool-level SET cannot widen the search: FORCE RLS + NOBYPASSRLS.
	var bypass bool
	if err := f.tenantPool.QueryRow(ctx, `
		SELECT rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypass); err != nil {
		t.Fatalf("read role: %v", err)
	}
	if bypass {
		t.Error("tenant_app-side role bypasses RLS; the isolation proof would be vacuous")
	}
}

// 023a §8 #12: a grant is created on first issuance, refreshed without a
// duplicate, and revoked with an in-tx audit row.
func TestGrantUpsertRevoke(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	sess := f.create(ctx, t, tenant, "user-6", "sess-client")
	upsert := func(scopes []string) {
		t.Helper()
		tx, err := f.begin(ctx, tenant)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := f.store.UpsertGrant(ctx, tx, "user-6", "sess-client", sess.ID, scopes); err != nil {
			t.Fatalf("UpsertGrant: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	upsert([]string{"openid", "profile"})
	upsert([]string{"profile", "email"})

	var n int
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT count(*) FROM authn.grants WHERE tenant_id=$1 AND subject='user-6'`,
			tenant.ID).Scan(&n)
	}); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	if n != 1 {
		t.Fatalf("grants rows = %d, want 1 (one per subject+client)", n)
	}
	var scopes []string
	var sessionID *string
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT scopes, session_id FROM authn.grants WHERE tenant_id=$1 AND subject='user-6'`,
			tenant.ID).Scan(&scopes, &sessionID)
	}); err != nil {
		t.Fatalf("read grant: %v", err)
	}
	want := map[string]bool{"openid": true, "profile": true, "email": true}
	if len(scopes) != len(want) {
		t.Errorf("scopes = %v, want union of both consents", scopes)
	}
	for _, s := range scopes {
		if !want[s] {
			t.Errorf("unexpected scope %q", s)
		}
	}
	if sessionID == nil || *sessionID != sess.ID {
		t.Errorf("grant session_id = %v, want %s", sessionID, sess.ID)
	}

	// The read model must surface the granted scopes (023a §7.2 GrantSummary) —
	// the grant list is what the M2.5 "connected apps" page renders — and the
	// app NAME rides with the row (022b §B9's "app name" slot, 032ed §7 step 2).
	if _, err := f.sys.Exec(ctx, `
		UPDATE authn.clients SET display_name='Acme Session App'
		WHERE tenant_id=$1 AND client_id='sess-client'`, tenant.ID); err != nil {
		t.Fatalf("set display_name: %v", err)
	}
	grants, err := f.store.ListGrants(ctx, "user-6")
	if err != nil {
		t.Fatalf("ListGrants: %v", err)
	}
	if len(grants) != 1 {
		t.Fatalf("ListGrants = %d rows, want 1", len(grants))
	}
	if len(grants[0].Scopes) != len(want) {
		t.Errorf("GrantSummary.Scopes = %v, want the union of both consents", grants[0].Scopes)
	}
	for _, s := range grants[0].Scopes {
		if !want[s] {
			t.Errorf("unexpected GrantSummary scope %q", s)
		}
	}
	if grants[0].ClientName != "Acme Session App" {
		t.Errorf("GrantSummary.ClientName = %q, want the client's display_name", grants[0].ClientName)
	}

	tx, err := f.begin(ctx, tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f.store.RevokeGrant(ctx, tx, "user-6", "sess-client"); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var revoked bool
	var revokesAt *time.Time
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT revoked, revoked_at FROM authn.grants WHERE tenant_id=$1 AND subject='user-6'`,
			tenant.ID).Scan(&revoked, &revokesAt)
	}); err != nil {
		t.Fatalf("read grant: %v", err)
	}
	if !revoked || revokesAt == nil {
		t.Errorf("grant revoked=%v revoked_at=%v, want true/now", revoked, revokesAt)
	}
	var auditN int
	if err := f.owner.QueryRow(ctx, `
		SELECT count(*) FROM audit.audit_log WHERE tenant_id=$1 AND action='authn.grant.revoked'`,
		tenant.ID).Scan(&auditN); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditN == 0 {
		t.Error("no authn.grant.revoked audit row")
	}
}

// 023a §8 #13: (session, client) membership upserts per session and cascades
// away when the session is deleted; backchannel_logout_uri round-trips.
func TestSessionClientMembership(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")

	s1 := f.create(ctx, t, tenant, "user-7", "sess-client")
	s2 := f.create(ctx, t, tenant, "user-7", "sess-client")

	member := func(sessionID string) {
		t.Helper()
		tx, err := f.begin(ctx, tenant)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := f.store.UpsertClientMember(ctx, tx, sessionID, "sess-client"); err != nil {
			t.Fatalf("UpsertClientMember: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	member(s1.ID)
	member(s1.ID)
	member(s2.ID)

	count := func() int {
		t.Helper()
		var n int
		if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT count(*) FROM authn.session_clients WHERE tenant_id=$1`, tenant.ID).Scan(&n)
		}); err != nil {
			t.Fatalf("count memberships: %v", err)
		}
		return n
	}
	if n := count(); n != 2 {
		t.Errorf("membership rows = %d, want 2 (one per session, idempotent)", n)
	}
	if err := f.exec(ctx, tenant, `DELETE FROM authn.sessions WHERE id=$1`, s1.ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if n := count(); n != 1 {
		t.Errorf("membership rows after cascade = %d, want 1", n)
	}

	if _, err := f.sys.Exec(ctx, `
		UPDATE authn.clients SET backchannel_logout_uri='https://client.test/bc'
		WHERE tenant_id=$1 AND client_id='sess-client'`, tenant.ID); err != nil {
		t.Fatalf("set backchannel uri: %v", err)
	}
	var uri *string
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT backchannel_logout_uri FROM authn.clients
			WHERE tenant_id=$1 AND client_id='sess-client'`, tenant.ID).Scan(&uri)
	}); err != nil {
		t.Fatalf("read backchannel uri: %v", err)
	}
	if uri == nil || *uri != "https://client.test/bc" {
		t.Errorf("backchannel_logout_uri = %v", uri)
	}
}

// I5 (033 §6.2): a store fault surfaces as an ERROR from Resolve — the input
// flows' 500 terminal takes — never the (nil, nil) "no session" that would
// 302, and never a rendered account page.
func TestResolverStoreFaultDenies(t *testing.T) {
	ctx := context.Background()
	dsn := testDSN(t)
	broken, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("broken pool: %v", err)
	}
	broken.Close() // every query now faults deterministically

	rs := NewResolver(New(broken, auditstore.NewStore(broken), nil, nil, nil),
		slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	r := httptest.NewRequest(http.MethodGet, "http://id.test/account", nil)
	r = r.WithContext(issuer.WithTenant(r.Context(), tenant, "t"))
	r.AddCookie(&http.Cookie{Name: SessionCookieName(r.Context(), true), Value: uuid.NewString()})

	sess, err := rs.Resolve(r)
	if err == nil {
		t.Fatal("Resolve on a closed pool returned nil error, want the fault (the 500 deny input)")
	}
	if sess != nil {
		t.Fatalf("Resolve returned a session on a fault: %+v", sess)
	}
}

// I6 (033 D7): the throttled idle slide at the GetFresh seam the resolver
// calls — a fresh row is read-only inside the window; a row older than
// touchEvery advances last_active_at/idle_expires_at and bumps version in the
// same read; the next read inside the window writes nothing.
func TestGetFreshSlidesIdleWindow(t *testing.T) {
	f := newFixtures(t)
	ctx := context.Background()
	tenant := f.tenant(t, uuid.NewString())
	ctx = issuer.WithTenant(ctx, tenant, "t")
	sess := f.create(ctx, t, tenant, "user-1", "sess-client")
	rctx := ctx

	// (a) fresh row (age 0 < 60 s): read-only.
	got, err := f.store.GetFresh(rctx, sess.ID, time.Minute)
	if err != nil {
		t.Fatalf("GetFresh (fresh): %v", err)
	}
	if got.Version != sess.Version {
		t.Errorf("fresh read bumped version %d → %d, want no write", sess.Version, got.Version)
	}

	// (b) age the row past the window (both timestamps — the row is then
	// idle-expired too, which GetFresh itself does not check: that gate lives
	// in Resolve, I4). GetFresh returns the PRE-touch snapshot (the SELECT
	// precedes the UPDATE in the same tx), so the advance is read back from
	// the row.
	var v0 int64
	var la0, ie0 time.Time
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
UPDATE authn.sessions SET last_active_at = now() - interval '61 seconds',
                          idle_expires_at = now() - interval '61 seconds'
WHERE id=$1
RETURNING version, last_active_at, idle_expires_at`, sess.ID).
			Scan(&v0, &la0, &ie0)
	}); err != nil {
		t.Fatalf("age the row: %v", err)
	}

	if _, err := f.store.GetFresh(rctx, sess.ID, time.Minute); err != nil {
		t.Fatalf("GetFresh (aged): %v", err)
	}
	var v1 int64
	var la1, ie1 time.Time
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT version, last_active_at, idle_expires_at FROM authn.sessions WHERE id=$1`,
			sess.ID).Scan(&v1, &la1, &ie1)
	}); err != nil {
		t.Fatalf("read back after the touch: %v", err)
	}
	if v1 != v0+1 {
		t.Errorf("version after the aged read = %d, want %d (touch must bump)", v1, v0+1)
	}
	if !la1.After(la0) {
		t.Errorf("last_active_at = %v, want advanced past %v", la1, la0)
	}
	if !ie1.After(ie0) {
		t.Errorf("idle_expires_at = %v, want advanced past %v", ie1, ie0)
	}

	// (c) immediately again: inside the window ⇒ no write.
	if _, err := f.store.GetFresh(rctx, sess.ID, time.Minute); err != nil {
		t.Fatalf("GetFresh (in-window): %v", err)
	}
	var v2 int64
	var la2 time.Time
	if err := f.withTx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT version, last_active_at FROM authn.sessions WHERE id=$1`,
			sess.ID).Scan(&v2, &la2)
	}); err != nil {
		t.Fatalf("read back in-window: %v", err)
	}
	if v2 != v1 || !la2.Equal(la1) {
		t.Errorf("in-window read wrote (version %d→%d, last_active_at %v→%v), want no write",
			v1, v2, la1, la2)
	}
}
