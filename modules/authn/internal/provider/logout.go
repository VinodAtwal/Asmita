// Back-channel logout fan-out (D023c §7.4): after a session ends, mint a
// signed logout_token per registered client and POST it. This is the only file
// that may use the engine's oidc/crypto subpackages outside opstorage's storage
// adapter (D016 §7.13 firewall).
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/crypto"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

const (
	// logoutTokenTTL bounds the RP's action window on a logout_token (023c §7.4).
	logoutTokenTTL = 5 * time.Minute
	// logoutRetries bounds the delivery retry: attempts = retries + 1. This is
	// the INNER {1s,4s,16s} ladder; the relay's outer ladder lives in
	// internal/outbox (both pinned, 034a §3.4 GRILL #5 R5-7).
	logoutRetries = 3
)

var errBlockedAddress = errors.New("authn: back-channel logout target is not a public address")

// defaultLogoutBackoff is the 1s/4s/16s ladder from the design.
func defaultLogoutBackoff() []time.Duration {
	return []time.Duration{time.Second, 4 * time.Second, 16 * time.Second}
}

// logoutStore is the narrow slice of opstorage.Storage the fan-out needs. It
// exists so the fan-out is unit-testable without a database; *opstorage.Storage
// satisfies it.
type logoutStore interface {
	LogoutTargets(ctx context.Context, sessionID string) ([]opstorage.LogoutTarget, error)
	SigningKey(ctx context.Context) (op.SigningKey, error)
	RecordAuthnAudit(ctx context.Context, action, actor, entity string, payload []byte) error
}

// logoutFanout mints logout tokens, delivers them and audits the outcome. It
// is the outbox relay's LogoutDeliverer (034a §3.6): one work row in, one
// mint+POST+audit out, errors propagating for the relay's outer backoff.
type logoutFanout struct {
	storage     logoutStore
	resolver    *issuer.Resolver
	log         *slog.Logger
	insecure    bool
	backoff     []time.Duration
	client      *http.Client
	dialTimeout time.Duration
}

func newLogoutFanout(storage logoutStore, resolver *issuer.Resolver, log *slog.Logger, insecure bool, backoff []time.Duration) *logoutFanout {
	if log == nil {
		log = slog.Default()
	}
	if len(backoff) == 0 {
		backoff = defaultLogoutBackoff()
	}
	f := &logoutFanout{
		storage:     storage,
		resolver:    resolver,
		log:         log,
		insecure:    insecure,
		backoff:     backoff,
		dialTimeout: 3 * time.Second,
	}
	f.client = &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext:         f.guardedDial,
			TLSHandshakeTimeout: 3 * time.Second,
		},
	}
	return f
}

// DeliverLogout executes ONE authn.v1.logout.deliver work row (034a §3.6) —
// the outbox relay's LogoutDeliverer. It rebuilds the tenant/issuer context
// the request path used to provide, re-resolves the target on the pool (it may
// have changed since the row was written), and reuses deliver() for the
// mint+POST+audit leg. A vanished target is self-healing (skipped + published);
// a mint/POST failure propagates so the relay reschedules on the outer ladder.
func (f *logoutFanout) DeliverLogout(ctx context.Context, e evbus.Event) error {
	var p opstorage.LogoutDelivery
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		f.log.ErrorContext(ctx, "authn: logout deliver payload invalid",
			"event_id", e.ID, "err", err)
		return err
	}
	if p.SessionID == "" || p.ClientID == "" || p.Subject == "" || p.TenantSlug == "" {
		return errors.New("authn: logout deliver payload incomplete")
	}
	ctx = issuer.WithTenant(ctx, tenancy.Tenant{ID: e.TenantID, Region: e.Region}, p.TenantSlug)
	iss := f.resolver.Issuer(p.TenantSlug)
	targets, err := f.storage.LogoutTargets(ctx, p.SessionID)
	if err != nil {
		f.log.ErrorContext(ctx, "authn: logout target lookup failed",
			"session_id", p.SessionID, "err", err)
		return err
	}
	for _, target := range targets {
		if target.ClientID == p.ClientID {
			return f.deliver(ctx, iss, p.SessionID, p.Subject, target)
		}
	}
	// The client's membership went since the row was written (grant revoked):
	// self-healing — audit the skip and let the row publish.
	f.audit(ctx, "authn.logout.skipped", p.Subject, p.ClientID,
		map[string]any{"client_id": p.ClientID, "sid": p.SessionID, "reason": "client_gone"})
	return nil
}

