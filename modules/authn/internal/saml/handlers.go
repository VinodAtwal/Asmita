package saml

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	crewjam "github.com/crewjam/saml"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/ids"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/contract"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/httperr"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/issuer"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/ratelimit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/session"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// Audit actions (D031 §7.4). Exact strings — the taxonomy is closed.
const (
	ActionLoginSucceeded     = "authn.saml.login_succeeded"
	ActionLoginFailed        = "authn.saml.login_failed"
	ActionIDPInitiatedDenied = "authn.saml.idp_initiated_denied"
	ActionRelayStateReplayed = "authn.saml.relay_state_replayed"
	ActionAlgorithmOptIn     = "authn.saml.algorithm_opt_in"
	ActionIDPConfigChanged   = "authn.saml.idp_config_changed"
)

const (
	// maxACSBody bounds the unauthenticated POST body (D031 §5.8).
	maxACSBody = 1 << 20
	// authRequestQueryParam matches the flows surface's parameter.
	authRequestQueryParam = "authRequestID"
	// acsRateLimit / acsRateWindow bound ACS attempts per key.
	acsRateLimit  = 60
	acsRateWindow = time.Minute
)

// Authorizer is the seam passkeys already use to complete a pending OIDC
// authorization request (D031 D15). Implemented by opstorage.Storage.
type Authorizer interface {
	SetAuthRequestAuthorized(ctx context.Context, tenant tenancy.Tenant, id, subject string, amr []string, acr string, aal int, authTime time.Time, device session.SessionInput) (session.Session, error)
}

// SessionCreator is the transaction-joining session seam used by the
// IdP-initiated path, which has no auth request to complete (D031 D15).
type SessionCreator interface {
	Create(ctx context.Context, tx pgx.Tx, in session.NewSession) (session.Session, error)
}

// Deps is everything the SAML surface needs. The production wiring always
// supplies Store, Tracker, Builder, Auth, Sessions and Audit; a missing seam
// is a wiring bug, not a runtime mode.
type Deps struct {
	Store    IDPStore
	Tracker  Tracker
	Builder  *Builder
	Auth     Authorizer
	Sessions SessionCreator
	Subjects contract.SubjectResolver
	Audit    auditcontract.AuditRecorder
	Pool     *pgxpool.Pool
	Log      *slog.Logger
	Limiter  *ratelimit.RateLimiter
	Now      func() time.Time
	Device   func(*http.Request) session.SessionInput
	// TrustedCIDRs are the proxies whose X-Forwarded-For is trusted for the
	// rate-limit key — the same allow-list the device/IP resolver uses.
	TrustedCIDRs []*net.IPNet
	// Callback returns where to send the browser after an SP-initiated login
	// succeeds (the OIDC authorization endpoint continuation). Nil ⇒ "/".
	Callback func(ctx context.Context, authRequestID string) string
	// Insecure is the AUTHN_INSECURE flag (033 D1/D21): cookie Secure = !Insecure.
	Insecure bool
}

// NewHandler returns the SAML surface: /saml/metadata, /saml/login and
// /saml/acs, matched by suffix so it works with and without the tenant prefix.
func NewHandler(d Deps) http.Handler {
	if d.Subjects == nil {
		d.Subjects = contract.DenyAllSubjects{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Limiter == nil {
		d.Limiter = ratelimit.NewRateLimiter(acsRateLimit, acsRateWindow)
	}
	return &handler{deps: d}
}

type handler struct {
	deps Deps
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, metadataPath):
		h.metadata(w, r)
	case strings.HasSuffix(r.URL.Path, acsPath):
		h.acs(w, r)
	case strings.HasSuffix(r.URL.Path, "/saml/login"):
		h.login(w, r)
	default:
		httperr.Write(w, http.StatusNotFound, "not_found", "not found")
	}
}

// metadata publishes the SP's EntityDescriptor for IdP registration (D031 §5.4).
// It does NOT require a registered IdP: the document is what the operator
// hands to the IdP administrator, so it must be fetchable before the
// registration exists. It does require a usable SP key (RSA + certificate).
func (h *handler) metadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no tenant in context")
		return
	}
	sp, err := h.deps.Builder.MetadataSP(r.Context(), t)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: service provider unavailable", "error", err)
		httperr.Write(w, http.StatusServiceUnavailable, "server_error", "saml is unavailable")
		return
	}
	doc, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: metadata marshal failed", "error", err)
		httperr.Write(w, http.StatusInternalServerError, "server_error", "metadata unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := w.Write(append([]byte(xml.Header), doc...)); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: metadata write failed", "error", err)
	}
}

