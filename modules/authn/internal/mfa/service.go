package mfa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// EventAppender is the 1-method outbox seam this consumer declares (rule 5);
// *outbox.Store satisfies it. Nil ⇒ events are skipped, the audit row still
// written (034a §3.3 nil posture).
type EventAppender interface {
	Append(ctx context.Context, tx pgx.Tx, e evbus.Event) error
}

// ErrFactorRejected is the uniform authn-layer sentinel (032d errata policy):
// every failure the user can trigger — wrong code, window miss, no secret,
// codes exhausted/used — converges here so flows renders one generic copy and
// no error can be used as an existence oracle.
var ErrFactorRejected = errors.New("mfa: factor rejected")

// brandingProductName is the Effective key ui.branding.product_name — read as
// a raw tenantconfig key so this package does not depend on libs/ui for one
// string.
const brandingProductName tenantconfig.Key = "ui.branding.product_name"

// Service is the second-factor engine behind flows.Deps.MFA (032d D13).
// Policy is read per call from tenantconfig.Effective on the ctx (D4-A) — the
// same pure FromEffective the render layer uses, so the two can never disagree.
// Config-absence is deny-closed (D14): an absent Effective is a non-sentinel
// error, never a zero-value "MFA off" decode.
type Service struct {
	store  Store
	pool   *pgxpool.Pool // audit-only tx for the stateless TOTP verify
	master keystore.MasterKey
	hasher spi.PasswordHasher
	audit  auditcontract.AuditRecorder
	outbox EventAppender
	log    *slog.Logger
	// beginTx opens the audit-only verify tx (032d §5.7 F6). Production
	// wires tenancy.Begin over the pool (SET LOCAL + FORCE RLS); unit tests
	// inject an opener over a fake tx so the audit row is assertable without
	// a database (U10).
	beginTx func(ctx context.Context, t tenancy.Tenant) (pgx.Tx, error)
}

func NewService(store Store, pool *pgxpool.Pool, master keystore.MasterKey,
	hasher spi.PasswordHasher, audit auditcontract.AuditRecorder, outbox EventAppender, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{store: store, pool: pool, master: master, hasher: hasher, audit: audit, outbox: outbox, log: log}
	s.beginTx = func(ctx context.Context, t tenancy.Tenant) (pgx.Tx, error) {
		return tenancy.Begin(ctx, s.pool, t)
	}
	return s
}

// policyFrom reads the resolved Effective off the ctx (D4-A/D14). ok=false ⇒
// the caller must fail closed — never a zero-value "off" policy; the
// deny-closed condition itself is logged here (D14) before the non-sentinel
// error propagates to flows.
func (s *Service) policyFrom(ctx context.Context) (Policy, error) {
	eff, ok := tenantconfig.EffectiveFromContext(ctx)
	if !ok {
		s.log.ErrorContext(ctx, "mfa: effective config absent (deny-closed)")
		return Policy{}, errors.New("mfa: effective config absent")
	}
	p := FromEffective(eff)
	if p.Required && !p.TOTPEnabled {
		// D10: misconfigured tenant — no factor available ⇒ challenge
		// impossible. Terminal, never skip, never loop the user (flows
		// logs the propagated error with request context).
		return Policy{}, errors.New("mfa: required but totp disabled (misconfigured tenant)")
	}
	return p, nil
}

// configFrom maps a Policy onto the pquerna Config.
func configFrom(p Policy, issuer string) Config {
	return Config{
		Issuer: issuer,
		Period: uint(p.PeriodSeconds),
		Digits: digitsOf(p.Digits),
		Skew:   uint(p.Window),
	}
}

// digitsOf maps the policy digit count onto the pquerna enum. pquerna v1.4
// ships DigitsSix/DigitsEight consts; 7 is a legal otp.Digits value without a
// const (Digits is an int type — Format handles it).
func digitsOf(n int) otp.Digits {
	switch n {
	case 7:
		return otp.Digits(7)
	case 8:
		return otp.DigitsEight
	default:
		return otp.DigitsSix
	}
}

// HasVerifiedSecret reports whether the subject holds a verified TOTP
// enrolment. Not-found is (false, nil); any store error is an error — flows
// treats it as terminal 500, never "false ⇒ skip".
func (s *Service) HasVerifiedSecret(ctx context.Context, t tenancy.Tenant, subject string) (bool, error) {
	_, verified, err := s.store.GetTOTPSecret(ctx, t, subject)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return verified, nil
}

// Verify checks one submitted factor. mode: "totp" (default) | "backup".
// Returns nil only when the factor passed. All user-triggerable authn
// failures are ErrFactorRejected (uniform); everything else is non-sentinel
// (infra/config) — flows renders terminal 500 and logs it.
func (s *Service) Verify(ctx context.Context, t tenancy.Tenant, subject, code, mode string) error {
	p, err := s.policyFrom(ctx)
	if err != nil {
		return err
	}
	switch mode {
	case "", "totp":
		if err := s.verifyTOTP(ctx, t, subject, NormalizeBackupCode(code), p, false); err != nil {
			return err
		}
		// Stateless verify success: audit-only tx (032d §5.7, F6) — rule 3
		// holds even though the verify itself mutated nothing.
		return s.recordVerified(ctx, t, subject, "totp")
	case "backup":
		return s.verifyBackup(ctx, t, subject, NormalizeBackupCode(code))
	default:
		return fmt.Errorf("mfa: unknown verify mode %q", mode)
	}
}

