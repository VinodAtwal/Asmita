//go:build integration

package main

// 032ec §12 integration proofs for the account centre (B1–B5). Everything runs
// the REAL composition — gateway router → mount → Flows → directory
// UserWriter/Reader + IdentifierCodes → Postgres — so the transaction shape,
// the RLS posture and the audit/outbox pair are the production ones, not a
// double. The Mailpit round-trips (I5/I6/I7) skip when the catcher is down,
// exactly like the DB proofs skip without DATABASE_URL.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// centreEnv is the production-posture env with the admin API (schema publish +
// fixture users) and the SMTP notifier (B4's codes are mailed, never rendered).
func centreEnv(t *testing.T) *oidcEnv {
	t.Helper()
	return newOIDCEnvOpts(t, oidcEnvOpts{
		wireConfig: true, loginStub: false, admin: true,
		notifier: "smtp", smtpAddr: smtpAddr(),
	})
}

// enableIdentifierTypes writes the directory's login policy column — the
// authority identifiers.EnabledTypesTx reads (032ec §14 C-item: no admin
// surface writes directory.tenants.login_policy yet; M5.1 tenant settings owns
// it, so the fixture writes the column the product actually reads).
func (e *oidcEnv) enableIdentifierTypes(t *testing.T, types ...string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"enabled_identifier_types": types})
	require.NoError(t, err)
	_, err = e.sys.Exec(context.Background(),
		`UPDATE directory.tenants SET login_policy = $2::jsonb WHERE id = $1`,
		e.tenantID, string(body))
	require.NoError(t, err, "seed login policy")
}

// identifierRows counts the subject's rows of one type, split by verification.
func (e *oidcEnv) identifierRows(t *testing.T, subject, typ string, verified bool) int {
	t.Helper()
	return e.countAuthn(t, `SELECT count(*) FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2::uuid AND type = $3 AND verified = $4`,
		e.tenantID, subject, typ, verified)
}

// allIdentifierRows counts every identifier row the subject holds.
func (e *oidcEnv) allIdentifierRows(t *testing.T, subject string) int {
	t.Helper()
	return e.countAuthn(t, `SELECT count(*) FROM directory.identifiers
		WHERE tenant_id = $1 AND user_id = $2::uuid`, e.tenantID, subject)
}

// credentialHash reads the stored PHC hash (never the plaintext).
func (e *oidcEnv) credentialHash(t *testing.T, subject string) string {
	t.Helper()
	var phc string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT phc_hash FROM directory.credentials
		  WHERE tenant_id = $1 AND user_id = $2::uuid AND kind = 'password'`,
		e.tenantID, subject).Scan(&phc))
	return phc
}

// activeSessions counts the subject's live sessions.
func (e *oidcEnv) activeSessions(t *testing.T, subject string) int {
	t.Helper()
	return e.countAuthn(t, `SELECT count(*) FROM authn.sessions
		WHERE tenant_id = $1 AND subject = $2 AND ended_at IS NULL`, e.tenantID, subject)
}

// identifierCodeRE matches B4's mailed confirmation code (never a link: the
// recovery code rides a URL, this one is typed into the confirm form).
var identifierCodeRE = regexp.MustCompile(`confirmation code: ([A-Z0-9]{4}-[A-Z0-9]{4})`)

// identifierMailCode reads the newest message to addr and extracts B4's code.
func identifierMailCode(t *testing.T, addr string) string {
	t.Helper()
	text := mailpitText(t, addr)
	m := identifierCodeRE.FindStringSubmatch(text)
	require.Len(t, m, 2, "the mail body carries no identifier code:\n%s", text)
	return m[1]
}

// --- I1 ---------------------------------------------------------------------

// I1 — the B2 round-trip: a schema-valid value is merged into user_metadata; a
// value the ACTIVE schema rejects answers 422 and leaves the bag byte-identical
// (server-side validation is the only authority).
func TestAccountProfileRoundTrip(t *testing.T) {
	e := centreEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"department","bag":"user_metadata","kind":"string","writable_by":"self",
		 "rules":{"max_length":12}}]}`)
	cookie := accountSession(t, e)
	subject := authn.SeedSubject

	rec := e.do(http.MethodPost, accountURL(e, "/account/profile"), withOrigin(cookie),
		url.Values{"group": {"additional"}, "department": {"Platform"}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B2 save: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "saved=additional")
	require.JSONEq(t, `{"department":"Platform"}`, e.metadataOf(t, subject))

	before := e.metadataOf(t, subject)
	rec = e.do(http.MethodPost, accountURL(e, "/account/profile"), withOrigin(cookie),
		url.Values{"group": {"additional"}, "department": {strings.Repeat("x", 20)}})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "B2 reject: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "value exceeds the declared maximum length")
	require.Equal(t, before, e.metadataOf(t, subject), "a rejected write must not touch the bag")

	// The GET after the save carries the stored value, not a stale one.
	rec = e.do(http.MethodGet, accountURL(e, "/account/profile")+"?saved=additional", cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `value="Platform"`)
	require.Contains(t, rec.Body.String(), "Your changes were saved.")
}

