package session

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/evbus"
	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

const (
	keyIdleTTL      tenantconfig.Key = "authn.session.idle_ttl"
	keyAbsoluteTTL  tenantconfig.Key = "authn.session.absolute_ttl"
	keyAccessTTL    tenantconfig.Key = "authn.session.access_ttl"
	keyRefreshTTL   tenantconfig.Key = "authn.session.refresh_ttl"
	keyGraceSeconds tenantconfig.Key = "authn.session.grace_seconds"
	keyHistoryDays  tenantconfig.Key = "authn.session.history_days"
	keyLocationEn   tenantconfig.Key = "authn.session.location.enabled"
	keyReuseEraser  tenantconfig.Key = "authn.session.reuse_eraser"
)

// Fail-closed defaults (023 §5.3) used when the resolved Effective carries no
// value for a session key.
const (
	defaultIdleTTL     = 720 * time.Hour
	defaultAbsoluteTTL = 2160 * time.Hour
	defaultHistoryDays = 30
	defaultGraceSecs   = 30
)

// locationSourceCDN is the location_source value written by the trusted-header
// resolver (the only implementation in M2.2; §7.3).
const locationSourceCDN = "cdn_header"

// Store owns session state (§7.6).
type Store struct {
	pool   *pgxpool.Pool
	cfg    func(ctx context.Context) (tenantconfig.Effective, error)
	audit  auditcontract.AuditRecorder
	outbox EventAppender
	now    func() time.Time
}

// EventAppender is the 1-method outbox seam this consumer declares (rule 5);
// *outbox.Store satisfies it. A nil appender skips the event write while the
// audit row still commits (034a §3.3 nil posture).
type EventAppender interface {
	Append(ctx context.Context, tx pgx.Tx, e evbus.Event) error
}

// DefaultNow is the store's clock.
func DefaultNow() time.Time { return time.Now().UTC() }

// New returns a Store over pool. cfg resolves the tenant's Effective config
// (nil ⇒ read tenantconfig.EffectiveFromContext, the D4-A request-path source).
// now is the injectable clock (nil ⇒ DefaultNow). outbox is the E1–E4 event
// seam (nil ⇒ audit-only).
func New(pool *pgxpool.Pool, audit auditcontract.AuditRecorder, cfg func(ctx context.Context) (tenantconfig.Effective, error), now func() time.Time, outbox EventAppender) *Store {
	if now == nil {
		now = DefaultNow
	}
	if cfg == nil {
		cfg = effectiveFromContext
	}
	return &Store{pool: pool, audit: audit, cfg: cfg, now: now, outbox: outbox}
}

func effectiveFromContext(ctx context.Context) (tenantconfig.Effective, error) {
	eff, _ := tenantconfig.EffectiveFromContext(ctx)
	return eff, nil
}

// SessionInput is the login-request device context carried across the widened
// loginstub Authorizer seam (§7.8): the parsed device, its correlation hash, the
// client IP, and the policy-permitted approximate location. It is built in
// loginstub from the login *http.Request (the only place the request exists).
type SessionInput struct {
	Device   contract.DeviceInfo
	UAHash   string
	IP       string
	Location *contract.Location
}

// NewSession is input for creating a session.
type NewSession struct {
	Subject    string
	AMR        []string
	AAL        int
	ACR        string
	AuthMethod string
	ClientID   string
	Device     contract.DeviceInfo
	UAHash     string
	IP         string
	Location   *contract.Location
}

// Session is the stored session shape.
type Session struct {
	ID            string
	Subject       string
	Active        bool
	Version       int64
	CreatedAt     time.Time
	AuthTime      time.Time
	LastActiveAt  time.Time
	IdleExpiresAt time.Time
	ExpiresAt     time.Time
	EndedAt       *time.Time
	EndReason     *string
	AMR           []string
	AAL           int
	ACR           string
	AuthMethod    string
}

type currentSessionKey struct{}

