// SSE streaming client for the faculty dashboard — receives live attendance events.

import { writable } from 'svelte/store';

export interface FacultyEvent {
	eventType: string;
	sessionId: string;
	courseId: string;
	timestamp: string;
	secondsRemaining: number;
	studentsMarked: number;
	totalEnrolled: number;
	qrPayload?: string;
	studentName?: string;
	studentId?: string;
	flags?: string[];
}

export interface FacultySSEState {
	connected: boolean;
	events: FacultyEvent[];
	lastEvent: FacultyEvent | null;
	markedCount: number;
	error: string | null;
}

function createFacultySSEStore() {
	const { subscribe, set, update } = writable<FacultySSEState>({
		connected: false,
		events: [],
		lastEvent: null,
		markedCount: 0,
		error: null,
	});

	let eventSource: EventSource | null = null;
	let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

	function connect(sessionId: string) {
		disconnect();

		const token = localStorage.getItem('access_token');
		if (!token) return;

		const url = `/api/attendance/session/${sessionId}/stream?token=${encodeURIComponent(token)}`;
		eventSource = new EventSource(url);

		eventSource.onopen = () => {
			update((s) => ({ ...s, connected: true, error: null }));
		};

		const eventTypes = [
			'SESSION_OPENED', 'STUDENT_MARKED', 'SESSION_CLOSING_SOON',
			'SESSION_CLOSED', 'REVERIFY_PULSE', 'MARK_COUNT_UPDATE',
		];

		for (const type of eventTypes) {
			eventSource.addEventListener(type, (e: MessageEvent) => {
				try {
					const data: FacultyEvent = JSON.parse(e.data);
					update((s) => {
						const newEvents = [...s.events.slice(-100), data];
						const newMarked = data.studentsMarked ?? s.markedCount;
						return {
							...s,
							events: newEvents,
							lastEvent: data,
							markedCount: newMarked,
						};
					});
				} catch { /* ignore */ }
			});
		}

		eventSource.onerror = () => {
			update((s) => ({ ...s, connected: false }));
			const delay = Math.min(1000 * Math.pow(2, 0), 10000);
			reconnectTimer = setTimeout(() => connect(sessionId), delay);
		};
	}

	function disconnect() {
		if (eventSource) { eventSource.close(); eventSource = null; }
		if (reconnectTimer) { clearTimeout(reconnectTimer); reconnectTimer = null; }
		set({ connected: false, events: [], lastEvent: null, markedCount: 0, error: null });
	}

	return { subscribe, connect, disconnect };
}

export const facultyStream = createFacultySSEStore();
