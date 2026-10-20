package opstorage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

func TestHashRefreshToken(t *testing.T) {
	t.Parallel()
	value := "F9v-Q3xUV0n8s0YhP7g1aZ4tL6bK2mD9eR0cW5jN1oX"
	hash := hashRefreshToken(value)
	if len(hash) != 64 {
		t.Fatalf("hash length = %d, want 64 hex chars", len(hash))
	}
	if hash == value {
		t.Fatal("stored id must not be the token value")
	}
	if hashRefreshToken(value) != hash {
		t.Error("hash is not deterministic")
	}
	if hashRefreshToken(value+"x") == hash {
		t.Error("different values collide")
	}
	for _, r := range hash {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			t.Fatalf("hash is not lowercase hex: %q", hash)
		}
	}
}

func effectiveCtx(policies map[tenantconfig.Key]any) context.Context {
	return tenantconfig.WithEffective(context.Background(),
		tenantconfig.Effective{TenantID: "t1", Region: "local", Policies: policies})
}

// TestGraceSecondsBounds is 023b §8 #7: unset falls back to 30 s, 0 is
// honoured (strict single-use), and a value above the 300 s ceiling clamps.
func TestGraceSecondsBounds(t *testing.T) {
	t.Parallel()
	s := New(Config{}, Deps{})
	cases := []struct {
		name string
		ctx  context.Context
		want time.Duration
	}{
		{"unset", context.Background(), 30 * time.Second},
		{"zero", effectiveCtx(map[tenantconfig.Key]any{token.KeyGraceSeconds: 0}), 0},
		{"configured", effectiveCtx(map[tenantconfig.Key]any{token.KeyGraceSeconds: 120}), 120 * time.Second},
		{"above ceiling clamps", effectiveCtx(map[tenantconfig.Key]any{token.KeyGraceSeconds: 301}), 300 * time.Second},
		{"negative falls back", effectiveCtx(map[tenantconfig.Key]any{token.KeyGraceSeconds: -1}), 30 * time.Second},
		{"wrong type falls back", effectiveCtx(map[tenantconfig.Key]any{token.KeyGraceSeconds: "30s"}), 30 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.graceSeconds(tc.ctx); got != tc.want {
				t.Errorf("graceSeconds = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestReuseScopeFailsClosed is 023b §8 #5's precondition: the scope resolves
// only to a known value and defaults to the stricter `all_user`.
func TestReuseScopeFailsClosed(t *testing.T) {
	t.Parallel()
	s := New(Config{}, Deps{})
	cases := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"unset", context.Background(), eraserAllUser},
		{"narrower profile", effectiveCtx(map[tenantconfig.Key]any{token.KeyReuseEraser: eraserFamilyGrant}), eraserFamilyGrant},
		{"unknown value", effectiveCtx(map[tenantconfig.Key]any{token.KeyReuseEraser: "everything"}), eraserAllUser},
		{"wrong type", effectiveCtx(map[tenantconfig.Key]any{token.KeyReuseEraser: 7}), eraserAllUser},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.reuseScope(tc.ctx); got != tc.want {
				t.Errorf("reuseScope = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsRetryableTx(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"serialization failure", &pgconn.PgError{Code: "40001"}, true},
		{"deadlock", &pgconn.PgError{Code: "40P01"}, true},
		{"unique violation", &pgconn.PgError{Code: "23505"}, false},
		{"plain", errors.New("boom"), false},
		{"wrapped serialization", errors.Join(errors.New("ctx"), &pgconn.PgError{Code: "40001"}), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRetryableTx(tc.err); got != tc.want {
				t.Errorf("isRetryableTx(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// TestRetryRotation is 023b §8 #15: a serialization failure is retried, not
// surfaced as invalid_grant, and an exhausted retry budget becomes ErrServerError.
func TestRetryRotation(t *testing.T) {
	t.Parallel()
	serialErr := &pgconn.PgError{Code: "40001"}

	t.Run("recovers after transient failures", func(t *testing.T) {
		calls := 0
		access, refresh, _, err := retryRotation(func() (string, string, time.Time, error) {
			calls++
			if calls < 3 {
				return "", "", time.Time{}, serialErr
			}
			return "a1", "r1", time.Unix(0, 0), nil
		})
		if err != nil {
			t.Fatalf("retryRotation: %v", err)
		}
		if access != "a1" || refresh != "r1" {
			t.Errorf("got access=%q refresh=%q, want a1/r1", access, refresh)
		}
		if calls != 3 {
			t.Errorf("attempts = %d, want 3", calls)
		}
	})

	t.Run("exhausted budget is ErrServerError", func(t *testing.T) {
		calls := 0
		_, _, _, err := retryRotation(func() (string, string, time.Time, error) {
			calls++
			return "", "", time.Time{}, serialErr
		})
		if calls != rotateRetries {
			t.Errorf("attempts = %d, want %d", calls, rotateRetries)
		}
		var oidcErr *oidc.Error
		if !errors.As(err, &oidcErr) {
			t.Fatalf("err = %v, want *oidc.Error", err)
		}
		if oidcErr.ErrorType != oidc.ServerError {
			t.Errorf("error = %q, want %q", oidcErr.ErrorType, oidc.ServerError)
		}
	})

	t.Run("non-retryable fails once", func(t *testing.T) {
		sentinel := errors.New("nope")
		calls := 0
		_, _, _, err := retryRotation(func() (string, string, time.Time, error) {
			calls++
			return "", "", time.Time{}, sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want sentinel", err)
		}
		if calls != 1 {
			t.Errorf("attempts = %d, want 1", calls)
		}
	})
}

func TestRotateRetryDelayBounded(t *testing.T) {
	t.Parallel()
	for attempt := 0; attempt < rotateRetries; attempt++ {
		d := rotateRetryDelay(attempt)
		if d <= 0 || d > 160*time.Millisecond {
			t.Errorf("attempt %d delay = %v, want (0,160ms]", attempt, d)
		}
	}
}
