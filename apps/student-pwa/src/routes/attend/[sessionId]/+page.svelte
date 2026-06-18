<script lang="ts">
	import { page } from '$app/stores';
	import { onMount, onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import CountdownRing from '$lib/components/CountdownRing.svelte';
	import { geolocation, isGPSAccurate } from '$lib/stores/geolocation';
	import { auth } from '$lib/stores/auth';
	import { generateDeviceFingerprint } from '$lib/utils/fingerprint';
	import api from '$lib/api/client';

	// Session data (from push notification / deep link)
	let sessionId = $derived($page.params.sessionId);

	// State machine
	type MarkState = 'loading' | 'acquiring_gps' | 'ready' | 'marking' | 'success' | 'error';
	let markState = $state<MarkState>('loading');
	let error = $state('');
	let resultMessage = $state('');
	let resultStatus = $state('');
	let resultDistance = $state(0);
	let resultFlags = $state<string[]>([]);

	// Countdown
	let totalSeconds = $state(300);
	let remainingSeconds = $state(300);
	let countdownInterval: ReturnType<typeof setInterval> | null = null;
	let expiresAt = $state<Date | null>(null);

	// Session token (received via push notification data or Pub/Sub)
	let sessionToken = $state('');

	onMount(async () => {
		if (!$auth.isAuthenticated) {
			goto('/login');
			return;
		}

		// Start GPS tracking immediately
		geolocation.startTracking();
		markState = 'acquiring_gps';

		// Parse session token from URL params or localStorage
		const urlParams = new URLSearchParams(window.location.search);
		sessionToken = urlParams.get('token') || localStorage.getItem(`session_token:${sessionId}`) || '';

		if (sessionToken) {
			// Parse expiry from the token data (stored when push notification arrives)
			const storedExpiry = localStorage.getItem(`session_expires:${sessionId}`);
			if (storedExpiry) {
				expiresAt = new Date(storedExpiry);
				totalSeconds = Math.max(0, Math.floor((expiresAt.getTime() - Date.now()) / 1000));
				remainingSeconds = totalSeconds;
			}
		}

		// Start countdown
		countdownInterval = setInterval(() => {
			if (expiresAt) {
				remainingSeconds = Math.max(0, Math.floor((expiresAt.getTime() - Date.now()) / 1000));
				if (remainingSeconds <= 0 && markState !== 'success') {
					markState = 'error';
					error = 'Attendance window has expired.';
				}
			} else {
				remainingSeconds = Math.max(0, remainingSeconds - 1);
			}
		}, 1000);

		// Wait for GPS lock then go to ready
		const unsubGeo = geolocation.subscribe((geo) => {
			if (geo.position && geo.position.accuracy <= 30 && markState === 'acquiring_gps') {
				markState = 'ready';
			}
		});
	});

	onDestroy(() => {
		if (countdownInterval) clearInterval(countdownInterval);
		geolocation.stopTracking();
	});

	async function handleMarkAttendance() {
		if (markState !== 'ready') return;
		markState = 'marking';
		error = '';

		try {
			// Get fresh GPS position
			const pos = await geolocation.getCurrentPosition();
			const fingerprint = await generateDeviceFingerprint();

			const result = await api.markAttendance({
				session_token: sessionToken,
				latitude: pos.latitude,
				longitude: pos.longitude,
				accuracy: pos.accuracy,
				device_fingerprint: fingerprint,
			});

			resultMessage = result.message;
			resultStatus = result.status;
			resultDistance = result.distance_metres;
			resultFlags = result.flags || [];

			if (result.success) {
				markState = 'success';
				// Haptic feedback
				if (navigator.vibrate) navigator.vibrate([50, 50, 100]);
			} else {
				markState = 'error';
				error = result.message;
			}
		} catch (err) {
			markState = 'error';
			error = err instanceof Error ? err.message : 'Failed to mark attendance';
		}
	}

	let ringStatus = $derived(
		markState === 'success' ? 'success' as const :
		markState === 'error' ? 'error' as const :
		'active' as const
	);

	let gpsAccuracyLabel = $derived(() => {
		const pos = $geolocation.position;
		if (!pos) return '—';
		if (pos.accuracy <= 10) return 'Excellent';
		if (pos.accuracy <= 20) return 'Good';
		if (pos.accuracy <= 30) return 'Fair';
		return 'Weak';
	});

	let gpsAccuracyColor = $derived(() => {
		const pos = $geolocation.position;
		if (!pos) return 'text-text-muted';
		if (pos.accuracy <= 15) return 'text-success-600';
		if (pos.accuracy <= 30) return 'text-warning-600';
		return 'text-danger-600';
	});
</script>

<svelte:head>
	<title>Mark Attendance — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-surface-bg safe-top safe-bottom flex flex-col">
	<!-- Header -->
	<header class="sticky top-0 z-40 glass border-b border-surface-border">
		<div class="max-w-lg mx-auto px-4 py-3 flex items-center justify-between">
			<button onclick={() => goto('/')} class="btn-ghost p-2 rounded-xl" aria-label="Back">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7" />
				</svg>
			</button>
			<h1 class="text-base font-semibold text-text-primary">Mark Attendance</h1>
			<div class="w-10" />
		</div>
	</header>

	<!-- Main Content -->
	<main class="flex-1 flex flex-col items-center justify-center px-4 py-8 max-w-lg mx-auto w-full">
		<!-- Countdown Ring -->
		<div class="mb-8">
			<CountdownRing
				{totalSeconds}
				{remainingSeconds}
				size={180}
				strokeWidth={8}
				status={ringStatus}
			/>
		</div>

		<!-- Status Messages -->
		<div class="text-center mb-8 space-y-2">
			{#if markState === 'acquiring_gps'}
				<div class="flex items-center justify-center gap-2 text-text-secondary">
					<svg class="w-5 h-5 animate-spin text-primary-600" fill="none" viewBox="0 0 24 24">
						<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
						<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
					</svg>
					<span class="font-medium">Acquiring GPS signal...</span>
				</div>
				<p class="text-sm text-text-muted">Move closer to a window for better accuracy</p>

			{:else if markState === 'ready'}
				<p class="text-lg font-semibold text-primary-800">Ready to Mark</p>
				<p class="text-sm text-text-secondary">Tap the button below to confirm your attendance</p>

			{:else if markState === 'marking'}
				<div class="flex items-center justify-center gap-2 text-primary-800">
					<svg class="w-5 h-5 animate-spin" fill="none" viewBox="0 0 24 24">
						<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
						<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
					</svg>
					<span class="font-medium">Verifying your location...</span>
				</div>

			{:else if markState === 'success'}
				<p class="text-lg font-semibold text-success-600">Attendance Marked! ✓</p>
				<p class="text-sm text-text-secondary">{resultMessage}</p>
				{#if resultDistance > 0}
					<p class="text-xs font-numeric text-text-muted">Distance: {resultDistance.toFixed(1)}m</p>
				{/if}
				{#if resultFlags.length > 0}
					<div class="mt-2 flex flex-wrap items-center justify-center gap-1">
						{#each resultFlags as flag}
							<span class="badge-warning text-[10px]">{flag}</span>
						{/each}
					</div>
				{/if}

			{:else if markState === 'error'}
				<p class="text-lg font-semibold text-danger-600">Verification Failed</p>
				<p class="text-sm text-danger-500">{error}</p>
			{/if}
		</div>

		<!-- GPS Info Card -->
		{#if $geolocation.position && markState !== 'success'}
			<div class="card w-full mb-6">
				<div class="card-body">
					<div class="grid grid-cols-3 gap-4 text-center">
						<div>
							<p class="text-xs text-text-muted mb-0.5">Accuracy</p>
							<p class="text-sm font-semibold font-numeric {gpsAccuracyColor()}">
								{$geolocation.position.accuracy.toFixed(0)}m
							</p>
							<p class="text-[10px] {gpsAccuracyColor()}">{gpsAccuracyLabel()}</p>
						</div>
						<div>
							<p class="text-xs text-text-muted mb-0.5">Latitude</p>
							<p class="text-sm font-semibold font-numeric text-text-primary">
								{$geolocation.position.latitude.toFixed(5)}
							</p>
						</div>
						<div>
							<p class="text-xs text-text-muted mb-0.5">Longitude</p>
							<p class="text-sm font-semibold font-numeric text-text-primary">
								{$geolocation.position.longitude.toFixed(5)}
							</p>
						</div>
					</div>
				</div>
			</div>
		{/if}

		<!-- GPS Error -->
		{#if $geolocation.error}
			<div class="bg-danger-50 border border-danger-200 rounded-2xl p-4 w-full mb-6">
				<p class="text-sm text-danger-700">{$geolocation.error}</p>
			</div>
		{/if}

		<!-- Action Buttons -->
		<div class="w-full space-y-3">
			{#if markState === 'ready'}
				<button
					onclick={handleMarkAttendance}
					disabled={!$isGPSAccurate}
					class="btn-primary btn-lg w-full"
				>
					<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
							d="M17.657 16.657L13.414 20.9a1.998 1.998 0 01-2.827 0l-4.244-4.243a8 8 0 1111.314 0z" />
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
							d="M15 11a3 3 0 11-6 0 3 3 0 016 0z" />
					</svg>
					Mark My Attendance
				</button>

			{:else if markState === 'success'}
				<button onclick={() => goto('/')} class="btn-success btn-lg w-full">
					Return to Dashboard
				</button>

			{:else if markState === 'error'}
				<button onclick={() => { markState = 'ready'; error = ''; }} class="btn-outline btn-lg w-full">
					Try Again
				</button>
				<button onclick={() => goto('/')} class="btn-ghost w-full">
					Go Back
				</button>
			{/if}
		</div>
	</main>

	<!-- Security info footer -->
	<footer class="py-3 text-center">
		<p class="text-[10px] text-text-muted">
			🔒 Your location is verified through 8 security layers
		</p>
	</footer>
</div>
