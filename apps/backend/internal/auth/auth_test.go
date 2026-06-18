package auth

import (
	"testing"
)

func TestHashAndVerifyPassword(t *testing.T) {
	password := "MySecureP@ssw0rd!"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	// Should contain Argon2id identifier
	if hash[:10] != "$argon2id$" {
		t.Errorf("hash doesn't start with $argon2id$: %s", hash[:20])
	}

	// Correct password should verify
	ok, err := VerifyPassword(password, hash)
	if err != nil {
		t.Fatalf("VerifyPassword failed: %v", err)
	}
	if !ok {
		t.Error("correct password did not verify")
	}

	// Wrong password should not verify
	ok, err = VerifyPassword("WrongPassword!", hash)
	if err != nil {
		t.Fatalf("VerifyPassword with wrong password failed: %v", err)
	}
	if ok {
		t.Error("wrong password verified successfully — this should not happen")
	}
}

func TestHashUniqueness(t *testing.T) {
	password := "SamePassword123!"

	hash1, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword 1 failed: %v", err)
	}

	hash2, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword 2 failed: %v", err)
	}

	// Same password should produce different hashes (different salts)
	if hash1 == hash2 {
		t.Error("two hashes of the same password are identical — salt is not random")
	}

	// Both should verify
	ok1, _ := VerifyPassword(password, hash1)
	ok2, _ := VerifyPassword(password, hash2)
	if !ok1 || !ok2 {
		t.Error("one of the hashes failed to verify")
	}
}

func TestJWTTokenLifecycle(t *testing.T) {
	// Generate a test RSA key pair
	// In real tests, load from fixtures. For unit tests, we test with the
	// auth functions directly — the key loading is tested in config_test.go.
	t.Run("token generation requires private key", func(t *testing.T) {
		// This test verifies the function signatures are correct
		// Full integration test with real keys is in integration_test.go
		_, err := GenerateAccessToken(nil, "user-123", "CS2023001", "STUDENT")
		if err == nil {
			t.Error("expected error with nil private key")
		}
	})
}
