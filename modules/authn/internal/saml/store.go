package saml

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// ErrNoIDP is returned when the tenant has no enabled SAML IdP configured
// (D031 D8). Every caller fails closed on it.
var ErrNoIDP = errors.New("saml: no enabled idp")

// ErrInvalidConfig is returned for a configuration the SP cannot serve.
var ErrInvalidConfig = errors.New("saml: invalid idp configuration")

// XML-DSig signature algorithm URIs (D7). The allow-list is per tenant and
// defaults to RSA-SHA256; SHA-1 is reachable only by explicit opt-in.
const (
	AlgRSASHA1     = "http://www.w3.org/2000/09/xmldsig#rsa-sha1"
	AlgRSASHA256   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	AlgRSASHA384   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha384"
	AlgRSASHA512   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha512"
	AlgECDSASHA1   = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha1"
	AlgECDSASHA256 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha256"
	AlgECDSASHA384 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha384"
	AlgECDSASHA512 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha512"
)

// XML-DSig **digest** algorithm URIs. The digest is a separate algorithm
// choice from the signature: an IdP may sign with RSA-SHA256 and digest the
// signed content with SHA-1, so D7's "SHA-1 only by explicit opt-in" applies
// to the digest as well (a SHA-1 digest is a SHA-1 use).
const (
	AlgDigestSHA1   = "http://www.w3.org/2000/09/xmldsig#sha1"
	AlgDigestSHA256 = "http://www.w3.org/2001/04/xmlenc#sha256"
	AlgDigestSHA384 = "http://www.w3.org/2001/04/xmldsig-more#sha384"
	AlgDigestSHA512 = "http://www.w3.org/2001/04/xmlenc#sha512"
)

// secureDigests are the digest algorithms accepted without an opt-in.
var secureDigests = map[string]bool{
	AlgDigestSHA256: true,
	AlgDigestSHA384: true,
	AlgDigestSHA512: true,
}

// DefaultSignatureAlgorithms is the fail-closed allow-list (OWASP: no SHA-1).
var DefaultSignatureAlgorithms = []string{AlgRSASHA256}

var knownAlgorithms = map[string]bool{
	AlgRSASHA1: true, AlgRSASHA256: true, AlgRSASHA384: true, AlgRSASHA512: true,
	AlgECDSASHA1: true, AlgECDSASHA256: true, AlgECDSASHA384: true, AlgECDSASHA512: true,
}

// IsSHA1 reports whether an algorithm URI is SHA-1 based (audited at opt-in).
func IsSHA1(alg string) bool {
	return alg == AlgRSASHA1 || alg == AlgECDSASHA1
}

// IDPConfig is the tenant's SAML IdP configuration (D8).
type IDPConfig struct {
	TenantID       tenancy.Tenant
	Region         string
	EntityID       string
	MetadataURL    string
	MetadataXML    []byte
	CertificatePEM string
	SSOURL         string
	NameIDFormat   string
	// NameIDAttribute is the directory attribute the assertion's NameID maps
	// to — per tenant, because every organisation's IdP asserts its own
	// identifier shape (D11, user decision 2026-10-22 Q-B). Empty ⇒ "email".
	NameIDAttribute     string
	SignatureAlgorithms []string
	AttributeMapping    map[string]string
	IdPInitiatedEnabled bool
	Enabled             bool
}

// IDPStore persists SAML IdP configuration, tenant-scoped.
type IDPStore interface {
	// Get returns the config for one IdP entity ID, enabled or not.
	Get(ctx context.Context, t tenancy.Tenant, entityID string) (*IDPConfig, error)
	// List returns every IdP config of the tenant, enabled or not.
	List(ctx context.Context, t tenancy.Tenant) ([]*IDPConfig, error)
	// Enabled returns the tenant's single enabled IdP, or ErrNoIDP.
	Enabled(ctx context.Context, t tenancy.Tenant) (*IDPConfig, error)
	// Upsert writes the config, audits the write, and audits a SHA-1 opt-in.
	Upsert(ctx context.Context, t tenancy.Tenant, cfg *IDPConfig) error
}

