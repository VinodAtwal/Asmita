package webauthn

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
)

// amrWebAuthn is the AMR value recorded for a passkey login (RFC 8176 §2: hwk for
// hardware-backed, swk for software; the factor identifier used in audit/AMR here
// is the stable "webauthn" marker, with hwk/swk appended).
const (
	amrWebAuthn = "webauthn"
	amrHWK      = "hwk"
	amrSWK      = "swk"
)

// acrAAL2 / acrAAL1 are the assurance context values (Q2, user decision): a
// verified-UV passkey is AAL2, otherwise AAL1.
const (
	acrAAL2 = "urn:asmita:aal2"
	acrAAL1 = "urn:asmita:aal1"
)

// waUser adapts a subject + handle + credentials to the library's User interface.
type waUser struct {
	handle      []byte
	name        string
	displayName string
	creds       []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return u.handle }
func (u *waUser) WebAuthnName() string                       { return u.name }
func (u *waUser) WebAuthnDisplayName() string                { return u.displayName }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// displayNameFor derives the human name sent to the authenticator. NameMode is
// "email" or "subject" (026d §7.1); the subject is an opaque id, so email-mode
// falls back to the subject when no email policy value is present.
func displayNameFor(pol PasskeyPolicy, subject string) string {
	if pol.NameMode == "email" {
		// Email is not resolvable here without a directory read; the OP shows
		// the subject. 026d §7.1 keeps the key so M2.5 may supply it later.
		return subject
	}
	return subject
}

// registrationBegin handles POST /webauthn/registration/begin (§7.2).
func (h *Handler) registrationBegin(w http.ResponseWriter, r *http.Request) {
	sc, pol, ok := h.scope(w, r)
	if !ok {
		return
	}
	subject, ok := h.sessionCtx(w, r, pol)
	if !ok {
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusUnauthorized, "reauth_required", "tenant not resolved")
		return
	}
	n, err := h.deps.Store.CountCredentials(r.Context(), t, subject)
	if err != nil {
		h.fail(w, r, "authn: count credentials", err)
		return
	}
	if n >= pol.CredentialMax {
		httperr.Write(w, http.StatusConflict, "credential_limit", "credential limit reached")
		return
	}
	handle, err := h.deps.Store.EnsureUserHandle(r.Context(), t, sc.RPID, subject)
	if err != nil {
		h.fail(w, r, "authn: ensure user handle", err)
		return
	}
	creds, err := h.deps.Store.CredentialsForSubject(r.Context(), t, sc.RPID, subject)
	if err != nil {
		h.fail(w, r, "authn: list credentials", err)
		return
	}
	web, err := h.deps.Manager.For(sc, h.effective(r.Context()))
	if err != nil {
		h.fail(w, r, "authn: build webauthn", err)
		return
	}
	user := &waUser{handle: handle, name: subject, displayName: displayNameFor(pol, subject), creds: credValues(creds)}
	opts := []webauthn.RegistrationOption{
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			UserVerification:        pol.userVerification(),
			AuthenticatorAttachment: protocol.CrossPlatform,
		}),
		webauthn.WithResidentKeyRequirement(pol.residentKey()),
		webauthn.WithConveyancePreference(pol.attestation()),
	}
	creation, sd, err := web.BeginRegistration(user, opts...)
	if err != nil {
		h.fail(w, r, "authn: begin registration", err)
		return
	}
	if err := h.putCeremony(r, t, Ceremony{
		RPID:        sc.RPID,
		Subject:     subject,
		Kind:        ceremonyRegistration,
		Challenge:   []byte(creation.Response.Challenge),
		SessionData: mustJSON(sd),
	}); err != nil {
		h.fail(w, r, "authn: store ceremony", err)
		return
	}
	h.writeJSON(w, http.StatusOK, creation)
}

