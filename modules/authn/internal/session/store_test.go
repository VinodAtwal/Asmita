package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

func storeWithPolicies(t *testing.T, policies map[tenantconfig.Key]any, err error) *Store {
	t.Helper()
	eff := tenantconfig.Effective{Policies: policies}
	return &Store{
		cfg: func(context.Context) (tenantconfig.Effective, error) { return eff, err },
		now: DefaultNow,
	}
}

// 023a §8 #1: Create's expiries come from the resolved Effective, fail-closed to
// the §5.3 defaults when unset or unreadable.
func TestExpiriesFromEffective(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)

	t.Run("explicit idle and absolute", func(t *testing.T) {
		s := storeWithPolicies(t, map[tenantconfig.Key]any{
			keyIdleTTL:     time.Hour,
			keyAbsoluteTTL: 24 * time.Hour,
		}, nil)
		idle, abs := s.expiries(context.Background(), now)
		if want := now.Add(time.Hour); !idle.Equal(want) {
			t.Errorf("idle = %v, want %v", idle, want)
		}
		if want := now.Add(24 * time.Hour); !abs.Equal(want) {
			t.Errorf("abs = %v, want %v", abs, want)
		}
	})

	t.Run("idle zero disables idle logout", func(t *testing.T) {
		s := storeWithPolicies(t, map[tenantconfig.Key]any{
			keyIdleTTL:     time.Duration(0),
			keyAbsoluteTTL: 24 * time.Hour,
		}, nil)
		idle, abs := s.expiries(context.Background(), now)
		if !idle.Equal(abs) {
			t.Errorf("idle = %v, want it to track absolute %v", idle, abs)
		}
	})

	t.Run("unset falls back to defaults", func(t *testing.T) {
		s := storeWithPolicies(t, nil, nil)
		idle, abs := s.expiries(context.Background(), now)
		if want := now.Add(defaultIdleTTL); !idle.Equal(want) {
			t.Errorf("idle = %v, want default %v", idle, want)
		}
		if want := now.Add(defaultAbsoluteTTL); !abs.Equal(want) {
			t.Errorf("abs = %v, want default %v", abs, want)
		}
	})

	t.Run("effective error is fail-closed to defaults", func(t *testing.T) {
		s := storeWithPolicies(t, nil, errors.New("cache down"))
		idle, abs := s.expiries(context.Background(), now)
		if want := now.Add(defaultIdleTTL); !idle.Equal(want) {
			t.Errorf("idle = %v, want default %v", idle, want)
		}
		if want := now.Add(defaultAbsoluteTTL); !abs.Equal(want) {
			t.Errorf("abs = %v, want default %v", abs, want)
		}
	})
}

// List flags the caller's own session from the context carrier (§7.2).
func TestCurrentSessionContext(t *testing.T) {
	ctx := context.Background()
	if got := CurrentSessionID(ctx); got != "" {
		t.Fatalf("CurrentSessionID(empty) = %q, want \"\"", got)
	}
	ctx = WithCurrentSessionID(ctx, "ses-123")
	if got := CurrentSessionID(ctx); got != "ses-123" {
		t.Fatalf("CurrentSessionID = %q, want ses-123", got)
	}
}
