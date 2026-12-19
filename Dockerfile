# syntax=docker/dockerfile:1

# ---------- 1. Node workspace: dependencies + frontend build ----------
FROM node:22-bookworm-slim AS node-builder

WORKDIR /src

RUN npm install -g pnpm@12.30.1

COPY package.json pnpm-workspace.yaml pnpm-lock.yaml contributors.json ./
COPY patches ./patches
COPY frontend ./frontend
COPY legacy-backend ./legacy-backend

RUN pnpm install --frozen-lockfile
RUN pnpm run frontend:build

# Deploy the legacy server with production dependencies only (includes tsx,
# better-sqlite3 and the internal @triliumnext/* workspace packages).
RUN pnpm --filter @triliumnext/server deploy --prod --legacy /out/legacy

# ---------- 2. Go backend ----------
FROM golang:1.26-bookworm AS go-builder

WORKDIR /src/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/trilium ./cmd/trilium

# ---------- 3. Runtime ----------
FROM node:22-bookworm-slim AS runtime

ENV NODE_ENV=production \
    TRILIUM_ENV=production \
    TRILIUM_GO_ADDR=:8080 \
    TRILIUM_GO_DATA_DIR=/app/data \
    TRILIUM_GO_DB_PATH=/app/data/trilium.db \
    TRILIUM_GO_FRONTEND_DIR=/app/frontend/dist \
    TRILIUM_GO_LEGACY_URL=http://127.0.0.1:18089 \
    TRILIUM_GO_LEGACY_AUTOSTART=true \
    TRILIUM_GO_LEGACY_ENTRYPOINT=/app/legacy-backend/apps/server/src/bridge_main.ts \
    TRILIUM_GO_LEGACY_TOKEN=trilium-go-local-bridge

WORKDIR /app

COPY --from=node-builder /out/legacy /app/legacy-backend/apps/server
# The Go process expects the workspace root to contain node_modules/.bin/tsx.
RUN mv /app/legacy-backend/apps/server/node_modules /app/node_modules

COPY --from=node-builder /src/frontend/dist /app/frontend/dist
COPY --from=go-builder /out/trilium /app/trilium

RUN mkdir -p /app/data

EXPOSE 8080
VOLUME ["/app/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
    CMD node -e "fetch('http://127.0.0.1:8080/api/health-check').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"

CMD ["/app/trilium"]
