// Auth store — manages authentication state across the student PWA.

import { writable, derived } from 'svelte/store';
import api from '$lib/api/client';

export interface User {
	id: string;
	college_id: string;
	email: string;
	full_name: string;
	role: string;
}

export interface AuthState {
	user: User | null;
	isAuthenticated: boolean;
	isLoading: boolean;
	error: string | null;
}

function createAuthStore() {
	const { subscribe, set, update } = writable<AuthState>({
		user: null,
		isAuthenticated: false,
		isLoading: true,
		error: null,
	});

	// Hydrate from localStorage
	if (typeof window !== 'undefined') {
		const storedUser = localStorage.getItem('user');
		if (storedUser && api.isAuthenticated()) {
			try {
				const user = JSON.parse(storedUser);
				set({
					user,
					isAuthenticated: true,
					isLoading: false,
					error: null,
				});
			} catch {
				set({ user: null, isAuthenticated: false, isLoading: false, error: null });
			}
		} else {
			set({ user: null, isAuthenticated: false, isLoading: false, error: null });
		}
	}

	async function login(collegeId: string, password: string, deviceFingerprint: string) {
		update((s) => ({ ...s, isLoading: true, error: null }));

		try {
			const data = await api.login(collegeId, password, deviceFingerprint);
			set({
				user: data.user,
				isAuthenticated: true,
				isLoading: false,
				error: null,
			});
			return data;
		} catch (err) {
			const message = err instanceof Error ? err.message : 'Login failed';
			update((s) => ({ ...s, isLoading: false, error: message }));
			throw err;
		}
	}

	async function logout() {
		try {
			await api.logout();
		} catch {
			// Best effort
		}
		set({ user: null, isAuthenticated: false, isLoading: false, error: null });
	}

	async function refreshProfile() {
		try {
			const user = await api.getProfile();
			update((s) => ({ ...s, user }));
		} catch {
			// Ignore
		}
	}

	return {
		subscribe,
		login,
		logout,
		refreshProfile,
	};
}

export const auth = createAuthStore();

// Derived: first name for greeting
export const firstName = derived(auth, ($auth) => {
	if (!$auth.user) return '';
	return $auth.user.full_name.split(' ')[0];
});
