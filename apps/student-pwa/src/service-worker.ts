/// <reference lib="webworker" />
import { build, files, version } from '$service-worker';
import { precacheAndRoute } from 'workbox-precaching';

declare let self: ServiceWorkerGlobalScope;

// Precache static assets and SvelteKit built files
const precacheList = [
	...build,
	...files,
	...self.__WB_MANIFEST || [],
].map((file) => (typeof file === 'string' ? { url: file, revision: version } : file));

precacheAndRoute(precacheList);

// ── Background Sync for Offline Attendance [EDGE-1] ─────────────
// When the student taps "Mark Attendance" but has no network,
// the request is queued in IndexedDB and replayed when network returns.

const ATTENDANCE_QUEUE = 'attendance-queue';
const DB_NAME = 'attendsync-offline';
const STORE_NAME = 'pending-marks';

// Open IndexedDB
function openDB(): Promise<IDBDatabase> {
	return new Promise((resolve, reject) => {
		const request = indexedDB.open(DB_NAME, 1);
		request.onupgradeneeded = () => {
			const db = request.result;
			if (!db.objectStoreNames.contains(STORE_NAME)) {
				db.createObjectStore(STORE_NAME, { keyPath: 'id', autoIncrement: true });
			}
		};
		request.onsuccess = () => resolve(request.result);
		request.onerror = () => reject(request.error);
	});
}

// Store a pending mark
async function storePendingMark(data: any): Promise<void> {
	const db = await openDB();
	return new Promise((resolve, reject) => {
		const tx = db.transaction(STORE_NAME, 'readwrite');
		tx.objectStore(STORE_NAME).add({
			...data,
			queued_at: new Date().toISOString(),
		});
		tx.oncomplete = () => resolve();
		tx.onerror = () => reject(tx.error);
	});
}

// Get all pending marks
async function getPendingMarks(): Promise<any[]> {
	const db = await openDB();
	return new Promise((resolve, reject) => {
		const tx = db.transaction(STORE_NAME, 'readonly');
		const request = tx.objectStore(STORE_NAME).getAll();
		request.onsuccess = () => resolve(request.result);
		request.onerror = () => reject(request.error);
	});
}

// Delete a pending mark
async function deletePendingMark(id: number): Promise<void> {
	const db = await openDB();
	return new Promise((resolve, reject) => {
		const tx = db.transaction(STORE_NAME, 'readwrite');
		tx.objectStore(STORE_NAME).delete(id);
		tx.oncomplete = () => resolve();
		tx.onerror = () => reject(tx.error);
	});
}

// ── Push Notification Handler ───────────────────────────────────
self.addEventListener('push', (event) => {
	if (!event.data) return;

	const data = event.data.json();
	const options: NotificationOptions = {
		body: data.body,
		icon: data.icon || '/icons/icon-192.png',
		badge: '/icons/icon-192.png',
		vibrate: [100, 50, 100, 50, 200],
		tag: data.tag || 'attendsync',
		data: {
			url: data.url || '/',
			...data,
		},
		actions: data.actions || [
			{ action: 'mark', title: '📍 Mark Now' },
			{ action: 'dismiss', title: 'Dismiss' },
		],
		requireInteraction: true, // Keep notification visible until user acts
	};

	event.waitUntil(self.registration.showNotification(data.title, options));
});

// Handle notification clicks
self.addEventListener('notificationclick', (event) => {
	event.notification.close();

	const url = event.notification.data?.url || '/';

	if (event.action === 'mark') {
		// Open the attendance marking page
		event.waitUntil(
			self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((clients) => {
				// Try to focus an existing window
				for (const client of clients) {
					if (client.url.includes('/attend/') && 'focus' in client) {
						return client.focus();
					}
				}
				// Open new window
				return self.clients.openWindow(url);
			})
		);
	} else {
		event.waitUntil(self.clients.openWindow(url));
	}
});

// ── Background Sync Handler ─────────────────────────────────────
self.addEventListener('sync', (event) => {
	if (event.tag === ATTENDANCE_QUEUE) {
		event.waitUntil(replayPendingMarks());
	}
});

async function replayPendingMarks(): Promise<void> {
	const pendingMarks = await getPendingMarks();

	for (const mark of pendingMarks) {
		try {
			const token = mark.access_token;
			const response = await fetch(`${mark.api_url}/api/attendance/mark-offline`, {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					'Authorization': `Bearer ${token}`,
				},
				body: JSON.stringify({
					session_token: mark.session_token,
					latitude: mark.latitude,
					longitude: mark.longitude,
					accuracy: mark.accuracy,
					device_fingerprint: mark.device_fingerprint,
					queued_at: mark.queued_at,
				}),
			});

			if (response.ok || response.status === 409) {
				// Success or already marked — remove from queue
				await deletePendingMark(mark.id);
			} else if (response.status === 401) {
				// Token expired — can't retry, remove
				await deletePendingMark(mark.id);
				// Show notification about failed sync
				self.registration.showNotification('Attendance Sync Failed', {
					body: 'Your session expired before we could sync your attendance. Contact your professor.',
					icon: '/icons/icon-192.png',
					tag: 'sync-failed',
				});
			}
			// Other errors: leave in queue for next sync attempt
		} catch {
			// Network still unavailable — leave in queue
			break;
		}
	}
}

// ── Fetch Interceptor (for offline marking) ─────────────────────
self.addEventListener('fetch', (event) => {
	const url = new URL(event.request.url);

	// Intercept attendance mark requests when offline
	if (url.pathname === '/api/attendance/mark' && event.request.method === 'POST') {
		event.respondWith(
			fetch(event.request.clone()).catch(async () => {
				// Network failed — queue for Background Sync
				const body = await event.request.json();
				const accessToken = event.request.headers.get('Authorization')?.replace('Bearer ', '');

				await storePendingMark({
					...body,
					access_token: accessToken,
					api_url: url.origin,
				});

				// Register for Background Sync
				try {
					await self.registration.sync.register(ATTENDANCE_QUEUE);
				} catch {
					// Background Sync not supported — will retry on next app open
				}

				// Return a synthetic response
				return new Response(
					JSON.stringify({
						success: true,
						status: 'PENDING',
						message: 'Attendance queued for sync. It will be submitted when you\'re back online.',
						distance_metres: 0,
						flags: ['OFFLINE_QUEUED'],
					}),
					{
						status: 200,
						headers: { 'Content-Type': 'application/json' },
					}
				);
			})
		);
	}
});
