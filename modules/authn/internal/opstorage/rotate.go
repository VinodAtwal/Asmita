// Refresh rotation: lineage classification under a row lock, the bounded
// grace window, and the reuse eraser (D023b §7.4/§7.5). Every statement of a
// rotation runs on the caller's transaction, so containment is durable before
// any network I/O happens.
package opstorage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/token"
)

const (
	// rotateRetries bounds the retry on a Postgres serialization failure
	// (023b §7.4): 5/25/125 ms with jitter, then ErrServerError so the client
	// retries instead of seeing a false invalid_grant (§7.9).
	rotateRetries = 3

	// Grace window bounds (023 §5.3): 0 = strict single-use, 300 s ceiling.
	defaultGraceSeconds = 30
	maxGraceSeconds     = 300

	// defaultAbsoluteTTL is the fallback absolute refresh bound when no
	// Effective is resolved (023 §5.3: 2160 h, the session absolute window).
	defaultAbsoluteTTL = 2160 * time.Hour

	// Reuse-eraser scopes (023 §5.3).
	eraserAllUser     = "all_user"
	eraserFamilyGrant = "family_grant"
)

var (
	// errRefreshInvalid: the presented row is missing, expired, revoked, idle
	// expired or its session is dead. It is NOT a reuse signal — the eraser
	// must not run (023b §6 vector #3).
	errRefreshInvalid = errors.New("authn: refresh token not usable")
	// errRefreshReuse: a superseded row presented outside the grace window.
	errRefreshReuse = errors.New("authn: refresh token reuse detected")
)

// hashRefreshToken is the stored id of a refresh token: sha256(value) hex.
// The raw 32-byte value is returned to the client and never persisted
// (parent §5.4, user decision 2026-10-17 amending 016 §7.4).
func hashRefreshToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// presentedRefresh is the locked row a rotation classifies against.
type presentedRefresh struct {
	id          string
	clientID    string
	subject     string
	authTime    time.Time
	scopes      []string
	audience    []string
	amr         []string
	familyID    string
	generation  int
	sessionID   *string
	consumedAt  *time.Time
	firstUsedAt *time.Time
	usedTimes   int
	expiration  time.Time
	idleExpires *time.Time
}

func (r *presentedRefresh) load(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant) error {
	var familyID *string
	err := tx.QueryRow(ctx, `
		SELECT id, client_id, subject, auth_time, scopes, audience, amr,
		       family_id, generation, session_id, consumed_at, first_used_at,
		       used_times, expiration, idle_expiration
		FROM authn.refresh_tokens
		WHERE id = $1 AND tenant_id = $2
		FOR UPDATE`, r.id, tenant.ID).
		Scan(&r.id, &r.clientID, &r.subject, &r.authTime, &r.scopes, &r.audience, &r.amr,
			&familyID, &r.generation, &r.sessionID, &r.consumedAt, &r.firstUsedAt,
			&r.usedTimes, &r.expiration, &r.idleExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return errRefreshInvalid
	}
	if err != nil {
		return err
	}
	if familyID != nil {
		r.familyID = *familyID
	}
	return nil
}

// classifyRefresh locks the presented row and decides one of three outcomes:
// issue a successor (first use, or a retry inside the grace window), reject it
// as unusable (not a reuse signal), or report reuse for the eraser.
func (s *Storage) classifyRefresh(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, presented string) (presentedRefresh, error) {
	// The presented value is the raw client-side string; the row id is its hash.
	r := presentedRefresh{id: hashRefreshToken(presented)}
	if err := r.load(ctx, tx, tenant); err != nil {
		return r, err
	}
	now := s.now()
	// Expired / idle-expired / dead-session rows are invalid, never reuse
	// (023b §6 vector #3: a stale token cannot force a logout storm).
	if !r.expiration.After(now) {
		return r, errRefreshInvalid
	}
	if r.idleExpires != nil && !r.idleExpires.After(now) {
		return r, errRefreshInvalid
	}
	if err := sessionAlive(ctx, tx, tenant, r.sessionID, now); err != nil {
		return r, err
	}

	if r.consumedAt == nil {
		if r.familyID == "" {
			// A row minted before M2.2 carries no family: adopt one now so the
			// successor has intact lineage (023b §7.2).
			fid, err := ids.New()
			if err != nil {
				return r, err
			}
			r.familyID = fid
		}
		tag, err := tx.Exec(ctx, `
			UPDATE authn.refresh_tokens
			SET consumed_at = $2,
			    first_used_at = COALESCE(first_used_at, $2),
			    used_times = used_times + 1,
			    family_id = $3
			WHERE id = $1 AND tenant_id = $4 AND consumed_at IS NULL`,
			r.id, now, r.familyID, tenant.ID)
		if err != nil {
			return r, err
		}
		if tag.RowsAffected() == 1 {
			r.consumedAt, r.firstUsedAt, r.usedTimes = &now, &now, 1
			return r, nil
		}
		// Another writer consumed it under us: classify against committed state.
		if err := r.load(ctx, tx, tenant); err != nil {
			return r, err
		}
	}

	// Presented a superseded token: tolerate it only inside the grace window,
	// measured from first_used_at, which is stamped once and never slides.
	if r.firstUsedAt == nil {
		return r, errRefreshReuse
	}
	if s.now().After(r.firstUsedAt.Add(s.graceSeconds(ctx))) {
		return r, errRefreshReuse
	}
	// Tolerated retry: count it for observability, never re-stamp the window.
	if _, err := tx.Exec(ctx, `
		UPDATE authn.refresh_tokens SET used_times = used_times + 1
		WHERE id = $1 AND tenant_id = $2`, r.id, tenant.ID); err != nil {
		return r, err
	}
	r.usedTimes++
	return r, nil
}

