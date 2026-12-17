package crypto_test

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/clroot/snaplake/internal/adapter/outbound/crypto"
	"golang.org/x/crypto/argon2"
)

func TestAESEncryption(t *testing.T) {
	t.Run("encrypts and decrypts with random IV", func(t *testing.T) {
		enc, err := crypto.NewAESEncryption("my-secure-encryption-key-1234", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		c1, err := enc.Encrypt("Hello, Snaplake!")
		if err != nil {
			t.Fatalf("encrypt failed: %v", err)
		}
		c2, err := enc.Encrypt("Hello, Snaplake!")
		if err != nil {
			t.Fatalf("encrypt failed: %v", err)
		}
		if c1 == c2 {
			t.Fatal("expected different ciphertexts for identical plaintexts")
		}

		plain, err := enc.Decrypt(c1)
		if err != nil {
			t.Fatalf("decrypt failed: %v", err)
		}
		if plain != "Hello, Snaplake!" {
			t.Fatalf("got %q, want %q", plain, "Hello, Snaplake!")
		}
	})

	t.Run("kotlin AES-256-GCM wire compatibility with padded 16-byte key", func(t *testing.T) {
		// Simulate Kotlin AesEncryptionAdapter with a 20-byte key padded to 32 zero bytes
		rawKey := "12345678901234567890"
		padded := make([]byte, 32)
		copy(padded, rawKey)
		block, _ := aes.NewCipher(padded)
		gcm, _ := cipher.NewGCM(block)
		iv := []byte("0123456789ab")
		kotlinCipher := base64.StdEncoding.EncodeToString(append(iv, gcm.Seal(nil, iv, []byte("pg-secret"), nil)...))

		enc, err := crypto.NewAESEncryption(rawKey, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		decrypted, err := enc.Decrypt(kotlinCipher)
		if err != nil {
			t.Fatalf("failed to decrypt Kotlin ciphertext: %v", err)
		}
		if decrypted != "pg-secret" {
			t.Fatalf("got %q, want pg-secret", decrypted)
		}
	})

	t.Run("rejects key shorter than 16 bytes", func(t *testing.T) {
		_, err := crypto.NewAESEncryption("short-key", "")
		if err == nil || !strings.Contains(err.Error(), "at least 16 bytes") {
			t.Fatalf("expected >=16 byte key error, got %v", err)
		}
	})

	t.Run("allows empty key in dev profile and rejects in prod/empty profile", func(t *testing.T) {
		devEnc, err := crypto.NewAESEncryption("", "dev")
		if err != nil {
			t.Fatalf("expected dev fallback, got %v", err)
		}
		ct, _ := devEnc.Encrypt("dev-mode-test")
		pt, err := devEnc.Decrypt(ct)
		if err != nil || pt != "dev-mode-test" {
			t.Fatalf("dev roundtrip failed: %v %q", err, pt)
		}

		if _, err := crypto.NewAESEncryption("", "prod"); err == nil {
			t.Fatal("expected error for missing key in prod")
		}
		if _, err := crypto.NewAESEncryption("", ""); err == nil {
			t.Fatal("expected error for missing key with no profile")
		}
	})
}

func TestArgon2Hasher(t *testing.T) {
	hasher := crypto.NewArgon2Hasher()

	hash, err := hasher.Hash("password123")
	if err != nil {
		t.Fatalf("hash failed: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=16384,t=2,p=1$") {
		t.Fatalf("unexpected PHC format: %s", hash)
	}

	ok, err := hasher.Verify("password123", hash)
	if err != nil || !ok {
		t.Fatalf("verify failed: ok=%v err=%v", ok, err)
	}

	ok, err = hasher.Verify("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("expected verify false for wrong password, got ok=%v err=%v", ok, err)
	}

	// Verify Spring Security Argon2PasswordEncoder hash with custom params & optional '=' padding
	salt := []byte("0123456789abcdef")
	raw := argon2.IDKey([]byte("admin1234"), salt, 2, 16384, 1, 32)
	springPHC := "$argon2id$v=19$m=16384,t=2,p=1$" +
		base64.StdEncoding.EncodeToString(salt) + "$" +
		base64.StdEncoding.EncodeToString(raw)

	ok, err = hasher.Verify("admin1234", springPHC)
	if err != nil || !ok {
		t.Fatalf("expected Spring Security PHC hash verification to succeed: ok=%v err=%v", ok, err)
	}
}

func TestJWTProvider(t *testing.T) {
	jwt, err := crypto.NewJWTProvider("my-secret-key-for-testing-jwt-tokens", 24)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	token, exp, err := jwt.GenerateToken("alice")
	if err != nil || token == "" || exp.IsZero() {
		t.Fatalf("generate token failed: %v", err)
	}

	username, ok := jwt.ValidateToken(token)
	if !ok || username != "alice" {
		t.Fatalf("validate failed: ok=%v username=%q", ok, username)
	}

	if _, ok := jwt.ValidateToken(token + "tamper"); ok {
		t.Fatal("expected tampered token to fail validation")
	}

	// Empty secret generates ephemeral key
	ephemeral, err := crypto.NewJWTProvider("", 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	tok2, _, err := ephemeral.GenerateToken("bob")
	if err != nil {
		t.Fatalf("ephemeral generate failed: %v", err)
	}
	if u, ok := ephemeral.ValidateToken(tok2); !ok || u != "bob" {
		t.Fatalf("ephemeral validate failed: ok=%v u=%q", ok, u)
	}
}
