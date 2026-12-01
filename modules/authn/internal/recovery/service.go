package recovery

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/keystore"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/notify"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

const (
	// codeTTL is E12/A's one-hour window (NIST's 24 h ceiling is the maximum,
	// not the target). A constant, not a tenant-config key (E12/D).
	codeTTL = time.Hour

	// revokeTTL bounds the post-reset "Sign out other devices" envelope (E15/A).
	revokeTTL = 15 * time.Minute

	// crockfordAlphabet is Crockford base32 without I/L/O/U (E12/A): the
	// characters a human confuses with 1/1/0/V never appear in a minted code.
	crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

	revokePrefix = "v1"
)

// identifierResolver is the directory-owned identifier→subject lookup (032a).
// Narrow by design: recovery needs nothing else from the directory's login
// surface, and a nil resolver fails closed (no code is ever issued).
type identifierResolver interface {
	ResolveSubject(ctx context.Context, tenantID, identifier string) (subject string, err error)
}

// passwordSetter is the ONE directory write recovery needs (032ea §4.2): the
// directory enforces the tenant password policy, hashes with argon2id and
// commits outbox + audit in its own transaction. It also CREATES the
// credentials row when none exists, which is why a passkey-only account is
// recoverable (§9 Q2 part 1).
type passwordSetter interface {
	SetPassword(ctx context.Context, tenantID, region, subject, newPassword string) error
}

// identifierApplier is the directory-owned half of a B4 confirmation (032ec
// §9.3): promote the pending value, release the old one, sync the canonical
// contact column — in the directory's own transaction, outbox and audit
// included. Narrow by design: recovery needs nothing else from the writer.
type identifierApplier interface {
	ApplyIdentifierChange(ctx context.Context, tenantID, region, subject, typ string) (removed string, err error)
}

// codeStore is the authn-owned recovery-code store (the *Store above). It is
// an interface only so the service's branch logic can be unit-tested without a
// database; the shipped implementation is the single *Store.
type codeStore interface {
	Issue(ctx context.Context, tx pgx.Tx, tenantID, region, userID, purpose, codeHash string, ttl time.Duration) error
	Consume(ctx context.Context, tx pgx.Tx, tenantID, purpose, codeHash string) (string, error)
	Release(ctx context.Context, tx pgx.Tx, tenantID, codeHash string) error
}

// Service mints, delivers and consumes recovery codes (A11/A12) and the
// identifier-change codes B4 rides on the same table with (§9.2/§9.3).
type Service struct {
	store    codeStore
	pool     *pgxpool.Pool
	ids      identifierResolver
	users    passwordSetter
	applier  identifierApplier
	revoker  contract.GlobalRevoker
	notifier notify.Notifier
	master   keystore.MasterKey
	audit    auditcontract.AuditRecorder
	log      *slog.Logger
	// beginTx opens every authn-side transaction (the mfa.Service pattern):
	// production wires tenancy.Begin over the pool so SET LOCAL app.tenant_id
	// runs under FORCE RLS; tests inject an opener over a fake tx.
	beginTx func(ctx context.Context, t tenancy.Tenant) (pgx.Tx, error)
}

// NewService builds the recovery engine. A nil resolver, password writer,
// identifier applier, notifier or pool is a wiring fault the callers already
// deny-closed on; the service never substitutes a permissive default.
func NewService(store codeStore, pool *pgxpool.Pool, ids identifierResolver, users passwordSetter,
	applier identifierApplier, revoker contract.GlobalRevoker, notifier notify.Notifier,
	master keystore.MasterKey, audit auditcontract.AuditRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{
		store: store, pool: pool, ids: ids, users: users, applier: applier, revoker: revoker,
		notifier: notifier, master: master, audit: audit, log: log,
	}
	s.beginTx = func(ctx context.Context, t tenancy.Tenant) (pgx.Tx, error) {
		return tenancy.Begin(ctx, s.pool, t)
	}
	return s
}

