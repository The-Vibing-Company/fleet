# Multi-stage Dockerfile for building Fleet Central Server from source (linux/arm64, linux/amd64)
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/dist ./web/dist

ARG TARGETOS=linux
ARG TARGETARCH=arm64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -ldflags="-s -w" -o /out/fleetd ./cmd/fleetd
RUN mkdir -p /out/downloads && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-linux-amd64 ./cmd/fleet-agent && \
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-linux-arm64 ./cmd/fleet-agent && \
    CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-darwin-amd64 ./cmd/fleet-agent && \
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-darwin-arm64 ./cmd/fleet-agent && \
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o /out/downloads/fleet-agent-windows-amd64.exe ./cmd/fleet-agent

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=go-builder /out/fleetd /usr/local/bin/fleetd
COPY --from=go-builder /out/downloads /opt/fleet/downloads
ENV FLEET_ADDR=0.0.0.0:8080 \
    FLEET_DATA_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/fleetd"]
