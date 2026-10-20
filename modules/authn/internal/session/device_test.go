package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/VinodAtwal/Asmita/modules/authn/contract"
)

// 023a §8 #3: device.Parse maps representative UAs, truncates at maxUALen, and
// returns only a hash — the raw UA is never returned or stored.
func TestParseDeviceInfo(t *testing.T) {
	cases := []struct {
		name string
		ua   string
		want contract.DeviceInfo
	}{
		{
			name: "chrome windows",
			ua:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
			want: contract.DeviceInfo{Family: "Chrome", OS: "Windows", DeviceType: "desktop", Browser: "Chrome", Mobile: false},
		},
		{
			name: "firefox macos",
			ua:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:121.0) Gecko/20100101 Firefox/121.0",
			want: contract.DeviceInfo{Family: "Firefox", OS: "MacOS", DeviceType: "desktop", Browser: "Firefox", Mobile: false},
		},
		{
			name: "safari ios",
			ua:   "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1",
			want: contract.DeviceInfo{Family: "Safari", OS: "iOS", DeviceType: "mobile", Browser: "Safari", Mobile: true},
		},
		{
			name: "unknown",
			ua:   "not a real agent",
			want: contract.DeviceInfo{Family: "Unknown", OS: "Unknown", DeviceType: "unknown", Browser: "Unknown", Mobile: false},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, hash := Parse(tc.ua)
			if got != tc.want {
				t.Fatalf("Parse(%q) = %+v, want %+v", tc.ua, got, tc.want)
			}
			if len(hash) != 16 {
				t.Fatalf("hash = %q, want 16 hex chars", hash)
			}
			if strings.Contains(hash, "Mozilla") {
				t.Fatalf("hash %q looks like raw UA", hash)
			}
		})
	}
}

func TestParseTruncatesLongUA(t *testing.T) {
	long := strings.Repeat("A", maxUALen+100)
	_, hash := Parse(long)
	sum := sha256.Sum256([]byte(long[:maxUALen]))
	if want := hex.EncodeToString(sum[:])[:16]; hash != want {
		t.Fatalf("hash = %q, want hash of the truncated UA %q", hash, want)
	}
}

// 023a §8 #4: the trusted-header resolver reads location only when enabled AND
// the immediate peer is inside the allow-list; an empty allow-list is inert.
func TestTrustedHeaderLocationResolver(t *testing.T) {
	_, loop, _ := net.ParseCIDR("127.0.0.1/32")
	trusted := []*net.IPNet{loop}

	req := func(remote string, headers map[string]string) *http.Request {
		r, _ := http.NewRequest(http.MethodGet, "https://op.test/authorize", nil)
		r.RemoteAddr = remote
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		return r
	}
	loc := map[string]string{"CF-IPCountry": "DE", "CF-IPCity": "Berlin"}

	cases := []struct {
		name    string
		cfg     TrustedHeaderConfig
		req     *http.Request
		wantNil bool
		want    *contract.Location
	}{
		{
			name: "enabled trusted peer with headers",
			cfg:  TrustedHeaderConfig{Enabled: true, TrustedCIDRs: trusted},
			req:  req("127.0.0.1:1234", loc),
			want: &contract.Location{Country: "DE", City: "Berlin"},
		},
		{
			name:    "flag off",
			cfg:     TrustedHeaderConfig{Enabled: false, TrustedCIDRs: trusted},
			req:     req("127.0.0.1:1234", loc),
			wantNil: true,
		},
		{
			name:    "empty allow-list is inert",
			cfg:     TrustedHeaderConfig{Enabled: true},
			req:     req("127.0.0.1:1234", loc),
			wantNil: true,
		},
		{
			name:    "untrusted peer ignored",
			cfg:     TrustedHeaderConfig{Enabled: true, TrustedCIDRs: trusted},
			req:     req("203.0.113.9:1234", loc),
			wantNil: true,
		},
		{
			name:    "trusted peer without headers",
			cfg:     TrustedHeaderConfig{Enabled: true, TrustedCIDRs: trusted},
			req:     req("127.0.0.1:1234", nil),
			wantNil: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewTrustedHeaderResolver(tc.cfg).Resolve(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if tc.wantNil {
				if got != nil {
					t.Fatalf("Resolve = %+v, want nil", got)
				}
				return
			}
			if got == nil || *got != *tc.want {
				t.Fatalf("Resolve = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// ClientIP only trusts the forwarded header from a trusted peer.
func TestClientIP(t *testing.T) {
	_, loop, _ := net.ParseCIDR("127.0.0.1/32")
	trusted := []*net.IPNet{loop}

	if got := ClientIP("127.0.0.1:5000", "203.0.113.7, 10.0.0.1", trusted); got != "203.0.113.7" {
		t.Fatalf("trusted ClientIP = %q, want first hop", got)
	}
	if got := ClientIP("203.0.113.9:5000", "10.0.0.1", trusted); got != "203.0.113.9" {
		t.Fatalf("untrusted ClientIP = %q, want peer address", got)
	}
	if got := ClientIP("203.0.113.9:5000", "10.0.0.1", nil); got != "203.0.113.9" {
		t.Fatalf("empty allow-list ClientIP = %q, want peer address", got)
	}
}
