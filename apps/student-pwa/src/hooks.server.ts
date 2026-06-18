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
				body: event.request.method !== 'GET' && event.request.method !== 'HEAD'
					? await event.request.text()
					: undefined,
				// @ts-ignore — duplex needed for streaming
				duplex: 'half',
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

			return new Response(response.body, {
				status: response.status,
				headers: {
					'Content-Type': response.headers.get('Content-Type') || 'application/json',
					'Cache-Control': response.headers.get('Cache-Control') || 'no-store',
				},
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
