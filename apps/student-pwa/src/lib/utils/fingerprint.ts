// Device fingerprinting utility for Layer 4 validation.
// Generates a stable device fingerprint from browser characteristics.
// This is NOT a tracking fingerprint — it's a security binding mechanism.
// The fingerprint is registered on first login and checked on every attendance mark.

export async function generateDeviceFingerprint(): Promise<string> {
	const components: string[] = [];

	// Screen characteristics
	components.push(`${screen.width}x${screen.height}x${screen.colorDepth}`);
	components.push(`${window.devicePixelRatio}`);

	// Timezone
	components.push(Intl.DateTimeFormat().resolvedOptions().timeZone);

	// Language
	components.push(navigator.language);

	// Platform
	components.push(navigator.platform || 'unknown');

	// Hardware concurrency
	components.push(String(navigator.hardwareConcurrency || 0));

	// Device memory (Chrome only)
	const nav = navigator as any;
	if (nav.deviceMemory) {
		components.push(String(nav.deviceMemory));
	}

	// WebGL renderer (GPU fingerprint)
	try {
		const canvas = document.createElement('canvas');
		const gl = canvas.getContext('webgl') || canvas.getContext('experimental-webgl');
		if (gl && gl instanceof WebGLRenderingContext) {
			const debugInfo = gl.getExtension('WEBGL_debug_renderer_info');
			if (debugInfo) {
				components.push(gl.getParameter(debugInfo.UNMASKED_RENDERER_WEBGL));
			}
		}
	} catch {
		// WebGL not available
	}

	// Canvas fingerprint
	try {
		const canvas = document.createElement('canvas');
		const ctx = canvas.getContext('2d');
		if (ctx) {
			canvas.width = 200;
			canvas.height = 50;
			ctx.textBaseline = 'alphabetic';
			ctx.fillStyle = '#f60';
			ctx.fillRect(125, 1, 62, 20);
			ctx.fillStyle = '#069';
			ctx.font = '11pt Arial';
			ctx.fillText('AttendSync v1', 2, 15);
			ctx.fillStyle = 'rgba(102, 204, 0, 0.7)';
			ctx.font = '18pt Arial';
			ctx.fillText('🔒', 4, 45);
			components.push(canvas.toDataURL().slice(-50));
		}
	} catch {
		// Canvas not available
	}

	// Generate SHA-256 hash of all components
	const raw = components.join('|');
	const encoder = new TextEncoder();
	const data = encoder.encode(raw);
	const hashBuffer = await crypto.subtle.digest('SHA-256', data);
	const hashArray = Array.from(new Uint8Array(hashBuffer));
	return hashArray.map((b) => b.toString(16).padStart(2, '0')).join('');
}
