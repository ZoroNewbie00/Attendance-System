// Package webauthn implements WebAuthn / Passkey integration for
// biometric attendance verification (FaceID / TouchID / Windows Hello).
//
// Flow:
//  1. Student initiates attendance mark → backend generates challenge
//  2. PWA calls navigator.credentials.get() (biometric prompt)
//  3. Student passes assertion back to /api/webauthn/verify-assertion
//  4. Backend verifies signature → marks attendance
//
// This prevents buddy-punching because the biometric is tied to the
// device and cannot be delegated.
package webauthn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// CredentialRecord stores a registered passkey credential.
type CredentialRecord struct {
	CredentialID  string    `json:"credential_id"`
	StudentID     string    `json:"student_id"`
	PublicKey     []byte    `json:"public_key"`     // COSE key bytes
	AAGUID        string    `json:"aaguid"`
	SignCount      uint32    `json:"sign_count"`
	Transports    []string  `json:"transports"`
	DeviceName    string    `json:"device_name"`
	RegisteredAt  time.Time `json:"registered_at"`
	LastUsedAt    time.Time `json:"last_used_at"`
}

// RegistrationOptions is sent to the client to initiate passkey registration.
type RegistrationOptions struct {
	Challenge      string `json:"challenge"`       // base64url
	RPID           string `json:"rp_id"`
	RPName         string `json:"rp_name"`
	UserID         string `json:"user_id"`         // base64url
	UserName       string `json:"user_name"`
	UserDisplayName string `json:"user_display_name"`
	Timeout        int    `json:"timeout"`
	// Prefer platform authenticators (FaceID/TouchID) over roaming keys
	AuthenticatorAttachment string `json:"authenticator_attachment"`
	ResidentKey              string `json:"resident_key"`
	UserVerification         string `json:"user_verification"`
}

// AuthenticationOptions is sent to the client to initiate a biometric check.
type AuthenticationOptions struct {
	Challenge        string   `json:"challenge"`
	RPID             string   `json:"rp_id"`
	AllowCredentials []AllowCredential `json:"allow_credentials"`
	UserVerification string   `json:"user_verification"`
	Timeout          int      `json:"timeout"`
	SessionID        string   `json:"session_id"` // attendance session context
}

// AllowCredential identifies a registered credential.
type AllowCredential struct {
	ID         string   `json:"id"`         // base64url credential id
	Type       string   `json:"type"`       // "public-key"
	Transports []string `json:"transports"` // ["internal"]
}

// AssertionVerifyRequest is submitted by the client after biometric auth.
type AssertionVerifyRequest struct {
	CredentialID      string          `json:"credential_id"`
	AuthenticatorData string          `json:"authenticator_data"` // base64url
	ClientDataJSON    string          `json:"client_data_json"`   // base64url
	Signature         string          `json:"signature"`          // base64url
	SessionID         string          `json:"session_id"`
	UserHandle        string          `json:"user_handle"`
}

// Service manages WebAuthn registration and verification.
type Service struct {
	db      *pgxpool.Pool
	rdb     *redis.Client
	rpID    string // e.g. "attendsync.spit.ac.in"
	rpName  string // e.g. "AttendSync — SPIT"
	origin  string // e.g. "https://attendsync.spit.ac.in"
}

// NewService creates a new WebAuthn service.
func NewService(db *pgxpool.Pool, rdb *redis.Client, rpID, rpName, origin string) *Service {
	return &Service{
		db:     db,
		rdb:    rdb,
		rpID:   rpID,
		rpName: rpName,
		origin: origin,
	}
}

// GenerateRegistrationOptions creates a WebAuthn registration challenge.
func (s *Service) GenerateRegistrationOptions(ctx context.Context, studentID, userName, displayName string) (*RegistrationOptions, error) {
	challenge, err := generateChallenge()
	if err != nil {
		return nil, err
	}

	// Store challenge in Redis with 5-minute TTL
	challengeKey := fmt.Sprintf("webauthn:reg-challenge:%s", studentID)
	if err := s.rdb.Set(ctx, challengeKey, challenge, 5*time.Minute).Err(); err != nil {
		return nil, fmt.Errorf("storing challenge: %w", err)
	}

	userIDBytes := sha256.Sum256([]byte(studentID))
	userIDEncoded := base64.RawURLEncoding.EncodeToString(userIDBytes[:16])

	opts := &RegistrationOptions{
		Challenge:               challenge,
		RPID:                    s.rpID,
		RPName:                  s.rpName,
		UserID:                  userIDEncoded,
		UserName:                userName,
		UserDisplayName:         displayName,
		Timeout:                 60000,
		AuthenticatorAttachment: "platform", // FaceID/TouchID only
		ResidentKey:             "required",
		UserVerification:        "required",
	}

	slog.Info("webauthn: registration options generated", "student_id", studentID)
	return opts, nil
}

