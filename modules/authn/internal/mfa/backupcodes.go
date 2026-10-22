package mfa

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

const (
	BackupCodeCount  = 10
	BackupCodeLength = 8
)

// GenerateBackupCodes generates backup codes
func GenerateBackupCodes() ([]string, []string, error) {
	plaintext := make([]string, BackupCodeCount)
	hashed := make([]string, BackupCodeCount)

	for i := 0; i < BackupCodeCount; i++ {
		b := make([]byte, BackupCodeLength/2)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		code := fmt.Sprintf("%x", b)
		plaintext[i] = code
		h := sha256.Sum256([]byte(code))
		hashed[i] = hex.EncodeToString(h[:])
	}
	return plaintext, hashed, nil
}

// HashBackupCode hashes a backup code
func HashBackupCode(code string) string {
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}

// VerifyBackupCode verifies a backup code against hash
func VerifyBackupCode(code, hash string) bool {
	return HashBackupCode(code) == hash
}
