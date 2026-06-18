# AttendSync — Enterprise Proximity Attendance System

> A production-grade, security-hardened, proximity-based attendance management system for college institutions.

## Architecture

```
┌─────────────────┐   ┌─────────────────┐   ┌─────────────────┐
│   Student PWA   │   │  Faculty Web    │   │   Admin Web     │
│   (SvelteKit)   │   │  (SvelteKit)    │   │  (SvelteKit)    │
│   :3000         │   │  :3001          │   │  :3002          │
└────────┬────────┘   └────────┬────────┘   └────────┬────────┘
         │                     │                     │
         └──────────┬──────────┴──────────┬──────────┘
                    │                     │
              ┌─────┴─────┐         ┌────┴─────┐
              │   Envoy   │         │   HTTP   │
              │  gRPC-Web │         │  Health  │
              │   :8090   │         │  :8081   │
              └─────┬─────┘         └────┬─────┘
                    │                    │
              ┌─────┴────────────────────┴─────┐
              │        Go Backend (gRPC)       │
              │           :8080                │
              │  ┌──────┐ ┌───────┐ ┌───────┐  │
              │  │ Auth │ │Attend │ │ Admin │  │
              │  └──┬───┘ └───┬───┘ └───┬───┘  │
              └─────┼─────────┼─────────┼──────┘
                    │         │         │
         ┌──────────┼─────────┼─────────┘
         │          │         │
   ┌─────┴─────┐  ┌┴─────────┴──┐  ┌──────────┐
   │ PostgreSQL │  │    Redis    │  │  MinIO   │
   │   :5432    │  │    :6379    │  │  :9000   │
   └────────────┘  └─────────────┘  └──────────┘
```

## Quick Start

### Prerequisites
- Node.js 22+
- Go 1.23+
- Docker & Docker Compose
- pnpm 9.x

### Setup

```bash
# 1. Clone and install dependencies
pnpm install

# 2. Generate JWT keys
node infra/scripts/generate-keys.mjs

# 3. Copy environment template
cp .env.example .env
# Edit .env with your values

# 4. Start infrastructure
docker compose up -d postgres redis minio

# 5. Run database migrations
pnpm db:migrate

# 6. Seed development data
pnpm db:seed

# 7. Start the backend
cd apps/backend && go run ./cmd/server

# 8. Start frontends (in separate terminals)
pnpm --filter student-pwa dev
pnpm --filter faculty-web dev
pnpm --filter admin-web dev
```

### Full Docker Stack
```bash
docker compose up -d
```

## Tech Stack

| Layer | Technology |
|---|---|
| Student App | SvelteKit PWA |
| Faculty Dashboard | SvelteKit (SSR) |
| Admin Panel | SvelteKit (SSR) |
| Backend | Go (Golang) |
| API Protocol | gRPC + gRPC-Web (Envoy) |
| Database | PostgreSQL 16 |
| Cache | Redis 7 |
| Object Storage | MinIO (S3-compatible) |
| Auth | JWT RS256 + Argon2id |
| Containerisation | Docker + Helm |

## Security

8-layer GPS anti-spoofing system:
1. Haversine distance check
2. GPS accuracy gating
3. Velocity impossibility check
4. Device fingerprint binding
5. Rate limiting (Redis sliding window)
6. One-time session tokens
7. Mock location / GPS jitter detection
8. IP intelligence + VPN/proxy detection

## Project Structure

```
attendsync/
├── apps/
│   ├── student-pwa/     # Student-facing PWA
│   ├── faculty-web/     # Professor dashboard
│   ├── admin-web/       # Admin panel
│   └── backend/         # Go gRPC services
├── packages/
│   ├── proto/           # Protobuf definitions
│   ├── ui/              # Shared Svelte components
│   ├── types/           # Shared TypeScript types
│   └── config/          # Shared configs
├── infra/
│   ├── docker/          # Dockerfiles
│   ├── helm/            # Kubernetes charts
│   ├── envoy/           # gRPC-Web proxy config
│   ├── scripts/         # Migrations, seeds, utilities
│   └── secrets/         # JWT keys (git-ignored)
├── docker-compose.yml
├── turbo.json
└── pnpm-workspace.yaml
```

## License

Proprietary — Internal use only.
