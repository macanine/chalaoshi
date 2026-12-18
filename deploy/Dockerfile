# syntax=docker/dockerfile:1.7

# ==============================================================================
# Stage 1: Build Vite + React 19 Frontend
# ==============================================================================
FROM node:22-alpine AS frontend-builder
WORKDIR /web
RUN corepack enable
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm build

# ==============================================================================
# Stage 2: Build Go API Server & Upstream Seeder
# ==============================================================================
FROM golang:1.24-alpine AS backend-builder
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/chalaoshi-server ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/chalaoshi-seed ./cmd/seed

# ==============================================================================
# Stage 3: Minimal Non-Root Production Runtime
# ==============================================================================
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -g 10001 -S chalaoshi \
 && adduser -u 10001 -S -G chalaoshi -h /app chalaoshi

ENV TZ=Asia/Shanghai \
    PORT=8080 \
    STATIC_DIR=/app/web \
    SKILLS_DIR=/app/skills

WORKDIR /app
COPY --from=backend-builder /out/chalaoshi-server /usr/local/bin/chalaoshi-server
COPY --from=backend-builder /out/chalaoshi-seed /usr/local/bin/chalaoshi-seed
COPY --from=frontend-builder /web/dist /app/web
COPY public/skills /app/skills

RUN chown -R chalaoshi:chalaoshi /app
USER chalaoshi

EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=4s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null 2>&1 || exit 1

ENTRYPOINT ["chalaoshi-server"]
