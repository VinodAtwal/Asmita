package ids

import "github.com/google/uuid"

// New mints a UUIDv7 (ordered, RFC 9562) string, the server operation id.
func New() (string, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// Valid reports whether s is an acceptable correlation id: 1..128 printable
// ASCII (0x21..0x7e). Same predicate D004 applied to inbound X-Request-ID.
func Valid(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}
