FROM golang:1.25-alpine AS builder
ARG TARGETARCH=amd64
ARG TARGETVARIANT=
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN GOARM="$(echo "${TARGETVARIANT}" | sed 's/^v//')"; \
    CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOARM="${GOARM}" \
    go build -ldflags "-s -w" -o /out/proxy-gateway ./cmd/proxy-gateway

FROM alpine:3.20 AS mihomo-downloader
ARG TARGETARCH
ARG TARGETVARIANT
ENV MIHOMO_VERSION=v1.19.30
RUN apk add --no-cache curl gzip && \
    case "${TARGETARCH}" in \
      amd64) ARCH=amd64 ;; \
      arm64) ARCH=arm64 ;; \
      arm)   ARCH=armv7 ;; \
      *)     ARCH=${TARGETARCH} ;; \
    esac; \
    if [ "${TARGETARCH}" = "arm" ] && [ -n "${TARGETVARIANT}" ] && [ "${TARGETVARIANT}" != "v7" ]; then ARCH=armv7; fi; \
    URL="https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/mihomo-linux-${ARCH}-${MIHOMO_VERSION}.gz"; \
    echo "Downloading ${URL}"; \
    curl -L --fail --silent --show-error -o /tmp/mihomo.gz "${URL}" || exit 1; \
    gunzip -c /tmp/mihomo.gz > /tmp/mihomo && chmod +x /tmp/mihomo

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/proxy-gateway /usr/local/bin/proxy-gateway
COPY --from=mihomo-downloader /tmp/mihomo /usr/local/bin/mihomo
COPY web ./web
ENV CONTROL_ADDR=0.0.0.0:3481
ENV PROXY_ADDR=0.0.0.0:3480
ENV SOCKS5_ADDR=0.0.0.0:3482
ENV SOCKS5_AUTH_MODE=userpass
ENV SOCKS5_DEFAULT_PORT=0
ENV DB_PATH=/data/proxy.db
ENV MIHOMO_UPSTREAM_HOST=127.0.0.1
ENV MIHOMO_CONFIG_PATH=/config/config.yaml
ENV MIHOMO_RUNTIME_CONFIG_PATH=/config/config.yaml
ENV MIHOMO_BINARY=/usr/local/bin/mihomo
ENV MIHOMO_AUTO_SPAWN=true
EXPOSE 3480 3481 3482
ENTRYPOINT ["/usr/local/bin/proxy-gateway"]