//go:build integration

package opstorage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// signinEnv is a bare tenant with one SPA client — the minimum the sign-in seam
// (032c §5.5) touches. No login, no tokens: these tests drive the store directly
// so the row-level contracts (U33–U36, U44) are asserted without a handler in
// the way.
type signinEnv struct {
	st       *Storage
	tenant   tenancy.Tenant
	ctx      context.Context
	tenantID string
	region   string
	sysPool  *pgxpool.Pool
}

func newSigninEnv(t *testing.T) *signinEnv {
	t.Helper()
	tenantPool, sysPool, _ := opTestEnv(t)
	ctx := context.Background()
	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}

	audit := auditstore.NewStore(tenantPool)
	st := New(Config{AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 720 * time.Hour},
		Deps{Pool: tenantPool, Audit: audit, Log: noopLogger(), Sessions: session.New(tenantPool, audit, nil, nil, nil)})

	if _, err := sysPool.Exec(ctx, `
		INSERT INTO authn.clients (tenant_id, region, client_id, app_type, redirect_uris, display_name)
		VALUES ($1,$2,'signin-spa','spa','{https://client.test/cb}','Acme App')`,
		tenant.ID, tenant.Region); err != nil {
		t.Fatalf("seed client: %v", err)
	}
	// The projection row the fail-closed policy fallback reads (016 §7.14): the
	// sign-in seam never runs with an Effective on the context here, so
	// authorizableClient needs the row to resolve a token policy.
	if _, err := sysPool.Exec(ctx,
		`INSERT INTO authn.tenant_token_policy (tenant_id, region) VALUES ($1,$2)`,
		tenant.ID, tenant.Region); err != nil {
		t.Fatalf("seed tenant_token_policy: %v", err)
	}
	t.Cleanup(func() {
		if _, err := sysPool.Exec(ctx, `DELETE FROM authn.auth_requests WHERE tenant_id = $1`, tenant.ID); err != nil {
			t.Errorf("cleanup auth_requests: %v", err)
		}
		if _, err := sysPool.Exec(ctx, `DELETE FROM authn.tenant_token_policy WHERE tenant_id = $1`, tenant.ID); err != nil {
			t.Errorf("cleanup tenant_token_policy: %v", err)
		}
		if _, err := sysPool.Exec(ctx, `DELETE FROM authn.clients WHERE tenant_id = $1`, tenant.ID); err != nil {
			t.Errorf("cleanup clients: %v", err)
		}
	})
	return &signinEnv{
		st: st, tenant: tenant, ctx: issuer.WithTenant(ctx, tenant, "signin"),
		tenantID: tenant.ID, region: tenant.Region, sysPool: sysPool,
	}
}

// seedRow inserts a pending auth request directly, exactly as CreateAuthRequest
// would leave it, and returns its id. step defaults to 'identifier' (000009).
func (e *signinEnv) seedRow(t *testing.T, cols string, vals ...string) string {
	t.Helper()
	id := uuid.NewString()
	ph := make([]string, len(vals))
	args := []any{e.tenantID, e.region, id}
	for i, v := range vals {
		ph[i] = fmt.Sprintf("$%d", len(args)+1)
		args = append(args, v)
	}
	_, err := e.sysPool.Exec(e.ctx, `
		INSERT INTO authn.auth_requests
			(tenant_id, region, id, client_id, scopes, response_type, redirect_uri, expires_at, `+cols+`)
		VALUES ($1,$2,$3,'signin-spa','{openid}','code','https://client.test/cb', now() + interval '10 minutes',`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		t.Fatalf("seed auth request: %v", err)
	}
	return id
}

func (e *signinEnv) count(t *testing.T) int {
	t.Helper()
	var n int
	if err := withTx(e.ctx, e.tenant, e.st.deps.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx,
			`SELECT count(*) FROM authn.auth_requests WHERE tenant_id = $1`, e.tenantID).Scan(&n)
	}); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// U31/U32 (032c §7.6a): prompt=none is refused before anything is persisted, so
