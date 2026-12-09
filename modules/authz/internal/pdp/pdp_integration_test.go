//go:build integration

package pdp

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/authz/internal/catalog"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// I1–I9 (036b §4): real Postgres behind the narrow Store seam + a fake
// MembershipReader (F3/boundary: a module test may only see another module's
// contract package — the real MembershipReader query is proven directory-side
// and composed live in cmd I12).

// nopAudit satisfies auditcontract.AuditRecorder: the fixture's mutations
// (I4's UnassignUser) run the full recordMutation spine but the audit row is
// not this proof's subject (fresh tenant ids isolate any real rows anyway).
type nopAudit struct{}

func (nopAudit) RecordAudit(context.Context, pgx.Tx, auditcontract.Entry) error { return nil }

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type fixture struct {
	sys    *pgxpool.Pool // system_batch: seed + cleanup (BYPASSRLS)
	tenant *pgxpool.Pool // tenant_app: the request path (RLS enforced)
	store  *catalog.Store
	region string
	t1     string // seeded tenant
	ids    []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	dsn := envOr("DATABASE_URL", "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable")
	ctx := context.Background()

	sys, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("system pool: %v", err)
	}
	t.Cleanup(sys.Close)
	tenant, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		t.Fatalf("tenant pool: %v", err)
	}
	t.Cleanup(tenant.Close)

	f := &fixture{
		sys:    sys,
		tenant: tenant,
		store:  catalog.NewStore(tenant, nopAudit{}, discardLog()),
		region: "r1",
		t1:     uuid.NewString(),
	}
	f.addTenant(t, f.t1)
	return f
}

// addTenant registers a tenant for authz-row cleanup (fresh uuids per run, so
// pre-cleaning is belt-and-braces for aborted earlier runs).
func (f *fixture) addTenant(t *testing.T, id string) {
	t.Helper()
	f.ids = append(f.ids, id)
	if len(f.ids) == 1 {
		t.Cleanup(func() { f.cleanup(t) })
	}
	f.cleanup(t)
}

func (f *fixture) cleanup(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, id := range f.ids {
		for _, table := range []string{
			"policy_state", "role_group_assignments", "role_user_assignments",
			"role_permissions", "roles", "permissions",
		} {
			if _, err := f.sys.Exec(ctx, `DELETE FROM authz.`+table+` WHERE tenant_id = $1`, id); err != nil {
				t.Errorf("cleanup %s: %v", table, err)
			}
		}
	}
}

// ctx carries the fixture's tenant for Check (Q1: tenant from ctx only).
func (f *fixture) ctx() context.Context {
	return ctxFor(f.t1, f.region)
}

func ctxFor(tenantID, region string) context.Context {
	return tenancy.WithTenant(context.Background(), tenancy.Tenant{ID: tenantID, Region: region})
}

func contractPrincipal(userID string) authzcontract.Principal {
	return authzcontract.Principal{Type: "user", ID: userID}
}

func contractDecision(allow bool, reason string, version int64) authzcontract.Decision {
	return authzcontract.Decision{Allow: allow, Reason: reason, PolicyVersion: version}
}

func directoryState(active bool, groups ...string) directorycontract.MembershipState {
	st := directorycontract.MembershipState{Active: active}
	if active && len(groups) > 0 {
		st.GroupIDs = groups
	}
	return st
}

func (f *fixture) tenantOf() tenancy.Tenant {
	return tenancy.Tenant{ID: f.t1, Region: f.region}
}

// ---------- seeds (system pool, BYPASSRLS) ----------

func (f *fixture) seedPolicyState(t *testing.T, tenantID string) {
	t.Helper()
	if _, err := f.sys.Exec(context.Background(),
		`INSERT INTO authz.policy_state (tenant_id, region) VALUES ($1, $2)
		 ON CONFLICT (tenant_id) DO NOTHING`, tenantID, f.region); err != nil {
		t.Fatalf("seed policy_state: %v", err)
	}
}

func (f *fixture) seedPermission(t *testing.T, tenantID, name string) {
	t.Helper()
	if _, err := f.sys.Exec(context.Background(),
		`INSERT INTO authz.permissions (id, tenant_id, region, name, resource)
		 VALUES ($1, $2, $3, $4, 'user')
		 ON CONFLICT DO NOTHING`, uuid.NewString(), tenantID, f.region, name); err != nil {
		t.Fatalf("seed permission: %v", err)
	}
}

