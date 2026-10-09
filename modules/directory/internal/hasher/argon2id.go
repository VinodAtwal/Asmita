package hasher

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/spi"
	"golang.org/x/crypto/argon2"
)

// Argon2idName is the PHC algorithm identifier and registry name (it equals
// spi.DefaultPasswordHasher — the shipped default).
const Argon2idName = "argon2id"

type argon2idHasher struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
}

// NewArgon2id builds an argon2id hasher with the given cost params (memory in
// KiB). HashPassword emits "$argon2id$v=19$m=<memory>,t=<iterations>,p=<parallelism>$salt$key";
// VerifyPassword reads those params back from the encoded string.
func NewArgon2id(memory uint32, iterations uint32, parallelism uint8) spi.PasswordHasher {
	return &argon2idHasher{memory: memory, iterations: iterations, parallelism: parallelism}
}

func (a *argon2idHasher) HashPassword(password []byte) (string, error) {
	salt, err := randomBytes(16)
	if err != nil {
		return "", err
	}
	key := argon2.IDKey(password, salt, a.iterations, a.memory, a.parallelism, keyLen)
	return fmt.Sprintf("$%s$v=%d$m=%d,t=%d,p=%d$%s$%s",
		Argon2idName, argon2.Version, a.memory, a.iterations, a.parallelism,
		encodeB64(salt), encodeB64(key)), nil
}

func (a *argon2idHasher) VerifyPassword(encoded string, password []byte) (bool, error) {
	fields, err := splitPHC(encoded, 6)
	if err != nil {
		return false, err
	}
	if fields[1] != Argon2idName {
		return false, fmt.Errorf("hasher: not argon2id: %q", fields[1])
	}
	if fields[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, fmt.Errorf("hasher: unsupported argon2 version %q", fields[2])
	}
	memory, iterations, parallelism, err := parseArgon2Params(fields[3])
	if err != nil {
		return false, err
	}
	salt, err := decodeB64(fields[4])
	if err != nil {
		return false, err
	}
	want, err := decodeB64(fields[5])
	if err != nil {
		return false, err
	}
	got := argon2.IDKey(password, salt, iterations, memory, parallelism, uint32(len(want)))
	return constantTimeEqual(got, want), nil
}

func parseArgon2Params(field string) (uint32, uint32, uint8, error) {
	parts := strings.Split(field, ",")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("hasher: malformed argon2 params %q", field)
	}
	ms, err := paramValue(parts[0], "m")
	if err != nil {
		return 0, 0, 0, err
	}
	ts, err := paramValue(parts[1], "t")
	if err != nil {
		return 0, 0, 0, err
	}
	ps, err := paramValue(parts[2], "p")
	if err != nil {
		return 0, 0, 0, err
	}
	m, err := strconv.ParseUint(ms, 10, 32)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hasher: argon2 m: %w", err)
	}
	t, err := strconv.ParseUint(ts, 10, 32)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hasher: argon2 t: %w", err)
	}
	p, err := strconv.ParseUint(ps, 10, 8)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hasher: argon2 p: %w", err)
	}
	if m == 0 || t == 0 || p == 0 {
		return 0, 0, 0, fmt.Errorf("hasher: argon2 params must be non-zero")
	}
	return uint32(m), uint32(t), uint8(p), nil
}
