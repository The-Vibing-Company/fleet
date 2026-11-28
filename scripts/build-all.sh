#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${REPO_ROOT}/bin"
DL_DIR="${REPO_ROOT}/data/downloads"

mkdir -p "$OUT_DIR" "$DL_DIR"

if [ -d "${REPO_ROOT}/web" ] && command -v npm >/dev/null 2>&1; then
  (cd "${REPO_ROOT}/web" && npm install --no-audit --no-fund && npm run build)
fi

cd "$REPO_ROOT"
CGO_ENABLED=0 go build -ldflags="-s -w" -o "${OUT_DIR}/fleetd" ./cmd/fleetd
CGO_ENABLED=0 go build -ldflags="-s -w" -o "${OUT_DIR}/fleet-agent" ./cmd/fleet-agent
CGO_ENABLED=0 go build -ldflags="-s -w" -o "${OUT_DIR}/fleet-mcp" ./cmd/fleet-mcp
CGO_ENABLED=0 go build -ldflags="-s -w" -o "${OUT_DIR}/fleet-sim-mcu" ./cmd/fleet-sim-mcu

for spec in \
  "linux amd64 fleet-agent-linux-amd64" \
  "linux arm64 fleet-agent-linux-arm64" \
  "darwin amd64 fleet-agent-darwin-amd64" \
  "darwin arm64 fleet-agent-darwin-arm64" \
  "windows amd64 fleet-agent-windows-amd64.exe"
do
  read -r goos goarch outname <<< "$spec"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -ldflags="-s -w" -o "${DL_DIR}/${outname}" ./cmd/fleet-agent
done

ls -lh "$OUT_DIR" "$DL_DIR"
