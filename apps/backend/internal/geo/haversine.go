// Package geo provides geospatial utilities for proximity-based attendance validation.
// Implements Haversine distance calculation, velocity impossibility checks,
// GPS jitter/mock location detection, and coordinate round-number detection.
package geo

import "math"

const (
	// EarthRadiusMetres is the mean radius of the Earth.
	EarthRadiusMetres = 6_371_000.0
)

// HaversineDistance computes the great-circle distance in metres between
// two GPS coordinates (latitude/longitude in decimal degrees).
//
// This is the primary distance check (Layer 1) for attendance validation.
// Accuracy: ~0.5% for typical surface distances.
func HaversineDistance(lat1, lon1, lat2, lon2 float64) float64 {
	phi1 := lat1 * math.Pi / 180.0
	phi2 := lat2 * math.Pi / 180.0
	deltaPhi := (lat2 - lat1) * math.Pi / 180.0
	deltaLambda := (lon2 - lon1) * math.Pi / 180.0

	a := math.Sin(deltaPhi/2)*math.Sin(deltaPhi/2) +
		math.Cos(phi1)*math.Cos(phi2)*
			math.Sin(deltaLambda/2)*math.Sin(deltaLambda/2)

	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))

	return EarthRadiusMetres * c
}

// IsWithinRadius checks if two GPS points are within the given radius (in metres).
// accuracyMargin is capped at 10m to prevent abuse via reported high-accuracy values.
func IsWithinRadius(profLat, profLon, studentLat, studentLon, radiusMetres, studentAccuracy float64) (float64, bool) {
	distance := HaversineDistance(profLat, profLon, studentLat, studentLon)

	// Cap accuracy margin at 10m to prevent abuse
	margin := math.Min(studentAccuracy, 10.0)

	return distance, distance <= (radiusMetres + margin)
}
