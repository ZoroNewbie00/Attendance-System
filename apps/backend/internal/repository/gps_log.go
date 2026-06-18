package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// GPSLogRepo handles the GPS audit trail for anti-spoofing forensics.
type GPSLogRepo struct {
	db *pgxpool.Pool
}

func NewGPSLogRepo(db *pgxpool.Pool) *GPSLogRepo {
	return &GPSLogRepo{db: db}
}

// GPSLogEntry represents a row in gps_logs — the permanent audit trail.
type GPSLogEntry struct {
	ID               string
	SessionID        string
	StudentID        string
	Latitude         float64
	Longitude        float64
	Accuracy         float64
	Altitude         *float64
	Speed            *float64
	Heading          *float64
	IsMockLocation   bool
	ProviderType     string // "GPS", "NETWORK", "FUSED"
	BatteryLevel     *int
	CapturedAt       time.Time
	ReceivedAt       time.Time
}

// Insert stores a GPS log entry for forensic auditing.
func (r *GPSLogRepo) Insert(ctx context.Context, entry *GPSLogEntry) error {
	query := `
		INSERT INTO gps_logs (
			id, session_id, student_id, latitude, longitude, accuracy,
			altitude, speed, heading, is_mock_location, provider_type,
			battery_level, captured_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`

	_, err := r.db.Exec(ctx, query,
		entry.ID, entry.SessionID, entry.StudentID,
		entry.Latitude, entry.Longitude, entry.Accuracy,
		entry.Altitude, entry.Speed, entry.Heading,
		entry.IsMockLocation, entry.ProviderType,
		entry.BatteryLevel, entry.CapturedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting GPS log: %w", err)
	}
	return nil
}

// GetBySessionAndStudent retrieves GPS logs for forensic review.
func (r *GPSLogRepo) GetBySessionAndStudent(ctx context.Context, sessionID, studentID string) ([]GPSLogEntry, error) {
	query := `
		SELECT id, session_id, student_id, latitude, longitude, accuracy,
		       altitude, speed, heading, is_mock_location, provider_type,
		       battery_level, captured_at, received_at
		FROM gps_logs
		WHERE session_id = $1 AND student_id = $2
		ORDER BY captured_at ASC`

	rows, err := r.db.Query(ctx, query, sessionID, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []GPSLogEntry
	for rows.Next() {
		var e GPSLogEntry
		if err := rows.Scan(
			&e.ID, &e.SessionID, &e.StudentID,
			&e.Latitude, &e.Longitude, &e.Accuracy,
			&e.Altitude, &e.Speed, &e.Heading,
			&e.IsMockLocation, &e.ProviderType,
			&e.BatteryLevel, &e.CapturedAt, &e.ReceivedAt,
		); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// AuditLogRepo handles the admin audit trail.
type AuditLogRepo struct {
	db *pgxpool.Pool
}

func NewAuditLogRepo(db *pgxpool.Pool) *AuditLogRepo {
	return &AuditLogRepo{db: db}
}

// LogAction writes an admin audit entry.
func (r *AuditLogRepo) LogAction(ctx context.Context, actorID, action, targetType, targetID string, details interface{}) error {
	query := `
		INSERT INTO audit_logs (id, actor_id, action, target_type, target_id, details)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5)`

	_, err := r.db.Exec(ctx, query, actorID, action, targetType, targetID, details)
	return err
}
