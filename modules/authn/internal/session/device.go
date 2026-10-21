package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"

	ua "github.com/medama-io/go-useragent"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
)

const maxUALen = 512

var defaultUAParser *ua.Parser

func init() {
	defaultUAParser = ua.NewParser()
}

// Parse parses a User-Agent into a PII-minimised contract.DeviceInfo plus a
// 16-hex correlation hash of the raw value. The raw UA is never stored (§7.3):
// it is truncated at maxUALen, hashed for correlation, and discarded.
func Parse(uaStr string) (contract.DeviceInfo, string) {
	if len(uaStr) > maxUALen {
		uaStr = uaStr[:maxUALen]
	}
	uaVal := defaultUAParser.Parse(uaStr)
	h := sha256.Sum256([]byte(uaStr))
	rawHash := hex.EncodeToString(h[:])[:16]
	d := contract.DeviceInfo{
		Family:  uaVal.GetBrowser(),
		Browser: uaVal.GetBrowser(),
		OS:      uaVal.GetOS(),
		Mobile:  uaVal.IsMobile() || uaVal.IsTablet(),
	}
	if d.Family == "" {
		d.Family = "Unknown"
		d.Browser = "Unknown"
	}
	if d.OS == "" {
		d.OS = "Unknown"
	}
	switch {
	case uaVal.IsBot():
		d.DeviceType = "bot"
	case uaVal.IsTablet():
		d.DeviceType = "tablet"
	case uaVal.IsMobile():
		d.DeviceType = "mobile"
	case d.Family == "Unknown" && d.OS == "Unknown":
		d.DeviceType = "unknown"
	default:
		d.DeviceType = "desktop"
	}
	return d, rawHash
}

// ClientIP returns the client address to record for a login request. The first
// X-Forwarded-For hop is trusted only when the immediate peer is inside the
// trusted-proxy allow-list; an empty allow-list (or an untrusted peer) ignores
// the forwarded header so a direct client cannot spoof its address.
func ClientIP(remoteAddr, forwardedFor string, trusted []*net.IPNet) string {
	host := peerHost(remoteAddr)
	if len(trusted) > 0 && ipInNets(host, trusted) {
		if first, _, _ := strings.Cut(forwardedFor, ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	return host
}

// DeviceInputFrom builds the session device context from a login request: the
// parsed user-agent (+ correlation hash), the client IP, and the
// policy-permitted approximate location. It is the one owner of this logic,
// shared by the password login stub and the passkey ceremony handler (026c §7.3).
func DeviceInputFrom(r *http.Request, trusted []*net.IPNet, loc contract.LocationResolver) SessionInput {
	dev, uaHash := Parse(r.UserAgent())
	in := SessionInput{
		Device: dev,
		UAHash: uaHash,
		IP:     ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), trusted),
	}
	if loc != nil {
		if l, err := loc.Resolve(r.Context(), r); err == nil {
			in.Location = l
		}
	}
	return in
}

func peerHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

func ipInNets(host string, nets []*net.IPNet) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// TrustedHeaderConfig configures the trusted-header location resolver.
type TrustedHeaderConfig struct {
	Enabled      bool
	TrustedCIDRs []*net.IPNet
	Headers      TrustedHeaderNames
}

// TrustedHeaderNames are the header names to read (env-configurable).
type TrustedHeaderNames struct {
	Country string
	City    string
}

var defaultHeaderNames = TrustedHeaderNames{Country: "CF-IPCountry", City: "CF-IPCity"}

func defaultHeaders(names TrustedHeaderNames) TrustedHeaderNames {
	if names.Country == "" {
		names.Country = defaultHeaderNames.Country
	}
	if names.City == "" {
		names.City = defaultHeaderNames.City
	}
	return names
}

type trustedHeaderResolver struct {
	cfg TrustedHeaderConfig
}

// Resolve reads the approximate location from trusted proxy/CDN headers. It
// returns nil unless the feature is enabled AND the immediate peer is inside the
// allow-list (empty allow-list ⇒ the flag is inert — mn-10, §7.3). Location is
// never an authentication input.
func (r *trustedHeaderResolver) Resolve(_ context.Context, req *http.Request) (*contract.Location, error) {
	if req == nil || !r.cfg.Enabled || len(r.cfg.TrustedCIDRs) == 0 {
		return nil, nil
	}
	if !ipInNets(peerHost(req.RemoteAddr), r.cfg.TrustedCIDRs) {
		return nil, nil
	}
	h := defaultHeaders(r.cfg.Headers)
	country := strings.TrimSpace(req.Header.Get(h.Country))
	city := strings.TrimSpace(req.Header.Get(h.City))
	if country == "" && city == "" {
		return nil, nil
	}
	return &contract.Location{Country: country, City: city}, nil
}

// NewTrustedHeaderResolver returns the default location resolver.
func NewTrustedHeaderResolver(cfg TrustedHeaderConfig) contract.LocationResolver {
	cfg.Headers = defaultHeaders(cfg.Headers)
	return &trustedHeaderResolver{cfg: cfg}
}

func init() {
	_ = contract.RegisterLocationResolver(contract.DefaultLocationResolver, func() contract.LocationResolver {
		return NewTrustedHeaderResolver(TrustedHeaderConfig{Enabled: false, Headers: defaultHeaderNames})
	})
}
