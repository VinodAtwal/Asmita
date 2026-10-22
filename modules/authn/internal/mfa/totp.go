package mfa

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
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

func DefaultConfig() Config {
	return Config{
		Issuer: "Asmita",
		Period: 30,
		Digits: otp.DigitsSix,
		Skew:   1,
	}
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

// Verify validates a TOTP code
func Verify(code, secret string, cfg Config) bool {
	return totp.Validate(code, secret)
}

// VerifyWithWindow validates with time skew
func VerifyWithWindow(code, secret string, cfg Config) bool {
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

var ErrInvalidCode = errors.New("invalid totp code")