// verifyTOTP checks the code against the subject's secret. pendingOnly (the
// enrolment confirm path) accepts the unverified row; the challenge path
// requires verified.
func (s *Service) verifyTOTP(ctx context.Context, t tenancy.Tenant, subject, norm string, p Policy, pendingOnly bool) error {
	sealed, verified, err := s.store.GetTOTPSecret(ctx, t, subject)
	if errors.Is(err, ErrNotFound) {
		return ErrFactorRejected // no secret at all — uniform
	}
	if err != nil {
		return err
	}
	if !pendingOnly && !verified {
		return ErrFactorRejected
	}
	if norm == "" {
		return ErrFactorRejected
	}
	plain, err := keystore.Open(s.master, sealed)
	if err != nil {
		return err // infra: sealed blob unopenable — non-sentinel
	}
	if !Verify(norm, string(plain), configFrom(p, p.Issuer)) {
		return ErrFactorRejected
	}
	return nil
}

// verifyBackup iterates the unused hashes (bounded by the policy count),
// verifying each through the injected hasher. First match wins and is marked
// used (its tx carries the verified {"method":"backup"} audit).
func (s *Service) verifyBackup(ctx context.Context, t tenancy.Tenant, subject, norm string) error {
	if norm == "" {
		return ErrFactorRejected
	}
	hashes, err := s.store.GetUnusedBackupCodeHashes(ctx, t, subject)
	if err != nil {
		return err
	}
	for _, h := range hashes {
		ok, err := s.hasher.VerifyPassword(h, []byte(norm))
		if err != nil {
			return fmt.Errorf("mfa: backup hash verify: %w", err)
		}
		if ok {
			if err := s.store.UseBackupCode(ctx, t, subject, h); err != nil {
				if errors.Is(err, ErrCodeUsed) {
					return ErrFactorRejected
				}
				return err
			}
			return nil
		}
	}
	return ErrFactorRejected // no match, including an exhausted set
}

// BeginEnrolment returns the pending TOTP secret: otpauth:// URI + grouped
// base32 manual key. It creates the pending row when absent and reuses it on
// refresh (QR stable). A *verified* row in this state is an invariant
// violation ⇒ non-sentinel error (terminal, logged) — never fail-open.
func (s *Service) BeginEnrolment(ctx context.Context, t tenancy.Tenant, subject, account string) (string, string, error) {
	p, err := s.policyFrom(ctx)
	if err != nil {
		return "", "", err
	}
	issuer := issuerFrom(ctx, p)
	sealed, verified, err := s.store.GetTOTPSecret(ctx, t, subject)
	switch {
	case errors.Is(err, ErrNotFound):
		key, genErr := GenerateSecret(account, configFrom(p, issuer))
		if genErr != nil {
			return "", "", genErr
		}
		sealedKey, sealErr := keystore.Seal(s.master, []byte(key.Secret()))
		if sealErr != nil {
			return "", "", sealErr
		}
		if saveErr := s.store.SaveTOTP(ctx, t, subject, sealedKey); saveErr != nil {
			return "", "", saveErr
		}
		// Re-read so two racing tabs converge on one row (SaveTOTP is
		// DO NOTHING — the loser reads the winner's secret).
		sealed, verified, err = s.store.GetTOTPSecret(ctx, t, subject)
		if errors.Is(err, ErrNotFound) {
			return "", "", err
		}
		if err != nil {
			return "", "", err
		}
		if verified {
			return "", "", errors.New("mfa: invariant: verified secret appeared during enrolment")
		}
	case err != nil:
		return "", "", err
	default:
		if verified {
			return "", "", errors.New("mfa: invariant: verified secret in enrolment state")
		}
	}
	plain, err := keystore.Open(s.master, sealed)
	if err != nil {
		return "", "", err
	}
	uri := QRCodeURI(issuer, account, string(plain))
	return uri, formatManual(string(plain)), nil
}

// ConfirmEnrolment verifies one live code against the pending secret and marks
// it verified (in-tx + authn.mfa.enrolled audit via the store).
func (s *Service) ConfirmEnrolment(ctx context.Context, t tenancy.Tenant, subject, code string) error {
	p, err := s.policyFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.verifyTOTP(ctx, t, subject, NormalizeBackupCode(code), p, true); err != nil {
		return err
	}
	return s.store.MarkTOTPVerified(ctx, t, subject)
}

