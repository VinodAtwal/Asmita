package flows

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"

	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/mfa"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// TenantConfigReader reads effective tenant configuration.
type TenantConfigReader interface {
	Effective(ctx context.Context, tenantID string) (interface{}, bool)
}

// PasskeyDeps holds passkey/WebAuthn dependencies.
type PasskeyDeps struct {
	Enabled bool
}

// Passkeys is the passkey management surface behind B5 (032ec §4.1). It is the
// narrow slice of internal/webauthn.PasskeyStore the account pages need — the
// ceremonies themselves stay behind the mounted /webauthn/* handler. A nil seam
// is deny-closed: B5 renders its rows as unavailable and the create CTA
// disabled, never a 500 and never a silent no-op.
type Passkeys interface {
	// ListCredentials returns the subject's credentials for the tenant, with
	// Label populated (000013). An empty slice is a legitimate answer.
	ListCredentials(ctx context.Context, t tenancy.Tenant, subject string) ([]contract.PasskeyCredential, error)
	// RemoveCredential deletes one credential scoped to subject+rpID and
	// returns whether a row existed and how many remain. Idempotent: absent
	// row ⇒ (false, n, nil).
	RemoveCredential(ctx context.Context, t tenancy.Tenant, rpID, subject, id string) (bool, int, error)
	// RenameCredential sets the human label (000013). Idempotent: absent row
	// ⇒ (false, nil).
	RenameCredential(ctx context.Context, t tenancy.Tenant, subject, id, label string) (bool, error)
}

// IdentifierCodes is B4's confirmation-code engine (032ec §9.2/§9.3). It is
// satisfied by *recovery.Service — the code table, the HMAC hashing and the
// notifier are the ones A11/A12 use, so B4 reuses the storage and the delivery
// seam instead of inventing a second one. Nil ⇒ B4's POST fails closed with a
// terminal 500 (never a pending state that cannot be confirmed).
type IdentifierCodes interface {
	// IssueIdentifierChangeCode mints and delivers the confirmation code to
	// `to` after the code row commits.
	IssueIdentifierChangeCode(ctx context.Context, t tenancy.Tenant, subject, typ, to, confirmURL string) error
	// NotifyIdentifierTaken is the taken branch: the same hashing work, no row,
	// and the "already in use" notice instead of a code (D-E6).
	NotifyIdentifierTaken(ctx context.Context, t tenancy.Tenant, typ, to string) error
	// ApplyIdentifierChange consumes the code, applies the pending change
	// through the directory's own transaction, audits it and notifies the
	// removed value. recovery.ErrCodeInvalid is the uniform rejection.
	ApplyIdentifierChange(ctx context.Context, t tenancy.Tenant, subject, typ, code string) (removed string, err error)
}