// PostgresIDPStore is the authn.saml_idps-backed IDPStore. Every method opens
// its own tenancy tx; writes are audited in the same tx (STRUCTURE rule 3).
type PostgresIDPStore struct {
	pool  *pgxpool.Pool
	audit auditcontract.AuditRecorder
	log   *slog.Logger
}

// NewPostgresIDPStore returns a store over pool.
func NewPostgresIDPStore(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, log *slog.Logger) *PostgresIDPStore {
	if log == nil {
		log = slog.Default()
	}
	return &PostgresIDPStore{pool: pool, audit: audit, log: log}
}

const idpColumns = `entity_id, coalesce(metadata_url,''), coalesce(metadata_xml,''::bytea), coalesce(certificate_pem,''),
	sso_url, name_id_format, name_id_attribute, signature_algorithms, attribute_mapping, idp_initiated_enabled, enabled, region`

func scanIDP(row pgx.Row, t tenancy.Tenant) (*IDPConfig, error) {
	cfg := &IDPConfig{TenantID: t}
	var mapping []byte
	err := row.Scan(&cfg.EntityID, &cfg.MetadataURL, &cfg.MetadataXML, &cfg.CertificatePEM,
		&cfg.SSOURL, &cfg.NameIDFormat, &cfg.NameIDAttribute, &cfg.SignatureAlgorithms, &mapping,
		&cfg.IdPInitiatedEnabled, &cfg.Enabled, &cfg.Region)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoIDP
	}
	if err != nil {
		return nil, err
	}
	if len(mapping) > 0 {
		if err := json.Unmarshal(mapping, &cfg.AttributeMapping); err != nil {
			return nil, fmt.Errorf("saml: attribute_mapping: %w", err)
		}
	}
	cfg.TenantID = t
	return cfg, nil
}

// Get returns the tenant's IdP config for entityID.
func (s *PostgresIDPStore) Get(ctx context.Context, t tenancy.Tenant, entityID string) (*IDPConfig, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	cfg, err := scanIDP(tx.QueryRow(ctx, `
		SELECT `+idpColumns+` FROM authn.saml_idps
		WHERE tenant_id = $1 AND entity_id = $2`, t.ID, entityID), t)
	if err != nil {
		return nil, err
	}
	return cfg, tx.Commit(ctx)
}

