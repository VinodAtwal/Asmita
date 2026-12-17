package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// defaultPEPTimeout is the outer Check budget — deliberately greater than the
// PDP's own AUTHZ_CHECK_TIMEOUT default (100ms, 036b) so the PDP's deny-on-
// timeout normally fires first; the PEP budget is the outer belt for a wedged
// checker (036c §3.6, research D6/Envoy precedent).
const defaultPEPTimeout = 200 * time.Millisecond

// decisionAuditTimeout is the outer bound for ONE decision insert (036e §3.4,
// §8 Q3(a)): audit evidence must never become an availability or latency
// lever (constant, precedent defaultPEPTimeout).
const decisionAuditTimeout = 100 * time.Millisecond

// PEPConfig is what cmd builds and passes to NewRouter. A nil *PEPConfig is
// legal and fail-closed: every non-exempt route denies (pep_unavailable).
type PEPConfig struct {
	Resolver contract.PrincipalResolver    // nil ⇒ gated routes 401 (authn disabled)
	Checker  authzcontract.Checker         // nil ⇒ gated routes 403 (pdp_failure)
	Auditor  auditcontract.DecisionAuditor // nil ⇒ decision rows skipped (036e §3.1); construction Warn
	Tenant   tenancy.Tenant                // the admin tenant — DIRECTORY_TENANT_ID/REGION (verified env, never request input)
	Timeout  time.Duration                 // <=0 ⇒ defaultPEPTimeout
	Log      *slog.Logger                  // nil ⇒ slog.Default()
}

// problem is the gateway-owned copy of the house RFC 9457 envelope (036c §3.7,
// D-idem): no detail/errors fields exist because the PEP never emits them.
type problem struct {
	Type   string `json:"type"`  // always "about:blank"
	Title  string `json:"title"` // http.StatusText(status)
	Status int    `json:"status"`
	Code   string `json:"code"` // one of the five closed codes below
}

type pep struct {
	cfg *PEPConfig // may be nil: deny for gated routes (pep_unavailable)
	log *slog.Logger
}

// newPEP never returns nil: a nil config is a valid fail-closed posture.
func newPEP(cfg *PEPConfig, fallback *slog.Logger) *pep {
	if cfg == nil {
		return &pep{cfg: nil, log: fallback}
	}
	log := cfg.Log
	if log == nil {
		log = fallback
	}
	if log == nil {
		log = slog.Default()
	}
	if cfg.Auditor == nil {
		// 036e §3.4: nil auditor = skip rows, never fail requests — the wiring
		// proof is I1, not a startup failure (existing PEPConfig doubles stay green).
		log.Warn("pep: no decision auditor; decision rows will be skipped")
	}
	return &pep{cfg: cfg, log: log}
}

func (p *pep) timeout() time.Duration {
	if p.cfg != nil && p.cfg.Timeout > 0 {
		return p.cfg.Timeout
	}
	return defaultPEPTimeout
}

// wrap applies the D2 classification rules in fixed order (036c §3.3): the
// deny-closed default makes route coverage structural, not aspirational.
func (p *pep) wrap(rt contract.Route) http.Handler {
	switch {
	case rt.Permission != "" && rt.Exempt:
		return p.denyHandler(http.StatusForbidden, "ambiguous_route")
	case rt.Exempt:
		return rt.Handler
	case rt.Permission == "":
		return p.denyHandler(http.StatusForbidden, "unclassified_route")
	case p.cfg == nil:
		return p.denyHandler(http.StatusForbidden, "pep_unavailable")
	default:
		return p.gate(rt)
	}
}

// denyHandler serves a fixed classification deny (§3.7 body, no detail) and
// logs it — a misclassified route in production must be visible in slog.
func (p *pep) denyHandler(status int, code string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.log.Warn("pep: deny", "code", code, "method", r.Method, "path", r.URL.Path,
			"request_id", contract.RequestID(r.Context()))
		p.deny(w, status, code)
	})
}

