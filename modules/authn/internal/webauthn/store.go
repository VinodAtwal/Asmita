package webauthn

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

const handleBytes = 32

// PasskeyStore persists WebAuthn users, credentials and ceremony state. Every
// method opens its own tenancy tx (tenancy.Begin) with the supplied tenant.
type PasskeyStore struct {
	pool  *pgxpool.Pool
	audit auditcontract.AuditRecorder
	log   *slog.Logger
}

// NewPasskeyStore returns a store over pool. audit records in-tx audit rows;
// log is optional (nil ⇒ slog.Default).
func NewPasskeyStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) *PasskeyStore {
	if log == nil {
		log = slog.Default()
	}
	return &PasskeyStore{pool: pool, audit: audit, log: log}
}

// EnsureUserHandle returns the stable handle for (tenant, rp_id, subject),
// minting and persisting one (32 random bytes) on first use. Idempotent under
// concurrency (unique constraint + re-read).
func (s *PasskeyStore) EnsureUserHandle(ctx context.Context, t tenancy.Tenant, rpID, subject string) ([]byte, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	handle, err := newHandle()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO authn.webauthn_users (tenant_id, region, id, rp_id, subject, handle)
VALUES ($1, $3, $2, $4, $5, $6)
ON CONFLICT (tenant_id, rp_id, subject) DO NOTHING`,
		t.ID, id, t.Region, rpID, subject, handle); err != nil {
		return nil, err
	}
	var stored []byte
	if err := tx.QueryRow(ctx, `
SELECT handle FROM authn.webauthn_users
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3`,
		t.ID, rpID, subject).Scan(&stored); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return stored, nil
}

// CredentialsForSubject lists a subject's credentials (allow-list login, M2.5).
func (s *PasskeyStore) CredentialsForSubject(ctx context.Context, t tenancy.Tenant, rpID, subject string) ([]*webauthn.Credential, error) {
	rows, err := s.credentialRows(ctx, t, `
SELECT rp_id, id, credential_id, public_key, attestation_type, attestation_format, attestation,
       transport, discoverable, aaguid, sign_count, clone_warning, attachment, flags,
       user_present, user_verified, backup_eligible, backup_state, extensions,
       created_at, last_used_at, label
FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3
ORDER BY created_at, id`, t.ID, rpID, subject)
	if err != nil {
		return nil, err
	}
	out := make([]*webauthn.Credential, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCredential(r))
	}
	return out, nil
}

// CredentialByID resolves a credential in the tenant's RP scope (allow-list
// finish). A miss returns ErrNoCredential (generic, anti-oracle).
func (s *PasskeyStore) CredentialByID(ctx context.Context, t tenancy.Tenant, rpID string, credID []byte) (*webauthn.Credential, string, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var r credentialRow
	var subject string
	if err := scanCredentialRow(tx.QueryRow(ctx, `
SELECT subject, rp_id, id, credential_id, public_key, attestation_type, attestation_format, attestation,
       transport, discoverable, aaguid, sign_count, clone_warning, attachment, flags,
       user_present, user_verified, backup_eligible, backup_state, extensions,
       created_at, last_used_at, label
FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND credential_id = $3`,
		t.ID, rpID, credID), &subject, &r); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", ErrNoCredential
		}
		return nil, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", err
	}
	return toCredential(r), subject, nil
}

// SubjectByHandle resolves the user for a discoverable (passkey) login.
func (s *PasskeyStore) SubjectByHandle(ctx context.Context, t tenancy.Tenant, rpID string, handle []byte) (string, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var subject string
	err = tx.QueryRow(ctx, `
SELECT subject FROM authn.webauthn_users
WHERE tenant_id = $1 AND rp_id = $2 AND handle = $3`,
		t.ID, rpID, handle).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoCredential
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return subject, nil
}

// SaveCredential persists a newly registered credential (registration finish)
// and writes an in-tx audit row (026d §7.6). max caps the subject's credentials
// and is re-checked under the tx (026d §7.1 enrolment abuse guard; a non-positive
// max disables the cap).
func (s *PasskeyStore) SaveCredential(ctx context.Context, t tenancy.Tenant, rpID, subject string, c *webauthn.Credential, max int) (string, error) {
	r := fromCredential(c)
	id, err := ids.New()
	if err != nil {
		return "", err
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if max > 0 {
		// Serialise concurrent enrolments for the same subject with a
		// transaction-scoped advisory lock, then re-check the cap under it.
		if _, err := tx.Exec(ctx, `
SELECT pg_advisory_xact_lock(hashtext($1 || ':' || $2 || ':' || $3))`,
			t.ID, rpID, subject); err != nil {
			return "", err
		}
		var n int
		if err := tx.QueryRow(ctx, `
SELECT count(*) FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3`,
			t.ID, rpID, subject).Scan(&n); err != nil {
			return "", err
		}
		if n >= max {
			return "", ErrCredentialLimit
		}
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO authn.webauthn_credentials (
    tenant_id, id, region, rp_id, subject, credential_id, public_key,
    attestation_type, attestation_format, attestation, transport, discoverable, aaguid,
    sign_count, clone_warning, attachment, flags, user_present, user_verified,
    backup_eligible, backup_state, extensions)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`,
		t.ID, id, t.Region, rpID, subject, r.credentialID, r.publicKey,
		r.attestationType, r.attestationFormat, r.attestation, r.transport, r.discoverable, r.aaguid,
		r.signCount, r.cloneWarning, r.attachment, r.flags, r.userPresent, r.userVerified,
		r.backupEligible, r.backupState, r.extensions); err != nil {
		return "", err
	}
	if err := s.recordPayload(ctx, tx, t, subject, "authn.webauthn.registered", id,
		map[string]any{
			"credential_id":   id,
			"aaguid_name":     aaguidName(aaguidString(r.aaguid)),
			"backup_eligible": r.backupEligible,
			"uv":              r.userVerified,
		}); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