// seedRole creates a role and returns its id.
func (f *fixture) seedRole(t *testing.T, tenantID, name string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := f.sys.Exec(context.Background(),
		`INSERT INTO authz.roles (id, tenant_id, region, name) VALUES ($1, $2, $3, $4)`,
		id, tenantID, f.region, name); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	return id
}

func (f *fixture) bindPermission(t *testing.T, tenantID, roleID, name string) {
	t.Helper()
	var permID string
	err := f.sys.QueryRow(context.Background(),
		`SELECT id FROM authz.permissions WHERE tenant_id = $1 AND lower(name) = lower($2)`,
		tenantID, name).Scan(&permID)
	if err != nil {
		t.Fatalf("resolve permission %q: %v", name, err)
	}
	if _, err := f.sys.Exec(context.Background(),
		`INSERT INTO authz.role_permissions (tenant_id, region, role_id, permission_id)
		 VALUES ($1, $2, $3, $4)`, tenantID, f.region, roleID, permID); err != nil {
		t.Fatalf("bind permission: %v", err)
	}
}

func (f *fixture) assignUser(t *testing.T, tenantID, roleID, userID string) {
	t.Helper()
	if _, err := f.sys.Exec(context.Background(),
		`INSERT INTO authz.role_user_assignments (tenant_id, region, role_id, user_id)
		 VALUES ($1, $2, $3, $4)`, tenantID, f.region, roleID, userID); err != nil {
		t.Fatalf("assign user: %v", err)
	}
}

func (f *fixture) assignGroup(t *testing.T, tenantID, roleID, groupID string) {
	t.Helper()
	if _, err := f.sys.Exec(context.Background(),
		`INSERT INTO authz.role_group_assignments (tenant_id, region, role_id, group_id)
		 VALUES ($1, $2, $3, $4)`, tenantID, f.region, roleID, groupID); err != nil {
		t.Fatalf("assign group: %v", err)
	}
}

// seedDirectGrant is I1's fixture: permission + policy_state v1 + role +
// binding + a direct user assignment.
func (f *fixture) seedDirectGrant(t *testing.T, tenantID, action, role, userID string) {
	t.Helper()
	f.seedPolicyState(t, tenantID)
	f.seedPermission(t, tenantID, action)
	roleID := f.seedRole(t, tenantID, role)
	f.bindPermission(t, tenantID, roleID, action)
	f.assignUser(t, tenantID, roleID, userID)
}

func (f *fixture) policyVersion(t *testing.T) int64 {
	t.Helper()
	v, err := f.store.PolicyVersion(context.Background(), f.tenantOf())
	if err != nil {
		t.Fatalf("policy version: %v", err)
	}
	return v
}

// ---------- I1–I9 ----------

// I1: seeded grant + active principal ⇒ {true,"granted",v} with
// v = policy_state.version.
func TestCheckGrantedOnSeededDirectGrant(t *testing.T) {
	f := newFixture(t)
	userA := uuid.NewString()
	f.seedDirectGrant(t, f.t1, "user.read", "reader", userA)
	version := f.policyVersion(t)

	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, f.store, members, newMemoryCache(t), Config{})
	d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contractDecision(true, ReasonGranted, version)
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
}

// I2: permission exists but this principal has no assignment path ⇒
// {false,"no_matching_grant"}.
func TestCheckNoMatchingGrant(t *testing.T) {
	f := newFixture(t)
	userA, userB := uuid.NewString(), uuid.NewString()
	f.seedDirectGrant(t, f.t1, "user.read", "reader", userA)
	version := f.policyVersion(t)

	p := newTestPDP(t, f.store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})
	d, err := p.Check(f.ctx(), contractPrincipal(userB), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contractDecision(false, ReasonNoMatchingGrant, version)
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
}