// login starts the SP-initiated flow: mint an AuthnRequest ID + RelayState
// handle, bind them to the pending auth request, then redirect to the IdP.
func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		return
	}
	authRequestID := r.URL.Query().Get(authRequestQueryParam)
	if authRequestID == "" {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", authRequestQueryParam+" is required")
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no tenant in context")
		return
	}
	cfg, err := h.deps.Store.Enabled(r.Context(), t)
	if err != nil {
		h.writeNoIDP(w, r, err)
		return
	}
	sp, err := h.deps.Builder.Build(r.Context(), t, cfg, false)
	if err != nil {
		h.writeBuildError(w, r, cfg, err)
		return
	}
	idpURL := sp.GetSSOBindingLocation(crewjam.HTTPRedirectBinding)
	if idpURL == "" {
		h.deps.Log.ErrorContext(r.Context(), "saml: no redirect sso binding", "idp_entity_id", cfg.EntityID)
		httperr.Write(w, http.StatusBadGateway, "server_error", "identity provider is misconfigured")
		return
	}
	req, err := sp.MakeAuthenticationRequest(idpURL, crewjam.HTTPRedirectBinding, crewjam.HTTPPostBinding)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: authentication request failed", "idp_entity_id", cfg.EntityID, "error", err)
		httperr.Write(w, http.StatusInternalServerError, "server_error", "could not start saml login")
		return
	}
	relayState, err := NewRelayState()
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: relay state generation failed", "error", err)
		httperr.Write(w, http.StatusInternalServerError, "server_error", "could not start saml login")
		return
	}
	if err := h.deps.Tracker.Begin(r.Context(), t, authRequestID, req.ID, relayState, cfg.EntityID); err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: begin failed", "auth_request_id", authRequestID, "error", err)
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "unknown or expired auth request")
		return
	}
	redirect, err := req.Redirect(relayState, sp)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: redirect build failed", "idp_entity_id", cfg.EntityID, "error", err)
		httperr.Write(w, http.StatusInternalServerError, "server_error", "could not start saml login")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