// --- I2 ---------------------------------------------------------------------

// I2 — B1's posture reads the real account: a passkey-only registration has no
// password ("not set"), and B3 flips it to "set" for the same subject.
func TestAccountPasswordSetFlipsPosture(t *testing.T) {
	e := centreEnv(t)
	email := "i2-" + uuid.NewString()[:8] + "@example.com"
	cookie, subject := e.registerAccount(t, email, "I Two", "passkey", "")

	reader := directory.NewUserReader(e.userDeps())
	acct, err := reader.Account(context.Background(), e.tenantID, subject)
	require.NoError(t, err)
	require.False(t, acct.PasswordSet, "a passkey registration records no password")
	require.Equal(t, "I Two", acct.Name, "the identity line is the real directory row")

	rec := e.do(http.MethodGet, accountURL(e, "/account"), withSession(cookie), nil)
	require.Equal(t, http.StatusOK, rec.Code, "B1: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "not set")
	require.Contains(t, rec.Body.String(), "I Two")

	rec = e.do(http.MethodPost, accountURL(e, "/account/password"), withOrigin(withSession(cookie)),
		url.Values{"new_password": {itStrongPassword}, "password_confirm": {itStrongPassword}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B3: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "changed=1")

	acct, err = reader.Account(context.Background(), e.tenantID, subject)
	require.NoError(t, err)
	require.True(t, acct.PasswordSet, "B3 must create the credential row")

	rec = e.do(http.MethodGet, accountURL(e, "/account"), withSession(cookie), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), "not set", "the posture must follow the write")
}

// --- I3 ---------------------------------------------------------------------

// I3 — B3 rotates the credential AND contains the subject's other sessions: the
// old password stops verifying, the new one verifies, and exactly the session
// that made the change survives.
func TestPasswordChangeRotatesCredentialAndSessions(t *testing.T) {
	e := centreEnv(t)
	subject := authn.SeedSubject
	require.True(t, e.verifies(t, itLoginIdentifier, itLoginPassword), "fixture password must verify")

	first := accountSession(t, e)
	second := accountSession(t, e)
	require.Equal(t, 2, e.activeSessions(t, subject), "two sign-ins must leave two live sessions")

	rec := e.do(http.MethodPost, accountURL(e, "/account/password"), withOrigin(first),
		url.Values{"new_password": {itNewPassword}, "password_confirm": {itNewPassword}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B3: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "changed=1")
	require.NotContains(t, rec.Header().Get("Location"), "others=0")

	require.False(t, e.verifies(t, itLoginIdentifier, itLoginPassword), "the old password must stop verifying")
	require.True(t, e.verifies(t, itLoginIdentifier, itNewPassword), "the new password must verify")

	require.Equal(t, 1, e.activeSessions(t, subject), "RevokeAllOthers leaves exactly the current session")

	rec = e.do(http.MethodGet, accountURL(e, "/account"), first, nil)
	require.Equal(t, http.StatusOK, rec.Code, "the changing session survives: %s", rec.Body.String())
	rec = e.do(http.MethodGet, accountURL(e, "/account"), second, nil)
	require.Equal(t, http.StatusFound, rec.Code, "the other session is signed out")
	require.Contains(t, rec.Header().Get("Location"), "/error?error=login_required")
}

// --- I4 ---------------------------------------------------------------------

// I4 — a password the DIRECTORY rejects changes nothing: no credential row is
// written and no session is revoked (the directory is the authority, and the
// containment runs only after the write commits).
func TestPasswordChangePolicyRejectionLeavesStateUntouched(t *testing.T) {
	e := centreEnv(t)
	subject := authn.SeedSubject
	first := accountSession(t, e)
	second := accountSession(t, e)
	require.Equal(t, 2, e.activeSessions(t, subject))
	before := e.credentialHash(t, subject)

	// 65 characters: past the default max_length 64, so B3's own floor passes
	// and the tenant password policy is what rejects it.
	tooLong := strings.Repeat("a", 65)
	rec := e.do(http.MethodPost, accountURL(e, "/account/password"), withOrigin(first),
		url.Values{"new_password": {tooLong}, "password_confirm": {tooLong}})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "policy rejection: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "password is too long")
	require.Contains(t, rec.Body.String(), `id="new_password"`, "the error is anchored on the control")

	require.Equal(t, before, e.credentialHash(t, subject), "no credential row may change")
	require.Equal(t, 2, e.activeSessions(t, subject), "a rejected change must not revoke sessions")
	require.True(t, e.verifies(t, itLoginIdentifier, itLoginPassword), "the old password still works")

	rec = e.do(http.MethodGet, accountURL(e, "/account"), second, nil)
	require.Equal(t, http.StatusOK, rec.Code, "the other session is still signed in: %s", rec.Body.String())
}

// --- I5/I6 ------------------------------------------------------------------

// I5/I6 — B4's two-row pending change and its confirmation: the new value lands
// unverified next to the verified current one (which keeps resolving), and the
// mailed code promotes it — old row gone, canonical column moved, one audit row.
func TestIdentifierChangeTwoRowAndConfirm(t *testing.T) {
	requireMailpit(t)
	e := centreEnv(t)
	e.enableIdentifierTypes(t, "username", "email")
	cookie := accountSession(t, e)
	subject := authn.SeedSubject
	require.Equal(t, 1, e.identifierRows(t, subject, "email", true), "fixture starts with one verified email")

	newEmail := "i5-" + uuid.NewString()[:8] + "@example.com"
	rec := e.do(http.MethodPost, accountURL(e, "/account/identifiers"), withOrigin(cookie),
		url.Values{"type": {"email"}, "value": {newEmail}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B4 change: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "pending=email")

	require.Equal(t, 1, e.identifierRows(t, subject, "email", true), "the verified row stays")
	require.Equal(t, 1, e.identifierRows(t, subject, "email", false), "the pending row is added")
	require.Equal(t, 2, e.allIdentifierRows(t, subject))

	resolver := directory.NewIdentifierResolver(e.tenantPool)
	got, err := resolver.ResolveSubject(context.Background(), e.tenantID, itLoginIdentifier)
	require.NoError(t, err, "the current identifier keeps working until the change is confirmed")
	require.Equal(t, subject, got)

	rec = e.do(http.MethodPost, accountURL(e, "/account/identifiers/confirm"), withOrigin(cookie),
		url.Values{"type": {"email"}, "code": {identifierMailCode(t, newEmail)}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B4 confirm: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "changed=email")

	require.Equal(t, 1, e.identifierRows(t, subject, "email", true), "the promoted row is verified")
	require.Equal(t, 0, e.identifierRows(t, subject, "email", false), "the pending row is gone")
	require.Equal(t, 1, e.allIdentifierRows(t, subject), "the old row is removed")

	var canonical string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT email FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
		e.tenantID, subject).Scan(&canonical))
	require.Equal(t, newEmail, canonical, "an email change moves the canonical contact column")

	got, err = resolver.ResolveSubject(context.Background(), e.tenantID, newEmail)
	require.NoError(t, err)
	require.Equal(t, subject, got)
	_, err = resolver.ResolveSubject(context.Background(), e.tenantID, itLoginIdentifier)
	require.ErrorIs(t, err, directorycontract.ErrUserNotFound, "the old value no longer resolves")

	require.Equal(t, 1, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.account.identifier_applied' AND subject = $2`,
		e.tenantID, "user/"+subject))
	// Metadata-only: neither address ever lands in the audit payload.
	require.Equal(t, 0, e.countAudit(t,
		`SELECT count(*) FROM audit.audit_log
		  WHERE tenant_id = $1 AND action = 'authn.account.identifier_applied' AND subject = $2
		    AND (payload::text LIKE '%' || $3 || '%' OR payload::text LIKE '%' || $4 || '%')`,
		e.tenantID, "user/"+subject, itLoginIdentifier, newEmail))
}

// purgeMailpit empties the catcher. I15 mails to the shared fixture address
// (itLoginIdentifier), so a message left by an earlier run would be picked up
// instead of this run's code.
func purgeMailpit(t *testing.T) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, mailpitBase()+"/api/v1/messages", nil)
	require.NoError(t, err)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	require.NoError(t, err, "purge mailpit")
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, "purge mailpit")
}

