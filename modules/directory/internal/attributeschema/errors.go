package attributeschema

import (
	"errors"
	"fmt"
)

// ErrCompileDrift blocks validation when the stored compiled_hash no longer
// matches the semantic rule set this codebase compiles from the active spec
// (010 §3.3, F3). Validator semantics changed => the tenant must re-publish to
// adopt them; deny-closed until then.
var ErrCompileDrift = errors.New("attribute schema: compiled_hash mismatch — validator semantics changed; re-publish to adopt")

// ErrStaleSpec is returned by VerifyIntegrity when canonicalize(spec) does not
// match the stored spec_hash (010 §3.3): the stored document was tampered or a
// stale write slipped in.
var ErrStaleSpec = errors.New("attribute schema: spec_hash mismatch — spec does not match the published document")

// Error is a path-tagged validation error (010 §3.4): it names the affected
// bag, the attribute ("" = bag-wide), and the failed rule — never the offending
// value (§5: directory never logs attribute values).
type Error struct {
	Bag     string
	Attr    string
	Rule    string
	Message string
}

func (e *Error) Error() string {
	if e.Attr == "" {
		return fmt.Sprintf("%s:%s", e.Bag, e.Message)
	}
	return fmt.Sprintf("%s:%s %s", e.Bag, e.Attr, e.Message)
}
