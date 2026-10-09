// Package hasher implements the shipped password KDFs behind the spi
// PasswordHasher seam (D011 §3.3): argon2id (default), scrypt, pbkdf2-sha256.
// Every hash is a self-describing PHC string, so verification reads the
// algorithm + cost params from the stored string and a registry default change
// never orphans existing rows.
package hasher

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
)

// keyLen is the derived-key length in bytes for every shipped KDF (32).
const keyLen = 32

func encodeB64(b []byte) string { return base64.RawStdEncoding.EncodeToString(b) }

func decodeB64(s string) ([]byte, error) {
	b, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("hasher: base64: %w", err)
	}
	return b, nil
}

// splitPHC splits encoded on '$' and requires exactly parts fields with a
// leading empty segment (a well-formed PHC string starts with '$').
func splitPHC(encoded string, parts int) ([]string, error) {
	fields := strings.Split(encoded, "$")
	if len(fields) != parts || fields[0] != "" {
		return nil, fmt.Errorf("hasher: malformed PHC string: want %d $-parts", parts)
	}
	return fields, nil
}

// Algorithm returns the PHC algorithm identifier (the token after the leading
// '$') so a consumer can demux verification to the named spi hasher before
// parsing the rest of the string (D011 §3.3).
func Algorithm(encoded string) (string, error) {
	fields := strings.SplitN(encoded, "$", 3)
	if len(fields) < 2 || fields[0] != "" || fields[1] == "" {
		return "", fmt.Errorf("hasher: malformed PHC string: missing algorithm")
	}
	return fields[1], nil
}

// paramValue extracts the value of "key=" from a single PHC param field.
func paramValue(field, key string) (string, error) {
	prefix := key + "="
	if !strings.HasPrefix(field, prefix) {
		return "", fmt.Errorf("hasher: param %q does not start with %q", field, prefix)
	}
	return strings.TrimPrefix(field, prefix), nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("hasher: read random: %w", err)
	}
	return b, nil
}

// constantTimeEqual compares two derived keys in constant time (length-safe).
func constantTimeEqual(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}
