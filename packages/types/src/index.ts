// @attendsync/types — Generated types from Protobuf
// Run `pnpm proto:generate` from the workspace root to regenerate.

// Re-export generated types once proto generation is run:
// export * from '../gen/attendance/v1/attendance_pb';
// export * from '../gen/auth/v1/auth_pb';
// export * from '../gen/admin/v1/admin_pb';

// Manual type definitions for non-proto types:

export type UserRole = 'ADMIN' | 'PROFESSOR' | 'STUDENT';

export type AttendanceStatus =
	| 'PRESENT'
	| 'ABSENT'
	| 'REJECTED'
	| 'FLAGGED'
	| 'EXCUSED'
	| 'MANUALLY_MARKED'
	| 'EARLY_DEPARTURE';

export type SessionStatus = 'OPEN' | 'CLOSED' | 'EXPIRED' | 'CANCELLED';

export type LeaveStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'CANCELLED';

export type LeaveType = 'MEDICAL' | 'SPORTS' | 'UNIVERSITY_EVENT' | 'BEREAVEMENT' | 'OTHER';

export type ValidationMethod = 'GPS' | 'GPS_WIFI' | 'GPS_BLE' | 'QR_FALLBACK' | 'MANUAL';

export type RejectionReason =
	| 'OUT_OF_RANGE'
	| 'GPS_ACCURACY_WEAK'
	| 'VELOCITY_ANOMALY'
	| 'DEVICE_MISMATCH'
	| 'RATE_LIMIT_EXCEEDED'
	| 'TOKEN_ALREADY_USED'
	| 'TOKEN_INVALID'
	| 'SESSION_EXPIRED'
	| 'MOCK_LOCATION_SUSPECTED'
	| 'VPN_DETECTED'
	| 'GEO_IP_MISMATCH'
	| 'GEO_IP_WARNING';

export interface ScheduleSlot {
	id: string;
	courseCode: string;
	courseName: string;
	professorName: string;
	roomLabel: string;
	startTime: string;
	endTime: string;
	dayOfWeek: number;
	isOverridden: boolean;
	overrideType?: string;
}

export interface AttendanceSummary {
	courseId: string;
	courseName: string;
	totalSessions: number;
	presentCount: number;
	absentCount: number;
	excusedCount: number;
	attendancePct: number;
	isShort: boolean;
	sessionsNeeded: number;
}
