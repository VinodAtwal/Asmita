package webauthn

import (
	"sync"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
)

// Manager builds/returns the *webauthn.WebAuthn for a Scope. Memoised per RP ID;
// safe for concurrent use. Only the tenant-invariant, RP-ID-derived fields
// (RPID, display name, origins) are baked into the cached instance; the
// per-tenant ceremony posture (UV, resident key) is applied per ceremony from
// the resolved policy so a config change is not pinned by the cache (026a §7.3).
type Manager struct {
	mu    sync.Mutex
	cache map[string]*webauthn.WebAuthn
}

// NewManager returns an empty per-tenant manager cache.
func NewManager() *Manager {
	return &Manager{cache: make(map[string]*webauthn.WebAuthn)}
}

// For returns the configured WebAuthn instance for scope, building it on first
// use from eff. Two tenants never share one instance (per-tenant cryptographic
// isolation, 026a §7.3).
func (m *Manager) For(scope Scope, eff tenantconfig.Effective) (*webauthn.WebAuthn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if wa, ok := m.cache[scope.RPID]; ok {
		return wa, nil
	}
	name := scope.Name
	if name == "" {
		name = scope.RPID
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          scope.RPID,
		RPDisplayName: name,
		RPOrigins:     []string{scope.Origin},
	})
	if err != nil {
		return nil, err
	}
	m.cache[scope.RPID] = wa
	return wa, nil
}