// List returns every IdP config of the tenant, oldest first.
func (s *PostgresIDPStore) List(ctx context.Context, t tenancy.Tenant) ([]*IDPConfig, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT `+idpColumns+` FROM authn.saml_idps
		WHERE tenant_id = $1 ORDER BY created_at`, t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*IDPConfig
	for rows.Next() {
		cfg, err := scanIDP(rows, t)
		if err != nil {
			return nil, err
		}
		out = append(out, cfg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

// Enabled returns the tenant's single enabled IdP, or ErrNoIDP.
func (s *PostgresIDPStore) Enabled(ctx context.Context, t tenancy.Tenant) (*IDPConfig, error) {
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	cfg, err := scanIDP(tx.QueryRow(ctx, `
		SELECT `+idpColumns+` FROM authn.saml_idps
		WHERE tenant_id = $1 AND enabled ORDER BY created_at LIMIT 1`, t.ID), t)
	if err != nil {
		return nil, err
	}
	return cfg, tx.Commit(ctx)
}

// Upsert writes the config (one row per tenant+entity_id) and audits the write
// in the same tx. A SHA-1 allow-list entry emits the opt-in audit (D7).
func (s *PostgresIDPStore) Upsert(ctx context.Context, t tenancy.Tenant, cfg *IDPConfig) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	if len(cfg.SignatureAlgorithms) == 0 {
		cfg.SignatureAlgorithms = DefaultSignatureAlgorithms
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	mapping, err := json.Marshal(cfg.AttributeMapping)
	if err != nil {
		return err
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	region := cfg.Region
	if region == "" {
		region = t.Region
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.saml_idps
			(tenant_id, region, id, entity_id, metadata_url, metadata_xml, certificate_pem, sso_url,
			 name_id_format, name_id_attribute, signature_algorithms, attribute_mapping, idp_initiated_enabled, enabled)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6::bytea,''::bytea),NULLIF($7,''),$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (tenant_id, entity_id) DO UPDATE SET
			region = EXCLUDED.region,
			metadata_url = EXCLUDED.metadata_url,
			metadata_xml = EXCLUDED.metadata_xml,
			certificate_pem = EXCLUDED.certificate_pem,
			sso_url = EXCLUDED.sso_url,
			name_id_format = EXCLUDED.name_id_format,
			name_id_attribute = EXCLUDED.name_id_attribute,
			signature_algorithms = EXCLUDED.signature_algorithms,
			attribute_mapping = EXCLUDED.attribute_mapping,
			idp_initiated_enabled = EXCLUDED.idp_initiated_enabled,
			enabled = EXCLUDED.enabled,
			updated_at = now()`,
		t.ID, region, id, cfg.EntityID, cfg.MetadataURL, cfg.MetadataXML, cfg.CertificatePEM,
		cfg.SSOURL, normalizeNameIDFormat(cfg.NameIDFormat), normalizeNameIDAttribute(cfg.NameIDAttribute),
		cfg.SignatureAlgorithms, mapping, cfg.IdPInitiatedEnabled, cfg.Enabled); err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		"idp_entity_id":         cfg.EntityID,
		"enabled":               cfg.Enabled,
		"idp_initiated_enabled": cfg.IdPInitiatedEnabled,
		"name_id_attribute":     normalizeNameIDAttribute(cfg.NameIDAttribute),
		"signature_algorithms":  cfg.SignatureAlgorithms,
	})
	if err != nil {
		return err
	}
	if err := s.recordAudit(ctx, tx, t, ActionIDPConfigChanged, cfg.EntityID, payload); err != nil {
		return err
	}
	for _, alg := range cfg.SignatureAlgorithms {
		if !IsSHA1(alg) {
			continue
		}
		optIn, err := json.Marshal(map[string]any{"idp_entity_id": cfg.EntityID, "algorithm": alg})
		if err != nil {
			return err
		}
		if err := s.recordAudit(ctx, tx, t, ActionAlgorithmOptIn, cfg.EntityID, optIn); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func validateConfig(cfg *IDPConfig) error {
	if cfg == nil {
		return fmt.Errorf("%w: nil config", ErrInvalidConfig)
	}
	if cfg.EntityID == "" || cfg.SSOURL == "" {
		return fmt.Errorf("%w: entity_id and sso_url are required", ErrInvalidConfig)
	}
	if len(cfg.MetadataXML) == 0 && cfg.CertificatePEM == "" {
		return fmt.Errorf("%w: metadata_xml or certificate_pem is required", ErrInvalidConfig)
	}
	for _, alg := range cfg.SignatureAlgorithms {
		if !knownAlgorithms[alg] {
			return fmt.Errorf("%w: unknown signature algorithm %q", ErrInvalidConfig, alg)
		}
	}
	return nil
}

func normalizeNameIDFormat(v string) string {
	if v == "" {
		return "unspecified"
	}
	return v
}

// normalizeNameIDAttribute defaults the NameID's directory attribute to
// "email" — the shape almost every IdP asserts, and the directory's canonical
// contact. A tenant whose IdP asserts something else (an employee number, a
// persistent id) names that attribute key in its registration.
func normalizeNameIDAttribute(v string) string {
	if v == "" {
		return "email"
	}
	return v
}

func (s *PostgresIDPStore) recordAudit(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, action, entity string, payload []byte) error {
	eventID, err := ids.New()
	if err != nil {
		return err
	}
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	return s.audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  eventID,
		Entity:   entity,
		Action:   action,
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: t.ID,
		Region:   t.Region,
		Payload:  payload,
	})
}