// registrationFinish handles POST /webauthn/registration/finish (§7.2/§7.3).
func (h *Handler) registrationFinish(w http.ResponseWriter, r *http.Request) {
	sc, pol, ok := h.scope(w, r)
	if !ok {
		return
	}
	subject, ok := h.sessionCtx(w, r, pol)
	if !ok {
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusUnauthorized, "reauth_required", "tenant not resolved")
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponse(r)
	if err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "malformed credential")
		return
	}
	chal, err := challengeBytes(parsed.Response.CollectedClientData.Challenge)
	if err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "malformed challenge")
		return
	}
	cer, err := h.deps.Store.TakeCeremony(r.Context(), t, sc.RPID, ceremonyRegistration, chal)
	if err != nil || cer.Subject != subject {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no pending registration")
		return
	}
	var sd webauthn.SessionData
	if err := json.Unmarshal(cer.SessionData, &sd); err != nil {
		h.fail(w, r, "authn: decode ceremony", err)
		return
	}
	handle, err := h.deps.Store.EnsureUserHandle(r.Context(), t, sc.RPID, subject)
	if err != nil {
		h.fail(w, r, "authn: ensure user handle", err)
		return
	}
	web, err := h.deps.Manager.For(sc, h.effective(r.Context()))
	if err != nil {
		h.fail(w, r, "authn: build webauthn", err)
		return
	}
	user := &waUser{handle: handle, name: subject, displayName: displayNameFor(pol, subject)}
	cred, err := web.CreateCredential(user, sd, parsed)
	if err != nil {
		if aerr := h.deps.Store.RecordRegistrationFailed(r.Context(), t, subject, "verification_failed"); aerr != nil {
			h.deps.Log.ErrorContext(r.Context(), "authn: audit registration failure", "error", aerr)
		}
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "registration verification failed")
		return
	}
	id, err := h.deps.Store.SaveCredential(r.Context(), t, sc.RPID, subject, cred, pol.CredentialMax)
	if err != nil {
		if errors.Is(err, ErrCredentialLimit) {
			httperr.Write(w, http.StatusConflict, "credential_limit", "credential limit reached")
			return
		}
		if errors.Is(err, ErrNoCredential) {
			httperr.Write(w, http.StatusConflict, "duplicate_credential", "credential already registered")
			return
		}
		h.fail(w, r, "authn: save credential", err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{
		"id":           id,
		"discoverable": cred.Extensions.RK != nil && *cred.Extensions.RK,
	})
}

