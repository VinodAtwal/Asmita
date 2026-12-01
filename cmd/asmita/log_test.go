package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

// T6 (034b §4): scrubAttr redacts the exact-key and suffix deny set, keeps the
// key (still debuggable), passes non-matches untouched, and reaches leaves
// nested in groups.
func TestScrubAttrDenySet(t *testing.T) {
	redact := []string{
		"token", "access_token", "refresh_token", "id_token",
		"password", "new_password",
		"authorization", "cookie", "set_cookie",
		"bearer", "jwt", "refresh_jwt",
		"secret", "client_secret",
		"passphrase", "password_passphrase",
		"code", "otp_code", "api_code",
	}
	for _, k := range redact {
		got := scrubAttr(nil, slog.String(k, "super-secret-value"))
		if got.Key != k {
			t.Errorf("scrubAttr(%q).Key = %q, want the key preserved", k, got.Key)
		}
		if got.Value.String() != "[redacted]" {
			t.Errorf("scrubAttr(%q).Value = %q, want [redacted]", k, got.Value.String())
		}
	}

	pass := []string{"attempt", "client_id", "reason", "attempts", "tenant_id", "action", "aal"}
	for _, k := range pass {
		got := scrubAttr(nil, slog.String(k, "kept"))
		if got.Value.String() != "kept" {
			t.Errorf("scrubAttr(%q) = %q, want it passed through", k, got.Value.String())
		}
	}
}

// T6 (034b §4): a leaf inside a group is redacted — the handler hands
// ReplaceAttr every leaf key with its group path, and the matcher keys off the
// leaf name alone.
func TestScrubAttrHandlesGroupNesting(t *testing.T) {
	var buf bytes.Buffer
	log := newJSONLogger(&buf)
	log.LogAttrs(context.Background(), slog.LevelInfo, "login",
		slog.Group("attrs",
			slog.Group("inner", slog.String("access_token", "super-secret-value")),
			slog.String("client_id", "c1"),
		))
	out := buf.String()
	if strings.Contains(out, "super-secret-value") {
		t.Errorf("grouped secret leaked into the log line: %s", out)
	}
	if !strings.Contains(out, `"[redacted]"`) {
		t.Errorf("no [redacted] in the grouped line: %s", out)
	}
	if !strings.Contains(out, `"client_id":"c1"`) {
		t.Errorf("non-matching grouped attr lost: %s", out)
	}
}

// T8 (034b §4): the guard is wired into the production constructor — a planted
// secret attribute on a newJSONLogger line is "[redacted]" in the serialized
// output (main.go:79 builds exactly this constructor).
func TestNewJSONLoggerRedactsPlantedSecret(t *testing.T) {
	var buf bytes.Buffer
	log := newJSONLogger(&buf)
	log.Info("planted", slog.String("access_token", "super-secret-value-abc123"),
		slog.String("reason", "invalid_credentials"))
	out := buf.String()
	if strings.Contains(out, "super-secret-value-abc123") {
		t.Errorf("planted secret leaked: %s", out)
	}
	if !strings.Contains(out, `"[redacted]"`) {
		t.Errorf("no [redacted] value in the line: %s", out)
	}
	if !strings.Contains(out, `"reason":"invalid_credentials"`) {
		t.Errorf("the non-matching attr must pass through untouched: %s", out)
	}
}
