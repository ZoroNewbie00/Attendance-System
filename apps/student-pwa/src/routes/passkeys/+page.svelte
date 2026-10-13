<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { auth } from '$lib/stores/auth';
	import api from '$lib/api/client';

	interface Credential {
		credential_id: string;
		aaguid: string;
		sign_count: number;
		transports: string[];
		device_name: string;
		registered_at: string;
		last_used_at: string;
	}

	let credentials = $state<Credential[]>([]);
	let isLoading = $state(true);
	let isRegistering = $state(false);
	let regError = $state('');
	let regSuccess = $state('');
	let deletingId = $state<string | null>(null);

	// Is WebAuthn supported in this browser?
	let isSupported = $state(false);
	let isPlatformAuthenticator = $state(false);

	onMount(async () => {
		if (!$auth.isAuthenticated) {
			goto('/login');
			return;
		}

		// Check WebAuthn support
		isSupported = typeof window !== 'undefined' && !!window.PublicKeyCredential;
		if (isSupported) {
			isPlatformAuthenticator = await PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable().catch(() => false);
		}

		await loadCredentials();
		isLoading = false;
	});

	async function loadCredentials() {
		try {
			const data = await api.request<{ credentials: Credential[] }>('GET', '/api/webauthn/credentials');
			credentials = data.credentials ?? [];
		} catch {
			credentials = [];
		}
	}

	async function registerPasskey() {
		if (!isSupported) {
			regError = 'WebAuthn is not supported in this browser.';
			return;
		}

		isRegistering = true;
		regError = '';
		regSuccess = '';

		try {
			// Step 1: Get registration options from server
			const opts = await api.request<any>('POST', '/api/webauthn/register/begin', {});

			// Step 2: Create credentials using the browser API
			const credential = await navigator.credentials.create({
				publicKey: {
					challenge: base64URLToBuffer(opts.challenge),
					rp: { id: opts.rp_id, name: opts.rp_name },
					user: {
						id: base64URLToBuffer(opts.user_id),
						name: opts.user_name,
						displayName: opts.user_display_name,
					},
					pubKeyCredParams: [
						{ type: 'public-key', alg: -7 },   // ES256
						{ type: 'public-key', alg: -257 },  // RS256
					],
					authenticatorSelection: {
						authenticatorAttachment: 'platform',
						residentKey: 'required',
						userVerification: 'required',
					},
					timeout: opts.timeout ?? 60000,
					attestation: 'none',
				},
			}) as PublicKeyCredential;

			if (!credential) throw new Error('No credential returned');

			const response = credential.response as AuthenticatorAttestationResponse;

			// Step 3: Send to server
			await api.request('POST', '/api/webauthn/register/finish', {
				credential_id: credential.id,
				public_key: bufferToBase64URL(response.getPublicKey() ?? new ArrayBuffer(0)),
				aaguid: '',
				transports: response.getTransports ? response.getTransports() : ['internal'],
				device_name: getDeviceName(),
			});

			regSuccess = 'Passkey registered! You can now use FaceID or TouchID to mark attendance.';
			await loadCredentials();

		} catch (e: any) {
			if (e?.name === 'NotAllowedError') {
				regError = 'Biometric authentication was cancelled or not allowed.';
			} else if (e?.name === 'InvalidStateError') {
				regError = 'A passkey for this device is already registered.';
			} else {
				regError = e?.message ?? 'Failed to register passkey.';
			}
		} finally {
			isRegistering = false;
		}
	}

	async function deleteCredential(credentialId: string) {
		deletingId = credentialId;
		try {
			await api.request('DELETE', `/api/webauthn/credentials/${encodeURIComponent(credentialId)}`, null);
			credentials = credentials.filter(c => c.credential_id !== credentialId);
		} catch (e: any) {
			alert('Failed to remove passkey: ' + (e?.message ?? 'Unknown error'));
		} finally {
			deletingId = null;
		}
	}

	function getDeviceName(): string {
		const ua = navigator.userAgent;
		if (/iPhone/.test(ua)) return 'iPhone (FaceID/TouchID)';
		if (/iPad/.test(ua)) return 'iPad (TouchID)';
		if (/Android/.test(ua)) return 'Android (Fingerprint)';
		if (/Macintosh/.test(ua)) return 'Mac (TouchID)';
		if (/Windows/.test(ua)) return 'Windows (Hello)';
		return 'Unknown device';
	}

	function base64URLToBuffer(base64url: string): ArrayBuffer {
		const base64 = base64url.replace(/-/g, '+').replace(/_/g, '/');
		const padded = base64.padEnd(base64.length + (4 - base64.length % 4) % 4, '=');
		const binary = atob(padded);
		const bytes = new Uint8Array(binary.length);
		for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
		return bytes.buffer;
	}

	function bufferToBase64URL(buffer: ArrayBuffer): string {
		const bytes = new Uint8Array(buffer);
		let str = '';
		for (const b of bytes) str += String.fromCharCode(b);
		return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=/g, '');
	}

	function formatDate(iso: string): string {
		if (!iso) return 'Never';
		return new Date(iso).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' });
	}

	function getTransportIcon(transports: string[]): string {
		if (transports?.includes('internal')) return '📱';
		if (transports?.includes('usb')) return '🔑';
		if (transports?.includes('nfc')) return '📡';
		return '🔐';
	}
