<script lang="ts">
	import { goto } from '$app/navigation';
	import adminApi from '$lib/api/client';

	let collegeId = $state('');
	let password = $state('');
	let showPassword = $state(false);
	let isLoading = $state(false);
	let error = $state('');

	async function handleLogin(e: Event) {
		e.preventDefault();
		if (!collegeId || !password) {
			error = 'Please fill in all fields.';
			return;
		}

		isLoading = true;
		error = '';

		try {
			await adminApi.login(collegeId, password);
			goto('/');
		} catch (err) {
			error = err instanceof Error ? err.message : 'Login failed';
		} finally {
			isLoading = false;
		}
	}
</script>

<svelte:head>
	<title>Admin Login — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-[#0a0a0f] flex items-center justify-center p-4">
	<div class="w-full max-w-md">
		<div class="text-center mb-8">
			<div class="w-16 h-16 rounded-2xl bg-gradient-to-br from-violet-600 to-indigo-700 flex items-center justify-center mx-auto mb-4 shadow-lg shadow-violet-500/20">
				<span class="text-white text-2xl font-bold">A</span>
			</div>
			<h1 class="text-2xl font-bold text-white">AttendSync</h1>
			<p class="text-sm text-slate-400 mt-1">Admin Console</p>
		</div>

		<form onsubmit={handleLogin} class="bg-[#12121a] border border-[#1e1e2e] rounded-2xl p-8 space-y-5">
			{#if error}
				<div class="bg-red-900/30 border border-red-700/40 rounded-xl p-3">
					<p class="text-sm text-red-400">{error}</p>
				</div>
			{/if}

			<div>
				<label for="admin-id" class="block text-sm font-medium text-slate-400 mb-1.5">Admin ID</label>
				<input
					id="admin-id"
					type="text"
					bind:value={collegeId}
					placeholder="e.g. ADMIN001"
					autocomplete="username"
					class="w-full px-4 py-3 bg-[#0a0a0f] border border-[#1e1e2e] rounded-xl text-white placeholder-slate-600 focus:outline-none focus:border-violet-500/50 focus:ring-1 focus:ring-violet-500/30 transition-all"
					disabled={isLoading}
				/>
			</div>

			<div>
				<label for="admin-pw" class="block text-sm font-medium text-slate-400 mb-1.5">Password</label>
				<div class="relative">
					<input
						id="admin-pw"
						type={showPassword ? 'text' : 'password'}
						bind:value={password}
						placeholder="Enter your password"
						autocomplete="current-password"
						class="w-full px-4 py-3 bg-[#0a0a0f] border border-[#1e1e2e] rounded-xl text-white placeholder-slate-600 focus:outline-none focus:border-violet-500/50 focus:ring-1 focus:ring-violet-500/30 transition-all pr-12"
						disabled={isLoading}
					/>
					<button
						type="button"
						onclick={() => showPassword = !showPassword}
						class="absolute right-3 top-1/2 -translate-y-1/2 text-slate-600 hover:text-slate-400 text-sm"
					>
						{showPassword ? '🙈' : '👁️'}
					</button>
				</div>
			</div>

			<button
				type="submit"
				disabled={isLoading}
				class="w-full py-3 bg-gradient-to-r from-violet-600 to-indigo-600 hover:from-violet-500 hover:to-indigo-500 text-white rounded-xl font-semibold transition-all disabled:opacity-50 disabled:cursor-not-allowed"
			>
				{#if isLoading}
					<svg class="w-5 h-5 animate-spin inline mr-2" fill="none" viewBox="0 0 24 24">
						<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
						<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
					</svg>
					Authenticating...
				{:else}
					Sign In to Admin Console
				{/if}
			</button>
		</form>
	</div>
</div>
