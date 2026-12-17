package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	auditcontract "github.com/VinodAtwal/Asmita/modules/audit/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/contract"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/attributeschema"
	"github.com/VinodAtwal/Asmita/modules/directory/internal/store"
	gwycontract "github.com/VinodAtwal/Asmita/modules/gateway/contract"
	"github.com/jackc/pgx/v5"
)

// decisionAuditTimeout is the outer bound for ONE redaction-audit insert
// (036d §3.5; mirrors the gateway's 036e §3.4 value — that const is
// unexported, so directory declares its own).
const decisionAuditTimeout = 100 * time.Millisecond

// projection is the compiled admin-read visibility rule (036d §3.1): the
// declared attribute names an admin API response may render, per bag.
type projection struct {
	userMeta map[string]struct{}
	appMeta  map[string]struct{}
}

// adminProjection compiles the tenant's active schema ONCE per request (the
// list endpoint must not compile per row). Returns (nil, nil) when no schema
// has been published yet — the deny-closed empty projection (§3.1 rule 5, the
// self-path carve-out). A read or compile fault returns (nil, err): callers
// propagate it (500) — a fault withholds by failing, never by exposing.
func (h *handler) adminProjection(ctx context.Context, tx pgx.Tx) (*projection, error) {
	row, ok, err := h.deps.Schema.GetActiveTx(ctx, tx, h.cfg.TenantID)
	if err != nil {
		return nil, fmt.Errorf("directory: read active schema: %w", err)
	}
	if !ok { // no schema published — deny-closed empty bags
		return nil, nil
	}
	schema, _, err := attributeschema.Compile(row.Spec, h.deps.Log)
	if err != nil {
		return nil, fmt.Errorf("directory: compile active schema: %w", err)
	}
	return newProjection(schema), nil
}

// newProjection is the pure half of adminProjection (036d §3.2): the compiled
// schema → the admin-readable name sets, split out so T1 can prove the matrix
// without a database.
func newProjection(schema *attributeschema.Schema) *projection {
	p := &projection{
		userMeta: make(map[string]struct{}),
		appMeta:  make(map[string]struct{}),
	}
	for _, a := range schema.Attributes {
		if a.ReadableBy != attributeschema.PrincipalAdmin {
			continue // self / none never render on the admin path (036d Q1(a))
		}
		if a.Bag == attributeschema.BagUserMetadata {
			p.userMeta[a.Name] = struct{}{}
		} else {
			p.appMeta[a.Name] = struct{}{}
		}
	}
	return p
}

// filterBag keeps only the allowed keys of one stored bag, recording every
// dropped key into withheld. Empty/nil allowed ⇒ `{}` (everything withheld);
// nil/empty/unparseable input ⇒ `{}` with nothing enumerable to report (a NULL
// column scans to a nil json.RawMessage and has no keys to report — belt; a
// jsonb column is valid by construction). A Go map marshals with sorted keys,
// so the output is deterministic and byte-stable across renders.
func filterBag(raw json.RawMessage, allowed map[string]struct{}, withheld map[string]struct{}) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	var bag map[string]json.RawMessage
	if err := json.Unmarshal(raw, &bag); err != nil || bag == nil {
		return json.RawMessage(`{}`) // deny-closed: unparseable renders empty
	}
	kept := make(map[string]json.RawMessage, len(bag))
	for k, v := range bag {
		if _, ok := allowed[k]; ok {
			kept[k] = v
			continue
		}
		withheld[k] = struct{}{}
	}
	out, err := json.Marshal(kept)
	if err != nil { // map of RawMessage — unreachable in practice
		return json.RawMessage(`{}`)
	}
	return out
}

// apply filters u's bags onto the projection and reports the withheld
// attribute names (sorted, deduped across bags; nil when nothing was withheld
// — that nil IS the redaction-audit trigger, 036d §3.5). Core columns pass
// through. A nil projection (no active schema) renders both bags empty (§3.1
// rule 5). apply takes and returns a store.UserRow VALUE: the filtered bags
// never flow back into any store call (the idempotency wrapper stores the
// marshalled response bytes, not the row — idempotency.go:82-87; replay
// :65-74).
func (p *projection) apply(u store.UserRow) (store.UserRow, []string) {
	var userAllowed, appAllowed map[string]struct{}
	if p != nil {
		userAllowed, appAllowed = p.userMeta, p.appMeta
	}
	withheld := map[string]struct{}{}
	u.UserMetadata = filterBag(u.UserMetadata, userAllowed, withheld)
	u.AppMetadata = filterBag(u.AppMetadata, appAllowed, withheld)
	if len(withheld) == 0 {
		return u, nil
	}
	names := make([]string, 0, len(withheld))
	for n := range withheld {
		names = append(names, n)
	}
	sort.Strings(names)
	return u, names
}

// renderUserDeferred is the one call every userDTO site makes (036d §3.3):
// project the row for the response, then the pure DTO — and hand the redaction
// audit back as a post-commit hook (nil when nothing was withheld or
// Deps.Decider is nil). Mutation cores return it as handlerFunc's third result
// so it fires only after tx.Commit succeeds (idempotency.go:91-99): a
// rolled-back or failed mutation never leaves an orphan user.read row naming a
// user that was never written.
func (h *handler) renderUserDeferred(proj *projection, u store.UserRow) (contract.User, func(context.Context)) {
	row, withheld := proj.apply(u)
	if len(withheld) == 0 || h.deps.Decider == nil {
		return userDTO(row), nil
	}
	return userDTO(row), func(ctx context.Context) { h.auditRedaction(ctx, row, withheld) }
}

// renderUser = renderUserDeferred + INLINE fire, for READ handlers (getUser,
// listUsers): their tx never commits (defer tx.Rollback), so the audit fires
// here, self-contained (RecordDecision opens its own connection — 036e §3.1).
func (h *handler) renderUser(ctx context.Context, proj *projection, u store.UserRow) contract.User {
	body, post := h.renderUserDeferred(proj, u)
	if post != nil {
		post(ctx)
	}
	return body
}

// auditRedaction records one user.read row when anything was withheld.
// No-op when withheld is nil or Deps.Decider is nil. Bounded insert, log and
// continue on failure (036e §3.4 posture): evidence, never an availability
// lever. payload.outcome is the S1 override — the row's evidence is the
// withholding, so it surfaces under Denied; withheld carries names only (C8).
func (h *handler) auditRedaction(ctx context.Context, row store.UserRow, withheld []string) {
	if len(withheld) == 0 || h.deps.Decider == nil {
		return
	}
	actor := "admin" // ungated/test paths keep the literal
	if p, ok := gwycontract.PrincipalFrom(ctx); ok && p.Subject != "" {
		actor = p.Subject
	}
	payload, err := json.Marshal(map[string]any{
		"resource_type": "user",
		"resource_id":   row.ID.String(),
		"outcome":       "denied",
		"withheld":      withheld,
	})
	if err != nil {
		return // unreachable for strings/[]string — belt
	}
	actx, cancel := context.WithTimeout(ctx, decisionAuditTimeout)
	defer cancel()
	if err := h.deps.Decider.RecordDecision(actx, auditcontract.Entry{
		Source: "directory.httpapi", Entity: row.ID.String(), Action: "user.read",
		Actor: actor, CorrID: gwycontract.RequestID(ctx), OpID: gwycontract.OpID(ctx),
		TenantID: h.cfg.TenantID, Region: h.cfg.Region, Payload: payload,
	}); err != nil {
		h.deps.Log.Error("directory: redaction audit failed",
			"corr_id", gwycontract.RequestID(ctx), "err", err)
	}
}
