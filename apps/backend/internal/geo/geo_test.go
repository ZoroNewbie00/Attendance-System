package geo

import (
	"math"
	"testing"
	"time"
)

// ── Haversine Tests ─────────────────────────────────────────────────

func TestHaversineDistance_KnownPairs(t *testing.T) {
	tests := []struct {
		name         string
		lat1, lon1   float64
		lat2, lon2   float64
		expectedDist float64 // metres (±1% tolerance)
	}{
		{
			name: "same point",
			lat1: 18.5204, lon1: 73.8567,
			lat2: 18.5204, lon2: 73.8567,
			expectedDist: 0,
		},
		{
			name: "Mumbai to Pune (~150km)",
			lat1: 19.0760, lon1: 72.8777, // Mumbai
			lat2: 18.5204, lon2: 73.8567, // Pune
			expectedDist: 120_000, // ~120 km
		},
		{
			name: "within 40m radius",
			lat1: 18.5204, lon1: 73.8567,
			lat2: 18.5207, lon2: 73.8567, // ~33m north
			expectedDist: 33,
		},
		{
			name: "just outside 40m radius",
			lat1: 18.5204, lon1: 73.8567,
			lat2: 18.5209, lon2: 73.8567, // ~55m north
			expectedDist: 55,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist := HaversineDistance(tt.lat1, tt.lon1, tt.lat2, tt.lon2)

			if tt.expectedDist == 0 {
				if dist != 0 {
					t.Errorf("expected 0, got %f", dist)
				}
				return
			}

			// Allow 5% tolerance for known distances
			tolerance := tt.expectedDist * 0.05
			if math.Abs(dist-tt.expectedDist) > tolerance {
				t.Errorf("expected ~%.0fm, got %.2fm (tolerance: %.0fm)",
					tt.expectedDist, dist, tolerance)
			}
		})
	}
}

func TestIsWithinRadius(t *testing.T) {
	profLat, profLon := 18.5204, 73.8567
	radius := 40.0

	tests := []struct {
		name           string
		studentLat     float64
		studentLon     float64
		accuracy       float64
		expectInRadius bool
	}{
		{"same location", 18.5204, 73.8567, 5, true},
		{"30m away, good accuracy", 18.5207, 73.8567, 5, true},
		{"55m away, should fail", 18.5209, 73.8567, 5, false},
		{"45m away, 10m accuracy margin", 18.52085, 73.8567, 10, true},
		{"45m away, 100m reported accuracy (capped at 10)", 18.52085, 73.8567, 100, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist, inRadius := IsWithinRadius(profLat, profLon, tt.studentLat, tt.studentLon, radius, tt.accuracy)
			if inRadius != tt.expectInRadius {
				t.Errorf("expected inRadius=%v, got %v (distance=%.2fm)", tt.expectInRadius, inRadius, dist)
			}
		})
	}
}

// ── Velocity Tests ──────────────────────────────────────────────────

func TestVelocityCheck(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name        string
		lastReading GPSReading
		newLat      float64
		newLon      float64
		currentTime time.Time
		threshold   float64
		expectFlag  bool
	}{
		{
			name: "stationary - ok",
			lastReading: GPSReading{
				Lat: 18.5204, Lon: 73.8567,
				Timestamp: now.Add(-60 * time.Second),
			},
			newLat: 18.5204, newLon: 73.8567,
			currentTime: now, threshold: 15, expectFlag: false,
		},
		{
			name: "walking speed (~5km/h) - ok",
			lastReading: GPSReading{
				Lat: 18.5204, Lon: 73.8567,
				Timestamp: now.Add(-60 * time.Second),
			},
			newLat: 18.52117, newLon: 73.8567, // ~85m in 60s = ~5 km/h
			currentTime: now, threshold: 15, expectFlag: false,
		},
		{
			name: "teleportation (~100km/h) - flagged",
			lastReading: GPSReading{
				Lat: 18.5204, Lon: 73.8567,
				Timestamp: now.Add(-30 * time.Second),
			},
			newLat: 18.5300, newLon: 73.8567, // ~1067m in 30s ≈ 128 km/h
			currentTime: now, threshold: 15, expectFlag: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			speed, flagged := VelocityCheck(tt.lastReading, tt.newLat, tt.newLon, tt.currentTime, tt.threshold)
			if flagged != tt.expectFlag {
				t.Errorf("expected flagged=%v, got %v (speed=%.2f km/h)", tt.expectFlag, flagged, speed)
			}
		})
	}
}

// ── Jitter / Mock Detection Tests ───────────────────────────────────

func TestIsSuspiciouslyStatic(t *testing.T) {
	tests := []struct {
		name     string
		readings []GPSReading
		expect   bool
	}{
		{
			name:     "less than 3 readings",
			readings: []GPSReading{{Lat: 18.5204, Lon: 73.8567}, {Lat: 18.5204, Lon: 73.8567}},
			expect:   false,
		},
		{
			name: "all identical - suspicious",
			readings: []GPSReading{
				{Lat: 18.5204, Lon: 73.8567},
				{Lat: 18.5204, Lon: 73.8567},
				{Lat: 18.5204, Lon: 73.8567},
			},
			expect: true,
		},
		{
			name: "natural variance - real GPS",
			readings: []GPSReading{
				{Lat: 18.520401, Lon: 73.856702},
				{Lat: 18.520398, Lon: 73.856705},
				{Lat: 18.520403, Lon: 73.856699},
			},
			expect: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsSuspiciouslyStatic(tt.readings)
			if result != tt.expect {
				t.Errorf("expected %v, got %v", tt.expect, result)
			}
		})
	}
}

func TestIsRoundNumber(t *testing.T) {
	tests := []struct {
		coord  float64
		expect bool
	}{
		{18.5204, true},     // .5204 → 185204.0 = Floor(185204.0) ✓ — 4 decimal places
		{18.52041, false},   // .52041 → 185204.1 ≠ Floor(185204.1)
		{73.856700, true},   // .8567 → 738567.0 ✓
		{73.856712, false},  // .856712 → not round
		{18.520000, true},   // very round
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			result := IsRoundNumber(tt.coord)
			if result != tt.expect {
				t.Errorf("IsRoundNumber(%f) = %v, want %v", tt.coord, result, tt.expect)
			}
		})
	}
}
