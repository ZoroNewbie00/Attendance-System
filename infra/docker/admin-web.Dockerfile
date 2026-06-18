# ============================================================
# AttendSync Admin Web — Docker Build
# ============================================================

FROM node:22-alpine AS builder

RUN corepack enable && corepack prepare pnpm@9.15.4 --activate

WORKDIR /app

COPY package.json pnpm-workspace.yaml pnpm-lock.yaml* ./
COPY packages/ui/package.json ./packages/ui/
COPY packages/config/package.json ./packages/config/
COPY packages/types/package.json ./packages/types/
COPY apps/admin-web/package.json ./apps/admin-web/

RUN pnpm install --frozen-lockfile || pnpm install

COPY packages/ ./packages/
COPY apps/admin-web/ ./apps/admin-web/

RUN pnpm --filter admin-web build

FROM node:22-alpine

RUN corepack enable && corepack prepare pnpm@9.15.4 --activate

WORKDIR /app

COPY --from=builder /app/apps/admin-web/build ./build
COPY --from=builder /app/apps/admin-web/package.json .
COPY --from=builder /app/node_modules ./node_modules

EXPOSE 3002
ENV PORT=3002 HOST=0.0.0.0

CMD ["node", "build"]
