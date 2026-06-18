<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import api from '$lib/api/client';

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
	let showNoteFor = $state<string | null>(null);

	onMount(async () => {
		if (!api.isAuthenticated()) { goto('/login'); return; }
		await loadPending();
	});

	async function loadPending() {
		isLoading = true;
		try {
			const data = await api.request<{ requests: typeof requests }>('GET', '/api/leave/pending');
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
			await api.request('POST', `/api/leave/${id}/approve`, { note: reviewNote });
			requests = requests.filter(r => r.id !== id);
			showNoteFor = null;
			reviewNote = '';
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to approve';
		} finally {
			processing = null;
		}
	}

	async function reject(id: string) {
		processing = id;
		try {
			await api.request('POST', `/api/leave/${id}/reject`, { note: reviewNote });
			requests = requests.filter(r => r.id !== id);
			showNoteFor = null;
			reviewNote = '';
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to reject';
		} finally {
			processing = null;
		}
	}

	function typeLabel(type: string): string {
		const labels: Record<string, string> = {
			MEDICAL: '🏥 Medical', FAMILY: '👨‍👩‍👧 Family',
			ACADEMIC: '📚 Academic', OTHER: '📝 Other',
		};
		return labels[type] || type;
	}
</script>

<svelte:head>
	<title>Leave Management — AttendSync Faculty</title>
</svelte:head>

<div class="min-h-screen bg-surface-bg">
	<header class="bg-white border-b border-surface-border">
		<div class="max-w-4xl mx-auto px-4 sm:px-6 py-4 flex items-center justify-between">
			<div class="flex items-center gap-3">
				<button onclick={() => goto('/')} class="text-text-muted hover:text-text-primary">
					<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7" />
					</svg>
				</button>
				<h1 class="text-lg font-bold text-text-primary">Leave Requests</h1>
			</div>
			<span class="badge-primary">{requests.length} pending</span>
		</div>
	</header>

	<main class="max-w-4xl mx-auto px-4 sm:px-6 py-8">
		{#if error}
			<div class="bg-danger-50 border border-danger-200 rounded-2xl p-4 mb-6">
				<p class="text-sm text-danger-700">{error}</p>
			</div>
		{/if}

		{#if isLoading}
			<div class="text-center py-16">
				<div class="w-8 h-8 border-2 border-primary-200 border-t-primary-800 rounded-full animate-spin mx-auto" />
				<p class="text-sm text-text-muted mt-3">Loading pending requests...</p>
			</div>
		{:else if requests.length === 0}
			<div class="text-center py-16">
				<p class="text-5xl mb-4">✅</p>
				<p class="text-lg font-medium text-text-primary">No pending requests</p>
				<p class="text-sm text-text-muted mt-1">All leave requests have been processed.</p>
			</div>
		{:else}
			<div class="space-y-4">
				{#each requests as req}
					<div class="card">
						<div class="card-body">
							<div class="flex items-start justify-between mb-3">
								<div>
									<span class="text-sm font-medium text-text-primary">
										{typeLabel(req.request_type)}
									</span>
									<p class="text-xs text-text-muted mt-0.5">
										Student: {req.student_id.slice(0, 8)}... • Submitted {new Date(req.created_at).toLocaleDateString()}
									</p>
								</div>
								<span class="text-xs text-text-muted">
									📅 {req.start_date} → {req.end_date}
								</span>
							</div>

							<p class="text-sm text-text-secondary bg-slate-50 rounded-xl p-3 mb-4">{req.reason}</p>

							{#if req.document_url}
								<a href={req.document_url} target="_blank" rel="noopener" class="text-xs text-primary-700 underline mb-3 inline-block">
									📎 View attached document
								</a>
							{/if}

							{#if showNoteFor === req.id}
								<div class="mb-3">
									<input
										type="text"
										bind:value={reviewNote}
										placeholder="Add a note (optional)..."
										class="input text-sm"
									/>
								</div>
							{/if}

							<div class="flex gap-3">
								{#if showNoteFor !== req.id}
									<button
										onclick={() => showNoteFor = req.id}
										class="btn-outline flex-1 text-sm"
									>
										Review
									</button>
								{:else}
									<button
										onclick={() => approve(req.id)}
										disabled={processing === req.id}
										class="btn-primary flex-1 text-sm"
									>
										{processing === req.id ? '...' : '✓ Approve'}
									</button>
									<button
										onclick={() => reject(req.id)}
										disabled={processing === req.id}
										class="btn-danger flex-1 text-sm"
									>
										{processing === req.id ? '...' : '✕ Reject'}
									</button>
								{/if}
							</div>
						</div>
					</div>
				{/each}
			</div>
		{/if}
	</main>
</div>
