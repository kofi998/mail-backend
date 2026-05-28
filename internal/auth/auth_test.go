package auth

import (
	"testing"
)

func TestHashPassword(t *testing.T) {
	password := "supersecret123"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("Expected no error when hashing password, got: %v", err)
	}

	if hash == "" {
		t.Fatalf("Expected non-empty password hash")
	}

	if !CheckPasswordHash(password, hash) {
		t.Fatalf("Expected password comparison to succeed")
	}

	if CheckPasswordHash("wrongpassword", hash) {
		t.Fatalf("Expected password comparison to fail on incorrect credentials")
	}
}

func TestGenerateAPIKey(t *testing.T) {
	plaintext, hashed, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("Expected no error when generating API key, got: %v", err)
	}

	if plaintext == "" || hashed == "" {
		t.Fatalf("Expected non-empty plaintext and hashed keys")
	}

	if len(plaintext) < 20 {
		t.Fatalf("Expected long plaintext API key")
	}

	if len(hashed) != 64 { // SHA-256 hex representation size is 64 chars
		t.Fatalf("Expected 64-character SHA-256 hashed hex string, got: %d", len(hashed))
	}
}
