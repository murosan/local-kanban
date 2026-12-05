# ==========================================
# Stage 1: Build Frontend React SPA
# ==========================================
FROM node:24-alpine AS frontend-builder
WORKDIR /app

COPY --from=ghcr.io/pnpm/pnpm:12.23.0-alpine@sha256:f0acb1f42d79e8221951554858d4474f3a48f4e287f612ad8bfd4ed874b4ab12 /opt/pnpm /opt/pnpm
ENV PATH="/opt/pnpm:$PATH"
ENV pnpm_config_store_dir="/pnpm/store"

COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY frontend/package.json ./frontend/
COPY e2e/package.json ./e2e/
RUN --mount=type=cache,id=pnpm,target=/pnpm/store pnpm install --frozen-lockfile --filter localkanban-frontend...

COPY frontend/ ./frontend/
RUN pnpm --filter localkanban-frontend build

# ==========================================
# Stage 2: Build Go Backend with embedded UI
# ==========================================
FROM golang:1.27-alpine AS backend-builder
WORKDIR /app

ARG GOOS=linux
ARG GOARCH=

RUN apk add --no-cache gcc musl-dev

COPY go.mod go.sum* ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /app/pkg/ui/static/dist ./pkg/ui/static/dist

RUN CGO_ENABLED=0 GOOS=${GOOS} GOARCH=${GOARCH} go build -ldflags="-s -w" -o /app/localkanban ./cmd/localkanban

# ==========================================
# Stage 3: Minimal Production Runtime
# ==========================================
FROM alpine:3.24
WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata

COPY --from=backend-builder /app/localkanban /app/localkanban

EXPOSE 3737

ENV PORT=3737
ENV HOST=0.0.0.0
ENV CARDS_DIR=/app/cards

VOLUME ["/app/cards"]

CMD ["/app/localkanban", "start"]
