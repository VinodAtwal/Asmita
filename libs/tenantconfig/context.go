package tenantconfig

import "context"

type effectiveKey struct{}

// WithEffective returns a context carrying the resolved Effective config. The
// cmd/asmita resolution middleware is the only caller; downstream modules read
// it and never re-resolve (D017 §5.5).
func WithEffective(ctx context.Context, e Effective) context.Context {
	return context.WithValue(ctx, effectiveKey{}, e)
}

// EffectiveFromContext returns the Effective placed by the resolution
// middleware, if any.
func EffectiveFromContext(ctx context.Context) (Effective, bool) {
	e, ok := ctx.Value(effectiveKey{}).(Effective)
	return e, ok
}
