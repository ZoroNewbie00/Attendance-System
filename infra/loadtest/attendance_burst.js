// k6 Load Test — AttendSync Attendance Marking Burst
//
// Simulates the "attendance burst" scenario: a professor opens a session
// and 65 students simultaneously try to mark attendance within 5 minutes.
//
// Run: k6 run --vus 65 --duration 5m infra/loadtest/attendance_burst.js
// Or:  k6 run infra/loadtest/attendance_burst.js

import http from 'k6/http';
import { check, sleep, group } from 'k6';
import { Rate, Trend, Counter } from 'k6/metrics';

// ── Custom Metrics ──────────────────────────────────────────────
const markSuccess = new Rate('mark_success');
const markLatency = new Trend('mark_latency_ms');
const markErrors = new Counter('mark_errors');
const loginLatency = new Trend('login_latency_ms');

// ── Configuration ───────────────────────────────────────────────
export const options = {
	scenarios: {
		// Scenario 1: Attendance burst — all students mark within 60s
		attendance_burst: {
			executor: 'ramping-vus',
			startVUs: 0,
			stages: [
				{ duration: '5s', target: 10 },   // ramp up
				{ duration: '10s', target: 65 },   // full class
				{ duration: '45s', target: 65 },   // sustained burst
				{ duration: '10s', target: 0 },    // ramp down
			],
			gracefulStop: '10s',
		},

		// Scenario 2: Sustained load — ongoing attendance queries
		sustained_load: {
			executor: 'constant-vus',
			vus: 10,
			duration: '3m',
			startTime: '70s', // start after burst
		},
	},

	thresholds: {
		http_req_duration: ['p(95)<500', 'p(99)<1000'],  // 95th < 500ms, 99th < 1s
		mark_success: ['rate>0.95'],                      // 95% success rate
		mark_latency_ms: ['p(95)<300'],                   // mark attendance < 300ms p95
		login_latency_ms: ['p(95)<500'],                  // login < 500ms p95
		http_req_failed: ['rate<0.05'],                    // < 5% error rate
	},
};

const BASE_URL = __ENV.API_URL || 'http://localhost:8081';

// ── Test Data ───────────────────────────────────────────────────
const students = [];
for (let i = 1; i <= 100; i++) {
	students.push({
		college_id: `CS2023${String(i).padStart(3, '0')}`,
		password: 'test_password_123',
	});
}

// Professor credentials
const professor = {
	college_id: 'PROF001',
	password: 'prof_password_123',
};

// Simulated GPS coordinates (campus area with slight variations)
function randomGPS() {
	// Pune, India — campus area with ±20m random jitter
	const baseLat = 18.5204;
	const baseLon = 73.8567;
	const jitter = 0.0002; // ~20m

	return {
		latitude: baseLat + (Math.random() - 0.5) * jitter,
		longitude: baseLon + (Math.random() - 0.5) * jitter,
		accuracy: 5 + Math.random() * 10, // 5-15m accuracy
	};
}

// ── Setup: Professor starts a session ───────────────────────────
export function setup() {
	// Login as professor
	const loginRes = http.post(`${BASE_URL}/api/auth/login`, JSON.stringify({
		college_id: professor.college_id,
		password: professor.password,
		device_fingerprint: 'k6-load-test-prof',
	}), { headers: { 'Content-Type': 'application/json' } });

	if (loginRes.status !== 200) {
		console.error(`Professor login failed: ${loginRes.status} ${loginRes.body}`);
		return { session_token: '', session_id: '' };
	}

	const loginData = JSON.parse(loginRes.body);

	// Start attendance session
	const gps = randomGPS();
	const sessionRes = http.post(`${BASE_URL}/api/attendance/session/start`, JSON.stringify({
		course_id: 'course-1',
		prof_latitude: gps.latitude,
		prof_longitude: gps.longitude,
		prof_accuracy: gps.accuracy,
		window_seconds: 300,
		is_adhoc: true,
		adhoc_reason: 'k6 load test',
		reverify_enabled: false,
	}), {
		headers: {
			'Content-Type': 'application/json',
			'Authorization': `Bearer ${loginData.access_token}`,
		},
	});

	if (sessionRes.status !== 200) {
		console.error(`Start session failed: ${sessionRes.status} ${sessionRes.body}`);
		return { session_token: '', session_id: '' };
	}

	const sessionData = JSON.parse(sessionRes.body);
	console.log(`Session started: ${sessionData.session_id}`);

	return {
		session_token: sessionData.session_token,
		session_id: sessionData.session_id,
	};
}

// ── Main Test: Student marks attendance ─────────────────────────
export default function (data) {
	const studentIdx = __VU % students.length;
	const student = students[studentIdx];

	group('Student Attendance Flow', function () {
		// Step 1: Login
		let accessToken;
		group('Login', function () {
			const loginStart = Date.now();
			const res = http.post(`${BASE_URL}/api/auth/login`, JSON.stringify({
				college_id: student.college_id,
				password: student.password,
				device_fingerprint: `k6-device-${studentIdx}`,
			}), { headers: { 'Content-Type': 'application/json' } });

			loginLatency.add(Date.now() - loginStart);

			const loginOk = check(res, {
				'login status 200': (r) => r.status === 200,
			});

			if (loginOk) {
				const body = JSON.parse(res.body);
				accessToken = body.access_token;
			}
		});

		if (!accessToken) {
			markErrors.add(1);
			return;
		}

		// Step 2: Mark attendance
		group('Mark Attendance', function () {
			const gps = randomGPS();
			const markStart = Date.now();

			const res = http.post(`${BASE_URL}/api/attendance/mark`, JSON.stringify({
				session_token: data.session_token,
				latitude: gps.latitude,
				longitude: gps.longitude,
				accuracy: gps.accuracy,
				device_fingerprint: `k6-device-${studentIdx}`,
			}), {
				headers: {
					'Content-Type': 'application/json',
					'Authorization': `Bearer ${accessToken}`,
				},
			});

			markLatency.add(Date.now() - markStart);

			const success = check(res, {
				'mark status 200': (r) => r.status === 200,
				'mark body has status': (r) => {
					try {
						const body = JSON.parse(r.body);
						return body.status === 'PRESENT' || body.status === 'FLAGGED';
					} catch {
						return false;
					}
				},
			});

			markSuccess.add(success ? 1 : 0);
			if (!success) markErrors.add(1);
		});

		// Step 3: Check attendance stats
		group('Get Stats', function () {
			const res = http.get(`${BASE_URL}/api/attendance/stats`, {
				headers: {
					'Authorization': `Bearer ${accessToken}`,
				},
			});

			check(res, {
				'stats status 200': (r) => r.status === 200,
			});
		});
	});

	sleep(Math.random() * 2 + 1); // 1-3s think time
}

// ── Teardown: Close session ─────────────────────────────────────
export function teardown(data) {
	if (!data.session_id) return;

	// Login as professor again
	const loginRes = http.post(`${BASE_URL}/api/auth/login`, JSON.stringify({
		college_id: professor.college_id,
		password: professor.password,
		device_fingerprint: 'k6-load-test-prof',
	}), { headers: { 'Content-Type': 'application/json' } });

	if (loginRes.status !== 200) return;

	const loginData = JSON.parse(loginRes.body);

	// Close session
	http.post(`${BASE_URL}/api/attendance/session/${data.session_id}/close`, null, {
		headers: {
			'Authorization': `Bearer ${loginData.access_token}`,
		},
	});

	console.log(`Session closed: ${data.session_id}`);
}
