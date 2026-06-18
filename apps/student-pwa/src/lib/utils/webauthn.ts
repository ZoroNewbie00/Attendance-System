/**
 * AttendSync - WebAuthn / Passkeys Implementation for SvelteKit PWA
 * 
 * Includes the client-side Challenge/Response flows for:
 * 1. Registering a new biometric device (FaceID, TouchID, Android Fingerprint).
 * 2. Authenticating via replacing standard passwords.
 */

// Helper to base64url encode/decode (useful when working with raw ArrayBuffers)
function bufferToBase64URL(buffer: ArrayBuffer): string {
	const bytes = new Uint8Array(buffer);
	let str = '';
	for (let i = 0; i < bytes.byteLength; i++) {
		str += String.fromCharCode(bytes[i]);
	}
	return btoa(str)
		.replace(/\+/g, '-')
		.replace(/\//g, '_')
		.replace(/=/g, '');
}

function base64URLToBuffer(base64url: string): ArrayBuffer {
	const base64 = base64url.replace(/-/g, '+').replace(/_/g, '/');
	const padLen = (4 - (base64.length % 4)) % 4;
	const padded = base64 + '='.repeat(padLen);
	const binary = atob(padded);
	const bytes = new Uint8Array(binary.length);
	for (let i = 0; i < binary.length; i++) {
		bytes[i] = binary.charCodeAt(i);
	}
	return bytes.buffer;
}

/**
 * Registers a new biometric passkey
 */
export async function registerPasskey() {
	if (!window.PublicKeyCredential) {
		throw new Error('WebAuthn is not supported directly in this browser.');
	}

	// 1. Ask backend for the registration challenge
	const beginRes = await fetch('/api/auth/webauthn/register/begin', {
		method: 'GET',
		headers: { 'Content-Type': 'application/json' }
	});
	if (!beginRes.ok) throw new Error('Failed to get registration options');
	const options = await beginRes.json();

	// Convert base64 fields back to buffers
	options.publicKey.challenge = base64URLToBuffer(options.publicKey.challenge);
	options.publicKey.user.id = base64URLToBuffer(options.publicKey.user.id);
	if (options.publicKey.excludeCredentials) {
		options.publicKey.excludeCredentials.forEach((c: any) => {
			c.id = base64URLToBuffer(c.id);
		});
	}

	// 2. Instruct the browser to prompt user for biometrics
	const credential = await navigator.credentials.create({
		publicKey: options.publicKey
	}) as PublicKeyCredential;

	if (!credential) {
		throw new Error('Credential creation failed or was canceled');
	}

	const response = credential.response as AuthenticatorAttestationResponse;

	// 3. Send signed challenge back to Go Backend
	const finishRes = await fetch('/api/auth/webauthn/register/finish', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({
			id: credential.id,
			rawId: bufferToBase64URL(credential.rawId),
			type: credential.type,
			response: {
				clientDataJSON: bufferToBase64URL(response.clientDataJSON),
				attestationObject: bufferToBase64URL(response.attestationObject)
			}
		})
	});

	if (!finishRes.ok) throw new Error('Failed to finish registration');
	return true;
}

/**
 * Log in via existing Passkey
 */
export async function loginWithPasskey() {
	if (!window.PublicKeyCredential) {
		throw new Error('WebAuthn is not supported directly in this browser.');
	}

	// 1. Get challenge
	const beginRes = await fetch('/api/auth/webauthn/login/begin', {
		method: 'GET'
	});
	if (!beginRes.ok) throw new Error('Failed to get login options');
	const options = await beginRes.json();

	// Convert base64 properties
	options.publicKey.challenge = base64URLToBuffer(options.publicKey.challenge);
	if (options.publicKey.allowCredentials) {
		options.publicKey.allowCredentials.forEach((c: any) => {
			c.id = base64URLToBuffer(c.id);
		});
	}

	// 2. Prompt biometrics to decrypt the challenge
	const assertion = await navigator.credentials.get({
		publicKey: options.publicKey
	}) as PublicKeyCredential;

	if (!assertion) {
		throw new Error('Authentication failed or was canceled.');
	}

	const response = assertion.response as AuthenticatorAssertionResponse;

	// 3. Submit signature
	const finishRes = await fetch('/api/auth/webauthn/login/finish', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({
			id: assertion.id,
			rawId: bufferToBase64URL(assertion.rawId),
			type: assertion.type,
			response: {
				clientDataJSON: bufferToBase64URL(response.clientDataJSON),
				authenticatorData: bufferToBase64URL(response.authenticatorData),
				signature: bufferToBase64URL(response.signature),
				userHandle: response.userHandle ? bufferToBase64URL(response.userHandle) : null
			}
		})
	});

	if (!finishRes.ok) throw new Error('Login verification failed on backend');
	return await finishRes.json();
}
