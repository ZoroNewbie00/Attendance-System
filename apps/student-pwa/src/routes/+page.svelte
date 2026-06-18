<script lang="ts">
	import { onMount } from 'svelte';
	import { auth, firstName } from '$lib/stores/auth';
	import { goto } from '$app/navigation';
	import api from '$lib/api/client';
	import { registerPushNotifications } from '$lib/utils/push';

	let greeting = $derived(() => {
		const hour = new Date().getHours();
		if (hour < 12) return 'Good morning';
		if (hour < 17) return 'Good afternoon';
		return 'Good evening';
	});

	let isLoading = $state(true);

	let todayClasses = $state<Array<{
		id: string; code: string; name: string; time: string;
		room: string; status: string; attendance?: string; sessionId?: string;
	}>>([]);

	let courseStats = $state<Array<{
		code: string; name: string; pct: number;
		total: number; present: number; isShort: boolean;
	}>>([]);

	let overallPct = $derived(
		courseStats.length > 0
			? courseStats.reduce((sum, c) => sum + c.pct, 0) / courseStats.length
			: 0
	);

	onMount(async () => {
		if (!$auth.isAuthenticated) {
			goto('/login');
			return;
		}

		// Register push notifications (non-blocking)
		registerPushNotifications().catch(() => {});

		// Fetch attendance stats from API
		try {
			const data = await api.getAttendanceStats();
			if (data.summaries && data.summaries.length > 0) {
				courseStats = data.summaries.map(s => ({
					code: s.course_name?.split(' ')[0] || 'N/A',
					name: s.course_name || 'Unknown',
					pct: s.attendance_pct,
					total: s.total_sessions,
					present: s.present_count,
					isShort: s.is_short,
				}));
			} else {
				// Fallback mock data until backend is running
				courseStats = [
					{ code: 'CS301', name: 'Data Structures', pct: 91.3, total: 23, present: 21, isShort: false },
					{ code: 'CS302', name: 'Database Systems', pct: 78.9, total: 19, present: 15, isShort: false },
					{ code: 'CS303', name: 'Operating Systems', pct: 72.0, total: 25, present: 18, isShort: true },
					{ code: 'MT201', name: 'Linear Algebra', pct: 85.7, total: 21, present: 18, isShort: false },
				];
			}
		} catch {
			// Fallback mock data
			courseStats = [
				{ code: 'CS301', name: 'Data Structures', pct: 91.3, total: 23, present: 21, isShort: false },
				{ code: 'CS302', name: 'Database Systems', pct: 78.9, total: 19, present: 15, isShort: false },
				{ code: 'CS303', name: 'Operating Systems', pct: 72.0, total: 25, present: 18, isShort: true },
				{ code: 'MT201', name: 'Linear Algebra', pct: 85.7, total: 21, present: 18, isShort: false },
			];
		}

		// TODO: Fetch today's schedule from API
		todayClasses = [
			{ id: '1', code: 'CS301', name: 'Data Structures', time: '10:00 AM', room: 'LH-204', status: 'completed', attendance: 'PRESENT' },
			{ id: '2', code: 'CS302', name: 'Database Systems', time: '11:30 AM', room: 'LH-105', status: 'active', sessionId: 'abc-123' },
			{ id: '3', code: 'CS303', name: 'Operating Systems', time: '2:00 PM', room: 'LH-301', status: 'upcoming' },
			{ id: '4', code: 'MT201', name: 'Linear Algebra', time: '3:30 PM', room: 'LH-112', status: 'upcoming' },
		];

		isLoading = false;
	});

	function getStatusColor(status: string) {
		switch (status) {
			case 'completed': return 'bg-emerald-100 text-emerald-700 border-emerald-200';
			case 'active': return 'bg-indigo-100 text-indigo-700 border-indigo-200 animate-pulse';
			case 'upcoming': return 'bg-slate-100 text-slate-500 border-slate-200';
			default: return 'bg-slate-100 text-slate-500';
		}
	}

	function getAttendanceColor(pct: number) {
		if (pct >= 85) return 'text-emerald-600';
		if (pct >= 75) return 'text-amber-600';
		return 'text-rose-600';
	}

	function getBarColor(pct: number) {
		if (pct >= 85) return 'bg-emerald-500';
		if (pct >= 75) return 'bg-amber-500';
		return 'bg-rose-500';
	}
</script>

