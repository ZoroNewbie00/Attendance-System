<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import api from '$lib/api/client';

	let requests = $state<Array<{
		id: string;
		course_id: string;
		request_type: string;
		start_date: string;
		end_date: string;
		reason: string;
		status: string;
		review_note?: string;
		created_at: string;
	}>>([]);

	let showForm = $state(false);
	let isLoading = $state(true);
	let isSubmitting = $state(false);
	let error = $state('');
	let successMsg = $state('');
	let courses = $state<Array<{ id: string; label: string }>>([]);

	// Form fields
	let courseId = $state('');
	let requestType = $state('MEDICAL');
	let startDate = $state('');
	let endDate = $state('');
	let reason = $state('');
	let documentUrl = $state('');
	let documentName = $state('');
	let isUploadingDoc = $state(false);

	onMount(async () => {
		if (!api.isAuthenticated()) { goto('/login'); return; }
		await Promise.all([loadCourses(), loadRequests()]);
	});

	async function loadCourses() {
		try {
			const data = await api.getAttendanceStats();
			courses = (data.summaries ?? []).map((summary) => ({
				id: summary.course_id,
				label: summary.course_name,
			}));
			if (courses.length > 0 && !courseId) {
				courseId = courses[0].id;
			}
		} catch (err) {
			courses = [];
			courseId = '';
		}
	}

	async function loadRequests() {
		isLoading = true;
		try {
			const data = await api.getMyLeaveRequests();
			requests = data.requests || [];
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to load requests';
		} finally {
			isLoading = false;
		}
	}

	async function handleFileSelect(e: Event) {
		const input = e.target as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;

		isUploadingDoc = true;
		error = '';
		try {
			const result = await api.uploadLeaveDocument(file);
			documentUrl = result.document_url;
			documentName = file.name;
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to upload document';
			input.value = '';
		} finally {
			isUploadingDoc = false;
		}
	}

	function clearDocument() {
		documentUrl = '';
		documentName = '';
	}

	async function handleSubmit(e: Event) {
		e.preventDefault();
		if (!courseId || !startDate || !endDate || !reason) {
			error = 'Please fill all required fields.';
			return;
		}

		isSubmitting = true;
		error = '';

		try {
			await api.submitLeaveRequest({
				course_id: courseId,
				request_type: requestType,
				start_date: startDate,
				end_date: endDate,
				reason,
				document_url: documentUrl || undefined,
			});
			successMsg = 'Leave request submitted successfully!';
			showForm = false;
			courseId = ''; reason = ''; startDate = ''; endDate = '';
			clearDocument();
			await loadRequests();
			setTimeout(() => successMsg = '', 3000);
		} catch (err) {
			error = err instanceof Error ? err.message : 'Failed to submit request';
		} finally {
			isSubmitting = false;
		}
	}

	function statusColor(status: string): string {
		switch (status) {
			case 'APPROVED': return 'bg-emerald-100 text-emerald-700';
			case 'REJECTED': return 'bg-red-100 text-red-700';
			default: return 'bg-amber-100 text-amber-700';
		}
	}

	function typeIcon(type: string): string {
		switch (type) {
			case 'MEDICAL': return '🏥';
			case 'FAMILY': return '👨‍👩‍👧';
			case 'ACADEMIC': return '📚';
			default: return '📝';
		}
	}
</script>

