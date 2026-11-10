package flows

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// AttributeSchemaReader reads the active attribute schema for a tenant.
type AttributeSchemaReader interface {
	// GetActiveSchema returns the compiled schema JSON for the tenant, or nil if none.
	GetActiveSchema(ctx context.Context, tenantID string) ([]byte, error)
}

// TenantConfigReader reads effective tenant configuration.
type TenantConfigReader interface {
	Effective(ctx context.Context, tenantID string) (interface{}, bool)
}

// PasskeyDeps holds passkey/WebAuthn dependencies.
type PasskeyDeps struct {
	Enabled bool
}

// StepUpChecker determines if re-authentication is required for an action.
type StepUpChecker interface {
	Check(ctx context.Context, t tenancy.Tenant, s *session.Session, action string) (needsStepUp bool, err error)
}

// CredentialVerifier is the directory-owned password check (032a; D-S1/D-S2).
// Satisfied by directorycontract.CredentialVerifier.
type CredentialVerifier interface {
	VerifyPassword(ctx context.Context, tenantID, identifier, password string) (subject string, err error)
	// VerifyPasswordForSubject re-checks the password of an ALREADY-KNOWN
	// subject (033 D23 — the /reauth step-up: the subject comes from the
	// verified session, so no identifier is resolved). Uniform
	// ErrInvalidCredentials on every authentication failure (wrong password,
	// inactive/unknown subject, no credential) — never fail-open.
	VerifyPasswordForSubject(ctx context.Context, tenantID, subject, password string) error
}

// SignInStore owns the pending auth request (opstorage.Storage implements it).
// A nil seam is deny-closed: the handler renders the terminal error page.
type SignInStore interface {
	SignInState(ctx context.Context, t tenancy.Tenant, id string) (opstorage.SignInState, error)
	UpdateSignIn(ctx context.Context, t tenancy.Tenant, id string, p opstorage.SignInStep) error
	SetSignInProof(ctx context.Context, t tenancy.Tenant, id string, p opstorage.SignInProof) error
	DenyAuthRequest(ctx context.Context, t tenancy.Tenant, id, reason string) (string, error)
	SetAuthRequestAuthorized(ctx context.Context, t tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) (session.Session, error)
}

// GrantReader reports whether a remembered consent covers the request (D8).
type GrantReader interface {
	GrantCovers(ctx context.Context, subject, clientID string, want []string) (bool, error)
}

// MFA is the second-factor surface (032d D13), satisfied by *mfa.Service.
// Nil ⇒ deny-closed: the moment the tenant policy requires a factor the handler
// renders a terminal 500 — the challenge is NEVER skipped (032c D32). Policy
// "off" never consults this seam.
type MFA interface {
	// HasVerifiedSecret reports whether the subject holds a verified TOTP enrolment.
	HasVerifiedSecret(ctx context.Context, t tenancy.Tenant, subject string) (bool, error)
	// Verify checks one submitted factor. mode: "totp" (default) | "backup".
	// nil only when the factor passed. All authn failures = mfa.ErrFactorRejected
	// (uniform: wrong code, window miss, no secret, codes exhausted/used).
	Verify(ctx context.Context, t tenancy.Tenant, subject, code, mode string) error
	// BeginEnrolment returns the pending TOTP secret: otpauth:// URI + grouped
	// base32 manual key. Creates the pending row when absent; reuses it on
	// refresh (QR stable). A *verified* row in this state is an invariant
	// violation ⇒ non-sentinel error (terminal, logged) — never fail-open.
	BeginEnrolment(ctx context.Context, t tenancy.Tenant, subject, account string) (uri, manual string, err error)
	// ConfirmEnrolment verifies one live code against the pending secret and
	// marks it verified (in-tx + authn.mfa.enrolled audit).
	ConfirmEnrolment(ctx context.Context, t tenancy.Tenant, subject, code string) error
	// IssueBackupCodes replaces the subject's set and returns the plaintext once
	// (display-once; only argon2 PHC hashes persist).
	IssueBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) ([]string, error)
	// HasBackupCodes reports whether any unused code exists — the single caller
	// is the backup-codes page's GET refresh detection (032d §5.9/D12).
	HasBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) (bool, error)
	// TOTPStatus reports the enrolment state (033 B6).
	TOTPStatus(ctx context.Context, t tenancy.Tenant, subject string) (mfa.TOTPStatus, error)
	// DeleteTOTP removes the subject's TOTP row (verified or pending) in-tx with
	// the authn.mfa.removed audit. Idempotent: absent row ⇒ nil.
	DeleteTOTP(ctx context.Context, t tenancy.Tenant, subject string) error
	// BackupCodesSaved reports whether an active set exists and every active
	// row is acknowledged (033 B7).
	BackupCodesSaved(ctx context.Context, t tenancy.Tenant, subject string) (bool, error)
	// AckBackupCodes persists the B7 "saved" acknowledgement (idempotent,
	// presentation state — no audit, 033 D17).
	AckBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) error
	// RememberToken mints the remember-device envelope (033 D18).
	// remember_seconds <= 0 ⇒ ("", 0, nil) — policy disabled, never issued.
	RememberToken(ctx context.Context, t tenancy.Tenant, subject string) (value string, maxAge time.Duration, err error)
	// RememberUsed checks the envelope for subject and, when valid, records
	// authn.mfa.remember_device_used in-tx. Invalid/expired/mismatched/
	// policy-off/audit-fault ⇒ false (deny-closed — no unaudited MFA skip).
	RememberUsed(ctx context.Context, t tenancy.Tenant, subject, value string) bool
}

