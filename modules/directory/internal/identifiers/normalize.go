package identifiers

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/secure/precis"
	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/unicode/rangetable"
)

// Username code-point bounds (D011 §8 Q6): min 3, max 64, no charset allow-list.
const (
	usernameMin = 3
	usernameMax = 64
)

// maxBytes is the DB text bound; a >255-byte identifier is rejected before the
// code-point cap can fire (e.g. 64 emoji = 256 bytes trips this first).
const maxBytes = 255

// e164 matches the E.164 shape required for phone identifiers.
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// disallowedIdentifierRunes is the explicit set of rune categories the profile
// rejects beyond the FreeformClass default (kratos-identical recipe).
var disallowedIdentifierRunes = rangetable.Merge(
	unicode.Bidi_Control,                       // directional overrides that can spoof display order
	unicode.Other_Default_Ignorable_Code_Point, // invisible code points (e.g. ZWJ)
	unicode.Other,                              // control/format/surrogate/private-use/unassigned
	unicode.Noncharacter_Code_Point,            // permanently reserved code points (e.g. U+FFFE)
)

// identifierProfile is PRECIS FreeformClass: width-fold, lowercase, NFKC, bidi
// screening, disallow-empty + the rune-category screen above (D011 §3.5).
var identifierProfile = precis.NewFreeform(
	precis.FoldWidth,
	precis.LowerCase(),
	precis.DisallowEmpty,
	precis.BidiRule,
	precis.Norm(norm.NFKC),
	precis.Disallow(runes.In(disallowedIdentifierRunes)),
)

// baseNormalize applies trim + the shared PRECIS profile and the byte bound.
// Error precedence (first to fire): PRECIS failure → empty-after-trim →
// >255 bytes.
func baseNormalize(raw string) (string, error) {
	out, err := identifierProfile.String(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidIdentifier, err)
	}
	if out == "" {
		return "", ErrInvalidIdentifier
	}
	if len(out) > maxBytes {
		return "", ErrTooLong
	}
	return out, nil
}

// NormalizeIdentifier returns the canonical lookup form for a raw identifier.
func NormalizeIdentifier(typ, raw string) (string, error) {
	switch typ {
	case "username":
		return NormalizeUsername(raw)
	case "email":
		return NormalizeEmail(raw)
	case "phone":
		return NormalizePhone(raw)
	default:
		return "", fmt.Errorf("%w: unknown type %q", ErrInvalidIdentifier, typ)
	}
}

// NormalizeUsername normalizes a username (PRECIS form, then 3–64 code points).
func NormalizeUsername(raw string) (string, error) {
	out, err := baseNormalize(raw)
	if err != nil {
		return "", err
	}
	n := utf8.RuneCountInString(out)
	if n < usernameMin {
		return "", ErrTooShort
	}
	if n > usernameMax {
		return "", ErrTooLong
	}
	return out, nil
}

// NormalizeEmail normalizes an email as an addr-spec only: a display name or
// any surrounding form is rejected (no whitespace/display form).
func NormalizeEmail(raw string) (string, error) {
	out, err := baseNormalize(raw)
	if err != nil {
		return "", err
	}
	addr, err := mail.ParseAddress(out)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidIdentifier, err)
	}
	if addr.Name != "" || addr.Address != out {
		return "", fmt.Errorf("%w: email must be an addr-spec without display form", ErrInvalidIdentifier)
	}
	return out, nil
}

// NormalizePhone normalizes a phone as E.164 (^\+[1-9][0-9]{6,14}$).
func NormalizePhone(raw string) (string, error) {
	out, err := baseNormalize(raw)
	if err != nil {
		return "", err
	}
	if !e164.MatchString(out) {
		return "", fmt.Errorf("%w: phone must be E.164", ErrInvalidIdentifier)
	}
	return out, nil
}
