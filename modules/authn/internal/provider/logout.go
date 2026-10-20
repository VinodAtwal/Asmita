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

	"github.com/zitadel/oidc/v3/pkg/crypto"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/opstorage"
)

const (
	// logoutTokenTTL bounds the RP's action window on a logout_token (023c §7.4).
	logoutTokenTTL = 5 * time.Minute
	// logoutRetries bounds the delivery retry: attempts = retries + 1.
	logoutRetries = 3
	// logoutConcurrent bounds in-flight fan-out goroutines per instance; the
	// session end itself never blocks on a slow RP (023c §7.4 ordering).
	logoutConcurrent = 32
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

// logoutFanout mints logout tokens, delivers them and audits the outcome. It is
// wired into opstorage as the SessionEndNotifier (§7.1).
type logoutFanout struct {
	storage     logoutStore
	resolver    *issuer.Resolver
	log         *slog.Logger
	insecure    bool
	backoff     []time.Duration
	client      *http.Client
	sem         chan struct{}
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
		sem:         make(chan struct{}, logoutConcurrent),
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

// SessionEnded implements opstorage.SessionEndNotifier. It is non-blocking: a
// saturated instance drops the notification with a log rather than stalling the
// (already committed) session end.
func (f *logoutFanout) SessionEnded(ctx context.Context, tenant, sessionID, subject string) {
	select {
	case f.sem <- struct{}{}:
	default:
		f.log.WarnContext(ctx, "authn: back-channel logout fan-out saturated; dropping",
			"tenant", tenant, "session_id", sessionID)
		return
	}
	// The ending request may return before the RP answers; keep its values but
	// drop its cancellation (§7.4 ordering).
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer func() { <-f.sem }()
		f.run(ctx, tenant, sessionID, subject)
	}()
}

func (f *logoutFanout) run(ctx context.Context, tenant, sessionID, subject string) {
	targets, err := f.storage.LogoutTargets(ctx, sessionID)
	if err != nil {
		f.log.ErrorContext(ctx, "authn: logout target lookup failed", "tenant", tenant, "session_id", sessionID, "err", err)
		return
	}
	slug := issuer.SlugFromContext(ctx)
	if len(targets) == 0 || slug == "" {
		return
	}
	iss := f.resolver.Issuer(slug)
	for _, target := range targets {
		f.deliver(ctx, iss, sessionID, subject, target)
	}
}

func (f *logoutFanout) deliver(ctx context.Context, iss, sessionID, subject string, target opstorage.LogoutTarget) {
	if target.URI == "" {
		f.audit(ctx, "authn.logout.skipped", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID, "reason": "no_endpoint"})
		return
	}
	if !f.allowedURI(target.URI) {
		f.audit(ctx, "authn.logout.skipped", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID, "reason": "insecure_uri"})
		return
	}
	tok, err := f.mint(ctx, iss, subject, target.ClientID, sessionID)
	if err != nil {
		f.log.ErrorContext(ctx, "authn: logout token mint failed", "client_id", target.ClientID, "err", err)
		f.audit(ctx, "authn.logout.delivery_failed", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID, "status": 0})
		return
	}
	status, err := f.post(ctx, target.URI, tok)
	if err == nil {
		f.audit(ctx, "authn.logout.delivered", subject, target.ClientID,
			map[string]any{"client_id": target.ClientID, "sid": sessionID})
		return
	}
	f.log.WarnContext(ctx, "authn: back-channel logout delivery failed",
		"client_id", target.ClientID, "status", status, "err", err)
	f.audit(ctx, "authn.logout.delivery_failed", subject, target.ClientID,
		map[string]any{"client_id": target.ClientID, "sid": sessionID, "status": status})
}

// mint creates the logout_token with the tenant's active signing key — the same
// key an id_token uses, so the RP validates it against the published JWKS.
func (f *logoutFanout) mint(ctx context.Context, iss, subject, clientID, sessionID string) (string, error) {
	key, err := f.storage.SigningKey(ctx)
	if err != nil {
		return "", err
	}
	signer, err := op.SignerFromKey(key)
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
