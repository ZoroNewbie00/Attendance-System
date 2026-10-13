// Package authsvc implements the AuthService gRPC server.
// Handles login, token refresh with family-based rotation detection,
// password management, device registration, and push notification subscription.
package authsvc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	iauth "github.com/attendsync/backend/internal/auth"
	"github.com/attendsync/backend/internal/config"
	"github.com/attendsync/backend/internal/middleware"
	"github.com/attendsync/backend/internal/repository"
	"github.com/attendsync/backend/internal/session"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Service implements the AuthService gRPC server.
type Service struct {
	cfg      *config.Config
	userRepo *repository.UserRepo
	sessMgr  *session.Manager
	rdb      *redis.Client
}

// NewService creates a new AuthService.
func NewService(
	cfg *config.Config,
	userRepo *repository.UserRepo,
	sessMgr *session.Manager,
	rdb *redis.Client,
) *Service {
	return &Service{
		cfg:      cfg,
		userRepo: userRepo,
		sessMgr:  sessMgr,
		rdb:      rdb,
	}
}

// ════════════════════════════════════════════════════════════════════
// Login
// ════════════════════════════════════════════════════════════════════

type LoginRequest struct {
	CollegeID         string
	Password          string
	DeviceFingerprint string
}

// The REST layer marshals these structs directly with encoding/json, so the
// tags are what the SvelteKit clients actually consume.
type LoginResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	User         *UserInfo `json:"user"`
}

type UserInfo struct {
	ID        string `json:"id"`
	CollegeID string `json:"college_id"`
	Email     string `json:"email"`
	FullName  string `json:"full_name"`
	Role      string `json:"role"`
}

