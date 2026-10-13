// Package auth handles password hashing (Argon2id) and JWT token operations (RS256).
package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"
)

// ── Argon2id Password Hashing ───────────────────────────────────────
// OWASP-recommended parameters for Argon2id.

const (
	argonMemory      = 65536 // 64 MB
	argonIterations  = 3
	argonParallelism = 4
	argonSaltLength  = 16
	argonKeyLength   = 32
)

// HashPassword generates an Argon2id hash of the given password.
// Returns a PHC-format string: $argon2id$v=19$m=65536,t=3,p=4$<salt>$<hash>
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generating salt: %w", err)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argonIterations,
		argonMemory,
		argonParallelism,
		argonKeyLength,
	)

	// Encode in PHC format
	saltB64 := base64.RawStdEncoding.EncodeToString(salt)
	hashB64 := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism,
		saltB64, hashB64,
	), nil
}

// VerifyPassword checks a password against an Argon2id hash.
// Uses constant-time comparison to prevent timing attacks.
func VerifyPassword(password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 {
		return false, fmt.Errorf("invalid hash format: expected 6 parts, got %d", len(parts))
	}

	var memory uint32
	var iterations uint32
	var parallelism uint8
	_, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism)
	if err != nil {
		return false, fmt.Errorf("parsing hash parameters: %w", err)
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("decoding salt: %w", err)
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, fmt.Errorf("decoding hash: %w", err)
	}

	computedHash := argon2.IDKey(
		[]byte(password),
		salt,
		iterations,
		memory,
		parallelism,
		uint32(len(expectedHash)),
	)

	// Constant-time comparison
	if subtle.ConstantTimeCompare(computedHash, expectedHash) == 1 {
		return true, nil
	}
	return false, nil
}

// ── JWT Token Operations (RS256) ────────────────────────────────────

// TokenType identifies the kind of JWT.
type TokenType string

const (
	AccessToken  TokenType = "access"
	RefreshToken TokenType = "refresh"
	SessionToken TokenType = "session" // attendance session scoped
)

// Claims extends jwt.RegisteredClaims with AttendSync-specific fields.
type Claims struct {
	jwt.RegisteredClaims
	UserID    string    `json:"uid"`
	CollegeID string    `json:"cid"`
	Role      string    `json:"role"`
	TokenType TokenType `json:"type"`
	SessionID string    `json:"sid,omitempty"` // only for session tokens
	FamilyID  string    `json:"fid,omitempty"` // refresh token family for rotation detection
}

// GenerateAccessToken creates a short-lived access token (15 min).
func GenerateAccessToken(privateKey *rsa.PrivateKey, userID, collegeID, role string) (string, error) {
	if privateKey == nil {
		return "", fmt.Errorf("private key is nil")
	}

	now := time.Now()
	claims := &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "attendsync",
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
			ID:        uuid.NewString(),
		},
		UserID:    userID,
		CollegeID: collegeID,
		Role:      role,
		TokenType: AccessToken,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	return token.SignedString(privateKey)
}

// GenerateRefreshToken creates a long-lived refresh token (7 days) with a family ID.
func GenerateRefreshToken(privateKey *rsa.PrivateKey, userID, familyID string) (string, error) {
	if privateKey == nil {
		return "", fmt.Errorf("private key is nil")
	}

	if familyID == "" {
		familyID = uuid.NewString()
	}

	now := time.Now()
	claims := &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "attendsync",
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(7 * 24 * time.Hour)),
			ID:        uuid.NewString(),
		},
		UserID:    userID,
		TokenType: RefreshToken,
		FamilyID:  familyID,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	return token.SignedString(privateKey)
}

// GenerateSessionToken creates a single-use attendance session token.
// Valid for windowSeconds + 30s buffer.
func GenerateSessionToken(privateKey *rsa.PrivateKey, sessionID string, windowSeconds int) (string, error) {
	if privateKey == nil {
		return "", fmt.Errorf("private key is nil")
	}

	now := time.Now()
	claims := &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "attendsync",
			Subject:   sessionID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(windowSeconds+30) * time.Second)),
			ID:        uuid.NewString(),
		},
		TokenType: SessionToken,
		SessionID: sessionID,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	return token.SignedString(privateKey)
}

// ValidateToken parses and validates a JWT using the public key.
// Returns the claims if valid.
func ValidateToken(publicKey *rsa.PublicKey, tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		// Ensure the signing method is RS256
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return publicKey, nil
	})
	if err != nil {
		return nil, fmt.Errorf("parsing token: %w", err)
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	return claims, nil
}

// ── JWTManager wraps key pair + TTL for use by the HTTP API layer ────

// JWTManager provides a convenient interface for the HTTP router middleware
// to create and verify JWTs without handling raw keys directly.
type JWTManager struct {
	publicKey  *rsa.PublicKey
	privateKey *rsa.PrivateKey
	accessTTL  time.Duration
}

// NewJWTManager creates a new JWTManager. accessTTL is the duration
// for access tokens (typically 15 minutes).
func NewJWTManager(publicKey *rsa.PublicKey, privateKey *rsa.PrivateKey, accessTTL time.Duration) *JWTManager {
	return &JWTManager{
		publicKey:  publicKey,
		privateKey: privateKey,
		accessTTL:  accessTTL,
	}
}

// VerifyAccessToken parses and validates an access JWT, returning the claims.
func (m *JWTManager) VerifyAccessToken(tokenString string) (*Claims, error) {
	claims, err := ValidateToken(m.publicKey, tokenString)
	if err != nil {
		return nil, err
	}
	if claims.TokenType != AccessToken {
		return nil, fmt.Errorf("token is not an access token")
	}
	return claims, nil
}

// CreateAccessToken generates a new access JWT for the given user.
func (m *JWTManager) CreateAccessToken(userID, collegeID, role string) (string, error) {
	return GenerateAccessToken(m.privateKey, userID, collegeID, role)
}

// CreateRefreshToken generates a new refresh JWT for the given user.
func (m *JWTManager) CreateRefreshToken(userID, familyID string) (string, error) {
	return GenerateRefreshToken(m.privateKey, userID, familyID)
}
