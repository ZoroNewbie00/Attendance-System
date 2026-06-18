package geo

import "math"

// IsSuspiciouslyStatic checks if the last N GPS readings are bit-for-bit identical,
// indicating a software-emulated (mocked) location rather than real GPS hardware.
//
// Layer 7: Real GPS hardware always produces slight natural variance due to
// atmospheric interference and satellite drift. Perfectly static readings
// across multiple submissions are a strong signal of location spoofing.
//
// Requires at least 3 readings to make a determination.
func IsSuspiciouslyStatic(readings []GPSReading) bool {
	if len(readings) < 3 {
		return false // not enough data
	}

	first := readings[0]
	for _, r := range readings[1:] {
		if r.Lat != first.Lat || r.Lon != first.Lon {
			return false // variance detected — real GPS
		}
	}

	return true // all identical — likely mocked
}

// IsRoundNumber checks if a GPS coordinate has suspiciously round decimal values.
// Real GPS hardware never produces perfectly round coordinates like 18.520000
// or 73.856000 — the last 4 decimal places are always noisy.
//
// Layer 7 sub-check: coordinates with 4+ trailing zero decimal digits are flagged.
func IsRoundNumber(coord float64) bool {
	// Check if the last 4 decimal places are all zero
	// 18.5204 → 185204.0 → Floor check
	// 18.520000 → 185200.0 → would match
	shifted := coord * 10000.0
	return shifted == math.Floor(shifted)
}

// HasSuspiciousCoordinates checks both lat and lon for round-number patterns.
func HasSuspiciousCoordinates(lat, lon float64) bool {
	return IsRoundNumber(lat) && IsRoundNumber(lon)
}
