# ============================================================
# AttendSync Student PWA — Docker Build
# ============================================================

FROM node:22-alpine AS builder

RUN corepack enable && corepack prepare pnpm@9.15.4 --activate

WORKDIR /app

# Copy workspace root config
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml* ./
COPY packages/ui/package.json ./packages/ui/
COPY packages/config/package.json ./packages/config/
COPY packages/types/package.json ./packages/types/
COPY apps/student-pwa/package.json ./apps/student-pwa/

RUN pnpm install --frozen-lockfile || pnpm install

# Copy sources
COPY packages/ ./packages/
COPY apps/student-pwa/ ./apps/student-pwa/

RUN pnpm --filter student-pwa build

# ── Production ───────────────────────────────────────────────
FROM node:22-alpine

RUN corepack enable && corepack prepare pnpm@9.15.4 --activate

WORKDIR /app

COPY --from=builder /app/apps/student-pwa/build ./build
COPY --from=builder /app/apps/student-pwa/package.json .
COPY --from=builder /app/node_modules ./node_modules

EXPOSE 3000
ENV PORT=3000 HOST=0.0.0.0

CMD ["node", "build"]
