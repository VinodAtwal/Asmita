package contract

import "context"

// Request context accessors for the gateway-owned correlation ids (D004/D005).
// The gateway middleware seeds both via WithRequestIDs; downstream module
// handlers (e.g. modules/audit) read the effective ids through these accessors.
// Consumers must never derive identity from ctx ids (forgeable by a caller
// that controls its own context); they are trace linkage only, pre-M4.
//
//   - RequestID = the propagated correlation id (request_id): an inbound
//     validated X-Request-ID, or the minted op-id when none/illegible.
//   - OpID = the minted UUIDv7 operation id for this request.
type requestIDs struct {
	corrID string
	opID   string
}

type requestIDKey struct{}

func WithRequestIDs(ctx context.Context, corrID, opID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestIDs{corrID: corrID, opID: opID})
}

func RequestID(ctx context.Context) string {
	ids, _ := ctx.Value(requestIDKey{}).(requestIDs)
	return ids.corrID
}

func OpID(ctx context.Context) string {
	ids, _ := ctx.Value(requestIDKey{}).(requestIDs)
	return ids.opID
}
