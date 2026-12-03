// Package authn is the module's engine-free wire surface: the composition root
// calls OPRoutes, Seed and RotateSigningKey and never touches the OIDC engine,
// JOSE or the storage internals (D016 §7.13 firewall).
package authn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/ui"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"

	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/config"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/flows"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/loginstub"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mount"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/notify"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/provider"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/recovery"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/saml"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/webauthn"
)

// SessionDefaults are the deployment's baseline token lifetimes the registry
// defaults are seeded from (D017 §5.6).
type SessionDefaults = token.SessionDefaults

// RegisterConfig declares authn's tenant-config keys in the shared registry
// (D017 §5.6). The composition root calls it once at startup, passing the
// env-derived session lifetimes so registry and env defaults cannot diverge.
func RegisterConfig(reg *tenantconfig.Registry, d SessionDefaults) error {
	if err := token.RegisterConfig(reg, d); err != nil {
		return err
	}
	if err := webauthn.RegisterConfig(reg); err != nil {
		return err
	}
	if err := flows.RegisterConfig(reg); err != nil {
		return err
	}
	return mfa.RegisterConfig(reg)
}

// SeedSubject is the subject the conformance seed creates in the directory and
// the login stub authenticates as; both sides must agree (§7.6/§7.8).
const SeedSubject = opstorage.SeedSubject

// Config is the authn boot configuration (§7.9b).
type Config = config.Config

// ConfigFromEnv parses and validates the authn environment.
func ConfigFromEnv() (Config, error) { return config.FromEnv() }

// Enabled reports whether AUTHN_ISSUER_BASE is set; when it is not, the
// composition root mounts no authn route (deny-closed, §7.9b).
func Enabled() bool { return config.Enabled() }

// Deps are the module's collaborators, wired by the composition root.
type Deps struct {
	TenantPool *pgxpool.Pool
	// SystemPool is the BYPASSRLS system_batch pool: it backs the outbox
	// relay drain, the lag checker and the appender's drain-side queries
	// (034a §3.3). The request-path Append runs on the caller's tenant tx.
	SystemPool *pgxpool.Pool
	Tenants    directorycontract.TenantResolver
	Audit      auditcontract.AuditRecorder
	Claims     contract.UserClaims
	Log        *slog.Logger

	// Cache backs the opt-in introspection cache (023d §7.5); the same provider
	// the composition root opens for tenant-config resolution. Optional: when nil
	// the cache stays disabled regardless of a tenant's configured TTL.
	Cache cache.Cache

	// ResolveEffective is the injected tenant-config resolver (D4-A, 018 §5.4):
	// cmd/asmita owns the resolution policy and supplies it; the OP invokes it
	// per request and places the result on the context. Optional: when nil the OP
	// reads its own projection table.
	ResolveEffective func(ctx context.Context, tenantID string) (tenantconfig.Effective, bool)

	// Subjects resolves a SAML assertion's NameID to an existing directory
	// user (D031 D11). Optional: when nil the SAML surface stays deny-closed
	// (contract.DenyAllSubjects) and every SAML login fails closed.
	Subjects contract.SubjectResolver

	// Users is the directory's subject-key lookup. When it is supplied (and
	// no explicit Subjects resolver is), the SAML surface resolves the
	// NameID through it, using the tenant's configured name-id attribute —
	// the generic path every external-identity consumer shares (SCIM and the
	// legacy importers follow in M4).
	Users directorycontract.UserResolver

	// Credentials is the directory-owned password check the sign-in flow
	// consumes (032a seam). Optional: nil ⇒ every credential POST fails
	// closed with a terminal 500 (032c D32) — never "verified".
	Credentials directorycontract.CredentialVerifier

	// Attrs is the directory-owned attribute schema (032ea §4.1): the only
	// authority over what a registration form renders and what it accepts.
	// Optional: nil ⇒ A6/A7 fail closed with a terminal 500.
	Attrs directorycontract.AttributeSchema

	// SelfUsers is the directory-owned self-service write surface (032ea
	// §4.2). `Users` above is the SAML read resolver, so the writer keeps its
	// own name (032ea §11 C30). Optional: nil ⇒ A6/A7 POSTs fail closed.
	SelfUsers directorycontract.UserWriter

	// Account is the directory-owned self-service read model (032ea §4.3).
	// Optional: nil ⇒ A7's pre-fill and the consent identity line fail closed.
	Account directorycontract.UserReader

	// Identifiers is the directory-owned identifier→subject lookup A11 needs
	// (032eb). Optional: nil ⇒ password recovery fails closed with a terminal
	// 500 — never a code for a subject nobody resolved.
	Identifiers directorycontract.IdentifierResolver
}

