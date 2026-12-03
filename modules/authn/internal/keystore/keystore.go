// Package keystore manages per-tenant signing keys for authn (JWKs): key
// generation, AES-256-GCM sealing of private JWKs at rest, and the
// active→retiring→retired lifecycle. Keys are written by instance jobs on the
// system_batch pool; the request path is SELECT-only and fails closed without
// an active key (D016 §7.7).
package keystore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// queries is satisfied by both *pgxpool.Pool and pgx.Tx, so key writes can run
// either directly or inside a caller's transaction (Rotate).
type queries interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

const (
	StateActive   = "active"
	StateNext     = "next"
	StateRetiring = "retiring"
	StateRetired  = "retired"

	defaultAlg = "EdDSA"

	// PurposeOIDC is the tenant's OIDC/JWS signing key — the one the JWKS
	// publishes (D016 §7.7).
	PurposeOIDC = "oidc"
	// PurposeSAML is the tenant's SAML Service Provider key (D031 D13 as
	// amended 2026-10-22). It is a separate key with its own lifecycle: the
	// SP signs XML-DSig, which needs RSA, and must not dictate the algorithm
	// the tenant's OIDC clients see.
	PurposeSAML = "saml"

	// SAMLAlg is the SP key's algorithm: RSA-SHA256 is the XML-DSig signature
	// method the SP uses (D031 D7).
	SAMLAlg = "RS256"
)

var (
	ErrNoActiveKey    = errors.New("authn: no active signing key")
	ErrUnsupportedAlg = errors.New("authn: unsupported signing algorithm")
)

// MasterKey is the AES-256-GCM master key that seals private JWKs at rest.
type MasterKey [32]byte

func canonicalAlg(alg string) (string, error) {
	if alg == "" {
		return defaultAlg, nil
	}
	switch alg {
	case "EdDSA", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512":
		return alg, nil
	default:
		return "", ErrUnsupportedAlg
	}
}

// Generate returns the tenant's active OIDC signing key for the algorithm
// family alg, creating one when none exists for that algorithm ("" → the
// default family, EdDSA; unknown ⇒ ErrUnsupportedAlg). Idempotent within a
// family: an existing active key is returned unchanged; a lost insert race
// re-selects the surviving winner instead of failing (035 §3.2). The SAML SP
// key is a separate row (PurposeSAML) and is never touched here.
func Generate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey, alg string) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: key generation requires a tenant")
	}
	a, err := canonicalAlg(alg)
	if err != nil {
		return "", err
	}
	var kid string
	err = pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 AND algorithm = $4 LIMIT 1`,
		tenant.ID, StateActive, PurposeOIDC, a).Scan(&kid)
	switch {
	case err == nil:
		return kid, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return "", err
	}
	kid, inserted, err := createKey(ctx, pool, tenant, master, a, StateActive, nil, PurposeOIDC)
	if err != nil {
		return "", err
	}
	if inserted {
		return kid, nil
	}
	// Lost the race to a concurrent Generate: return the winner's kid so no
	// caller ever gets a kid that is not in the database.
	if err := pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 AND algorithm = $4 LIMIT 1`,
		tenant.ID, StateActive, PurposeOIDC, a).Scan(&kid); err != nil {
		return "", err
	}
	return kid, nil
}

// EnsureSAMLKey returns the tenant's active SAML SP key, creating it when the
// tenant has none (idempotent). It is an explicit administrative action —
// never triggered by an unauthenticated request — so the SP's key material is
// never minted on a read path.
func EnsureSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: sp key generation requires a tenant")
	}
	var kid string
	err := pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeSAML).Scan(&kid)
	switch {
	case err == nil:
		return kid, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return "", err
	}
	kid, inserted, err := createKey(ctx, pool, tenant, master, SAMLAlg, StateActive, nil, PurposeSAML)
	if err != nil {
		return "", err
	}
	if inserted {
		return kid, nil
	}
	// Lost the race: re-select the surviving active SAML key (035 §3.2).
	if err := pool.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeSAML).Scan(&kid); err != nil {
		return "", err
	}
	return kid, nil
}

