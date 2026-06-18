// Package security provides IP intelligence, rate limiting, and device fingerprint validation.
package security

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/attendsync/backend/internal/geo"
	"github.com/redis/go-redis/v9"
)

// ── IP Intelligence (Layer 8) ───────────────────────────────────────

// IPIntelligence holds the result of an IP intelligence lookup.
type IPIntelligence struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	IsVPN   bool    `json:"vpn"`
	IsProxy bool    `json:"proxy"`
	IsTor   bool    `json:"tor"`
	ISP     string  `json:"isp"`
	Country string  `json:"country"`
	City    string  `json:"city"`
}

// IPCheckResult is the decision from the IP intelligence check.
type IPCheckResult struct {
	Action     string  // "PASS", "SOFT_FLAG", "HARD_REJECT"
	Reason     string  // "VPN_DETECTED", "GEO_IP_MISMATCH", "GEO_IP_WARNING"
	DistanceKm float64
}

// CheckIPIntelligence performs the tiered IP geo-distance check.
// Layer 8: VPN/Proxy/Tor → hard reject. Distance from campus → tiered decision.
func CheckIPIntelligence(
	ctx context.Context,
	rdb *redis.Client,
	ip string,
	campusLat, campusLon float64,
	apiKey, provider string,
) (*IPCheckResult, error) {
	const (
		softFlagKm  = 10.0
		hardRejectKm = 100.0
		cacheTTL     = 5 * time.Minute
	)

	// 1. Check Redis cache first
	cacheKey := fmt.Sprintf("ipcheck:%s", ip)
	cached, err := rdb.Get(ctx, cacheKey).Bytes()
	if err == nil {
		var result IPCheckResult
		if json.Unmarshal(cached, &result) == nil {
			return &result, nil
		}
	}

	// 2. Call IP intelligence API
	intel, err := fetchIPIntelligence(ip, apiKey, provider)
	if err != nil {
		slog.Warn("IP intelligence API call failed, allowing through",
			"ip", ip, "error", err)
		// Fail open for IP check only — other layers still validate
		return &IPCheckResult{Action: "PASS", Reason: "IP_CHECK_UNAVAILABLE"}, nil
	}

	// 3. VPN/Proxy/Tor — hard reject
	if intel.IsVPN || intel.IsProxy || intel.IsTor {
		result := &IPCheckResult{Action: "HARD_REJECT", Reason: "VPN_DETECTED"}
		cacheResult(ctx, rdb, cacheKey, result, cacheTTL)
		return result, nil
	}

	// 4. Compute distance from campus
	distKm := geo.HaversineDistance(campusLat, campusLon, intel.Lat, intel.Lon) / 1000.0

	var result *IPCheckResult
	switch {
	case distKm > hardRejectKm:
		result = &IPCheckResult{Action: "HARD_REJECT", Reason: "GEO_IP_MISMATCH", DistanceKm: distKm}
	case distKm > softFlagKm:
		result = &IPCheckResult{Action: "SOFT_FLAG", Reason: "GEO_IP_WARNING", DistanceKm: distKm}
	default:
		result = &IPCheckResult{Action: "PASS", DistanceKm: distKm}
	}

	cacheResult(ctx, rdb, cacheKey, result, cacheTTL)
	return result, nil
}

func fetchIPIntelligence(ip, apiKey, provider string) (*IPIntelligence, error) {
	var url string
	switch provider {
	case "ipqualityscore":
		url = fmt.Sprintf("https://ipqualityscore.com/api/json/ip/%s/%s?strictness=1", apiKey, ip)
	default: // ip-api
		url = fmt.Sprintf("http://ip-api.com/json/%s?fields=status,lat,lon,isp,country,city,proxy,hosting", ip)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("IP API request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading IP API response: %w", err)
	}

	var intel IPIntelligence
	if err := json.Unmarshal(body, &intel); err != nil {
		return nil, fmt.Errorf("parsing IP API response: %w", err)
	}

	return &intel, nil
}

func cacheResult(ctx context.Context, rdb *redis.Client, key string, result *IPCheckResult, ttl time.Duration) {
	data, err := json.Marshal(result)
	if err != nil {
		return
	}
	_ = rdb.Set(ctx, key, data, ttl).Err()
}

// ── Rate Limiting (Layer 5) ─────────────────────────────────────────

// RateLimiter provides sliding-window rate limiting backed by Redis.
type RateLimiter struct {
	rdb *redis.Client
}

// NewRateLimiter creates a new RateLimiter.
func NewRateLimiter(rdb *redis.Client) *RateLimiter {
	return &RateLimiter{rdb: rdb}
}

// Check returns true if the request is allowed, false if rate-limited.
// key: unique identifier (e.g. "mark:{student_id}:{session_id}")
// maxAttempts: maximum number of requests allowed in the window
// window: time window for the sliding window
func (rl *RateLimiter) Check(ctx context.Context, key string, maxAttempts int, window time.Duration) (bool, int, error) {
	now := time.Now()
	windowStart := now.Add(-window)

	pipe := rl.rdb.Pipeline()

	// Remove entries outside the window
	pipe.ZRemRangeByScore(ctx, key, "0", fmt.Sprintf("%d", windowStart.UnixNano()))

	// Count entries in the current window
	countCmd := pipe.ZCard(ctx, key)

	// Add current request
	pipe.ZAdd(ctx, key, redis.Z{
		Score:  float64(now.UnixNano()),
		Member: fmt.Sprintf("%d", now.UnixNano()),
	})

	// Set TTL on the key
	pipe.Expire(ctx, key, window)

	_, err := pipe.Exec(ctx)
	if err != nil {
		return false, 0, fmt.Errorf("rate limiter pipeline: %w", err)
	}

	count := int(countCmd.Val())
	remaining := maxAttempts - count

	if count >= maxAttempts {
		return false, 0, nil
	}

	return true, remaining, nil
}

// ── Device Fingerprint (Layer 4) ────────────────────────────────────

// ValidateDeviceFingerprint checks if the submitted fingerprint matches the registered one.
func ValidateDeviceFingerprint(registeredFingerprint, submittedFingerprint string) bool {
	if registeredFingerprint == "" {
		// Device not yet registered — first login
		return true
	}
	return registeredFingerprint == submittedFingerprint
}
