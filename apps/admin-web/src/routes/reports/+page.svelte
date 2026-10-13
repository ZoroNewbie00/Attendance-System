<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import adminApi from '$lib/api/client';

	let isLoading = $state(false);
	let exportFormat = $state<'xlsx' | 'pdf'>('xlsx');
	let courseId = $state('');
	let fromDate = $state(new Date(Date.now() - 90 * 24 * 60 * 60 * 1000).toISOString().split('T')[0]);
	let toDate = $state(new Date().toISOString().split('T')[0]);
	let exportStatus = $state<'idle' | 'generating' | 'done' | 'error'>('idle');
	let exportError = $state('');
	let lastGenerated = $state<string | null>(null);

	// Quick preset ranges
	const presets = [
		{ label: 'Last 30 days', days: 30 },
		{ label: 'Last 3 months', days: 90 },
		{ label: 'Last 6 months', days: 180 },
		{ label: 'This year', days: 365 },
	];

	function applyPreset(days: number) {
		toDate = new Date().toISOString().split('T')[0];
		fromDate = new Date(Date.now() - days * 24 * 60 * 60 * 1000).toISOString().split('T')[0];
	}

	async function generateReport() {
		exportStatus = 'generating';
		exportError = '';

		try {
			const params = new URLSearchParams({
				format: exportFormat,
				from: fromDate,
				to: toDate,
			});
			if (courseId) params.set('course_id', courseId);

			const response = await fetch(`/api/reports/export?${params}`, {
				headers: {
					Authorization: `Bearer ${adminApi.getAccessToken()}`,
				},
			});

			if (!response.ok) {
				throw new Error(`Server returned ${response.status}`);
			}

			// Trigger browser download
			const blob = await response.blob();
			const contentDisposition = response.headers.get('Content-Disposition') ?? '';
			const filenameMatch = contentDisposition.match(/filename="?([^"]+)"?/);
			const filename = filenameMatch?.[1] ?? `AttendSync_Report.${exportFormat}`;

			const url = URL.createObjectURL(blob);
			const a = document.createElement('a');
			a.href = url;
			a.download = filename;
			a.click();
			URL.revokeObjectURL(url);

			lastGenerated = new Date().toLocaleTimeString('en-IN');
			exportStatus = 'done';
		} catch (e: any) {
			exportError = e?.message ?? 'Export failed';
			exportStatus = 'error';
		}
	}

	onMount(() => {
		if (!adminApi.isAuthenticated()) goto('/login');
	});
</script>

<svelte:head>
	<title>Reports & Export — AttendSync Admin</title>
</svelte:head>

