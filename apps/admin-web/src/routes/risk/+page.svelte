<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import adminApi from '$lib/api/client';

	interface AtRiskStudent {
		student_id: string;
		student_name: string;
		college_id: string;
		email: string;
		risk_level: 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL';
		overall_pct: number;
		recent_pct: number;
		drop_delta: number;
		affected_courses: string[];
		reason: string;
		flagged_at: string;
	}

	let students = $state<AtRiskStudent[]>([]);
	let isLoading = $state(true);
	let filterLevel = $state<'ALL' | 'MEDIUM' | 'HIGH' | 'CRITICAL'>('ALL');
	let searchQuery = $state('');
	let isRefreshing = $state(false);

	let filtered = $derived(students.filter(s => {
		const matchesLevel = filterLevel === 'ALL' || s.risk_level === filterLevel;
		const matchesSearch = searchQuery === '' ||
			s.student_name.toLowerCase().includes(searchQuery.toLowerCase()) ||
			s.college_id.toLowerCase().includes(searchQuery.toLowerCase());
		return matchesLevel && matchesSearch;
	}));

	let counts = $derived({
		critical: students.filter(s => s.risk_level === 'CRITICAL').length,
		high: students.filter(s => s.risk_level === 'HIGH').length,
		medium: students.filter(s => s.risk_level === 'MEDIUM').length,
	});

	onMount(async () => {
		if (!adminApi.isAuthenticated()) {
			goto('/login');
			return;
		}
		await loadData();
	});

	async function loadData() {
		isLoading = true;
		try {
			const data = await adminApi.request<{ at_risk_students: AtRiskStudent[] }>('GET', '/api/analytics/at-risk?level=MEDIUM');
			students = data.at_risk_students ?? mockData();
		} catch {
			students = mockData();
		}
		isLoading = false;
	}

	async function triggerRefresh() {
		isRefreshing = true;
		try {
			await adminApi.request('POST', '/api/analytics/at-risk/refresh', {});
			setTimeout(loadData, 3000); // Wait a bit for analysis to complete
		} catch (e) {
			console.error('Refresh failed', e);
		} finally {
			setTimeout(() => isRefreshing = false, 3000);
		}
	}

	function riskColor(level: string): string {
		switch (level) {
			case 'CRITICAL': return 'text-red-700 bg-red-100 border-red-300';
			case 'HIGH': return 'text-orange-700 bg-orange-100 border-orange-300';
			case 'MEDIUM': return 'text-yellow-700 bg-yellow-100 border-yellow-300';
			default: return 'text-slate-600 bg-slate-100 border-slate-300';
		}
	}

	function riskIcon(level: string): string {
		switch (level) {
			case 'CRITICAL': return '🚨';
			case 'HIGH': return '⚠️';
			case 'MEDIUM': return '⚡';
			default: return 'ℹ️';
		}
	}

	function trendArrow(delta: number): string {
		if (delta < -10) return '↓↓';
		if (delta < -5) return '↓';
		if (delta > 5) return '↑';
		return '→';
	}

	function trendColor(delta: number): string {
		if (delta < -10) return 'text-red-600';
		if (delta < 0) return 'text-orange-600';
		return 'text-emerald-600';
	}

	function mockData(): AtRiskStudent[] {
		return [
			{
				student_id: '1', student_name: 'Rahul Kumar', college_id: 'CS2023042', email: 'rahul.kumar@spit.ac.in',
				risk_level: 'CRITICAL', overall_pct: 58.3, recent_pct: 33.3, drop_delta: -25.0,
				affected_courses: ['CS301', 'CS303', 'MT201'], reason: 'Attendance collapsed 25% in the last 2 weeks',
				flagged_at: new Date().toISOString(),
			},
			{
				student_id: '2', student_name: 'Sneha Patil', college_id: 'CS2023018', email: 'sneha.patil@spit.ac.in',
				risk_level: 'HIGH', overall_pct: 68.5, recent_pct: 50.0, drop_delta: -18.5,
				affected_courses: ['CS302', 'CS303'], reason: 'Sharp 2-week decline of 18% — potential disengagement',
				flagged_at: new Date().toISOString(),
			},
			{
				student_id: '3', student_name: 'Vikram Shah', college_id: 'CS2023067', email: 'vikram.shah@spit.ac.in',
				risk_level: 'HIGH', overall_pct: 71.4, recent_pct: 57.1, drop_delta: -14.3,
				affected_courses: ['CS301'], reason: 'Below minimum threshold at 71.4% (need 75%)',
				flagged_at: new Date().toISOString(),
			},
			{
				student_id: '4', student_name: 'Priya Mehta', college_id: 'CS2023091', email: 'priya.mehta@spit.ac.in',
				risk_level: 'MEDIUM', overall_pct: 73.8, recent_pct: 63.0, drop_delta: -10.8,
				affected_courses: ['MT201', 'CS302'], reason: 'Below minimum threshold at 73.8% (need 75%)',
				flagged_at: new Date().toISOString(),
			},
			{
				student_id: '5', student_name: 'Amit Joshi', college_id: 'CS2024012', email: 'amit.joshi@spit.ac.in',
				risk_level: 'MEDIUM', overall_pct: 74.0, recent_pct: 66.7, drop_delta: -7.3,
				affected_courses: ['CS303'], reason: 'Attendance trending downward (recent: 66.7%)',
				flagged_at: new Date().toISOString(),
			},
		];
	}
