package keystore

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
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
