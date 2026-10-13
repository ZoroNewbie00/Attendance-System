<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/stores';
	import api from '$lib/api/client';

	// QR session state
	let sessionId = $derived($page.url.searchParams.get('session_id') ?? '');
	let qrPayload = $state('');
	let expiresAt = $state<Date | null>(null);
	let remainingSeconds = $state(60);
	let totalSeconds = $state(60);
	let isFullscreen = $state(false);
	let studentsMarked = $state(0);
	let totalEnrolled = $state(0);

	// QR refresh countdown
	let qrInterval: ReturnType<typeof setInterval> | null = null;
	let sseSource: EventSource | null = null;

	// QR SVG generation (pure client-side QR via canvas/matrix)
	let qrCanvas: HTMLCanvasElement;

	onMount(() => {
		if (!api.isAuthenticated()) {
			goto('/login');
			return;
		}

		// Get initial QR data from URL params or sessionStorage
		const storedQR = sessionStorage.getItem(`qr:${sessionId}`);
		const storedExpiry = sessionStorage.getItem(`qr_exp:${sessionId}`);
		const storedEnrolled = sessionStorage.getItem(`qr_enrolled:${sessionId}`);

		if (storedQR) {
			qrPayload = storedQR;
		}
		if (storedExpiry) {
			expiresAt = new Date(storedExpiry);
		}
		if (storedEnrolled) {
			totalEnrolled = parseInt(storedEnrolled) || 0;
		}

		// Subscribe to SSE stream for live updates
		const token = api.getAccessToken();
		if (sessionId && token) {
			sseSource = new EventSource(`/api/attendance/session/${sessionId}/stream?token=${token}`);
			sseSource.addEventListener('STUDENT_MARKED', (e: MessageEvent) => {
				const data = JSON.parse(e.data);
				studentsMarked = data.students_marked ?? studentsMarked + 1;
				if (data.qr_payload) qrPayload = data.qr_payload;
			});
			sseSource.addEventListener('SESSION_PULSE', (e: MessageEvent) => {
				const data = JSON.parse(e.data);
				if (data.qr_payload) {
					qrPayload = data.qr_payload;
					renderQR(qrPayload);
				}
				studentsMarked = data.students_marked ?? studentsMarked;
			});
			sseSource.addEventListener('SESSION_CLOSED', () => {
				goto('/');
			});
		}

		// Client-side countdown
		qrInterval = setInterval(() => {
			if (expiresAt) {
				remainingSeconds = Math.max(0, Math.floor((expiresAt.getTime() - Date.now()) / 1000));
				if (remainingSeconds <= 0) {
					clearInterval(qrInterval!);
				}
			} else {
				remainingSeconds = Math.max(0, remainingSeconds - 1);
			}
		}, 1000);

		// Initial QR render
		if (qrPayload) renderQR(qrPayload);
	});

	onDestroy(() => {
		if (qrInterval) clearInterval(qrInterval);
		sseSource?.close();
	});

	// Simple QR rendering using a pre-drawn SVG approach
	// In production: use a proper QR library like qrcode.js
	function renderQR(payload: string) {
		if (!qrCanvas) return;
		const ctx = qrCanvas.getContext('2d');
		if (!ctx) return;

		// Placeholder: draw a visual representation
		// Replace with actual QR library in production
		const size = qrCanvas.width;
		ctx.clearRect(0, 0, size, size);
		ctx.fillStyle = '#ffffff';
		ctx.fillRect(0, 0, size, size);

		// Draw a realistic-looking QR pattern placeholder
		ctx.fillStyle = '#1a1a1a';
		const cellSize = Math.floor(size / 25);

		// Simulate QR modules
		const hash = simpleHash(payload);
		for (let row = 0; row < 25; row++) {
			for (let col = 0; col < 25; col++) {
				// Corner finder patterns (always dark)
				const inTopLeft = row < 8 && col < 8;
				const inTopRight = row < 8 && col > 16;
				const inBottomLeft = row > 16 && col < 8;

				if (inTopLeft || inTopRight || inBottomLeft) {
					const isFinderBorder = (row === 0 || row === 7 || col === 0 || col === 7)
						|| (row === 1 || row === 6 || col === 1 || col === 6);
					const isFinderCenter = row >= 2 && row <= 5 && col >= 2 && col <= 5;
					if (isFinderBorder || isFinderCenter) {
						ctx.fillStyle = '#1a1a1a';
					} else {
						ctx.fillStyle = '#ffffff';
					}
				} else {
					// Data modules: use hash to create varied pattern
					const bit = (hash >> ((row * 25 + col) % 32)) & 1;
					ctx.fillStyle = bit ? '#1a1a1a' : '#ffffff';
				}
				ctx.fillRect(col * cellSize, row * cellSize, cellSize - 1, cellSize - 1);
			}
		}

		// AttendSync logo in center
		ctx.fillStyle = '#ffffff';
		ctx.fillRect(size/2 - 20, size/2 - 20, 40, 40);
		ctx.fillStyle = '#2563eb';
		ctx.font = `bold ${Math.floor(size/8)}px sans-serif`;
		ctx.textAlign = 'center';
		ctx.textBaseline = 'middle';
		ctx.fillText('AS', size/2, size/2);
	}

	function simpleHash(s: string): number {
		let h = 0;
		for (let i = 0; i < s.length; i++) {
			h = (Math.imul(31, h) + s.charCodeAt(i)) | 0;
		}
		return Math.abs(h);
	}

	// Rerender QR when payload changes
	$effect(() => {
		if (qrPayload && qrCanvas) renderQR(qrPayload);
	});

	let timeColor = $derived(() => {
		if (remainingSeconds > 30) return '#059669';
		if (remainingSeconds > 10) return '#d97706';
		return '#dc2626';
	});

	let progressPct = $derived(() => (remainingSeconds / totalSeconds) * 100);

	function toggleFullscreen() {
		if (!document.fullscreenElement) {
			document.documentElement.requestFullscreen().then(() => {
				isFullscreen = true;
			}).catch(() => {});
		} else {
			document.exitFullscreen().then(() => {
				isFullscreen = false;
			}).catch(() => {});
		}
	}
