# 032eb — Account recovery: the Notifier SPI, the recovery store, A11/A12

> **Status**: `APPROVED` — **user, 2026-11-12**. Both grill rounds are recorded (self-grill +
> independent `design-critic`), and every open question in this set is answered.
> **Parent**: [`032e-registration-selfservice.md`](032e-registration-selfservice.md) (shared
> decisions **D-E1…D-E11** bind here) · **Slice**: S4 · **Part**: 3 (`M2`)
> **Research**: [`2026-11-10-technical-registration-selfservice.md`](../../research/2026-11-10-technical-registration-selfservice.md)
> axis 1 (F1.1–F1.6, R1.1–R1.3) — including the user's SMTP revision of 2026-11-11.
> **Wireframes**: [`021c-recovery-lifecycle.md`](../UX-design/021c-recovery-lifecycle.md) §A11, §A12.
> **Depends**: **`032ea`** (`UserWriter.SetPassword`, `contract.IdentifierResolver` usage) ·
> `032c` (sign-in machine, throttle copy) · `033` (session cookie, `GlobalRevoker`).
> **Ships migration `000012_authn_recovery`** (the next free authn number — `000011` is taken).

## 0. Why we're building this

### Problem statement

Password recovery is the most-abused surface in any IAM system and Asmita has **no** one.
`handleRecover` is a terminal `501` that tells the user to contact an administrator
(`modules/authn/internal/flows/handler.go:163-167`) — so a tenant whose admin is unreachable has
no path back into a locked account. Behind it there is nothing to build on: no notification seam
anywhere in the repo (a grep for `net/smtp`/`smtp.` across non-`.refs` Go returns **zero** hits),
no recovery-code store, no reset route, and `directory/contract` exposes no password write for a
non-admin caller. `021c` §A11/§A12 drew the whole surface — uniform copy, fixed duration floor,
prefilled code with `Referrer-Policy: no-referrer`, no auto-login, a post-reset "sign out other
devices" prompt — and not one line of it exists.

### Value

This delivers `spec.md` §5.1's `A-recovery` (**"recovery round-trip"**) and the OWASP/NIST
recovery controls `021c` committed to: non-enumerating request, one-time expiring code, fresh
sign-in after reset, post-recovery session invalidation. It also lands the `Notifier` SPI that the
deferred email-verification gate (D-E5) and any future invite/notification flow will reuse, plus
the dev mail container that makes **any** outbound-email feature demonstrable from `make dev`
onward. Without it M2.5 cannot close: the reopened-row *Done when* is about registration, but the
part's proof gate names recovery and `spec.md` §7 lists `A-recovery` as unmet.

### Criticality & priority

Blast radius if wrong: a recovery flow that reveals whether an address has an account is a
**front-door enumeration oracle** over the whole tenant directory; a code that is not one-time or
not expiring is a full account-takeover primitive; a reset that leaves the hijacker's sessions
alive makes the recovery pointless (OWASP: "invalidate the existing session"); and a log sink that
printed the code would put a live takeover token in every log pipeline. **Priority: this is the
second of the three `032e` sub-designs** — it depends on `032ea`'s `UserWriter.SetPassword` and
nothing else in the slice depends on it, so it is parallel-safe with `032ec`.

**Task id + Depends → Done when** (restated from `MILESTONES.md`):
> **`M2.5`** · *Depends* `UX.6`, `1.3`, `2.2` → *Done when* **"flows collect profile attributes per
> schema; validation rejections are server-side and safe."**

