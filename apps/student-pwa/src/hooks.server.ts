// SvelteKit auth guard hook — runs on every navigation.
// This hook sets up the API proxy for /api/* routes.

import type { Handle } from '@sveltejs/kit';
import { env } from '$env/dynamic/private';

export const handle: Handle = async ({ event, resolve }) => {
	const { pathname } = event.url;

	// API proxy: forward /api/* requests to the backend
	if (pathname.startsWith('/api/')) {
		const backendURL = env.BACKEND_URL || 'http://localhost:8081';
		const targetURL = `${backendURL}${pathname}${event.url.search}`;

		const headers = new Headers(event.request.headers);
		// Forward the real client IP
		headers.set('X-Forwarded-For', event.getClientAddress());
		headers.set('X-Real-IP', event.getClientAddress());

		try {
			const response = await fetch(targetURL, {
				method: event.request.method,
				headers,
				// Stream the raw body through instead of round-tripping it via
				// .text() — that decoded/re-encoded as UTF-8 and silently
				// corrupted binary bodies like multipart file uploads.
				body: event.request.method !== 'GET' && event.request.method !== 'HEAD'
					? event.request.body
					: undefined,
				// @ts-ignore — duplex needed for streaming
				duplex: 'half',
				// Relay redirects (e.g. SSO) to the browser instead of the
				// server following them itself.
				redirect: 'manual',
			});

			// For SSE streams, pipe the response directly
			if (response.headers.get('content-type')?.includes('text/event-stream')) {
				return new Response(response.body, {
					status: response.status,
					headers: {
						'Content-Type': 'text/event-stream',
						'Cache-Control': 'no-cache',
						'Connection': 'keep-alive',
						'X-Accel-Buffering': 'no',
					},
				});
			}

			// Forward every header from the backend (Location for redirects,
			// Set-Cookie, etc.) instead of only Content-Type/Cache-Control —
			// dropping the rest silently broke redirect-based flows like SSO.
			const outHeaders = new Headers(response.headers);
			if (!outHeaders.has('Content-Type')) outHeaders.set('Content-Type', 'application/json');
			if (!outHeaders.has('Cache-Control')) outHeaders.set('Cache-Control', 'no-store');

			return new Response(response.body, {
				status: response.status,
				headers: outHeaders,
			});
		} catch (err) {
			console.error('API proxy error:', err);
			return new Response(
				JSON.stringify({ message: 'Backend service unavailable' }),
				{ status: 502, headers: { 'Content-Type': 'application/json' } }
			);
		}
	}

	return resolve(event);
};
