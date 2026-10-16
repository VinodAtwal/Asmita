package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// maxBodyBytes caps the mutation body read for hashing/decoding (1 MiB).
const maxBodyBytes = 1 << 20

// handlerFunc is a mutation core: it runs on the idempotency tx and returns the
// HTTP status, the value to render as the JSON response body, and an optional
// post-commit hook (nil for most handlers). The hook runs only after the tx
// commits — never on the replay or rollback paths — and takes its own context so
// post-commit work (cache invalidation) is not bound to the request ctx
// (018 §5.6). It receives the request for path parameters (via
// gateway/contract.PathVar).
type handlerFunc func(ctx context.Context, r *http.Request, tx pgx.Tx, body []byte) (int, any, func(context.Context), error)

// requestHash is SHA-256 over method \n path \n canonical-json(body); JSON key
// order/whitespace does not change it (012 §3.5).
func requestHash(method, path string, body []byte) string {
	sum := sha256.Sum256([]byte(method + "\n" + path + "\n" + canonicalJSON(body)))
	return hex.EncodeToString(sum[:])
}

func canonicalJSON(body []byte) string {
	if len(bytes.TrimSpace(body)) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return string(body)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return string(body)
	}
	return string(out)
}

// idempotent wraps a mutation core in the claim/replay flow (012 §3.5). It
// reads the body once (for hashing and the handler), requires an
// Idempotency-Key header, claims the (tenant, surface, key) row on the mutation
// tx, and either replays the stored 2xx response or runs the core, finishes the
// row, and commits. Any error rolls the whole tx back (no cache row survives).
func (h *handler) idempotent(surface string, next handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			writeProblem(w, http.StatusBadRequest, codeInvalidRequest, "Idempotency-Key header is required")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			writeProblem(w, http.StatusBadRequest, codeInvalidRequest, "request body is unreadable or too large")
			return
		}
		hash := requestHash(r.Method, r.URL.Path, body)

		tx, err := h.begin(ctx)
		if err != nil {
			h.serverError(w, ctx, err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()

		stored, inserted, err := h.deps.Idem.Claim(ctx, tx, h.cfg.TenantID, h.cfg.Region, surface, key, hash)
		if err != nil {
			h.serverError(w, ctx, err)
			return
		}
		if !inserted {
			if stored.RequestHash != hash {
				writeProblem(w, http.StatusConflict, codeKeyReuse,
					"Idempotency-Key was already used with a different request body")
				return
			}
			if stored.ResponseStatus < 200 || stored.ResponseStatus >= 300 {
				h.deps.Log.Error("directory admin: cached idempotency response is not 2xx",
					"surface", surface, "status", stored.ResponseStatus)
				writeProblem(w, http.StatusInternalServerError, codeInternal, "internal error")
				return
			}
			_ = tx.Rollback(ctx)
			writeRawJSON(w, stored.ResponseStatus, stored.ResponseBody)
			return
		}

		status, resp, post, err := next(ctx, r, tx, body)
		if err != nil {
			h.writeErr(w, ctx, err)
			return
		}
		raw, err := json.Marshal(resp)
		if err != nil {
			h.serverError(w, ctx, err)
			return
		}
		if err := h.deps.Idem.Finish(ctx, tx, h.cfg.TenantID, surface, key, status, raw); err != nil {
			h.serverError(w, ctx, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			h.serverError(w, ctx, err)
			return
		}
		// Post-commit only: a replayed request returns early above (the original
		// commit already ran its hook); a rolled-back tx never reaches here.
		if post != nil {
			post(ctx)
		}
		writeRawJSON(w, status, raw)
	})
}
