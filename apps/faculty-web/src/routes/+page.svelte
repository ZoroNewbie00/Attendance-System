<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { geolocation } from '$lib/stores/geolocation';
	import { facultyStream } from '$lib/stores/sse';
	import api from '$lib/api/client';

	let courses = $state<Array<{ id: string; name: string; code: string; enrolled: number }>>([]);
	let selectedCourse = $state('');
	let windowSeconds = $state(300);
	let isAdhoc = $state(false);
	let adhocReason = $state('');
	let reverifyEnabled = $state(false);
	let reverifyInterval = $state(15);

	// Active session state
	let activeSession = $state<{
		sessionId: string;
		qrPayload: string;
		expiresAt: Date;
		totalEnrolled: number;
		studentsMarked: number;
	} | null>(null);

	let isStarting = $state(false);
	let error = $state('');
	let remainingSeconds = $state(0);
	let countdownInterval: ReturnType<typeof setInterval> | null = null;

	// Live marks stream (fed by SSE)
	let liveMarks = $state<Array<{
		studentName: string;
		status: string;
		timestamp: Date;
	}>>([]);

	// Manual mark
	let showManualMark = $state(false);
	let manualStudentId = $state('');
	let manualReason = $state('');

	// Subscribe to SSE events to update live marks
	const unsubSSE = facultyStream.subscribe((state) => {
		if (state.lastEvent && activeSession) {
			const evt = state.lastEvent;

			if (evt.eventType === 'STUDENT_MARKED') {
				liveMarks = [...liveMarks, {
					studentName: evt.studentName || evt.studentId || 'Student',
					status: 'PRESENT',
					timestamp: new Date(evt.timestamp),
				}];
			}

			// Update mark count from server
			if (typeof evt.studentsMarked === 'number') {
				activeSession.studentsMarked = evt.studentsMarked;
			}

			// Handle session close from server side
			if (evt.eventType === 'SESSION_CLOSED') {
				if (countdownInterval) clearInterval(countdownInterval);
				facultyStream.disconnect();
				activeSession = null;
				liveMarks = [];
			}
		}
	});

	onMount(() => {
		geolocation.startTracking();

		// Check auth
		if (!api.isAuthenticated()) {
			goto('/login');
			return;
		}

		// TODO: Fetch courses from API in production
		courses = [
			{ id: 'course-1', name: 'Data Structures & Algorithms', code: 'CS301', enrolled: 65 },
			{ id: 'course-2', name: 'Database Management Systems', code: 'CS302', enrolled: 58 },
			{ id: 'course-3', name: 'Operating Systems', code: 'CS303', enrolled: 72 },
		];
	});

	onDestroy(() => {
		geolocation.stopTracking();
		facultyStream.disconnect();
		unsubSSE();
		if (countdownInterval) clearInterval(countdownInterval);
	});

	async function startSession() {
		if (!selectedCourse && !isAdhoc) {
			error = 'Please select a course.';
			return;
		}

		const geo = $geolocation;
		if (!geo.position) {
			error = 'GPS signal not acquired yet. Please wait.';
			return;
		}

		isStarting = true;
		error = '';

		try {
			const result = await api.startSession({
				course_id: selectedCourse,
				prof_latitude: geo.position.latitude,
				prof_longitude: geo.position.longitude,
				prof_accuracy: geo.position.accuracy,
				window_seconds: windowSeconds,
				is_adhoc: isAdhoc,
				adhoc_reason: isAdhoc ? adhocReason : undefined,
				reverify_enabled: reverifyEnabled,
				reverify_interval_minutes: reverifyEnabled ? reverifyInterval : undefined,
			});

			activeSession = {
				sessionId: result.session_id,
				qrPayload: result.qr_payload,
				expiresAt: new Date(result.expires_at),
				totalEnrolled: result.total_enrolled,
				studentsMarked: 0,
			};

			// Connect SSE stream for real-time marks
			facultyStream.connect(result.session_id);

			remainingSeconds = windowSeconds;
			countdownInterval = setInterval(() => {
				remainingSeconds = Math.max(0, remainingSeconds - 1);
				if (remainingSeconds <= 0 && activeSession) {
					handleClose();
				}
			}, 1000);

		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to start session';
		} finally {
			isStarting = false;
		}
	}

	async function handleClose() {
		if (!activeSession) return;
		if (countdownInterval) clearInterval(countdownInterval);

		try {
			const result = await api.closeSession(activeSession.sessionId);
			facultyStream.disconnect();
			liveMarks = [];
			activeSession = null;
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to close session';
		}
	}

	async function handleLogout() {
		await api.logout();
		goto('/login');
	}

	async function handleManualMark() {
		if (!activeSession || !manualStudentId) return;

		try {
			await api.manualMark(activeSession.sessionId, manualStudentId, manualReason);
			liveMarks = [...liveMarks, {
				studentName: manualStudentId,
				status: 'MANUALLY_MARKED',
				timestamp: new Date(),
			}];
			manualStudentId = '';
			manualReason = '';
			showManualMark = false;
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to add student';
		}
	}

	let minutes = $derived(Math.floor(remainingSeconds / 60));
	let seconds = $derived(remainingSeconds % 60);
