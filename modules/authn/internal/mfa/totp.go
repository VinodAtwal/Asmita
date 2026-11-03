package mfa

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"net/url"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// Config for TOTP
type Config struct {
	Issuer string
	Period uint
	Digits otp.Digits
	Skew   uint
}

// GenerateSecret generates a new TOTP secret
func GenerateSecret(accountName string, cfg Config) (*otp.Key, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      cfg.Issuer,
		AccountName: accountName,
		Period:      cfg.Period,
		Digits:      cfg.Digits,
		SecretSize:  20,
	})
	if err != nil {
		return nil, err
	}
	return key, nil
}

// GenerateSecretKey generates a base32 secret
func GenerateSecretKey() (string, error) {
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret), nil
}

// Verify validates a TOTP code against the real ValidateCustom API, honouring
// the caller's period/digits/skew (032d §5.3 — the old implementation ignored
// cfg and hard-wired Validate's SHA1/30/6 defaults). Skew is pquerna's
// ±window in periods. Algorithm is sealed to SHA1 (RFC 6238 baseline,
// universal authenticator-app support — no algorithm policy key, R2.1).
func Verify(code, secret string, cfg Config) bool {
	valid, err := totp.ValidateCustom(code, secret, time.Now().UTC(), totp.ValidateOpts{
		Period:    cfg.Period,
		Skew:      cfg.Skew,
		Digits:    cfg.Digits,
		Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		return false
	}
	return valid
}

// QRCodeURI generates otpauth URI
func QRCodeURI(issuer, accountName, secret string) string {
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s",
		url.QueryEscape(issuer), url.QueryEscape(accountName), secret, url.QueryEscape(issuer))
}