// loginBegin handles POST /webauthn/login/begin (§7.2).
func (h *Handler) loginBegin(w http.ResponseWriter, r *http.Request) {
	sc, pol, ok := h.scope(w, r)
	if !ok {
		return
	}
	var in struct {
		AuthRequestID string `json:"auth_request_id"`
		Subject       string `json:"subject"`
	}
	if err := decodeBody(r, &in); err != nil || in.AuthRequestID == "" {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "auth_request_id required")
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "tenant not resolved")
		return
	}
	// §8.1 #4 binding: the ceremony is tied to a live pending request for this
	// tenant at begin; a missing checker, false, or error ⇒ 400 (deny-closed).
	pending, err := h.deps.Requests.IsPending(r.Context(), t, in.AuthRequestID)
	if err != nil {
		h.fail(w, r, "authn: check auth request", err)
		return
	}
	if !pending {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no pending authorization request")
		return
	}
	web, err := h.deps.Manager.For(sc, h.effective(r.Context()))
	if err != nil {
		h.fail(w, r, "authn: build webauthn", err)
		return
	}
	if in.Subject == "" {
		// Discoverable (username-less) login. When conditional UI is enabled the
		// browser's autofill passkey UI is hinted via mediation:"conditional"
		// (026d §7.6) — progressive enhancement, never the only path.
		var assertion *protocol.CredentialAssertion
		var sd *webauthn.SessionData
		if pol.ConditionalUI {
			assertion, sd, err = web.BeginDiscoverableMediatedLogin(protocol.MediationConditional)
		} else {
			assertion, sd, err = web.BeginDiscoverableLogin()
		}
		if err != nil {
			h.fail(w, r, "authn: begin discoverable login", err)
			return
		}
		if err := h.putCeremony(r, t, Ceremony{
			RPID:          sc.RPID,
			Kind:          ceremonyAuthentication,
			Challenge:     []byte(assertion.Response.Challenge),
			SessionData:   mustJSON(sd),
			AuthRequestID: in.AuthRequestID,
		}); err != nil {
			h.fail(w, r, "authn: store ceremony", err)
			return
		}
		h.writeJSON(w, http.StatusOK, assertion)
		return
	}
	if !pol.AllowList {
		httperr.Write(w, http.StatusNotFound, "invalid_request", "allow-list login disabled")
		return
	}
	handle, err := h.deps.Store.EnsureUserHandle(r.Context(), t, sc.RPID, in.Subject)
	if err != nil {
		h.fail(w, r, "authn: ensure user handle", err)
		return
	}
	creds, err := h.deps.Store.CredentialsForSubject(r.Context(), t, sc.RPID, in.Subject)
	if err != nil {
		h.fail(w, r, "authn: list credentials", err)
		return
	}
	if len(creds) == 0 {
		// Anti-oracle: never disclose that the subject has no passkey. Return a
		// well-formed allow-list assertion carrying a random, never-matching
		// credential so the response shape is identical to the real branch
		// (026c §4/§7.3 step 3).
		user := &waUser{handle: handle, name: in.Subject, displayName: displayNameFor(pol, in.Subject), creds: []webauthn.Credential{dummyCredential()}}
		assertion, sd, err := web.BeginLogin(user)
		if err != nil {
			h.fail(w, r, "authn: begin login", err)
			return
		}
		if err := h.putCeremony(r, t, Ceremony{
			RPID:          sc.RPID,
			Kind:          ceremonyAuthentication,
			Challenge:     []byte(assertion.Response.Challenge),
			SessionData:   mustJSON(sd),
			AuthRequestID: in.AuthRequestID,
		}); err != nil {
			h.fail(w, r, "authn: store ceremony", err)
			return
		}
		h.writeJSON(w, http.StatusOK, assertion)
		return
	}
	user := &waUser{handle: handle, name: in.Subject, displayName: displayNameFor(pol, in.Subject), creds: credValues(creds)}
	assertion, sd, err := web.BeginLogin(user)
	if err != nil {
		h.fail(w, r, "authn: begin login", err)
		return
	}
	if err := h.putCeremony(r, t, Ceremony{
		RPID:          sc.RPID,
		Subject:       in.Subject,
		Kind:          ceremonyAuthentication,
		Challenge:     []byte(assertion.Response.Challenge),
		SessionData:   mustJSON(sd),
		AuthRequestID: in.AuthRequestID,
	}); err != nil {
		h.fail(w, r, "authn: store ceremony", err)
		return
	}
	h.writeJSON(w, http.StatusOK, assertion)
}

