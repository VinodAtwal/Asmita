package mfa

import (
	"testing"
)

func TestGenerateSecretKey(t *testing.T) {
	key, err := GenerateSecretKey()
	if err != nil {
		t.Fatalf("GenerateSecretKey: %v", err)
	}
	if len(key) == 0 {
		t.Fatal("empty key")
	}
}

func TestGenerateBackupCodes(t *testing.T) {
	plain, hashed, err := GenerateBackupCodes()
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	if len(plain) != BackupCodeCount {
		t.Fatalf("got %d codes", len(plain))
	}
	if len(hashed) != BackupCodeCount {
		t.Fatalf("got %d hashes", len(hashed))
	}
	for i := range plain {
		if !VerifyBackupCode(plain[i], hashed[i]) {
			t.Fatalf("code %d failed verification", i)
		}
		if VerifyBackupCode(plain[i], hashed[(i+1)%len(hashed)]) {
			t.Fatalf("cross verification should fail")
		}
	}
}

func TestHashBackupCode(t *testing.T) {
	h1 := HashBackupCode("test123")
	h2 := HashBackupCode("test123")
	h3 := HashBackupCode("test456")
	if h1 != h2 {
		t.Fatal("same code should produce same hash")
	}
	if h1 == h3 {
		t.Fatal("different codes should produce different hashes")
	}
}
