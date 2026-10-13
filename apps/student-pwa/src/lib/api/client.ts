// API Client — handles all communication with the AttendSync backend.
// All requests use relative URLs (/api/*) which are proxied to the Go backend
// by the SvelteKit server hook (hooks.server.ts). This ensures:
// 1. No CORS issues (same-origin requests)
// 2. Client IP forwarding via X-Forwarded-For
// 3. SSE stream passthrough

const API_BASE = ''; // Relative — proxied by SvelteKit hooks.server.ts

type HttpMethod = 'GET' | 'POST' | 'PUT' | 'DELETE' | 'PATCH';

interface ApiError {
	code: number;
	message: string;
}

class ApiClient {
	private accessToken: string | null = null;
	private refreshToken: string | null = null;
	private refreshPromise: Promise<void> | null = null;

	constructor() {
		// Hydrate from localStorage
		if (typeof window !== 'undefined') {
			this.accessToken = localStorage.getItem('access_token');
			this.refreshToken = localStorage.getItem('refresh_token');
		}
	}

	setTokens(access: string, refresh: string) {
		this.accessToken = access;
		this.refreshToken = refresh;
		if (typeof window !== 'undefined') {
			localStorage.setItem('access_token', access);
			localStorage.setItem('refresh_token', refresh);
		}
	}

	clearTokens() {
		this.accessToken = null;
		this.refreshToken = null;
		if (typeof window !== 'undefined') {
			localStorage.removeItem('access_token');
			localStorage.removeItem('refresh_token');
			localStorage.removeItem('user');
		}
	}

	getAccessToken(): string | null {
		return this.accessToken;
	}

	isAuthenticated(): boolean {
		return !!this.accessToken;
	}

	async request<T>(method: HttpMethod, path: string, body?: unknown): Promise<T> {
		const headers: Record<string, string> = {
			'Content-Type': 'application/json',
		};

		if (this.accessToken) {
			headers['Authorization'] = `Bearer ${this.accessToken}`;
		}

		const response = await fetch(`${API_BASE}${path}`, {
			method,
			headers,
			body: body ? JSON.stringify(body) : undefined,
		});

		if (response.status === 401 && this.refreshToken) {
			// Try to refresh the token
			await this.refreshAccessToken();
			// Retry the original request
			headers['Authorization'] = `Bearer ${this.accessToken}`;
			const retryResponse = await fetch(`${API_BASE}${path}`, {
				method,
				headers,
				body: body ? JSON.stringify(body) : undefined,
			});
			if (!retryResponse.ok) {
				const error = await retryResponse.json().catch(() => ({ message: 'Request failed' }));
				throw new Error(error.message || `HTTP ${retryResponse.status}`);
			}
			return retryResponse.json();
		}

		if (!response.ok) {
			const error = await response.json().catch(() => ({ message: 'Request failed' }));
			throw new Error(error.message || `HTTP ${response.status}`);
		}

		return response.json();
	}

	private async refreshAccessToken(): Promise<void> {
		// Deduplicate concurrent refresh attempts
		if (this.refreshPromise) {
			return this.refreshPromise;
		}

		this.refreshPromise = (async () => {
			try {
				const response = await fetch(`${API_BASE}/api/auth/refresh`, {
					method: 'POST',
					headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify({ refresh_token: this.refreshToken }),
				});

				if (!response.ok) {
					// Refresh failed → force logout
					this.clearTokens();
					if (typeof window !== 'undefined') {
						window.location.href = '/login';
					}
					throw new Error('Session expired. Please log in again.');
				}

				const data = await response.json();
				this.setTokens(data.access_token, data.refresh_token);
			} finally {
				this.refreshPromise = null;
			}
		})();

		return this.refreshPromise;
	}

	// ── Auth Endpoints ──────────────────────────────────────────────

	async login(collegeId: string, password: string, deviceFingerprint: string) {
		const data = await this.request<{
			access_token: string;
			refresh_token: string;
			expires_at: string;
			user: {
				id: string;
				college_id: string;
				email: string;
				full_name: string;
				role: string;
			};
		}>('POST', '/api/auth/login', {
			college_id: collegeId,
			password,
			device_fingerprint: deviceFingerprint,
		});

		this.setTokens(data.access_token, data.refresh_token);
		if (typeof window !== 'undefined') {
			localStorage.setItem('user', JSON.stringify(data.user));
		}

		return data;
	}

	async logout() {
		try {
			await this.request('POST', '/api/auth/logout', {
				refresh_token: this.refreshToken,
			});
		} catch {
			// Best effort
		}
		this.clearTokens();
	}

	async getProfile() {
		return this.request<{
			id: string;
			college_id: string;
			email: string;
			full_name: string;
			role: string;
		}>('GET', '/api/auth/profile');
	}

	// ── Attendance Endpoints ────────────────────────────────────────

