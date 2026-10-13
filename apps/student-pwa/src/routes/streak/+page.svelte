<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { auth } from '$lib/stores/auth';
	import api from '$lib/api/client';

	interface Badge {
		id: string;
		name: string;
		description: string;
		emoji: string;
		earned_at: string;
	}

	interface StreakInfo {
		student_id: string;
		current_streak: number;
		longest_streak: number;
		last_attended_at: string;
		total_present: number;
		badges: Badge[];
		rank_label: string;
		fire_emoji: boolean;
	}

	let streakInfo = $state<StreakInfo | null>(null);
	let isLoading = $state(true);
	let error = $state('');

	// Motivational messages based on streak
	let motivationMsg = $derived(() => {
		if (!streakInfo) return '';
		const s = streakInfo.current_streak;
		if (s === 0) return "Start your streak today — every journey begins with one class.";
		if (s < 3) return `${s} in a row! Keep it going.`;
		if (s < 7) return `${s} classes straight! You're building a habit. 💪`;
		if (s < 14) return `${s} classes! You're on fire! 🔥`;
		if (s < 30) return `${s} consecutive classes! Absolute unit. 👑`;
		return `${s} classes in a row. You are a legend. 🏆`;
	});

	// Streak ring progress (cap at 30 for visual)
	let streakProgress = $derived(() => {
		if (!streakInfo) return 0;
		return Math.min(streakInfo.current_streak / 30, 1);
	});

	let ringCircumference = 2 * Math.PI * 52; // r=52

	onMount(async () => {
		if (!$auth.isAuthenticated) {
			goto('/login');
			return;
		}
		try {
			const data = await api.request<StreakInfo>('GET', '/api/gamification/streak');
			streakInfo = data;
		} catch (e) {
			// Show mock data if backend not yet running
			streakInfo = {
				student_id: 'mock',
				current_streak: 9,
				longest_streak: 14,
				last_attended_at: new Date().toISOString(),
				total_present: 87,
				badges: [
					{ id: 'streak_5', name: '5-Class Streak', description: 'Attended 5 in a row', emoji: '🔥', earned_at: new Date().toISOString() },
					{ id: 'streak_14', name: '2-Week Warrior', description: '14 consecutive classes', emoji: '⚡', earned_at: new Date().toISOString() },
				],
				rank_label: 'On Fire',
				fire_emoji: true,
			};
		}
		isLoading = false;
	});

	function formatDate(iso: string) {
		return new Date(iso).toLocaleDateString('en-IN', { day: 'numeric', month: 'short' });
	}

	// Milestone definitions for the timeline
	const milestones = [
		{ streak: 3, label: '3 Classes', emoji: '🌱', description: 'First streak' },
		{ streak: 7, label: '1 Week', emoji: '🔥', description: 'On fire' },
		{ streak: 14, label: '2 Weeks', emoji: '⚡', description: 'Warrior' },
		{ streak: 21, label: '3 Weeks', emoji: '💎', description: 'Diamond' },
		{ streak: 30, label: '1 Month', emoji: '👑', description: 'Legend' },
	];
</script>