// OPRoutes returns the tenant-scoped OP + login routes. It fails rather than
// mounting a partially configured provider.
// OPRoutes builds the OP surface. Its third return is the outbox relay's
// logout deliverer (034a §3.7) — non-nil whenever err == nil (provider.New
// runs on every success path) — so the composition root can start the relay
// with the provider that implements it.
func OPRoutes(cfg Config, deps Deps) ([]gwycontract.Route, LogoutDeliverer, error) {
	if err := validate(cfg, deps); err != nil {
		return nil, nil, err
	}
	resolver, err := issuer.New(cfg.IssuerBase, cfg.IssuerMode, cfg.Insecure)
	if err != nil {
		return nil, nil, err
	}
	// appender is the outbox event seam for E1–E10 (034a §3.3): built here
	// from the system pool and threaded into every constructor that emits.
	appender := outbox.NewStore(deps.SystemPool)
	sessions := session.New(deps.TenantPool, deps.Audit, nil, nil, appender)
	sessResolver := session.NewResolver(sessions, deps.Log, !cfg.Insecure)

	store := opstorage.New(opstorage.Config{
		Master:          keystore.MasterKey(cfg.SigningKeyMaster),
		Login:           resolver.LoginURL,
		AccessTokenTTL:  cfg.AccessTokenTTL,
		RefreshTokenTTL: cfg.RefreshTokenTTL,
		JWKSCacheTTL:    cfg.JWKSCacheTTL,
	}, opstorage.Deps{
		Pool:     deps.TenantPool,
		Audit:    deps.Audit,
		Claims:   deps.Claims,
		Log:      deps.Log,
		Sessions: sessions,
		Outbox:   appender,
		Cache:    deps.Cache,
	})
	prov, err := provider.New(provider.Config{
		Insecure:                 cfg.Insecure,
		TokenCryptoKey:           cfg.TokenCryptoKey,
		DefaultLogoutRedirectURI: cfg.DefaultLogoutRedirectURI,
		SupportedSignAlgs:        keystore.SupportedAlgs(),
		AllowInsecureLogout:      cfg.AllowInsecureLogout,
		Log:                      deps.Log,
	}, resolver, store)
	if err != nil {
		return nil, nil, err
	}
	var login http.Handler
	if cfg.LoginStub {
		login = loginstub.Handler(loginstub.Deps{
			Authorizer: store,
			Callback:   prov.CallbackURL,
			Subject:    SeedSubject,
			Log:        deps.Log,
			Location: session.NewTrustedHeaderResolver(session.TrustedHeaderConfig{
				Enabled:      cfg.TrustedProxyHeaders,
				TrustedCIDRs: cfg.TrustedProxyCIDRs,
				Headers: session.TrustedHeaderNames{
					Country: cfg.LocationCountryHeader,
					City:    cfg.LocationCityHeader,
				},
			}),
			TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		})
	}

	// Real flows handler (M2.5) - wire alongside stub for now
	var flowsHandler http.Handler
	location := session.NewTrustedHeaderResolver(session.TrustedHeaderConfig{
		Enabled:      cfg.TrustedProxyHeaders,
		TrustedCIDRs: cfg.TrustedProxyCIDRs,
		Headers: session.TrustedHeaderNames{
			Country: cfg.LocationCountryHeader,
			City:    cfg.LocationCityHeader,
		},
	})

	// SAML Service Provider (D031 M2.6): the SP surface is mounted on the
	// flows router (/saml/metadata, /saml/login, /saml/acs). The subject
	// resolver stays deny-closed until a directory-backed implementation
	// exists — a SAML NameID never provisions an account (D11).
	subjects := deps.Subjects
	if subjects == nil && deps.Users != nil {
		subjects = saml.DirectorySubjects{
			Store: saml.NewPostgresIDPStore(deps.TenantPool, deps.Audit, deps.Log),
			Users: deps.Users,
		}
	}
	if subjects == nil {
		subjects = contract.DenyAllSubjects{}
	}
	samlHandler := saml.NewHandler(saml.Deps{
		Store:    saml.NewPostgresIDPStore(deps.TenantPool, deps.Audit, deps.Log),
		Tracker:  store.Tracker(),
		Builder:  saml.NewBuilder(resolver, deps.TenantPool, keystore.MasterKey(cfg.SigningKeyMaster)),
		Auth:     store,
		Sessions: sessions,
		Subjects: subjects,
		Audit:    deps.Audit,
		Pool:     deps.TenantPool,
		Log:      deps.Log,
		Device: func(r *http.Request) session.SessionInput {
			return session.DeviceInputFrom(r, cfg.TrustedProxyCIDRs, location)
		},
		TrustedCIDRs: cfg.TrustedProxyCIDRs,
		Callback:     prov.CallbackURL,
		Insecure:     cfg.Insecure,
	})

	// flowsHandler = ui.SecurityHeaders(...) (032c D11): the A1/A2/A5 pages
	// carry CSP nonces, so the flows surface is wrapped — the nonce lands on
	// the request context for ui.Page.Nonce.
	//
	// MFA (032d §5.11): the second-factor engine over the corrected store.
	// Deny-closed: no hasher ⇒ no boot (never a silent weak fallback).
	mfaStore := mfa.NewPostgresStore(deps.TenantPool, deps.Audit, deps.Log, appender)
	hasher, err := spi.DefaultHasher()
	if err != nil {
		return nil, nil, err
	}
	mfaSvc := mfa.NewService(mfaStore, deps.TenantPool, keystore.MasterKey(cfg.SigningKeyMaster), hasher, deps.Audit, appender, deps.Log)

	// Passkey factor (026c §7.6): wired only when the deployment can scope an RP
	// ID per tenant (subdomain mode; Q3 deny-closed). Path mode derives an error
	// for every tenant, so we do not mount a handler at all. Derivation runs
	// BEFORE the flows handler because A6's passkey option and A8 both read
	// Passkeys.Enabled (032ea §8 Q20=A).
	deriver, err := webauthn.NewDeriver(cfg.IssuerMode, cfg.IssuerBase, cfg.WebAuthnDevRPID, cfg.Insecure)
	if err != nil {
		return nil, nil, err
	}

	// Password recovery (032eb). The notifier is deny-closed from env
	// (NOTIFIER_TRANSPORT); the engine owns authn.recovery_codes and calls the
	// directory's SetPassword for the one write it needs. A nil Identifiers
	// seam leaves A11 failing closed with a terminal 500.
	notifier, err := notify.FromConfig(notify.Config{
		Transport: cfg.NotifierTransport,
		Addr:      cfg.SMTPAddr,
		From:      cfg.SMTPFrom,
		Username:  cfg.SMTPUsername,
		Password:  cfg.SMTPPassword,
		Timeout:   cfg.SMTPTimeout,
	}, deps.Log)
	if err != nil {
		return nil, nil, err
	}
	recoverySvc := recovery.NewService(
		recovery.NewStore(deps.TenantPool), deps.TenantPool,
		deps.Identifiers, deps.SelfUsers, deps.SelfUsers, store.GlobalRevoker(),
		notifier, keystore.MasterKey(cfg.SigningKeyMaster), deps.Audit, deps.Log,
	)

	// One passkey store serves BOTH the ceremony handler and B5's management
	// seam, so a rename or a removal and the ceremony that created the row can
	// never disagree about which table they mean.
	passkeyStore := webauthn.NewPasskeyStore(deps.TenantPool, deps.Audit, deps.Log)

	flowsHandler = ui.SecurityHeaders(flows.Handler(flows.Deps{
		Callback:          prov.CallbackURL,
		Log:               deps.Log,
		Location:          location,
		TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		PasskeyGate:       flows.PasskeyDeps{Enabled: deriver.Enabled()},
		Passkeys:          passkeyStore,
		RPID: func(ctx context.Context) (string, error) {
			scope, err := deriver.Derive(issuer.SlugFromContext(ctx))
			if err != nil {
				return "", err
			}
			return scope.RPID, nil
		},
		StepUp:          flows.DefaultStepUpChecker{},
		Sessions:        sessResolver,
		SessionRead:     sessions,
		Revoker:         store.SessionWriter(),
		GlobalRevoker:   store.GlobalRevoker(),
		Clients:         store,
		Insecure:        cfg.Insecure,
		SAML:            samlHandler,
		Credentials:     deps.Credentials,
		SignIn:          store,
		Grants:          sessions,
		MFA:             mfaSvc,
		Attrs:           deps.Attrs,
		Users:           deps.SelfUsers,
		Accounts:        deps.Account,
		SessionCreate:   sessions,
		Recovery:        recoverySvc,
		IdentifierCodes: recoverySvc,
		// B3's authn-side audit row rides the recovery service, which already
		// owns a tenant transaction and the audit recorder (032ec §8).
		AccountAudit: recoverySvc,
		// The recovery mail's link comes from the ISSUER, never from r.Host
		// (032eb §6.3): a spoofed Host header must not be able to mail a
		// victim a link pointing at the attacker's domain.
		RecoverURL: func(ctx context.Context) string {
			slug := issuer.SlugFromContext(ctx)
			if slug == "" {
				return ""
			}
			return resolver.Issuer(slug) + "/recover/confirm"
		},
		// B4's confirmation link is the account page that renders the pending
		// block — issuer-derived for the same reason as RecoverURL (032ec §9.2).
		AccountIdentifiersURL: func(ctx context.Context) string {
			slug := issuer.SlugFromContext(ctx)
			if slug == "" {
				return ""
			}
			return resolver.Issuer(slug) + "/account/identifiers"
		},
	}))

	var passkeys http.Handler
	if deriver.Enabled() {
		passkeys = webauthn.NewHandler(webauthn.Deps{
			Deriver:    deriver,
			Manager:    webauthn.NewManager(),
			Store:      passkeyStore,
			Authorizer: store,
			// D5 (033): the shared resolver over the seeded tenant context;
			// constructor default stays DenyAllSessions (D32 posture).
			Sessions: webauthn.SessionsFrom(sessResolver),
			Insecure: cfg.Insecure,
			// §8.1 #4: bind a login ceremony to a live pending request via the
			// OP store's liveness predicate (satisfies webauthn.AuthRequestChecker).
			Requests:          store,
			Effective:         effectiveFromContext,
			Callback:          prov.CallbackURL,
			Log:               deps.Log,
			Location:          location,
			TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		})
	}

	return mount.Deps{
		Issuer:           resolver,
		Tenants:          deps.Tenants,
		Provider:         prov.Handler(),
		Login:            login,
		Flows:            flowsHandler,
		WebAuthn:         passkeys,
		ResolveEffective: deps.ResolveEffective,
		Log:              deps.Log,
	}.Routes(), prov.LogoutDeliverer(), nil
}

