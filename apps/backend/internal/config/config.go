// Package config handles loading and validating application configuration
// from environment variables and .env files.
package config

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all application configuration values.
type Config struct {
	// Environment: "development", "staging", "production"
	Env string

	// Server ports
	GRPCPort int
	HTTPPort int

	// Database
	DatabaseURL string

	// Redis
	RedisURL string

	// JWT keys
	JWTPrivateKey *rsa.PrivateKey
	JWTPublicKey  *rsa.PublicKey
	JWTAccessTTL  time.Duration

	// VAPID (Web Push)
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	VAPIDSubject    string

	// IP Intelligence
	IPIntelAPIKey  string
	IPIntelProvider string // "ip-api", "ipqualityscore", "ipinfo"

	// CORS allowed origins
	AllowedOrigins []string

	// Object Storage
	S3Endpoint  string
	S3Bucket    string
	S3AccessKey string
	S3SecretKey string
	S3Region    string
}

// Load reads configuration from environment variables.
// In development, it also loads from .env files.
func Load() (*Config, error) {
	// Load .env file if it exists (ignore error in production)
	_ = godotenv.Load()

	cfg := &Config{
		Env:             getEnv("ENV", "development"),
		GRPCPort:        getEnvInt("GRPC_PORT", 8080),
		HTTPPort:        getEnvInt("HTTP_PORT", 8081),
		DatabaseURL:     mustGetEnv("DATABASE_URL"),
		RedisURL:        mustGetEnv("REDIS_URL"),
		VAPIDPublicKey:  getEnv("VAPID_PUBLIC_KEY", ""),
		VAPIDPrivateKey: getEnv("VAPID_PRIVATE_KEY", ""),
		VAPIDSubject:    getEnv("VAPID_SUBJECT", "mailto:admin@college.edu"),
		IPIntelAPIKey:   getEnv("IP_INTEL_API_KEY", ""),
		IPIntelProvider: getEnv("IP_INTEL_PROVIDER", "ip-api"),
		S3Endpoint:      getEnv("S3_ENDPOINT", "http://localhost:9000"),
		S3Bucket:        getEnv("S3_BUCKET", "attendsync-documents"),
		S3AccessKey:     getEnv("MINIO_ACCESS_KEY", "minioadmin"),
		S3SecretKey:     getEnv("MINIO_SECRET_KEY", "minioadmin"),
		S3Region:        getEnv("S3_REGION", "us-east-1"),
		AllowedOrigins: []string{
			getEnv("STUDENT_PWA_URL", "http://localhost:3000"),
			getEnv("FACULTY_WEB_URL", "http://localhost:3001"),
			getEnv("ADMIN_WEB_URL", "http://localhost:3002"),
		},
	}

	// Load JWT keys
	privateKeyPath := getEnv("JWT_PRIVATE_KEY_PATH", "./infra/secrets/jwt_private.pem")
	publicKeyPath := getEnv("JWT_PUBLIC_KEY_PATH", "./infra/secrets/jwt_public.pem")

	privateKey, err := loadRSAPrivateKey(privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load JWT private key: %w", err)
	}
	cfg.JWTPrivateKey = privateKey

	publicKey, err := loadRSAPublicKey(publicKeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load JWT public key: %w", err)
	}
	cfg.JWTPublicKey = publicKey

	// Parse JWT Access TTL
	ttlStr := getEnv("JWT_ACCESS_TTL", "15m")
	ttl, err := time.ParseDuration(ttlStr)
	if err != nil {
		ttl = 15 * time.Minute
	}
	cfg.JWTAccessTTL = ttl

	return cfg, nil
}

// ── Helpers ─────────────────────────────────────────────────────────

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return fallback
}

func mustGetEnv(key string) string {
	val := os.Getenv(key)
	if val == "" {
		// In development, provide sensible defaults
		switch key {
		case "DATABASE_URL":
			return "postgres://attendsync_user:attendsync_dev_password_change_me@localhost:5432/attendsync?sslmode=disable"
		case "REDIS_URL":
			return "redis://:redis_dev_password_change_me@localhost:6379/0"
		default:
			fmt.Fprintf(os.Stderr, "FATAL: required environment variable %s is not set\n", key)
			os.Exit(1)
		}
	}
	return val
}

func loadRSAPrivateKey(path string) (*rsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading file %s: %w", path, err)
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block found in %s", path)
	}

	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		// Try PKCS1 as fallback
		rsaKey, err2 := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err2 != nil {
			return nil, fmt.Errorf("parsing private key: PKCS8=%v, PKCS1=%v", err, err2)
		}
		return rsaKey, nil
	}

	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("key is not RSA")
	}
	return rsaKey, nil
}

func loadRSAPublicKey(path string) (*rsa.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading file %s: %w", path, err)
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block found in %s", path)
	}

	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing public key: %w", err)
	}

	rsaKey, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("key is not RSA")
	}
	return rsaKey, nil
}