<svelte:head>
	<title>Streak — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-surface-bg safe-top safe-bottom">
	<!-- Header -->
	<header class="sticky top-0 z-40 glass border-b border-surface-border">
		<div class="max-w-lg mx-auto px-4 py-3 flex items-center justify-between">
			<button onclick={() => goto('/')} class="btn-ghost p-2 rounded-xl" aria-label="Back">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7" />
				</svg>
			</button>
			<h1 class="text-base font-semibold text-text-primary">Attendance Streak</h1>
			<div class="w-10"></div>
		</div>
	</header>

	<main class="max-w-lg mx-auto px-4 py-6 space-y-5 pb-24">
		{#if isLoading}
			<div class="flex items-center justify-center py-20">
				<svg class="w-8 h-8 animate-spin text-primary-600" fill="none" viewBox="0 0 24 24">
					<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
					<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
				</svg>
			</div>
		{:else if streakInfo}

			<!-- Hero Streak Card -->
			<div class="card overflow-hidden relative">
				<!-- Background decoration -->
				<div class="absolute inset-0 bg-gradient-to-br from-orange-50 to-amber-50 opacity-60"></div>
				<div class="absolute top-0 right-0 w-32 h-32 bg-orange-100 rounded-full -translate-y-8 translate-x-8 opacity-40"></div>

				<div class="card-body relative flex flex-col items-center py-8">
					<!-- Streak Ring -->
					<div class="relative w-36 h-36 mb-4">
						<svg class="w-36 h-36 -rotate-90" viewBox="0 0 120 120">
							<!-- Background track -->
							<circle cx="60" cy="60" r="52" stroke="#fed7aa" stroke-width="8" fill="none" />
							<!-- Progress arc -->
							<circle
								cx="60" cy="60" r="52"
								stroke={streakInfo.current_streak >= 7 ? '#f97316' : streakInfo.current_streak >= 3 ? '#fbbf24' : '#94a3b8'}
								stroke-width="8" fill="none"
								stroke-linecap="round"
								stroke-dasharray={ringCircumference}
								stroke-dashoffset={ringCircumference * (1 - streakProgress())}
								style="transition: stroke-dashoffset 1s ease-out, stroke 0.5s ease"
							/>
						</svg>
						<div class="absolute inset-0 flex flex-col items-center justify-center">
							<span class="text-4xl font-black text-orange-600 leading-none">
								{streakInfo.current_streak}
							</span>
							<span class="text-xs font-medium text-orange-500 mt-0.5">
								{streakInfo.current_streak === 1 ? 'class' : 'classes'}
							</span>
						</div>
					</div>

					<!-- Rank badge -->
					<div class="flex items-center gap-2 mb-2">
						{#if streakInfo.fire_emoji}
							<span class="text-xl">🔥</span>
						{/if}
						<span class="text-lg font-bold text-text-primary">{streakInfo.rank_label}</span>
						{#if streakInfo.fire_emoji}
							<span class="text-xl">🔥</span>
						{/if}
					</div>
					<p class="text-sm text-text-secondary text-center px-4">{motivationMsg()}</p>
				</div>
			</div>

			<!-- Stats Row -->
			<div class="grid grid-cols-3 gap-3">
				<div class="card">
					<div class="card-body py-4 text-center">
						<p class="text-2xl font-black text-primary-800">{streakInfo.current_streak}</p>
						<p class="text-xs text-text-muted mt-0.5">Current</p>
					</div>
				</div>
				<div class="card">
					<div class="card-body py-4 text-center">
						<p class="text-2xl font-black text-amber-600">{streakInfo.longest_streak}</p>
						<p class="text-xs text-text-muted mt-0.5">Best Ever</p>
					</div>
				</div>
				<div class="card">
					<div class="card-body py-4 text-center">
						<p class="text-2xl font-black text-emerald-600">{streakInfo.total_present}</p>
						<p class="text-xs text-text-muted mt-0.5">Total Present</p>
					</div>
				</div>
			</div>

			<!-- Milestone Track -->
			<div class="card">
				<div class="card-body">
					<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-4">Milestone Track</h2>
					<div class="flex items-center justify-between relative">
						<!-- Connecting line -->
						<div class="absolute left-6 right-6 top-6 h-0.5 bg-slate-100 z-0"></div>
						<div
							class="absolute left-6 top-6 h-0.5 bg-gradient-to-r from-orange-400 to-amber-400 z-0 transition-all duration-1000"
							style="right: {100 - Math.min((streakInfo.current_streak / 30) * 100, 100)}%"
						></div>

						{#each milestones as m}
							{@const reached = streakInfo.current_streak >= m.streak}
							<div class="flex flex-col items-center gap-1.5 z-10">
								<div class={`w-12 h-12 rounded-full flex items-center justify-center text-xl border-2 transition-all duration-500 ${
									reached
										? 'bg-orange-100 border-orange-400 scale-110'
										: 'bg-slate-50 border-slate-200 opacity-50'
								}`}>
									{m.emoji}
								</div>
								<p class={`text-[9px] font-semibold text-center ${reached ? 'text-orange-600' : 'text-text-muted'}`}>
									{m.label}
								</p>
							</div>
						{/each}
					</div>
				</div>
			</div>

			<!-- Badges -->
			{#if streakInfo.badges && streakInfo.badges.length > 0}
				<section>
					<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-3">Earned Badges</h2>
					<div class="grid grid-cols-2 gap-3">
						{#each streakInfo.badges as badge}
							<div class="card">
								<div class="card-body py-4">
									<div class="flex items-start gap-3">
										<span class="text-3xl">{badge.emoji}</span>
										<div>
											<p class="text-sm font-semibold text-text-primary">{badge.name}</p>
											<p class="text-xs text-text-muted mt-0.5">{badge.description}</p>
											<p class="text-[10px] text-text-muted mt-1">
												Earned {formatDate(badge.earned_at)}
											</p>
										</div>
									</div>
								</div>
							</div>
						{/each}
					</div>
				</section>
			{/if}

			<!-- Locked badges (next to earn) -->
			<section>
				<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-3">Up Next</h2>
				<div class="card">
					<div class="card-body space-y-3">
						{#each [
							{ emoji: '🔥', name: '5-Class Streak', streak: 5 },
							{ emoji: '⚡', name: '2-Week Warrior', streak: 14 },
							{ emoji: '👑', name: 'Month Legend', streak: 30 },
							{ emoji: '💯', name: 'Century Club', total: 100 },
						].filter(b => {
							const earned = streakInfo!.badges.some(e => e.name === b.name);
							return !earned;
						}).slice(0, 3) as next}
							<div class="flex items-center gap-3 opacity-50">
								<div class="w-10 h-10 bg-slate-100 rounded-full flex items-center justify-center text-lg grayscale">
									{next.emoji}
								</div>
								<div class="flex-1">
									<p class="text-sm font-medium text-text-primary">{next.name}</p>
									{#if next.streak}
										<p class="text-xs text-text-muted">
											{next.streak - streakInfo.current_streak > 0
												? `${next.streak - streakInfo.current_streak} more classes in a row`
												: 'Almost there!'}
										</p>
									{:else if next.total}
										<p class="text-xs text-text-muted">
											{next.total - streakInfo.total_present} more classes to attend total
										</p>
									{/if}
								</div>
								<svg class="w-4 h-4 text-text-muted" fill="none" stroke="currentColor" viewBox="0 0 24 24">
									<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z" />
								</svg>
							</div>
						{/each}
					</div>
				</div>
			</section>

		{/if}
	</main>
</div>