// effectiveFromContext reads the tenant-config Effective the mount middleware
// placed on the request context (026c §7.2, D4-A).
func effectiveFromContext(ctx context.Context) (tenantconfig.Effective, bool) {
	return tenantconfig.EffectiveFromContext(ctx)
}

// The OP store satisfies the ceremony-binding seam (026c §8.1 #4): a login
// ceremony is bound to a live pending request through it.
var _ webauthn.AuthRequestChecker = (*opstorage.Storage)(nil)

func validate(cfg Config, deps Deps) error {
	if cfg.IssuerBase == "" {
		return errors.New("authn: AUTHN_ISSUER_BASE is required")
	}
	if cfg.TokenCryptoKey == ([32]byte{}) {
		return errors.New("authn: AUTHN_TOKEN_CRYPTO_KEY is required")
	}
	if cfg.SigningKeyMaster == ([32]byte{}) {
		return errors.New("authn: AUTHN_SIGNING_KEY_MASTER is required")
	}
	if deps.TenantPool == nil {
		return errors.New("authn: tenant pool is required")
	}
	// The outbox appender is built from SystemPool in OPRoutes; a nil pool
	// would defer a nil dereference to the first emission instead of failing
	// at startup (deny-closed, 034a §3.3).
	if deps.SystemPool == nil {
		return errors.New("authn: system pool is required")
	}
	if deps.Tenants == nil || deps.Audit == nil {
		return errors.New("authn: tenant resolver and audit recorder are required")
	}
	return nil
}

