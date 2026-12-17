package crypto

import (
	"crypto/rand"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// JWTProvider implements port.TokenProvider using HMAC-SHA256 JWTs.
type JWTProvider struct {
	signingKey      []byte
	expirationHours int
}

// NewJWTProvider creates a JWTProvider. If secret is blank, a random 64-byte key is generated.
func NewJWTProvider(secret string, expirationHours int) (*JWTProvider, error) {
	if expirationHours <= 0 {
		expirationHours = 24
	}

	var keyBytes []byte
	if strings.TrimSpace(secret) == "" {
		slog.Warn("JWT secret is not configured. Generating a random key. Tokens will be invalidated on restart.")
		keyBytes = make([]byte, 64)
		if _, err := io.ReadFull(rand.Reader, keyBytes); err != nil {
			return nil, err
		}
	} else {
		raw := []byte(secret)
		if len(raw) < 32 {
			keyBytes = make([]byte, 32)
			copy(keyBytes, raw)
		} else {
			keyBytes = raw
		}
	}

	return &JWTProvider{
		signingKey:      keyBytes,
		expirationHours: expirationHours,
	}, nil
}

// GenerateToken issues a signed HS256 JWT for username.
func (j *JWTProvider) GenerateToken(username string) (string, time.Time, error) {
	now := time.Now().UTC()
	exp := now.Add(time.Duration(j.expirationHours) * time.Hour)

	claims := jwt.RegisteredClaims{
		Subject:   username,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(j.signingKey)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, exp, nil
}

// ValidateToken verifies signature and expiration and returns the subject username.
func (j *JWTProvider) ValidateToken(tokenStr string) (string, bool) {
	var claims jwt.RegisteredClaims
	parsed, err := jwt.ParseWithClaims(
		tokenStr,
		&claims,
		func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, jwt.ErrSignatureInvalid
			}
			return j.signingKey, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	if err != nil || !parsed.Valid || claims.Subject == "" {
		return "", false
	}
	return claims.Subject, true
}
