<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import adminApi from '$lib/api/client';

	// Admin Dashboard — overview of system health and key metrics
	let isLoading = $state(true);

	let stats = $state({
		totalStudents: 0,
		totalFaculty: 0,
		activeSessions: 0,
		todayAttendance: 0,
		flaggedRecords: 0,
		systemUptime: '—',
	});

	let recentActivity = $state<Array<{ time: string; action: string; actor: string; detail: string }>>([]);
	let flaggedStudents = $state<Array<{ name: string; id: string; strikes: number; lastFlag: string; course: string }>>([]);

	onMount(async () => {
		if (!adminApi.isAuthenticated()) {
			goto('/login');
			return;
		}

		// Fetch dashboard data from API
		try {
			// TODO: Replace with real API calls when backend dashboard endpoint exists
			// const data = await adminApi.request('GET', '/api/admin/dashboard');
			stats = {
				totalStudents: 2847,
				totalFaculty: 142,
				activeSessions: 3,
				todayAttendance: 87.4,
				flaggedRecords: 12,
				systemUptime: '99.97%',
			};

			recentActivity = [
				{ time: '2m ago', action: 'Session closed', actor: 'Dr. Sharma', detail: 'CS301 — 58/65 present' },
				{ time: '5m ago', action: 'Flagged record', actor: 'System', detail: 'Mock location suspected — Rahul K. (CS2023042)' },
				{ time: '12m ago', action: 'Session opened', actor: 'Dr. Patel', detail: 'CS302 — 58 enrolled' },
				{ time: '18m ago', action: 'Manual mark', actor: 'Dr. Gupta', detail: 'Added Priya S. to CS303 session' },
				{ time: '25m ago', action: 'User created', actor: 'Admin', detail: 'New student: Amit J. (CS2024089)' },
			];

			flaggedStudents = [
				{ name: 'Rahul Kumar', id: 'CS2023042', strikes: 3, lastFlag: 'Mock location', course: 'CS301' },
				{ name: 'Sneha P.', id: 'CS2023018', strikes: 2, lastFlag: 'VPN detected', course: 'CS302' },
				{ name: 'Vikram S.', id: 'CS2023067', strikes: 2, lastFlag: 'Velocity anomaly', course: 'CS301' },
			];
		} catch (err) {
			console.error('Failed to load dashboard:', err);
		} finally {
			isLoading = false;
		}
	});
</script>

<svelte:head>
	<title>Dashboard — AttendSync Admin</title>
</svelte:head>

<div class="p-6 space-y-6">
	<!-- Header -->
	<div class="flex items-center justify-between">
		<div>
			<h1 class="text-2xl font-bold text-white">Dashboard</h1>
			<p class="text-sm text-slate-400 mt-0.5">System overview and key metrics</p>
		</div>
		<div class="flex items-center gap-2">
			<span class="w-2 h-2 rounded-full bg-emerald-500 animate-pulse"></span>
			<span class="text-xs text-slate-400">All systems operational</span>
		</div>
	</div>

	<!-- Stat Cards -->
	<div class="grid grid-cols-2 lg:grid-cols-3 xl:grid-cols-6 gap-4">
		<div class="stat-card">
			<p class="text-xs text-slate-400 uppercase tracking-wider mb-1">Students</p>
			<p class="text-2xl font-bold font-numeric text-white">{stats.totalStudents.toLocaleString()}</p>
		</div>
		<div class="stat-card">
			<p class="text-xs text-slate-400 uppercase tracking-wider mb-1">Faculty</p>
			<p class="text-2xl font-bold font-numeric text-white">{stats.totalFaculty}</p>
		</div>
		<div class="stat-card">
			<p class="text-xs text-slate-400 uppercase tracking-wider mb-1">Active Sessions</p>
			<p class="text-2xl font-bold font-numeric text-emerald-400">{stats.activeSessions}</p>
		</div>
		<div class="stat-card">
			<p class="text-xs text-slate-400 uppercase tracking-wider mb-1">Today's Avg.</p>
			<p class="text-2xl font-bold font-numeric text-white">{stats.todayAttendance}%</p>
		</div>
		<div class="stat-card">
			<p class="text-xs text-slate-400 uppercase tracking-wider mb-1">Flagged</p>
			<p class="text-2xl font-bold font-numeric text-amber-400">{stats.flaggedRecords}</p>
		</div>
		<div class="stat-card">
			<p class="text-xs text-slate-400 uppercase tracking-wider mb-1">Uptime</p>
			<p class="text-2xl font-bold font-numeric text-emerald-400">{stats.systemUptime}</p>
		</div>
	</div>

	<div class="grid grid-cols-1 lg:grid-cols-2 gap-6">
		<!-- Recent Activity -->
		<div class="card">
			<div class="card-body">
				<h2 class="text-sm font-semibold text-slate-300 mb-4 uppercase tracking-wider">Recent Activity</h2>
				<div class="space-y-3">
					{#each recentActivity as item}
						<div class="flex items-start gap-3 animate-fade-in">
							<div class="w-1.5 h-1.5 rounded-full bg-indigo-500 mt-2 flex-shrink-0"></div>
							<div class="flex-1 min-w-0">
								<div class="flex items-center gap-2">
									<span class="text-sm font-medium text-white">{item.action}</span>
									<span class="text-xs text-slate-500">by {item.actor}</span>
								</div>
								<p class="text-xs text-slate-400 mt-0.5">{item.detail}</p>
							</div>
							<span class="text-[10px] text-slate-500 flex-shrink-0">{item.time}</span>
						</div>
					{/each}
				</div>
			</div>
		</div>

		<!-- Flagged Students -->
		<div class="card">
			<div class="card-body">
				<div class="flex items-center justify-between mb-4">
					<h2 class="text-sm font-semibold text-slate-300 uppercase tracking-wider">Flagged Students</h2>
					<span class="badge-danger">{flaggedStudents.length} active</span>
				</div>
				<div class="table-container">
					<table class="table">
						<thead>
							<tr>
								<th>Student</th>
								<th>Strikes</th>
								<th>Last Flag</th>
								<th>Action</th>
							</tr>
						</thead>
						<tbody>
							{#each flaggedStudents as student}
								<tr>
									<td>
										<div>
											<p class="font-medium text-white text-sm">{student.name}</p>
											<p class="text-[10px] text-slate-500 font-mono">{student.id}</p>
										</div>
									</td>
									<td>
										<span class="badge-warning font-numeric">{student.strikes}</span>
									</td>
									<td class="text-xs text-slate-400">{student.lastFlag}</td>
									<td>
										<button class="btn-ghost btn-sm">Review</button>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>
		</div>
	</div>
</div>