// deliver mints and POSTs one logout_token. A skip (no/insecure endpoint) is
// success (nil); a mint or POST failure returns the error so the relay
// reschedules the row.
func (f *logoutFanout) deliver(ctx context.Context, iss, sessionID, subject string, target opstorage.LogoutTarget) error {
	if target.URI == "" {
		f.audit(ctx, "authn.logout.skipped", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID, "reason": "no_endpoint"})
		return nil
	}
	if !f.allowedURI(target.URI) {
		f.audit(ctx, "authn.logout.skipped", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID, "reason": "insecure_uri"})
		return nil
	}
	tok, err := f.mint(ctx, iss, subject, target.ClientID, sessionID)
	if err != nil {
		f.log.ErrorContext(ctx, "authn: logout token mint failed", "client_id", target.ClientID, "err", err)
		f.audit(ctx, "authn.logout.delivery_failed", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID, "status": 0})
		return err
	}
	status, err := f.post(ctx, target.URI, tok)
	if err == nil {
		f.audit(ctx, "authn.logout.delivered", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID})
		return nil
	}
	f.log.WarnContext(ctx, "authn: back-channel logout delivery failed",
		"client_id", target.ClientID, "status", status, "err", err)
	f.audit(ctx, "authn.logout.delivery_failed", subject, target.ClientID,
		map[string]any{"client_id": target.ClientID, "sid": sessionID, "status": status})
	return err
}

// mint creates the logout_token with the tenant's active signing key — the same
// key an id_token uses, so the RP validates it against the published JWKS.
func (f *logoutFanout) mint(ctx context.Context, iss, subject, clientID, sessionID string) (string, error) {
	key, err := f.storage.SigningKey(ctx)
	if err != nil {
		return "", err
	}
	// Back-Channel Logout 1.0 §2.1 RECOMMENDS an explicit typ of logout+jwt
	// (RFC 8725 §3.11, cross-JWT confusion); op.SignerFromKey hardcodes the
	// generic JWT an id_token carries, so the signer is built here with the
	// registered type (034a §8 Q-A11).
	signer, err := jose.NewSigner(jose.SigningKey{
		Algorithm: key.SignatureAlgorithm(),
		Key: &jose.JSONWebKey{
			Key:   key.Key(),
			KeyID: key.ID(),
		},
	}, (&jose.SignerOptions{}).WithType("logout+jwt"))
	if err != nil {
		return "", err
	}
	jti, err := ids.New()
	if err != nil {
		return "", err
	}
	claims := oidc.NewLogoutTokenClaims(iss, subject, oidc.Audience{clientID},
		time.Now().Add(logoutTokenTTL), jti, sessionID, 0)
	return crypto.Sign(claims, signer)
}

// post delivers the logout_token with bounded retries; it returns the last
// status (0 when no response was received) and the last error.
func (f *logoutFanout) post(ctx context.Context, target, token string) (int, error) {
	form := url.Values{"logout_token": {token}}.Encode()
	var (
		lastStatus int
		lastErr    error
	)
	for attempt := 0; attempt <= logoutRetries; attempt++ {
		if attempt > 0 {
			delay := f.backoff[min(attempt-1, len(f.backoff)-1)]
			select {
			case <-ctx.Done():
				return lastStatus, ctx.Err()
			case <-time.After(delay):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form))
		if err != nil {
			return lastStatus, err // malformed target: retrying cannot help
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := f.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		// Discard the body; only the status matters.
		_ = resp.Body.Close()
		lastStatus = resp.StatusCode
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp.StatusCode, nil
		}
		lastErr = fmt.Errorf("authn: back-channel logout returned %d", resp.StatusCode)
	}
	return lastStatus, lastErr
}

func (f *logoutFanout) audit(ctx context.Context, action, actor, entity string, payload map[string]any) {
	body, err := json.Marshal(payload)
	if err != nil {
		f.log.ErrorContext(ctx, "authn: logout audit encode failed", "err", err)
		return
	}
	if err := f.storage.RecordAuthnAudit(ctx, action, actor, entity, body); err != nil {
		f.log.ErrorContext(ctx, "authn: logout audit failed", "action", action, "err", err)
	}
}

// allowedURI enforces https (or, in dev, http for loopback/private hosts).
func (f *logoutFanout) allowedURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		if !f.insecure {
			return false
		}
		host := u.Hostname()
		if host == "localhost" {
			return true
		}
		ip := net.ParseIP(host)
		return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
	default:
		return false
	}
}

// guardedDial resolves the target and dials only a vetted IP, re-checking at
// dial time so a DNS rebind between validation and connection cannot redirect
// the request at an internal address (023c §6 threat vector 1).
func (f *logoutFanout) guardedDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: f.dialTimeout}
	var lastErr error
	for _, ip := range ips {
		if !f.allowedIP(ip.IP) {
			lastErr = errBlockedAddress
			continue
		}
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errBlockedAddress
	}
	return nil, lastErr
}

// allowedIP rejects everything that is not a public address. Link-local and
// metadata addresses are rejected unconditionally, even in dev mode.
func (f *logoutFanout) allowedIP(ip net.IP) bool {
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if f.insecure && (ip.IsLoopback() || ip.IsPrivate()) {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return false
	}
	return ip.IsGlobalUnicast()
}