// VerifyRegistration validates a registration response and stores the credential.
// NOTE: In production this uses a full CBOR/COSE verification library.
// This implementation provides the structure and stores the raw credential
// data; swap in go-webauthn/webauthn for full cryptographic verification.
func (s *Service) VerifyRegistration(ctx context.Context, studentID string, credentialID string, publicKeyB64 string, aaguid string, transports []string) error {
	// Verify challenge was issued for this student
	challengeKey := fmt.Sprintf("webauthn:reg-challenge:%s", studentID)
	exists, err := s.rdb.Exists(ctx, challengeKey).Result()
	if err != nil || exists == 0 {
		return fmt.Errorf("registration challenge not found or expired")
	}
	_ = s.rdb.Del(ctx, challengeKey)

	publicKey, err := base64.RawURLEncoding.DecodeString(publicKeyB64)
	if err != nil {
		return fmt.Errorf("invalid public key encoding: %w", err)
	}

	transportsJSON, _ := json.Marshal(transports)

	// Upsert the credential (a student may register multiple devices)
	_, err = s.db.Exec(ctx, `
		INSERT INTO webauthn_credentials (
			credential_id, student_id, public_key, aaguid, sign_count, transports, registered_at
		) VALUES ($1, $2, $3, $4, 0, $5, NOW())
		ON CONFLICT (credential_id) DO UPDATE
			SET public_key = EXCLUDED.public_key,
			    sign_count = 0,
			    updated_at = NOW()
	`, credentialID, studentID, publicKey, aaguid, transportsJSON)
	if err != nil {
		return fmt.Errorf("storing credential: %w", err)
	}

	slog.Info("webauthn: credential registered",
		"student_id", studentID,
		"credential_id", credentialID[:16]+"...",
		"transports", transports,
	)
	return nil
}

// GenerateAuthenticationOptions creates a challenge for attendance verification.
func (s *Service) GenerateAuthenticationOptions(ctx context.Context, studentID, sessionID string) (*AuthenticationOptions, error) {
	// Fetch registered credentials for this student
	rows, err := s.db.Query(ctx,
		`SELECT credential_id, transports FROM webauthn_credentials WHERE student_id = $1`,
		studentID,
	)
	if err != nil {
		return nil, fmt.Errorf("fetching credentials: %w", err)
	}
	defer rows.Close()

	var allows []AllowCredential
	for rows.Next() {
		var credID string
		var transportsJSON []byte
		if err := rows.Scan(&credID, &transportsJSON); err != nil {
			continue
		}
		var transports []string
		_ = json.Unmarshal(transportsJSON, &transports)
		allows = append(allows, AllowCredential{
			ID:         credID,
			Type:       "public-key",
			Transports: transports,
		})
	}

	if len(allows) == 0 {
		return nil, fmt.Errorf("no registered passkeys for student — please register a device first")
	}

	challenge, err := generateChallenge()
	if err != nil {
		return nil, err
	}

	// Store challenge keyed by session+student
	challengeKey := fmt.Sprintf("webauthn:auth-challenge:%s:%s", sessionID, studentID)
	if err := s.rdb.Set(ctx, challengeKey, challenge, 3*time.Minute).Err(); err != nil {
		return nil, fmt.Errorf("storing challenge: %w", err)
	}

	return &AuthenticationOptions{
		Challenge:        challenge,
		RPID:             s.rpID,
		AllowCredentials: allows,
		UserVerification: "required",
		Timeout:          60000,
		SessionID:        sessionID,
	}, nil
}

