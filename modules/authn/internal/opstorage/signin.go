package opstorage

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/outbox"
)

// ErrAuthRequestNotFound is returned by every sign-in reader/writer when no
// pending request matches (id, tenant, expiry or already-done). The flows
// surface renders one generic message for it so it cannot be used as an
// existence oracle (032c D29).
var ErrAuthRequestNotFound = errors.New("authn: auth request not found")

// SignInState is the read model the login/consent handlers render from. One
// SELECT, tenant-scoped, never returned to a client as-is (the identifier is
// display data only — 032c D7). It deliberately carries no ACR: the ACR the
// request *asked* for must never be echoed back as the ACR *achieved* — 032d
// adds it when acr_values enforcement lands (032c §9 F9).
type SignInState struct {
	Tenant      tenancy.Tenant
	ID          string
	ClientID    string
	ClientName  string // authn.clients.display_name; "" ⇒ generic consent copy (D12)
	RedirectURI string
	State       string
	Scopes      []string
	Prompt      []string // space-split from the stored text column
	Subject     string
	Identifier  string
	Method      string
	Step        string
	Attempts    int
	LastError   string
	AMR         []string
	AAL         int
	AuthTime    *time.Time
	Done        bool
	Expired     bool // expires_at <= now()
	// RememberSession is the A2 "Stay signed in" opt-in persisted on the row
	// (033 D9/D-S3) — read back by finalize for the cookie's Max-Age.
	RememberSession bool
}

// SignInStep is a partial patch: nil fields are left untouched, so callers can
// bump `attempts` without restating the step. "" in Identifier/Method/LastError
// is stored as NULL.
type SignInStep struct {
	Step       *string
	Identifier *string
	Method     *string
	Attempts   *int
	LastError  *string
	// RememberSession patches the A2 persistence flag (033 D9); nil ⇒ untouched.
	RememberSession *bool
}

// SignInProof records that a factor was proven WITHOUT completing the request:
// subject/amr/aal/auth_time land on the row and `done` stays false so consent
// (or MFA in 032d) can still refuse. NextStep is the step to enter.
type SignInProof struct {
	Subject  string
	AMR      []string
	AAL      int
	AuthTime time.Time
	NextStep string
	// Identifier renames the row's display identifier when a registration
	// hands off to consent (032ea §8 Q13 = A), so A5's "Signed in as …" names
	// the account's own email instead of whatever A1 was typed with. nil or ""
	// ⇒ untouched, mirroring SignInStep.Identifier.
	Identifier *string
}

