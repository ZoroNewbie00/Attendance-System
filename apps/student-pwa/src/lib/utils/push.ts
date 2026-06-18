// Push notification registration utility.
// Requests notification permission, subscribes to VAPID push,
// and sends the subscription to the backend.

import api from '$lib/api/client';

const VAPID_PUBLIC_KEY = import.meta.env.PUBLIC_VAPID_KEY || '';

export async function registerPushNotifications(): Promise<boolean> {
	if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
		console.warn('Push notifications not supported');
		return false;
	}

	try {
		// Request permission
		const permission = await Notification.requestPermission();
		if (permission !== 'granted') {
			console.warn('Notification permission denied');
			return false;
		}

		// Get the service worker registration
		const registration = await navigator.serviceWorker.ready;

		// Check for existing subscription
		let subscription = await registration.pushManager.getSubscription();

		if (!subscription) {
			// Subscribe with VAPID key — convert to ArrayBuffer to satisfy strict TS types
			const keyArray = urlBase64ToUint8Array(VAPID_PUBLIC_KEY);
			const applicationServerKey = keyArray.buffer.slice(keyArray.byteOffset, keyArray.byteOffset + keyArray.byteLength) as ArrayBuffer;
			subscription = await registration.pushManager.subscribe({
				userVisibleOnly: true,
				applicationServerKey,
			});
		}

		// Send subscription to backend
		await api.registerPushSubscription(subscription);
		console.log('Push notification subscription registered');
		return true;
	} catch (err) {
		console.error('Failed to register push notifications:', err);
		return false;
	}
}

export async function unregisterPushNotifications(): Promise<void> {
	if (!('serviceWorker' in navigator)) return;

	try {
		const registration = await navigator.serviceWorker.ready;
		const subscription = await registration.pushManager.getSubscription();
		if (subscription) {
			await subscription.unsubscribe();
		}
	} catch (err) {
		console.error('Failed to unregister push:', err);
	}
}

// Convert a base64url-encoded string to a Uint8Array (for applicationServerKey)
function urlBase64ToUint8Array(base64String: string): Uint8Array {
	const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
	const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
	const rawData = atob(base64);
	const outputArray = new Uint8Array(rawData.length);
	for (let i = 0; i < rawData.length; ++i) {
		outputArray[i] = rawData.charCodeAt(i);
	}
	return outputArray;
}
