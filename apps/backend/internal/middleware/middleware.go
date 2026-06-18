// Package middleware provides gRPC interceptors for logging, recovery,
// and authentication.
package middleware

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/attendsync/backend/internal/auth"
	"github.com/attendsync/backend/internal/config"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// contextKey is a private type to prevent context key collisions.
type contextKey string

const (
	// UserClaimsKey is the context key for authenticated user claims.
	UserClaimsKey contextKey = "user_claims"
)

// ── Public routes that don't require authentication ─────────────────

var publicMethods = map[string]bool{
	"/attendsync.auth.v1.AuthService/Login":          true,
	"/attendsync.auth.v1.AuthService/RefreshToken":   true,
	"/attendsync.auth.v1.AuthService/ForgotPassword": true,
	"/attendsync.auth.v1.AuthService/ResetPassword":  true,
	"/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo": true,
	"/grpc.health.v1.Health/Check": true,
}

// ── Logging Interceptor ─────────────────────────────────────────────

// LoggingInterceptor logs every gRPC unary call with method, duration, and status.
func LoggingInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		start := time.Now()

		resp, err := handler(ctx, req)

		duration := time.Since(start)
		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}

		slog.Info("gRPC request",
			"method", info.FullMethod,
			"duration_ms", duration.Milliseconds(),
			"status", code.String(),
		)

		return resp, err
	}
}

// StreamLoggingInterceptor logs gRPC stream calls.
func StreamLoggingInterceptor() grpc.StreamServerInterceptor {
	return func(
		srv interface{},
		stream grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		start := time.Now()

		err := handler(srv, stream)

		slog.Info("gRPC stream",
			"method", info.FullMethod,
			"duration_ms", time.Since(start).Milliseconds(),
			"is_server_stream", info.IsServerStream,
		)

		return err
	}
}

// ── Recovery Interceptor ────────────────────────────────────────────

// RecoveryInterceptor catches panics in gRPC handlers and returns Internal errors.
func RecoveryInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (resp interface{}, err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("panic recovered in gRPC handler",
					"method", info.FullMethod,
					"panic", r,
				)
				err = status.Errorf(codes.Internal, "internal server error")
			}
		}()
		return handler(ctx, req)
	}
}

// StreamRecoveryInterceptor catches panics in gRPC stream handlers.
func StreamRecoveryInterceptor() grpc.StreamServerInterceptor {
	return func(
		srv interface{},
		stream grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) (err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("panic recovered in gRPC stream",
					"method", info.FullMethod,
					"panic", r,
				)
				err = status.Errorf(codes.Internal, "internal server error")
			}
		}()
		return handler(srv, stream)
	}
}

// ── Auth Interceptor ────────────────────────────────────────────────

// AuthInterceptor validates JWT tokens on non-public gRPC methods.
func AuthInterceptor(cfg *config.Config) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		// Skip auth for public methods
		if publicMethods[info.FullMethod] {
			return handler(ctx, req)
		}

		claims, err := extractAndValidateClaims(ctx, cfg)
		if err != nil {
			return nil, err
		}

		// Add claims to context
		ctx = context.WithValue(ctx, UserClaimsKey, claims)
		return handler(ctx, req)
	}
}

// StreamAuthInterceptor validates JWT tokens on non-public gRPC streams.
func StreamAuthInterceptor(cfg *config.Config) grpc.StreamServerInterceptor {
	return func(
		srv interface{},
		stream grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		if publicMethods[info.FullMethod] {
			return handler(srv, stream)
		}

		claims, err := extractAndValidateClaims(stream.Context(), cfg)
		if err != nil {
			return err
		}

		// Wrap stream to inject claims into context
		wrappedStream := &authStream{
			ServerStream: stream,
			ctx:          context.WithValue(stream.Context(), UserClaimsKey, claims),
		}
		return handler(srv, wrappedStream)
	}
}

func extractAndValidateClaims(ctx context.Context, cfg *config.Config) (*auth.Claims, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Errorf(codes.Unauthenticated, "missing metadata")
	}

	authHeader := md.Get("authorization")
	if len(authHeader) == 0 {
		return nil, status.Errorf(codes.Unauthenticated, "missing authorization header")
	}

	token := strings.TrimPrefix(authHeader[0], "Bearer ")
	if token == authHeader[0] {
		return nil, status.Errorf(codes.Unauthenticated, "invalid authorization format")
	}

	claims, err := auth.ValidateToken(cfg.JWTPublicKey, token)
	if err != nil {
		return nil, status.Errorf(codes.Unauthenticated, "invalid token: %v", err)
	}

	if claims.TokenType != auth.AccessToken {
		return nil, status.Errorf(codes.Unauthenticated, "invalid token type")
	}

	return claims, nil
}

// GetClaims extracts claims from the gRPC context. Returns nil if not authenticated.
func GetClaims(ctx context.Context) *auth.Claims {
	claims, ok := ctx.Value(UserClaimsKey).(*auth.Claims)
	if !ok {
		return nil
	}
	return claims
}

// RequireRole checks that the authenticated user has the required role.
func RequireRole(ctx context.Context, requiredRole string) error {
	claims := GetClaims(ctx)
	if claims == nil {
		return status.Errorf(codes.Unauthenticated, "not authenticated")
	}
	if claims.Role != requiredRole {
		return status.Errorf(codes.PermissionDenied, "requires %s role", requiredRole)
	}
	return nil
}

// RequireAnyRole checks that the authenticated user has any of the required roles.
func RequireAnyRole(ctx context.Context, roles ...string) error {
	claims := GetClaims(ctx)
	if claims == nil {
		return status.Errorf(codes.Unauthenticated, "not authenticated")
	}
	for _, role := range roles {
		if claims.Role == role {
			return nil
		}
	}
	return status.Errorf(codes.PermissionDenied, "insufficient permissions")
}

// authStream wraps grpc.ServerStream to inject authenticated context.
type authStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *authStream) Context() context.Context {
	return s.ctx
}