func (s *Service) Login(ctx context.Context, req *LoginRequest) (*LoginResponse, error) {
	// Rate limit login attempts: 5 per minute per college_id
	rateLimitKey := fmt.Sprintf("ratelimit:login:%s", req.CollegeID)
	allowed, attempts, err := s.sessMgr.CheckRateLimit(ctx, rateLimitKey, 5, 1*time.Minute)
	if err != nil {
		slog.Error("login rate limit check failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	if !allowed {
		slog.Warn("login rate limit exceeded",
			"college_id", req.CollegeID,
			"attempts", attempts,
		)
		return nil, status.Error(codes.ResourceExhausted,
			"Too many login attempts. Please wait 60 seconds before trying again.")
	}

	// Fetch user
	user, err := s.userRepo.GetByCollegeID(ctx, req.CollegeID)
	if err != nil {
		// Don't reveal whether the user exists
		slog.Info("login failed — user not found", "college_id", req.CollegeID)
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}

	// Verify password (Argon2id)
	valid, err := iauth.VerifyPassword(req.Password, user.PasswordHash)
	if err != nil || !valid {
		slog.Info("login failed — wrong password",
			"college_id", req.CollegeID,
			"user_id", user.ID,
		)
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}

	// Device fingerprint: first login binds the device [Layer 4]
	if user.DeviceFingerprint == nil && req.DeviceFingerprint != "" {
		if err := s.userRepo.UpdateDeviceFingerprint(ctx, user.ID, req.DeviceFingerprint); err != nil {
			slog.Warn("failed to bind device fingerprint", "error", err)
			// Non-fatal
		} else {
			slog.Info("device fingerprint bound on first login",
				"user_id", user.ID,
				"fingerprint", req.DeviceFingerprint[:min(8, len(req.DeviceFingerprint))]+"...",
			)
		}
	}

	// Generate tokens
	accessToken, err := iauth.GenerateAccessToken(s.cfg.JWTPrivateKey, user.ID, user.CollegeID, user.Role)
	if err != nil {
		slog.Error("failed to generate access token", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate token")
	}

	familyID := uuid.NewString()
	refreshToken, err := iauth.GenerateRefreshToken(s.cfg.JWTPrivateKey, user.ID, familyID)
	if err != nil {
		slog.Error("failed to generate refresh token", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate token")
	}

	// Store refresh token hash in DB (never store raw tokens)
	tokenHash := hashToken(refreshToken)
	expiresAt := time.Now().Add(7 * 24 * time.Hour)
	_, err = s.userRepo.CreateRefreshToken(ctx, user.ID, tokenHash, familyID, expiresAt)
	if err != nil {
		slog.Error("failed to store refresh token", "error", err)
		return nil, status.Error(codes.Internal, "failed to create session")
	}

	// Update last login
	_ = s.userRepo.UpdateLastLogin(ctx, user.ID)

	slog.Info("login successful",
		"user_id", user.ID,
		"college_id", user.CollegeID,
		"role", user.Role,
	)

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresAt:    time.Now().Add(15 * time.Minute),
		User: &UserInfo{
			ID:        user.ID,
			CollegeID: user.CollegeID,
			Email:     user.Email,
			FullName:  user.FullName,
			Role:      user.Role,
		},
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// RefreshToken — with family-based rotation and replay detection
// ════════════════════════════════════════════════════════════════════

type RefreshTokenRequest struct {
	RefreshToken string
}

type RefreshTokenResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func (s *Service) RefreshToken(ctx context.Context, req *RefreshTokenRequest) (*RefreshTokenResponse, error) {
	// Validate the refresh token JWT
	claims, err := iauth.ValidateToken(s.cfg.JWTPublicKey, req.RefreshToken)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid refresh token")
	}
	if claims.TokenType != iauth.RefreshToken {
		return nil, status.Error(codes.InvalidArgument, "not a refresh token")
	}

	// Look up the token in DB
	tokenHash := hashToken(req.RefreshToken)
	storedToken, err := s.userRepo.GetRefreshTokenByHash(ctx, tokenHash)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "refresh token not found")
	}

	// ── Replay Detection ────────────────────────────────────────
	// If this token has already been revoked, someone is trying to reuse it.
	// This means the family has been compromised → revoke ALL tokens in the family.
	if storedToken.RevokedAt != nil {
		slog.Error("REFRESH TOKEN REPLAY ATTACK DETECTED",
			"user_id", storedToken.UserID,
			"family_id", storedToken.FamilyID,
			"revoked_token_id", storedToken.ID,
		)

		// Nuclear option: revoke the entire family
		_ = s.userRepo.RevokeTokenFamily(ctx, storedToken.FamilyID)

		return nil, status.Error(codes.Unauthenticated,
			"Security alert: your session has been compromised. Please log in again.")
	}

	// Check expiry
	if time.Now().After(storedToken.ExpiresAt) {
		return nil, status.Error(codes.Unauthenticated, "refresh token has expired")
	}

	// ── Rotation: issue new tokens, revoke old ──────────────────
	user, err := s.userRepo.GetByID(ctx, storedToken.UserID)
	if err != nil {
		return nil, status.Error(codes.Internal, "user not found")
	}

	// Generate new access token
	newAccessToken, err := iauth.GenerateAccessToken(s.cfg.JWTPrivateKey, user.ID, user.CollegeID, user.Role)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to generate access token")
	}

	// Generate new refresh token (SAME family)
	newRefreshToken, err := iauth.GenerateRefreshToken(s.cfg.JWTPrivateKey, user.ID, storedToken.FamilyID)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to generate refresh token")
	}

	// Store new refresh token
	newTokenHash := hashToken(newRefreshToken)
	newExpiresAt := time.Now().Add(7 * 24 * time.Hour)
	newTokenID, err := s.userRepo.CreateRefreshToken(ctx, user.ID, newTokenHash, storedToken.FamilyID, newExpiresAt)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to store refresh token")
	}

	// Revoke old token (with forward pointer to the replacement)
	_ = s.userRepo.RevokeRefreshToken(ctx, storedToken.ID, newTokenID)

	slog.Debug("refresh token rotated",
		"user_id", user.ID,
		"family_id", storedToken.FamilyID,
		"old_token_id", storedToken.ID,
		"new_token_id", newTokenID,
	)

	return &RefreshTokenResponse{
		AccessToken:  newAccessToken,
		RefreshToken: newRefreshToken,
		ExpiresAt:    time.Now().Add(15 * time.Minute),
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// Logout — revokes the entire refresh token family
// ════════════════════════════════════════════════════════════════════

func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return status.Error(codes.Unauthenticated, "not authenticated")
	}

	// Parse the refresh token to get the family ID
	tokenClaims, err := iauth.ValidateToken(s.cfg.JWTPublicKey, refreshToken)
	if err != nil {
		// Even if the token is invalid, the user is already "logged out" on the client
		return nil
	}

	if tokenClaims.FamilyID != "" {
		_ = s.userRepo.RevokeTokenFamily(ctx, tokenClaims.FamilyID)
	}

	slog.Info("user logged out", "user_id", claims.UserID)
	return nil
}

// ════════════════════════════════════════════════════════════════════
// GetProfile — returns the authenticated user's profile
// ════════════════════════════════════════════════════════════════════

func (s *Service) GetProfile(ctx context.Context) (*UserInfo, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, status.Error(codes.Unauthenticated, "not authenticated")
	}

	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to retrieve profile")
	}

	return &UserInfo{
		ID:        user.ID,
		CollegeID: user.CollegeID,
		Email:     user.Email,
		FullName:  user.FullName,
		Role:      user.Role,
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// Push Notification Registration
// ════════════════════════════════════════════════════════════════════

type PushSubscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

func (s *Service) RegisterPushSubscription(ctx context.Context, sub *PushSubscription) error {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return status.Error(codes.Unauthenticated, "not authenticated")
	}

	// Store in Redis with user ID as key (overwrite existing)
	key := fmt.Sprintf("push:subscription:%s", claims.UserID)
	data := fmt.Sprintf(`{"endpoint":"%s","keys":{"p256dh":"%s","auth":"%s"}}`,
		sub.Endpoint, sub.P256dh, sub.Auth)

	if err := s.rdb.Set(ctx, key, data, 30*24*time.Hour).Err(); err != nil {
		return status.Error(codes.Internal, "failed to store push subscription")
	}

	slog.Info("push subscription registered", "user_id", claims.UserID)
	return nil
}

// ════════════════════════════════════════════════════════════════════
// Helpers
// ════════════════════════════════════════════════════════════════════

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
