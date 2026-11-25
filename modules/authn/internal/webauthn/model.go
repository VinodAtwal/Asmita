package webauthn

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/metadata"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// credentialRow is the stored shape of authn.webauthn_credentials.
type credentialRow struct {
	id                string
	rpID              string
	credentialID      []byte
	publicKey         []byte
	attestationType   string
	attestationFormat string
	attestation       []byte
	transport         string
	discoverable      bool
	aaguid            []byte
	signCount         int64
	cloneWarning      bool
	attachment        string
	flags             []byte
	userPresent       bool
	userVerified      bool
	backupEligible    bool
	backupState       bool
	extensions        []byte
	createdAt         time.Time
	lastUsedAt        *time.Time
	label             string
}

// Ceremony is the internal ceremony row shape (026b §7.5): the challenge and the
// reconstructed go-webauthn SessionData, single-use and RP-ID-bound. AuthRequestID
// is the pending authorization request the ceremony is bound to (026c §8.1 #4);
// it is empty for registration ceremonies.
type Ceremony struct {
	ID            string
	RPID          string
	Subject       string
	Kind          string // "registration" | "authentication"
	Challenge     []byte
	SessionData   []byte
	AuthRequestID string
	ExpiresAt     time.Time
}

const (
	ceremonyRegistration   = "registration"
	ceremonyAuthentication = "authentication"
)

// validCeremonyKind mirrors the DB CHECK on webauthn_ceremonies.kind, so a bad
// kind fails as a domain error instead of a constraint violation.
func validCeremonyKind(kind string) bool {
	return kind == ceremonyRegistration || kind == ceremonyAuthentication
}

func toCredential(r credentialRow) *webauthn.Credential {
	c := &webauthn.Credential{
		ID:                r.credentialID,
		PublicKey:         r.publicKey,
		AttestationType:   r.attestationType,
		AttestationFormat: r.attestationFormat,
		Transport:         parseTransport(r.transport),
		Flags:             webauthn.NewCredentialFlags(protocol.AuthenticatorFlags(flagByte(r.flags))),
		Authenticator: webauthn.Authenticator{
			AAGUID:       r.aaguid,
			SignCount:    uint32(r.signCount),
			CloneWarning: r.cloneWarning,
			Attachment:   protocol.AuthenticatorAttachment(r.attachment),
		},
	}
	if len(r.attestation) > 0 {
		c.Attestation.Object = r.attestation
	}
	if r.discoverable {
		rk := true
		c.Extensions.RK = &rk
	}
	return c
}

func fromCredential(c *webauthn.Credential) credentialRow {
	return credentialRow{
		credentialID:      c.ID,
		publicKey:         c.PublicKey,
		attestationType:   validAttestationType(c.AttestationType),
		attestationFormat: validAttestationFormat(c.AttestationFormat),
		attestation:       attestationObject(c),
		transport:         formatTransport(c.Transport),
		discoverable:      c.Extensions.RK != nil && *c.Extensions.RK,
		aaguid:            c.Authenticator.AAGUID,
		signCount:         int64(c.Authenticator.SignCount),
		cloneWarning:      c.Authenticator.CloneWarning,
		attachment:        string(c.Authenticator.Attachment),
		flags:             []byte{byte(c.Flags.ProtocolValue())},
		userPresent:       c.Flags.UserPresent,
		userVerified:      c.Flags.UserVerified,
		backupEligible:    c.Flags.BackupEligible,
		backupState:       c.Flags.BackupState,
	}
}

// attestationObject returns the raw attestation blob only when attestation was
// conveyed; a `none` attestation is stored as NULL (026b §4, D6).
func attestationObject(c *webauthn.Credential) []byte {
	if c.AttestationType == "" || c.AttestationType == string(metadata.None) {
		return nil
	}
	return c.Attestation.Object
}

// validAttestationType keeps the library's value when it is a known W3C type and
// otherwise degrades to `none`; it is the Go-side value set the schema no longer
// CHECKs (026b §7.3).
func validAttestationType(v string) string {
	switch metadata.AuthenticatorAttestationType(v) {
	case metadata.None,
		metadata.BasicFull,
		metadata.BasicSurrogate,
		metadata.Ecdaa,
		metadata.AttCA,
		metadata.AnonCA:
		return v
	default:
		return string(metadata.None)
	}
}

// validAttestationFormat keeps the library's value when it is a recognised
// attestation statement format, otherwise "" (unknown/absent).
func validAttestationFormat(v string) string {
	if v == "" || protocol.IsAttestationFormatString(v) {
		return v
	}
	return ""
}

func formatTransport(ts []protocol.AuthenticatorTransport) string {
	if len(ts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ts))
	for _, t := range ts {
		parts = append(parts, string(t))
	}
	return strings.Join(parts, ",")
}

func parseTransport(s string) []protocol.AuthenticatorTransport {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]protocol.AuthenticatorTransport, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, protocol.AuthenticatorTransport(p))
		}
	}
	return out
}

func flagByte(b []byte) byte {
	if len(b) == 0 {
		return 0
	}
	return b[0]
}

// aaguidString renders an AAGUID as a canonical UUID string ("" when unknown).
func aaguidString(b []byte) string {
	if len(b) != 16 {
		return ""
	}
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]))
}

// parseTransportStrings splits the stored comma-separated transport string into
// its parts (contract read model).
func parseTransportStrings(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// pgxRows is the minimal scan surface shared by pgx.Rows.
type pgxRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

// pgxRow is the single-row scan surface shared by pgx.Row.
type pgxRow interface {
	Scan(dest ...any) error
}

// scanCredentialRow scans one row whose leading columns are the credential's
// subject and rp_id, followed by the credentialRow columns (CredentialByID).
func scanCredentialRow(row pgxRow, subject *string, r *credentialRow) error {
	return row.Scan(subject, &r.rpID, &r.id, &r.credentialID, &r.publicKey, &r.attestationType,
		&r.attestationFormat, &r.attestation, &r.transport, &r.discoverable, &r.aaguid,
		&r.signCount, &r.cloneWarning, &r.attachment, &r.flags, &r.userPresent,
		&r.userVerified, &r.backupEligible, &r.backupState, &r.extensions,
		&r.createdAt, &r.lastUsedAt, &r.label)
}

func scanCredentialRows(rows pgxRows) ([]credentialRow, error) {
	var out []credentialRow
	for rows.Next() {
		var r credentialRow
		if err := rows.Scan(&r.rpID, &r.id, &r.credentialID, &r.publicKey, &r.attestationType,
			&r.attestationFormat, &r.attestation, &r.transport, &r.discoverable, &r.aaguid,
			&r.signCount, &r.cloneWarning, &r.attachment, &r.flags, &r.userPresent,
			&r.userVerified, &r.backupEligible, &r.backupState, &r.extensions,
			&r.createdAt, &r.lastUsedAt, &r.label); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
