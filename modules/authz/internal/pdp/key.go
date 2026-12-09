package pdp

import (
	"encoding/json"
	"strconv"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authz/contract"
)

// buildKey is the SD7 cache key (036b §3.7, verbatim): an unambiguous JSON
// array of strings — deterministic order, no delimiter-collision with
// arbitrary Resource.ID values. A policy_version bump changes the version
// element, so every prior key is unreachable (never scanned) and ages out by
// TTL only if re-read.
func buildKey(version int64, t tenancy.Tenant, p contract.Principal, action string, r contract.Resource) []byte {
	key, _ := json.Marshal([]string{"authz.dec", strconv.FormatInt(version, 10),
		t.ID, p.Type, p.ID, action, r.Type, r.ID})
	return key
}

// encodeDecision is the cache value: JSON-encoded Decision — opaque bytes to
// libs/cache (callers own serialisation, cache.go doc).
func encodeDecision(d contract.Decision) []byte {
	b, _ := json.Marshal(d)
	return b
}

// decodeDecision parses a cache value; any failure ⇒ miss (never fail a
// check on a corrupt entry).
func decodeDecision(b []byte) (contract.Decision, bool) {
	var d contract.Decision
	if err := json.Unmarshal(b, &d); err != nil {
		return contract.Decision{}, false
	}
	return d, true
}
