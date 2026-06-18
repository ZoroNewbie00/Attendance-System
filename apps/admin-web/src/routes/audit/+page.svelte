<script lang="ts">
	// Audit Log viewer — searchable, filterable history of all system actions
	let searchQuery = $state('');
	let actionFilter = $state('ALL');

	let auditLogs = $state([
		{ id: '1', timestamp: '2026-06-17 16:42:00', actor: 'Dr. Sharma (PROF001)', action: 'SESSION_CLOSED', target: 'Session cs301-20260617', detail: '58/65 present, 2 flagged', severity: 'info' },
		{ id: '2', timestamp: '2026-06-17 16:40:12', actor: 'System', action: 'MOCK_LOCATION_FLAGGED', target: 'Rahul Kumar (CS2023042)', detail: 'Strike 3/2 — auto-suspend triggered', severity: 'danger' },
		{ id: '3', timestamp: '2026-06-17 16:38:00', actor: 'Dr. Sharma (PROF001)', action: 'MANUAL_MARK', target: 'Sneha P. (CS2023018)', detail: 'Reason: Phone dead', severity: 'warning' },
		{ id: '4', timestamp: '2026-06-17 16:35:00', actor: 'Dr. Sharma (PROF001)', action: 'SESSION_STARTED', target: 'CS301 Scheduled', detail: 'Window: 300s, Enrolled: 65', severity: 'info' },
		{ id: '5', timestamp: '2026-06-17 16:30:00', actor: 'System', action: 'REFRESH_TOKEN_REPLAY', target: 'Vikram S. (CS2023067)', detail: 'Family revoked — possible session hijack', severity: 'danger' },
		{ id: '6', timestamp: '2026-06-17 16:20:00', actor: 'Admin (ADM001)', action: 'USER_SUSPENDED', target: 'Rahul Kumar (CS2023042)', detail: 'Auto-suspend: mock location strikes', severity: 'danger' },
		{ id: '7', timestamp: '2026-06-17 15:55:00', actor: 'Dr. Patel (PROF002)', action: 'SESSION_STARTED', target: 'CS302 Ad-hoc', detail: 'Reason: Extra revision. Window: 300s', severity: 'info' },
		{ id: '8', timestamp: '2026-06-17 15:00:00', actor: 'Admin (ADM001)', action: 'USER_CREATED', target: 'New student: CS2024089', detail: 'Role: STUDENT', severity: 'info' },
	]);

	let filteredLogs = $derived(
		auditLogs.filter(l => {
			const matchesSearch = !searchQuery ||
				l.actor.toLowerCase().includes(searchQuery.toLowerCase()) ||
				l.action.toLowerCase().includes(searchQuery.toLowerCase()) ||
				l.target.toLowerCase().includes(searchQuery.toLowerCase()) ||
				l.detail.toLowerCase().includes(searchQuery.toLowerCase());
			const matchesAction = actionFilter === 'ALL' || l.action === actionFilter;
			return matchesSearch && matchesAction;
		})
	);

	let uniqueActions = $derived([...new Set(auditLogs.map(l => l.action))].sort());
</script>

<svelte:head>
	<title>Audit Log — AttendSync Admin</title>
</svelte:head>

<div class="p-6 space-y-6">
	<div>
		<h1 class="text-2xl font-bold text-white">Audit Log</h1>
		<p class="text-sm text-slate-400 mt-0.5">Immutable record of all system actions</p>
	</div>

	<!-- Filters -->
	<div class="flex items-center gap-3">
		<div class="flex-1">
			<input type="text" bind:value={searchQuery} placeholder="Search logs..." class="input" />
		</div>
		<select bind:value={actionFilter} class="input w-auto">
			<option value="ALL">All Actions</option>
			{#each uniqueActions as action}
				<option value={action}>{action}</option>
			{/each}
		</select>
	</div>

	<!-- Logs Table -->
	<div class="card">
		<div class="table-container">
			<table class="table">
				<thead>
					<tr>
						<th>Timestamp</th>
						<th>Actor</th>
						<th>Action</th>
						<th>Target</th>
						<th>Detail</th>
					</tr>
				</thead>
				<tbody>
					{#each filteredLogs as log}
						<tr class="animate-fade-in">
							<td class="font-mono text-xs text-slate-400 whitespace-nowrap">{log.timestamp}</td>
							<td class="text-sm text-slate-300">{log.actor}</td>
							<td>
								<span class:badge-info={log.severity === 'info'}
								      class:badge-warning={log.severity === 'warning'}
								      class:badge-danger={log.severity === 'danger'}
								      class="badge font-mono text-[10px]">
									{log.action}
								</span>
							</td>
							<td class="text-sm text-white">{log.target}</td>
							<td class="text-xs text-slate-400 max-w-xs truncate">{log.detail}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<div class="px-4 py-3 border-t border-slate-800 text-xs text-slate-500">
			{filteredLogs.length} entries
		</div>
	</div>
</div>