// I3: group path — a seeded role_group_assignments row + fake Members
// returning the group ⇒ granted; Members.State is consulted at check time.
func TestCheckGroupAssignmentPath(t *testing.T) {
	f := newFixture(t)
	userA, groupID := uuid.NewString(), uuid.NewString()
	f.seedPolicyState(t, f.t1)
	f.seedPermission(t, f.t1, "user.read")
	roleID := f.seedRole(t, f.t1, "reader")
	f.bindPermission(t, f.t1, roleID, "user.read")
	f.assignGroup(t, f.t1, roleID, groupID)

	members := &fakeMembers{state: directoryState(true, groupID)}
	p := newTestPDP(t, f.store, members, newMemoryCache(t), Config{})
	d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !d.Allow || d.Reason != ReasonGranted {
		t.Fatalf("Decision = %+v, want allow %s", d, ReasonGranted)
	}
	if n := members.calls.Load(); n < 1 {
		t.Fatalf("Members.State called %d times, want ≥1 (seam consulted at check time)", n)
	}
}

// I4: cache invalidation E2E (Done-when #2) — warm allow, revoke via
// store.UnassignUser (bumps policy_version in-tx), immediate deny at the new
// PolicyVersion with NO TTL wait (version-keyed, not expiry).
func TestVersionBumpInvalidatesLiveCache(t *testing.T) {
	f := newFixture(t)
	userA := uuid.NewString()
	f.seedDirectGrant(t, f.t1, "user.read", "reader", userA)
	version := f.policyVersion(t)

	p := newTestPDP(t, f.store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})
	if d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource); err != nil || !d.Allow {
		t.Fatalf("warm Check = %+v, %v; want allow", d, err)
	}

	// Revoke on a real tx: delete + bump + audit, committed atomically.
	tx, err := tenancy.Begin(context.Background(), f.tenant, f.tenantOf())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := f.store.UnassignUser(context.Background(), tx, f.tenantOf(), "reader", userA); err != nil {
		t.Fatalf("unassign: %v", err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatalf("commit: %v", err)
	}

	d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check after revoke: %v", err)
	}
	want := contractDecision(false, ReasonNoMatchingGrant, version+1)
	if d != want {
		t.Fatalf("Decision = %+v, want %+v (immediate, no TTL wait)", d, want)
	}
}

// I5: directory-side staleness bound — a fake Active flip (no version bump)
// is invisible inside the TTL window, then denies (documents the Q4/Q5a
// window as a test).
func TestDirectoryStalenessBoundedByTTL(t *testing.T) {
	f := newFixture(t)
	userA := uuid.NewString()
	f.seedDirectGrant(t, f.t1, "user.read", "reader", userA)

	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, f.store, members, newMemoryCache(t), Config{CacheTTL: 100 * time.Millisecond})

	if d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource); err != nil || !d.Allow {
		t.Fatalf("warm Check = %+v, %v; want allow", d, err)
	}
	members.setState(directoryState(false)) // directory-side disable, no version bump
	if d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource); err != nil || !d.Allow {
		t.Fatalf("Check inside TTL = %+v, %v; want the cached allow", d, err)
	}
	time.Sleep(150 * time.Millisecond)
	d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check after TTL: %v", err)
	}
	if d.Allow || d.Reason != ReasonUnknownPrincipal {
		t.Fatalf("Decision = %+v, want deny %s after the TTL window", d, ReasonUnknownPrincipal)
	}
}

// I6: a never-seeded action name ⇒ unknown_action (not no_matching_grant).
func TestCheckUnknownAction(t *testing.T) {
	f := newFixture(t)
	userA := uuid.NewString()
	f.seedPolicyState(t, f.t1)
	f.seedPermission(t, f.t1, "user.read")
	version := f.policyVersion(t)

	p := newTestPDP(t, f.store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})
	d, err := p.Check(f.ctx(), contractPrincipal(userA), "group.write", testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contractDecision(false, ReasonUnknownAction, version)
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
}

