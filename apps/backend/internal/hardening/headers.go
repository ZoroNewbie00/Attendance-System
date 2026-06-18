// Package hardening provides security middleware for HTTP and gRPC endpoints.
package hardening

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// SecurityHeaders returns HTTP middleware that sets comprehensive security headers.
func SecurityHeaders(env string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// ── Content Security Policy ─────────────────────────────
			cspDirectives := []string{
				"default-src 'self'",
				"script-src 'self'",
				"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
				"font-src 'self' https://fonts.gstatic.com",
				"img-src 'self' data: blob:",
				"connect-src 'self' ws: wss:",
				"frame-ancestors 'none'",
				"base-uri 'self'",
				"form-action 'self'",
				"object-src 'none'",
				"worker-src 'self' blob:",
			}
			if env == "development" {
				// Allow hot-reload and dev tools
				cspDirectives[1] = "script-src 'self' 'unsafe-eval' 'unsafe-inline'"
				cspDirectives[4] = "connect-src 'self' ws: wss: http://localhost:*"
			}
			w.Header().Set("Content-Security-Policy", strings.Join(cspDirectives, "; "))

			// ── Transport Security ──────────────────────────────────
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains; preload")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("X-XSS-Protection", "0") // Disabled — CSP is the modern approach
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

			// ── Permissions Policy (disable dangerous APIs) ─────────
			permissionsPolicy := strings.Join([]string{
				"camera=()",
				"microphone=()",
				"payment=()",
				"usb=()",
				"accelerometer=(self)",
				"gyroscope=(self)",
				"geolocation=(self)", // allow for our own origin
			}, ", ")
			w.Header().Set("Permissions-Policy", permissionsPolicy)

			// ── CORS (handled by Envoy in production) ───────────────
			if env == "development" {
				origin := r.Header.Get("Origin")
				if origin != "" {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID")
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Max-Age", "3600")
				}
				if r.Method == "OPTIONS" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequestID adds a unique request ID to every request for tracing.
func RequestID() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := r.Header.Get("X-Request-ID")
			if requestID == "" {
				requestID = fmt.Sprintf("%d", time.Now().UnixNano())
			}
			w.Header().Set("X-Request-ID", requestID)
			next.ServeHTTP(w, r)
		})
	}
}

// CacheControl sets appropriate cache headers based on content type.
func CacheControl() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path

			switch {
			case strings.HasPrefix(path, "/api/"):
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
			case strings.HasSuffix(path, ".js"), strings.HasSuffix(path, ".css"):
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			case strings.HasSuffix(path, ".html"):
				w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			default:
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}

			next.ServeHTTP(w, r)
		})
	}
}