// Request handles A11 for tenant. It ALWAYS returns nil after a uniform
// response has been produced: an unknown address, a dropped transport and a
// real code all answer identically (D-E6, 021c A11). confirmURL is the
// tenant's absolute A12 URL (the caller's issuer-derived value, never r.Host);
// the service appends the code. equalize runs the duration floor (E14/A)
// before returning on BOTH branches — an error return is an infrastructure
// fault and is answered with a terminal 500 by the handler.
func (s *Service) Request(ctx context.Context, t tenancy.Tenant, email, confirmURL string, equalize func()) error {
	if s.ids == nil || s.store == nil {
		return errors.New("recovery: identifier resolver or store not wired")
	}
	fp := notify.Fingerprint(email)
	subject, err := s.ids.ResolveSubject(ctx, t.ID, email)
	switch {
	case errors.Is(err, directorycontract.ErrUserNotFound):
		// Miss branch: no code, no notify, one audit row, same floor. The
		// outcome is declared explicitly (034b §3.2, Q-B10=a): "requested"
		// alone derives Success, but every row here means no code issued.
		if err := s.auditOnly(ctx, t, "system", "tenant/"+t.ID, "authn.recovery.requested",
			map[string]any{"recipient_fp": fp, "outcome": "failure"}); err != nil {
			return err
		}
		equalize()
		return nil
	case err != nil:
		return err
	}

	code, err := newCode()
	if err != nil {
		return err
	}
	hash := s.codeHash(t, code)

	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.store.Issue(ctx, tx, t.ID, t.Region, subject, purposePasswordReset, hash, codeTTL); err != nil {
		return err
	}
	if err := s.recordAudit(ctx, s.audit, tx, t, subject, "user/"+subject,
		"authn.recovery.code_issued", map[string]any{"recipient_fp": fp}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	// Notify AFTER the row commits (E14/A): a transport failure can never leave
	// a code the user cannot see, and it never changes the response (E10/A).
	s.deliver(ctx, t, email, "Reset your password",
		recoveryBody(code, confirmURL, codeTTL), "recovery_request")
	equalize()
	return nil
}

// Consume handles A12 in TWO transactions, deliberately (C1): authn owns
// authn.recovery_codes, the directory owns directory.credentials, and
// STRUCTURE rule 2 forbids one physical tx spanning both. The ordering carries
// the safety property instead of the rollback — the claim commits BEFORE the
// password write can start, so a committed password change never coexists with
// a live code.
//
//  1. authn tx : Consume (atomic claim) + audit authn.recovery.reset. Commit.
//  2. directory: SetPassword — its own tx (policy → argon2id → outbox + audit).
//  3. step-2 failure: authn tx — Release + audit reset_abandoned (append-only).
//
// A failed password policy therefore leaves the code usable; if step 3 itself
// faults the code stays consumed (fail closed — the user requests a new one).
func (s *Service) Consume(ctx context.Context, t tenancy.Tenant, code, newPassword string) (string, error) {
	if s.store == nil || s.users == nil {
		return "", errors.New("recovery: store or password writer not wired")
	}
	hash := s.codeHash(t, code)

	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	subject, err := s.store.Consume(ctx, tx, t.ID, purposePasswordReset, hash)
	if errors.Is(err, ErrCodeInvalid) {
		// The rejection is audited in the same tx it describes (no business
		// write), so the trail is complete without a second transaction.
		if aerr := s.recordAudit(ctx, s.audit, tx, t, "system", "tenant/"+t.ID,
			"authn.recovery.code_rejected", map[string]any{"reason": "invalid_code"}); aerr != nil {
			return "", aerr
		}
		if cerr := tx.Commit(ctx); cerr != nil {
			return "", cerr
		}
		return "", ErrCodeInvalid
	}
	if err != nil {
		return "", err
	}
	if err := s.recordAudit(ctx, s.audit, tx, t, subject, "user/"+subject,
		"authn.recovery.reset", nil); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}

	// Step 2: the directory's own transaction. Never share ours.
	if err := s.users.SetPassword(ctx, t.ID, t.Region, subject, newPassword); err != nil {
		s.release(ctx, t, hash, subject, err)
		return "", err
	}
	return subject, nil
}