// AccountAuditor writes the account centre's authn-side audit rows (032ec §8).
// The credential itself lives in the directory — whose own transaction already
// records user.update — so the authn-side action is written AFTER that commit
// by the one authn component in flows that owns a tenant transaction and an
// audit recorder. A nil seam means the change still commits; the caller logs
// the missing row rather than failing a user action over an audit write.
type AccountAuditor interface {
	PasswordChanged(ctx context.Context, t tenancy.Tenant, subject string) error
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
	// FailSignInAttempt (034b §3.1 F1/F2) writes the attempt patch + the
	// authn.login.failed audit row + its paired authn.v1.login.failed fact in
	// ONE transaction (rule 3, Q-A6=B). identifierFP is the caller's
	// notify.Fingerprint — opstorage never sees the raw identifier; "" omits
	// the payload key.
	FailSignInAttempt(ctx context.Context, t tenancy.Tenant, id, reason string, attempts int, identifierFP string) error
	// RecordLoginFailure (034b §3.1 F3/F4) writes the same audit + paired fact
	// WITHOUT touching the attempt columns (a throttle writes nothing to the
	// row) — own transaction.
	RecordLoginFailure(ctx context.Context, t tenancy.Tenant, id, reason string, identifierFP string) error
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

// Recovery is the password-recovery engine (032eb). Nil ⇒ A11/A12 fail closed
// with a terminal 500 — never a form that cannot send, never a reset that did
// not happen.
type Recovery interface {
	// Request handles A11. It returns nil for every user-triggerable outcome
	// (known address, unknown address, dropped transport) so the handler can
	// render ONE response; a non-nil error is an infrastructure fault. confirmURL
	// is the tenant's absolute A12 URL — never derived from r.Host. equalize runs
	// the duration floor on both branches.
	Request(ctx context.Context, t tenancy.Tenant, email, confirmURL string, equalize func()) error
	// Consume handles A12 and returns the subject whose password changed.
	// recovery.ErrCodeInvalid is the uniform expired/used/wrong-code sentinel;
	// a directorycontract.FieldErrors is a policy rejection to re-render.
	Consume(ctx context.Context, t tenancy.Tenant, code, newPassword string) (string, error)
	// Revoke ends every session and token for subject (E15/A post-reset
	// containment) and audits it.
	Revoke(ctx context.Context, t tenancy.Tenant, subject string) error
	// RevokeEnvelope mints the action-bound authority for Revoke: it
	// authorises exactly one action (end every session + token for that
	// subject) inside a short TTL, so a replay is idempotent, not harmful.
	RevokeEnvelope(t tenancy.Tenant, subject string) (string, error)
	// CheckRevokeEnvelope reports whether value authorises Revoke for exactly
	// this tenant + subject and has not expired.
	CheckRevokeEnvelope(t tenancy.Tenant, subject, value string) bool
	// RecordRateLimited (034b §3.1 F7, Q-B3=A) audits the A11 request
	// throttle: authn.recovery.rate_limited with {recipient_fp,
	// outcome:"failure"} (SH-D4's explicit override). It takes the RAW email —
	// recovery fingerprints it internally, so PII stays in the package that
	// already owns it.
	RecordRateLimited(ctx context.Context, t tenancy.Tenant, email string) error
}

// Deps holds dependencies for the flows handler.
type Deps struct {
	Callback func(ctx context.Context, requestID string) string
	Log      interface {
		ErrorContext(context.Context, string, ...any)
	}
	Location          contract.LocationResolver
	TrustedProxyCIDRs []*net.IPNet
	// Attrs is the directory-owned attribute schema surface (032ea §4.1): what
	// A6/A7 may render and the single authority that decides what a submission
	// accepts. Nil ⇒ registration fails closed with a terminal 500 — never an
	// empty form (§7: Fields failure is deny-closed).
	Attrs directorycontract.AttributeSchema
	// Users is the directory-owned self-service write surface (032ea §4.2).
	// Nil ⇒ A6/A7 POSTs fail closed with a terminal 500 (D32) — never a
	// half-created account.
	Users directorycontract.UserWriter
	// Accounts is the directory-owned self-service READ surface (032ea §4.3):
	// A7's GET pre-fills from AccountProfile.UserMetadata, and nextAfterProfile
	// reads the registrant's canonical email for the consent "Signed in as …"
	// line (§8 Q13 = A). Nil ⇒ those paths fail closed with a terminal 500.
	Accounts     directorycontract.UserReader
	TenantConfig TenantConfigReader
	// PasskeyGate is the deployment's WebAuthn capability (026c Q3): when it is
	// not enabled A6's passkey option and A8 are unreachable (032ea §8 Q20=A).
	PasskeyGate PasskeyDeps
	// Passkeys is the passkey MANAGEMENT surface behind B5 (032ec §4.1) — the
	// narrow slice of the ceremony store, not the ceremonies themselves. Nil ⇒
	// B5 renders its rows as unavailable and the create CTA disabled.
	Passkeys Passkeys
	// RPID derives the tenant's relying-party ID from the issuer (032ec §10.3):
	// never from the request. Nil ⇒ B5's remove fails closed.
	RPID     func(ctx context.Context) (string, error)
	StepUp   StepUpChecker
	Sessions SessionResolver
	// SessionRead is the sessions read model (contract.SessionReader) B1 counts
	// and B8 lists. Nil ⇒ those rows render their gap alert, never a blank hub.
	SessionRead contract.SessionReader
	// Revoker is the session write surface (contract.SessionWriter): B3 and B4
	// revoke the subject's OTHER sessions after a credential or identifier
	// change (032ec B3/B4). Nil ⇒ the change still commits; B3 tells the user
	// the other sessions could not be signed out, B4 logs the gap (its notice
	// copy is fixed so the taken/free branches stay indistinguishable).
	Revoker contract.SessionWriter
	// GlobalRevoker is A14's "Sign out everywhere" and B10's containment
	// (023c §7.6) — RevokeAllForSubject, subject-wide. Nil ⇒ those two actions
	// fail closed with a terminal 500 (never a partial sign-out).
	GlobalRevoker contract.GlobalRevoker
	// Clients resolves the RP for A15's attributable mode (032ed §10). It MUST
	// return the client's REGISTERED redirect_uris so the "Return to …" href is
	// an exact allow-list match, never a request value. Nil ⇒ A15 always
	// renders its unattributable branch (terminal, no outbound link).
	Clients contract.ClientReader
	// IdentifierCodes is B4's confirmation-code engine (032ec §9.2/§9.3).
	// Nil ⇒ B4's POST and confirm fail closed with a terminal 500 — never a
	// pending state that cannot be confirmed.
	IdentifierCodes IdentifierCodes
	// AccountAudit records B3's authn-side action (032ec §8). Nil ⇒ the
	// password still changes; the missing row is logged.
	AccountAudit AccountAuditor
	// AccountIdentifiersURL is the tenant's absolute B4 confirm URL for the
	// identifier-change mail (032ec §9.2). It MUST come from the issuer, never
	// from r.Host — the same reason RecoverURL exists. Nil ⇒ B4's POST fails
	// closed with a terminal 500.
	AccountIdentifiersURL func(ctx context.Context) string
	// SessionCreate mints the auto sign-in session at A6 (032ea §8 Q6=A).
	// Nil ⇒ terminal 500 after the user row committed (§8 Q7) — never a
	// session row without a subject.
	SessionCreate SessionCreator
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
	// RegisterLimiter bounds registration attempts per tenant‖identifier (032ea
	// E7). It is a separate instance from LoginLimiter so a registration burst
	// cannot exhaust the sign-in budget. Handler() initialises it when nil.
	RegisterLimiter limiter
	// Recovery is the password-recovery engine (032eb). Nil ⇒ A11/A12 fail
	// closed with a terminal 500.
	Recovery Recovery
	// RecoverURL is the tenant's absolute A12 URL for the recovery mail
	// (032eb §6.3). It MUST come from the issuer, never from r.Host — a
	// spoofed Host header would mail the victim a link to the attacker's
	// domain. Nil ⇒ A11 fails closed with a terminal 500.
	RecoverURL func(ctx context.Context) string
	// RecoveryRequestLimiter bounds A11 attempts per tenant‖email; it is its own
	// instance so a recovery burst cannot exhaust the sign-in budget. Handler()
	// initialises it when nil.
	RecoveryRequestLimiter limiter
	// RecoveryConfirmLimiter bounds A12 attempts per tenant‖client-IP — the
	// bound on guessing a 40-bit code (032eb §6.2). Handler() initialises it
	// when nil.
	RecoveryConfirmLimiter limiter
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

// SessionCreator mints a session for a flow that has no auth request to
// complete (032ea §8 Q6=A — registration auto sign-in). It is self-opening:
// *session.Store.Start runs its own transaction, because directory.users and
// authn.sessions are different data owners (STRUCTURE rule 2). Nil ⇒ a
// registration that reaches the session step fails closed with a terminal 500.
type SessionCreator interface {
	Start(ctx context.Context, in session.NewSession) (session.Session, error)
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