// RecordRegistrationFailed appends the failure audit row (026d §7.8) for a
// registration finish that did not verify. reason is a coarse enum (no detail).
func (s *PasskeyStore) RecordRegistrationFailed(ctx context.Context, t tenancy.Tenant, subject, reason string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.recordPayload(ctx, tx, t, subject, "authn.webauthn.registration_failed", subject,
		map[string]any{"reason": reason}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecordAuthenticationFailed (034b §3.1 F5) appends the audit row for an
// assertion that did not verify — the pair of `authn.webauthn.authenticated`.
// entity is the CEREMONY id (always in scope at both loginFinish failure sites
// and the stable forensics join back to the ceremony row, which carries
// auth_request_id/subject); actor is the subject, or "system" when a
// discoverable login has not resolved one yet. Deliberately diverges from
// RecordRegistrationFailed, whose entity is the subject — registration always
// knows its subject, an authentication failure may not.
func (s *PasskeyStore) RecordAuthenticationFailed(ctx context.Context, t tenancy.Tenant, id, subject, reason string) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	actor := subject
	if actor == "" {
		actor = "system"
	}
	if err := s.recordPayload(ctx, tx, t, actor, "authn.webauthn.authentication_failed", id,
		map[string]any{"reason": reason}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// TouchCredential writes back the mutable fields on a successful login
// (sign_count, clone_warning, flags/user_verified, backup_state, last_used_at),
// compares the observed counter against the stored one to emit the clone-warning
// audit (026d §7.4 — surfaced, never blocking), and appends the `authenticated`
// audit row (026d §7.8), all in one tx. user_verified is monotone
// (uvInitialized): it only ever advances false→true.
func (s *PasskeyStore) TouchCredential(ctx context.Context, t tenancy.Tenant, rpID, subject string, c *webauthn.Credential, amr []string, aal int, discoverable bool) error {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev int64
	var credRowID string
	if err := tx.QueryRow(ctx, `
SELECT sign_count, id FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND credential_id = $3`,
		t.ID, rpID, c.ID).Scan(&prev, &credRowID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoCredential
		}
		return err
	}

	observed := int64(c.Authenticator.SignCount)
	clone := prev > 0 && observed <= prev

	tag, err := tx.Exec(ctx, `
UPDATE authn.webauthn_credentials
SET sign_count      = $3,
    clone_warning   = $4,
    flags           = $5,
    user_present    = $6,
    user_verified   = user_verified OR $7,
    backup_state    = $8,
    last_used_at    = now()
WHERE tenant_id = $1 AND rp_id = $2 AND credential_id = $9`,
		t.ID, rpID, observed, clone,
		[]byte{byte(c.Flags.ProtocolValue())}, c.Flags.UserPresent, c.Flags.UserVerified,
		c.Flags.BackupState, c.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoCredential
	}
	if clone {
		if err := s.recordPayload(ctx, tx, t, subject, "authn.webauthn.clone_warning", subject,
			map[string]any{"credential_id": credRowID, "previous": prev, "observed": observed}); err != nil {
			return err
		}
	}
	if err := s.recordPayload(ctx, tx, t, subject, "authn.webauthn.authenticated", subject,
		map[string]any{"credential_id": credRowID, "amr": amr, "aal": aal, "discoverable": discoverable}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RemoveCredential deletes one credential (idempotent). It returns whether a row
// existed and the remaining count for the subject (last-credential warning).
// RemoveCredential deletes one credential (idempotent), scoped to the subject and
// RP (defence in depth; ownership is also pre-checked by the handler). It returns
// whether a row existed and the remaining count for the subject in that RP
// (last-credential warning).
func (s *PasskeyStore) RemoveCredential(ctx context.Context, t tenancy.Tenant, rpID, subject, id string) (bool, int, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
DELETE FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3 AND id = $4`, t.ID, rpID, subject, id)
	if err != nil {
		return false, 0, err
	}
	existed := tag.RowsAffected() > 0
	var remaining int
	if err := tx.QueryRow(ctx, `
SELECT count(*) FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND rp_id = $2 AND subject = $3`, t.ID, rpID, subject).Scan(&remaining); err != nil {
		return false, 0, err
	}
	if existed {
		if err := s.recordPayload(ctx, tx, t, subject, "authn.webauthn.removed", id,
			map[string]any{"credential_id": id, "remaining": remaining}); err != nil {
			return false, 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return existed, remaining, nil
}

// PutCeremony stores a pending ceremony (kind-specific SessionData) with a
// 5-minute TTL and returns its id.
func (s *PasskeyStore) PutCeremony(ctx context.Context, t tenancy.Tenant, c Ceremony) (string, error) {
	if !validCeremonyKind(c.Kind) {
		return "", fmt.Errorf("%w: ceremony kind %q", ErrNoCeremony, c.Kind)
	}
	id, err := ids.New()
	if err != nil {
		return "", err
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
INSERT INTO authn.webauthn_ceremonies
  (tenant_id, region, id, challenge, rp_id, subject, kind, session_data, auth_request_id, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now() + interval '5 minutes')`,
		t.ID, t.Region, id, c.Challenge, c.RPID, c.Subject, c.Kind, c.SessionData, c.AuthRequestID); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

// TakeCeremony consumes a ceremony by challenge (DELETE ... RETURNING). It is
// single-use and RP-ID-bound: a second call, a wrong RP ID/kind, or an expired
// row returns ErrNoCeremony.
func (s *PasskeyStore) TakeCeremony(ctx context.Context, t tenancy.Tenant, rpID, kind string, challenge []byte) (Ceremony, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return Ceremony{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var c Ceremony
	err = tx.QueryRow(ctx, `
DELETE FROM authn.webauthn_ceremonies
WHERE tenant_id = $1 AND rp_id = $2 AND kind = $3 AND challenge = $4
  AND expires_at > now()
RETURNING id, rp_id, subject, kind, session_data, auth_request_id, expires_at`,
		t.ID, rpID, kind, challenge).
		Scan(&c.ID, &c.RPID, &c.Subject, &c.Kind, &c.SessionData, &c.AuthRequestID, &c.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Ceremony{}, ErrNoCeremony
	}
	if err != nil {
		return Ceremony{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Ceremony{}, err
	}
	c.Challenge = challenge
	return c, nil
}

// ReapCeremonies deletes expired ceremony rows (background tick, system_batch
// pool).
func (s *PasskeyStore) ReapCeremonies(ctx context.Context, t tenancy.Tenant) (int64, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
DELETE FROM authn.webauthn_ceremonies
WHERE tenant_id = $1 AND expires_at <= now()`, t.ID)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ListCredentials is the contract.PasskeyReader read model (M2.5): a subject's
// credentials with no key material and no handle.
func (s *PasskeyStore) ListCredentials(ctx context.Context, t tenancy.Tenant, subject string) ([]contract.PasskeyCredential, error) {
	rows, err := s.credentialRows(ctx, t, `
SELECT rp_id, id, credential_id, public_key, attestation_type, attestation_format, attestation,
       transport, discoverable, aaguid, sign_count, clone_warning, attachment, flags,
       user_present, user_verified, backup_eligible, backup_state, extensions,
       created_at, last_used_at, label
FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND subject = $2
ORDER BY created_at, id`, t.ID, subject)
	if err != nil {
		return nil, err
	}
	out := make([]contract.PasskeyCredential, 0, len(rows))
	for _, r := range rows {
		id := aaguidString(r.aaguid)
		out = append(out, contract.PasskeyCredential{
			ID:             r.id,
			Subject:        subject,
			RPID:           r.rpID,
			Transports:     parseTransportStrings(r.transport),
			Discoverable:   r.discoverable,
			AAGUID:         id,
			AAGUIDName:     aaguidName(id),
			BackupEligible: r.backupEligible,
			BackupState:    r.backupState,
			UserVerified:   r.userVerified,
			SignCount:      r.signCount,
			CloneWarning:   r.cloneWarning,
			Label:          r.label,
			CreatedAt:      r.createdAt,
			LastUsedAt:     r.lastUsedAt,
		})
	}
	return out, nil
}

// CountCredentials is the contract.PasskeyReader count for a subject.
func (s *PasskeyStore) CountCredentials(ctx context.Context, t tenancy.Tenant, subject string) (int, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var n int
	if err := tx.QueryRow(ctx, `
SELECT count(*) FROM authn.webauthn_credentials
WHERE tenant_id = $1 AND subject = $2`, t.ID, subject).Scan(&n); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *PasskeyStore) credentialRows(ctx context.Context, t tenancy.Tenant, query string, args ...any) ([]credentialRow, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanCredentialRows(rows)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func newHandle() ([]byte, error) {
	b := make([]byte, handleBytes)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("authn/webauthn: handle: %w", err)
	}
	return b, nil
}

// recordPayload appends an in-tx, metadata-only audit row (026d §7.6) with a
// metadata-only JSON payload (no secrets; 026d §7.8 field lists). A nil payload
// is written as {}. A nil recorder is a no-op (tests).
// LabelMaxRunes bounds a credential label (032ec §9 U20). Exported so the form
// that collects it renders the same bound the store enforces — one number, two
// callers.
const LabelMaxRunes = 64

// RenameCredential sets the human label B5 shows (000013). Idempotent: an
// absent row answers (false, nil). The label is trimmed, then rejected when it
// exceeds LabelMaxRunes — never truncated silently.
func (s *PasskeyStore) RenameCredential(ctx context.Context, t tenancy.Tenant, subject, id, label string) (bool, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > LabelMaxRunes {
		return false, ErrLabelTooLong
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
UPDATE authn.webauthn_credentials SET label = $4
WHERE tenant_id = $1 AND subject = $2 AND id = $3`,
		t.ID, subject, id, label)
	if err != nil {
		return false, err
	}
	existed := tag.RowsAffected() > 0
	if existed {
		if err := s.recordPayload(ctx, tx, t, subject, "authn.webauthn.renamed", id,
			map[string]any{"credential_id": id}); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return existed, nil
}

func (s *PasskeyStore) recordPayload(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, actor, action, entity string, payload map[string]any) error {
	if s.audit == nil {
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
	return s.audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  id,
		TenantID: t.ID,
		Region:   t.Region,
		Actor:    actor,
		Action:   action,
		Entity:   entity,
		Source:   "authn.webauthn",
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		Payload:  raw,
	})
}