// Deps holds dependencies for the flows handler.
type Deps struct {
	Callback func(ctx context.Context, requestID string) string
	Log      interface {
		ErrorContext(context.Context, string, ...any)
	}
	Location          contract.LocationResolver
	TrustedProxyCIDRs []*net.IPNet
	AttrSchema        AttributeSchemaReader
	TenantConfig      TenantConfigReader
	Passkeys          PasskeyDeps
	StepUp            StepUpChecker
	Sessions          SessionResolver
	// SAML is the SAML Service Provider surface (D031 M2.6). Nil ⇒ the
	// /saml/* routes are not served (404, deny-closed).
	SAML http.Handler

	// Credentials is the directory-owned password check. Nil ⇒ every credential
	// POST fails closed with a terminal 500 (D32) — never "verified".
	Credentials CredentialVerifier
	// SignIn owns the pending auth request. Nil ⇒ terminal 500 (D32) — never a
	// login form, never the 404 "invalid or expired" copy.
	SignIn SignInStore
	// Grants reports whether a remembered consent covers a request. Nil ⇒
	// needsConsent is always true (always ask; D32/N4).
	Grants GrantReader

	// LoginLimiter bounds credential attempts per identifier (032c D9, Q2=A).
	// Handler() initialises it when nil.
	LoginLimiter limiter
	// ReauthLimiter bounds step-up attempts per subject (033 D13) — a separate
	// limiter instance from LoginLimiter/MFALimiter (own key space: tenant‖subject).
	// Handler() initialises it when nil.
	ReauthLimiter limiter
	// Insecure is the AUTHN_INSECURE flag (033 D1): cookie Secure = !Insecure.
	Insecure bool
	// MFA is the second-factor engine (032d D13). Nil ⇒ deny-closed: policy
	// "required" renders a terminal 500 — the challenge is never skipped.
	// Policy "off" never consults the seam.
	MFA MFA
	// MFALimiter bounds second-factor attempts per subject (032d §5.9). It is
	// a separate limiter instance from LoginLimiter (own key space + window).
	// Handler() initialises it when nil.
	MFALimiter limiter
}

// limiter is the narrow slice of internal/ratelimit.RateLimiter the login flow
// uses — kept as an interface so unit tests need no real limiter table.
type limiter interface {
	Allow(key string) bool
}

// SessionResolver resolves the browser session for the account surface
// (033 D5). Reauthenticate/EndSession are the step-up and logout writes.
type SessionResolver interface {
	Resolve(r *http.Request) (*session.Session, error)
	Reauthenticate(ctx context.Context, id, action string) error
	EndSession(ctx context.Context, id, reason string) error
}

// DenyAllSessions is the deny-closed default wired by Handler() when no
// resolver is injected (033 D5/B1): Resolve answers (nil, nil) for every
// "no session" class so an unwired harness reaches the D22 302 instead of a
// 500 (I20); the write seams always error — never a silent no-op.
type DenyAllSessions struct{}

func (DenyAllSessions) Resolve(r *http.Request) (*session.Session, error) {
	return nil, nil
}

func (DenyAllSessions) Reauthenticate(context.Context, string, string) error {
	return errors.New("flows: session resolver not wired")
}

func (DenyAllSessions) EndSession(context.Context, string, string) error {
	return errors.New("flows: session resolver not wired")
}
