package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

const (
	gcmIVLength = 12
	aesKeyLen   = 32
	minKeyLen   = 16
	devDefault  = "snaplake-default-encryption-key!"
)

// AESEncryption implements port.EncryptionPort using AES-256-GCM compatible with Kotlin AesEncryptionAdapter.
type AESEncryption struct {
	key []byte
}

// NewAESEncryption constructs an AESEncryption adapter from the configured key and active profile list.
func NewAESEncryption(configuredKey string, activeProfilesRaw string) (*AESEncryption, error) {
	var keyBytes []byte

	if strings.TrimSpace(configuredKey) == "" {
		if hasDevProfile(activeProfilesRaw) {
			slog.Warn("SNAPLAKE_ENCRYPTION_KEY is not set. Using default key. THIS IS NOT SAFE FOR PRODUCTION.")
			keyBytes = []byte(devDefault)
		} else {
			return nil, errors.New("SNAPLAKE_ENCRYPTION_KEY must be set in production. Set it via environment variable SNAPLAKE_ENCRYPTION_KEY")
		}
	} else {
		raw := []byte(configuredKey)
		if len(raw) < minKeyLen {
			return nil, fmt.Errorf("Encryption key must be at least %d bytes", minKeyLen)
		}
		keyBytes = make([]byte, aesKeyLen)
		copy(keyBytes, raw)
	}

	return &AESEncryption{key: keyBytes}, nil
}

func hasDevProfile(raw string) bool {
	for _, part := range strings.Split(raw, ",") {
		if strings.EqualFold(strings.TrimSpace(part), "dev") {
			return true
		}
	}
	return false
}

// Encrypt encrypts plainText using AES-256-GCM and returns base64(iv || ciphertext+tag).
func (a *AESEncryption) Encrypt(plainText string) (string, error) {
	block, err := aes.NewCipher(a.key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create GCM: %w", err)
	}

	iv := make([]byte, gcmIVLength)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", fmt.Errorf("generate IV: %w", err)
	}

	sealed := gcm.Seal(nil, iv, []byte(plainText), nil)
	combined := make([]byte, 0, len(iv)+len(sealed))
	combined = append(combined, iv...)
	combined = append(combined, sealed...)

	return base64.StdEncoding.EncodeToString(combined), nil
}

// Decrypt decodes base64(iv || ciphertext+tag) and decrypts using AES-256-GCM.
func (a *AESEncryption) Decrypt(cipherText string) (string, error) {
	combined, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return "", fmt.Errorf("decode base64 ciphertext: %w", err)
	}
	if len(combined) < gcmIVLength {
		return "", errors.New("ciphertext too short")
	}

	block, err := aes.NewCipher(a.key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create GCM: %w", err)
	}

	iv := combined[:gcmIVLength]
	encrypted := combined[gcmIVLength:]
	plain, err := gcm.Open(nil, iv, encrypted, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt ciphertext: %w", err)
	}

	return string(plain), nil
}
