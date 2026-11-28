package mfa

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
)

// rememberPrefix versions the remember-device envelope (033 D18).
const rememberPrefix = "v1"

// rememberSign binds the envelope to tenant + subject + expiry. The subject is
// recomputed at check, never carried in the cookie value (no PII in cookie).
func (s *Service) rememberSign(t tenancy.Tenant, subject string, exp int64) []byte {
	mac := hmac.New(sha256.New, s.master[:])
	mac.Write([]byte("remember|" + t.ID + "|" + subject + "|" + strconv.FormatInt(exp, 10)))
	return mac.Sum(nil)
}

// RememberToken mints "v1.<exp>.<b64url(mac)>" (033 D18).
// mac = HMAC-SHA256(s.master, "remember|"+tenantID+"|"+subject+"|"+exp) — the
// Service's EXISTING master (wired from cfg.SigningKeyMaster): no new env, no
// new key. remember_seconds <= 0 ⇒ ("", 0, nil) — policy disabled, never
// issued. Also records authn.mfa.remember_device_issued {"seconds":N} in an
// audit-only tx (the existing beginTx pattern from Service.Verify); an audit
// fault returns the error so flows never persists an unrecorded token.
func (s *Service) RememberToken(ctx context.Context, t tenancy.Tenant, subject string) (string, time.Duration, error) {
	p, err := s.policyFrom(ctx)
	if err != nil {
		return "", 0, err
	}
	if p.RememberSeconds <= 0 {
		return "", 0, nil
	}
	exp := time.Now().Add(time.Duration(p.RememberSeconds) * time.Second).Unix()
	value := rememberPrefix + "." + strconv.FormatInt(exp, 10) + "." +
		base64.RawURLEncoding.EncodeToString(s.rememberSign(t, subject, exp))

	if err := s.recordRemember(ctx, t, subject, "authn.mfa.remember_device_issued",
		map[string]any{"seconds": p.RememberSeconds}); err != nil {
		return "", 0, err
	}
	return value, time.Duration(p.RememberSeconds) * time.Second, nil
}

// RememberUsed parses the envelope, checks exp against now, recomputes the mac
// for THIS subject (constant-time compare) and requires policy
// remember_seconds > 0 (a flipped-off window kills existing cookies
// instantly — D18). Valid ⇒ records authn.mfa.remember_device_used {} and
// returns true; if that audit write fails ⇒ false (F10: deny-closed — no
// unaudited MFA skip). Invalid format, bad mac, expired, policy off or
// config-absent ⇒ false. Never logs the value.
func (s *Service) RememberUsed(ctx context.Context, t tenancy.Tenant, subject, value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 3 || parts[0] != rememberPrefix {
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
	if !hmac.Equal(provided, s.rememberSign(t, subject, exp)) {
		return false
	}
	p, err := s.policyFrom(ctx)
	if err != nil || p.RememberSeconds <= 0 {
		return false
	}
	if err := s.recordRemember(ctx, t, subject, "authn.mfa.remember_device_used",
		map[string]any{}); err != nil {
		s.log.ErrorContext(ctx, "mfa: remember_device_used audit failed (deny)", "error", err)
		return false
	}
	return true
}

// recordRemember appends one in-tx, metadata-only remember audit row through
// the existing audit-only tx pattern (service.go recordVerified).
func (s *Service) recordRemember(ctx context.Context, t tenancy.Tenant, subject, action string, payload map[string]any) error {
	if s.audit == nil {
		return nil
	}
	tx, err := s.beginTx(ctx, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := recordAuditPayload(ctx, s.audit, s.outbox, tx, t, subject, action, "",
		payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
