# syntax=docker/dockerfile:1
# JuGoBlog — image resmi ghcr.io/junandia/jugoblog (juga dipakai staging).
#
# Multi-stage: build dengan Go 1.23, runtime alpine ramping, user non-root.
# Template HTML dan aset statis ter-embed ke binary (internal/views,
# web/static), jadi image runtime cukup berisi binary-nya saja.
#
# .dockerignore menjaga .env dan file lokal lain tidak ikut build context;
# credential tidak pernah masuk image — konfigurasi lewat env/volume saat
# container dijalankan.

# ---- Stage build ----
FROM golang:1.23-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src

# Unduh dependency lebih dulu agar layer ini ter-cache selama go.mod/go.sum
# tidak berubah. go.sum ditulis dengan wildcard karena saat ini repo belum
# punya dependency eksternal (go.sum mungkin belum ada); begitu dependency
# bertambah, go.sum ikut tersalin dan `go mod download` tetap benar.
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
# JUGOBLOG_VERSION opsional menanam versi lewat ldflags (build release/
# test); kosong berarti versi dari file VERSION yang ter-embed.
ARG JUGOBLOG_VERSION=""
RUN if [ -n "$JUGOBLOG_VERSION" ]; then \
      CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -trimpath \
        -ldflags="-s -w -X github.com/junandia/jugoblog/internal/version.Version=$JUGOBLOG_VERSION" \
        -o /out/jugoblog ./cmd/jugoblog; \
    else \
      CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -trimpath -ldflags="-s -w" \
        -o /out/jugoblog ./cmd/jugoblog; \
    fi

# ---- Stage runtime ----
FROM alpine:3.20

ARG JUGOBLOG_VERSION=""
LABEL org.opencontainers.image.title="JuGoBlog" \
      org.opencontainers.image.description="JuGoBlog — CMS bikinan Junandia dari Golang" \
      org.opencontainers.image.source="https://github.com/junandia/jugoblog" \
      org.opencontainers.image.url="https://github.com/junandia/jugoblog" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${JUGOBLOG_VERSION}"

# ca-certificates untuk koneksi HTTPS keluar, tzdata untuk zona waktu
# Asia/Jakarta bila app membutuhkannya.
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 app \
 && adduser -S -u 10001 -G app app \
 && mkdir -p /data/uploads \
 && chown -R app:app /data

WORKDIR /app
COPY --from=build /out/jugoblog /app/jugoblog
# Entrypoint menyalin binary image ke /data/bin/jugoblog (persisten di
# volume) hanya bila belum ada atau versi image lebih baru, lalu
# menjalankan binary persisten itu sebagai supervisor rollback
# upgrade satu klik. Lihat scripts/docker-entrypoint.sh.
COPY scripts/docker-entrypoint.sh /usr/local/bin/jugoblog-entrypoint
RUN chmod 755 /usr/local/bin/jugoblog-entrypoint && mkdir -p /data/bin && chown app:app /data/bin

# Jalan sebagai user non-root. Folder uploads bind mount di host harus
# bisa ditulis uid 10001 (lihat komentar di docker-compose.staging.yml).
USER app

ENV APP_PORT=8080 \
    DATA_DIR=/data \
    UPLOAD_DIR=/data/uploads

EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=10s \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/jugoblog-entrypoint"]