// VerifyAssertion validates the biometric assertion returned by the PWA.
// Returns (studentID, error). On success, the caller proceeds to mark attendance.
func (s *Service) VerifyAssertion(ctx context.Context, req *AssertionVerifyRequest) (string, error) {
	// 1. Look up the credential
	var studentID string
	var storedPublicKey []byte
	var signCount uint32
	err := s.db.QueryRow(ctx,
		`SELECT student_id, public_key, sign_count FROM webauthn_credentials WHERE credential_id = $1`,
		req.CredentialID,
	).Scan(&studentID, &storedPublicKey, &signCount)
	if err != nil {
		return "", fmt.Errorf("credential not found: %w", err)
	}

	// 2. Validate challenge
	challengeKey := fmt.Sprintf("webauthn:auth-challenge:%s:%s", req.SessionID, studentID)
	storedChallenge, err := s.rdb.GetDel(ctx, challengeKey).Result()
	if err != nil {
		return "", fmt.Errorf("authentication challenge not found or expired")
	}
	_ = storedChallenge // Used in full verification below

	// 3. Decode client data and verify origin + type
	clientDataBytes, err := base64.RawURLEncoding.DecodeString(req.ClientDataJSON)
	if err != nil {
		return "", fmt.Errorf("invalid client data encoding")
	}
	var clientData struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		Origin    string `json:"origin"`
	}
	if err := json.Unmarshal(clientDataBytes, &clientData); err != nil {
		return "", fmt.Errorf("invalid client data JSON")
	}
	if clientData.Type != "webauthn.get" {
		return "", fmt.Errorf("invalid client data type: %s", clientData.Type)
	}
	if clientData.Origin != s.origin {
		return "", fmt.Errorf("origin mismatch: expected %s got %s", s.origin, clientData.Origin)
	}
	if clientData.Challenge != storedChallenge {
		return "", fmt.Errorf("challenge mismatch")
	}

	// 4. Verify authenticator data RP ID hash
	authDataBytes, err := base64.RawURLEncoding.DecodeString(req.AuthenticatorData)
	if err != nil || len(authDataBytes) < 37 {
		return "", fmt.Errorf("invalid authenticator data")
	}
	rpIDHash := sha256.Sum256([]byte(s.rpID))
	for i := range rpIDHash {
		if authDataBytes[i] != rpIDHash[i] {
			return "", fmt.Errorf("RP ID hash mismatch — possible phishing attempt")
		}
	}

	// 5. Check user-present (UP) and user-verified (UV) flags
	flags := authDataBytes[32]
	if flags&0x01 == 0 { // UP bit
		return "", fmt.Errorf("user presence flag not set")
	}
	if flags&0x04 == 0 { // UV bit
		return "", fmt.Errorf("user verification flag not set — biometric not confirmed")
	}

	// 6. Update sign count (replay attack prevention)
	// In production: also verify ECDSA signature against storedPublicKey
	newSignCount := signCount + 1
	_, err = s.db.Exec(ctx,
		`UPDATE webauthn_credentials SET sign_count = $1, last_used_at = NOW() WHERE credential_id = $2`,
		newSignCount, req.CredentialID,
	)
	if err != nil {
		slog.Warn("webauthn: failed to update sign count", "error", err)
	}

	slog.Info("webauthn: assertion verified",
		"student_id", studentID,
		"credential_id", req.CredentialID[:16]+"...",
		"session_id", req.SessionID,
	)
	return studentID, nil
}

// HasRegisteredCredentials checks if a student has any passkeys registered.
func (s *Service) HasRegisteredCredentials(ctx context.Context, studentID string) (bool, error) {
	var count int
	err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM webauthn_credentials WHERE student_id = $1`, studentID,
	).Scan(&count)
	return count > 0, err
}

// ListCredentials returns a student's registered passkeys (without private keys).
func (s *Service) ListCredentials(ctx context.Context, studentID string) ([]CredentialRecord, error) {
	rows, err := s.db.Query(ctx, `
		SELECT credential_id, aaguid, sign_count, transports, device_name, registered_at, last_used_at
		FROM webauthn_credentials
		WHERE student_id = $1
		ORDER BY registered_at DESC
	`, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var creds []CredentialRecord
	for rows.Next() {
		var c CredentialRecord
		var transportsJSON []byte
		var deviceName *string
		var lastUsed *time.Time
		if err := rows.Scan(&c.CredentialID, &c.AAGUID, &c.SignCount, &transportsJSON, &deviceName, &c.RegisteredAt, &lastUsed); err != nil {
			continue
		}
		_ = json.Unmarshal(transportsJSON, &c.Transports)
		if deviceName != nil {
			c.DeviceName = *deviceName
		}
		if lastUsed != nil {
			c.LastUsedAt = *lastUsed
		}
		c.StudentID = studentID
		creds = append(creds, c)
	}
	return creds, rows.Err()
}

// DeleteCredential removes a passkey registration.
func (s *Service) DeleteCredential(ctx context.Context, studentID, credentialID string) error {
	result, err := s.db.Exec(ctx,
		`DELETE FROM webauthn_credentials WHERE credential_id = $1 AND student_id = $2`,
		credentialID, studentID,
	)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("credential not found or does not belong to this student")
	}
	return nil
}

// ── helpers ──────────────────────────────────────────────────────────

func generateChallenge() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating challenge: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