// acs is the Assertion Consumer Service — both flows converge here (D031 §5.6).
func (h *handler) acs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httperr.Write(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		return
	}
	t, ok := issuer.TenantFromContext(r.Context())
	if !ok {
		httperr.Write(w, http.StatusBadRequest, "invalid_request", "no tenant in context")
		return
	}
	if !h.deps.Limiter.Allow(h.sourceKey(r, t.ID)) {
		httperr.Write(w, http.StatusTooManyRequests, "too_many_requests", "too many saml responses")
		// 034b §3.1 F6: the throttle audit runs after the response stands —
		// h.audit has no return value (posture carried), entity "" because the
		// limiter fires before the AuthnRequest is resolved.
		h.audit(r.Context(), t, ActionLoginFailed, "", map[string]any{"reason": "rate_limited"})
		return
	}
	// The library does not nil-guard several assertion fields; a hostile but
	// signed document must not take the process down. The panic value is never
	// logged or audited: it can carry assertion content (STRUCTURE rule 7).
	defer func() {
		if rec := recover(); rec != nil {
			h.deps.Log.ErrorContext(r.Context(), "saml: acs panic recovered")
			h.fail(w, r, t, nil, "", ReasonAssertion, "invalid saml response", nil)
		}
	}()

	r.Body = http.MaxBytesReader(w, r.Body, maxACSBody)
	if err := r.ParseForm(); err != nil {
		// An oversized body is rejected before it is parsed (D031 §5.8).
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			h.deps.Log.WarnContext(r.Context(), "saml: acs body too large")
			httperr.Write(w, http.StatusRequestEntityTooLarge, "invalid_request", "saml response too large")
			return
		}
		h.fail(w, r, t, nil, "", ReasonMalformed, "malformed saml response", err)
		return
	}
	raw := r.PostForm.Get("SAMLResponse")
	if raw == "" {
		h.fail(w, r, t, nil, "", ReasonMalformed, "missing saml response", nil)
		return
	}
	relayState := r.PostForm.Get("RelayState")

	cfg, err := h.deps.Store.Enabled(r.Context(), t)
	if err != nil {
		h.fail(w, r, t, nil, "", ReasonIssuer, "no enabled idp", err)
		return
	}
	idpInitiated := relayState == ""
	var (
		authRequestID string
		samlRequestID string
	)
	if idpInitiated {
		if !cfg.IdPInitiatedEnabled {
			h.audit(r.Context(), t, ActionIDPInitiatedDenied, "", map[string]any{
				"idp_entity_id": cfg.EntityID,
			})
			h.fail(w, r, t, cfg, "", ReasonIDPInitiatedDisabled, "idp-initiated is disabled", nil)
			return
		}
	} else {
		authRequestID, samlRequestID, err = h.deps.Tracker.Claim(r.Context(), t, relayState)
		if err != nil {
			if errors.Is(err, ErrNoPendingRequest) {
				// 034b §3.2 (Q-B10=a): a blocked replay is a denial — the action
				// stays (031-shipped) but the payload declares the outcome so
				// 025 §4's S1 derivation ("replayed" → Success) is overridden.
				h.audit(r.Context(), t, ActionRelayStateReplayed, "", map[string]any{
					"idp_entity_id": cfg.EntityID,
					"outcome":       "denied",
				})
			}
			h.fail(w, r, t, cfg, "", ReasonRelayState, "unknown or consumed relay state", err)
			return
		}
	}

	sp, err := h.deps.Builder.Build(r.Context(), t, cfg, idpInitiated)
	if err != nil {
		h.writeBuildError(w, r, cfg, err)
		return
	}

	// D7: the per-tenant signature-algorithm allow-list is enforced on the raw
	// document, before the library validates anything.
	rawXML, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonMalformed, "response is not base64", err)
		return
	}
	if err := checkSignatureAlgorithms(rawXML, cfg.SignatureAlgorithms); err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "signature algorithm rejected", err)
		return
	}
	// The structural pre-check runs before the library parses the document:
	// crewjam dereferences several assertion fields without a nil check, so a
	// signed-but-incomplete assertion would panic instead of being rejected
	// (D6, §5.8).
	if err := checkAssertionStructure(rawXML); err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "assertion rejected", err)
		return
	}
	// The Destination check mirrors the library's own rule (the request URL or
	// the SP's ACS URL) so the rejection is classified (D031 §5.8).
	if err := checkResponseDestination(rawXML, sp.AcsURL.String(), r.URL.String()); err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "assertion rejected", err)
		return
	}

	var possibleRequestIDs []string
	if !idpInitiated {
		possibleRequestIDs = []string{samlRequestID}
	}
	assertion, err := sp.ParseResponse(r, possibleRequestIDs)
	if err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "assertion rejected", err)
		return
	}
	if err := validateAssertion(assertion, h.deps.Now()); err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "assertion rejected", err)
		return
	}
	identity, err := IdentityFrom(assertion)
	if err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "assertion rejected", err)
		return
	}
	attributes, err := mapAttributes(assertion.AttributeStatements, cfg.AttributeMapping)
	if err != nil {
		h.fail(w, r, t, cfg, authRequestID, ReasonOf(err), "attribute mapping rejected", err)
		return
	}
	identity.Attributes = attributes

	subject, err := h.deps.Subjects.ResolveSubject(r.Context(), t, identity.Subject)
	if err != nil || subject == "" {
		h.fail(w, r, t, cfg, authRequestID, ReasonUnknownSubject, "unknown subject", err)
		return
	}

	authTime := identity.AuthnInstant
	if authTime.IsZero() {
		authTime = h.deps.Now()
	}
	device := h.deviceInput(r)

	if idpInitiated {
		sess, err := h.completeIDPInitiated(r, t, cfg, identity, subject, authTime, device)
		if err != nil {
			h.deps.Log.ErrorContext(r.Context(), "saml: idp-initiated session create failed", "error", err)
			h.fail(w, r, t, cfg, "", ReasonAssertion, "could not create session", err)
			return
		}
		if sess.ID != "" { // 033 D21 — cookie on the response that completes the session
			session.WriteCookie(w, r, session.SessionCookieName(r.Context(), !h.deps.Insecure), sess.ID, 0, !h.deps.Insecure)
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	sess, err := h.deps.Auth.SetAuthRequestAuthorized(r.Context(), t, authRequestID, subject,
		identity.AMR, identity.ACR, identity.AAL, authTime, device)
	if err != nil {
		h.deps.Log.ErrorContext(r.Context(), "saml: could not complete auth request",
			"auth_request_id", authRequestID, "error", err)
		h.fail(w, r, t, cfg, authRequestID, ReasonAssertion, "could not complete auth request", err)
		return
	}
	if sess.ID != "" { // 033 D21 — browser-session cookie at the completion point
		session.WriteCookie(w, r, session.SessionCookieName(r.Context(), !h.deps.Insecure), sess.ID, 0, !h.deps.Insecure)
	}
	// D15: the session mutation and its own audit are already committed by the
	// seam above; this protocol row follows the out-of-band precedent.
	h.audit(r.Context(), t, ActionLoginSucceeded, authRequestID, map[string]any{
		"idp_entity_id": cfg.EntityID,
		"idp_initiated": false,
		"aal":           identity.AAL,
	})

	redirect := "/"
	if h.deps.Callback != nil {
		redirect = h.deps.Callback(r.Context(), authRequestID)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, redirect, http.StatusFound)
}

// completeIDPInitiated creates the session for an unsolicited assertion: one
// tx for the session, its device row, authn.session.created and the SAML row.
func (h *handler) completeIDPInitiated(r *http.Request, t tenancy.Tenant, cfg *IDPConfig, identity Identity, subject string, authTime time.Time, device session.SessionInput) (session.Session, error) {
	tx, err := tenancy.Begin(r.Context(), h.deps.Pool, t)
	if err != nil {
		return session.Session{}, err
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	sess, err := h.deps.Sessions.Create(r.Context(), tx, session.NewSession{
		Subject:    subject,
		AMR:        identity.AMR,
		AAL:        identity.AAL,
		ACR:        identity.ACR,
		AuthMethod: "saml",
		Device:     device.Device,
		UAHash:     device.UAHash,
		IP:         device.IP,
		Location:   device.Location,
	})
	if err != nil {
		return session.Session{}, err
	}
	if err := h.record(r.Context(), tx, t, ActionLoginSucceeded, sess.ID, map[string]any{
		"idp_entity_id": cfg.EntityID,
		"idp_initiated": true,
		"aal":           identity.AAL,
	}); err != nil {
		return session.Session{}, err
	}
	if err := tx.Commit(r.Context()); err != nil {
		return session.Session{}, err
	}
	return sess, nil
}

func (h *handler) writeNoIDP(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, ErrNoIDP) {
		h.deps.Log.ErrorContext(r.Context(), "saml: idp lookup failed", "error", err)
	}
	httperr.Write(w, http.StatusNotFound, "not_found", "saml is not configured for this tenant")
}

func (h *handler) writeBuildError(w http.ResponseWriter, r *http.Request, cfg *IDPConfig, err error) {
	h.deps.Log.ErrorContext(r.Context(), "saml: service provider unavailable",
		"idp_entity_id", cfg.EntityID, "error", err)
	httperr.Write(w, http.StatusServiceUnavailable, "server_error", "saml is unavailable")
}

// fail audits and answers one rejection. The response body is always generic;
// the classification lives in the audit row (D031 §5.8).
func (h *handler) fail(w http.ResponseWriter, r *http.Request, t tenancy.Tenant, cfg *IDPConfig, authRequestID string, reason Reason, msg string, cause error) {
	h.deps.Log.WarnContext(r.Context(), "saml: acs rejected",
		"reason", reason, "auth_request_id", authRequestID, "error", cause)
	payload := map[string]any{"reason": string(reason)}
	if cfg != nil {
		payload["idp_entity_id"] = cfg.EntityID
	}
	h.audit(r.Context(), t, ActionLoginFailed, authRequestID, payload)
	httperr.Write(w, http.StatusBadRequest, "invalid_request", "invalid saml response")
}

func (h *handler) audit(ctx context.Context, t tenancy.Tenant, action, entity string, payload map[string]any) {
	tx, err := tenancy.Begin(ctx, h.deps.Pool, t)
	if err != nil {
		h.deps.Log.ErrorContext(ctx, "saml: audit tx failed", "action", action, "error", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := h.record(ctx, tx, t, action, entity, payload); err != nil {
		h.deps.Log.ErrorContext(ctx, "saml: audit write failed", "action", action, "error", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		h.deps.Log.ErrorContext(ctx, "saml: audit commit failed", "action", action, "error", err)
	}
}

func (h *handler) record(ctx context.Context, tx pgx.Tx, t tenancy.Tenant, action, entity string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	eventID, err := ids.New()
	if err != nil {
		return err
	}
	return h.deps.Audit.RecordAudit(ctx, tx, auditcontract.Entry{
		EventID:  eventID,
		Entity:   entity,
		Action:   action,
		CorrID:   gwycontract.RequestID(ctx),
		OpID:     gwycontract.OpID(ctx),
		TenantID: t.ID,
		Region:   t.Region,
		Payload:  body,
	})
}

func (h *handler) deviceInput(r *http.Request) session.SessionInput {
	if h.deps.Device != nil {
		return h.deps.Device(r)
	}
	return session.DeviceInputFrom(r, nil, nil)
}

// sourceKey is the rate-limit key for a request: tenant + client address. The
// forwarded header is honoured only when the immediate peer is a trusted
// proxy — the platform's one owner of that rule is session.ClientIP, so a
// deployment behind a proxy does not collapse every client into one bucket.
func (h *handler) sourceKey(r *http.Request, tenantID string) string {
	host := session.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), h.deps.TrustedCIDRs)
	return tenantID + "|" + host
}