// loginFinish handles POST /webauthn/login/finish (§7.2/§7.3): it verifies the
// assertion, touches the credential, and completes the pending auth request into
// a real session with amr/aal/acr (identical path to the password login).
func (h *Handler) loginFinish(w http.ResponseWriter, r *http.Request) {
	sc, pol, ok := h.scope(w, r)
	if !ok {
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "tenant not resolved")
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponse(r)
	if err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "malformed assertion")
		return
	}
	chal, err := challengeBytes(parsed.Response.CollectedClientData.Challenge)
	if err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "malformed challenge")
		return
	}
	cer, err := h.deps.Store.TakeCeremony(r.Context(), t, sc.RPID, ceremonyAuthentication, chal)
	if err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no pending login")
		return
	}
	// §8.1 #4: the bound auth-request id comes from the ceremony, never the
	// client (a client-supplied id is ignored). A ceremony that was not bound
	// cannot complete.
	authRequestID := cer.AuthRequestID
	if authRequestID == "" {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "ceremony not bound to an authorization request")
		return
	}
	var sd webauthn.SessionData
	if err := json.Unmarshal(cer.SessionData, &sd); err != nil {
		h.fail(w, r, "authn: decode ceremony", err)
		return
	}
	web, err := h.deps.Manager.For(sc, h.effective(r.Context()))
	if err != nil {
		h.fail(w, r, "authn: build webauthn", err)
		return
	}
	var cred *webauthn.Credential
	var subject string
	if cer.Subject == "" {
		// Discoverable: resolve the user from the asserted handle.
		user, c, err := web.ValidatePasskeyLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
			sub, err := h.deps.Store.SubjectByHandle(r.Context(), t, sc.RPID, userHandle)
			if err != nil {
				return nil, err
			}
			handle, err := h.deps.Store.EnsureUserHandle(r.Context(), t, sc.RPID, sub)
			if err != nil {
				return nil, err
			}
			all, err := h.deps.Store.CredentialsForSubject(r.Context(), t, sc.RPID, sub)
			if err != nil {
				return nil, err
			}
			subject = sub
			return &waUser{handle: handle, name: sub, displayName: displayNameFor(pol, sub), creds: credValues(all)}, nil
		}, sd, parsed)
		if err != nil {
			// 034b §3.1 F5: the audit is best-effort AFTER the failure — a write
			// fault is logged and the 401 stands (the :177 precedent).
			if aerr := h.deps.Store.RecordAuthenticationFailed(r.Context(), t, cer.ID, subject, "verification_failed"); aerr != nil {
				h.deps.Log.ErrorContext(r.Context(), "authn: audit authentication failure", "error", aerr)
			}
			httperr.Write(w, http.StatusUnauthorized, "invalid_grant", "assertion verification failed")
			return
		}
		_ = user
		cred = c
	} else {
		subject = cer.Subject
		handle, err := h.deps.Store.EnsureUserHandle(r.Context(), t, sc.RPID, subject)
		if err != nil {
			h.fail(w, r, "authn: ensure user handle", err)
			return
		}
		all, err := h.deps.Store.CredentialsForSubject(r.Context(), t, sc.RPID, subject)
		if err != nil {
			h.fail(w, r, "authn: load credentials", err)
			return
		}
		user := &waUser{handle: handle, name: subject, displayName: displayNameFor(pol, subject), creds: credValues(all)}
		cred, err = web.ValidateLogin(user, sd, parsed)
		if err != nil {
			// 034b §3.1 F5 — same posture as the discoverable site above.
			if aerr := h.deps.Store.RecordAuthenticationFailed(r.Context(), t, cer.ID, subject, "verification_failed"); aerr != nil {
				h.deps.Log.ErrorContext(r.Context(), "authn: audit authentication failure", "error", aerr)
			}
			httperr.Write(w, http.StatusUnauthorized, "invalid_grant", "assertion verification failed")
			return
		}
	}
	amr, aal, acr := assuranceFor(cred)
	discoverable := cer.Subject == ""
	authTime := time.Now()
	// Complete the session first: a login that cannot complete its auth request
	// must not commit the credential mutation or the `authenticated` audit.
	sess, err := h.deps.Authorizer.SetAuthRequestAuthorized(
		r.Context(), t, authRequestID, subject, amr, acr, aal, authTime, h.deviceInput(r),
	)
	if err != nil {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "auth request not usable")
		return
	}
	if sess.ID != "" { // 033 D21 — browser-session cookie at the completion point
		session.WriteCookie(w, r, session.SessionCookieName(r.Context(), !h.deps.Insecure), sess.ID, 0, !h.deps.Insecure)
	}
	if err := h.deps.Store.TouchCredential(r.Context(), t, sc.RPID, subject, cred, amr, aal, discoverable); err != nil {
		h.fail(w, r, "authn: touch credential", err)
		return
	}
	if h.deps.Callback != nil {
		h.writeJSON(w, http.StatusOK, map[string]any{"redirect": h.deps.Callback(r.Context(), authRequestID)})
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// listCredentials handles GET /webauthn/credentials (§7.2).
func (h *Handler) listCredentials(w http.ResponseWriter, r *http.Request) {
	_, pol, ok := h.scope(w, r)
	if !ok {
		return
	}
	subject, ok := h.sessionCtx(w, r, pol)
	if !ok {
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusUnauthorized, "reauth_required", "tenant not resolved")
		return
	}
	creds, err := h.deps.Store.ListCredentials(r.Context(), t, subject)
	if err != nil {
		h.fail(w, r, "authn: list credentials", err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"credentials": creds})
}