// release is step 3: un-claim the code and append the abandoned row. Every
// fault here is logged and swallowed — the password write already failed, so
// the caller must receive THAT error, and the code must stay consumed rather
// than be released unaudited.
func (s *Service) release(ctx context.Context, t tenancy.Tenant, hash, subject string, cause error) {
	tx, err := s.beginTx(ctx, t)
	if err != nil {
		s.log.ErrorContext(ctx, "recovery: release failed (code stays consumed)",
			"tenant_id", t.ID, "subject", subject, "cause", cause, "error", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.store.Release(ctx, tx, t.ID, hash); err != nil {
		s.log.ErrorContext(ctx, "recovery: release failed (code stays consumed)",
			"tenant_id", t.ID, "subject", subject, "cause", cause, "error", err)
		return
	}
	if err := s.recordAudit(ctx, s.audit, tx, t, subject, "user/"+subject,
		"authn.recovery.reset_abandoned", nil); err != nil {
		s.log.ErrorContext(ctx, "recovery: reset_abandoned audit failed (code stays consumed)",
			"tenant_id", t.ID, "subject", subject, "error", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.log.ErrorContext(ctx, "recovery: release commit failed (code stays consumed)",
			"tenant_id", t.ID, "subject", subject, "error", err)
	}
}

// Revoke handles the post-reset "Sign out other devices" action (E15/A): the
// subject-wide containment (023c GlobalRevoker) then one metadata-only
// authn.recovery.revoked_all row. The envelope was already verified by the
// caller, so an error here is a real containment fault and must not be
// reported as success.
func (s *Service) Revoke(ctx context.Context, t tenancy.Tenant, subject string) error {
	if s.revoker == nil {
		return errors.New("recovery: revoker not wired")
	}
	if err := s.revoker.RevokeAllForSubject(ctx, subject); err != nil {
		return err
	}
	// The revoke is its own transaction and already committed; an audit fault
	// is logged and never turns a completed containment into a 500.
	if err := s.auditOnly(ctx, t, subject, "user/"+subject, "authn.recovery.revoked_all", nil); err != nil {
		s.log.ErrorContext(ctx, "recovery: revoked_all audit failed",
			"tenant_id", t.ID, "subject", subject, "error", err)
	}
	return nil
}

// RevokeEnvelope mints "v1.<exp>.<b64url(mac)>" for the post-reset "Sign out
// other devices" action (E15/A): mac = HMAC-SHA256(master,
// "recovery_revoke|"+tenant+"|"+subject+"|"+exp) over the EXISTING master —
// no new env, no new key, and the info string makes it unusable as any other
// envelope (mfa/remember.go's construction, different binding).
func (s *Service) RevokeEnvelope(t tenancy.Tenant, subject string) (string, error) {
	exp := time.Now().Add(revokeTTL).Unix()
	mac := hmac.New(sha256.New, s.master[:])
	mac.Write([]byte("recovery_revoke|" + t.ID + "|" + subject + "|" + strconv.FormatInt(exp, 10)))
	return revokePrefix + "." + strconv.FormatInt(exp, 10) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// CheckRevokeEnvelope parses the envelope, checks exp against now and
// recomputes the mac for THIS tenant + subject (constant-time compare). A
// tampered, expired or re-bound value is false; the handler answers 403 and
// never calls the revoker.
func (s *Service) CheckRevokeEnvelope(t tenancy.Tenant, subject, value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 3 || parts[0] != revokePrefix {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return false
	}
	if time.Now().Unix() > exp {
		return false
	}
	provided, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.master[:])
	mac.Write([]byte("recovery_revoke|" + t.ID + "|" + subject + "|" + strconv.FormatInt(exp, 10)))
	return hmac.Equal(provided, mac.Sum(nil))
}

// deliver sends one message through the notifier and swallows transport
// failures: a dropped mail never changes a response and never un-does a
// committed row (E10/A, E14/A). Only a recipient fingerprint is logged — never
// the address (E11).
func (s *Service) deliver(ctx context.Context, t tenancy.Tenant, to, subject, body, typ string) {
	if s.notifier == nil {
		return
	}
	if err := s.notifier.Notify(ctx, notify.Message{
		TenantID: t.ID,
		To:       to,
		Subject:  subject,
		Body:     body,
		Type:     typ,
	}); err != nil {
		s.log.ErrorContext(ctx, "recovery: notify_failed",
			"tenant_id", t.ID, "recipient_fp", notify.Fingerprint(to), "error", err)
	}
}

// IssueIdentifierChangeCode is B4's ok branch (032ec §9.2): mint a
// purpose='identifier_change' code for the subject, supersede any live code,
// audit the pending change in the same tx, then deliver the code to `to` AFTER
// the row commits (the A11 ordering). typ reaches the audit row; the VALUE
// reaches nothing but the directory's own table.
func (s *Service) IssueIdentifierChangeCode(ctx context.Context, t tenancy.Tenant, subject, typ, to, confirmURL string) error {
	if s.store == nil {
		return errors.New("recovery: store not wired")
	}
	code, err := newCode()
	if err != nil {
		return err
	}
	hash := s.codeHash(t, code)

	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.store.Issue(ctx, tx, t.ID, t.Region, subject, purposeIdentifierChange, hash, codeTTL); err != nil {
		return err
	}
	if err := s.recordAudit(ctx, s.audit, tx, t, subject, "user/"+subject,
		"authn.account.identifier_added", map[string]any{"identifier_type": typ}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.deliver(ctx, t, to, "Confirm your new "+typ,
		identifierChangeBody(typ, code, confirmURL, codeTTL), "identifier_change")
	return nil
}

// NotifyIdentifierTaken is B4's taken branch: the caller must answer with the
// SAME exit as success (D-E6), so this performs the same code-hashing work — the
// loginverify equalizer, no row written — and sends the "already in use" notice
// instead of a code.
func (s *Service) NotifyIdentifierTaken(ctx context.Context, t tenancy.Tenant, typ, to string) error {
	if code, err := newCode(); err == nil {
		_ = s.codeHash(t, code)
	}
	s.deliver(ctx, t, to, "Confirm your new "+typ, identifierTakenBody(typ), "identifier_change")
	return nil
}

// ApplyIdentifierChange confirms B4's pending change in the A12 shape (C1): the
// authn claim commits BEFORE the directory write can start, so a committed
// change never coexists with a live code, and the two data owners keep their
// own transactions (STRUCTURE rule 2).
//
//  1. authn tx : Consume(purpose=identifier_change) — the code must belong to
//     this subject, else the claim is rolled back untouched.
//  2. directory: ApplyIdentifierChange — its own tx (promote → release old →
//     canonical email column → outbox + audit).
//  3. audit    : authn.account.identifier_applied, truthful only after step 2.
//  4. notify   : the value that was removed, so its owner learns it is gone.
//
// A step-2 failure leaves the code consumed (fail closed — the user asks for a
// new one), exactly like A12's release-on-failure posture without the release:
// the directory write is not a user-input verdict here.
func (s *Service) ApplyIdentifierChange(ctx context.Context, t tenancy.Tenant, subject, typ, code string) (string, error) {
	if s.store == nil || s.applier == nil {
		return "", errors.New("recovery: store or identifier applier not wired")
	}
	hash := s.codeHash(t, code)

	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	owner, err := s.store.Consume(ctx, tx, t.ID, purposeIdentifierChange, hash)
	if errors.Is(err, ErrCodeInvalid) {
		if aerr := s.recordAudit(ctx, s.audit, tx, t, "system", "tenant/"+t.ID,
			"authn.recovery.code_rejected", map[string]any{"reason": "invalid_code"}); aerr != nil {
			return "", aerr
		}
		if cerr := tx.Commit(ctx); cerr != nil {
			return "", cerr
		}
		return "", ErrCodeInvalid
	}
	if err != nil {
		return "", err
	}
	if owner != subject {
		_ = tx.Rollback(ctx)
		return "", ErrCodeInvalid
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}

	removed, err := s.applier.ApplyIdentifierChange(ctx, t.ID, t.Region, subject, typ)
	if err != nil {
		return "", err
	}
	if err := s.auditOnly(ctx, t, subject, "user/"+subject, "authn.account.identifier_applied",
		map[string]any{"identifier_type": typ, "removed": removed != ""}); err != nil {
		s.log.ErrorContext(ctx, "recovery: identifier_applied audit failed",
			"tenant_id", t.ID, "subject", subject, "error", err)
	}
	if removed != "" {
		s.deliver(ctx, t, removed, "Your "+typ+" was changed",
			identifierRemovedBody(typ), "identifier_change")
	}
	return removed, nil
}

// codeHash is E13/A: hex(HMAC-SHA256(master, "recovery|<tenant>|<code>")) over
// the canonical form, so the stored value is never a plaintext token and a
// code issued for one tenant can never be replayed in another.
func (s *Service) codeHash(t tenancy.Tenant, code string) string {
	mac := hmac.New(sha256.New, s.master[:])
	mac.Write([]byte("recovery|" + t.ID + "|" + CanonicalCode(code)))
	return hex.EncodeToString(mac.Sum(nil))
}

// RecordRateLimited (034b §3.1 F7, Q-B3=A) audits the A11 request throttle:
// authn.recovery.rate_limited with {recipient_fp, outcome:"failure"} — the
// SH-D4 explicit override (rate_limited alone derives Success; ASVS V16.3.1
// wants throttled attempts recorded). The raw email is fingerprinted HERE so
// PII never leaves the package that already owns it.
func (s *Service) RecordRateLimited(ctx context.Context, t tenancy.Tenant, email string) error {
	return s.auditOnly(ctx, t, "system", "tenant/"+t.ID, "authn.recovery.rate_limited",
		map[string]any{"recipient_fp": notify.Fingerprint(email), "outcome": "failure"})
}

// auditOnly records one metadata-only row in its own transaction (the miss
// path and other audit-only facts).

func (s *Service) auditOnly(ctx context.Context, t tenancy.Tenant, actor, entity, action string, payload map[string]any) error {
	if s.audit == nil {
		return nil
	}
	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.recordAudit(ctx, s.audit, tx, t, actor, entity, action, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PasswordChanged records authn.account.password_changed (032ec §8). The
// credential lives in the directory, whose own transaction already wrote
// user.update; this is the authn-side action an operator filters on. Written
// after that commit through the same audit path B4's identifier actions use —
// there is no authn-side write in a password change to share a transaction
// with, and flows owns neither a pool nor a recorder.
func (s *Service) PasswordChanged(ctx context.Context, t tenancy.Tenant, subject string) error {
	return s.auditOnly(ctx, t, subject, "user/"+subject, "authn.account.password_changed", nil)
}

// recordAudit appends one in-tx, metadata-only row (the mfa/service.go shape).
// No payload ever carries the code, the link or the address.
func (s *Service) recordAudit(ctx context.Context, audit auditcontract.AuditRecorder, tx pgx.Tx, t tenancy.Tenant, actor, entity, action string, payload map[string]any) error {
	if audit == nil {
		return nil
	}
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
	return audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  id,
		TenantID: t.ID,
		Region:   t.Region,
		Actor:    actor,
		Action:   action,
		Entity:   entity,
		Source:   "authn.recovery",
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		Payload:  raw,
	})
}

// newCode mints 8 Crockford chars grouped 4-4 (E12/A). 256 is an exact
// multiple of 32, so one random byte maps to one character with no modulo bias.
func newCode() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("recovery: code entropy: %w", err)
	}
	var b strings.Builder
	b.Grow(9)
	for i, v := range raw {
		if i == 4 {
			b.WriteByte('-')
		}
		b.WriteByte(crockfordAlphabet[int(v)%len(crockfordAlphabet)])
	}
	return b.String(), nil
}

// CanonicalCode normalises user input to the form codeHash signs: upper-case,
// separators dropped, and Crockford's transcription aliases folded (I/L → 1,
// O → 0). Minted codes never contain those letters, so folding can only ever
// help a mistyped code, never collide with a different valid one. Exported so
// A12 pre-fills the field with the same normalisation it will verify against.
func CanonicalCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		switch r {
		case '-', ' ', '\t':
			continue
		case 'I', 'L':
			r = '1'
		case 'O':
			r = '0'
		}
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// recoveryBody renders the plain-text message. The code and the link live here
// and nowhere else: never in an audit payload, an error or a log line (E11).
func recoveryBody(code, confirmURL string, ttl time.Duration) string {
	link := confirmURL
	if link != "" {
		sep := "?"
		if strings.Contains(link, "?") {
			sep = "&"
		}
		link += sep + "code=" + url.QueryEscape(code)
	}
	var b strings.Builder
	b.WriteString("We received a request to reset the password for your Asmita account.\n\n")
	b.WriteString("Your recovery code: " + code + "\n\n")
	if link != "" {
		b.WriteString("Choose a new password here (valid for " + humanTTL(ttl) + "):\n" + link + "\n\n")
	}
	b.WriteString("If you did not request this, you can ignore this email — your password will not change.\n")
	return b.String()
}

func humanTTL(d time.Duration) string {
	if d%time.Hour == 0 {
		return strconv.Itoa(int(d/time.Hour)) + " hour"
	}
	return d.String()
}

// identifierChangeBody renders B4's confirmation message. Like recoveryBody the
// code and the link exist only here — never in an audit payload or a log line.
func identifierChangeBody(typ, code, confirmURL string, ttl time.Duration) string {
	link := confirmURL
	if link != "" {
		sep := "?"
		if strings.Contains(link, "?") {
			sep = "&"
		}
		link += sep + "code=" + url.QueryEscape(code)
	}
	var b strings.Builder
	b.WriteString("We received a request to change the " + typ + " on your Asmita account.\n\n")
	b.WriteString("Your confirmation code: " + code + "\n\n")
	if link != "" {
		b.WriteString("Confirm the change here (valid for " + humanTTL(ttl) + "):\n" + link + "\n\n")
	}
	b.WriteString("If you did not request this, ignore this email — nothing on your account changes.\n")
	return b.String()
}

// identifierTakenBody is the taken branch's message: it names no account and
// carries no code, because nothing was added.
func identifierTakenBody(typ string) string {
	return "This " + typ + " is already in use on another account, so it was not added to yours.\n\n" +
		"If this was you, choose a different value. If not, you can ignore this email.\n"
}

// identifierRemovedBody tells the owner of a replaced value that it no longer
// signs in to this account.
func identifierRemovedBody(typ string) string {
	return "The " + typ + " on your Asmita account was changed, so this address no longer identifies it.\n\n" +
		"If you did not make this change, contact your administrator immediately.\n"
}
