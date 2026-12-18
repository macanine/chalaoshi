# syntax=docker/dockerfile:1.7

FROM golang:1.24-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/chalaoshi-server ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/chalaoshi-seed ./cmd/seed

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -g 10001 -S chalaoshi \
 && adduser -u 10001 -S -G chalaoshi -h /app chalaoshi

ENV TZ=Asia/Shanghai \
    PORT=8080

WORKDIR /app
COPY --from=builder /out/chalaoshi-server /usr/local/bin/chalaoshi-server
COPY --from=builder /out/chalaoshi-seed /usr/local/bin/chalaoshi-seed
USER chalaoshi

EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=4s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null 2>&1 || exit 1

ENTRYPOINT ["chalaoshi-server"]