// sessionAlive enforces the session binding of refresh validity (023b §7.3):
// a dead, expired or idle-expired session invalidates refresh even inside the
// absolute window. A NULL session id (pre-M2.2 / non-interactive grant) is
// exempt, preserving 016 behaviour.
func sessionAlive(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, sid *string, now time.Time) error {
	if sid == nil {
		return nil
	}
	var active bool
	var expiresAt, idleExpires time.Time
	err := tx.QueryRow(ctx, `
		SELECT active, expires_at, idle_expires_at FROM authn.sessions
		WHERE tenant_id = $1 AND id = $2`, tenant.ID, *sid).
		Scan(&active, &expiresAt, &idleExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return errRefreshInvalid
	}
	if err != nil {
		return err
	}
	if !active || !expiresAt.After(now) || !idleExpires.After(now) {
		return errRefreshInvalid
	}
	return nil
}

// absoluteRefreshDeadline caps the successor row's absolute expiration
// (023b §7.3): never past the session's absolute expiry, and on a rotation
// never past the presented row's own deadline — rotation extends the idle
// window only, never the absolute one (§4).
func (s *Storage) absoluteRefreshDeadline(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, sessionID *string, presented *time.Time) time.Time {
	deadline := s.now().Add(s.ttl(ctx, token.KeyAbsoluteTTL, defaultAbsoluteTTL))
	if sessionID != nil {
		var sessionExpires time.Time
		if err := tx.QueryRow(ctx, `
			SELECT expires_at FROM authn.sessions
			WHERE tenant_id = $1 AND id = $2`, tenant.ID, *sessionID).Scan(&sessionExpires); err == nil &&
			sessionExpires.Before(deadline) {
			deadline = sessionExpires
		}
	}
	if presented != nil && presented.Before(deadline) {
		deadline = *presented
	}
	return deadline
}

// eraseReuse contains a detected reuse inside the caller's transaction: audit,
// denylist the live JWT access tokens, revoke the token family (or every token
// of the subject) and end the affected sessions. It is idempotent — every
// statement is guarded by `NOT revoked` / `ON CONFLICT DO NOTHING`.
// It returns the sessions it ended so the caller can fan out after COMMIT.
func (s *Storage) eraseReuse(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, r presentedRefresh) ([]string, error) {
	if s.deps.Sessions == nil {
		return nil, errors.New("authn: session store not wired")
	}
	scope := s.reuseScope(ctx)
	ageSeconds := float64(0)
	if r.consumedAt != nil {
		ageSeconds = s.now().Sub(*r.consumedAt).Seconds()
	}
	// Never the token value (023b §6 vector #7).
	payload, err := json.Marshal(map[string]any{
		"family_id":                     r.familyID,
		"presented_generation":          r.generation,
		"presented_generation_age_secs": ageSeconds,
		"client_id":                     r.clientID,
		"subject":                       r.subject,
		"scope":                         scope,
	})
	if err != nil {
		return nil, err
	}
	// The entity is the family id, not the presented row id: the token hash is
	// at-rest material and has no business leaving the authn schema.
	if err := s.recordMutation(ctx, tx, tenant, "authn.token.reuse_detected", r.clientID, r.familyID,
		outbox.SubjectTokenReuse, payload); err != nil {
		return nil, err
	}

	// Denylist FIRST: it must observe the JWT access tokens before they are
	// marked revoked, or the `AND NOT revoked` predicate below matches nothing
	// and they would survive until exp (critic BL-2). Opaque tokens are revoked
	// by the UPDATE instead — their ids are not JWT jtis (critic M3).
	denyClient := ""
	if scope == eraserFamilyGrant {
		denyClient = r.clientID
	}
	if err := s.denylistSessionTokens(ctx, tx, tenant.ID, "reuse_detected",
		"subject = $3 AND ($4 = '' OR client_id = $4)", r.subject, denyClient); err != nil {
		return nil, err
	}

	if scope == eraserFamilyGrant {
		return s.eraseFamily(ctx, tx, tenant, r)
	}
	return s.eraseAllUser(ctx, tx, tenant, r)
}

