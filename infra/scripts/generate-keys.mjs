// Key Generation Script for AttendSync
// Run with: node infra/scripts/generate-keys.mjs

import { generateKeyPairSync } from 'crypto';
import { writeFileSync, mkdirSync, existsSync } from 'fs';
import { join, dirname } from 'path';
import { fileURLToPath } from 'url';

const __dirname = dirname(fileURLToPath(import.meta.url));
const secretsDir = join(__dirname, '..', 'secrets');

if (!existsSync(secretsDir)) {
  mkdirSync(secretsDir, { recursive: true });
}

// Generate RS256 JWT key pair (4096-bit RSA)
console.log('🔐 Generating RS256 JWT key pair (4096-bit RSA)...');
const { publicKey, privateKey } = generateKeyPairSync('rsa', {
  modulusLength: 4096,
  publicKeyEncoding: {
    type: 'spki',
    format: 'pem',
  },
  privateKeyEncoding: {
    type: 'pkcs8',
    format: 'pem',
  },
});

const privatePath = join(secretsDir, 'jwt_private.pem');
const publicPath = join(secretsDir, 'jwt_public.pem');

writeFileSync(privatePath, privateKey);
writeFileSync(publicPath, publicKey);

console.log(`  ✅ Private key: ${privatePath}`);
console.log(`  ✅ Public key:  ${publicPath}`);
console.log('');
console.log('⚠️  NEVER commit these files to version control!');
console.log('    They are listed in .gitignore under infra/secrets/*.pem');
console.log('');
console.log('📋 Next steps:');
console.log('   1. Generate VAPID keys: npx web-push generate-vapid-keys');
console.log('   2. Copy .env.example to .env and fill in the values');
console.log('   3. Run: pnpm docker:up');
