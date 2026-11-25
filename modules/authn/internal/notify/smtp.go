package notify

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTP sends over the standard library's net/smtp — zero new dependencies
// (D-E8). STARTTLS is opportunistic: it is negotiated only when the relay
// advertises it, which covers 587 relays and plaintext dev sinks such as
// Mailpit on localhost.
type SMTP struct{ cfg Config }

// Notify sends one plain-text message. Every header value is CR/LF-stripped by
// construction, so header injection is impossible even when a tenant-supplied
// value reaches To or Subject.
func (s *SMTP) Notify(ctx context.Context, m Message) error {
	to := sanitizeHeader(m.To)
	from := sanitizeHeader(s.cfg.From)
	if to == "" || from == "" {
		return fmt.Errorf("notify: empty recipient or sender")
	}
	msg := []byte(
		"To: " + to + "\r\n" +
			"From: " + from + "\r\n" +
			"Subject: " + sanitizeHeader(m.Subject) + "\r\n" +
			"MIME-Version: 1.0\r\n" +
			"Content-Type: text/plain; charset=UTF-8\r\n\r\n" +
			sanitizeBody(m.Body) + "\r\n")

	host, _, err := net.SplitHostPort(s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("notify: SMTP_ADDR %q: %w", s.cfg.Addr, err)
	}
	timeout := s.cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("notify: dial: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("notify: client: %w", err)
	}
	defer func() { _ = c.Close() }()
	// Opportunistic STARTTLS (E10's stated intent): a relay that requires it
	// advertises it, and skipping the negotiation would fail every 587 send.
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("notify: starttls: %w", err)
		}
	}
	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, host)
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("notify: auth: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return fmt.Errorf("notify: mail: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("notify: rcpt: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("notify: data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("notify: write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("notify: close: %w", err)
	}
	return c.Quit()
}

// sanitizeHeader strips CR/LF from every interpolated header value — header
// injection (a subject or recipient containing "\r\nBcc: …") is the classic
// SMTP vuln and must be impossible by construction.
func sanitizeHeader(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

// sanitizeBody forbids bare CR so an attacker-controlled value in the body
// cannot forge a MIME boundary break.
func sanitizeBody(s string) string { return strings.ReplaceAll(s, "\r", "") }