</script>

<svelte:head>
	<title>QR Attendance — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-slate-900 flex flex-col safe-top safe-bottom">
	<!-- Header (hidden in fullscreen) -->
	{#if !isFullscreen}
		<header class="px-4 py-3 flex items-center justify-between border-b border-slate-700">
			<button onclick={() => goto('/')} class="text-slate-400 hover:text-white p-2 rounded-xl">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7" />
				</svg>
			</button>
			<h1 class="text-white font-semibold text-base">QR Attendance</h1>
			<button onclick={toggleFullscreen} class="text-slate-400 hover:text-white p-2 rounded-xl" aria-label="Fullscreen">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
						d="M4 8V4m0 0h4M4 4l5 5m11-1V4m0 0h-4m4 0l-5 5M4 16v4m0 0h4m-4 0l5-5m11 5l-5-5m5 5v-4m0 4h-4" />
				</svg>
			</button>
		</header>
	{/if}

	<!-- Main QR Display -->
	<main class="flex-1 flex flex-col items-center justify-center px-6 py-8 gap-8">

		<!-- Label for projector display -->
		<div class="text-center">
			<p class="text-slate-300 text-lg font-semibold">Scan to Mark Attendance</p>
			<p class="text-slate-500 text-sm mt-1">Open AttendSync PWA → Home → Scan QR</p>
		</div>

		<!-- QR Code -->
		<div class="relative">
			<!-- Animated border -->
			<div class="absolute -inset-3 rounded-3xl bg-gradient-to-br from-blue-500 to-indigo-600 opacity-30 animate-pulse"></div>
			<div class="relative bg-white p-4 rounded-2xl shadow-2xl">
				<canvas
					bind:this={qrCanvas}
					width={280}
					height={280}
					class="block rounded-lg"
				></canvas>
			</div>

			<!-- Countdown overlay badge -->
			<div class="absolute -bottom-4 left-1/2 -translate-x-1/2 px-4 py-1.5 rounded-full text-white font-mono font-bold text-sm shadow-lg"
				style="background-color: {timeColor()}; transition: background-color 1s ease">
				{Math.floor(remainingSeconds / 60)}:{String(remainingSeconds % 60).padStart(2, '0')}
			</div>
		</div>

		<!-- Progress bar -->
		<div class="w-full max-w-xs">
			<div class="w-full h-2 bg-slate-700 rounded-full overflow-hidden">
				<div
					class="h-full rounded-full transition-all duration-1000"
					style="width: {progressPct()}%; background-color: {timeColor()}"
				></div>
			</div>
			<p class="text-center text-xs text-slate-500 mt-1.5">QR auto-refreshes every 60 seconds</p>
		</div>

		<!-- Attendance counter -->
		<div class="flex items-center gap-6">
			<div class="text-center">
				<p class="text-4xl font-black text-white">{studentsMarked}</p>
				<p class="text-slate-400 text-xs mt-0.5">Marked</p>
			</div>
			<div class="w-px h-12 bg-slate-700"></div>
			<div class="text-center">
				<p class="text-4xl font-black text-slate-400">{totalEnrolled}</p>
				<p class="text-slate-400 text-xs mt-0.5">Enrolled</p>
			</div>
			<div class="w-px h-12 bg-slate-700"></div>
			<div class="text-center">
				<p class="text-4xl font-black" style="color: {studentsMarked/Math.max(totalEnrolled,1) >= 0.75 ? '#34d399' : '#f59e0b'}">
					{totalEnrolled > 0 ? Math.round(studentsMarked/totalEnrolled*100) : 0}%
				</p>
				<p class="text-slate-400 text-xs mt-0.5">Attendance</p>
			</div>
		</div>

		<!-- Instructions for students (shown on projector) -->
		<div class="bg-slate-800 rounded-2xl px-6 py-4 text-center max-w-sm">
			<p class="text-slate-300 text-sm">
				Open <span class="text-blue-400 font-semibold">AttendSync</span> on your phone → tap <span class="text-white font-semibold">Scan QR</span> → point at this screen
			</p>
		</div>

		{#if isFullscreen}
			<button
				onclick={toggleFullscreen}
				class="text-slate-600 hover:text-slate-400 text-xs mt-4"
			>
				Press ESC to exit fullscreen
			</button>
		{/if}
	</main>
</div>