// SignInState reads the pending request the login/consent page renders from.
func (s *Storage) SignInState(ctx context.Context, t tenancy.Tenant, id string) (SignInState, error) {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return SignInState{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var st SignInState
	var promptText string
	err = tx.QueryRow(ctx, `
		SELECT a.id, a.client_id, COALESCE(c.display_name, ''), a.redirect_uri, COALESCE(a.state, ''),
		       COALESCE(a.scopes, '{}'), COALESCE(a.prompt, ''),
		       COALESCE(a.subject, ''), COALESCE(a.identifier, ''), COALESCE(a.method, ''),
		       a.step, a.attempts, COALESCE(a.last_error_code, ''),
		       COALESCE(a.amr, '{}'), a.aal, a.auth_time,
		       a.done, (a.expires_at <= now()) AS expired, a.remember_session
		  FROM authn.auth_requests AS a
		  LEFT JOIN authn.clients   AS c ON c.tenant_id = a.tenant_id AND c.client_id = a.client_id
		 WHERE a.id = $1 AND a.tenant_id = $2`,
		id, t.ID).Scan(
		&st.ID, &st.ClientID, &st.ClientName, &st.RedirectURI, &st.State,
		&st.Scopes, &promptText,
		&st.Subject, &st.Identifier, &st.Method,
		&st.Step, &st.Attempts, &st.LastError,
		&st.AMR, &st.AAL, &st.AuthTime,
		&st.Done, &st.Expired, &st.RememberSession)
	if errors.Is(err, pgx.ErrNoRows) {
		return SignInState{}, ErrAuthRequestNotFound
	}
	if err != nil {
		return SignInState{}, err
	}
	st.Tenant = t
	if promptText != "" {
		st.Prompt = strings.Fields(promptText)
	}
	if st.Scopes == nil {
		st.Scopes = []string{}
	}
	if st.AMR == nil {
		st.AMR = []string{}
	}
	if err := tx.Commit(ctx); err != nil {
		return SignInState{}, err
	}
	return st, nil
}

// UpdateSignIn applies a partial patch to the pending request. A request that
// is done, expired or absent yields ErrAuthRequestNotFound (the deny-closed
// guard that stops a stale tab from advancing it — 032c C4).
func (s *Storage) UpdateSignIn(ctx context.Context, t tenancy.Tenant, id string, p SignInStep) error {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := updateSignInTx(ctx, tx, t, id, p); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// updateSignInTx runs UpdateSignIn's partial-patch UPDATE on the caller's
// transaction and returns the row's subject. The actor for the 034b failure
// rows is resolved IN-TX from the statement the failure path already touches
// — never a caller-supplied or best-effort value (034b §3.1, GRILL #5 R5-9).
// A zero-column patch returns ("", nil) without touching the row (unchanged
// UpdateSignIn behaviour).
func updateSignInTx(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, id string, p SignInStep) (string, error) {
	cols := []string{}
	args := []any{t.ID, id}
	place := func(col string, v any, nullify bool) {
		args = append(args, v)
		ph := "$" + strconv.Itoa(len(args))
		if nullify {
			ph = "NULLIF(" + ph + ", '')"
		}
		cols = append(cols, col+" = "+ph)
	}
	if p.Step != nil {
		place("step", *p.Step, false)
	}
	if p.Identifier != nil {
		place("identifier", *p.Identifier, true)
	}
	if p.Method != nil {
		place("method", *p.Method, true)
	}
	if p.Attempts != nil {
		place("attempts", *p.Attempts, false)
	}
	if p.LastError != nil {
		place("last_error_code", *p.LastError, true)
	}
	if p.RememberSession != nil {
		place("remember_session", *p.RememberSession, false)
	}
	if len(cols) == 0 {
		return "", nil
	}
	var subject string
	err := tx.QueryRow(ctx, `
		UPDATE authn.auth_requests
		   SET `+strings.Join(cols, ", ")+`
		 WHERE tenant_id = $1 AND id = $2 AND NOT done AND expires_at > now()
		RETURNING COALESCE(subject, '')`,
		args...).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAuthRequestNotFound
	}
	if err != nil {
		return "", err
	}
	return subject, nil
}

// FailSignInAttempt (034b §3.1 F1/F2) records a rejected factor in ONE
// transaction: the attempt patch (attempts + last_error_code) + the
// authn.login.failed audit row + its paired authn.v1.login.failed fact — one
// shared event_id (rule 3, Q-A6=B). identifierFP is the caller's
// notify.Fingerprint of the submitted identifier; "" omits the key.
func (s *Storage) FailSignInAttempt(ctx context.Context, t tenancy.Tenant, id, reason string, attempts int, identifierFP string) error {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	subject, err := updateSignInTx(ctx, tx, t, id, SignInStep{Attempts: &attempts, LastError: &reason})
	if err != nil {
		return err
	}
	if err := s.recordLoginFailure(ctx, tx, t, id, subject, reason, &attempts, identifierFP); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecordLoginFailure (034b §3.1 F3/F4) writes the audit + paired fact for a
// throttled login WITHOUT touching the attempt columns (a 429 writes nothing
// to the row — 032c D9) — its own transaction (rule 3).
func (s *Storage) RecordLoginFailure(ctx context.Context, t tenancy.Tenant, id, reason string, identifierFP string) error {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var subject string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(subject, '')
		  FROM authn.auth_requests
		 WHERE tenant_id = $1 AND id = $2`,
		t.ID, id).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAuthRequestNotFound
	}
	if err != nil {
		return err
	}
	if err := s.recordLoginFailure(ctx, tx, t, id, subject, reason, nil, identifierFP); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// recordLoginFailure is the shared audit+fact tail: one event_id for the
// authn.login.failed row and the paired authn.v1.login.failed outbox row
// (034 §3 SH-D2). Actor resolves from the in-tx subject — empty ⇒ "system".
// attempts is nil on the throttle path (no attempt column was touched).
func (s *Storage) recordLoginFailure(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, id, subject, reason string, attempts *int, identifierFP string) error {
	payload := map[string]any{"reason": reason}
	if attempts != nil {
		payload["attempts"] = *attempts
	}
	if identifierFP != "" {
		payload["identifier_fp"] = identifierFP
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	actor := subject
	if actor == "" {
		actor = "system"
	}
	return s.recordMutation(ctx, tx, t, "authn.login.failed", actor, id, outbox.SubjectLoginFailed, raw)
}

// SetSignInProof records a proven factor without completing the request.
func (s *Storage) SetSignInProof(ctx context.Context, t tenancy.Tenant, id string, p SignInProof) error {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if p.AMR == nil {
		p.AMR = []string{}
	}
	ident := ""
	if p.Identifier != nil {
		ident = *p.Identifier
	}
	tag, err := tx.Exec(ctx, `
		UPDATE authn.auth_requests
		   SET subject = $3, amr = $4, aal = $5, auth_time = $6,
		       step = $7, identifier = COALESCE(NULLIF($8, ''), identifier),
		       last_error_code = NULL, attempts = 0
		 WHERE tenant_id = $1 AND id = $2 AND NOT done AND expires_at > now()`,
		t.ID, id, p.Subject, p.AMR, p.AAL, p.AuthTime, p.NextStep, ident)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrAuthRequestNotFound
	}
	return tx.Commit(ctx)
}

// DenyAuthRequest refuses the authorization: it builds the OAuth error
// redirect from the row's own redirect_uri/state, deletes the row and writes
// the audit row — ONE transaction — and returns the location.
func (s *Storage) DenyAuthRequest(ctx context.Context, t tenancy.Tenant, id, reason string) (string, error) {
	tx, err := tenancy.Begin(ctx, s.deps.Pool, t)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var redirectURI, state, clientID, subject string
	err = tx.QueryRow(ctx, `
		SELECT redirect_uri, COALESCE(state, ''), client_id, COALESCE(subject, '')
		  FROM authn.auth_requests
		 WHERE tenant_id = $1 AND id = $2 AND NOT done`,
		t.ID, id).Scan(&redirectURI, &state, &clientID, &subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAuthRequestNotFound
	}
	if err != nil {
		return "", err
	}

	sep := "?"
	if strings.Contains(redirectURI, "?") {
		sep = "&"
	}
	location := redirectURI + sep + url.Values{"error": {"access_denied"}, "state": {state}}.Encode()

	if _, err := tx.Exec(ctx, `
		DELETE FROM authn.auth_requests WHERE tenant_id = $1 AND id = $2`,
		t.ID, id); err != nil {
		return "", err
	}
	payload, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return "", err
	}
	if err := s.recordAudit(ctx, tx, t, "authn.consent.denied", subject, clientID, payload); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return location, nil
}
