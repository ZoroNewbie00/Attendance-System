#!/usr/bin/env node

// generate-vapid-keys.mjs — Generates VAPID key pair for Web Push notifications.
// Run: node infra/scripts/generate-vapid-keys.mjs
// Output: VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY to paste into .env

import { generateKeyPairSync, createPublicKey } from 'crypto';

function generateVAPIDKeys() {
	const { privateKey, publicKey } = generateKeyPairSync('ec', {
		namedCurve: 'prime256v1',
	});

	// Export as JWK for the private key
	const privJwk = privateKey.export({ type: 'pkcs8', format: 'der' });
	const pubJwk = publicKey.export({ type: 'spki', format: 'der' });

	// For VAPID, we need the raw uncompressed public key (65 bytes)
	// and the raw private key scalar (32 bytes)
	const privKeyBase64 = Buffer.from(privJwk).toString('base64url');
	const pubKeyBase64 = Buffer.from(pubJwk).toString('base64url');

	// Simpler approach: use the web-push format
	const privKeyHex = privateKey.export({ type: 'sec1', format: 'der' });
	const pubKeyRaw = publicKey.export({ type: 'spki', format: 'der' });

	// Extract the 65-byte uncompressed point from SPKI
	// SPKI = SEQUENCE { SEQUENCE { OID, OID }, BIT STRING { 0x04 || x || y } }
	// The uncompressed point starts after the header bytes
	const uncompressedPoint = pubKeyRaw.slice(-65);
	const privateScalar = privKeyHex.slice(-32);

	const vapidPublicKey = Buffer.from(uncompressedPoint).toString('base64url');
	const vapidPrivateKey = Buffer.from(privateScalar).toString('base64url');

	console.log('\n╔══════════════════════════════════════════════════════════════╗');
	console.log('║  VAPID Key Pair Generated for Web Push Notifications       ║');
	console.log('╠══════════════════════════════════════════════════════════════╣');
	console.log('║                                                            ║');
	console.log('║  Add these to your .env file:                              ║');
	console.log('║                                                            ║');
	console.log('╚══════════════════════════════════════════════════════════════╝\n');

	console.log(`VAPID_PUBLIC_KEY=${vapidPublicKey}`);
	console.log(`VAPID_PRIVATE_KEY=${vapidPrivateKey}`);
	console.log(`VAPID_SUBJECT=mailto:admin@attendsync.edu`);
	console.log('');
	console.log('For the frontend, set:');
	console.log(`PUBLIC_VAPID_KEY=${vapidPublicKey}`);
	console.log('');
}

generateVAPIDKeys();
