// SvelteKit client hook — runs on every client-side navigation.
// Handles auth redirects on the client where localStorage is available.

import { goto } from '$app/navigation';
import type { HandleClientError } from '@sveltejs/kit';

// Client-side auth guard — checks localStorage on each navigation
if (typeof window !== 'undefined') {
	const originalPushState = history.pushState;
	history.pushState = function (...args) {
		originalPushState.apply(this, args);
		checkAuth();
	};

	window.addEventListener('popstate', checkAuth);

	function checkAuth() {
		const path = window.location.pathname;
		const publicRoutes = ['/login', '/offline'];
		const isPublic = publicRoutes.some((r) => path.startsWith(r));
		const hasToken = !!localStorage.getItem('access_token');

		if (!isPublic && !hasToken) {
			goto('/login');
		}
		if (path === '/login' && hasToken) {
			goto('/');
		}
	}
}

export const handleError: HandleClientError = ({ error, message }) => {
	console.error('Client error:', error);
	return {
		message: message || 'Something went wrong',
	};
};
