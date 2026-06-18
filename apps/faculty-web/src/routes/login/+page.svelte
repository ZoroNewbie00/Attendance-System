<script lang="ts">
	import { goto } from '$app/navigation';
	import api from '$lib/api/client';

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
			const data = await api.login(collegeId, password, 'faculty-web');
			if (data.user.role !== 'PROFESSOR' && data.user.role !== 'ADMIN') {
				api.clearTokens();
				error = 'Access denied. Faculty role required.';
				return;
			}
			goto('/');
		} catch (err) {
			error = err instanceof Error ? err.message : 'Login failed';
		} finally {
			isLoading = false;
		}
	}
</script>

<svelte:head>
	<title>Faculty Login — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-gradient-to-br from-slate-50 to-blue-50 flex items-center justify-center p-4">
	<div class="w-full max-w-md">
		<div class="text-center mb-8">
			<div class="w-16 h-16 rounded-2xl bg-primary-800 flex items-center justify-center mx-auto mb-4 shadow-lg">
				<span class="text-white text-2xl font-bold">A</span>
			</div>
			<h1 class="text-2xl font-bold text-text-primary">AttendSync</h1>
			<p class="text-sm text-text-secondary mt-1">Faculty Dashboard</p>
		</div>

		<form onsubmit={handleLogin} class="bg-white rounded-2xl shadow-lg p-8 space-y-5">
			{#if error}
				<div class="bg-danger-50 border border-danger-200 rounded-xl p-3 animate-fade-in">
					<p class="text-sm text-danger-700">{error}</p>
				</div>
			{/if}

			<div>
				<label for="college-id" class="block text-sm font-medium text-text-secondary mb-1.5">Faculty ID</label>
				<input
					id="college-id"
					type="text"
					bind:value={collegeId}
					placeholder="e.g. PROF001"
					autocomplete="username"
					class="input"
					disabled={isLoading}
				/>
			</div>

			<div>
				<label for="password" class="block text-sm font-medium text-text-secondary mb-1.5">Password</label>
				<div class="relative">
					<input
						id="password"
						type={showPassword ? 'text' : 'password'}
						bind:value={password}
						placeholder="Enter your password"
						autocomplete="current-password"
						class="input pr-12"
						disabled={isLoading}
					/>
					<button
						type="button"
						onclick={() => showPassword = !showPassword}
						class="absolute right-3 top-1/2 -translate-y-1/2 text-text-muted hover:text-text-primary text-sm"
					>
						{showPassword ? '🙈' : '👁️'}
					</button>
				</div>
			</div>

			<button
				type="submit"
				disabled={isLoading}
				class="btn-primary btn-lg w-full"
			>
				{#if isLoading}
					<svg class="w-5 h-5 animate-spin inline mr-2" fill="none" viewBox="0 0 24 24">
						<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
						<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
					</svg>
					Signing in...
				{:else}
					Sign In
				{/if}
			</button>
		</form>
	</div>
</div>
