<script lang="ts">
	import { goto } from '$app/navigation';
	import { auth } from '$lib/stores/auth';
	import { generateDeviceFingerprint } from '$lib/utils/fingerprint';

	let collegeId = $state('');
	let password = $state('');
	let isSubmitting = $state(false);
	let error = $state('');
	let showPassword = $state(false);

	async function handleLogin(e: Event) {
		e.preventDefault();
		if (!collegeId || !password) {
			error = 'Please enter your college ID and password.';
			return;
		}

		isSubmitting = true;
		error = '';

		try {
			const fingerprint = await generateDeviceFingerprint();
			await auth.login(collegeId, password, fingerprint);
			goto('/');
		} catch (err) {
			error = err instanceof Error ? err.message : 'Login failed. Please try again.';
		} finally {
			isSubmitting = false;
		}
	}
</script>

<svelte:head>
	<title>Sign In — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-gradient-to-br from-primary-900 via-primary-800 to-accent-900 flex items-center justify-center p-4">
	<!-- Glass card -->
	<div class="w-full max-w-sm">
		<!-- Logo -->
		<div class="text-center mb-8 animate-fade-in">
			<div class="w-16 h-16 rounded-2xl bg-white/10 backdrop-blur-lg flex items-center justify-center mx-auto mb-4 ring-1 ring-white/20">
				<svg class="w-8 h-8 text-white" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5"
						d="M17.657 16.657L13.414 20.9a1.998 1.998 0 01-2.827 0l-4.244-4.243a8 8 0 1111.314 0z" />
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5"
						d="M15 11a3 3 0 11-6 0 3 3 0 016 0z" />
				</svg>
			</div>
			<h1 class="text-2xl font-bold text-white">AttendSync</h1>
			<p class="text-sm text-white/60 mt-1">Proximity-based attendance</p>
		</div>

		<!-- Login Form -->
		<form onsubmit={handleLogin} class="bg-white/10 backdrop-blur-xl rounded-3xl p-6 ring-1 ring-white/20 shadow-2xl animate-slide-up">
			<h2 class="text-lg font-semibold text-white mb-6">Sign in to your account</h2>

			{#if error}
				<div class="bg-danger-500/20 border border-danger-400/30 rounded-xl p-3 mb-4 animate-fade-in">
					<p class="text-sm text-danger-200 flex items-center gap-2">
						<svg class="w-4 h-4 flex-shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
								d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-2.5L13.732 4c-.77-.833-1.964-.833-2.732 0L4.082 16.5c-.77.833.192 2.5 1.732 2.5z" />
						</svg>
						{error}
					</p>
				</div>
			{/if}

			<!-- College ID -->
			<div class="mb-4">
				<label for="college-id" class="block text-sm font-medium text-white/80 mb-1.5">College ID</label>
				<div class="relative">
					<span class="absolute left-3 top-1/2 -translate-y-1/2 text-white/40">
						<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
								d="M16 7a4 4 0 11-8 0 4 4 0 018 0zM12 14a7 7 0 00-7 7h14a7 7 0 00-7-7z" />
						</svg>
					</span>
					<input
						id="college-id"
						type="text"
						bind:value={collegeId}
						placeholder="e.g. CS2023001"
						autocomplete="username"
						class="w-full pl-10 pr-4 py-3 rounded-xl bg-white/10 border border-white/20
						       text-white placeholder:text-white/30
						       focus:outline-none focus:ring-2 focus:ring-accent-400 focus:border-transparent
						       transition-all duration-200"
					/>
				</div>
			</div>

			<!-- Password -->
			<div class="mb-6">
				<label for="password" class="block text-sm font-medium text-white/80 mb-1.5">Password</label>
				<div class="relative">
					<span class="absolute left-3 top-1/2 -translate-y-1/2 text-white/40">
						<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
								d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z" />
						</svg>
					</span>
					<input
						id="password"
						type={showPassword ? 'text' : 'password'}
						bind:value={password}
						placeholder="Enter your password"
						autocomplete="current-password"
						class="w-full pl-10 pr-12 py-3 rounded-xl bg-white/10 border border-white/20
						       text-white placeholder:text-white/30
						       focus:outline-none focus:ring-2 focus:ring-accent-400 focus:border-transparent
						       transition-all duration-200"
					/>
					<button
						type="button"
						onclick={() => (showPassword = !showPassword)}
						class="absolute right-3 top-1/2 -translate-y-1/2 text-white/40 hover:text-white/70 transition-colors"
						aria-label={showPassword ? 'Hide password' : 'Show password'}
					>
						{#if showPassword}
							<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
									d="M13.875 18.825A10.05 10.05 0 0112 19c-4.478 0-8.268-2.943-9.543-7a9.97 9.97 0 011.563-3.029m5.858.908a3 3 0 114.243 4.243M9.878 9.878l4.242 4.242M9.88 9.88l-3.29-3.29m7.532 7.532l3.29 3.29M3 3l3.59 3.59m0 0A9.953 9.953 0 0112 5c4.478 0 8.268 2.943 9.543 7a10.025 10.025 0 01-4.132 5.411m0 0L21 21" />
							</svg>
						{:else}
							<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
									d="M15 12a3 3 0 11-6 0 3 3 0 016 0z" />
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
									d="M2.458 12C3.732 7.943 7.523 5 12 5c4.478 0 8.268 2.943 9.542 7-1.274 4.057-5.064 7-9.542 7-4.477 0-8.268-2.943-9.542-7z" />
							</svg>
						{/if}
					</button>
				</div>
			</div>

			<!-- Submit -->
			<button
				type="submit"
				disabled={isSubmitting}
				class="w-full py-3.5 rounded-xl font-semibold text-sm
				       bg-white text-primary-900
				       hover:bg-white/90 active:scale-[0.98]
				       disabled:opacity-50 disabled:cursor-not-allowed
				       transition-all duration-200
				       flex items-center justify-center gap-2"
			>
				{#if isSubmitting}
					<svg class="w-5 h-5 animate-spin" fill="none" viewBox="0 0 24 24">
						<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
						<path class="opacity-75" fill="currentColor"
							d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
					</svg>
					Signing in...
				{:else}
					Sign In
				{/if}
			</button>

			<!-- SSO Divider -->
			<div class="flex items-center gap-3 my-2">
				<div class="flex-1 h-px bg-white/10"></div>
				<span class="text-xs text-white/30">or sign in with</span>
				<div class="flex-1 h-px bg-white/10"></div>
			</div>

			<!-- Microsoft SSO -->
			<a
				href="/api/sso/authorize?provider=microsoft"
				class="w-full py-3 rounded-xl font-medium text-sm
				       border border-white/20 text-white/80
				       hover:bg-white/10 active:scale-[0.98]
				       transition-all duration-200
				       flex items-center justify-center gap-2.5"
			>
				<svg class="w-5 h-5" viewBox="0 0 23 23" fill="none">
					<path fill="#f25022" d="M1 1h10v10H1z"/>
					<path fill="#00a4ef" d="M12 1h10v10H12z"/>
					<path fill="#7fba00" d="M1 12h10v10H1z"/>
					<path fill="#ffb900" d="M12 12h10v10H12z"/>
				</svg>
				Sign in with SPIT Microsoft Account
			</a>

			<!-- Help text -->
			<p class="text-xs text-white/40 text-center mt-4">
				Use your college ID and password, or your @spit.ac.in Microsoft account.
			</p>
		</form>

		<!-- Security badge -->
		<div class="flex items-center justify-center gap-1.5 mt-6 text-white/30 text-xs">
			<svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
				<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
					d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z" />
			</svg>
			Secured with RS256 encryption
		</div>
	</div>
</div>