// WithCurrentSessionID marks the caller's own session id on the context so List
// can flag it (§7.2: "Current comes from the verified session context at call
// time"). Set by the M2.5 session middleware; absent ⇒ no row is marked current.
func WithCurrentSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, currentSessionKey{}, id)
}

// CurrentSessionID returns the current-session marker, or "" when unset.
func CurrentSessionID(ctx context.Context) string {
	id, _ := ctx.Value(currentSessionKey{}).(string)
	return id
}

func (s *Store) eff(ctx context.Context) (tenantconfig.Effective, error) {
	return s.cfg(ctx)
}

// ttl reads a positive duration policy value, else fallback.
func (s *Store) ttl(ctx context.Context, key tenantconfig.Key, fallback time.Duration) time.Duration {
	eff, err := s.eff(ctx)
	if err != nil {
		return fallback
	}
	if v, ok := eff.Policy(key); ok {
		if d, ok := v.(time.Duration); ok && d > 0 {
			return d
		}
	}
	return fallback
}

// idleTTL reads authn.session.idle_ttl, allowing 0 (idle logout disabled).
func (s *Store) idleTTL(ctx context.Context) time.Duration {
	eff, err := s.eff(ctx)
	if err != nil {
		return defaultIdleTTL
	}
	if v, ok := eff.Policy(keyIdleTTL); ok {
		if d, ok := v.(time.Duration); ok && d >= 0 {
			return d
		}
	}
	return defaultIdleTTL
}

func (s *Store) bool(ctx context.Context, key tenantconfig.Key, fallback bool) bool {
	eff, err := s.eff(ctx)
	if err != nil {
		return fallback
	}
	if v, ok := eff.Policy(key); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return fallback
}

func (s *Store) days(ctx context.Context, key tenantconfig.Key, fallback int) int {
	eff, err := s.eff(ctx)
	if err != nil {
		return fallback
	}
	if v, ok := eff.Policy(key); ok {
		switch d := v.(type) {
		case int:
			if d >= 0 {
				return d
			}
		case int64:
			if d >= 0 {
				return int(d)
			}
		}
	}
	return fallback
}

// Create mints a session for a freshly authenticated login and joins the
// caller's transaction so the session row, its device row, and the
// authn.session.created audit row commit atomically (§7.6/§7.8).
func (s *Store) Create(ctx context.Context, tx pgx.Tx, in NewSession) (Session, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return Session{}, errors.New("session: tenant not in context")
	}
	id, err := ids.New()
	if err != nil {
		return Session{}, err
	}
	now := s.now()
	idleExp, exp := s.expiries(ctx, now)
	locEnabled := s.bool(ctx, keyLocationEn, true)
	var ip *string
	var loc *contract.Location
	if locEnabled {
		if in.IP != "" {
			v := in.IP
			ip = &v
		}
		loc = in.Location
	}
	if in.AMR == nil {
		in.AMR = []string{}
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO authn.sessions
  (tenant_id, region, id, subject, client_id, active, authenticated_at, issued_at, last_active_at,
   idle_expires_at, expires_at, aal, acr, amr, auth_method, remember_me, ended_at, end_reason, version)
VALUES ($1,$2,$3,$4,$5,true,$6,$7,$8,$9,$10,$11,NULLIF($12,''),$13,$14,false,NULL,NULL,0)`,
		t.ID, t.Region, id, in.Subject, in.ClientID, now, now, now, idleExp, exp,
		in.AAL, in.ACR, in.AMR, in.AuthMethod); err != nil {
		return Session{}, err
	}

	var uaHash *string
	if in.UAHash != "" {
		v := in.UAHash
		uaHash = &v
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO authn.session_devices
  (tenant_id, region, session_id, ua_family, ua_version, os_family, os_version, device_type,
   browser, is_mobile, raw_ua_hash, ip_address, location_country, location_city, location_source,
   first_seen_at, last_seen_at, pii_purged_at)
VALUES ($1,$2,$3,$4,'',$5,'',$6,$7,$8,$9,$10,$11,$12,$13,$14,$14,NULL)`,
		t.ID, t.Region, id, in.Device.Family, in.Device.OS, in.Device.DeviceType, in.Device.Browser,
		in.Device.Mobile, uaHash, ip, locationCountry(loc), locationCity(loc), locationSource(loc), now); err != nil {
		return Session{}, err
	}

	entry, err := s.newEntry(ctx, t, in.Subject, "authn.session.created", id)
	if err != nil {
		return Session{}, err
	}
	// Q-A9(a): enrich the shared payload before the audit so the audit row and
	// the session.created event carry the same metadata-only keys (SH-D3).
	payload, err := json.Marshal(map[string]any{
		"client_id": in.ClientID,
		"amr":       in.AMR,
		"aal":       in.AAL,
		"acr":       in.ACR,
	})
	if err != nil {
		return Session{}, err
	}
	entry.Payload = payload
	if err := s.audit.RecordAudit(ctx, tx, entry); err != nil {
		return Session{}, err
	}
	if err := s.appendEvent(ctx, tx, t, entry, outbox.SubjectSessionCreated); err != nil {
		return Session{}, err
	}

	return Session{
		ID: id, Subject: in.Subject, Active: true, Version: 0, CreatedAt: now, AuthTime: now,
		LastActiveAt: now, IdleExpiresAt: idleExp, ExpiresAt: exp,
		AMR: in.AMR, AAL: in.AAL, ACR: in.ACR, AuthMethod: in.AuthMethod,
	}, nil
}

