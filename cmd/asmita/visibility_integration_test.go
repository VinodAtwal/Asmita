//go:build integration

package main

// 036d §4 I1–I7 — attribute-level visibility (M3.4). Everything runs the REAL
// composition: gateway router → testPEP (principal testPEPSubject) → the
// directory admin API → Postgres, with the §3.5 DecisionAuditor injected
// (redactionAudit) so the user.read trail is assertable. The Done-when is I1's
// paired differential on ONE stored user: the admin path shows attr_admin only
// (self/none names AND values byte-grep-proven absent), the self-service
// account shows attr_self only — unauthorized redacted, authorized sees it,
// both directions.
//
// Subtests run in state-machine order rather than table order — I3 needs the
// PRE-schema state (it runs before I1 publishes) and I5 republishes the
// schema (so it runs last) — every §4 assertion is present, labelled by I#.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/VinodAtwal/Asmita/modules/authn"
)

// visEnv is centreEnv's production-posture shape (real login flows + directory
// admin API) plus the 036d §3.5 redaction-audit seam.
func visEnv(t *testing.T) *oidcEnv {
	t.Helper()
	return newOIDCEnvOpts(t, oidcEnvOpts{
		wireConfig: true, loginStub: false, admin: true, redactionAudit: true,
	})
}

// visJSON drives an admin JSON mutation with an Idempotency-Key (required by
// the idempotent wrapper — idempotency.go:32); key "" mints a fresh one.
func (e *oidcEnv) visJSON(t *testing.T, method, path, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	if key == "" {
		key = uuid.NewString()
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "id.test"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

// visGet drives an admin JSON read (reads are plain handlers — no key).
func (e *oidcEnv) visGet(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(http.MethodGet, path, nil, nil)
}

// visRead is one user.read audit row (036d §3.5).
type visRead struct {
	Actor, Outcome, CorrID, Payload string
}

// visReads returns every user.read row for one subject, oldest first. The
// owner pool reads audit: the audit schema grants no SELECT to the request
// roles (025 §5), the same read path 036e's proofs use.
func (e *oidcEnv) visReads(t *testing.T, subject string) []visRead {
	t.Helper()
	rows, err := e.owner.Query(context.Background(), `
		SELECT actor, outcome, corr_id, payload::text
		FROM audit.audit_log
		WHERE tenant_id = $1 AND action = 'user.read' AND subject = $2
		ORDER BY occurred_at, id`, e.tenantID, subject)
	require.NoError(t, err, "query user.read rows")
	defer rows.Close()
	out := []visRead{}
	for rows.Next() {
		var r visRead
		require.NoError(t, rows.Scan(&r.Actor, &r.Outcome, &r.CorrID, &r.Payload))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

// requireRedacted asserts a user response renders ONLY the admin-readable key:
// the self/none names and every canary value are byte-grep-proven absent.
func requireRedacted(t *testing.T, body, adminKey string) {
	t.Helper()
	require.Contains(t, body, adminKey, "admin-readable key must render: %s", body)
	for _, secret := range []string{"attr_self", "attr_none", "-self-canary", "-none-canary"} {
		require.NotContains(t, body, secret, "withheld %q leaked: %s", secret, body)
	}
}

// visKeys returns a map's keys sorted (structural comparison for I7).
func visKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestAttributeVisibility(t *testing.T) {
	e := visEnv(t)
	seedID := authn.SeedSubject
	var u1, u2 string

	// I3 — deny-closed BEFORE any schema is published: bags render {} (never
	// null), core columns present, and empty bags withhold nothing → no
	// user.read row.
	t.Run("I3 no-schema deny-closed", func(t *testing.T) {
		rec := e.visGet(t, "/admin/v1/users/"+seedID)
		require.Equal(t, http.StatusOK, rec.Code, "seed GET: %s", rec.Body.String())
		var m map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &m))
		require.Len(t, m, 8, "contract.User keys: %v", m)
		require.Equal(t, map[string]any{}, m["user_metadata"], "no schema → {} not null")
		require.Equal(t, map[string]any{}, m["app_metadata"], "no schema → {} not null")
		for _, k := range []string{"id", "email", "name", "status", "created_at", "updated_at"} {
			require.Contains(t, m, k, "core column %s must pass through", k)
		}
		require.Empty(t, e.visReads(t, seedID), "empty bags withhold nothing → no row")
	})

	// v1: one admin-, one self-, one none-readable key (all user_metadata).
	e.publishSchema(t, `{"attributes":[
		{"name":"attr_admin","bag":"user_metadata","kind":"string","readable_by":"admin"},
		{"name":"attr_self","bag":"user_metadata","kind":"string","readable_by":"self"},
		{"name":"attr_none","bag":"user_metadata","kind":"string","readable_by":"none"}]}`)

	// I1 — the paired differential (the M3.4 Done when): ONE stored user, both
	// directions. Setup stores all three keys on the seed user via the admin
	// write path (which has no writable_by check — pinned by I5).
	t.Run("I1 paired differential", func(t *testing.T) {
		patch := e.visJSON(t, http.MethodPatch, "/admin/v1/users/"+seedID,
			`{"user_metadata":{"attr_admin":"seed-admin-canary","attr_self":"seed-self-canary","attr_none":"seed-none-canary"}}`, "")
		require.Equal(t, http.StatusOK, patch.Code, "seed PATCH: %s", patch.Body.String())
		// The mutation response is redacted exactly like a GET (I4).
		requireRedacted(t, patch.Body.String(), `"attr_admin":"seed-admin-canary"`)

		// Direction 1 — UNAUTHORIZED for self/none (the admin path): attr_admin
		// only; the self/none names and values appear nowhere in the body.
		rec := e.visGet(t, "/admin/v1/users/"+seedID)
		require.Equal(t, http.StatusOK, rec.Code, "seed GET: %s", rec.Body.String())
		requireRedacted(t, rec.Body.String(), `"attr_admin":"seed-admin-canary"`)

		// Direction 2 — AUTHORIZED (self-service, real login session): the
		// same stored user shows attr_self only, never attr_admin/attr_none.
		cookie := accountSession(t, e)
		prof := e.do(http.MethodGet, accountURL(e, "/account/profile"), cookie, nil)
		require.Equal(t, http.StatusOK, prof.Code, "profile: %s", prof.Body.String())
		body := prof.Body.String()
		require.Contains(t, body, "seed-self-canary", "authorized self path must see attr_self")
		for _, leak := range []string{"seed-admin-canary", "seed-none-canary", "attr_admin", "attr_none"} {
			require.NotContains(t, body, leak, "self path must not render %q: %s", leak, body)
		}
	})

	// I4 — mutation responses redact identically to GET, and an idempotent
	// replay returns the SAME redacted body (no re-render, no re-audit).
	t.Run("I4 mutation responses", func(t *testing.T) {
		body := `{"email":"vis-u1-` + uuid.NewString()[:8] + `@example.com","name":"Vis U1","password":"` +
			itStrongPassword + `","user_metadata":{"attr_admin":"u1-admin-canary","attr_self":"u1-self-canary","attr_none":"u1-none-canary"}}`
		rec := e.visJSON(t, http.MethodPost, "/admin/v1/users", body, "vis-u1-key")
		require.Equal(t, http.StatusCreated, rec.Code, "create: %s", rec.Body.String())
		var created map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
		u1, _ = created["id"].(string)
		require.NotEmpty(t, u1, "create response must carry the id: %s", rec.Body.String())
		requireRedacted(t, rec.Body.String(), `"attr_admin":"u1-admin-canary"`)

		replay := e.visJSON(t, http.MethodPost, "/admin/v1/users", body, "vis-u1-key")
		require.Equal(t, http.StatusCreated, replay.Code, "replay: %s", replay.Body.String())
		require.Equal(t, rec.Body.String(), replay.Body.String(),
			"idempotent replay must return the byte-identical redacted body")

		// DELETE redacts too — a throwaway subject so I1/I6's survive.
		u4Body := `{"email":"vis-u4-` + uuid.NewString()[:8] + `@example.com","name":"Vis U4","password":"` +
			itStrongPassword + `","user_metadata":{"attr_admin":"u4-admin-canary","attr_self":"u4-self-canary","attr_none":"u4-none-canary"}}`
		rec4 := e.visJSON(t, http.MethodPost, "/admin/v1/users", u4Body, "")
		require.Equal(t, http.StatusCreated, rec4.Code, "create u4: %s", rec4.Body.String())
		var c4 map[string]any
		require.NoError(t, json.Unmarshal(rec4.Body.Bytes(), &c4))
		u4, _ := c4["id"].(string)
		require.NotEmpty(t, u4)
		del := e.visJSON(t, http.MethodDelete, "/admin/v1/users/"+u4, "", "")
		require.Equal(t, http.StatusOK, del.Code, "delete: %s", del.Body.String())
		requireRedacted(t, del.Body.String(), `"attr_admin":"u4-admin-canary"`)
	})

	// I6 — the redaction audit (Q2(a)): one user.read row per rendered user
	// WITH a withheld key, +0 otherwise; Denied outcome, names-only payload,
	// the resolved principal as actor, correlation carried, no values.
	t.Run("I6 redaction audit", func(t *testing.T) {
		// The seed user: PATCH +1, admin GET +1 (I1) — and the self-service
		// profile wrote NOTHING (+0: only the admin API audits).
		require.Len(t, e.visReads(t, seedID), 2,
			"PATCH +1, admin GET +1, self-service profile +0")

		// u1's create fired the post-commit hook exactly once; I4's replay
		// added nothing (+0).
		rows := e.visReads(t, u1)
		require.Len(t, rows, 1, "create +1, idempotent replay +0")
		r := rows[0]
		require.Equal(t, testPEPSubject, r.Actor, "actor = the resolved principal's subject")
		require.Equal(t, "denied", r.Outcome, "S1 override: the row's evidence is the withholding")
		require.NotEmpty(t, r.CorrID, "gateway correlation carried on the row")
		// The payload column is jsonb (re-spaced on storage), so decode it
		// rather than substring-match: resource type/id, the Denied override
		// and the withheld NAMES (sorted, never values).
		var payload map[string]any
		require.NoError(t, json.Unmarshal([]byte(r.Payload), &payload), "payload: %s", r.Payload)
		require.Equal(t, "user", payload["resource_type"])
		require.Equal(t, u1, payload["resource_id"])
		require.Equal(t, "denied", payload["outcome"])
		require.Equal(t, []any{"attr_none", "attr_self"}, payload["withheld"],
			"names only, sorted: %s", r.Payload)
		for _, canary := range []string{"u1-admin-canary", "u1-self-canary", "u1-none-canary"} {
			require.NotContains(t, r.Payload, canary, "payload must never carry values: %s", r.Payload)
		}

		// Admin GET → +1 (inline — the row exists before the response returns).
		before := len(e.visReads(t, u1))
		got := e.visGet(t, "/admin/v1/users/"+u1)
		require.Equal(t, http.StatusOK, got.Code, "u1 GET: %s", got.Body.String())
		requireRedacted(t, got.Body.String(), `"attr_admin":"u1-admin-canary"`)
		require.Len(t, e.visReads(t, u1), before+1, "admin GET of a withheld user +1")

		// A user with NOTHING withheld → +0 on create AND on GET.
		u2Body := `{"email":"vis-u2-` + uuid.NewString()[:8] + `@example.com","name":"Vis U2","password":"` +
			itStrongPassword + `","user_metadata":{"attr_admin":"u2-admin-canary"}}`
		rec2 := e.visJSON(t, http.MethodPost, "/admin/v1/users", u2Body, "")
		require.Equal(t, http.StatusCreated, rec2.Code, "create u2: %s", rec2.Body.String())
		var c2 map[string]any
		require.NoError(t, json.Unmarshal(rec2.Body.Bytes(), &c2))
		u2, _ = c2["id"].(string)
		require.NotEmpty(t, u2)
		require.Empty(t, e.visReads(t, u2), "create with no withheld key writes no row (+0)")
		g2 := e.visGet(t, "/admin/v1/users/"+u2)
		require.Equal(t, http.StatusOK, g2.Code, "u2 GET: %s", g2.Body.String())
		require.Empty(t, e.visReads(t, u2), "GET with no withheld key writes no row (+0)")
	})

	// I2 — the list applies the rule to EVERY row of a mixed page (each row
	// stores a different key set; all render only admin-readable keys).
	t.Run("I2 list projection", func(t *testing.T) {
		rec := e.visGet(t, "/admin/v1/users")
		require.Equal(t, http.StatusOK, rec.Code, "list: %s", rec.Body.String())
		var page struct {
			Items []map[string]any `json:"items"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
		require.GreaterOrEqual(t, len(page.Items), 3, "mixed page needs seed + u1 + u2")
		for _, item := range page.Items {
			meta, ok := item["user_metadata"].(map[string]any)
			require.True(t, ok, "user_metadata must render an object, never null: %v", item)
			for k := range meta {
				require.Equal(t, "attr_admin", k, "row rendered a non-admin key: %v", meta)
			}
		}
		for _, secret := range []string{
			"attr_self", "attr_none",
			"seed-self-canary", "seed-none-canary",
			"u1-self-canary", "u1-none-canary",
			"u4-self-canary", "u4-none-canary",
		} {
			require.NotContains(t, rec.Body.String(), secret, "list leaked %q", secret)
		}
	})

	// I7 — existence-signal probe: a response WITH withheld keys is
	// structurally indistinguishable from one without — same top-level keys,
	// same rendered metadata shape, no nulls/counts/ordering tells.
	t.Run("I7 no existence signal", func(t *testing.T) {
		withheldRec := e.visGet(t, "/admin/v1/users/"+seedID) // stores 3, renders 1
		require.Equal(t, http.StatusOK, withheldRec.Code, "%s", withheldRec.Body.String())
		cleanRec := e.visGet(t, "/admin/v1/users/"+u2) // stores 1, renders 1
		require.Equal(t, http.StatusOK, cleanRec.Code, "%s", cleanRec.Body.String())
		withheld, clean := withheldRec.Body.String(), cleanRec.Body.String()

		var a, b map[string]any
		require.NoError(t, json.Unmarshal([]byte(withheld), &a))
		require.NoError(t, json.Unmarshal([]byte(clean), &b))
		require.Equal(t, visKeys(a), visKeys(b), "top-level key sets must match")
		am, _ := a["user_metadata"].(map[string]any)
		bm, _ := b["user_metadata"].(map[string]any)
		require.Equal(t, []string{"attr_admin"}, visKeys(am),
			"withheld response renders exactly the admin key")
		require.Equal(t, []string{"attr_admin"}, visKeys(bm),
			"clean response renders exactly the admin key")
		for _, tell := range []string{"null", "_set", "withheld", `"count"`} {
			require.NotContains(t, withheld, tell, "existence tell %q in withheld body", tell)
			require.NotContains(t, clean, tell, "existence tell %q in clean body", tell)
		}
	})

	// I5 — write-path probe (pins TODAY's behaviour; the writable_by gap is
	// §8 Q4's recorded follow-up): the admin PATCH runs NO writable_by check,
	// so writing a self-writable AND a none-writable attribute succeeds — and
	// both the response and the subsequent GET redact them (readable_by
	// defaults to writable_by). Runs LAST: it republishes the schema.
	t.Run("I5 writable_by gap pinned", func(t *testing.T) {
		e.publishSchema(t, `{"attributes":[
			{"name":"w_self","bag":"user_metadata","kind":"string","writable_by":"self"},
			{"name":"w_none","bag":"user_metadata","kind":"string","writable_by":"none"}]}`)
		rec := e.visJSON(t, http.MethodPatch, "/admin/v1/users/"+u2,
			`{"user_metadata":{"w_self":"probe-self","w_none":"probe-none"}}`, "")
		require.Equal(t, http.StatusOK, rec.Code,
			"admin path has no writable_by check (pinned, §8 Q4): %s", rec.Body.String())
		for _, s := range []string{"w_self", "w_none", "probe-self", "probe-none"} {
			require.NotContains(t, rec.Body.String(), s,
				"PATCH response must redact %q: %s", s, rec.Body.String())
		}
		got := e.visGet(t, "/admin/v1/users/"+u2)
		require.Equal(t, http.StatusOK, got.Code, "%s", got.Body.String())
		for _, s := range []string{"w_self", "w_none", "probe-self", "probe-none"} {
			require.NotContains(t, got.Body.String(), s,
				"GET must redact %q: %s", s, got.Body.String())
		}
	})
}
