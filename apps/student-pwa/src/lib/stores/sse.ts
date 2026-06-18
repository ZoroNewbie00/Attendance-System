// SSE Client — Server-Sent Events client for real-time attendance streaming.
// Connects to the backend SSE endpoint and dispatches events to a Svelte store.

import { writable } from 'svelte/store';

export interface AttendanceEvent {
	eventType: string;
	sessionId: string;
	courseId: string;
	timestamp: string;
	secondsRemaining: number;
	studentsMarked: number;
	totalEnrolled: number;
	qrPayload?: string;
	studentName?: string;
	flags?: string[];
}

export interface SSEState {
	connected: boolean;
	events: AttendanceEvent[];
	lastEvent: AttendanceEvent | null;
	error: string | null;
}

function createSSEStore() {
	const { subscribe, set, update } = writable<SSEState>({
		connected: false,
		events: [],
		lastEvent: null,
		error: null,
	});

	let eventSource: EventSource | null = null;
	let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
	let reconnectAttempts = 0;
	const MAX_RECONNECT_ATTEMPTS = 10;

	function connect(sessionId: string) {
		disconnect(); // clean up any existing connection

		const token = localStorage.getItem('access_token');
		if (!token) {
			update((s) => ({ ...s, error: 'Not authenticated' }));
			return;
		}

		// SSE doesn't support custom headers natively, so we pass the token as a query param.
		// The backend SSE handler extracts it. In production, this goes through the SvelteKit proxy.
		const url = `/api/attendance/session/${sessionId}/stream?token=${encodeURIComponent(token)}`;

		eventSource = new EventSource(url);
		reconnectAttempts = 0;

		eventSource.onopen = () => {
			update((s) => ({ ...s, connected: true, error: null }));
			reconnectAttempts = 0;
		};

		// Handle specific event types
		const eventTypes = [
			'SESSION_OPENED',
			'STUDENT_MARKED',
			'SESSION_CLOSING_SOON',
			'SESSION_CLOSED',
			'REVERIFY_PULSE',
			'MARK_COUNT_UPDATE',
		];

		for (const type of eventTypes) {
			eventSource.addEventListener(type, (e: MessageEvent) => {
				try {
					const data: AttendanceEvent = JSON.parse(e.data);
					update((s) => ({
						...s,
						events: [...s.events.slice(-50), data], // keep last 50 events
						lastEvent: data,
					}));
				} catch {
					// Ignore parse errors
				}
			});
		}

		eventSource.onerror = () => {
			update((s) => ({ ...s, connected: false }));

			if (eventSource?.readyState === EventSource.CLOSED) {
				// Connection closed — try to reconnect
				scheduleReconnect(sessionId);
			}
		};
	}

	function scheduleReconnect(sessionId: string) {
		if (reconnectAttempts >= MAX_RECONNECT_ATTEMPTS) {
			update((s) => ({ ...s, error: 'Lost connection to server. Please refresh.' }));
			return;
		}

		// Exponential backoff: 1s, 2s, 4s, 8s, 16s... capped at 30s
		const delay = Math.min(1000 * Math.pow(2, reconnectAttempts), 30000);
		reconnectAttempts++;

		reconnectTimer = setTimeout(() => {
			connect(sessionId);
		}, delay);
	}

	function disconnect() {
		if (eventSource) {
			eventSource.close();
			eventSource = null;
		}
		if (reconnectTimer) {
			clearTimeout(reconnectTimer);
			reconnectTimer = null;
		}
		set({
			connected: false,
			events: [],
			lastEvent: null,
			error: null,
		});
	}

	return {
		subscribe,
		connect,
		disconnect,
	};
}

export const sseStream = createSSEStore();