// SeedClient is one client the seed ensures exists for a tenant.
type SeedClient struct {
	ClientID     string
	Secret       string
	AppType      string
	RedirectURIs []string
	Scopes       []string
	// DisplayName is the name the consent screen shows (021a §A5); empty ⇒
	// generic copy.
	DisplayName string
}

// SeedConfig describes the conformance fixture (§7.8).
type SeedConfig struct {
	Tenant     tenancy.Tenant
	SigningAlg string
	Clients    []SeedClient
}

// Seed idempotently ensures an active signing key and the listed clients exist
// for cfg.Tenant. It writes authn tables only, on the system pool.
func Seed(ctx context.Context, pool *pgxpool.Pool, cfg SeedConfig, master [32]byte) error {
	if cfg.Tenant.ID == "" {
		return errors.New("authn: seed requires a resolved tenant")
	}
	if _, err := keystore.Generate(ctx, pool, cfg.Tenant, keystore.MasterKey(master), cfg.SigningAlg); err != nil {
		return err
	}
	for _, c := range cfg.Clients {
		var secretHash *string
		if c.Secret != "" {
			hasher, err := spi.DefaultHasher()
			if err != nil {
				return err
			}
			h, err := hasher.HashPassword([]byte(c.Secret))
			if err != nil {
				return err
			}
			secretHash = &h
		}
		scopes := c.Scopes
		if len(scopes) == 0 {
			scopes = []string{"openid", "profile", "email", "offline_access"}
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO authn.clients
				(tenant_id, region, client_id, secret_hash, app_type, redirect_uris, scopes, display_name)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (tenant_id, client_id) DO NOTHING`,
			cfg.Tenant.ID, cfg.Tenant.Region, c.ClientID, secretHash, c.AppType,
			c.RedirectURIs, scopes, c.DisplayName); err != nil {
			return err
		}
	}
	return nil
}

// RotateSigningKey rotates the tenant's OIDC signing keys (035 §3.3): alg != ""
// rotates only that family (minting it when absent); alg == "" rotates every
// active family in one transaction. The outgoing key(s) retire for grace (or go
// straight to retired when force), new keys become active, and expired keys are
// dropped (§7.7). Returns the new kid(s), one per family in algorithm order.
// When rec is non-nil one in-tx audit row is appended (nil ⇒ skip).
func RotateSigningKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master [32]byte, alg string, force bool, grace time.Duration, rec auditcontract.AuditRecorder) ([]string, error) {
	return keystore.Rotate(ctx, pool, tenant, keystore.MasterKey(master), alg, force, grace, rec)
}

// EnsureSAMLKey returns the tenant's SAML Service Provider key, creating it
// when the tenant has none (D031 D13 as amended 2026-10-22 — the SP has its
// own RSA key, so the tenant's OIDC signing algorithm is free to be EdDSA).
// It is an explicit administrative action: the SP's key material is never
// minted on an unauthenticated request path.
func EnsureSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master [32]byte) (string, error) {
	return keystore.EnsureSAMLKey(ctx, pool, tenant, keystore.MasterKey(master))
}

// RotateSAMLKey rotates the tenant's SAML SP key. The tenant's OIDC key is
// untouched: the two lifecycles are independent. When rec is non-nil one
// in-tx audit row is appended (nil ⇒ skip; 035 §3.5).
func RotateSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master [32]byte, force bool, grace time.Duration, rec auditcontract.AuditRecorder) (string, error) {
	return keystore.RotateSAMLKey(ctx, pool, tenant, keystore.MasterKey(master), force, grace, rec)
}

// StartSessionMaintenance runs the session maintenance job (023a §7.8) on the
// system_batch pool: it sweeps absolute/idle-expired sessions to ended and purges
// device PII + rows past retention, then expires recovery codes (032eb §9 Q5 A:
// the SAME ticker — no second scheduler, no second env row). interval <= 0
// disables the job. It returns immediately; the loop stops when ctx is cancelled.
func StartSessionMaintenance(ctx context.Context, systemPool *pgxpool.Pool, audit auditcontract.AuditRecorder, interval time.Duration, log *slog.Logger) {
	if interval <= 0 || systemPool == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	store := session.New(systemPool, audit, nil, nil, nil)
	codes := recovery.NewStore(systemPool)
	go func() {
		log.Info("authn session maintenance started", "interval", interval.String())
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := store.SweepExpired(ctx); err != nil {
					log.Error("authn: session sweep failed", "err", err)
				} else if n > 0 {
					log.Info("authn: sessions expired", "count", n)
				}
				if n, err := store.Purge(ctx); err != nil {
					log.Error("authn: session purge failed", "err", err)
				} else if n > 0 {
					log.Info("authn: sessions purged", "count", n)
				}
				if n, err := codes.Expire(ctx, time.Now().Add(-recoveryRetention)); err != nil {
					log.Error("authn: recovery code expiry failed", "err", err)
				} else if n > 0 {
					log.Info("authn: recovery codes expired", "count", n)
				}
			}
		}
	}()
}

// recoveryRetention is how long a recovery-code row is kept for the audit trail
// after it can no longer be claimed (codes live 1 h). Purging is hygiene, never
// correctness: Consume reads expires_at, so an unswept row is already unusable.
const recoveryRetention = 24 * time.Hour

type readiness struct {
	tenantPool *pgxpool.Pool
	systemPool *pgxpool.Pool
}

// Readiness checks the request-path pool and that at least one tenant has an
// active signing key (§7.9).
func Readiness(tenantPool, systemPool *pgxpool.Pool) gwycontract.Checker {
	return readiness{tenantPool: tenantPool, systemPool: systemPool}
}

func (readiness) Name() string { return "authn" }

func (readiness) Kind() gwycontract.Kind { return gwycontract.KindSubsystem }

func (readiness) Critical() bool { return false }

func (r readiness) Check(ctx context.Context) gwycontract.Result {
	if err := r.tenantPool.Ping(ctx); err != nil {
		return gwycontract.Result{Status: gwycontract.StatusFail, Detail: "tenant pool: " + err.Error()}
	}
	var n int
	err := r.systemPool.QueryRow(ctx, `SELECT count(*) FROM authn.signing_keys WHERE state = 'active' AND purpose = 'oidc'`).Scan(&n)
	switch {
	case err != nil:
		return gwycontract.Result{Status: gwycontract.StatusFail, Detail: err.Error()}
	case n == 0:
		return gwycontract.Result{Status: gwycontract.StatusDegraded, Detail: "no active signing key"}
	default:
		return gwycontract.Result{Status: gwycontract.StatusPass, Detail: fmt.Sprintf("%d active signing keys", n)}
	}
}
