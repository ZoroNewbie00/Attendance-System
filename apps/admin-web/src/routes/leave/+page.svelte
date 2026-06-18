<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import adminApi from '$lib/api/client';

	let requests = $state<Array<{
		id: string;
		student_id: string;
		course_id: string;
		request_type: string;
		start_date: string;
		end_date: string;
		reason: string;
		document_url?: string;
		status: string;
		created_at: string;
	}>>([]);

	let isLoading = $state(true);
	let processing = $state<string | null>(null);
	let error = $state('');
	let reviewNote = $state('');
	let activeReview = $state<string | null>(null);

	onMount(async () => {
		if (!adminApi.isAuthenticated()) { goto('/login'); return; }
		await loadRequests();
	});

	async function loadRequests() {
		isLoading = true;
		try {
			const data = await adminApi.getPendingLeaves();
			requests = data.requests || [];
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load';
		} finally {
			isLoading = false;
		}
	}

	async function approve(id: string) {
		processing = id;
		try {
			await adminApi.approveLeave(id, reviewNote);
			requests = requests.filter(r => r.id !== id);
			activeReview = null;
			reviewNote = '';
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed';
		} finally {
			processing = null;
		}
	}

	async function reject(id: string) {
		processing = id;
		try {
			await adminApi.rejectLeave(id, reviewNote);
			requests = requests.filter(r => r.id !== id);
			activeReview = null;
			reviewNote = '';
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed';
		} finally {
			processing = null;
		}
	}

	const typeLabels: Record<string, string> = {
		MEDICAL: '🏥 Medical', FAMILY: '👨‍👩‍👧 Family',
		ACADEMIC: '📚 Academic', OTHER: '📝 Other',
	};
</script>

<svelte:head>
	<title>Leave Management — AttendSync Admin</title>
</svelte:head>

<div class="p-6 space-y-6">
	<div class="flex items-center justify-between">
		<div>
			<h1 class="text-2xl font-bold text-white">Leave Management</h1>
			<p class="text-sm text-slate-400 mt-0.5">Review and process student leave requests</p>
		</div>
		<span class="px-3 py-1 bg-amber-500/10 border border-amber-500/20 rounded-full text-sm text-amber-400 font-medium">
			{requests.length} pending
		</span>
	</div>

	{#if error}
		<div class="bg-red-900/20 border border-red-700/30 rounded-xl p-3">
			<p class="text-sm text-red-400">{error}</p>
		</div>
	{/if}

	{#if isLoading}
		<div class="text-center py-16">
			<div class="w-8 h-8 border-2 border-violet-300/20 border-t-violet-500 rounded-full animate-spin mx-auto" />
			<p class="text-sm text-slate-500 mt-3">Loading requests...</p>
		</div>
	{:else if requests.length === 0}
		<div class="text-center py-16">
			<p class="text-5xl mb-4">✅</p>
			<p class="text-lg font-medium text-white">All clear</p>
			<p class="text-sm text-slate-400 mt-1">No pending leave requests.</p>
		</div>
	{:else}
		<div class="table-container">
			<table class="table">
				<thead>
					<tr>
						<th>Student</th>
						<th>Type</th>
						<th>Dates</th>
						<th>Reason</th>
						<th>Submitted</th>
						<th>Action</th>
					</tr>
				</thead>
				<tbody>
					{#each requests as req}
						<tr>
							<td>
								<p class="text-sm text-white font-mono">{req.student_id.slice(0, 8)}...</p>
							</td>
							<td>
								<span class="text-sm">{typeLabels[req.request_type] || req.request_type}</span>
							</td>
							<td class="text-xs text-slate-400">
								{req.start_date} → {req.end_date}
							</td>
							<td>
								<p class="text-sm text-slate-300 max-w-xs truncate" title={req.reason}>{req.reason}</p>
								{#if req.document_url}
									<a href={req.document_url} target="_blank" rel="noopener" class="text-xs text-violet-400 underline">📎 Document</a>
								{/if}
							</td>
							<td class="text-xs text-slate-500">
								{new Date(req.created_at).toLocaleDateString()}
							</td>
							<td>
								{#if activeReview === req.id}
									<div class="flex items-center gap-2">
										<input
											type="text"
											bind:value={reviewNote}
											placeholder="Note..."
											class="w-24 px-2 py-1 bg-[#0a0a0f] border border-[#1e1e2e] rounded text-xs text-white"
										/>
										<button
											onclick={() => approve(req.id)}
											disabled={processing === req.id}
											class="px-2 py-1 bg-emerald-600 hover:bg-emerald-500 text-white rounded text-xs"
										>✓</button>
										<button
											onclick={() => reject(req.id)}
											disabled={processing === req.id}
											class="px-2 py-1 bg-red-600 hover:bg-red-500 text-white rounded text-xs"
										>✕</button>
									</div>
								{:else}
									<button
										onclick={() => activeReview = req.id}
										class="btn-ghost btn-sm text-xs"
									>Review</button>
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</div>
