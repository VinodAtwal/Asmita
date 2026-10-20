package webauthn

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/go-webauthn/webauthn/protocol"
)

const (
	modePath      = "path"
	modeSubdomain = "subdomain"
)

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Scope is the per-tenant WebAuthn scope derived from the issuer configuration
// and the verified tenant slug. Both RPID and Origin are already validated.
type Scope struct {
	Slug   string // verified tenant slug (lowercase)
	RPID   string // bare hostname, e.g. "acme.id.example.com"
	Origin string // canonical origin, e.g. "https://acme.id.example.com"
	Name   string // human RP name shown in the passkey prompt (default = RPID)
}

// Deriver derives the WebAuthn scope for a tenant from the issuer resolver. It
// is constructed once at boot; Derive is safe for concurrent use.
type Deriver struct {
	mode       string // "path" | "subdomain"
	baseHost   string // host from AUTHN_ISSUER_BASE (no port)
	baseOrigin string // scheme://host[:port] from AUTHN_ISSUER_BASE
	scheme     string
	devRPID    string // AUTHN_WEBAUTHN_DEV_RPID (dev only); "" in prod
	insecure   bool   // AUTHN_INSECURE
}

// NewDeriver validates the deployment and returns a Deriver. It returns a
// Deriver even in path mode (Derive then denies), so the composition root can
// always wire the package and let it fail closed.
func NewDeriver(mode, issuerBase, devRPID string, insecure bool) (*Deriver, error) {
	switch mode {
	case modePath, modeSubdomain:
	default:
		return nil, fmt.Errorf("authn/webauthn: unknown issuer mode %q", mode)
	}
	u, err := url.Parse(issuerBase)
	if err != nil {
		return nil, fmt.Errorf("authn/webauthn: AUTHN_ISSUER_BASE: %w", err)
	}
	if u.Scheme != "https" && (!insecure || u.Scheme != "http") {
		return nil, fmt.Errorf("authn/webauthn: AUTHN_ISSUER_BASE must be https (or http with AUTHN_INSECURE=1)")
	}
	if u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("authn/webauthn: AUTHN_ISSUER_BASE must be a bare origin (no path, query, fragment or userinfo)")
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		return nil, fmt.Errorf("authn/webauthn: AUTHN_ISSUER_BASE must not carry a path")
	}
	host := u.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	d := &Deriver{
		mode:       mode,
		baseHost:   strings.ToLower(host),
		baseOrigin: u.Scheme + "://" + u.Host,
		scheme:     u.Scheme,
		devRPID:    strings.ToLower(strings.TrimSpace(devRPID)),
		insecure:   insecure,
	}
	if d.devRPID != "" && insecure {
		if err := protocol.ValidateRPID(d.devRPID); err != nil {
			return nil, fmt.Errorf("%w: dev RP ID %q: %v", ErrInvalidRPID, d.devRPID, err)
		}
	}
	return d, nil
}

// Derive returns the scope for a verified tenant slug, or ErrWebAuthnDisabled
// when the deployment cannot scope credentials per tenant.
func (d *Deriver) Derive(slug string) (Scope, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !slugRe.MatchString(slug) {
		return Scope{}, fmt.Errorf("authn/webauthn: invalid tenant slug %q", slug)
	}

	// Dev single-RP shortcut: honoured ONLY with AUTHN_INSECURE (026a §4).
	if d.devRPID != "" && d.insecure {
		return Scope{Slug: slug, RPID: d.devRPID, Origin: d.baseOrigin, Name: d.devRPID}, nil
	}

	if d.mode != modeSubdomain {
		return Scope{}, ErrWebAuthnDisabled
	}
	if !registrableHost(d.baseHost) {
		return Scope{}, ErrWebAuthnDisabled
	}

	rpID := slug + "." + d.baseHost
	if err := protocol.ValidateRPID(rpID); err != nil {
		return Scope{}, fmt.Errorf("%w: %q: %v", ErrInvalidRPID, rpID, err)
	}
	return Scope{Slug: slug, RPID: rpID, Origin: d.scheme + "://" + rpID, Name: rpID}, nil
}

// Enabled reports whether WebAuthn is servable at all for this deployment
// (subdomain mode with a registrable base host, or a valid dev override).
func (d *Deriver) Enabled() bool {
	if d.devRPID != "" && d.insecure {
		return true
	}
	return d.mode == modeSubdomain && registrableHost(d.baseHost)
}

// registrableHost reports whether host can host a per-tenant RP ID: not
// localhost, not an IP, not a bare TLD — i.e. at least two labels (026a §7.2).
func registrableHost(host string) bool {
	if host == "" || net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return false
	}
	if strings.HasSuffix(host, ".localhost") || host == "localhost" {
		return false
	}
	return true
}