// deny writes the house problem body (036c §3.7): about:blank + http.StatusText
// title + a code from the CLOSED set {unauthenticated, access_denied,
// unclassified_route, ambiguous_route, pep_unavailable} — NO detail (Q4(a)):
// deny reasons and required permissions stay in slog, never on the wire.
func (p *pep) deny(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="asmita"`)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{
		Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code,
	})
}

// decide records one decision row (036e §3.4). It never fails the request:
// the insert runs on a bounded ctx and a write error is logged and dropped
// (§8 Q3(a)) — audit evidence must not become an availability lever.
func (p *pep) decide(ctx context.Context, rt contract.Route, principal contract.Principal,
	action, reason string, policyVersion int64) {
	if p.cfg == nil || p.cfg.Auditor == nil {
		return
	}
	payload := map[string]any{
		"resource_type": resourceType(rt.Permission),
		"resource_id":   rt.Permission,
		"reason":        reason,
	}
	if policyVersion > 0 {
		payload["policy_version"] = policyVersion
	}
	if principal.SessionID != "" { // §8 Q8 = b — payload-only, never logged (C8)
		payload["session_id"] = principal.SessionID
	}
	body, err := json.Marshal(payload)
	if err != nil { // map[string]any of strings/ints — unreachable in practice
		p.log.Error("pep: decision payload marshal failed", "err", err)
		return
	}
	actx, cancel := context.WithTimeout(ctx, decisionAuditTimeout)
	defer cancel()
	if err := p.cfg.Auditor.RecordDecision(actx, auditcontract.Entry{
		Source:   "gateway.pep",
		Entity:   rt.Permission,
		Action:   action,
		Actor:    principal.Subject,
		CorrID:   contract.RequestID(ctx),
		OpID:     contract.OpID(ctx),
		TenantID: p.cfg.Tenant.ID,
		Region:   p.cfg.Tenant.Region,
		Payload:  body,
	}); err != nil {
		p.log.Error("pep: decision audit failed",
			"request_id", contract.RequestID(ctx), "permission", rt.Permission,
			"action", action, "err", err)
	}
}

// gate is the request path (036c §3.6): tenant ctx → principal → Check.
func (p *pep) gate(rt contract.Route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Tenant context — the PEP is the FIRST production caller of
		//    tenancy.WithTenant (036b §3.3 reserved it; I4: the env pair is the
		//    verified source, never request input).
		ctx := tenancy.WithTenant(r.Context(), p.cfg.Tenant)
		r = r.WithContext(ctx)

		// 2. Principal from the verified carrier (contract/pep.go).
		if p.cfg.Resolver == nil { // authn disabled — logged once at construction
			p.log.Warn("pep: deny (no principal resolver)", "request_id", contract.RequestID(ctx),
				"method", r.Method, "path", r.URL.Path, "permission", rt.Permission)
			p.deny(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		principal, err := p.cfg.Resolver.ResolvePrincipal(r)
		if err != nil {
			p.log.Warn("pep: principal resolution failed", "request_id", contract.RequestID(ctx),
				"method", r.Method, "path", r.URL.Path, "permission", rt.Permission, "err", err)
			p.deny(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		if principal == nil {
			p.deny(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		// 036e §3.5: seed the verified principal for the decision row and the
		// handlers' mutation Actor (036c Q8(a) deferral landing here). 401
		// paths above emit NO rows (§8 Q2(a)).
		ctx = contract.WithPrincipal(ctx, *principal)
		r = r.WithContext(ctx)

		// 3. Check inside the PEP budget (outer belt over the PDP's own timeout).
		if p.cfg.Checker == nil { // no checker registered — logged once at construction
			p.log.Warn("pep: deny (checker unavailable)", "request_id", contract.RequestID(ctx),
				"permission", rt.Permission, "subject", principal.Subject)
			p.decide(ctx, rt, *principal, "authz.decision.deny", "pep_unavailable", 0)
			p.deny(w, http.StatusForbidden, "access_denied")
			return
		}
		cctx, cancel := context.WithTimeout(ctx, p.timeout())
		defer cancel()
		d, cerr := p.cfg.Checker.Check(cctx,
			authzcontract.Principal{Type: "user", ID: principal.Subject},
			rt.Permission,
			authzcontract.Resource{Type: resourceType(rt.Permission)}) // ID = "" (I2, action-only v1)
		if cerr != nil || !d.Allow {
			// Local-only fields (I1): slog carries them; the wire body does not.
			attrs := []any{
				"request_id", contract.RequestID(ctx), "method", r.Method, "path", r.URL.Path,
				"permission", rt.Permission, "subject", principal.Subject,
				"reason", denyReason(cerr, d), "policy_version", d.PolicyVersion,
				"pdp_failure", cerr != nil,
			}
			if cerr != nil { // U5: the fault itself reaches the log line
				attrs = append(attrs, "err", cerr)
			}
			p.log.Warn("pep: deny", attrs...)
			p.decide(ctx, rt, *principal, "authz.decision.deny", denyReason(cerr, d), d.PolicyVersion)
			p.deny(w, http.StatusForbidden, "access_denied")
			return
		}

		// 4. Allow: no log line (noise); handler runs with the tenant ctx.
		allowReason := "granted"
		if d.Reason != "" {
			allowReason = d.Reason
		}
		p.decide(ctx, rt, *principal, "authz.decision.allow", allowReason, d.PolicyVersion)
		rt.Handler.ServeHTTP(w, r)
	})
}

// resourceType is the permission's resource class — the name before its final
// dot ("user.write" ⇒ "user"; the 036a §3.3 resource column). No dot ⇒ the
// whole name (defensive; the §3.8 vocabulary test forbids dot-less actions).
func resourceType(permission string) string {
	if i := strings.LastIndex(permission, "."); i > 0 {
		return permission[:i]
	}
	return permission
}

// denyReason is the slog-only (never on the wire) reason label for a deny:
// a checker error/timeout outranks the decision, else the PDP's own deny
// reason (036b I2: the log carries it) — "not_permitted" only when the PDP
// returned none.
func denyReason(cerr error, d authzcontract.Decision) string {
	if cerr != nil {
		return "pdp_error"
	}
	if d.Reason != "" {
		return d.Reason
	}
	return "not_permitted"
}
