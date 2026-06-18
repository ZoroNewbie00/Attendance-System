// Package repository provides type-safe database access for all entities.
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserRepo handles user-related database operations.
type UserRepo struct {
	db *pgxpool.Pool
}

func NewUserRepo(db *pgxpool.Pool) *UserRepo {
	return &UserRepo{db: db}
}

// User represents a row in the users table.
type User struct {
	ID                 string
	CollegeID          string
	Email              string
	FullName           string
	Role               string
	PasswordHash       string
	MFASecret          *string
	MFAEnabled         bool
	DeviceFingerprint  *string
	DeviceRegisteredAt *time.Time
	IsActive           bool
	LastLoginAt        *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (r *UserRepo) GetByCollegeID(ctx context.Context, collegeID string) (*User, error) {
	query := `
		SELECT id, college_id, email, full_name, role, password_hash,
		       mfa_secret, mfa_enabled, device_fingerprint, device_registered_at,
		       is_active, last_login_at, created_at, updated_at
		FROM users
		WHERE college_id = $1 AND is_active = TRUE`

	var u User
	err := r.db.QueryRow(ctx, query, collegeID).Scan(
		&u.ID, &u.CollegeID, &u.Email, &u.FullName, &u.Role, &u.PasswordHash,
		&u.MFASecret, &u.MFAEnabled, &u.DeviceFingerprint, &u.DeviceRegisteredAt,
		&u.IsActive, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("user not found: %s", collegeID)
		}
		return nil, fmt.Errorf("querying user: %w", err)
	}
	return &u, nil
}

func (r *UserRepo) GetByID(ctx context.Context, id string) (*User, error) {
	query := `
		SELECT id, college_id, email, full_name, role, password_hash,
		       mfa_secret, mfa_enabled, device_fingerprint, device_registered_at,
		       is_active, last_login_at, created_at, updated_at
		FROM users
		WHERE id = $1`

	var u User
	err := r.db.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.CollegeID, &u.Email, &u.FullName, &u.Role, &u.PasswordHash,
		&u.MFASecret, &u.MFAEnabled, &u.DeviceFingerprint, &u.DeviceRegisteredAt,
		&u.IsActive, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("user not found: %s", id)
		}
		return nil, fmt.Errorf("querying user: %w", err)
	}
	return &u, nil
}

func (r *UserRepo) UpdateDeviceFingerprint(ctx context.Context, userID, fingerprint string) error {
	query := `
		UPDATE users
		SET device_fingerprint = $2, device_registered_at = NOW()
		WHERE id = $1 AND device_fingerprint IS NULL`

	tag, err := r.db.Exec(ctx, query, userID, fingerprint)
	if err != nil {
		return fmt.Errorf("updating device fingerprint: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("device already registered or user not found")
	}
	return nil
}

func (r *UserRepo) UpdateLastLogin(ctx context.Context, userID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE users SET last_login_at = NOW() WHERE id = $1`, userID)
	return err
}

// RefreshToken represents a row in the refresh_tokens table.
type RefreshToken struct {
	ID         string
	UserID     string
	TokenHash  string
	FamilyID   string
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
	ReplacedBy *string
}

func (r *UserRepo) CreateRefreshToken(ctx context.Context, userID, tokenHash, familyID string, expiresAt time.Time) (string, error) {
	id := uuid.NewString()
	_, err := r.db.Exec(ctx,
		`INSERT INTO refresh_tokens (id, user_id, token_hash, family_id, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		id, userID, tokenHash, familyID, expiresAt)
	if err != nil {
		return "", fmt.Errorf("creating refresh token: %w", err)
	}
	return id, nil
}

func (r *UserRepo) GetRefreshTokenByHash(ctx context.Context, tokenHash string) (*RefreshToken, error) {
	query := `
		SELECT id, user_id, token_hash, family_id, expires_at, revoked_at, created_at, replaced_by
		FROM refresh_tokens
		WHERE token_hash = $1`

	var t RefreshToken
	err := r.db.QueryRow(ctx, query, tokenHash).Scan(
		&t.ID, &t.UserID, &t.TokenHash, &t.FamilyID, &t.ExpiresAt,
		&t.RevokedAt, &t.CreatedAt, &t.ReplacedBy,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("refresh token not found")
		}
		return nil, fmt.Errorf("querying refresh token: %w", err)
	}
	return &t, nil
}

func (r *UserRepo) RevokeRefreshToken(ctx context.Context, tokenID, replacedByID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = NOW(), replaced_by = $2 WHERE id = $1`,
		tokenID, replacedByID)
	return err
}

// RevokeTokenFamily revokes ALL tokens in a family — used for replay attack detection.
func (r *UserRepo) RevokeTokenFamily(ctx context.Context, familyID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = NOW() WHERE family_id = $1 AND revoked_at IS NULL`,
		familyID)
	return err
}