// expiries computes the session's idle and absolute expiry from the resolved
// Effective (023a §7.6). idle_ttl = 0 disables idle logout (idle expiry tracks
// the absolute bound); unset/invalid values fall back to the §5.3 defaults.
func (s *Store) expiries(ctx context.Context, now time.Time) (idleExp, absExp time.Time) {
	absExp = now.Add(s.ttl(ctx, keyAbsoluteTTL, defaultAbsoluteTTL))
	idleExp = absExp
	if idle := s.idleTTL(ctx); idle > 0 {
		idleExp = now.Add(idle)
	}
	return idleExp, absExp
}

func locationCountry(l *contract.Location) *string {
	if l == nil || l.Country == "" {
		return nil
	}
	return &l.Country
}

func locationCity(l *contract.Location) *string {
	if l == nil || l.City == "" {
		return nil
	}
	return &l.City
}

func locationSource(l *contract.Location) *string {
	if l == nil {
		return nil
	}
	s := locationSourceCDN
	return &s
}

func (s *Store) Get(ctx context.Context, id string) (Session, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return Session{}, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var sess Session
	var endedAt *time.Time
	var endReason *string
	err = tx.QueryRow(ctx, `
SELECT id, subject, active, version, issued_at, authenticated_at, last_active_at, idle_expires_at, expires_at,
       ended_at, end_reason, aal, COALESCE(acr,''), amr, auth_method
FROM authn.sessions
WHERE tenant_id=$1 AND id=$2`, t.ID, id).
		Scan(&sess.ID, &sess.Subject, &sess.Active, &sess.Version, &sess.CreatedAt, &sess.AuthTime, &sess.LastActiveAt,
			&sess.IdleExpiresAt, &sess.ExpiresAt, &endedAt, &endReason, &sess.AAL, &sess.ACR, &sess.AMR, &sess.AuthMethod)
	if err != nil {
		return Session{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, err
	}
	sess.EndedAt = endedAt
	sess.EndReason = endReason
	return sess, nil
}

// GetFresh is Get plus the throttled idle slide (033 D7): when last_active_at
// is older than touchEvery, last_active_at/idle_expires_at (capped at
// expires_at) and version advance in the SAME tx. Read-only when the row was
// touched recently. ErrNoRows ⇒ (Session{}, pgx.ErrNoRows) as Get.
func (s *Store) GetFresh(ctx context.Context, id string, touchEvery time.Duration) (Session, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return Session{}, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var sess Session
	var endedAt *time.Time
	var endReason *string
	err = tx.QueryRow(ctx, `
SELECT id, subject, active, version, issued_at, authenticated_at, last_active_at, idle_expires_at, expires_at,
       ended_at, end_reason, aal, COALESCE(acr,''), amr, auth_method
FROM authn.sessions
WHERE tenant_id=$1 AND id=$2`, t.ID, id).
		Scan(&sess.ID, &sess.Subject, &sess.Active, &sess.Version, &sess.CreatedAt, &sess.AuthTime, &sess.LastActiveAt,
			&sess.IdleExpiresAt, &sess.ExpiresAt, &endedAt, &endReason, &sess.AAL, &sess.ACR, &sess.AMR, &sess.AuthMethod)
	if err != nil {
		return Session{}, err // pgx.ErrNoRows passes through as Get does
	}
	sess.EndedAt = endedAt
	sess.EndReason = endReason
	if touchEvery > 0 && time.Since(sess.LastActiveAt) >= touchEvery {
		idle := s.idleTTL(ctx).Seconds()
		if _, err := tx.Exec(ctx, `
UPDATE authn.sessions
SET last_active_at=$1::timestamptz,
    idle_expires_at=CASE WHEN $2::float8 > 0
                         THEN LEAST($1::timestamptz + make_interval(secs => $2::float8), expires_at)
                         ELSE expires_at END,
    version=version+1
WHERE tenant_id=$3 AND id=$4`, s.now(), idle, t.ID, id); err != nil {
			// touch fault ⇒ session still valid (D7)
			_ = tx.Rollback(ctx)
			return sess, nil
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// Reauthenticate sets authenticated_at=now() for the session and records
// authn.session.step_up (payload {"action":action}) in ONE tx (033 D13).
// No live row ⇒ error (never a silent no-op on a vanished session).
func (s *Store) Reauthenticate(ctx context.Context, id, action string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var subject string
	err = tx.QueryRow(ctx, `
UPDATE authn.sessions SET authenticated_at=$1::timestamptz, version=version+1
WHERE tenant_id=$2 AND id=$3 AND active=true AND ended_at IS NULL RETURNING subject`,
		s.now(), t.ID, id).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("session: no live session to reauthenticate")
	}
	if err != nil {
		return err
	}
	entry, err := s.newEntry(ctx, t, subject, "authn.session.step_up", id)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"action": action})
	if err != nil {
		return err
	}
	entry.Payload = payload
	if err := s.audit.RecordAudit(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EndSession ends the session (reason) with its authn.session.ended audit in
// one tx — the flows-side twin of opstorage.endSessionTx (033 D19).
// Absent/already ended ⇒ nil (idempotent, via End's ErrNoRows rule).
func (s *Store) EndSession(ctx context.Context, id, reason string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.End(ctx, tx, id, reason); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Start mints a session for a flow that has no auth request to complete
// (032ea §8 Q6=A — registration's auto sign-in). It opens its own transaction,
// so the session row, its device row and the authn.session.created audit row
// commit together, mirroring EndSession's self-opening posture: the caller
// cannot join two data owners' writes in one tx (STRUCTURE rule 2).
func (s *Store) Start(ctx context.Context, in NewSession) (Session, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return Session{}, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	sess, err := s.Create(ctx, tx, in)
	if err != nil {
		return Session{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// Touch is one atomic UPDATE: last_active_at=now, idle_expires_at=now+idle_ttl
// (or expires_at when idle is disabled), version increments (§7.6). Called from
// the 023b rotation in the same tx as the successor insert.
func (s *Store) Touch(ctx context.Context, tx pgx.Tx, id string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	now := s.now()
	idle := s.idleTTL(ctx).Seconds()
	_, err := tx.Exec(ctx, `
UPDATE authn.sessions
SET last_active_at=$1::timestamptz,
    idle_expires_at=CASE WHEN $2::float8 > 0
                         THEN $1::timestamptz + make_interval(secs => $2::float8)
                         ELSE expires_at END,
    version=version+1
WHERE tenant_id=$3 AND id=$4`, now, idle, t.ID, id)
	return err
}

// End ends one session on the caller's tx, auditing only a real transition.
func (s *Store) End(ctx context.Context, tx pgx.Tx, id, reason string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	now := s.now()
	var subject string
	err := tx.QueryRow(ctx, `
UPDATE authn.sessions SET active=false, ended_at=$1, end_reason=$2
WHERE tenant_id=$3 AND id=$4 AND active=true RETURNING subject`, now, reason, t.ID, id).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	entry, err := s.newEntry(ctx, t, subject, "authn.session.ended", id)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{"reason": reason})
	if err != nil {
		return err
	}
	entry.Payload = payload
	if err := s.audit.RecordAudit(ctx, tx, entry); err != nil {
		return err
	}
	return s.appendEvent(ctx, tx, t, entry, outbox.SubjectSessionEnded)
}

// EndAllForSubject ends every active session for a subject and returns the ids.
func (s *Store) EndAllForSubject(ctx context.Context, tx pgx.Tx, subject, reason string) ([]string, error) {
	ids, err := s.endWhere(ctx, tx, reason, `subject=$4 AND active=true`, subject)
	if err != nil || len(ids) == 0 {
		return ids, err
	}
	if err := s.auditEnded(ctx, tx, subject, reason, ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// EndOtherSessions ends every active session for a subject except keepID.
func (s *Store) EndOtherSessions(ctx context.Context, tx pgx.Tx, subject, keepID, reason string) ([]string, error) {
	ids, err := s.endWhere(ctx, tx, reason, `subject=$4 AND id<>$5 AND active=true`, subject, keepID)
	if err != nil || len(ids) == 0 {
		return ids, err
	}
	if err := s.auditEnded(ctx, tx, subject, reason, ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// endWhere ends the sessions matching cond. cond's placeholders continue the
// fixed prefix ($1 ended_at, $2 end_reason, $3 tenant) — reusing $1/$2 would
// make Postgres infer one parameter type from two positions and fail the cast.
func (s *Store) endWhere(ctx context.Context, tx pgx.Tx, reason, cond string, args ...any) ([]string, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return nil, errors.New("session: tenant not in context")
	}
	now := s.now()
	full := `UPDATE authn.sessions SET active=false, ended_at=$1, end_reason=$2
WHERE tenant_id=$3 AND ` + cond + ` RETURNING id`
	rows, err := tx.Query(ctx, full, append([]any{now, reason, t.ID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// auditEnded records one authn.session.revoked fact for a bulk end, carrying
// how many sessions it affected and why (Q-A9a: count + reason, shared by the
// audit row and the revoked event).
func (s *Store) auditEnded(ctx context.Context, tx pgx.Tx, subject, reason string, ended []string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	entry, err := s.newEntry(ctx, t, subject, "authn.session.revoked", subject)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{"count": len(ended), "reason": reason})
	if err != nil {
		return err
	}
	entry.Payload = payload
	if err := s.audit.RecordAudit(ctx, tx, entry); err != nil {
		return err
	}
	return s.appendEvent(ctx, tx, t, entry, outbox.SubjectSessionRevoked)
}

// SweepExpired flips every active session past its absolute OR idle expiry to
// ended (§7.6 MJ-3). It runs tenant-scoped when the ctx carries a tenant, and
// cross-tenant on the store's pool (the system_batch instance job, §7.8)
// otherwise — an empty tenant id disables the filter, never the CHECK-validated
// real id.
func (s *Store) SweepExpired(ctx context.Context) (int64, error) {
	t, scoped := issuer.TenantFromContext(ctx)
	tenantArg := ""
	if scoped {
		tenantArg = t.ID
	}
	tx, err := s.beginAny(ctx, t, scoped)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now := s.now()
	tag, err := tx.Exec(ctx, `
UPDATE authn.sessions SET active=false, ended_at=$1, end_reason='expired'
WHERE ($2 = '' OR tenant_id = $2) AND active=true AND (expires_at <= $1 OR idle_expires_at <= $1)`,
		now, tenantArg)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// beginAny opens a tenant-scoped tx when scoped, else a plain pool tx (the
// system_batch instance job; BYPASSRLS, §7.8).
func (s *Store) beginAny(ctx context.Context, t tenancy.Tenant, scoped bool) (pgx.Tx, error) {
	if scoped {
		return tenancy.Begin(ctx, s.pool, t)
	}
	return s.pool.Begin(ctx)
}

// List returns the caller's sessions: active rows always, ended rows within the
// history window, with no expired/idle zombie shown as active (§7.6).
func (s *Store) List(ctx context.Context, subject string, includeEnded bool) ([]contract.SessionSummary, error) {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return nil, errors.New("session: tenant not in context")
	}
	tx, err := tenancy.Begin(ctx, s.pool, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	locEn := s.bool(ctx, keyLocationEn, true)
	hist := s.days(ctx, keyHistoryDays, defaultHistoryDays)
	now := s.now()

	const cols = `SELECT s.id, s.last_active_at, s.issued_at, s.aal, s.amr,
       d.ua_family, d.os_family, d.device_type, d.browser, d.is_mobile,
       d.location_country, d.location_city
FROM authn.sessions s
LEFT JOIN authn.session_devices d ON d.tenant_id=s.tenant_id AND d.session_id=s.id`

	var rows pgx.Rows
	if includeEnded {
		cut := now.Add(-time.Duration(hist) * 24 * time.Hour)
		rows, err = tx.Query(ctx, cols+`
WHERE s.tenant_id=$1 AND s.subject=$2
  AND ( (s.active AND s.expires_at > $3 AND s.idle_expires_at > $3)
     OR (NOT s.active AND s.ended_at >= $4) )
ORDER BY s.last_active_at DESC`, t.ID, subject, now, cut)
	} else {
		rows, err = tx.Query(ctx, cols+`
WHERE s.tenant_id=$1 AND s.subject=$2
  AND s.active AND s.expires_at > $3 AND s.idle_expires_at > $3
ORDER BY s.last_active_at DESC`, t.ID, subject, now)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	currentID := CurrentSessionID(ctx)
	var out []contract.SessionSummary
	for rows.Next() {
		var sum contract.SessionSummary
		var amr []string
		var country, city *string
		if err := rows.Scan(&sum.ID, &sum.LastActive, &sum.IssuedAt, &sum.AAL, &amr,
			&sum.Device.Family, &sum.Device.OS, &sum.Device.DeviceType, &sum.Device.Browser,
			&sum.Device.Mobile, &country, &city); err != nil {
			return nil, err
		}
		sum.AMR = amr
		sum.Current = sum.ID != "" && sum.ID == currentID
		if locEn && country != nil && *country != "" {
			sum.Location = &contract.Location{Country: *country, City: deref(city)}
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// newEntry mints a complete audit entry for one session fact: uuidv7 id,
// tenant/region, correlation ids, and a metadata-only payload (STRUCTURE rule 3).
func (s *Store) newEntry(ctx context.Context, t tenancy.Tenant, actor, action, entity string) (auditcontract.Entry, error) {
	id, err := ids.New()
	if err != nil {
		return auditcontract.Entry{}, err
	}
	return auditcontract.Entry{
		EventID:  id,
		TenantID: t.ID,
		Region:   t.Region,
		Actor:    actor,
		Action:   action,
		Entity:   entity,
		Source:   "authn.session",
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		Payload:  []byte("{}"),
	}, nil
}

// appendEvent writes the outbox fact row for an already-audited entry on the
// caller's tx, sharing entry.EventID (034 §3 SH-D2). A nil appender skips the
// event; the audit row still commits (034a §3.3 nil posture).
func (s *Store) appendEvent(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, entry auditcontract.Entry, subject string) error {
	if s.outbox == nil {
		return nil
	}
	return s.outbox.Append(ctx, tx, evbus.Event{
		ID:       entry.EventID,
		Type:     subject,
		Source:   outbox.Source,
		CorrID:   entry.CorrID,
		OpID:     entry.OpID,
		TenantID: t.ID,
		Region:   t.Region,
		Payload:  entry.Payload,
	})
}

// Purge is an idempotent maintenance pass (§7.6): redact device PII past the
// history window, delete rows past the retention bound, and prune the JWT
// denylist. Tenant-scoped when the ctx carries a tenant, else cross-tenant on
// the store's pool (the system_batch ticker, §7.8).
func (s *Store) Purge(ctx context.Context) (int64, error) {
	t, scoped := issuer.TenantFromContext(ctx)
	tenantArg := ""
	if scoped {
		tenantArg = t.ID
	}
	tx, err := s.beginAny(ctx, t, scoped)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	hist := s.days(ctx, keyHistoryDays, defaultHistoryDays)
	absTTL := s.ttl(ctx, keyAbsoluteTTL, defaultAbsoluteTTL)
	now := s.now()
	redactCut := now.Add(-time.Duration(hist) * 24 * time.Hour)
	delCut := now.Add(-absTTL - time.Duration(hist)*24*time.Hour)

	if _, err := tx.Exec(ctx, `
UPDATE authn.session_devices d
SET ip_address=NULL, location_country=NULL, location_city=NULL, raw_ua_hash=NULL, pii_purged_at=$1
FROM authn.sessions s
WHERE ($2 = '' OR d.tenant_id = $2) AND d.tenant_id=s.tenant_id AND d.session_id=s.id
  AND s.issued_at < $3`, now, tenantArg, redactCut); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
DELETE FROM authn.session_devices d USING authn.sessions s
WHERE ($1 = '' OR d.tenant_id = $1) AND d.tenant_id=s.tenant_id AND d.session_id=s.id
  AND s.issued_at < $2`, tenantArg, delCut); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM authn.sessions WHERE ($1 = '' OR tenant_id = $1) AND issued_at < $2`, tenantArg, delCut)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM authn.grants WHERE ($1 = '' OR tenant_id = $1) AND authorized_at < $2`, tenantArg, delCut); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM authn.jwt_denylist WHERE ($1 = '' OR tenant_id = $1) AND expires_at < now()`, tenantArg); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// UpsertClientMember records the (session, client) membership used for
// back-channel logout fan-out (§7.6, 023c).
func (s *Store) UpsertClientMember(ctx context.Context, tx pgx.Tx, sessionID, clientID string) error {
	t, ok := issuer.TenantFromContext(ctx)
	if !ok {
		return errors.New("session: tenant not in context")
	}
	_, err := tx.Exec(ctx, `
INSERT INTO authn.session_clients (tenant_id, region, session_id, client_id, granted_at, last_seen_at)
VALUES ($1,$2,$3,$4,now(),now())
ON CONFLICT (tenant_id, session_id, client_id) DO UPDATE SET last_seen_at=now()`,
		t.ID, t.Region, sessionID, clientID)
	return err
}

// ListSessions is the SessionReader adapter (§7.2). Active-only (032ed §15
// C16): contract.SessionSummary carries no ended marker, so history rows would
// render as live sessions with no way to say otherwise — B8's table and B1's
// "Active sessions" count are both about sessions that exist now.
func (s *Store) ListSessions(ctx context.Context, subject string) ([]contract.SessionSummary, error) {
	return s.List(ctx, subject, false)
}
