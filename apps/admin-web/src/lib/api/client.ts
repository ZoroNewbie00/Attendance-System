// Admin API Client — handles all communication with the AttendSync backend.
// All requests use relative URLs (/api/*) proxied through SvelteKit hooks.server.ts.

const API_BASE = '';

type HttpMethod = 'GET' | 'POST' | 'PUT' | 'DELETE' | 'PATCH';

class AdminApiClient {
	private accessToken: string | null = null;
	private refreshToken: string | null = null;
	private refreshPromise: Promise<void> | null = null;

	constructor() {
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
		const headers: Record<string, string> = { 'Content-Type': 'application/json' };
		if (this.accessToken) {
			headers['Authorization'] = `Bearer ${this.accessToken}`;
		}

		const response = await fetch(`${API_BASE}${path}`, {
			method,
			headers,
			body: body ? JSON.stringify(body) : undefined,
		});

		if (response.status === 401 && this.refreshToken) {
			await this.refreshAccessToken();
			headers['Authorization'] = `Bearer ${this.accessToken}`;
			const retry = await fetch(`${API_BASE}${path}`, { method, headers, body: body ? JSON.stringify(body) : undefined });
			if (!retry.ok) {
				const error = await retry.json().catch(() => ({ message: 'Request failed' }));
				throw new Error(error.message || `HTTP ${retry.status}`);
			}
			return retry.json();
		}

		if (!response.ok) {
			const error = await response.json().catch(() => ({ message: 'Request failed' }));
			throw new Error(error.message || `HTTP ${response.status}`);
		}

		return response.json();
	}

	private async refreshAccessToken(): Promise<void> {
		if (this.refreshPromise) return this.refreshPromise;

		this.refreshPromise = (async () => {
			try {
				const response = await fetch(`${API_BASE}/api/auth/refresh`, {
					method: 'POST',
					headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify({ refresh_token: this.refreshToken }),
				});
				if (!response.ok) {
					this.clearTokens();
					if (typeof window !== 'undefined') window.location.href = '/login';
					throw new Error('Session expired');
				}
				const data = await response.json();
				this.setTokens(data.access_token, data.refresh_token);
			} finally {
				this.refreshPromise = null;
			}
		})();

		return this.refreshPromise;
	}

	// ── Auth ─────────────────────────────────────────────────────

	async login(collegeId: string, password: string) {
		const data = await this.request<{
			access_token: string;
			refresh_token: string;
			user: { id: string; college_id: string; full_name: string; role: string };
		}>('POST', '/api/auth/login', {
			college_id: collegeId,
			password,
			device_fingerprint: 'admin-panel',
		});

		if (data.user.role !== 'ADMIN') {
			throw new Error('Access denied. Admin role required.');
		}

		this.setTokens(data.access_token, data.refresh_token);
		if (typeof window !== 'undefined') {
			localStorage.setItem('user', JSON.stringify(data.user));
		}
		return data;
	}

	async logout() {
		try {
			await this.request('POST', '/api/auth/logout', { refresh_token: this.refreshToken });
		} catch { /* best effort */ }
		this.clearTokens();
	}

	// ── Analytics ────────────────────────────────────────────────

	async getCourseAnalytics(courseId: string) {
		return this.request<{
			course_name: string;
			total_sessions: number;
			avg_attendance_pct: number;
			total_students: number;
			students_at_risk: number;
			most_absent_students: Array<{
				student_id: string;
				student_name: string;
				college_id: string;
				present: number;
				total: number;
				pct: number;
				needed: number;
			}>;
			day_wise_breakdown: Array<{
				date: string;
				session_id: string;
				present: number;
				absent: number;
				flagged: number;
				total: number;
				pct: number;
			}>;
		}>('GET', `/api/analytics/course/${courseId}`);
	}

	// ── Leave Management ────────────────────────────────────────

	async getPendingLeaves() {
		return this.request<{
			requests: Array<{
				id: string;
				student_id: string;
				course_id: string;
				request_type: string;
				start_date: string;
				end_date: string;
				reason: string;
				document_url?: string;
				status: string;
				created_at: string;
			}>;
		}>('GET', '/api/leave/pending');
	}

	async approveLeave(requestId: string, note: string) {
		return this.request('POST', `/api/leave/${requestId}/approve`, { note });
	}

	async rejectLeave(requestId: string, note: string) {
		return this.request('POST', `/api/leave/${requestId}/reject`, { note });
	}
}

export const adminApi = new AdminApiClient();
export default adminApi;