// I7: timeout E2E (Done-when #1) — against the REAL store, a 1ns per-check
// deadline denies pdp_timeout on every Check (nil error), and so does a
// pre-cancelled parent ctx.
func TestTimeoutAgainstRealStore(t *testing.T) {
	f := newFixture(t)
	userA := uuid.NewString()
	f.seedDirectGrant(t, f.t1, "user.read", "reader", userA)
	members := &fakeMembers{state: activeState}

	t.Run("1ns deadline", func(t *testing.T) {
		p := newTestPDP(t, f.store, members, newMemoryCache(t), Config{Timeout: time.Nanosecond})
		for i := 0; i < 2; i++ {
			d, err := p.Check(f.ctx(), contractPrincipal(userA), "user.read", testResource)
			if err != nil {
				t.Fatalf("Check #%d: err = %v, want nil (deny, not error)", i, err)
			}
			if d.Allow || d.Reason != ReasonPDPTimeout {
				t.Fatalf("Check #%d = %+v, want deny %s", i, d, ReasonPDPTimeout)
			}
		}
	})

	t.Run("pre-cancelled parent", func(t *testing.T) {
		p := newTestPDP(t, f.store, members, newMemoryCache(t), Config{})
		cctx, cancel := context.WithCancel(f.ctx())
		cancel()
		d, err := p.Check(cctx, contractPrincipal(userA), "user.read", testResource)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if d.Allow || d.Reason != ReasonPDPTimeout {
			t.Fatalf("Decision = %+v, want deny %s", d, ReasonPDPTimeout)
		}
	})
}

// I8: cross-tenant — tenant A has the permission (Known=true) while role +
// binding + assignment exist only in tenant B ⇒ A denies no_matching_grant,
// NOT unknown_action (B's rows are invisible to A).
func TestCrossTenantAssignmentInvisible(t *testing.T) {
	f := newFixture(t)
	tB := uuid.NewString()
	f.addTenant(t, tB)
	userA := uuid.NewString()

	// B: full grant (permission row too — role_permissions FK needs it).
	f.seedDirectGrant(t, tB, "user.read", "reader", userA)
	// A: permission only ⇒ Known=true, no assignment path.
	f.seedPolicyState(t, f.t1)
	f.seedPermission(t, f.t1, "user.read")

	p := newTestPDP(t, f.store, &fakeMembers{state: activeState}, newMemoryCache(t), Config{})

	dA, err := p.Check(ctxFor(f.t1, f.region), contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("tenant A Check: %v", err)
	}
	wantA := contractDecision(false, ReasonNoMatchingGrant, f.policyVersion(t))
	if dA != wantA {
		t.Fatalf("tenant A Decision = %+v, want %+v (not unknown_action)", dA, wantA)
	}

	// Control: B's own check grants, proving B's rows exist and A's deny was
	// isolation, not a missing seed (seedDirectGrant already seeded B's
	// policy_state).
	vB, err := f.store.PolicyVersion(context.Background(), tenancy.Tenant{ID: tB, Region: f.region})
	if err != nil {
		t.Fatalf("tenant B version: %v", err)
	}
	dB, err := p.Check(ctxFor(tB, f.region), contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("tenant B Check: %v", err)
	}
	wantB := contractDecision(true, ReasonGranted, vB)
	if dB != wantB {
		t.Fatalf("tenant B Decision = %+v, want %+v", dB, wantB)
	}
}

// I9: unseeded tenant — version 0 path works: deny unknown_action with
// PolicyVersion 0, cached under the 0-key (second identical Check is a hit:
// the membership seam runs once).
func TestUnseededTenantVersionZero(t *testing.T) {
	f := newFixture(t)
	t9 := uuid.NewString()
	f.addTenant(t, t9) // no rows at all
	userA := uuid.NewString()

	members := &fakeMembers{state: activeState}
	p := newTestPDP(t, f.store, members, newMemoryCache(t), Config{})
	ctx := ctxFor(t9, f.region)

	d, err := p.Check(ctx, contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	want := contractDecision(false, ReasonUnknownAction, 0)
	if d != want {
		t.Fatalf("Decision = %+v, want %+v", d, want)
	}
	if n := members.calls.Load(); n != 1 {
		t.Fatalf("Members.State called %d times after the first Check, want 1", n)
	}
	d2, err := p.Check(ctx, contractPrincipal(userA), "user.read", testResource)
	if err != nil {
		t.Fatalf("Check #2: %v", err)
	}
	if d2 != d {
		t.Fatalf("Check #2 = %+v, want the cached %+v (0-key hit)", d2, d)
	}
	if n := members.calls.Load(); n != 1 {
		t.Fatalf("Members.State called %d times after two Checks, want 1 (cached under the 0-key)", n)
	}
}