// --- I15 --------------------------------------------------------------------

// I15 — a USERNAME change is a genuine two-row pending change: the verified
// username survives the pending window (the two partial indexes of directory
// migration 000011 replaced the old exactly-one-username constraint), the new
// value resolves only after the mailed code promotes it, and the canonical
// email column is untouched (only an email change moves it).
func TestUsernameChangeTwoRowAndConfirm(t *testing.T) {
	requireMailpit(t)
	purgeMailpit(t)
	e := centreEnv(t)
	e.enableIdentifierTypes(t, "username", "email")
	cookie := accountSession(t, e)
	subject := authn.SeedSubject

	// Fixture: the seed user ships an email identifier only, so a verified
	// username row is written the way the directory would (system pool, 000004
	// grants) — a change needs a predecessor to replace.
	oldName := "i15-" + uuid.NewString()[:8]
	_, err := e.sys.Exec(context.Background(), `
INSERT INTO directory.identifiers
	(id, tenant_id, region, user_id, type, value, normalized_value, verified)
VALUES ($1, $2, $3, $4::uuid, 'username', $5, $5, true)`,
		uuid.NewString(), e.tenantID, e.region, subject, oldName)
	require.NoError(t, err, "seed a verified username")

	var canonicalBefore string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT email FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
		e.tenantID, subject).Scan(&canonicalBefore))

	newName := "i15-new-" + uuid.NewString()[:8]
	rec := e.do(http.MethodPost, accountURL(e, "/account/identifiers"), withOrigin(cookie),
		url.Values{"type": {"username"}, "value": {newName}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B4 username change: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "pending=username")

	require.Equal(t, 1, e.identifierRows(t, subject, "username", true), "the verified username stays")
	require.Equal(t, 1, e.identifierRows(t, subject, "username", false), "the pending username is added")

	resolver := directory.NewIdentifierResolver(e.tenantPool)
	got, err := resolver.ResolveSubject(context.Background(), e.tenantID, oldName)
	require.NoError(t, err, "the old username keeps resolving during the pending window")
	require.Equal(t, subject, got)

	rec = e.do(http.MethodPost, accountURL(e, "/account/identifiers/confirm"), withOrigin(cookie),
		url.Values{"type": {"username"}, "code": {identifierMailCode(t, itLoginIdentifier)}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "B4 username confirm: %s", rec.Body.String())
	require.Contains(t, rec.Header().Get("Location"), "changed=username")

	require.Equal(t, 1, e.identifierRows(t, subject, "username", true), "exactly one verified username remains")
	require.Equal(t, 0, e.identifierRows(t, subject, "username", false), "the pending row is gone")

	got, err = resolver.ResolveSubject(context.Background(), e.tenantID, newName)
	require.NoError(t, err)
	require.Equal(t, subject, got)
	_, err = resolver.ResolveSubject(context.Background(), e.tenantID, oldName)
	require.ErrorIs(t, err, directorycontract.ErrUserNotFound, "the old username is gone")

	var canonical string
	require.NoError(t, e.sys.QueryRow(context.Background(),
		`SELECT email FROM directory.users WHERE tenant_id = $1 AND id = $2::uuid`,
		e.tenantID, subject).Scan(&canonical))
	require.Equal(t, canonicalBefore, canonical, "a username change never moves the email column")
}

// --- I7 ---------------------------------------------------------------------

// I7 — a value another active user already owns writes nothing and answers
// exactly like the free branch (the taken notice goes to the owner, never to
// the requester).
func TestIdentifierChangeTakenIsIndistinguishable(t *testing.T) {
	requireMailpit(t)
	e := centreEnv(t)
	e.enableIdentifierTypes(t, "username", "email")

	owned := "i7-owner-" + uuid.NewString()[:8] + "@example.com"
	rec := e.postJSON("/admin/v1/users", `{"email":"`+owned+`","name":"Owner"}`)
	require.Equal(t, http.StatusCreated, rec.Code, "fixture owner: %s", rec.Body.String())

	cookie := accountSession(t, e)
	subject := authn.SeedSubject
	before := e.allIdentifierRows(t, subject)

	rec = e.do(http.MethodPost, accountURL(e, "/account/identifiers"), withOrigin(cookie),
		url.Values{"type": {"email"}, "value": {owned}})
	require.Equal(t, http.StatusSeeOther, rec.Code, "the taken branch must answer like the free one")
	require.Contains(t, rec.Header().Get("Location"), "pending=email")

	require.Equal(t, before, e.allIdentifierRows(t, subject), "a taken value writes no row")
	require.Equal(t, 0, e.liveCodes(t, subject), "a taken value issues no code")
	require.Equal(t, 1, e.identifierRows(t, e.subjectOf(t, owned), "email", true),
		"the owner's row is untouched")
}

// --- I8 ---------------------------------------------------------------------

// I8 — a type outside enabled_identifier_types is refused server-side with the
// fixed copy and writes nothing (the page never offers it either).
func TestIdentifierChangeTypeNotEnabled(t *testing.T) {
	e := centreEnv(t) // default policy: username only
	cookie := accountSession(t, e)
	subject := authn.SeedSubject
	before := e.allIdentifierRows(t, subject)

	rec := e.do(http.MethodPost, accountURL(e, "/account/identifiers"), withOrigin(cookie),
		url.Values{"type": {"email"}, "value": {"i8-" + uuid.NewString()[:8] + "@example.com"}})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "disabled type: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "available for this account")
	require.Equal(t, before, e.allIdentifierRows(t, subject), "a disabled type writes no row")
	require.Equal(t, 0, e.liveCodes(t, subject), "a disabled type issues no code")

	// The form itself is not offered for the disabled type.
	rec = e.do(http.MethodGet, accountURL(e, "/account/identifiers"), cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), `name="type" value="email"`)
	require.Contains(t, rec.Body.String(), `name="type" value="username"`)
}