// eraseFamily revokes the presented token's family plus the subject's grant on
// that client, and ends only the sessions that family touched (critic MJ-6).
func (s *Storage) eraseFamily(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, r presentedRefresh) ([]string, error) {
	var familySessions []string
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT session_id FROM authn.refresh_tokens
		WHERE tenant_id = $1 AND family_id = $2 AND session_id IS NOT NULL`,
		tenant.ID, r.familyID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			rows.Close()
			return nil, err
		}
		familySessions = append(familySessions, sid)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	if _, err := tx.Exec(ctx, `
		UPDATE authn.refresh_tokens SET revoked = true
		WHERE tenant_id = $1 AND NOT revoked
		  AND (family_id = $2 OR (subject = $3 AND client_id = $4))`,
		tenant.ID, r.familyID, r.subject, r.clientID); err != nil {
		return nil, err
	}
	if err := s.revokeAccessTokens(ctx, tx, tenant.ID,
		"subject = $2 AND client_id = $3", r.subject, r.clientID); err != nil {
		return nil, err
	}
	var ended []string
	for _, sid := range familySessions {
		if err := s.deps.Sessions.End(ctx, tx, sid, "reuse_detected"); err != nil {
			return nil, err
		}
		ended = append(ended, sid)
	}
	return ended, nil
}

// eraseAllUser is the default, stricter scope (023 §8.1 Q6): every session and
// every token of the subject goes.
func (s *Storage) eraseAllUser(ctx context.Context, tx pgx.Tx, tenant tenancy.Tenant, r presentedRefresh) ([]string, error) {
	ended, err := s.deps.Sessions.EndAllForSubject(ctx, tx, r.subject, "reuse_detected")
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE authn.refresh_tokens SET revoked = true
		WHERE tenant_id = $1 AND subject = $2 AND NOT revoked`,
		tenant.ID, r.subject); err != nil {
		return nil, err
	}
	if err := s.revokeAccessTokens(ctx, tx, tenant.ID, "subject = $2", r.subject); err != nil {
		return nil, err
	}
	return ended, nil
}

// graceSeconds resolves the configured rotation grace window, clamped to
// 0..300 s and failing closed to the 30 s default (023 §5.3).
func (s *Storage) graceSeconds(ctx context.Context) time.Duration {
	if eff, ok := tenantconfig.EffectiveFromContext(ctx); ok {
		if v, ok := eff.Policy(token.KeyGraceSeconds); ok {
			if n, ok := v.(int); ok && n >= 0 {
				if n > maxGraceSeconds {
					n = maxGraceSeconds
				}
				return time.Duration(n) * time.Second
			}
		}
	}
	return defaultGraceSeconds * time.Second
}

// reuseScope resolves the eraser scope, failing closed to `all_user`
// (the stricter of the two) on anything unexpected (023 §5.3).
func (s *Storage) reuseScope(ctx context.Context) string {
	if eff, ok := tenantconfig.EffectiveFromContext(ctx); ok {
		if v, ok := eff.Policy(token.KeyReuseEraser); ok {
			if scope, ok := v.(string); ok && (scope == eraserFamilyGrant || scope == eraserAllUser) {
				return scope
			}
		}
	}
	return eraserAllUser
}