// the pre-store guard can never be used to create a row the read guard then has
// to clean up.
func TestCreateAuthRequestPromptNoneWritesNothing(t *testing.T) {
	e := newSigninEnv(t)
	base := oidc.AuthRequest{
		ClientID: "signin-spa", RedirectURI: "https://client.test/cb",
		ResponseType: oidc.ResponseTypeCode, Scopes: []string{oidc.ScopeOpenID},
		CodeChallenge: "challenge", CodeChallengeMethod: oidc.CodeChallengeMethodS256,
	}

	none := base
	none.Prompt = []string{"none"}
	if _, err := e.st.CreateAuthRequest(e.ctx, &none, ""); err == nil {
		t.Fatal("prompt=none must be refused")
	} else if !errors.Is(err, oidc.ErrLoginRequired()) {
		t.Errorf("err = %v, want login_required", err)
	}

	combo := base
	combo.Prompt = []string{"none", "profile"}
	if _, err := e.st.CreateAuthRequest(e.ctx, &combo, ""); err == nil {
		t.Fatal("prompt=none + profile must be refused")
	} else if !errors.Is(err, oidc.ErrInvalidRequest()) {
		t.Errorf("err = %v, want invalid_request", err)
	}

	if n := e.count(t); n != 0 {
		t.Errorf("auth_requests rows = %d, want 0 (nothing persisted)", n)
	}
}

// U33 (032c): the sign-in seam is tenant-scoped — a row owned by another tenant
// is indistinguishable from an absent one, so no cross-tenant probe can read or
// advance it.
func TestSignInSeamIsTenantScoped(t *testing.T) {
	e := newSigninEnv(t)
	id := e.seedRow(t, `subject`, "user-1")

	other := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	otherCtx := issuer.WithTenant(context.Background(), other, "signin")
	step := "credential"

	if _, err := e.st.SignInState(otherCtx, other, id); !errors.Is(err, ErrAuthRequestNotFound) {
		t.Errorf("SignInState cross-tenant err = %v, want ErrAuthRequestNotFound", err)
	}
	if err := e.st.UpdateSignIn(otherCtx, other, id, SignInStep{Step: &step}); !errors.Is(err, ErrAuthRequestNotFound) {
		t.Errorf("UpdateSignIn cross-tenant err = %v, want ErrAuthRequestNotFound", err)
	}
	if err := e.st.SetSignInProof(otherCtx, other, id,
		SignInProof{Subject: "user-1", AAL: 1, AuthTime: time.Now().UTC(), NextStep: "consent"}); !errors.Is(err, ErrAuthRequestNotFound) {
		t.Errorf("SetSignInProof cross-tenant err = %v, want ErrAuthRequestNotFound", err)
	}

	st, err := e.st.SignInState(e.ctx, e.tenant, id)
	if err != nil {
		t.Fatalf("SignInState: %v", err)
	}
	if st.Step != "identifier" || st.Subject != "user-1" {
		t.Errorf("row changed by a cross-tenant probe: %+v", st)
	}
}

// U34 (032c §5.5): SignInStep is a partial patch — an attempts bump leaves the
// step, identifier, method and last_error_code exactly as they were.
func TestUpdateSignInPartialPatch(t *testing.T) {
	e := newSigninEnv(t)
	id := e.seedRow(t, `identifier, method, last_error_code`,
		"alice@acme.test", "password", "invalid_credentials")
	step, ident, method, lastErr := "credential", "alice@acme.test", "password", "invalid_credentials"

	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id, SignInStep{Step: &step}); err != nil {
		t.Fatalf("UpdateSignIn step: %v", err)
	}
	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id, SignInStep{
		Identifier: &ident, Method: &method, LastError: &lastErr}); err != nil {
		t.Fatalf("UpdateSignIn text: %v", err)
	}
	attempts := 3
	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id, SignInStep{Attempts: &attempts}); err != nil {
		t.Fatalf("UpdateSignIn attempts: %v", err)
	}

	st, err := e.st.SignInState(e.ctx, e.tenant, id)
	if err != nil {
		t.Fatalf("SignInState: %v", err)
	}
	if st.Step != "credential" || st.Identifier != "alice@acme.test" ||
		st.Method != "password" || st.LastError != "invalid_credentials" || st.Attempts != 3 {
		t.Errorf("partial patch clobbered the row: %+v", st)
	}

	// "" is stored as NULL (§5.5), so clearing the error is expressible.
	empty := ""
	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id, SignInStep{LastError: &empty}); err != nil {
		t.Fatalf("UpdateSignIn clear: %v", err)
	}
	if st, err = e.st.SignInState(e.ctx, e.tenant, id); err != nil {
		t.Fatalf("SignInState: %v", err)
	}
	if st.LastError != "" {
		t.Errorf("LastError = %q, want \"\" (NULL)", st.LastError)
	}
}

