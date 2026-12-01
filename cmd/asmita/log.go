package main

import (
	"io"
	"log/slog"
	"strings"
)

// newJSONLogger is the process logger: a JSON handler plus the deny-set
// ReplaceAttr guard (034b §3.3, layer 1 of the PII boundary). Any structured
// attribute key matching the deny set becomes "[redacted]" before
// serialization — a last-resort net for secrets passed as attributes
// (research F3). Layer 2 is the slog.LogValuer convention for types that hold
// secrets (README); layer 3 is metadata-only audit/event payloads (SH-D3,
// proven by the 034b §3.4 canary).
func newJSONLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: scrubAttr}))
}

// scrubKey is scrubAttr's matcher: exact keys plus key suffixes. Exact-key
// `jwt` is deliberate — the _jwt suffix alone would not match it (034b §3.3
// C2b-4). The _code suffix over-matches keys like error_code/country_code —
// accepted as a conservative deny; nothing logs such a key today (C2b-7).
func scrubKey(k string) bool {
	switch k {
	case "token", "secret", "password", "passphrase", "code",
		"authorization", "cookie", "bearer", "jwt":
		return true
	}
	for _, suffix := range []string{
		"_token", "_secret", "_password", "_passphrase",
		"_jwt", "_cookie", "_authorization", "_code",
	} {
		if strings.HasSuffix(k, suffix) {
			return true
		}
	}
	return false
}

// scrubAttr is the ReplaceAttr guard: a matching key keeps its key (still
// debuggable) and loses its value ("[redacted]"). Non-matching attrs pass
// through untouched; group nesting is handled by the handler — ReplaceAttr
// sees every leaf key with its group path (034b §3.3, T6).
func scrubAttr(groups []string, a slog.Attr) slog.Attr {
	if scrubKey(a.Key) {
		return slog.String(a.Key, "[redacted]")
	}
	return a
}