// RotateSAMLKey retires the tenant's active SAML SP key and creates a new one
// (immediately when force, else after grace). The tenant's OIDC key is not
// touched: the two lifecycles are independent (D031 D13 as amended). When rec
// is non-nil one in-tx audit row (authn.signing_key.rotated, purpose=saml) is
// appended before COMMIT; nil ⇒ skip (035 §3.5).
func RotateSAMLKey(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey, force bool, grace time.Duration, rec auditcontract.AuditRecorder) (string, error) {
	if tenant.ID == "" {
		return "", errors.New("authn: sp key rotation requires a tenant")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curKid string
	err = tx.QueryRow(ctx, `
		SELECT kid FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
		tenant.ID, StateActive, PurposeSAML).Scan(&curKid)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return "", err
	default:
		state := StateRetiring
		var retireAfter any = time.Now().UTC().Add(grace)
		if force {
			state = StateRetired
			retireAfter = nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE authn.signing_keys SET state = $2, retire_after = $3
			WHERE tenant_id = $1 AND kid = $4`, tenant.ID, state, retireAfter, curKid); err != nil {
			return "", err
		}
	}
	kid, inserted, err := createKey(ctx, tx, tenant, master, SAMLAlg, StateActive, nil, PurposeSAML)
	if err != nil {
		return "", err
	}
	if !inserted {
		// Lost a concurrent race: take the surviving active SAML key.
		if err := tx.QueryRow(ctx, `
			SELECT kid FROM authn.signing_keys
			WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY created_at DESC LIMIT 1`,
			tenant.ID, StateActive, PurposeSAML).Scan(&kid); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND retire_after IS NOT NULL AND retire_after < now()`,
		tenant.ID, StateRetiring); err != nil {
		return "", err
	}
	if rec != nil {
		if err := appendRotationAudit(ctx, tx, rec, tenant, []string{kid}, SAMLAlg, force, PurposeSAML); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return kid, nil
}

// Rotate retires and re-creates OIDC signing keys in ONE transaction
// (retire → create → prune), so a failure can never leave a family without
// an active key (035 §3.3):
//
//   - alg != "" → rotate ONLY that family (mint it if the tenant has none —
//     nothing is retired in that case).
//   - alg == "" → rotate EVERY family that currently has an active key; if
//     the tenant has none, mint the default family (EdDSA).
//   - force → outgoing rows go straight to 'retired' (gone from the JWKS
//     now); else 'retiring' with retire_after = now()+grace (still published
//     and validating).
//
// Returns the new kid(s) — one per rotated family, in algorithm order. When
// rec is non-nil one in-tx audit row (authn.signing_key.rotated, purpose=oidc)
// is appended before COMMIT; nil ⇒ skip (035 §3.5). The SAML SP key is a
// separate row and is not touched (D031 D13 as amended).
func Rotate(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey, alg string, force bool, grace time.Duration, rec auditcontract.AuditRecorder) ([]string, error) {
	if tenant.ID == "" {
		return nil, errors.New("authn: rotation requires a tenant")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	state := StateRetiring
	var retireAfter any = time.Now().UTC().Add(grace)
	if force {
		state = StateRetired
		retireAfter = nil
	}

	// The families to rotate: the scoped one, or every currently-active
	// family in algorithm order.
	type activeKey struct{ kid, alg string }
	var outgoing []activeKey
	var scoped string // canonical family when alg != "" (035 §3.3)
	if alg != "" {
		a, err := canonicalAlg(alg)
		if err != nil {
			return nil, err
		}
		scoped = a
		var cur activeKey
		err = tx.QueryRow(ctx, `
			SELECT kid, algorithm FROM authn.signing_keys
			WHERE tenant_id = $1 AND state = $2 AND purpose = $3 AND algorithm = $4 LIMIT 1`,
			tenant.ID, StateActive, PurposeOIDC, a).Scan(&cur.kid, &cur.alg)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return nil, err
		default:
			outgoing = append(outgoing, cur)
		}
	} else {
		rows, err := tx.Query(ctx, `
			SELECT kid, algorithm FROM authn.signing_keys
			WHERE tenant_id = $1 AND state = $2 AND purpose = $3 ORDER BY algorithm`,
			tenant.ID, StateActive, PurposeOIDC)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var cur activeKey
			if err := rows.Scan(&cur.kid, &cur.alg); err != nil {
				rows.Close()
				return nil, err
			}
			outgoing = append(outgoing, cur)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	for _, o := range outgoing {
		if _, err := tx.Exec(ctx, `
			UPDATE authn.signing_keys SET state = $2, retire_after = $3
			WHERE tenant_id = $1 AND kid = $4`, tenant.ID, state, retireAfter, o.kid); err != nil {
			return nil, err
		}
	}

	// One replacement per rotated family (same algorithm): the scoped family
	// even when the tenant has none yet — mint it (035 §3.3) — otherwise
	// every outgoing family, or the default family when nothing is active.
	newAlgs := make([]string, 0, max(len(outgoing), 1))
	switch {
	case scoped != "":
		newAlgs = append(newAlgs, scoped)
	case len(outgoing) > 0:
		for _, o := range outgoing {
			newAlgs = append(newAlgs, o.alg)
		}
	default:
		newAlgs = append(newAlgs, defaultAlg)
	}
	newKids := make([]string, 0, len(newAlgs))
	for _, a := range newAlgs {
		kid, inserted, err := createKey(ctx, tx, tenant, master, a, StateActive, nil, PurposeOIDC)
		if err != nil {
			return nil, err
		}
		if !inserted {
			// Lost a concurrent race: take the surviving family winner so
			// every returned kid exists in the database.
			if err := tx.QueryRow(ctx, `
				SELECT kid FROM authn.signing_keys
				WHERE tenant_id = $1 AND state = $2 AND purpose = $3 AND algorithm = $4 LIMIT 1`,
				tenant.ID, StateActive, PurposeOIDC, a).Scan(&kid); err != nil {
				return nil, err
			}
		}
		newKids = append(newKids, kid)
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND retire_after IS NOT NULL AND retire_after < now()`,
		tenant.ID, StateRetiring); err != nil {
		return nil, err
	}
	if rec != nil {
		if err := appendRotationAudit(ctx, tx, rec, tenant, newKids, alg, force, PurposeOIDC); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return newKids, nil
}

// appendRotationAudit writes one in-tx audit row for a key rotation: metadata
// only — the payload carries kid(s) (public identifiers, RFC 7517 §4.5), the
// rotate scope and flags, never key material (035 §3.5, C3).
func appendRotationAudit(ctx context.Context, tx pgx.Tx, rec auditcontract.AuditRecorder, t tenancy.Tenant, kids []string, alg string, force bool, purpose string) error {
	payload, err := json.Marshal(map[string]any{
		"kids":    kids,
		"alg":     alg,
		"force":   force,
		"purpose": purpose,
	})
	if err != nil {
		return err
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	return rec.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  id,
		TenantID: t.ID,
		Region:   t.Region,
		Actor:    "system",
		Action:   "authn.signing_key.rotated",
		Entity:   "tenant/" + t.ID,
		Source:   "authn.keystore",
		CorrID:   gwycontract.RequestID(ctx),
		Payload:  payload,
	})
}