	async markAttendance(data: {
		session_token: string;
		latitude: number;
		longitude: number;
		accuracy: number;
		device_fingerprint: string;
	}) {
		return this.request<{
			success: boolean;
			status: string;
			message: string;
			distance_metres: number;
			flags: string[];
		}>('POST', '/api/attendance/mark', data);
	}

	async markViaQR(data: {
		qr_data: string;
		latitude: number;
		longitude: number;
		accuracy: number;
		device_fingerprint: string;
	}) {
		return this.request<{
			success: boolean;
			status: string;
			message: string;
			distance_metres: number;
		}>('POST', '/api/attendance/mark-qr', data);
	}

	async getAttendanceHistory(courseId?: string, page = 1) {
		const params = new URLSearchParams();
		if (courseId) params.set('course_id', courseId);
		params.set('page', String(page));
		return this.request<{
			records: Array<{
				session_id: string;
				course_name: string;
				marked_at: string;
				status: string;
				distance_metres: number;
				validation_method: string;
				flags: string[];
			}>;
			total_records: number;
			next_page_token: string;
		}>('GET', `/api/attendance/history?${params}`);
	}

	async getAttendanceStats() {
		return this.request<{
			summaries: Array<{
				course_id: string;
				course_name: string;
				total_sessions: number;
				present_count: number;
				absent_count: number;
				excused_count: number;
				attendance_pct: number;
				is_short: boolean;
				sessions_needed: number;
			}>;
			overall_pct: number;
		}>('GET', '/api/attendance/stats');
	}

	// ── Push Notification Registration ──────────────────────────────

	async registerPushSubscription(subscription: PushSubscription) {
		const sub = subscription.toJSON();
		return this.request('POST', '/api/push/register', {
			endpoint: sub.endpoint,
			p256dh: sub.keys?.p256dh,
			auth: sub.keys?.auth,
		});
	}

	// ── Faculty Endpoints ───────────────────────────────────────────

	async startSession(data: {
		schedule_id?: string;
		course_id: string;
		prof_latitude: number;
		prof_longitude: number;
		prof_accuracy: number;
		window_seconds: number;
		is_adhoc: boolean;
		adhoc_reason?: string;
		reverify_enabled: boolean;
		reverify_interval_minutes?: number;
	}) {
		return this.request<{
			session_id: string;
			session_token: string;
			expires_at: string;
			qr_payload: string;
			total_enrolled: number;
		}>('POST', '/api/attendance/session/start', data);
	}

	async closeSession(sessionId: string) {
		return this.request<{
			success: boolean;
			total_present: number;
			total_absent: number;
			total_flagged: number;
			total_manual: number;
		}>('POST', `/api/attendance/session/${sessionId}/close`);
	}

	async manualMark(sessionId: string, studentId: string, reason: string) {
		return this.request<{
			success: boolean;
			message: string;
		}>('POST', '/api/attendance/manual-mark', {
			session_id: sessionId,
			student_id: studentId,
			reason,
		});
	}

	// ── Leave Request Endpoints ─────────────────────────────────────

	// Multipart upload, so it bypasses request()'s JSON body handling.
	async uploadLeaveDocument(file: File): Promise<{ document_url: string }> {
		const headers: Record<string, string> = {};
		if (this.accessToken) {
			headers['Authorization'] = `Bearer ${this.accessToken}`;
		}

		const form = new FormData();
		form.append('file', file);

		const response = await fetch(`${API_BASE}/api/leave/upload-document`, {
			method: 'POST',
			headers,
			body: form,
		});

		if (!response.ok) {
			const error = await response.json().catch(() => ({ message: 'Upload failed' }));
			throw new Error(error.message || `HTTP ${response.status}`);
		}

		return response.json();
	}

	async submitLeaveRequest(data: {
		course_id: string;
		session_id?: string;
		request_type: string;
		start_date: string;
		end_date: string;
		reason: string;
		document_url?: string;
	}) {
		return this.request<{
			message: string;
			id: string;
		}>('POST', '/api/leave/submit', data);
	}

	async getMyLeaveRequests() {
		return this.request<{
			requests: Array<{
				id: string;
				course_id: string;
				request_type: string;
				start_date: string;
				end_date: string;
				reason: string;
				status: string;
				review_note?: string;
				created_at: string;
			}>;
		}>('GET', '/api/leave/my-requests');
	}

	// ── Offline Mark (Background Sync) ──────────────────────────────

	async markAttendanceOffline(data: {
		session_token: string;
		latitude: number;
		longitude: number;
		accuracy: number;
		device_fingerprint: string;
		queued_at: string;
	}) {
		return this.request<{
			success: boolean;
			status: string;
			message: string;
		}>('POST', '/api/attendance/mark-offline', data);
	}
}

export const api = new ApiClient();
export default api;