<div class="p-6 space-y-6">
	<!-- Header -->
	<div>
		<h1 class="text-2xl font-bold text-white">Reports & Export</h1>
		<p class="text-sm text-slate-400 mt-0.5">Generate accreditation-ready attendance reports</p>
	</div>

	<!-- Report Builder -->
	<div class="bg-slate-800/70 border border-slate-700 rounded-2xl p-6 space-y-6">
		<h2 class="text-lg font-semibold text-white">Build Report</h2>

		<!-- Format selection -->
		<div>
			<label class="block text-sm font-medium text-slate-300 mb-2">Export Format</label>
			<div class="grid grid-cols-2 gap-3">
				<button
					onclick={() => exportFormat = 'xlsx'}
					class={`flex items-center gap-3 p-4 rounded-xl border-2 transition-all ${
						exportFormat === 'xlsx'
							? 'border-primary-500 bg-primary-900/30'
							: 'border-slate-700 bg-slate-800 hover:border-slate-600'
					}`}
				>
					<span class="text-3xl">📊</span>
					<div class="text-left">
						<p class="text-white font-semibold text-sm">Excel / CSV</p>
						<p class="text-slate-400 text-xs">Multi-tab spreadsheet with full data</p>
					</div>
				</button>
				<button
					onclick={() => exportFormat = 'pdf'}
					class={`flex items-center gap-3 p-4 rounded-xl border-2 transition-all ${
						exportFormat === 'pdf'
							? 'border-primary-500 bg-primary-900/30'
							: 'border-slate-700 bg-slate-800 hover:border-slate-600'
					}`}
				>
					<span class="text-3xl">📄</span>
					<div class="text-left">
						<p class="text-white font-semibold text-sm">PDF Report</p>
						<p class="text-slate-400 text-xs">Formatted report with branding</p>
					</div>
				</button>
			</div>
		</div>

		<!-- Date Range -->
		<div>
			<label class="block text-sm font-medium text-slate-300 mb-2">Date Range</label>
			<div class="flex gap-2 flex-wrap mb-3">
				{#each presets as preset}
					<button
						onclick={() => applyPreset(preset.days)}
						class="px-3 py-1.5 bg-slate-700 hover:bg-slate-600 text-slate-300 rounded-lg text-xs font-medium transition-colors"
					>
						{preset.label}
					</button>
				{/each}
			</div>
			<div class="grid grid-cols-2 gap-3">
				<div>
					<label class="block text-xs text-slate-400 mb-1">From</label>
					<input
						type="date"
						bind:value={fromDate}
						class="w-full px-3 py-2 bg-slate-700 border border-slate-600 rounded-xl text-white text-sm focus:outline-none focus:border-primary-500"
					/>
				</div>
				<div>
					<label class="block text-xs text-slate-400 mb-1">To</label>
					<input
						type="date"
						bind:value={toDate}
						class="w-full px-3 py-2 bg-slate-700 border border-slate-600 rounded-xl text-white text-sm focus:outline-none focus:border-primary-500"
					/>
				</div>
			</div>
		</div>

		<!-- Optional course filter -->
		<div>
			<label class="block text-sm font-medium text-slate-300 mb-2">Course Filter <span class="text-slate-500 font-normal">(optional)</span></label>
			<input
				type="text"
				bind:value={courseId}
				placeholder="Leave blank for all courses"
				class="w-full px-3 py-2 bg-slate-700 border border-slate-600 rounded-xl text-white text-sm placeholder-slate-500 focus:outline-none focus:border-primary-500"
			/>
		</div>

		<!-- Generate button -->
		{#if exportStatus === 'error'}
			<div class="bg-red-950/50 border border-red-800 rounded-xl p-3">
				<p class="text-red-400 text-sm">{exportError}</p>
			</div>
		{/if}

		{#if exportStatus === 'done'}
			<div class="bg-emerald-950/50 border border-emerald-800 rounded-xl p-3">
				<p class="text-emerald-400 text-sm">✅ Report generated at {lastGenerated} — check your downloads</p>
			</div>
		{/if}

		<button
			onclick={generateReport}
			disabled={exportStatus === 'generating'}
			class="w-full flex items-center justify-center gap-2 px-4 py-3 bg-primary-600 hover:bg-primary-500 disabled:opacity-50 text-white rounded-xl font-semibold transition-colors"
		>
			{#if exportStatus === 'generating'}
				<svg class="w-5 h-5 animate-spin" fill="none" viewBox="0 0 24 24">
					<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
					<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
				</svg>
				Generating Report...
			{:else}
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
						d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4" />
				</svg>
				Generate & Download {exportFormat.toUpperCase()}
			{/if}
		</button>
	</div>

	<!-- What's included -->
	<div class="bg-slate-800/50 border border-slate-700/50 rounded-2xl p-5">
		<h3 class="text-sm font-semibold text-slate-300 mb-4">Report Contents</h3>
		<div class="grid grid-cols-2 gap-4">
			{#each [
				{ icon: '📋', title: 'Course Summary', desc: 'Avg attendance, enrolled count, at-risk per course' },
				{ icon: '👥', title: 'Student Roster', desc: 'Per-student per-course attendance with RAG status' },
				{ icon: '📅', title: 'Session Log', desc: 'Every session with open/close time and headcount' },
				{ icon: '👨‍🏫', title: 'Faculty Compliance', desc: 'Session frequency vs. scheduled expectations' },
			] as section}
				<div class="flex items-start gap-2">
					<span class="text-xl">{section.icon}</span>
					<div>
						<p class="text-white text-sm font-medium">{section.title}</p>
						<p class="text-slate-500 text-xs mt-0.5">{section.desc}</p>
					</div>
				</div>
			{/each}
		</div>
	</div>

	<!-- Quick stats -->
	<div>
		<h2 class="text-lg font-semibold text-white mb-4">Quick Overview</h2>
		<div class="grid grid-cols-3 gap-4">
			{#each [
				{ label: 'Courses', value: '12', sub: 'active this semester', icon: '📚' },
				{ label: 'Below 75%', value: '47', sub: 'students at risk', icon: '⚠️' },
				{ label: 'Avg Attendance', value: '81.4%', sub: 'across all courses', icon: '📊' },
			] as stat}
				<div class="bg-slate-800/70 border border-slate-700 rounded-2xl p-4 text-center">
					<span class="text-2xl">{stat.icon}</span>
					<p class="text-2xl font-black text-white mt-2">{stat.value}</p>
					<p class="text-xs text-slate-400 mt-0.5">{stat.sub}</p>
				</div>
			{/each}
		</div>
	</div>
</div>