func createKey(ctx context.Context, q queries, tenant tenancy.Tenant, master MasterKey, alg, state string, retireAfter any, purpose string) (string, bool, error) {
	alg, err := canonicalAlg(alg)
	if err != nil {
		return "", false, err
	}
	if purpose == "" {
		purpose = PurposeOIDC
	}
	priv := newPrivateKey(alg)
	if err := priv.generate(); err != nil {
		return "", false, err
	}
	id, err := ids.New()
	if err != nil {
		return "", false, err
	}
	kid := "t" + tenant.ID + "-" + id

	publicJWK, err := jwkJSON(priv.public(), alg, kid)
	if err != nil {
		return "", false, err
	}
	privateJWK, err := jwkJSON(priv.signer(), alg, kid)
	if err != nil {
		return "", false, err
	}
	sealed, err := seal(master, privateJWK)
	if err != nil {
		return "", false, err
	}
	// D031 D13: the SAML SP metadata publishes an X.509 KeyDescriptor, so the
	// SP key carries a self-signed certificate. Only the SP key needs one —
	// it is the only key that signs XML-DSig (RSA only).
	certPEM := ""
	if purpose == PurposeSAML {
		certPEM, err = certificatePEM(priv.signer(), kid)
		if err != nil {
			return "", false, err
		}
	}
	// Targetless DO NOTHING covers every unique constraint (PK, the invariant-A
	// OIDC index from 000016, the SAML index from 000007) with one clause, so
	// a lost race is reported as inserted=false — never a raw 23505 (035 §3.2).
	tag, err := q.Exec(ctx, `
		INSERT INTO authn.signing_keys
			(tenant_id, region, kid, algorithm, private_jwk, public_jwk, state, retire_after, certificate_pem, purpose)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10)
		ON CONFLICT DO NOTHING`,
		tenant.ID, tenant.Region, kid, alg, sealed, string(publicJWK), state, retireAfter, certPEM, purpose)
	if err != nil {
		return "", false, err
	}
	return kid, tag.RowsAffected() == 1, nil
}

func jwkJSON(key any, alg, kid string) ([]byte, error) {
	return json.Marshal(jose.JSONWebKey{Key: key, Algorithm: alg, Use: "sig", KeyID: kid})
}

// Open unseals a base64 nonce||ciphertext blob with the master key (fail closed
// on any tampering). This is the generic opener; DecryptPrivate delegates here.
func Open(master MasterKey, sealedB64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(sealedB64)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(master)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return nil, errors.New("authn: sealed key too short")
	}
	return gcm.Open(nil, raw[:ns], raw[ns:], nil)
}

// DecryptPrivate unseals a private JWK blob with the master key. A tampered or
// foreign blob is an error (fail closed).
func DecryptPrivate(master MasterKey, sealedB64 string) ([]byte, error) {
	return Open(master, sealedB64)
}

// Seal encrypts plain with the master key as a base64 nonce||ciphertext blob —
// the exported wrapper around seal for non-JWK secrets (032d D7: TOTP secrets).
func Seal(master MasterKey, plain []byte) (string, error) { return seal(master, plain) }

func seal(master MasterKey, plain []byte) (string, error) {
	gcm, err := newGCM(master)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, nil)), nil
}

func newGCM(master MasterKey) (cipher.AEAD, error) {
	block, err := aes.NewCipher(master[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SupportedAlgs returns the signing allow-list (no HS*; §7.7).
func SupportedAlgs() []string {
	return []string{"EdDSA", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}
}
