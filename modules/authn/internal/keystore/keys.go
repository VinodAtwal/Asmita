package keystore

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// privateKey is a signing key with a lazy generator so the algorithm decides
// the underlying crypto material (Ed25519, RSA, ECDSA) while the JWK encoding
// and sealing stay algorithm-agnostic (§7.7).
type privateKey interface {
	generate() error
	// signer returns the raw private key for JWK marshalling.
	signer() any
	// public returns the raw public key for JWK marshalling.
	public() any
}

func newPrivateKey(alg string) privateKey {
	switch alg {
	case "RS256", "RS384", "RS512":
		return &rsaKey{}
	case "ES256":
		return &ecdsaKey{curve: elliptic.P256()}
	case "ES384":
		return &ecdsaKey{curve: elliptic.P384()}
	case "ES512":
		return &ecdsaKey{curve: elliptic.P521()}
	default: // EdDSA
		return &ed25519Key{}
	}
}

type ed25519Key struct {
	priv ed25519.PrivateKey
}

func (k *ed25519Key) generate() error {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	k.priv = priv
	return nil
}

func (k *ed25519Key) signer() any { return k.priv }
func (k *ed25519Key) public() any { return k.priv.Public() }

type rsaKey struct {
	priv *rsa.PrivateKey
}

func (k *rsaKey) generate() error {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	k.priv = priv
	return nil
}

func (k *rsaKey) signer() any { return k.priv }
func (k *rsaKey) public() any { return &k.priv.PublicKey }

type ecdsaKey struct {
	curve elliptic.Curve
	priv  *ecdsa.PrivateKey
}

func (k *ecdsaKey) generate() error {
	priv, err := ecdsa.GenerateKey(k.curve, rand.Reader)
	if err != nil {
		return err
	}
	k.priv = priv
	return nil
}

func (k *ecdsaKey) signer() any { return k.priv }
func (k *ecdsaKey) public() any { return &k.priv.PublicKey }

// ErrNoSAMLKey is returned when the tenant has no active key that can sign
// XML-DSig. The SAML SP is disabled for that tenant (D031 D13).
var ErrNoSAMLKey = errors.New("authn: no active RSA signing key for SAML")

const certLifetime = 10 * 365 * 24 * time.Hour

// certificatePEM mints the self-signed X.509 certificate published as the SP's
// KeyDescriptor. Returns "" for key types XML-DSig cannot use (Ed25519), so the
// column stays NULL and the SP refuses to build (fail closed).
func certificatePEM(signer any, kid string) (string, error) {
	cs, ok := signer.(crypto.Signer)
	if !ok {
		return "", nil
	}
	switch cs.Public().(type) {
	case *rsa.PublicKey:
	default:
		// Only RSA keys get a certificate: the SP signs its AuthnRequests with
		// RSA-SHA256 (D031 D7/D13), so a certificate for another key type
		// would advertise a capability the SP cannot use.
		return "", nil
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Asmita SAML SP", OrganizationalUnit: []string{kid}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(certLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, cs.Public(), cs)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), nil
}

// SigningMaterial is the SP's signing input: the tenant's active key unsealed
// and its self-signed certificate (D031 D13). Only RSA is returned — the SP's
// XML-DSig algorithm is RSA-SHA256 (D7).
type SigningMaterial struct {
	KID     string
	Alg     string
	Key     *rsa.PrivateKey
	Cert    *x509.Certificate
	CertPEM []byte
}

// ActiveSigningMaterial reads and unseals the tenant's active **SAML SP** key
// plus its published certificate. It fails closed with ErrNoSAMLKey when the
// tenant has no SP key (the SP key is created by an explicit administrative
// action) or when that key is not RSA / carries no certificate.
func ActiveSigningMaterial(ctx context.Context, pool *pgxpool.Pool, tenant tenancy.Tenant, master MasterKey) (SigningMaterial, error) {
	tx, err := tenancy.Begin(ctx, pool, tenant)
	if err != nil {
		return SigningMaterial{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		kid, alg, sealed string
		certPEM          []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT kid, algorithm, private_jwk, coalesce(certificate_pem, '')
		FROM authn.signing_keys
		WHERE tenant_id = $1 AND state = $2 AND purpose = $3
		ORDER BY created_at DESC LIMIT 1`, tenant.ID, StateActive, PurposeSAML).
		Scan(&kid, &alg, &sealed, &certPEM)
	if errors.Is(err, pgx.ErrNoRows) {
		return SigningMaterial{}, ErrNoSAMLKey
	}
	if err != nil {
		return SigningMaterial{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SigningMaterial{}, err
	}
	switch alg {
	case "RS256", "RS384", "RS512":
	default:
		return SigningMaterial{}, ErrNoSAMLKey
	}
	if len(certPEM) == 0 {
		return SigningMaterial{}, ErrNoSAMLKey
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return SigningMaterial{}, ErrNoSAMLKey
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return SigningMaterial{}, err
	}
	plaintext, err := DecryptPrivate(master, sealed)
	if err != nil {
		return SigningMaterial{}, err
	}
	var jwk jose.JSONWebKey
	if err := json.Unmarshal(plaintext, &jwk); err != nil {
		return SigningMaterial{}, err
	}
	key, ok := jwk.Key.(*rsa.PrivateKey)
	if !ok {
		return SigningMaterial{}, ErrNoSAMLKey
	}
	return SigningMaterial{KID: kid, Alg: alg, Key: key, Cert: cert, CertPEM: certPEM}, nil
}