// removeCredential handles DELETE /webauthn/credentials/{id} (§7.2).
func (h *Handler) removeCredential(w http.ResponseWriter, r *http.Request, id string) {
	sc, pol, ok := h.scope(w, r)
	if !ok {
		return
	}
	subject, ok := h.sessionCtx(w, r, pol)
	if !ok {
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusUnauthorized, "reauth_required", "tenant not resolved")
		return
	}
	// Confirm the credential belongs to the caller before deleting.
	creds, err := h.deps.Store.ListCredentials(r.Context(), t, subject)
	if err != nil {
		h.fail(w, r, "authn: list credentials", err)
		return
	}
	found := false
	for _, c := range creds {
		if c.ID == id {
			found = true
			break
		}
	}
	if !found {
		httperr.Write(w, http.StatusNotFound, "not_found", "credential not found")
		return
	}
	existed, remaining, err := h.deps.Store.RemoveCredential(r.Context(), t, sc.RPID, subject, id)
	if err != nil {
		h.fail(w, r, "authn: remove credential", err)
		return
	}
	if !existed {
		httperr.Write(w, http.StatusNotFound, "not_found", "credential not found")
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"remaining": remaining})
}

// dummyCredential returns a random, never-matching credential used to give the
// unknown-subject login response the same allow-list shape as a real one
// (026c §4/§7.3 step 3: a random allow-list so the response never reveals
// whether the subject has a passkey).
func dummyCredential() webauthn.Credential {
	id := make([]byte, 32)
	if _, err := rand.Read(id); err != nil {
		// A random failure still yields a non-empty, non-matching id.
		copy(id, []byte(acrAAL1))
	}
	return webauthn.Credential{ID: id}
}

// assuranceFor derives amr/aal/acr from the verified credential flags (Q1/Q2, D9).
// A verified user-verification assertion is AAL2; a synced (backup-eligible)
// credential is software-backed (swk), otherwise hardware (hwk).
func assuranceFor(c *webauthn.Credential) (amr []string, aal int, acr string) {
	amr = []string{amrWebAuthn}
	if c.Flags.BackupEligible {
		amr = append(amr, amrSWK)
	} else {
		amr = append(amr, amrHWK)
	}
	if c.Flags.UserVerified {
		return amr, 2, acrAAL2
	}
	return amr, 1, acrAAL1
}

// putCeremony stores a ceremony for the current tenant.
func (h *Handler) putCeremony(r *http.Request, t tenancy.Tenant, c Ceremony) error {
	_, err := h.deps.Store.PutCeremony(r.Context(), t, c)
	return err
}

// fail logs and writes a 500 without leaking internals.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, msg string, err error) {
	h.deps.Log.ErrorContext(r.Context(), msg, "error", err)
	httperr.Write(w, http.StatusInternalServerError, "server_error", "temporary failure")
}

// challengeBytes decodes a base64url challenge string (as carried in client data)
// into the raw bytes stored on the ceremony row. An already-raw value is
// returned as-is when it is not valid base64url.
func challengeBytes(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	if s == "" {
		return nil, errors.New("empty challenge")
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return []byte(s), nil
}

// credValues dereferences the store's credential pointers into the value slice
// the library's User interface expects.
func credValues(cs []*webauthn.Credential) []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(cs))
	for _, c := range cs {
		if c != nil {
			out = append(out, *c)
		}
	}
	return out
}

// mustJSON marshals v; the caller only ever passes library session data, which
// always marshals.
func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

// ensure the contract interface is satisfied by the store (compile-time check).
var _ contract.PasskeyReader = (*PasskeyStore)(nil)