// --- I13 --------------------------------------------------------------------

// I13 — an all-admin schema renders the attribute surface read-only behind the
// managed note, offers no attribute form, and rejects a POST for that group
// without writing (the name row is user-owned by design, 032ec §7, so it stays
// the one editable form — adapted from the literal "no save button").
func TestAccountProfileAllAdminSchemaIsReadOnly(t *testing.T) {
	e := centreEnv(t)
	e.publishSchema(t, `{"attributes":[
		{"name":"employee_id","bag":"app_metadata","kind":"string","writable_by":"admin","readable_by":"self"}]}`)
	cookie := accountSession(t, e)
	subject := authn.SeedSubject

	rec := e.do(http.MethodGet, accountURL(e, "/account/profile"), cookie, nil)
	require.Equal(t, http.StatusOK, rec.Code, "B2: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "managed by your administrator")
	require.Contains(t, rec.Body.String(), "Managed by your administrator")
	require.Equal(t, 1, strings.Count(rec.Body.String(), `name="group"`),
		"only the user-owned name group is a form")
	require.NotContains(t, rec.Body.String(), `value="additional"`)
	require.NotContains(t, rec.Body.String(), `value="required"`)
	require.NotContains(t, rec.Body.String(), `value="sensitive"`)

	before := e.metadataOf(t, subject)
	rec = e.do(http.MethodPost, accountURL(e, "/account/profile"), withOrigin(cookie),
		url.Values{"group": {"additional"}, "employee_id": {"E-1"}})
	require.Equal(t, http.StatusBadRequest, rec.Code, "an all-admin group is not writable")
	require.Equal(t, before, e.metadataOf(t, subject), "nothing may be written")
	require.JSONEq(t, `{}`, e.appMetadataOf(t, subject), "app_metadata is never self-writable")
}

// --- I14 --------------------------------------------------------------------

// I14 — every nav item resolves to a live page (no dead link, no 501 stub).
func TestAccountNavRoutesResolve(t *testing.T) {
	e := centreEnv(t)
	cookie := accountSession(t, e)

	for _, route := range []string{
		"/account",
		"/account/profile",
		"/account/password",
		"/account/identifiers",
		"/account/passkeys",
		"/account/authenticator",
		"/account/backup-codes",
	} {
		rec := e.do(http.MethodGet, accountURL(e, route), cookie, nil)
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", route, rec.Body.String())
		require.Contains(t, rec.Body.String(), `href="`+accountURL(e, route)+`"`,
			"%s must be reachable from the account shell nav", route)
	}
}
