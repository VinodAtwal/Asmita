// Package directory is the Asmita identity-directory bounded context (D007,
// D008 M1): it owns the `directory` schema — the tenancy & isolation
// foundation (pooled Postgres + RLS, `tenant_app`/`system_batch` roles, the
// `tenants` namespace root) and, from M1.2, users/groups/memberships,
// attribute schema and credentials. See the module dossier README.md.
package directory

import "github.com/VinodAtwal/Asmita/modules/directory/internal/hasher"

// RegisterHashers installs the shipped password KDFs from cfg and selects the
// default (D011 §3.3). It is the exported M1.5 wiring surface: cmd/asmita calls
// it exactly once because internal/hasher is Go-internal to this module.
func RegisterHashers(cfg hasher.Config) error { return hasher.Register(cfg) }

// RegisterHashersFromEnv installs the shipped password KDFs from the
// ASMITA_HASHER_* environment (empty ⇒ ConfigDefault()); cmd/asmita calls it
// once at startup (D011 §3.3, env-only config rule 7).
func RegisterHashersFromEnv() error { return hasher.Register(hasher.ConfigFromEnv()) }
