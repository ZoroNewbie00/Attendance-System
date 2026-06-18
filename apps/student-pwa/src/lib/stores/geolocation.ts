// Geolocation reactive store — wraps the browser Geolocation API
// into a Svelte 5 reactive store with high-accuracy GPS tracking.

import { writable, derived } from 'svelte/store';

export interface GeoPosition {
	latitude: number;
	longitude: number;
	accuracy: number;
	altitude: number | null;
	speed: number | null;
	heading: number | null;
	timestamp: number;
}

export interface GeoState {
	position: GeoPosition | null;
	error: string | null;
	isTracking: boolean;
	permissionState: 'prompt' | 'granted' | 'denied' | 'unknown';
}

function createGeolocationStore() {
	const { subscribe, set, update } = writable<GeoState>({
		position: null,
		error: null,
		isTracking: false,
		permissionState: 'unknown',
	});

	let watchId: number | null = null;

	// Check permission state on init
	if (typeof navigator !== 'undefined' && navigator.permissions) {
		navigator.permissions.query({ name: 'geolocation' }).then((result) => {
			update((s) => ({ ...s, permissionState: result.state as GeoState['permissionState'] }));
			result.addEventListener('change', () => {
				update((s) => ({ ...s, permissionState: result.state as GeoState['permissionState'] }));
			});
		});
	}

	function startTracking() {
		if (typeof navigator === 'undefined' || !navigator.geolocation) {
			update((s) => ({ ...s, error: 'Geolocation is not supported by this browser' }));
			return;
		}

		if (watchId !== null) return; // already tracking

		update((s) => ({ ...s, isTracking: true, error: null }));

		watchId = navigator.geolocation.watchPosition(
			(position) => {
				update((s) => ({
					...s,
					position: {
						latitude: position.coords.latitude,
						longitude: position.coords.longitude,
						accuracy: position.coords.accuracy,
						altitude: position.coords.altitude,
						speed: position.coords.speed,
						heading: position.coords.heading,
						timestamp: position.timestamp,
					},
					error: null,
					permissionState: 'granted',
				}));
			},
			(error) => {
				let errorMsg: string;
				switch (error.code) {
					case error.PERMISSION_DENIED:
						errorMsg = 'Location permission denied. Please enable it in your browser settings.';
						update((s) => ({ ...s, permissionState: 'denied' }));
						break;
					case error.POSITION_UNAVAILABLE:
						errorMsg = 'Location information is unavailable. Move closer to a window.';
						break;
					case error.TIMEOUT:
						errorMsg = 'Location request timed out. Please try again.';
						break;
					default:
						errorMsg = 'An unknown error occurred while getting location.';
				}
				update((s) => ({ ...s, error: errorMsg }));
			},
			{
				enableHighAccuracy: true,
				timeout: 10000,
				maximumAge: 0, // always get fresh position
			}
		);
	}

	function stopTracking() {
		if (watchId !== null) {
			navigator.geolocation.clearWatch(watchId);
			watchId = null;
		}
		update((s) => ({ ...s, isTracking: false }));
	}

	// Get a single high-accuracy position (for attendance marking)
	function getCurrentPosition(): Promise<GeoPosition> {
		return new Promise((resolve, reject) => {
			if (typeof navigator === 'undefined' || !navigator.geolocation) {
				reject(new Error('Geolocation not supported'));
				return;
			}

			navigator.geolocation.getCurrentPosition(
				(position) => {
					const geoPos: GeoPosition = {
						latitude: position.coords.latitude,
						longitude: position.coords.longitude,
						accuracy: position.coords.accuracy,
						altitude: position.coords.altitude,
						speed: position.coords.speed,
						heading: position.coords.heading,
						timestamp: position.timestamp,
					};
					update((s) => ({ ...s, position: geoPos, permissionState: 'granted' }));
					resolve(geoPos);
				},
				(error) => {
					reject(new Error(error.message));
				},
				{
					enableHighAccuracy: true,
					timeout: 15000,
					maximumAge: 0,
				}
			);
		});
	}

	return {
		subscribe,
		startTracking,
		stopTracking,
		getCurrentPosition,
	};
}

export const geolocation = createGeolocationStore();

// Derived store: is GPS accurate enough for attendance?
export const isGPSAccurate = derived(geolocation, ($geo) => {
	if (!$geo.position) return false;
	return $geo.position.accuracy <= 30;
});