</script>

<svelte:head>
	<title>Faculty Dashboard — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-surface-bg">
	<!-- Header -->
	<header class="bg-white border-b border-surface-border">
		<div class="max-w-4xl mx-auto px-4 sm:px-6 py-4 flex items-center justify-between">
			<div class="flex items-center gap-3">
				<div class="w-10 h-10 rounded-xl bg-primary-800 flex items-center justify-center">
					<span class="text-white font-bold">A</span>
				</div>
				<div>
					<h1 class="text-lg font-bold text-text-primary">AttendSync</h1>
					<p class="text-xs text-text-secondary">Faculty Dashboard</p>
				</div>
			</div>
			<div class="flex items-center gap-2">
				<button onclick={() => goto('/calendar-import')} class="btn-ghost text-sm flex items-center gap-1.5">
					<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
							d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z" />
					</svg>
					Import Calendar
				</button>
				<button onclick={handleLogout} class="btn-ghost text-sm">Logout</button>
			</div>
		</div>
	</header>

	<main class="max-w-4xl mx-auto px-4 sm:px-6 py-8">
		{#if error}
			<div class="bg-danger-50 border border-danger-200 rounded-2xl p-4 mb-6 animate-fade-in">
				<p class="text-sm text-danger-700">{error}</p>
			</div>
		{/if}

		{#if !activeSession}
			<!-- ── Start Session Panel ─────────────────────────────── -->
			<div class="card mb-8">
				<div class="card-body space-y-6">
					<h2 class="text-lg font-bold text-text-primary">Start Attendance Session</h2>

					<!-- Course Selection -->
					<div>
						<label for="course-select" class="block text-sm font-medium text-text-secondary mb-1.5">Course</label>
						<select
							id="course-select"
							bind:value={selectedCourse}
							class="input"
							disabled={isAdhoc}
						>
							<option value="">Select a course...</option>
							{#each courses as course}
								<option value={course.id}>{course.code} — {course.name} ({course.enrolled} students)</option>
							{/each}
						</select>
					</div>

					<!-- Window Duration -->
					<div>
						<label for="window-duration" class="block text-sm font-medium text-text-secondary mb-1.5">
							Window Duration: <span class="font-numeric font-semibold text-primary-800">{windowSeconds}s ({Math.floor(windowSeconds / 60)}m {windowSeconds % 60}s)</span>
						</label>
						<input
							id="window-duration"
							type="range"
							min="180"
							max="600"
							step="30"
							bind:value={windowSeconds}
							class="w-full h-2 bg-slate-200 rounded-lg appearance-none cursor-pointer accent-primary-800"
						/>
						<div class="flex justify-between text-xs text-text-muted mt-1">
							<span>3 min</span>
							<span>10 min</span>
						</div>
					</div>

					<!-- Options -->
					<div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
						<label class="flex items-center gap-3 cursor-pointer">
							<input type="checkbox" bind:checked={isAdhoc} class="w-4 h-4 rounded accent-primary-800" />
							<span class="text-sm text-text-primary">Ad-hoc session</span>
						</label>
						<label class="flex items-center gap-3 cursor-pointer">
							<input type="checkbox" bind:checked={reverifyEnabled} class="w-4 h-4 rounded accent-primary-800" />
							<span class="text-sm text-text-primary">Enable re-verification</span>
						</label>
					</div>

					{#if isAdhoc}
						<div>
							<label for="adhoc-reason" class="block text-sm font-medium text-text-secondary mb-1.5">Reason for ad-hoc session</label>
							<input id="adhoc-reason" type="text" bind:value={adhocReason} placeholder="e.g. Extra revision class" class="input" />
						</div>
					{/if}

					<!-- GPS Status -->
					<div class="bg-slate-50 rounded-xl p-3 flex items-center gap-3">
						{#if $geolocation.position}
							<div class="w-3 h-3 rounded-full bg-success-500 animate-pulse" />
							<span class="text-sm text-text-secondary">
								GPS locked — Accuracy: <span class="font-numeric font-semibold">{$geolocation.position.accuracy.toFixed(0)}m</span>
							</span>
						{:else}
							<div class="w-3 h-3 rounded-full bg-warning-400 animate-pulse" />
							<span class="text-sm text-text-secondary">Acquiring GPS signal...</span>
						{/if}
					</div>

					<button
						onclick={startSession}
						disabled={isStarting || !$geolocation.position}
						class="btn-primary btn-lg w-full"
					>
						{#if isStarting}
							<svg class="w-5 h-5 animate-spin" fill="none" viewBox="0 0 24 24">
								<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
								<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
							</svg>
							Starting...
						{:else}
							🔓 Open Attendance Window
						{/if}
					</button>
				</div>
			</div>

		{:else}
			<!-- ── Active Session Panel ─────────────────────────────── -->
			<div class="card border-2 border-success-400 mb-6">
				<div class="card-body">
					<div class="flex items-center justify-between mb-4">
						<h2 class="text-lg font-bold text-success-700">🟢 Session Active</h2>
						<span class="badge-primary font-numeric">
							{String(minutes).padStart(2, '0')}:{String(seconds).padStart(2, '0')}
						</span>
					</div>

					<!-- Stats -->
					<div class="grid grid-cols-3 gap-4 mb-6">
						<div class="bg-success-50 rounded-xl p-3 text-center">
							<p class="text-2xl font-bold font-numeric text-success-700">{activeSession.studentsMarked}</p>
							<p class="text-xs text-success-600">Present</p>
						</div>
						<div class="bg-slate-50 rounded-xl p-3 text-center">
							<p class="text-2xl font-bold font-numeric text-text-primary">{activeSession.totalEnrolled}</p>
							<p class="text-xs text-text-muted">Enrolled</p>
						</div>
						<div class="bg-warning-50 rounded-xl p-3 text-center">
							<p class="text-2xl font-bold font-numeric text-warning-700">
								{activeSession.totalEnrolled - activeSession.studentsMarked}
							</p>
							<p class="text-xs text-warning-600">Remaining</p>
						</div>
					</div>

					<!-- QR Code display area -->
					<div class="bg-white border-2 border-dashed border-slate-300 rounded-2xl p-6 text-center mb-6">
						<p class="text-sm text-text-muted mb-3">Show this QR to students without push notifications</p>
						<div class="w-48 h-48 mx-auto bg-slate-100 rounded-xl flex items-center justify-center">
							<p class="text-xs text-text-muted font-mono break-all px-4">
								{activeSession.qrPayload.slice(0, 40)}...
							</p>
						</div>
						<p class="text-[10px] text-text-muted mt-2 font-mono">Session: {activeSession.sessionId.slice(0, 8)}</p>

						<!-- Fullscreen QR projector button -->
						<a
							href={`/qr?session_id=${activeSession.sessionId}`}
							target="_blank"
							rel="noopener noreferrer"
							onclick={() => {
								if (!activeSession) return;
								sessionStorage.setItem(`qr:${activeSession.sessionId}`, activeSession.qrPayload);
								sessionStorage.setItem(`qr_exp:${activeSession.sessionId}`, activeSession.expiresAt.toISOString());
								sessionStorage.setItem(`qr_enrolled:${activeSession.sessionId}`, String(activeSession.totalEnrolled));
							}}
							class="mt-3 inline-flex items-center gap-2 px-4 py-2 bg-slate-800 text-white text-sm rounded-xl font-medium hover:bg-slate-700 transition-colors"
						>
							<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
									d="M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z" />
							</svg>
							Show on Projector (Fullscreen)
						</a>
					</div>

					<!-- Action Buttons -->
					<div class="grid grid-cols-2 gap-3">
						<button onclick={() => showManualMark = true} class="btn-outline">
							➕ Manual Add
						</button>
						<button onclick={handleClose} class="btn-danger">
							⏹ Close Session
						</button>
					</div>
				</div>
			</div>

			<!-- Live Marks Feed -->
			{#if liveMarks.length > 0}
				<div class="card">
					<div class="card-body">
						<h3 class="text-sm font-semibold text-text-secondary mb-3">Live Attendance Feed</h3>
						<div class="space-y-2 max-h-60 overflow-y-auto">
							{#each liveMarks as mark}
								<div class="flex items-center justify-between py-2 border-b border-surface-border last:border-0 animate-fade-in">
									<div class="flex items-center gap-2">
										<div class="w-8 h-8 rounded-full bg-success-100 flex items-center justify-center">
											<svg class="w-4 h-4 text-success-600" fill="none" stroke="currentColor" viewBox="0 0 24 24">
												<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7" />
											</svg>
										</div>
										<span class="text-sm font-medium text-text-primary">{mark.studentName}</span>
									</div>
									<span class="text-xs text-text-muted">
										{mark.timestamp.toLocaleTimeString()}
									</span>
								</div>
							{/each}
						</div>
					</div>
				</div>
			{/if}
		{/if}

		<!-- Manual Mark Modal -->
		{#if showManualMark}
			<div class="fixed inset-0 z-50 flex items-center justify-center bg-black/40 backdrop-blur-sm animate-fade-in">
				<div class="bg-white rounded-2xl shadow-modal p-6 w-full max-w-sm mx-4">
					<h3 class="text-lg font-semibold text-text-primary mb-4">Manual Attendance</h3>
					<div class="space-y-4">
						<div>
							<label for="manual-student" class="block text-sm font-medium text-text-secondary mb-1">Student ID</label>
							<input id="manual-student" type="text" bind:value={manualStudentId} placeholder="e.g. CS2023042" class="input" />
						</div>
						<div>
							<label for="manual-reason" class="block text-sm font-medium text-text-secondary mb-1">Reason</label>
							<input id="manual-reason" type="text" bind:value={manualReason} placeholder="e.g. Phone battery dead" class="input" />
						</div>
						<div class="flex gap-3">
							<button onclick={() => showManualMark = false} class="btn-ghost flex-1">Cancel</button>
							<button onclick={handleManualMark} class="btn-primary flex-1">Add Student</button>
						</div>
					</div>
				</div>
			</div>
		{/if}
	</main>
</div>
