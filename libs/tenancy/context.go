package tenancy

import "context"

type tenantKey struct{}

// WithTenant returns a context carrying the verified tenant. The PEP gateway
// middleware (M3.3) is the production caller; tests use it directly (036b §3.3).
// The value is the verified session/token tenant — never request input.
func WithTenant(ctx context.Context, t Tenant) context.Context {
	return context.WithValue(ctx, tenantKey{}, t)
}

// TenantFrom returns the tenant placed by WithTenant, if any. Callers must
// treat ok=false as deny (036b §3.3: a bare context carries no tenant).
func TenantFrom(ctx context.Context) (Tenant, bool) {
	t, ok := ctx.Value(tenantKey{}).(Tenant)
	return t, ok
}
