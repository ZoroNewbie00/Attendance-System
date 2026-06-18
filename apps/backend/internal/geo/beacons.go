package geo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type BeaconService struct {
	db *pgxpool.Pool
}

func NewBeaconService(db *pgxpool.Pool) *BeaconService {
	return &BeaconService{db: db}
}

type BeaconInfo struct {
	ID        string `json:"id"`
	RoomLabel string `json:"room_label"`
	UUID      string `json:"uuid"`
	Major     int    `json:"major"`
	Minor     int    `json:"minor"`
}

// GetActiveBeacons fetches active BLE beacons for the PWA/Apps to scan for.
func (s *BeaconService) GetActiveBeacons(ctx context.Context) ([]BeaconInfo, error) {
	query := `
		SELECT id, room_label, uuid, major, minor 
		FROM ble_beacons 
		WHERE is_active = TRUE
	`
	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed querying beacons: %w", err)
	}
	defer rows.Close()

	var beacons []BeaconInfo
	for rows.Next() {
		var b BeaconInfo
		if err := rows.Scan(&b.ID, &b.RoomLabel, &b.UUID, &b.Major, &b.Minor); err != nil {
			return nil, err
		}
		beacons = append(beacons, b)
	}
	return beacons, nil
}

// ValidateStudentBeacon determines if a student's detected beacon matches the room expected for the session.
// In actual integration, a session would have a linked room_id, and we compare what beacon they saw vs what beacon was expected.
func (s *BeaconService) ValidateStudentBeacon(ctx context.Context, reportedUUID string, reportedMajor, reportedMinor int, expectedRoomLabel string) (bool, error) {
	query := `
		SELECT COUNT(*)
		FROM ble_beacons
		WHERE uuid = $1 AND major = $2 AND minor = $3 AND room_label = $4 AND is_active = TRUE
	`
	var count int
	err := s.db.QueryRow(ctx, query, reportedUUID, reportedMajor, reportedMinor, expectedRoomLabel).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
