package mfa

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/VinodAtwal/Asmita/libs/spi"
)

// GenerateBackupCodes issues count codes as cleartext (display dddd-dddd) with
// argon2 PHC hashes via h (032d D5/D6). The hash is over the eight digits; the
// hyphen is display grouping only and NormalizeBackupCode strips it on input.
// rand is crypto/rand; its error is never discarded — a failed read would
// silently weaken the code space.
func GenerateBackupCodes(count int, h spi.PasswordHasher) ([]string, []string, error) {
	plaintext := make([]string, count)
	hashes := make([]string, count)
	for i := 0; i < count; i++ {
		b := make([]byte, 4)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, fmt.Errorf("mfa: backup code entropy: %w", err)
		}
		n := binary.BigEndian.Uint32(b) % 100_000_000
		code := fmt.Sprintf("%08d", n)
		hash, err := h.HashPassword([]byte(code))
		if err != nil {
			return nil, nil, fmt.Errorf("mfa: backup code hash: %w", err)
		}
		plaintext[i] = code[:4] + "-" + code[4:]
		hashes[i] = hash
	}
	return plaintext, hashes, nil
}

// NormalizeBackupCode strips display formatting ("-" and whitespace; ASCII
// digits only are kept) so a pasted dddd-dddd matches its stored hash.
func NormalizeBackupCode(code string) string {
	var b strings.Builder
	for _, r := range code {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