// isRetryableTx reports the Postgres serialization/deadlock failures the
// rotation loop retries on (023b §7.4). Anything else is surfaced unchanged.
func isRetryableTx(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

// rotateRetryDelay is 5/25/125 ms with up to 25% jitter (023b §7.4).
func rotateRetryDelay(attempt int) time.Duration {
	bases := [rotateRetries]time.Duration{
		5 * time.Millisecond,
		25 * time.Millisecond,
		125 * time.Millisecond,
	}
	base := bases[attempt%rotateRetries]
	var b [1]byte
	if _, err := rand.Read(b[:]); err != nil {
		return base
	}
	return base + time.Duration(int(b[0])%int(base/4+1))
}

// createTokens runs one rotation attempt: classify the presented token, mint
// the successor pair, link the grant and audit — all on one transaction, so
// either everything lands or nothing does (023b §7.4).
func (s *Storage) createTokens(ctx context.Context, request op.TokenRequest, current *string) (string, string, time.Time, error) {
	tx, tenant, err := s.begin(ctx)
	if err != nil {
		return "", "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	m, err := metaOf(request)
	if err != nil {
		return "", "", time.Time{}, err
	}

	grant := "authorization_code"
	var (
		familyID   string
		generation int
		parentID   *string
		presented  *presentedRefresh
	)

	if current == nil {
		// Authorization-code grant: a fresh family starts at generation 0
		// (023b §7.2).
		if familyID, err = ids.New(); err != nil {
			return "", "", time.Time{}, err
		}
	} else {
		grant = "refresh_token"
		r, cerr := s.classifyRefresh(ctx, tx, tenant, *current)
		if cerr != nil {
			switch {
			case errors.Is(cerr, errRefreshInvalid):
				return "", "", time.Time{}, op.ErrInvalidRefreshToken
			case !errors.Is(cerr, errRefreshReuse):
				return "", "", time.Time{}, cerr
			}
			ended, eerr := s.eraseReuse(ctx, tx, tenant, r)
			if eerr != nil {
				return "", "", time.Time{}, eerr
			}
			// In-tx, before containment commits (034a §3.6).
			if err := s.appendLogoutDeliveries(ctx, tx, tenant, ended, r.subject); err != nil {
				return "", "", time.Time{}, err
			}
			if cerr = tx.Commit(ctx); cerr != nil {
				return "", "", time.Time{}, cerr
			}
			return "", "", time.Time{}, oidc.ErrInvalidGrant()
		}
		familyID, generation, parentID = r.familyID, r.generation+1, &r.id
		presented = &r
	}

	var sessionID *string
	if presented == nil {
		if sessionID, err = s.sessionIDFor(ctx, tx, request); err != nil {
			return "", "", time.Time{}, err
		}
	} else {
		sessionID = presented.sessionID
	}

	refreshValue, err := newRefreshToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	refreshID := hashRefreshToken(refreshValue)
	idleExpires := s.now().Add(s.ttl(ctx, token.KeyRefreshTTL, s.cfg.RefreshTokenTTL))
	var presentedDeadline *time.Time
	if presented != nil {
		presentedDeadline = &presented.expiration
	}
	deadline := s.absoluteRefreshDeadline(ctx, tx, tenant, sessionID, presentedDeadline)

	if _, err := tx.Exec(ctx, `
		INSERT INTO authn.refresh_tokens
			(tenant_id, region, id, client_id, subject, auth_time, scopes, audience, amr,
			 expiration, idle_expiration, parent_id, session_id, family_id, generation)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		tenant.ID, tenant.Region, refreshID, m.GetClientID(), request.GetSubject(),
		m.GetAuthTime(), request.GetScopes(), request.GetAudience(), m.GetAMR(),
		deadline, idleExpires, parentID, sessionID, familyID, generation); err != nil {
		return "", "", time.Time{}, err
	}

	accessID, expiration, err := s.insertAccessToken(ctx, tx, tenant, m, request, grant, sessionID)
	if err != nil {
		return "", "", time.Time{}, err
	}
	if err := s.linkGrant(ctx, tenant, tx, request, m.GetClientID(), sessionID, presented != nil); err != nil {
		return "", "", time.Time{}, err
	}

	if presented != nil {
		// MJ-2: rotation resets the session's idle window in the same tx.
		if sessionID != nil {
			if err := s.deps.Sessions.Touch(ctx, tx, *sessionID); err != nil {
				return "", "", time.Time{}, err
			}
		}
		payload, err := json.Marshal(map[string]any{
			"family_id":  familyID,
			"generation": generation,
			"client_id":  m.GetClientID(),
			"subject":    request.GetSubject(),
		})
		if err != nil {
			return "", "", time.Time{}, err
		}
		if err := s.recordMutation(ctx, tx, tenant, "authn.token.refresh_rotated",
			m.GetClientID(), familyID, outbox.SubjectTokenRefreshed, payload); err != nil {
			return "", "", time.Time{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", time.Time{}, err
	}
	// The client is handed the raw value; only its sha256 id was persisted.
	return accessID, refreshValue, expiration, nil
}