<svelte:head>
	<title>Dashboard — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-surface-bg safe-top safe-bottom">
	<!-- Header -->
	<header class="sticky top-0 z-40 glass border-b border-surface-border">
		<div class="max-w-lg mx-auto px-4 py-3 flex items-center justify-between">
			<div>
				<h1 class="text-lg font-bold text-text-primary">{greeting()}, {$firstName} 👋</h1>
				<p class="text-xs text-text-muted">
					{new Date().toLocaleDateString('en-IN', { weekday: 'long', month: 'short', day: 'numeric' })}
				</p>
			</div>
			<button
				onclick={() => auth.logout().then(() => goto('/login'))}
				class="btn-ghost p-2 rounded-xl"
				aria-label="Logout"
			>
				<svg class="w-5 h-5 text-text-muted" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
						d="M17 16l4-4m0 0l-4-4m4 4H7m6 4v1a3 3 0 01-3 3H6a3 3 0 01-3-3V7a3 3 0 013-3h4a3 3 0 013 3v1" />
				</svg>
			</button>
		</div>
	</header>

	<main class="max-w-lg mx-auto px-4 py-6 space-y-6">
		<!-- Overall Attendance -->
		<div class="card">
			<div class="card-body flex items-center gap-4">
				<div class="relative w-16 h-16 flex-shrink-0">
					<svg class="w-16 h-16 -rotate-90" viewBox="0 0 64 64">
						<circle cx="32" cy="32" r="28" stroke="#E2E8F0" stroke-width="5" fill="none" />
						<circle cx="32" cy="32" r="28"
							stroke={overallPct >= 75 ? '#059669' : '#E11D48'}
							stroke-width="5" fill="none" stroke-linecap="round"
							stroke-dasharray={2 * Math.PI * 28}
							stroke-dashoffset={2 * Math.PI * 28 * (1 - overallPct / 100)}
							class="transition-all duration-1000" />
					</svg>
					<span class="absolute inset-0 flex items-center justify-center text-sm font-bold font-numeric {getAttendanceColor(overallPct)}">
						{overallPct.toFixed(0)}%
					</span>
				</div>
				<div>
					<p class="text-sm font-semibold text-text-primary">Overall Attendance</p>
					<p class="text-xs text-text-muted mt-0.5">
						{overallPct >= 75 ? '✅ You\'re above the 75% threshold' : '⚠️ Below 75% — attend more classes!'}
					</p>
				</div>
			</div>
		</div>

		<!-- Today's Schedule -->
		<section>
			<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-3">Today's Classes</h2>
			<div class="space-y-2.5">
				{#each todayClasses as cls}
					<div class="card">
						<div class="card-body flex items-center gap-3 py-3.5">
							<!-- Time -->
							<div class="w-14 flex-shrink-0 text-center">
								<p class="text-xs font-semibold font-numeric text-text-primary">{cls.time}</p>
								<p class="text-[10px] text-text-muted">{cls.room}</p>
							</div>

							<!-- Divider -->
							<div class="w-px h-10 bg-surface-border flex-shrink-0"></div>

							<!-- Course info -->
							<div class="flex-1 min-w-0">
								<div class="flex items-center gap-2">
									<p class="text-sm font-semibold text-text-primary truncate">{cls.name}</p>
									<span class="text-[10px] font-mono text-text-muted">{cls.code}</span>
								</div>
								<div class="mt-1">
									<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-semibold border {getStatusColor(cls.status)}">
										{#if cls.status === 'completed'}
											✓ {cls.attendance}
										{:else if cls.status === 'active'}
											● LIVE
										{:else}
											Upcoming
										{/if}
									</span>
								</div>
							</div>

							<!-- Action -->
							{#if cls.status === 'active'}
								<button
									onclick={() => goto(`/attend/${cls.sessionId}`)}
									class="btn-primary text-xs px-3 py-2 rounded-xl"
								>
									Mark
								</button>
							{/if}
						</div>
					</div>
				{/each}
			</div>
		</section>

		<!-- Course-wise Attendance -->
		<section>
			<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-3">Course Attendance</h2>
			<div class="card">
				<div class="card-body space-y-4">
					{#each courseStats as course}
						<div>
							<div class="flex items-center justify-between mb-1.5">
								<div class="flex items-center gap-2">
									<span class="text-sm font-medium text-text-primary">{course.code}</span>
									{#if course.isShort}
										<span class="text-[10px] px-1.5 py-0.5 rounded bg-rose-100 text-rose-600 font-semibold">SHORT</span>
									{/if}
								</div>
								<span class="text-sm font-bold font-numeric {getAttendanceColor(course.pct)}">{course.pct.toFixed(1)}%</span>
							</div>
							<div class="w-full h-1.5 bg-slate-100 rounded-full overflow-hidden">
								<div class="h-full rounded-full transition-all duration-700 {getBarColor(course.pct)}"
									 style="width: {course.pct}%"></div>
							</div>
							<p class="text-[10px] text-text-muted mt-0.5">{course.present}/{course.total} classes attended</p>
						</div>
					{/each}
				</div>
			</div>
		</section>
	</main>

	<!-- Bottom Navigation -->
	<nav class="fixed bottom-0 left-0 right-0 glass border-t border-surface-border safe-bottom z-40">
		<div class="max-w-lg mx-auto px-4 py-2 flex items-center justify-around">
			<button class="flex flex-col items-center gap-0.5 py-1 px-3 text-primary-800">
				<svg class="w-5 h-5" fill="currentColor" viewBox="0 0 24 24">
					<path d="M3 13h8V3H3v10zm0 8h8v-6H3v6zm10 0h8V11h-8v10zm0-18v6h8V3h-8z" />
				</svg>
				<span class="text-[10px] font-semibold">Home</span>
			</button>
			<button onclick={() => goto('/history')} class="flex flex-col items-center gap-0.5 py-1 px-3 text-text-muted">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
						d="M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z" />
				</svg>
				<span class="text-[10px] font-medium">History</span>
			</button>
			<button onclick={() => goto('/leave')} class="flex flex-col items-center gap-0.5 py-1 px-3 text-text-muted">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
						d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
				</svg>
				<span class="text-[10px] font-medium">Leave</span>
			</button>
			<button class="flex flex-col items-center gap-0.5 py-1 px-3 text-text-muted">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
						d="M16 7a4 4 0 11-8 0 4 4 0 018 0zM12 14a7 7 0 00-7 7h14a7 7 0 00-7-7z" />
				</svg>
				<span class="text-[10px] font-medium">Profile</span>
			</button>
		</div>
	</nav>
</div>
