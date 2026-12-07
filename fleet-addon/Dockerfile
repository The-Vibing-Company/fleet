ARG BUILD_FROM=ghcr.io/home-assistant/aarch64-base:3.21

FROM golang:1.26-alpine AS builder
ARG BUILD_ARCH=aarch64
ARG FLEET_REPO=https://github.com/fedoragobrowse-design/fleet.git
ARG FLEET_REF=main

COPY bins/ /tmp/prestaged/
RUN set -eu; \
    case "${BUILD_ARCH}" in \
      aarch64|arm64) ARCH="arm64" ;; \
      amd64|x86_64)  ARCH="amd64" ;; \
      *) echo "Unsupported HAOS arch: ${BUILD_ARCH}" >&2; exit 1 ;; \
    esac; \
    mkdir -p /out/downloads; \
    if [ -f "/tmp/prestaged/fleetd-linux-${ARCH}" ]; then \
      echo "==> Using pre-staged Fleet binaries for linux/${ARCH}"; \
      cp "/tmp/prestaged/fleetd-linux-${ARCH}" /out/fleetd; \
      if [ -d /tmp/prestaged/downloads ]; then \
        cp -r /tmp/prestaged/downloads/* /out/downloads/ 2>/dev/null || true; \
      fi; \
    else \
      echo "==> Building Fleet from source (${FLEET_REPO}@${FLEET_REF}) for linux/${ARCH}"; \
      apk add --no-cache git nodejs npm; \
      git clone --depth 1 --branch "${FLEET_REF}" "${FLEET_REPO}" /src; \
      cd /src/web && npm ci --no-audit --no-fund && npm run build; \
      cd /src; \
      CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" go build -ldflags="-s -w" -o /out/fleetd ./cmd/fleetd; \
      CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-linux-amd64 ./cmd/fleet-agent; \
      CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-linux-arm64 ./cmd/fleet-agent; \
      CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-darwin-amd64 ./cmd/fleet-agent; \
      CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-darwin-arm64 ./cmd/fleet-agent; \
      CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-windows-amd64.exe ./cmd/fleet-agent; \
      cp /src/scripts/flash-rpi-agent.sh /out/downloads/flash-rpi-agent.sh; \
    fi

FROM ${BUILD_FROM}
RUN apk add --no-cache ca-certificates jq tzdata
COPY --from=builder /out/fleetd /usr/local/bin/fleetd
COPY --from=builder /out/downloads /opt/fleet/downloads
RUN chmod +x /usr/local/bin/fleetd
COPY run.sh /run.sh
RUN chmod +x /run.sh

EXPOSE 8080 8099
CMD ["/run.sh"]
