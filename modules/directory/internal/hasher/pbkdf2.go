package hasher

import (
	"crypto/sha256"
	"fmt"
	"strconv"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"golang.org/x/crypto/pbkdf2"
)

// PBKDF2SHA256Name is the PHC algorithm identifier and registry name for
// PBKDF2-HMAC-SHA-256 (NIST SP 800-132 FIPS-friendly path).
const PBKDF2SHA256Name = "pbkdf2-sha256"

type pbkdf2SHA256Hasher struct {
	iterations int
}

// NewPBKDF2SHA256 builds a PBKDF2-HMAC-SHA-256 hasher. HashPassword emits
// "$pbkdf2-sha256$i=<iterations>$salt$key"; VerifyPassword reads the iteration
// count back from the encoded string.
func NewPBKDF2SHA256(iterations int) spi.PasswordHasher {
	return &pbkdf2SHA256Hasher{iterations: iterations}
}

func (h *pbkdf2SHA256Hasher) HashPassword(password []byte) (string, error) {
	salt, err := randomBytes(16)
	if err != nil {
		return "", err
	}
	key := pbkdf2.Key(password, salt, h.iterations, keyLen, sha256.New)
	return fmt.Sprintf("$%s$i=%d$%s$%s", PBKDF2SHA256Name, h.iterations, encodeB64(salt), encodeB64(key)), nil
}

func (h *pbkdf2SHA256Hasher) VerifyPassword(encoded string, password []byte) (bool, error) {
	fields, err := splitPHC(encoded, 5)
	if err != nil {
		return false, err
	}
	if fields[1] != PBKDF2SHA256Name {
		return false, fmt.Errorf("hasher: not pbkdf2-sha256: %q", fields[1])
	}
	iterations, err := parsePBKDF2Params(fields[2])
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
	got := pbkdf2.Key(password, salt, iterations, len(want), sha256.New)
	return constantTimeEqual(got, want), nil
}

func parsePBKDF2Params(field string) (int, error) {
	is, err := paramValue(field, "i")
	if err != nil {
		return 0, err
	}
	iterations, err := strconv.Atoi(is)
	if err != nil {
		return 0, fmt.Errorf("hasher: pbkdf2 i: %w", err)
	}
	if iterations <= 0 {
		return 0, fmt.Errorf("hasher: pbkdf2 iterations must be positive")
	}
	return iterations, nil
}