// IssueBackupCodes replaces the subject's set and returns the plaintext once
// (display-once; only argon2 PHC hashes persist).
func (s *Service) IssueBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) ([]string, error) {
	p, err := s.policyFrom(ctx)
	if err != nil {
		return nil, err
	}
	if p.BackupCodeCount <= 0 {
		return nil, errors.New("mfa: backup codes disabled for tenant")
	}
	plaintext, hashes, err := GenerateBackupCodes(p.BackupCodeCount, s.hasher)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveBackupCodes(ctx, t, subject, hashes); err != nil {
		return nil, err
	}
	return plaintext, nil
}

// HasBackupCodes reports whether any unused code exists — the single caller
// is the backup-codes page's GET refresh detection (032d D12).
func (s *Service) HasBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) (bool, error) {
	hashes, err := s.store.GetUnusedBackupCodeHashes(ctx, t, subject)
	if err != nil {
		return false, err
	}
	return len(hashes) > 0, nil
}

// recordVerified audits a successful stateless TOTP verify in an audit-only
// tx (032d §5.7 F6): the verify itself touched nothing, but the audit still
// shares a real tx so rule 3 holds.
func (s *Service) recordVerified(ctx context.Context, t tenancy.Tenant, subject, method string) error {
	if s.audit == nil {
		return nil
	}
	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := recordAuditPayload(ctx, s.audit, s.outbox, tx, t, subject, "authn.mfa.verified",
		outbox.SubjectMFAVerified, map[string]any{"method": method}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// issuerFrom resolves the otpauth:// label: policy issuer → branding product
// name from Effective → "Asmita" (032d §5.7).
func issuerFrom(ctx context.Context, p Policy) string {
	if p.Issuer != "" {
		return p.Issuer
	}
	if eff, ok := tenantconfig.EffectiveFromContext(ctx); ok {
		if v, ok := eff.Policy(brandingProductName); ok {
			if name, ok := v.(string); ok && strings.TrimSpace(name) != "" {
				return name
			}
		}
	}
	return "Asmita"
}

// formatManual groups a base32 secret into 4-char blocks (JBSW Y3DP EHPK 3PXP)
// for the manual-entry fallback beside the QR.
func formatManual(secret string) string {
	var b strings.Builder
	for i, r := range secret {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// recordAuditPayload appends one in-tx, metadata-only audit row — the shared
// helper both PostgresStore mutations and the Service's audit-only tx use —
// and, when eventSubject is non-empty, the paired outbox fact row sharing the
// same event_id (034 §3 SH-D2; 034a §3.5 E9). eventSubject == "" ⇒ audit-only
// (backup_codes_issued keeps its behavior); a nil appender likewise skips the
// event write (034a §3.3 nil posture).
func recordAuditPayload(ctx context.Context, audit auditcontract.AuditRecorder, appender EventAppender, tx pgx.Tx, t tenancy.Tenant, subject, action, eventSubject string, payload map[string]any) error {
	id, err := ids.New()
	if err != nil {
		return err
	}
	raw := []byte("{}")
	if len(payload) > 0 {
		if raw, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	entry := auditcontract.Entry{
		EventID:  id,
		TenantID: t.ID,
		Region:   t.Region,
		Actor:    subject,
		Action:   action,
		Entity:   "user/" + subject,
		Source:   "authn.mfa",
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		Payload:  raw,
	}
	if err := audit.RecordAudit(ctx, tx, entry); err != nil {
		return err
	}
	if eventSubject == "" || appender == nil {
		return nil
	}
	return appender.Append(ctx, tx, evbus.Event{
		ID:       entry.EventID,
		Type:     eventSubject,
		Source:   outbox.Source,
		CorrID:   entry.CorrID,
		OpID:     entry.OpID,
		TenantID: entry.TenantID,
		Region:   entry.Region,
		Payload:  entry.Payload,
	})
}

// TOTPStatus reads the enrolment state (033 B6): no row ⇒ off; a store
// error propagates (never "off ⇒ skip").
func (s *Service) TOTPStatus(ctx context.Context, t tenancy.Tenant, subject string) (TOTPStatus, error) {
	return s.store.GetTOTPStatus(ctx, t, subject)
}

// DeleteTOTP removes the enrolment with its in-tx authn.mfa.removed audit
// (033 §5.10); absent row ⇒ nil, no audit.
func (s *Service) DeleteTOTP(ctx context.Context, t tenancy.Tenant, subject string) error {
	return s.store.DeleteTOTP(ctx, t, subject)
}

// BackupCodesSaved reports whether an active set exists and is fully
// acknowledged (033 §5.9/B7).
func (s *Service) BackupCodesSaved(ctx context.Context, t tenancy.Tenant, subject string) (bool, error) {
	return s.store.BackupCodesSaved(ctx, t, subject)
}

// AckBackupCodes acknowledges the surviving active rows — idempotent
// presentation state, no audit (033 D17).
func (s *Service) AckBackupCodes(ctx context.Context, t tenancy.Tenant, subject string) error {
	return s.store.AckBackupCodes(ctx, t, subject)
}