Recovery is not in that sentence but is in the Part 3 proof gate ("OIDC login round-trip with
passkey + MFA by tenant policy; registration collects attributes per schema; SAML-SP fixture
passes") and in `spec.md` §5.1 `A-recovery`; `033` §1.2 handed A11/A12 to `032e` explicitly.

---

## 1. Scope

**In**: the `Notifier` SPI + two implementations (log sink, SMTP) and their env config; migration
`000012_authn_recovery` (`authn.recovery_codes`); the recovery store + `recovery.Service`;
A11 `GET/POST /recover`, A12 `GET/POST /recover/confirm`, and the post-reset revoke route; the
`libs/ui` recovery pages; the Mailpit dev service + its `STRUCTURE.md` §5 env rows.

**Out** (owned elsewhere): registration/attribute collection → `032ea`; B2–B10, A13–A16 →
`032ec`; **email-verification of identifiers** (D-E5/Q5) — this slice builds the *transport* that
gate will need but does not gate anything on it; admin-initiated reset (ASVS V6.4.6) → M5.1;
CAPTCHA/risk scoring after abuse (`021c` A11 says "CAPTCHA after abuse") → deferred with it; any
per-tenant "recovery enabled" policy key → YAGNI for one consumer.

**Priority & scope check**: product, required by the part's proof gate ⇒ **now**. The dev mail
container is infra **but required to demonstrate `A-recovery`** ⇒ **now, slim** (one service,
`redis`-style dev-only posture, behind a profile so `make dev` stays lean — index **O6**).
No new Go dependencies (`net/smtp`, `crypto/hmac`, `crypto/sha256` are stdlib). One new container
image, justified in §8 and recorded in `STRUCTURE.md` §5.

---

## 2. Decisions

### E9 — where the `Notifier` SPI lives

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **`modules/authn/internal/notify`** — interface + registry-free constructor + two impls | One consumer today (`recovery.Service`). STRUCTURE's small-libs policy and the priority/scope check both say: a lib with a single consumer is speculative. The move to `libs/notify` later is a mechanical `git mv` + import rewrite, and the interface has no authn-specific shape. Mirrors how `internal/mfa` (also authn-only) holds its own service. |
| B | `libs/notify` | Right only when a second module consumes it. Directory-side verification email is *deferred* (D-E5), so today it would be a lib with one importer — the exact pattern `STRUCTURE` §5's "no product-scale/framework deps" and the no-speculative-code rule reject. |
| C | `directory/contract.Notifier` | The directory does not send anything; recovery is an authn flow. Putting it there would force `authn` to depend on `directory` for a transport concern, inverting D-E1. |

### E10 — what happens when no transport is configured (the default)

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Log sink answers the request uniformly and logs a structured `notification.dropped` warning** | The response must be uniform *regardless* (D-E6/`021c` A11), so an SMTP failure can never be surfaced to the caller anyway. A deployment that forgot `SMTP_ADDR` therefore still behaves correctly — no oracle, no 500 — and the operator gets an unmissable warning instead of silence. This is the deny-closed default the user chose on 2026-11-11 (D-E8): **log sink when `SMTP_ADDR`/`NOTIFIER_TRANSPORT` unset**. |
| B | Fail closed: `503 recovery_unavailable` when no transport | Honest, but makes recovery dead in every deployment that has not configured mail, breaks CI (no container), and — worse — a *distinct* 503 is not enumerable by itself but makes "recovery is off" a public fact. It also contradicts D-E8's default. |
| C | Fail closed only when `NOTIFIER_TRANSPORT=smtp` and the send errors | Keeps A's default but adds a branch; the send error still cannot change the response (uniformity), so it collapses into A plus a log line. Not worth a separate option — folded into A as the `Notify` error path. |

### E11 — what the log sink is allowed to print

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **`tenant_id`, `type`, `transport`, `reason` and a truncated SHA-256 of the recipient — never the address, never the body** | Correlatable without being reversible: an operator can see *"the same address requested recovery four times in a minute"* (abuse signal) and can hash a candidate address locally to confirm, while no email address or reset token reaches a log pipeline. STRUCTURE rule 7 (PII only where classified) and the user's Q1 answer ("never prints the code or the link"). |
| B | Print nothing but `tenant_id` + `reason` | Safest, but destroys the abuse-detection correlation for zero gain — a SHA-256 prefix is not PII in any classification sense (it is not reversible without guessing the input). |
| C | Print the recipient so dev can copy the link | Directly violates the recorded Q1 decision and puts live takeover tokens in logs. Rejected. |

### E12 — code format and lifetime

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **8 chars, Crockford base32 (no `I`/`L`/`O`/`U`), grouped `XXXX-XXXX`, TTL 1 hour, one live code per user** | 40 bits of entropy ≫ the 6-digit floor NIST SP 800-63B-4 §5.1.1.2 sets for an out-of-band secret; Crockford removes the transcription errors that generate support tickets; the grouping matches the `021c` A12 drawing (`7K2P-9Q4M`) and the existing `a-otp` 9-character hyphen-grouped shape already used for backup codes (`032d` D6). 1 h is well inside NIST's 24 h ceiling and is a *shorter* window than any legitimate user needs. The partial unique index on `(tenant_id, user_id) WHERE used_at IS NULL` makes "issue supersedes" structural rather than best-effort. |
| B | NIST's literal 6-digit numeric code | 20 bits, and `021c`'s own drawing shows an alphanumeric code — the wireframe wins. Also collides with TOTP's 6-digit shape in the user's head. |
| C | Fixed 24 h TTL (the NIST maximum) | A 24 h window is a 24 h takeover window if the mailbox is compromised later; nothing in `021c` requires it. |
| D | Tenant-configurable TTL key (`authn.recovery.code_ttl`) | Speculative config for one consumer (priority/scope check §2). The constant is one line to widen later. |

### E13 — the HMAC key for the code

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **`keystore.MasterKey` (`AUTHN_SIGNING_KEY_MASTER`) with the info string `recovery\|<tenant>\|<code>`** | Exactly the `mfa/remember.go` construction (`HMAC-SHA256(s.master, "remember|"+…)`), whose own doc comment records the intent: *"the Service's EXISTING master … no new env, no new key."* Codes survive restarts (the key is env-stable), the info string gives domain separation from every other envelope, and **no new secret enters `STRUCTURE.md` §5**. |
| B | New env `AUTHN_RECOVERY_HMAC_KEY` | A second 32-byte secret to provision, rotate and protect for one use, with a boot failure mode — for a construction already available. |
| C | Random per-process key | Invalidates every outstanding code on every restart/deploy. Unacceptable for a flow whose whole point is that the link works later. |

### E14 — A11 timing equalisation

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ | **Synchronous notify + a fixed 750 ms duration floor applied to *both* branches from request start** | `021c` A11's stated requirement: *"the success render takes a fixed minimum time whether or not the email was sent."* Synchronous keeps the integration test deterministic (assert the message in Mailpit immediately after the POST returns) and matches the `loginverify.equalize` precedent. The residual — if SMTP itself takes longer than 750 ms the found branch is slower — is bounded by a 2 s send timeout and is dominated by network jitter at any sample size. Documented as an accepted residual, not hidden. |
| B | Notify after the response (goroutine) + floor | Tightest timing (both branches ≈ floor exactly), at the cost of delivery failures visible only in a later log line and a polling integration test. Also risks losing the message on shutdown. |
| C | No floor, rely on `ResolveSubject`'s internal equalisation | `ResolveSubject` equalises *itself* (`032a` S-a2), but A11 additionally does a DB insert + HMAC + network send on the found branch — equalising the resolve alone leaves the real delta exposed. Rejected. |

### E15 — how the post-reset "Sign out other devices" button is authorised

The wireframe puts the prompt **after** success, and there is **no session** (A12 mandates no
auto-login), so a plain `POST` from that page has nothing to authenticate against.

| # | Option | Reasoning |
| --- | --- | --- |
| **A** ✅ **user-confirmed 2026-11-11 (§9 Q3)** | **A one-time signed revoke envelope** rendered into the success page: `v1.<exp>.<b64url(mac)>`, `mac = HMAC-SHA256(master, "recovery_revoke|"+tenant+"\|"+subject+"\|"+exp)`, consumed by `POST /recover/revoke`. TTL 15 min, single-use by construction (it authorises exactly one action and then the user is on `/login`). | Reuses the proven `mfa/remember.go` envelope construction verbatim (same key, different info string), needs **no extra column**, cannot be replayed into a different action (info-string binding), and renders `021c`'s drawing exactly — two buttons after success. ~30 lines including tests. |
| B | Move the prompt onto the A12 form as a checkbox so the revoke rides the reset POST | Zero extra machinery, but **deviates from `021c`** (prompt before success rather than after) and forces the user to decide *before* they know the reset worked. Requires a `021c` amendment. |
| C | Drop the prompt in v1 | `021c` §A12 lists it as a slot and OWASP requires post-recovery invalidation; dropping it silently would make the hijacker's session survive a password reset — the single most important thing this flow does. Rejected. |

### E16 — Mailpit service posture in `deployments/compose/compose.yaml`

| # | Option | Reasoning |
| --- | --- | --- |
| **B** ✅ **user-chosen 2026-11-11 (§9 Q4) — supersedes the draft's A** | **Always-on, like `redis`** — `mailpit` carries no `profiles:` key, so `make dev` brings it up alongside postgres and redis and `make dev-down` takes it down. The rationale the draft gave for A (mirror `jaeger`/`make dev-otel`) still stands as *evidence* — `jaeger` really is `profiles: ["otel"]` at `compose.yaml:34-36` with `Makefile:67-68` — but the user weighed it and preferred a working inbox with no extra target: research Q6/Q1 asked that "`make dev` should give a working mailbox", and that request wins over leanness. **Consequence:** no `dev-mail` Makefile target exists, `redis` remains the right precedent (also unprofiled), and **index O6 is answered the same way.** |
| B | Always-on like `redis` | Simplest, but starts a container for every dev who is not touching recovery, and `redis` is on the critical path for `TENANT_CONFIG_CACHE_PROVIDER=redis` while mail is not. |
| C | Not in compose at all — tests spin their own | Removes the dev inbox the user asked for (`make dev` should give a working mailbox). Rejected by the user's own offer. |

---

## 3. Package & file layout

### Created

| Path | Contents |
| --- | --- |
| `modules/authn/internal/notify/notify.go` | `Message`, `Notifier`, `Config`, `FromConfig` (§4) |
| `modules/authn/internal/notify/log.go` | the default sink (§4.2) |
| `modules/authn/internal/notify/smtp.go` | the SMTP implementation (§4.3) |
| `modules/authn/internal/notify/notify_test.go` | U1–U6 |
| `modules/authn/migrations/000012_authn_recovery.up.sql` | §5 verbatim |
| `modules/authn/migrations/000012_authn_recovery.down.sql` | §5 verbatim |
| `modules/authn/internal/recovery/store.go` | issue / lookup / consume / expire (§6) |
| `modules/authn/internal/recovery/service.go` | `Service` — code minting, HMAC, notify, audit (§6.3) |
| `modules/authn/internal/recovery/store_integration_test.go` | I1–I6 |
| `modules/authn/internal/flows/recover.go` | A11/A12/revoke handlers (§7) |
| `modules/authn/internal/flows/recover_test.go` | U7–U18 |
| `modules/authn/internal/flows/recover_integration_test.go` | I7–I14 |
| `libs/ui/templates/pages/recover.html` | A11 |
| `libs/ui/templates/pages/recover-confirm.html` | A12 |
| `libs/ui/templates/pages/recover-done.html` | A12 post-success (alert + prompt) |

### Modified

| Path | Change |
| --- | --- |
| `modules/authn/internal/flows/interfaces.go` | `Deps` gains `Recovery Recovery`, `RecoveryRequestLimiter limiter`, `RecoveryConfirmLimiter limiter`, `Notifier notify.Notifier`, `Master keystore.MasterKey`; the `Recovery` interface sits beside `MFA` (`:69-108`) |
| `modules/authn/internal/flows/handler.go` | the `/recover` case (`:91-92`) dispatches to `recover.go`; two new cases for `/recover/confirm` and `/recover/revoke` are added **above** it; `Handler()` default-initialises the two new limiters in the `:42-50` block |
| `modules/authn/internal/config/config.go` | `Config` gains `NotifierTransport`, `SMTPAddr`, `SMTPFrom`, `SMTPUsername`, `SMTPPassword`, `SMTPTimeout`; `FromEnv()` parses + validates them (§8) |
| `modules/authn/authn.go` | `Deps` gains `Notifier notify.Notifier`; `recovery.NewService(...)` built beside `mfa.NewService` (`:221`); passed into `flows.Deps` (`:222-236`) |
| `cmd/asmita/authn.go` | constructs the notifier from `cfg` and passes it in (beside `Credentials:` at `:48`) |
| `libs/ui/pages.go` | adds `RecoverPage`, `RecoverConfirmPage`, `RecoverDonePage` |
| `deployments/compose/compose.yaml` | the `mailpit` service, **no profile** — always-on in `make dev` (§8.2) |
| `Makefile` | **no change** — §9 Q4 chose always-on, so there is no `dev-mail` target (the `dev-otel` pair at `Makefile:67-68` stays the profiled precedent for genuinely optional collectors) |
| `docs/STRUCTURE.md` §5 | four env rows + one dev-infra note (§8.3) |
| `modules/authn/README.md` | routes, `Notifier`, env, migration `000012` (§13) |

**Files deliberately untouched**: `032ea`'s new files (consumed, not edited), `directory/*`
(the reset is a `UserWriter.SetPassword` call), `session/*` (revocation goes through the existing
`GlobalRevoker` seam), migrations `000001`–`000011`.

---

## 4. The Notifier SPI (verbatim)

### 4.1 `modules/authn/internal/notify/notify.go`

```go
// Package notify is the outbound-notification seam behind account recovery
// (032eb D-E8): a structured-log default that never prints a secret, and an
// SMTP implementation selected by env. One consumer today (recovery); promote
// to libs/notify when a second module needs it (E9).
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

// Message is one outbound notification. Body is the fully rendered text and
// CONTAINS the code/link — no implementation may log it (E11).
type Message struct {
	TenantID string
	To       string // recipient address
	Subject  string
	Body     string // text/plain body; never logged
	Type     string // taxonomy for the sink, e.g. "recovery_request"
}

// Notifier delivers one notification. Notify returns nil when the message was
// accepted by the transport OR deliberately dropped by the log default; it
// returns an error only for a real transport failure (E10). The CALLER never
// changes its HTTP response on error — the recovery response is uniform.
type Notifier interface {
	Notify(ctx context.Context, m Message) error
}

// Config is the notifier's env-derived configuration (STRUCTURE §5).
type Config struct {
	Transport string // NOTIFIER_TRANSPORT: "log" (default) | "smtp"
	Addr      string // SMTP_ADDR      host:port
	From      string // SMTP_FROM
	Username  string // SMTP_USERNAME  optional
	Password  string // SMTP_PASSWORD  optional; env-only secret
	Timeout   time.Duration
}

// FromConfig builds the Notifier. Deny-closed: an unknown transport, or
// "smtp" without both SMTP_ADDR and SMTP_FROM, is an error — never a silent
// fallback to the log sink, which would hide a misconfiguration (E10/B).
func FromConfig(c Config, log *slog.Logger) (Notifier, error) {
	switch strings.TrimSpace(c.Transport) {
	case "", "log":
		return &Log{log: log}, nil
	case "smtp":
		if c.Addr == "" || c.From == "" {
			return nil, fmt.Errorf("notify: NOTIFIER_TRANSPORT=smtp requires SMTP_ADDR and SMTP_FROM")
		}
		return &SMTP{cfg: c}, nil
	default:
		return nil, fmt.Errorf("notify: NOTIFIER_TRANSPORT %q must be \"log\" or \"smtp\"", c.Transport)
	}
}
```

### 4.2 `log.go` — the default sink

```go
// Log is the deny-closed default: it records that a notification was
// attempted and DROPS it. It never prints To, Subject or Body (E11/A).
type Log struct{ log *slog.Logger }

func (l *Log) Notify(ctx context.Context, m Message) error {
	l.log.WarnContext(ctx, "notify: delivery dropped — no transport configured",
		"tenant_id", m.TenantID,
		"type", m.Type,
		"transport", "log",
		"recipient_fp", Fingerprint(m.To), // sha256[:6] hex — correlatable, not reversible
		"body_bytes", len(m.Body),
	)
	return nil // the request proceeds uniformly (E10/A)
}

// Fingerprint returns the first 12 hex chars of SHA-256(s) so an operator can
// correlate repeats of one address without the address ever being logged.
func Fingerprint(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}
```

### 4.3 `smtp.go` — the transport

```go
// SMTP sends over the standard library's net/smtp — zero new dependencies
// (D-E8). STARTTLS is opportunistic (smtp.SendMail's own behaviour), which
// covers 587 relays and plaintext dev sinks such as Mailpit on localhost.
type SMTP struct{ cfg Config }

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
	d := net.Dialer{Timeout: s.cfg.Timeout}
	conn, err := d.DialContext(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("notify: dial: %w", err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(s.cfg.Timeout))
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("notify: client: %w", err)
	}
	defer c.Close()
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
```

**Deny-closed note:** `Notify`'s error is **logged by the caller and never changes the HTTP
response** — a uniform response cannot carry a transport failure (E10/A). The caller logs
`notify_failed` with the same `Fingerprint`, never the body.

---

## 5. Migration `000012_authn_recovery` (verbatim)

### `up.sql`

```sql
-- 032eb §5: one-time, expiring password-recovery codes (A11/A12). Every
-- statement is idempotent (STRUCTURE rule 8); code_hash is an HMAC over the
-- tenant-scoped code (E13), so the row is never a plaintext token.

CREATE TABLE IF NOT EXISTS authn.recovery_codes (
  id         text PRIMARY KEY,                          -- server-minted uuidv7
  tenant_id  text NOT NULL CHECK (tenant_id <> ''),
  region     text NOT NULL,
  user_id    text NOT NULL CHECK (user_id <> ''),
  purpose    text    NOT NULL DEFAULT 'password_reset'
             CONSTRAINT recovery_codes_purpose_check
             CHECK (purpose IN ('password_reset')),
  code_hash  text    NOT NULL CHECK (code_hash <> ''),
  used_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  CONSTRAINT recovery_codes_expiry_check CHECK (expires_at > created_at)
);

-- Issue supersedes: at most ONE live code per subject (structural, so two
-- concurrent A11 posts cannot leave two usable codes).
CREATE UNIQUE INDEX IF NOT EXISTS ux_recovery_codes_live
  ON authn.recovery_codes (tenant_id, user_id) WHERE used_at IS NULL;

-- A12 lookup: tenant-scoped, live codes only.
CREATE INDEX IF NOT EXISTS ix_recovery_codes_lookup
  ON authn.recovery_codes (tenant_id, code_hash) WHERE used_at IS NULL;

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['recovery_codes'] LOOP
    EXECUTE format('ALTER TABLE authn.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE authn.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON authn.%I', t||'_tenant', t);
    EXECUTE format('CREATE POLICY %I ON authn.%I USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))', t||'_tenant', t);
  END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON authn.recovery_codes TO tenant_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON authn.recovery_codes TO system_batch;
```

### `down.sql`

```sql
DROP TABLE IF EXISTS authn.recovery_codes;
```

**Replay**: up → down → up must be green (the `000010` house proof). Outstanding codes are
destroyed by the down — acceptable, they are short-lived secrets.

---

## 6. The recovery store and service

### 6.1 Store (`store.go`)

```go
// Issue supersedes any live code for the subject in ONE tx: mark live rows
// used, then insert. A concurrent Issue loses on ux_recovery_codes_live and
// retries once; the constraint is the authority (no advisory locks).
func (s *Store) Issue(ctx context.Context, tx pgx.Tx, tenantID, region, userID, codeHash string, ttl time.Duration) error

// Consume atomically claims a live, unexpired code. It returns
// ErrCodeInvalid when no live row matches (unknown, already used, expired,
// or a superseded code) — ONE sentinel for all four, so a caller cannot
// distinguish them and neither can a prober (021c A12 "three states …
// without leaking which").
// UPDATE … WHERE used_at IS NULL AND expires_at > now() ⇒ rowcount 0 ⇒ ErrCodeInvalid.
func (s *Store) Consume(ctx context.Context, tx pgx.Tx, tenantID, codeHash string) (userID string, err error)

// Expire purges rows older than the retention horizon. It runs on the EXISTING
// session-purge ticker (AUTHN_SESSION_PURGE_INTERVAL — §9 Q5 A: no second
// scheduler, no second env row; `0` disables that job), never on the request
// path. Correctness never depends on it: Consume reads expires_at, so a row
// that has not been swept yet is already unusable.
func (s *Store) Expire(ctx context.Context, before time.Time) (int64, error)
```

`ErrCodeInvalid = errors.New("recovery: code invalid")` — the single, uniform failure.

**Where the transaction opens (STRUCTURE rule 4 — `SET LOCAL app.tenant_id`/`region`):** every
`Store` method above takes an already-open `pgx.Tx`; the **`Service` opens it**, never the handler
and never the bare pool. `Service.Request` and `Service.Consume` run
`tenancy.Begin(ctx, t)` … `defer Rollback` (the `loginverify/verify.go:185-189` posture), so the
`recovery_codes` policy — which needs the session variable — always sees the tenant. `Expire` is
the one exception: it runs on the purge ticker under `system_batch`, which is
`NOBYPASSRLS`-scoped by design and takes an explicit `tenantID` argument, exactly like the existing
session purge. **Which scheduler, exactly (§9 Q5, answered 2026-11-11):** the *same* job that
drives that purge — `AUTHN_SESSION_PURGE_INTERVAL`, already parsed by
`modules/authn/config/config.go:107` via `envDurationAllowZero(..., time.Hour)` and already listed
at `docs/STRUCTURE.md:287`. **No second ticker, no new env row, no new `.PHONY` target.** `0`
disables the whole job, which is the operator control the question was really asking for. The
known lag — a recovery code expires in ~15 min but may linger up to the 1 h default tick — is
accepted as hygiene, not correctness: `Consume`'s `expires_at > now()` predicate means a lingering
row can never be claimed. A query issued on the bare pool would return zero rows silently;
nothing in this sub-design does that.

### 6.2 Why there is no `attempts` column

`code_hash` is derived **from the code**, so an attacker who does not know the code cannot find
the row to increment anything on; an attacker who does know it does not need attempts. Brute force
is therefore bounded by **entropy (40 bits)** plus the **A12 rate limiter** (`tenant‖client-IP`),
not by a counter. Adding an unreachable counter would be speculative code (priority/scope §2).

### 6.3 `Service` (`service.go`)

```go
// Service mints, delivers and consumes recovery codes (A11/A12).
type Service struct {
	store    *Store
	pool     *pgxpool.Pool
	notifier notify.Notifier
	master   keystore.MasterKey
	audit    auditcontract.AuditRecorder
	log      *slog.Logger
}

// Request handles A11 for tenant. It ALWAYS returns nil after a uniform
// response has been produced: a duplicate/unknown address, a dropped
// transport and a real code all answer identically (D-E6, 021c A11).
// equalize runs the duration floor (E14/A) before returning.
func (s *Service) Request(ctx context.Context, t tenancy.Tenant, email string, equalize func()) error

// Consume handles A12. It is TWO transactions, deliberately — not one.
//
// STRUCTURE rule 2 gives one owner per data store: `authn.recovery_codes` is
// authn's schema, `directory.credentials` is directory's. A single physical tx
// spanning both would mean authn running directory SQL on authn's connection,
// which the schema-per-module rule forbids. So the ordering carries the safety
// property instead of the rollback:
//
//   1. authn tx  : Store.Consume(code)  — atomic claim (used_at = now())
//                  + audit authn.recovery.reset. Commit.
//   2. directory : UserWriter.SetPassword — its own tx (password policy →
//                  argon2id → outbox + audit, 032ea §4.2).
//   3. on step-2 failure: authn tx — release the claim (used_at = NULL) and
//                  append authn.recovery.reset_abandoned (append-only: a second
//                  row, never an UPDATE of the first).
//
// INVARIANT: a committed password change never coexists with a LIVE code,
// because the claim commits before the password write can start. A failed
// password policy therefore leaves the code usable (step 3 released it) and the
// user may retry; if step 3 itself faults the code stays consumed — the user
// requests a new one. Fail closed in every branch; never fail open.
func (s *Service) Consume(ctx context.Context, t tenancy.Tenant, code, newPassword string) (subject string, err error)

// RevokeEnvelope mints and checks the one-time post-reset revoke token (E15/A).
func (s *Service) RevokeEnvelope(t tenancy.Tenant, subject string) (value string, err error)
func (s *Service) CheckRevokeEnvelope(t tenancy.Tenant, subject, value string) bool
```

**Code minting** (§6.3 detail):

```
code      = group(random 8 chars from Crockford base32, 4-4)   // "7K2P-9Q4M"
code_hash = hex(HMAC-SHA256(master, "recovery|"+tenantID+"|"+code))   // E13
body      = "We sent a code to …" rendered by the caller into the mail template
link      = <public base>/recover/confirm?code=<url-escaped code>
```

**The mail body** is built by `Service.Request` and carries: the code, the direct link, the TTL,
and the standard "if you did not request this, ignore it" line. `Notify` is called **after** the
row commits, synchronously (E14/A). The code and link appear in the message body only — never in
an error, an audit payload, or a log line.

**Audits** (in-tx, metadata-only, `Entry` shape from `mfa/service.go:359-370`):

| Action | Actor | Payload |
| --- | --- | --- |
| `authn.recovery.requested` | `system` (no subject known on the miss path) | `{"recipient_fp": …}` |
| `authn.recovery.code_issued` | `user/<subject>` | `{"recipient_fp": …}` |
| `authn.recovery.code_rejected` | `system` | `{"reason":"invalid_code"}` — **no** which-state detail |
| `authn.recovery.reset` | `user/<subject>` | `{}` |
| `authn.recovery.revoked_all` | `user/<subject>` | `{}` |

`Source: "authn.recovery"`, `Entity: "user/"+subject` where known, `CorrID`/`OpID` from
`gwycontract.RequestID/OpID`.

---

## 7. Routes and data flows

### 7.1 Route table

| Route | Method | Handler | Limiter |
| --- | --- | --- | --- |
| `/recover` | GET | `recoverGET` (A11) | — |
| `/recover` | POST | `recoverPOST` (A11) | `RecoveryRequestLimiter` key `tenant‖email` |
| `/recover/confirm` | GET | `confirmGET` (A12) | — |
| `/recover/confirm` | POST | `confirmPOST` (A12) | `RecoveryConfirmLimiter` key `tenant‖clientIP` |
| `/recover/revoke` | POST | `revokePOST` (E15/A) | — (authorised by the envelope) |

Dispatch cases are added to `handler.go`'s switch **above** the existing `/recover` case
(`handler.go:91-92` — `:96-97` is `/logout` + `/error`); `/recover/confirm` does not suffix-match `/recover`, so ordering is for readability
and future safety, matching the comment already there for `/register/mfa`.

### 7.2 A11 data flow

```
GET  /recover                        POST /recover  (RecoveryRequestLimiter.Allow(tenant‖email))
  │  start := now()                    │  start := now()
  │  render RecoverPage                │  ParseForm → email
  │                                    │  normalizeEmail → FieldError /email on malformed
  │                                    │  t := start; IdentifierResolver.ResolveSubject(tenant, email)
  │                                    │    (filters status='active' ONLY — no `verified` check, §9 Q2)
  │                                    │    ├ ErrUserNotFound → miss branch (no code, no notify)
  │                                    │    ├ err            → terminal 500 (deny-closed)
  │                                    │    └ subject        → recovery.Service.Request(...)
  │                                    │         issue code (supersede + insert, one tx)
  │                                    │         notify(Message{… code in Body …})
  │                                    │         audit authn.recovery.code_issued
  │                                    │  BOTH branches: sleep(max(0, 750ms - since(start)))   ← E14/A
  │                                    │    (750 ms is a hard-coded const — §9 Q1 A: NOT env)
  │                                    │  200 RecoverDone-ish uniform success render:
  │                                    │    "If an account exists for that email, we've sent a
  │                                    │     reset link. Check your inbox."
```

**Uniformity is structural, not cosmetic:** both branches execute the same *shape* of work
(resolve → equalize → floor → fixed copy) and the copy/status/timing are constants. The found
branch additionally does insert+notify, which is why the floor exists at all.

**Who A11 will and will not filter on (§9 Q2, answered 2026-11-11).** Two deliberate *inclusions*,
each a consequence of an earlier user decision rather than an oversight:

1. **A subject with no password credential is recovered.** `Consume`'s step 2 calls
   `UserWriter.SetPassword`, whose contract (`032ea` §4.2) is *"directory-enforced
   `tenants.password_policy` → argon2id hash → outbox + audit"* — it **creates** the `credentials`
   row when none exists. That is now the ordinary case, because `032ea` §8 Q2 A produces
   passkey-only accounts on A6 by design. **U-/I-test rows below assert exactly this.**
2. **The identifier need not be `verified`.** Under D-E5 every self-registered identifier lands at
   `verified=false`, and the verify-before-activate gate is deferred. `IdentifierResolver
   ResolveSubject` already filters on `status='active'` alone (`loginverify/verify.go:255-265`),
   so **this endpoint adds no `verified` predicate** — adding one would silently disable recovery
   for the whole self-service population. A tenant that wants the stricter rule turns on
   `authn.login.require_verified_identifier` once its login gate ships (registered in `032ea`
   §7; the gate itself is an index *Out of scope* carry-forward).

**Throttle copy** (`021c` A11 states row) on limiter exhaustion: *"Too many attempts. Try again in
a few minutes."* — coarse, no retry count, always renders the recovery path and the "Back to sign
in" link. **No lockout** on abuse (`021c` A11 decision): the limiter window lapses; the account is
never disabled by spam.

**A11 renders** `RecoverPage`: `Title "Reset your password"`, `EmailField` (`a-input`,
`autocomplete="email"`), `Submit "Send reset link"`, `Alternate Link "Back to sign in" → /login`,
`Help Link "Need help? Contact your admin"`, `Summary FormSummary`. No security questions, ever
(`021c` A11 decision).

### 7.3 A12 data flow

```
GET  /recover/confirm?code=XXXX-XXXX      POST /recover/confirm
  │  code := sanitize(r.URL.Query().       │  RecoveryConfirmLimiter.Allow(tenant‖clientIP)
  │         Get("code"))  ← prefilled      │    └ exhausted ⇒ the SAME "expired or already
  │  w.Header().Set("Referrer-Policy",     │      used" summary (no distinct throttle state)
  │         "no-referrer")                 │  ParseForm → code, new, confirm
  │  render RecoverConfirmPage             │  new != confirm ⇒ 422 /password_confirm
  │    Form{code(OTP, prefilled),          │  len(new) < 15 ⇒ 422 /password (policy floor;
  │          new-password, repeat,         │        tenants.password_policy is authoritative
  │          submit:"Set new password"}    │        and is enforced again inside SetPasswordTx)
  │                                        │  recovery.Service.Consume(tenant, code, new)
  │                                        │    ├ ErrCodeInvalid ⇒ 200 RecoverDone render is NOT
  │                                        │    │   used — instead the SAME confirm page with the
  │                                        │    │   single summary "This link has expired or was
  │                                        │    │   already used. Request a new one."
  │                                        │    ├ policy/infra err ⇒ 422 or 500 (deny-closed)
  │                                        │    └ ok ⇒ audit authn.recovery.reset
  │                                        │         render RecoverDonePage:
  │                                        │           ✓ Password updated
  │                                        │           "Sign in with your new password."
  │                                        │           [Sign out other devices] [Not now]
  │                                        │           ← the first carries the E15/A envelope
  POST /recover/revoke  (envelope)
    │  CheckRevokeEnvelope → false ⇒ 403 (never a 500, never a silent no-op)
    │  GlobalRevoker.RevokeAllForSubject(subject)
    │  audit authn.recovery.revoked_all
    │  303 → /login?recovered=1
```

**Three states, one message.** `ErrCodeInvalid` covers unknown / expired / used / superseded, and
the page renders exactly one copy — *"This link has expired or was already used. Request a new
one."* plus `Request a new link → /recover`. A wrong code on a still-live row produces the **same**
message: since `code_hash` is derived from the code, a wrong code simply finds no row, so there is
no branch to leak with. This satisfies `021c` A12's *"three states … without leaking which"* and
V5 (no reflection of request content).

**No auto-login** (`021c` A12 decision): the reset never establishes a session. The user signs in
fresh at A1 — which also proves the new credential works.

**`autocomplete`**: `code` → `one-time-code` (the existing `ui.OTP`), `new`/`confirm` →
`new-password` (`021c` A12 V6). **`Referrer-Policy: no-referrer`** on both the GET and the POST
response (`021c` A12 V5 / attack 9).

**Password floor copy** is the wireframe's literal *"Minimum 15 characters. No other rules."* —
the value shown comes from `tenants.password_policy` when it differs from the 15/64 default, and
**no composition rules are ever nagged** (NIST). The authoritative check stays inside
`SetPasswordTx` (`032ea` §5 step 6); authn's `len < 15` is a fast-fail for a better error, not the
policy.

**Sessions prompt default** (index **O7**): `[Sign out other devices]` is the **primary** button
and `[Not now]` the secondary — compromise is why the user is here. Neither is a checkbox; they are
two explicit actions, per the drawing.

---

## 8. Configuration, dev env, and the container

### 8.1 Env rows (new `Config` fields, `config.go`)

| Var | Purpose | Default |
| --- | --- | --- |
| `NOTIFIER_TRANSPORT` | `log` \| `smtp`; selects the `Notifier` implementation | `log` (log sink, never prints the secret — D-E8) |
| `SMTP_ADDR` | SMTP `host:port` | — (unset ⇒ `log`) |
| `SMTP_FROM` | envelope sender | — (required with `smtp`) |
| `SMTP_USERNAME` / `SMTP_PASSWORD` | optional AUTH credentials; `SMTP_PASSWORD` is a **secret, env-only** | — |
| `SMTP_TIMEOUT` | per-send dial/deadline budget (Go duration) | `5s` |

Validation in `FromEnv()`: unknown `NOTIFIER_TRANSPORT` ⇒ boot error; `smtp` with a missing
`SMTP_ADDR`/`SMTP_FROM` ⇒ boot error (never a silent fallback to `log` — E10/B). `SMTP_TIMEOUT`
uses the existing `envDuration` helper.

### 8.2 `deployments/compose/compose.yaml` (new service)

```yaml
  # Dev-only mail catcher for account recovery (032eb): SMTP on 1025, web UI +
  # JSON API on 8025. Always started by `make dev`, like `redis` — NOT behind a
  # profile (032eb §9 Q4, user 2026-11-11: a working mailbox with no extra
  # target beats leanness; `jaeger` keeps its `otel` profile because it is a
  # genuinely optional collector).
  # Mailpit, not MailHog — MailHog is archived (last release 2020-08) and its
  # UI carries an unfixed stored XSS (Exploit-DB 50971) that would run script
  # in the inbox that renders captured HTML. Mailpit is the maintained
  # drop-in on identical ports. Never in prod.
  mailpit:
    image: axllent/mailpit:v1.33
    ports:
      - "${SMTP_PORT:-1025}:1025"
      - "${MAILPIT_UI_PORT:-8025}:8025"
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:8025/api/v1/info"]
      interval: 2s
      timeout: 3s
      retries: 30
```

**No `Makefile` change.** With no `profiles:` key, `make dev` starts Mailpit with the rest of the
stack and `make dev-down` stops it — so `.PHONY` (`Makefile:5`) and `dev-otel` (`:67-68`) are
untouched. This is the *deliberate* difference from the `otel` pair, recorded in §9 Q4: a profile
exists so devs who do not need a collector pay nothing, and the user decided the recovery inbox is
worth paying for unconditionally.

Dev wiring when running recovery locally: `NOTIFIER_TRANSPORT=smtp`,
`SMTP_ADDR=localhost:1025`, `SMTP_FROM=asmita@localhost`. A unit/integration test that needs a
transport asserts against Mailpit's `GET /api/v1/messages`.

### 8.3 `docs/STRUCTURE.md` §5 additions

Four rows in the env table (`NOTIFIER_TRANSPORT`, `SMTP_ADDR`, `SMTP_FROM`,
`SMTP_USERNAME`/`SMTP_PASSWORD`, `SMTP_TIMEOUT`) plus one dev-infra line under the existing
`REDIS_PORT`-style rows: `SMTP_PORT` / `MAILPIT_UI_PORT` — *dev-only host ports for the compose
Mailpit service (032eb); always started by `make dev` (§9 Q4)*. The image is justified here:
**`axllent/mailpit:v1.33` — dev-only mail catcher, no volume, always-on in `make dev` (§9 Q4),
replaced MailHog (archived + unfixed XSS)**.

---

## 9. Open questions for the user at review

| # | Question | Recommended | Source |
| --- | --- | --- | --- |
| **Q1** ✅ **answered 2026-11-11** | Is the A11 duration floor 750 ms the right constant, and should it be env-tunable? | **A — fixed 750 ms constant, no env row.** It binds on **both** branches whenever the success branch's own work (argon2 + insert + send) finishes inside it, which is the normal path. `modules/authn` has **zero** env-tunable durations today, so this would have been the first `STRUCTURE.md` §5 row — and a response-timing security constant that an operator can silently lower by env is worse than one they cannot; a knob nobody tunes is speculative config. The scheduler-interval precedent (`AUTHN_SESSION_PURGE_INTERVAL`, Q5) is a different class: it paces background work, it does not shape a response. **Residual accepted and stated:** the floor stops binding only if a relay exceeds 750 ms (ceiling = the 2 s send timeout), and an attacker cannot induce our SMTP to be slow — a weak, non-reproducible signal, not a live oracle. No `STRUCTURE.md` §5 row is added. | `021c` A11, E14 |
| **Q2** ✅ **answered 2026-11-11** (two parts) | **Part 1:** should recovery be offered for a subject with **no password credential** (passkey-only)? **Part 2 (new):** should it be sent to a **`verified=false`** identifier? | **Part 1 = A — offer it; the code issues and `SetPassword` creates the credential.** This is no longer an edge case: `032ea` §8 Q2 A (answered the same day) makes `method=passkey` write **zero** `credentials` rows on A6, so this governs every passkey-first signup. Refusing would silently deny recovery to exactly the users `023`/`026` encourage, and a uniform no-code answer gives the user a dead end that looks like success. **Part 2 = A — send it regardless of `verified`.** `032eb` never mentioned `verified`, yet D-E5 inserts **every** self-registration at `verified=false` (verification gate deferred, research Q5), so gating here would make A11 unusable for the entire self-service population — no reset, and passkey-only accounts permanently unrecoverable. **No resolver change is needed:** `ResolveSubject` filters on `status='active'` only (`loginverify/verify.go:255-265`), never on `verified`, so the lookup already behaves this way. The future switch is `authn.login.require_verified_identifier` (registered in `032ea` §7, default `false`, consumer named in the index *Out of scope*) — a per-tenant decision, not this endpoint's. Consistent with D-E5 by construction. | `021c` §A11 · `026` · D-E5 · `032ea` §8 Q2 · `verify.go:255-265` |
| **Q3** ✅ **answered 2026-11-11** | Is `POST /recover/revoke` (E15/A) acceptable, or move the prompt onto the form (E15/B)? | **A — the one-time signed revoke envelope.** The only option that renders `021c:127-128` without amending it, and the only one that answers the real constraint: A12 mandates *never an auto-login*, so there is **no session** on the success page and a plain `POST` has nothing to authenticate against. **No new mechanism is invented** — `mfa/remember.go:26-27` already mints the identical `v1.<exp>.<b64url(mac)>` shape over the same master key with a different info string (`\"remember\"` → `\"recovery_revoke\"`), tested in this module. Needs no column, is single-use by construction, TTL 15 min, info-string-bound so it cannot be replayed as another action. **B rejected** — it moves the prompt *before* success, so the user decides whether to sign out other devices before knowing the reset worked, contradicting `021c:144` (*"offered, not forced"*). **C rejected** — a hijacker's session would survive a password reset. | E15 · `mfa/remember.go:26-27` · `021c:127-128` · `021c:144` |
| **Q4** ✅ **answered 2026-11-11** | Mailpit profile-gated (`make dev-mail`) or always-on in `make dev`? | **B — always-on, like `redis`** *(user's choice; supersedes the draft's A and index O6's draft recommendation)*. `mailpit` carries **no** `profiles:` key, so `make dev` starts it alongside postgres and redis and `make dev-down` stops it; **no `dev-mail` target is added** and `Makefile` is unchanged. The A-evidence is real and kept rather than deleted — `jaeger` is `profiles: ["otel"]` at `compose.yaml:34-36` with `make dev-otel` at `Makefile:67-68` — but the deciding input is research Q6/Q1: "`make dev` should give a working mailbox". An always-on dev container for a tool on the recovery path is the same call the file already makes for `redis`, likewise unprofiled. Index **O6** updated to match. | O6 · `compose.yaml:34-36` · `Makefile:67-68` |
| **Q5** ✅ **answered 2026-11-11** | Should `Expire` purge run on the existing session-purge ticker or be left to the DBA? | **A — attach to the existing `AUTHN_SESSION_PURGE_INTERVAL` ticker.** Reuses config already parsed at `config/config.go:107` (`envDurationAllowZero`, default `1h`) with an existing `STRUCTURE.md:287` row, so **no new env is added** — one scheduler, one disable switch, and `0` *is* the DBA escape hatch (which makes C a mode of A rather than a competing design). It is the same class of work as what that job already deletes (`023a` §7.9 PII-redaction + denylist-prune), and this doc's self-grill P1 already placed `Expire` there under `system_batch`. **B rejected:** a dedicated ticker would add a `STRUCTURE.md` §5 row, a second goroutine and a second disable switch for an interval nobody would tune differently. **Accepted hygiene cost, stated:** recovery codes live ~15 min against a 1 h default tick, so an expired row can linger up to an hour — correctness is untouched, because `Consume` reads `expires_at` and can never use it. Same scheduler/response-timing distinction settled in Q1. | `STRUCTURE` §5 · `config.go:107` · `023a` §7.9 |

---

## 10. Test plan (enumerated)

### Unit

| id | Assertion |
| --- | --- |
| **U1** | `FromConfig` with an unknown `NOTIFIER_TRANSPORT` errors; with `""` yields the log sink; with `smtp` + missing `SMTP_ADDR` errors (deny-closed, never falls back). |
| **U2** | The log sink's `Warn` call carries `recipient_fp` (12 hex chars) and **never** contains the raw address, `Subject` or `Body` — capture the handler and assert on the rendered record. |
| **U3** | `Fingerprint` is stable, 12 chars, and differs for two addresses. |
| **U4** | `sanitizeHeader("a\r\nBcc: x@y")` → `"aBcc: x@y"` — no CR/LF survives (header-injection proof). |
| **U5** | `sanitizeBody` strips bare CR. |
| **U6** | `SMTP.Notify` with an unroutable `SMTP_ADDR` returns an error within the timeout and does **not** panic. |
| **U7** | Code minting: exactly 8 Crockford chars grouped `4-4`, no `I`/`L`/`O`/`U`, `code_hash` ≠ code, and the same code + tenant hashes identically (deterministic HMAC). |
| **U8** | `recoverPOST` unknown address ⇒ HTTP 200, the exact uniform copy, and **no** `Notify` call (assert on a recording fake). |
| **U9** | `recoverPOST` known address ⇒ the same HTTP 200, same copy, and exactly one `Notify` whose `Body` contains the code. |
| **U10** | Duration floor: both branches take ≥ 750 ms (measured with a fake clock or a 600 ms floor override in tests). |
| **U11** | Limiter exhaustion on A11 ⇒ the exact throttle copy *"Too many attempts. Try again in a few minutes."*, no retry count, recovery + sign-in links still present. |
| **U12** | A12 `code != confirm` ⇒ 422 `/password_confirm`, values preserved. |
| **U13** | A12 `len(new) < 15` ⇒ 422 `/password` with the "Minimum 15 characters" copy. |
| **U14** | `confirmGET` sets `Referrer-Policy: no-referrer` and pre-fills the code field. |
| **U15** | Invalid/expired/used/superseded code ⇒ **identical** status, copy and render — a table-driven equality assertion across all four inputs. |
| **U16** | Successful reset never sets a session cookie (no auto-login, `021c` A12). |
| **U17** | `RevokeEnvelope` round-trip: valid once; a tampered value, an expired value and a value bound to a different subject all return false. |
| **U18** | `revokePOST` with an invalid envelope ⇒ 403, and `RevokeAllForSubject` is **never** called (recording fake). |
| **U19** | `Consume` on a subject with **no** `credentials` row (passkey-only) ⇒ step 2 still runs `SetPassword` and **creates** the row — assert the call is made rather than short-circuited (§9 Q2 part 1). No branch anywhere inspects `PasswordSet` before issuing a code. |

### Integration (`//go:build integration`)

| id | Assertion |
| --- | --- |
| **I1** | A11 known address ⇒ a `recovery_codes` row exists with `used_at IS NULL`, `expires_at ≈ now()+1h`, and `code_hash` ≠ the plaintext. |
| **I2** | A11 twice for the same subject ⇒ exactly **one** live row (`ux_recovery_codes_live`); the first code is now `used_at IS NOT NULL`. |
| **I3** | A11 unknown address ⇒ **zero** rows written, uniform 200, and no `Notify` — row count is the proof. |
| **I4** | **Recovery round-trip** (`spec.md` §5.1 `A-recovery`): A11 → poll Mailpit `GET /api/v1/messages` → assert one message to the address whose body contains the code → A12 with that code → password changed → **the old password no longer verifies** and the new one does (`CredentialVerifier`). |
| **I5** | Replaying the same code after success ⇒ `ErrCodeInvalid`, password unchanged. |
| **I6** | One-tx proof: force `SetPasswordTx` to fail (policy) ⇒ the code row is **still live** (rollback of the consume) and no password row changed. |
| **I7** | The two-phase shape is proven directly, not assumed: (a) happy path ⇒ code claimed, password changed, exactly one `authn.recovery.reset` row (metadata-only — no email, no code); (b) injected `SetPassword` failure ⇒ **password unchanged AND code released** (`used_at IS NULL`, the same code retryable) plus one `authn.recovery.reset_abandoned` row; (c) injected release failure ⇒ password unchanged and code **stays consumed** (fail closed); (d) in no interleaving does a committed password change coexist with a live code. |
| **I8** | `revokePOST` with a valid envelope ⇒ the subject's sessions are gone (`SessionReader` shows none active); `authn.recovery.revoked_all` audited once. |
| **I9** | RLS: a second tenant's context cannot read or consume the first tenant's code (`000012` policy proof). |
| **I10** | Migration replay: `000012` up → down → up green. |
| **I11** | A11 with `NOTIFIER_TRANSPORT` unset (log default) ⇒ uniform 200 **and** a `notification.dropped` warning with `recipient_f​p`, no address anywhere in the captured log. |
| **I12** | A11 throttle: 11 posts for one address in the window ⇒ the 11th gets the throttle copy; a *different* address in the same tenant is unaffected (key space proof). |
| **I13** | A12 throttle by IP: 11 bad-code posts ⇒ the 11th gets the uniform expired/used summary. |
| **I14** | An SMTP send failure (point `SMTP_ADDR` at a closed port) ⇒ A11 still returns the uniform 200 and logs `notify_failed` — **the response never changes** (E10/A). |
| **I17** | `Expire` runs under the **existing** `AUTHN_SESSION_PURGE_INTERVAL` job: with the interval set to a short value the ticker sweeps past-`expires_at` rows, and with `0` it never runs — asserting **no second scheduler and no new env var** exist in `config.go` for recovery (§9 Q5 A). Rows not yet swept are still unusable: `Consume` on a swept-and-not-swept expired code both return the single `ErrCodeInvalid`. |
| **I15** | **Passkey-only recovery, end to end:** register with `method=passkey` (`032ea` I15), request A11, follow A12, set a password ⇒ **one `directory.credentials` row now exists** and `AccountProfile.PasswordSet` flips to `true`; before A12 the count was 0 (§9 Q2 part 1). |
| **I16** | **Unverified identifier resolves:** a self-registered identifier at `verified=false` (D-E5) is found by A11, the code delivers, and A12 succeeds — asserting `ResolveSubject` carries **no** `verified` predicate (§9 Q2 part 2; guard against a future filter that would disable recovery wholesale). |

### Migration replay

`000012_authn_recovery` up → down → up (I10). No other schema change in this sub-design.

---

## 11. Verify record

| Check | Command | Result | When |
| --- | --- | --- | --- |
| build + vet + lint + boundary + unit | `PATH="$PATH:$(go env GOPATH)/bin" make check` | **exit 0** — 39 packages `ok`, 0 `FAIL`, `0 issues` on every lint target | 2026-11-18 |
| integration (DSN trio) | `make test-integration` | **exit 0** — 45 packages `ok`, 0 `FAIL` (incl. `cmd/asmita` = I3–I16, `internal/recovery` = I1/I2/I9/I17, the `000012` replay) | 2026-11-18 |
| docs links | `make docs-links` | **ok — 484 links checked** (class L 193 / class C 291) | 2026-11-18 |
| `A-recovery` proof | `make dev` (Mailpit is always-on, §9 Q4) → A11 → message visible in `localhost:8025` → A12 → fresh sign-in with the new password | **PASS**, transcript below | 2026-11-18 |

**Live `A-recovery` walk (production wiring, real Postgres/RLS, real SMTP to Mailpit):**

Binary `cmd/asmita` on `127.0.0.1:8099`, tenant `acme`, `AUTHN_INSECURE=1`,
`NOTIFIER_TRANSPORT=smtp`, `SMTP_ADDR=localhost:1025`, `SMTP_FROM=asmita@localhost`.

| Step | Result |
| --- | --- |
| `POST /t/acme/register` (A6, password method) | `303` — the fixture account (new password `walk-old-password-1`) |
| `POST /t/acme/recover` | `200` — *“If an account exists for that email, we've sent a reset link. Check your inbox.”*, `duration_ms 770` (the 750 ms floor is visible in the access log) |
| Mailpit `GET /api/v1/messages` → `/api/v1/message/{id}` | one message, subject *“Reset your password”*, body carries `Your recovery code: FZ2H-F5WB` **and** the issuer-derived link `http://127.0.0.1:8099/t/acme/recover/confirm?code=FZ2H-F5WB` (never `Host`-derived, C6) |
| `POST /t/acme/recover/confirm` (code + new password) | `200` — done page with the hidden `subject` + `token` (the revoke envelope) |
| replay the same code | `422` — *“This link has expired or was already used. Request a new one.”* (the one uniform rejection copy) |
| `POST /t/acme/recover/revoke` (valid envelope) | `303 → /t/acme/login?recovered=1`; `authn.sessions` for the subject shows `end_reason='revoked'` |
| `POST /t/acme/recover/revoke` (tampered envelope) | `403` — the MAC check rejects before the revoker is called |
| sign-in with the **old** password | `303` back to `/login`, A2 re-renders *“…is incorrect.”* — the old credential is dead |
| sign-in with the **new** password | `303 → /t/acme/consent` — the reset password is live |
| `authn.recovery.*` audit read-back | `code_issued`, `reset`, `code_rejected`, `revoked_all` — every payload metadata-only (`{"recipient_fp":"…"}` / `{"reason":"invalid_code"}` / `{}`), never the address, the code or the link |
| `authn.recovery_codes` read-back | one row, `used_at IS NOT NULL`, `expires_at - created_at = 01:00:00` |
| `directory.identifiers` read-back | `email | walk-…@example.com | verified=false` — recovery works for an unverified identifier (D-E5, §9 Q2) |
| log-sink run (`NOTIFIER_TRANSPORT` unset) | `200` + one `WARN notify: delivery dropped — no transport configured` carrying `recipient_fp=acb1bdd1bbbf`, `body_bytes=299`; **zero** occurrences of the address in the whole server log |

## 12. Corrections & deviations

| # | Item | Disposition |
| --- | --- | --- |
| **C1** | **§6.3 claimed `Service.Consume` ran the code claim and the password write in ONE tx** — *"A failure rolls back BOTH"* (independent critic F2, BLOCKER; `contract.UserWriter.SetPassword(ctx, …)` has no tx parameter, `032ea` §4.2, and the two modules own two schemas) | **Corrected in §6.3.** A single physical tx across `authn.recovery_codes` and `directory.credentials` is architecturally unavailable — STRUCTURE rule 2 gives one owner per data store, so authn may not run directory SQL on its own connection. The **rejected** alternative was a tx-taking contract method (`SetPasswordTx(ctx, tx, …)`); it would have authn's transaction hold directory's writes, which is the same rule violation by another name. Replaced with an explicit **two-phase ordering** — claim (authn tx, commits first) → password (directory tx) → release on failure — whose invariant is *stronger* than the one it replaced: a committed password change can never coexist with a live code. Failure matrix + four new assertions are in §6.3 and **I7**. |
| **C2** | **Line citations drifted** (independent critic F11): the `/recover` dispatch case and `dev-otel` | Fixed: `handler.go:91-92` (not `:96-97`, which is `/logout` + `/error`) and `Makefile:67` (not `:68`), both occurrences. |
| **C3** | **A new audit action is introduced by C1** — `authn.recovery.reset_abandoned` | Not speculative: it is the append-only record that a claimed code was released after the password write failed, and without it the trail would show `authn.recovery.reset` for an attempt that never completed. Audit is append-only (rule 3), so this is a **second row**, never an update of the first. |
| **C4** | The **service** owns resolve + notify; the handler only renders | `Service.Request(ctx, t, email, confirmURL, equalize)` (§6.1). The miss branch has to pay the same floor and write `authn.recovery.requested`, so the branch decision cannot live in a handler that must stay branch-blind. |
| **C5** | `Store.Release` keys on **`code_hash`**, not the row id | The claim (`Consume … RETURNING user_id`) hands back the subject, not the id; `(tenant_id, code_hash)` is the exact key `Consume` already uses, so release cannot touch a row it did not claim. |
| **C6** | The A12 link arrives as **`Deps.RecoverURL`**, a `func(ctx) string` — never `r.Host` | Built at the composition root from `issuer.Resolver.Issuer(slug)` + `/recover/confirm` (D-E11). An empty builder is a terminal 500 through `recoveryReady`, so a missing wiring can never mail a request-derived link. |
| **C7** | `notify.SMTP` is **opportunistic STARTTLS on `net/smtp`** | Zero new Go dependencies (D-E8): Mailpit on `:1025` is plaintext, a 587 relay advertises STARTTLS. Header values are CR/LF-stripped before they reach the wire (U4). |
| **C8** | A12's field ids/names are **`code` / `password` / `confirm`** | `a-form-summary` anchors `href="#<id>"`, so the error id must equal the input id — the `032c` A5 rule, restated for the OTP input. |
| **C9** | `Service.store` is the narrow **`codeStore`** interface (`Issue`/`Consume`/`Release`) | Lets the branch matrix (miss / notify-fault / policy-fault / release-fault) be unit-tested without a database; production wires the single `*Store`. Not speculative — every method has a caller and a test. |
| **C10** | `Service.Revoke` writes **`authn.recovery.revoked_all`** itself | The audit row belongs with the action, exactly like `mfa.Service`; the handler never writes audit. |
| **C11** | **Two horizons, both constants**: `codeTTL = 1h` (the link) and `recoveryRetention = 24h` (the sweep) | E12/A's hour is the security window; keeping the row a day gives the audit trail something to correlate. Neither is an env row (§9 Q1/Q5) — the sweep rides the existing `AUTHN_SESSION_PURGE_INTERVAL` ticker. |
| **C12** | The revoke envelope is **action-bound, 15 min, replay-idempotent** — not nonce-consumed | E15's “single-use by construction” means single-*purpose*: the MAC binds `recovery_revoke|tenant|subject|exp`, so a replay inside the TTL re-runs an idempotent revoke (`303`) and a token aimed at another subject fails the MAC (`403`). A nonce table would add state to protect an action that is already idempotent. |
| **C13** | **Implementation-critic pass, in-session, 2026-11-18** — the `implementation-critic` subagent was unavailable (provider usage limit), so the review ran in the parent session against the full diff | Verdict **APPROVED WITH CHANGES**, 10 findings, all applied: **F1** the README claimed `code_hash = sha256_hex` — the implementation is the keyed `HMAC-SHA256(master, "recovery|"+tenant+"|"+code)` (E13/A); **F2** the README claimed `expires_at` 24 h — `codeTTL` is 1 h, 24 h is the retention sweep (C11); **F3** `authn.recovery.requested` was documented as the hit path with a subject — the code writes it on the **miss** path (`actor=system`, `recipient_fp`), matching §6.3; **F4** `code_rejected` was documented as covering “over the attempt cap” — the A12 throttle never reaches the engine, so the row means unknown/expired/used; **F5** `recover-done.html` rendered the revoke form even when the token mint failed (`token == ""` ⇒ the button would 403) — the form is now `{{if .Data.Token}}`-guarded; **F6** `flows.Recovery.RevokeEnvelope`'s doc comment still said “one-time authority” — reworded to action-bound/replay-idempotent (C12); **F7** the recovery audit assertions were tenant-wide, and because audit is append-only a re-run against the same database inflates the counts — now scoped to `subject = 'user/'||subject` (and `code_rejected` bounded by `occurred_at > start`); **F8** `TestAuthnSessionBootstrapMigrationReplay` downed one step and asserted version 10, which broke at head 12 (it downed `000012` instead of `000011`) — it now walks down to `000011`'s predecessor so every later migration is transparent to it; **F9** two unchecked `Close()` in `notify/smtp.go` (errcheck) — `defer func() { _ = … }()`; **F10** `gofmt` drift in `recovery/service.go`'s numbered-list comment — reformatted. No finding changed the approved design. |
| **C14** | **Accepted risk, recorded**: the code space is 40 bits (8 Crockford chars) and the stored value is a **keyed** HMAC, not a bare digest | A database-only leak cannot brute-force the codes offline without `AUTHN_SIGNING_KEY_MASTER`; online guessing is bounded by the A12 throttle (10 / 5 min / tenant‖IP) and the 1 h TTL. Both are approved decisions (E12/A, E13/A) — recorded here so a future reviewer does not “fix” the hash without also re-opening the key-management story. |

## 13. Independent critic record

### Round 1 — self-grill (`design-grill` answers 1–17 + §2b probes), 2026-11-11

**Verdict: APPROVED WITH CHANGES — the one BLOCKER-class gap is fixed in §6.1; no open finding.**

| Probe | Result | Finding |
| --- | --- | --- |
| **P1** tenancy/RLS execution trace | **FAIL → fixed in §6.1 (BLOCKER)** | The `Store` methods all take an open `pgx.Tx`, but nothing said *who opens it*, so an implementer could call them on the bare pool — where `recovery_codes`' RLS policy needs `SET LOCAL app.tenant_id` and would return **zero rows silently**. §6.1 now states it outright: the **`Service` opens `tenancy.Begin(ctx, t)`** … `defer Rollback` (the `loginverify/verify.go:185-189` posture), never the handler, never the pool; `Expire` is the single exception and runs on the purge ticker under `system_batch` with an explicit `tenantID`, like the existing session purge. |
| **P2** branch equivalence (enumeration oracle) | **PASS** | `Request` *"ALWAYS returns nil after a uniform response has been produced"* — duplicate/unknown address, dropped transport and a real code answer identically (D-E6 + `021c` A11), with the 750 ms floor (E14/A) removing the timing channel. `Consume` collapses unknown / used / expired / superseded into **one** `ErrCodeInvalid`, so a prober cannot tell them apart. |
| **P3** error taxonomy | **PASS, but its original justification was wrong (F2)** | Single sentinel; a transport fault never renders as *"we've sent it"* differently from success — and never as *verified*. The original note claimed `Consume` *"rolls back BOTH"* with the password write; the independent critic showed that is impossible, because `contract.UserWriter.SetPassword` owns its own transaction (`032ea` §4.2) and the two modules own two schemas (STRUCTURE rule 2). §6.3 now specifies a **two-phase claim → password → release-on-failure** ordering whose invariant is stronger than the one it replaced: a committed password change can never coexist with a live code, and a failed password policy still leaves the code usable. |
| **P4** call-site & test-feasibility | **PASS** | Every member has a caller: `Notifier` ← `Service` ← handlers; `RevokeEnvelope`/`CheckRevokeEnvelope` ← E15/A; `Expire` ← purge ticker; `equalize` ← E14/A. No dangling interface method. |
| **P5** read/write validation symmetry | **PASS (n/a)** | Recovery has no read path that validates anything — `Consume` is a claim, not a validation of user input. The password is validated by `tenants.password_policy` inside the write, which is the strict side. |
| **P6** reconciliation sweep | **PASS** | §9 Q1–Q5 recorded — and **all five answered by the user 2026-11-11** (Q1 fixed 750 ms, no env · Q2 recovery offered to passkey-only **and** to `verified=false` · Q3 revoke envelope · Q4 Mailpit always-on, superseding O6 · Q5 existing purge ticker), each mirrored into the sections above; the §7.2 diagram and §6.3's *"after the row commits"* ordering agree (notify post-commit in both); the Mailpit compose + `make dev` + `STRUCTURE.md` §5 env rows are all listed in §14. |

**Answers 1–17:** why-preamble present · options for every decision (E9–E16) · implementation-ready
(verbatim migration `000012`, verbatim `Notifier`, verbatim store/service signatures) · §9 open
questions · verify record · corrections · same-change docs · **no new Go dependency** (`net/smtp`
is stdlib) · one new container image, justified in `STRUCTURE.md` §5 · module boundary held
(`authn` owns `recovery_codes`, notifies through `libs`' seam, writes the password through
`directory/contract.UserWriter`).

### Round 2 — independent critic (`design-critic` agent), 2026-11-11

**Verdict: REWORK → the BLOCKER for this doc applied; re-grill required on F2 only.**

| # | Sev | Finding | Disposition |
| --- | --- | --- | --- |
| **F2** | **BLOCKER** | §6.3 claimed `Service.Consume` ran claim + password + audit in **ONE tx** (*"rolls back BOTH"*). `contract.UserWriter.SetPassword(ctx, …)` has **no tx parameter** (`032ea` §4.2) — it opens its own transaction — so the shape has **two commits**. Failure order that breaks it: `SetPassword` commits, then Consume's tx faults ⇒ **password changed while the one-time code is still live**, the exact property A12 exists to prevent. **I7** could not prove an atomicity the shapes do not have. | **Applied (§6.3 + C1).** A single physical tx across `authn.recovery_codes` and `directory.credentials` is **architecturally unavailable** — STRUCTURE rule 2 gives one owner per data store, so the rejected alternative (a tx-taking `SetPasswordTx` contract method) is the same violation by another name. Replaced with an explicit **two-phase ordering**: claim (authn tx, commits first) → password (directory tx) → release + `authn.recovery.reset_abandoned` on failure. The invariant is *stronger* than the original claim: a committed password change can never coexist with a live code, and a failed password policy still leaves the code retryable. New audit action recorded as **C3** (append-only: a second row, never an UPDATE). **I7** re-specified as four assertions (happy / password-fault / release-fault / no-interleaving). |
| **F11** | **NIT** | Two citations drifted: the `/recover` dispatch case is `handler.go:91-92` (not `:96-97`, which is `/logout` + `/error`) and `dev-otel` is `Makefile:67` (not `:68`, both occurrences). | **All corrected.** Correction **C2**. |

**Probes after correction:** P1 PASS · P2 PASS · P3 PASS (its original justification replaced — see
the round-1 P3 row, amended in place) · P4 PASS · P5 PASS · P6 PASS.

## 14. Same-change docs

- `modules/authn/README.md` — `/recover`, `/recover/confirm`, `/recover/revoke`, `Notifier`, the
  six env vars, migration `000012`.
- `docs/STRUCTURE.md` §5 — the env rows + the Mailpit dev-infra justification (§8.3).
- `deployments/compose/compose.yaml` — the `mailpit` service (**always-on, no profile**);
  **`Makefile` unchanged** — §9 Q4 chose B, so no `dev-mail` target exists.
- `021c` §A11/§A12 — **no deviation recorded**: the walk matched the approved wireframes (uniform
  A11 copy, A12's three fields, the done page's containment offer).
- `libs/ui` — `RecoverPage` / `RecoverConfirmPage` / `RecoverDonePage` + the `a-otp`
  `InputMode`/`Label` extension (`020b` §3 inventory unchanged: `a-otp` gained attributes, not a
  new component).
- `modules/authn/README.md` — the recovery surface in *Does*, the `recovery_codes` table row,
  `000012`, the six `authn.recovery.*` actions, the `internal/recovery`/`internal/notify`/
  `flows/recover.go`/page rows, the six env rows, the test-proof row and five invariant bullets.
- `.github/workflows/ci.yml` — a `mailpit` service (`axllent/mailpit:v1.33`, ports 1025/8025,
  `wget -qO- /api/v1/info` health gate) so I4's round-trip runs in CI; the test `t.Skip`s when
  Mailpit is unreachable, so a local run without `make dev` still passes.
- `cmd/asmita/internal/migrate/authn_migration_integration_test.go` — `recoveryTables` added to
  the full up/down/up replay, and the `000011` replay made head-relative (C13/F8).
- `032ea` §8 Q2 — **cross-reference (§9 Q2 part 1):** recovery now has to *create* a credential
  because passkey-only signup is real; noted in both docs so neither is read as assuming an
  existing password.
- index D-E5 — **note (§9 Q2 part 2):** A11 deliberately mails an unverified identifier, which is
  D-E5's direct consequence; `authn.login.require_verified_identifier` is the future per-tenant
  switch and its gate remains an *Out of scope* carry-forward.
- `spec.md` §5.1 — `A-recovery` moves from unmet to demonstrated at close.
- HTML companion: `032eb-recovery.html`.