<svelte:head>
	<title>Leave Requests — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-gradient-to-b from-slate-50 to-blue-50/30 pb-24">
	<!-- Header -->
	<header class="bg-white/80 backdrop-blur-md border-b border-slate-200 sticky top-0 z-10">
		<div class="max-w-lg mx-auto px-4 py-3 flex items-center justify-between">
			<div class="flex items-center gap-3">
				<button onclick={() => goto('/')} class="text-slate-400 hover:text-slate-600">
					<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7" />
					</svg>
				</button>
				<h1 class="text-lg font-bold text-slate-800">Leave Requests</h1>
			</div>
			<button onclick={() => showForm = !showForm} class="text-sm font-medium text-indigo-600 hover:text-indigo-700">
				{showForm ? 'Cancel' : '+ New Request'}
			</button>
		</div>
	</header>

	<main class="max-w-lg mx-auto px-4 py-6 space-y-4">
		{#if error}
			<div class="bg-red-50 border border-red-200 rounded-xl p-3">
				<p class="text-sm text-red-600">{error}</p>
			</div>
		{/if}

		{#if successMsg}
			<div class="bg-emerald-50 border border-emerald-200 rounded-xl p-3 animate-fade-in">
				<p class="text-sm text-emerald-600">{successMsg}</p>
			</div>
		{/if}

		<!-- New Request Form -->
		{#if showForm}
			<form onsubmit={handleSubmit} class="bg-white rounded-2xl shadow-sm border border-slate-200 p-5 space-y-4 animate-fade-in">
				<h2 class="text-base font-semibold text-slate-800">Submit Leave Request</h2>

				<div>
					<label for="leave-course" class="block text-sm font-medium text-slate-500 mb-1">Course</label>
					{#if courses.length > 0}
						<select id="leave-course" bind:value={courseId} class="w-full px-3 py-2.5 border border-slate-200 rounded-xl text-sm focus:outline-none focus:ring-2 focus:ring-indigo-500/30 focus:border-indigo-400">
							<option value="">Select your course</option>
							{#each courses as course}
								<option value={course.id}>{course.label}</option>
							{/each}
						</select>
					{:else}
						<input id="leave-course" type="text" value={courseId} readonly placeholder="No enrolled courses found" class="w-full px-3 py-2.5 border border-slate-200 rounded-xl text-sm bg-slate-50 text-slate-500 cursor-not-allowed" />
					{/if}
					<p class="mt-1 text-xs text-slate-400">Use one of your enrolled courses; course codes like CS301 are not valid leave request IDs.</p>
				</div>

				<div>
					<label for="leave-type" class="block text-sm font-medium text-slate-500 mb-1">Type</label>
					<select id="leave-type" bind:value={requestType} class="w-full px-3 py-2.5 border border-slate-200 rounded-xl text-sm focus:outline-none focus:ring-2 focus:ring-indigo-500/30">
						<option value="MEDICAL">🏥 Medical</option>
						<option value="FAMILY">👨‍👩‍👧 Family</option>
						<option value="ACADEMIC">📚 Academic</option>
						<option value="OTHER">📝 Other</option>
					</select>
				</div>

				<div class="grid grid-cols-2 gap-3">
					<div>
						<label for="leave-start" class="block text-sm font-medium text-slate-500 mb-1">From</label>
						<input id="leave-start" type="date" bind:value={startDate} class="w-full px-3 py-2.5 border border-slate-200 rounded-xl text-sm focus:outline-none focus:ring-2 focus:ring-indigo-500/30" />
					</div>
					<div>
						<label for="leave-end" class="block text-sm font-medium text-slate-500 mb-1">To</label>
						<input id="leave-end" type="date" bind:value={endDate} class="w-full px-3 py-2.5 border border-slate-200 rounded-xl text-sm focus:outline-none focus:ring-2 focus:ring-indigo-500/30" />
					</div>
				</div>

				<div>
					<label for="leave-reason" class="block text-sm font-medium text-slate-500 mb-1">Reason</label>
					<textarea id="leave-reason" bind:value={reason} rows="3" placeholder="Describe the reason for your leave..." class="w-full px-3 py-2.5 border border-slate-200 rounded-xl text-sm focus:outline-none focus:ring-2 focus:ring-indigo-500/30 resize-none" />
				</div>

				<div>
					<label for="leave-document" class="block text-sm font-medium text-slate-500 mb-1">Supporting document (optional)</label>
					{#if documentName}
						<div class="flex items-center justify-between px-3 py-2.5 border border-slate-200 rounded-xl text-sm bg-slate-50">
							<span class="truncate text-slate-700">📎 {documentName}</span>
							<button type="button" onclick={clearDocument} class="text-slate-400 hover:text-red-500 ml-2">✕</button>
						</div>
					{:else}
						<input id="leave-document" type="file" accept="application/pdf,image/jpeg,image/png" disabled={isUploadingDoc} onchange={handleFileSelect} class="w-full text-sm text-slate-600 file:mr-3 file:py-2 file:px-3 file:rounded-lg file:border-0 file:text-sm file:font-medium file:bg-indigo-50 file:text-indigo-600 hover:file:bg-indigo-100" />
						{#if isUploadingDoc}
							<p class="text-xs text-slate-400 mt-1">Uploading…</p>
						{/if}
					{/if}
					<p class="text-xs text-slate-400 mt-1">PDF, JPEG, or PNG, up to 10MB</p>
				</div>

				<button type="submit" disabled={isSubmitting || isUploadingDoc} class="w-full py-2.5 bg-indigo-600 hover:bg-indigo-700 text-white rounded-xl text-sm font-medium transition-colors disabled:opacity-50">
					{isSubmitting ? 'Submitting...' : 'Submit Request'}
				</button>
			</form>
		{/if}

		<!-- Requests List -->
		{#if isLoading}
			<div class="text-center py-12">
				<div class="w-8 h-8 border-2 border-indigo-200 border-t-indigo-600 rounded-full animate-spin mx-auto" />
				<p class="text-sm text-slate-400 mt-3">Loading requests...</p>
			</div>
		{:else if requests.length === 0}
			<div class="text-center py-12">
				<p class="text-4xl mb-3">📋</p>
				<p class="text-sm text-slate-500">No leave requests yet.</p>
				<p class="text-xs text-slate-400 mt-1">Tap "+ New Request" to submit one.</p>
			</div>
		{:else}
			{#each requests as req}
				<div class="bg-white rounded-2xl shadow-sm border border-slate-200 p-4 animate-fade-in">
					<div class="flex items-start justify-between mb-2">
						<div class="flex items-center gap-2">
							<span class="text-lg">{typeIcon(req.request_type)}</span>
							<div>
								<p class="text-sm font-medium text-slate-800">{req.request_type} Leave</p>
								<p class="text-xs text-slate-400">{new Date(req.created_at).toLocaleDateString()}</p>
							</div>
						</div>
						<span class="px-2 py-0.5 rounded-full text-xs font-medium {statusColor(req.status)}">
							{req.status}
						</span>
					</div>
					<p class="text-sm text-slate-600 mb-2">{req.reason}</p>
					<div class="flex items-center gap-4 text-xs text-slate-400">
						<span>📅 {req.start_date} → {req.end_date}</span>
					</div>
					{#if req.review_note}
						<div class="mt-2 bg-slate-50 rounded-lg p-2">
							<p class="text-xs text-slate-500"><span class="font-medium">Note:</span> {req.review_note}</p>
						</div>
					{/if}
				</div>
			{/each}
		{/if}
	</main>
</div>