// U35/U44 (032c §5.5 + C4): once SetAuthRequestAuthorized marks the row done the
// sign-in seam refuses every further write — a stale tab cannot resurrect it.
func TestUpdateSignInOnDoneRowIsNotFound(t *testing.T) {
	e := newSigninEnv(t)
	id := e.seedRow(t, `identifier, method, last_error_code`,
		"alice@acme.test", "password", "invalid_credentials")

	sess := session.SessionInput{Device: contract.DeviceInfo{Family: "Chrome", OS: "macOS", DeviceType: "desktop", Browser: "Chrome"}}
	if _, err := e.st.SetAuthRequestAuthorized(e.ctx, e.tenant, id, "user-1",
		[]string{"pwd"}, "", 1, time.Now().UTC(), sess); err != nil {
		t.Fatalf("SetAuthRequestAuthorized: %v", err)
	}

	// U44: the completion NULLs the step-machine columns so no identifier or
	// error copy survives on a finished request.
	st, err := e.st.SignInState(e.ctx, e.tenant, id)
	if err != nil {
		t.Fatalf("SignInState: %v", err)
	}
	if !st.Done || st.Step != "done" {
		t.Errorf("done=%v step=%q, want done with step=done", st.Done, st.Step)
	}
	if st.Identifier != "" || st.Method != "" || st.LastError != "" {
		t.Errorf("identifier=%q method=%q last_error=%q, want all NULL",
			st.Identifier, st.Method, st.LastError)
	}

	step := "credential"
	attempts := 7
	if err := e.st.UpdateSignIn(e.ctx, e.tenant, id, SignInStep{Step: &step, Attempts: &attempts}); !errors.Is(err, ErrAuthRequestNotFound) {
		t.Errorf("UpdateSignIn on a done row err = %v, want ErrAuthRequestNotFound", err)
	}
	if err := e.st.SetSignInProof(e.ctx, e.tenant, id,
		SignInProof{Subject: "user-2", AAL: 1, AuthTime: time.Now().UTC(), NextStep: "consent"}); !errors.Is(err, ErrAuthRequestNotFound) {
		t.Errorf("SetSignInProof on a done row err = %v, want ErrAuthRequestNotFound", err)
	}
}

// U36 (032c §5.1 + idempotency rule 8): migration 000009's checks are live — a
// value outside the five steps is rejected at the SQL layer, so no code path can
// park a row in a state the handler cannot render.
func TestSignInStepCheckIsEnforced(t *testing.T) {
	e := newSigninEnv(t)
	id := e.seedRow(t, `subject`, "user-1")

	if _, err := e.sysPool.Exec(e.ctx,
		`UPDATE authn.auth_requests SET step = 'bogus' WHERE tenant_id = $1 AND id = $2`,
		e.tenantID, id); err == nil {
		t.Fatal("step='bogus' must violate auth_requests_step_check")
	}
	// The positive control: every value the CHECK admits is accepted.
	for _, ok := range []string{"identifier", "credential", "mfa", "consent", "done"} {
		if _, err := e.sysPool.Exec(e.ctx,
			`UPDATE authn.auth_requests SET step = $3 WHERE tenant_id = $1 AND id = $2`,
			e.tenantID, id, ok); err != nil {
			t.Errorf("step=%q rejected: %v", ok, err)
		}
	}
	// aal carries the same style of bound (000009).
	if _, err := e.sysPool.Exec(e.ctx,
		`UPDATE authn.auth_requests SET aal = 9 WHERE tenant_id = $1 AND id = $2`,
		e.tenantID, id); err == nil {
		t.Error("aal=9 must violate the 000009 bound")
	}
}
