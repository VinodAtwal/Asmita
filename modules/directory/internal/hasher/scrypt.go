package hasher

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"golang.org/x/crypto/scrypt"
)

// ScryptName is the PHC algorithm identifier and registry name for scrypt.
const ScryptName = "scrypt"

type scryptHasher struct {
	n, r, p int
}

// NewScrypt builds a scrypt hasher with the given cost params. HashPassword
// emits "$scrypt$N=<n>,r=<r>,p=<p>$salt$key"; VerifyPassword reads those params
// back from the encoded string.
func NewScrypt(n, r, p int) spi.PasswordHasher {
	return &scryptHasher{n: n, r: r, p: p}
}

func (s *scryptHasher) HashPassword(password []byte) (string, error) {
	salt, err := randomBytes(16)
	if err != nil {
		return "", err
	}
	key, err := scrypt.Key(password, salt, s.n, s.r, s.p, keyLen)
	if err != nil {
		return "", fmt.Errorf("hasher: scrypt: %w", err)
	}
	return fmt.Sprintf("$%s$N=%d,r=%d,p=%d$%s$%s", ScryptName, s.n, s.r, s.p, encodeB64(salt), encodeB64(key)), nil
}

func (s *scryptHasher) VerifyPassword(encoded string, password []byte) (bool, error) {
	fields, err := splitPHC(encoded, 5)
	if err != nil {
		return false, err
	}
	if fields[1] != ScryptName {
		return false, fmt.Errorf("hasher: not scrypt: %q", fields[1])
	}
	n, r, p, err := parseScryptParams(fields[2])
	if err != nil {
		return false, err
	}
	salt, err := decodeB64(fields[3])
	if err != nil {
		return false, err
	}
	want, err := decodeB64(fields[4])
	if err != nil {
		return false, err
	}
	got, err := scrypt.Key(password, salt, n, r, p, len(want))
	if err != nil {
		return false, fmt.Errorf("hasher: scrypt: %w", err)
	}
	return constantTimeEqual(got, want), nil
}

func parseScryptParams(field string) (int, int, int, error) {
	parts := strings.Split(field, ",")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("hasher: malformed scrypt params %q", field)
	}
	ns, err := paramValue(parts[0], "N")
	if err != nil {
		return 0, 0, 0, err
	}
	rs, err := paramValue(parts[1], "r")
	if err != nil {
		return 0, 0, 0, err
	}
	ps, err := paramValue(parts[2], "p")
	if err != nil {
		return 0, 0, 0, err
	}
	n, err := strconv.Atoi(ns)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hasher: scrypt N: %w", err)
	}
	r, err := strconv.Atoi(rs)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hasher: scrypt r: %w", err)
	}
	p, err := strconv.Atoi(ps)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hasher: scrypt p: %w", err)
	}
	if n <= 1 || r <= 0 || p <= 0 {
		return 0, 0, 0, fmt.Errorf("hasher: scrypt params out of range")
	}
	return n, r, p, nil
}
