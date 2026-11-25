package notify

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

// U1: deny-closed construction — an unknown transport or "smtp" without
// SMTP_ADDR/SMTP_FROM errors, and "" is the log sink.
func TestFromConfigDenyClosed(t *testing.T) {
	t.Parallel()
	if _, err := FromConfig(Config{Transport: "carrier-pigeon"}, testLogger()); err == nil {
		t.Fatal("unknown transport: err = nil, want error")
	}
	if _, err := FromConfig(Config{Transport: "smtp", From: "a@b.test"}, testLogger()); err == nil {
		t.Fatal("smtp without SMTP_ADDR: err = nil, want error")
	}
	if _, err := FromConfig(Config{Transport: "smtp", Addr: "127.0.0.1:1025"}, testLogger()); err == nil {
		t.Fatal("smtp without SMTP_FROM: err = nil, want error")
	}
	n, err := FromConfig(Config{}, testLogger())
	if err != nil {
		t.Fatalf("empty transport: %v", err)
	}
	if _, ok := n.(*Log); !ok {
		t.Fatalf("empty transport = %T, want *Log", n)
	}
	n, err = FromConfig(Config{Transport: "smtp", Addr: "127.0.0.1:1025", From: "a@b.test"}, testLogger())
	if err != nil {
		t.Fatalf("valid smtp: %v", err)
	}
	if _, ok := n.(*SMTP); !ok {
		t.Fatalf("valid smtp = %T, want *SMTP", n)
	}
}

// U2: the log sink records recipient_fp and never the address, subject or body.
func TestLogSinkNeverPrintsTheSecret(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	l := &Log{log: log}
	msg := Message{
		TenantID: "tenant-1", To: "alice@example.test",
		Subject: "Reset your password", Body: "code 7K2P-9Q4M", Type: "recovery_request",
	}
	if err := l.Notify(context.Background(), msg); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "alice@example.test") {
		t.Fatalf("log contains the recipient address: %s", out)
	}
	if strings.Contains(out, "7K2P-9Q4M") || strings.Contains(out, "Reset your password") {
		t.Fatalf("log contains the body/subject: %s", out)
	}
	if !strings.Contains(out, Fingerprint(msg.To)) {
		t.Fatalf("log missing recipient_fp: %s", out)
	}
	if !strings.Contains(out, `"tenant_id":"tenant-1"`) || !strings.Contains(out, `"transport":"log"`) {
		t.Fatalf("log missing tenant/transport metadata: %s", out)
	}
}

// U3: the fingerprint is stable, 12 hex chars, and address-specific.
func TestFingerprint(t *testing.T) {
	t.Parallel()
	a := Fingerprint("alice@example.test")
	if len(a) != 12 {
		t.Fatalf("len = %d, want 12", len(a))
	}
	if a != Fingerprint("alice@example.test") {
		t.Fatal("fingerprint is not stable")
	}
	if a == Fingerprint("bob@example.test") {
		t.Fatal("two addresses share a fingerprint")
	}
}

// U4: no CR/LF survives a header value (header-injection proof).
func TestSanitizeHeader(t *testing.T) {
	t.Parallel()
	if got, want := sanitizeHeader("a\r\nBcc: x@y"), "aBcc: x@y"; got != want {
		t.Fatalf("sanitizeHeader = %q, want %q", got, want)
	}
	if got, want := sanitizeHeader("  padded\n"), "padded"; got != want {
		t.Fatalf("sanitizeHeader trim = %q, want %q", got, want)
	}
	if got := sanitizeHeader("a\x00b"); got != "ab" {
		t.Fatalf("NUL survived: %q", got)
	}
}

// U5: bare CR is stripped from the body.
func TestSanitizeBody(t *testing.T) {
	t.Parallel()
	if got, want := sanitizeBody("line1\rline2\r\n"), "line1line2\n"; got != want {
		t.Fatalf("sanitizeBody = %q, want %q", got, want)
	}
}

// U6: a dead address returns an error within the timeout and never panics.
func TestSMTPUnroutable(t *testing.T) {
	t.Parallel()
	// A closed loopback port: the dial fails immediately (no listener).
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	s := &SMTP{cfg: Config{Addr: addr, From: "a@b.test", Timeout: 200 * time.Millisecond}}
	start := time.Now()
	err = s.Notify(context.Background(), Message{To: "c@d.test", Subject: "s", Body: "b"})
	if err == nil {
		t.Fatal("Notify against a closed port: err = nil, want error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Notify took %s, want within the timeout", elapsed)
	}
}
