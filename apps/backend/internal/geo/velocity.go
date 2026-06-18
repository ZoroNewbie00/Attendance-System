package geo

import "time"

// GPSReading represents a timestamped GPS coordinate.
type GPSReading struct {
	Lat       float64
	Lon       float64
	Accuracy  float64
	Timestamp time.Time
}

// VelocityCheck determines if a student could have physically moved from
// their last known position to a new position in the elapsed time.
//
// Layer 3: If implied speed exceeds thresholdKmh (default 15 km/h — a brisk run),
// the attendance mark should be flagged as VELOCITY_ANOMALY.
//
// Returns implied speed in km/h and whether it exceeds the threshold.
func VelocityCheck(lastReading GPSReading, newLat, newLon float64, currentTime time.Time, thresholdKmh float64) (float64, bool) {
	timeDeltaSecs := currentTime.Sub(lastReading.Timestamp).Seconds()

	// Guard against division by zero or very small time deltas
	if timeDeltaSecs < 1.0 {
		return 0, false // too close together to measure — allow
	}

	distanceMoved := HaversineDistance(lastReading.Lat, lastReading.Lon, newLat, newLon)
	impliedSpeedKmh := (distanceMoved / timeDeltaSecs) * 3.6

	return impliedSpeedKmh, impliedSpeedKmh > thresholdKmh
}