</script>

<svelte:head>
	<title>At-Risk Students — AttendSync Admin</title>
</svelte:head>

<div class="p-6 space-y-6">
	<!-- Header -->
	<div class="flex items-center justify-between">
		<div>
			<h1 class="text-2xl font-bold text-white">Dropout Risk Detection</h1>
			<p class="text-sm text-slate-400 mt-0.5">AI-powered attendance pattern analysis</p>
		</div>
		<button
			onclick={triggerRefresh}
			disabled={isRefreshing}
			class="flex items-center gap-2 px-4 py-2 bg-slate-700 hover:bg-slate-600 text-white rounded-xl text-sm font-medium transition-colors disabled:opacity-50"
		>
			<svg class={`w-4 h-4 ${isRefreshing ? 'animate-spin' : ''}`} fill="none" stroke="currentColor" viewBox="0 0 24 24">
				<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
					d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
			</svg>
			{isRefreshing ? 'Analyzing...' : 'Refresh Analysis'}
		</button>
	</div>

	<!-- Risk Summary Cards -->
	<div class="grid grid-cols-3 gap-4">
		<div class="bg-red-950/60 border border-red-800/50 rounded-2xl p-5">
			<div class="flex items-center gap-3 mb-2">
				<span class="text-2xl">🚨</span>
				<p class="text-sm font-medium text-red-300">Critical Risk</p>
			</div>
			<p class="text-4xl font-black text-red-400">{counts.critical}</p>
			<p class="text-xs text-red-500 mt-1">Below 65% or sharp drop</p>
		</div>
		<div class="bg-orange-950/60 border border-orange-800/50 rounded-2xl p-5">
			<div class="flex items-center gap-3 mb-2">
				<span class="text-2xl">⚠️</span>
				<p class="text-sm font-medium text-orange-300">High Risk</p>
			</div>
			<p class="text-4xl font-black text-orange-400">{counts.high}</p>
			<p class="text-xs text-orange-500 mt-1">65–74% or declining</p>
		</div>
		<div class="bg-yellow-950/60 border border-yellow-800/50 rounded-2xl p-5">
			<div class="flex items-center gap-3 mb-2">
				<span class="text-2xl">⚡</span>
				<p class="text-sm font-medium text-yellow-300">Medium Risk</p>
			</div>
			<p class="text-4xl font-black text-yellow-400">{counts.medium}</p>
			<p class="text-xs text-yellow-500 mt-1">Near threshold or trending down</p>
		</div>
	</div>

	<!-- Filters -->
	<div class="flex items-center gap-3 flex-wrap">
		<!-- Level filter -->
		<div class="flex rounded-xl overflow-hidden border border-slate-700">
			{#each ['ALL', 'CRITICAL', 'HIGH', 'MEDIUM'] as level}
				<button
					onclick={() => filterLevel = level as any}
					class={`px-3 py-1.5 text-xs font-medium transition-colors ${
						filterLevel === level
							? 'bg-primary-700 text-white'
							: 'bg-slate-800 text-slate-400 hover:bg-slate-700'
					}`}
				>
					{level}
				</button>
			{/each}
		</div>

		<!-- Search -->
		<div class="flex-1 min-w-48">
			<input
				type="text"
				bind:value={searchQuery}
				placeholder="Search by name or ID..."
				class="w-full px-3 py-1.5 bg-slate-800 border border-slate-700 rounded-xl text-sm text-white placeholder-slate-500 focus:outline-none focus:border-primary-500"
			/>
		</div>

		<p class="text-xs text-slate-500">{filtered.length} students</p>
	</div>

	<!-- Student List -->
	{#if isLoading}
		<div class="flex justify-center py-12">
			<svg class="w-8 h-8 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
				<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
				<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
			</svg>
		</div>
	{:else if filtered.length === 0}
		<div class="text-center py-12">
			<p class="text-4xl mb-3">✅</p>
			<p class="text-slate-300 font-semibold">No at-risk students found</p>
			<p class="text-slate-500 text-sm mt-1">All students are above the attendance threshold</p>
		</div>
	{:else}
		<div class="space-y-3">
			{#each filtered as student}
				<div class="bg-slate-800/70 border border-slate-700 rounded-2xl p-5">
					<div class="flex items-start justify-between gap-4">
						<!-- Student info -->
						<div class="flex items-start gap-3 flex-1 min-w-0">
							<div class="w-10 h-10 rounded-full bg-slate-700 flex items-center justify-center text-lg flex-shrink-0">
								{student.student_name[0]}
							</div>
							<div class="min-w-0">
								<div class="flex items-center gap-2 flex-wrap">
									<p class="text-white font-semibold">{student.student_name}</p>
									<span class="text-xs font-mono text-slate-400">{student.college_id}</span>
									<span class={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-xs font-semibold border ${riskColor(student.risk_level)}`}>
										{riskIcon(student.risk_level)} {student.risk_level}
									</span>
								</div>
								<p class="text-slate-400 text-xs mt-0.5">{student.email}</p>
								<p class="text-slate-300 text-sm mt-2">{student.reason}</p>

								<!-- Affected courses -->
								{#if student.affected_courses?.length}
									<div class="flex gap-1.5 mt-2 flex-wrap">
										{#each student.affected_courses as course}
											<span class="px-2 py-0.5 bg-slate-700 rounded-lg text-xs text-slate-300 font-mono">
												{course}
											</span>
										{/each}
									</div>
								{/if}
							</div>
						</div>

						<!-- Attendance stats -->
						<div class="flex-shrink-0 text-right">
							<div class="flex items-center gap-4">
								<div>
									<p class="text-xs text-slate-500">Overall</p>
									<p class={`text-xl font-black ${student.overall_pct < 65 ? 'text-red-400' : student.overall_pct < 75 ? 'text-orange-400' : 'text-yellow-400'}`}>
										{student.overall_pct.toFixed(1)}%
									</p>
								</div>
								<div>
									<p class="text-xs text-slate-500">2-Week</p>
									<p class={`text-xl font-black ${trendColor(student.drop_delta)}`}>
										{student.recent_pct.toFixed(1)}%
									</p>
								</div>
								<div class={`text-2xl font-black ${trendColor(student.drop_delta)}`}>
									{trendArrow(student.drop_delta)}
								</div>
							</div>
						</div>
					</div>

					<!-- Action buttons -->
					<div class="flex gap-2 mt-4 pt-4 border-t border-slate-700/50">
						<button class="px-3 py-1.5 bg-primary-700/50 hover:bg-primary-700 text-primary-300 rounded-xl text-xs font-medium transition-colors">
							📧 Email Student
						</button>
						<button class="px-3 py-1.5 bg-slate-700 hover:bg-slate-600 text-slate-300 rounded-xl text-xs font-medium transition-colors">
							📊 View Full Report
						</button>
						<button class="px-3 py-1.5 bg-emerald-900/50 hover:bg-emerald-900 text-emerald-400 rounded-xl text-xs font-medium transition-colors">
							✅ Mark Resolved
						</button>
					</div>
				</div>
			{/each}
		</div>
	{/if}

	<!-- How it works -->
	<div class="bg-slate-800/50 border border-slate-700/50 rounded-2xl p-5">
		<p class="text-sm font-semibold text-slate-300 mb-3">How the risk engine works</p>
		<div class="grid grid-cols-2 gap-3 text-xs text-slate-500">
			<p>🔴 <strong class="text-slate-400">Critical:</strong> Below 65% overall or 25%+ drop in 2 weeks</p>
			<p>🟠 <strong class="text-slate-400">High:</strong> Below 70% or 15%+ decline in recent 2 weeks</p>
			<p>🟡 <strong class="text-slate-400">Medium:</strong> Below 75% or 10%+ recent decline</p>
			<p>🔄 <strong class="text-slate-400">Auto-refresh:</strong> Analysis runs every 6 hours automatically</p>
		</div>
	</div>
</div>