</script>

<svelte:head>
	<title>Passkeys — AttendSync</title>
</svelte:head>

<div class="min-h-screen bg-surface-bg safe-top safe-bottom">
	<!-- Header -->
	<header class="sticky top-0 z-40 glass border-b border-surface-border">
		<div class="max-w-lg mx-auto px-4 py-3 flex items-center gap-3">
			<button onclick={() => goto('/')} class="btn-ghost p-2 rounded-xl" aria-label="Back">
				<svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 19l-7-7 7-7" />
				</svg>
			</button>
			<div>
				<h1 class="text-base font-semibold text-text-primary">Passkeys & Biometrics</h1>
				<p class="text-xs text-text-muted">FaceID / TouchID for attendance</p>
			</div>
		</div>
	</header>

	<main class="max-w-lg mx-auto px-4 py-6 space-y-5 pb-24">

		<!-- Explainer -->
		<div class="bg-primary-50 border border-primary-200 rounded-2xl p-4">
			<div class="flex items-start gap-3">
				<span class="text-2xl mt-0.5">🔐</span>
				<div>
					<p class="text-sm font-semibold text-primary-900">Biometric Attendance Verification</p>
					<p class="text-xs text-primary-700 mt-1 leading-relaxed">
						Register your device's biometrics (FaceID, TouchID, or fingerprint) as an extra proof of presence.
						When marking attendance, you'll be asked to verify with your face or fingerprint — 
						preventing anyone else from marking for you.
					</p>
				</div>
			</div>
		</div>

		<!-- Browser support status -->
		{#if !isSupported}
			<div class="bg-amber-50 border border-amber-200 rounded-2xl p-4">
				<p class="text-sm font-medium text-amber-800">⚠️ WebAuthn not supported</p>
				<p class="text-xs text-amber-700 mt-1">
					Your browser doesn't support passkeys. Try Chrome, Safari 16+, or Firefox 119+.
				</p>
			</div>
		{:else if !isPlatformAuthenticator}
			<div class="bg-amber-50 border border-amber-200 rounded-2xl p-4">
				<p class="text-sm font-medium text-amber-800">⚠️ No platform authenticator found</p>
				<p class="text-xs text-amber-700 mt-1">
					Your device doesn't appear to have biometrics set up. Enable FaceID/TouchID in Settings first.
				</p>
			</div>
		{/if}

		<!-- Register new passkey -->
		<section>
			<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-3">Register a Passkey</h2>
			<div class="card">
				<div class="card-body space-y-3">
					<div class="flex items-center gap-3">
						<div class="w-12 h-12 bg-primary-100 rounded-xl flex items-center justify-center text-2xl">
							{#if /iPhone|iPad/.test(navigator?.userAgent ?? '')}
								🤳
							{:else if /Android/.test(navigator?.userAgent ?? '')}
								👆
							{:else}
								💻
							{/if}
						</div>
						<div>
							<p class="text-sm font-semibold text-text-primary">{getDeviceName()}</p>
							<p class="text-xs text-text-muted">This device</p>
						</div>
					</div>

					{#if regError}
						<div class="bg-danger-50 border border-danger-200 rounded-xl p-3">
							<p class="text-sm text-danger-700">{regError}</p>
						</div>
					{/if}

					{#if regSuccess}
						<div class="bg-success-50 border border-success-200 rounded-xl p-3">
							<p class="text-sm text-success-700">{regSuccess}</p>
						</div>
					{/if}

					<button
						onclick={registerPasskey}
						disabled={isRegistering || !isSupported}
						class="btn-primary w-full"
					>
						{#if isRegistering}
							<svg class="w-4 h-4 animate-spin" fill="none" viewBox="0 0 24 24">
								<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
								<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
							</svg>
							Waiting for biometric...
						{:else}
							<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
									d="M12 11c0 3.517-1.009 6.799-2.753 9.571m-3.44-2.04l.054-.09A13.916 13.916 0 008 11a4 4 0 118 0c0 1.017-.07 2.019-.203 3m-2.118 6.844A21.88 21.88 0 0015.171 17m3.839 1.132c.645-2.266.99-4.659.99-7.132A8 8 0 008 4.07M3 15.364c.64-1.319 1-2.8 1-4.364 0-1.457.39-2.823 1.07-4" />
							</svg>
							Register Biometric
						{/if}
					</button>
				</div>
			</div>
		</section>

		<!-- Registered passkeys -->
		{#if isLoading}
			<div class="flex justify-center py-6">
				<svg class="w-6 h-6 animate-spin text-primary-600" fill="none" viewBox="0 0 24 24">
					<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
					<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
				</svg>
			</div>
		{:else}
			<section>
				<h2 class="text-sm font-semibold text-text-secondary uppercase tracking-wider mb-3">
					Registered Passkeys ({credentials.length})
				</h2>

				{#if credentials.length === 0}
					<div class="card">
						<div class="card-body text-center py-8">
							<p class="text-3xl mb-2">🔑</p>
							<p class="text-sm text-text-secondary">No passkeys registered yet</p>
							<p class="text-xs text-text-muted mt-1">Register your biometrics above to get started</p>
						</div>
					</div>
				{:else}
					<div class="space-y-2.5">
						{#each credentials as cred}
							<div class="card">
								<div class="card-body py-3.5 flex items-center gap-3">
									<span class="text-2xl">{getTransportIcon(cred.transports)}</span>
									<div class="flex-1 min-w-0">
										<p class="text-sm font-semibold text-text-primary truncate">
											{cred.device_name || 'Unknown device'}
										</p>
										<p class="text-xs text-text-muted">
											Registered {formatDate(cred.registered_at)}
											{#if cred.last_used_at}
												· Last used {formatDate(cred.last_used_at)}
											{/if}
										</p>
									</div>
									<button
										onclick={() => deleteCredential(cred.credential_id)}
										disabled={deletingId === cred.credential_id}
										class="btn-ghost p-2 rounded-xl text-danger-500 hover:bg-danger-50"
										aria-label="Remove passkey"
									>
										{#if deletingId === cred.credential_id}
											<svg class="w-4 h-4 animate-spin" fill="none" viewBox="0 0 24 24">
												<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
												<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
											</svg>
										{:else}
											<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
												<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
													d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
											</svg>
										{/if}
									</button>
								</div>
							</div>
						{/each}
					</div>
				{/if}
			</section>
		{/if}

		<!-- Security note -->
		<div class="bg-slate-50 border border-slate-200 rounded-2xl p-4">
			<p class="text-xs text-text-muted leading-relaxed">
				🔒 Your biometric data never leaves your device. Only a cryptographic proof is sent to the server.
				WebAuthn is a W3C standard used by Apple, Google, and Microsoft.
			</p>
		</div>

	</main>
</div>
