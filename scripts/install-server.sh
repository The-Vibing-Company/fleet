#!/usr/bin/env bash
set -euo pipefail

# Fleet Central Server One-Script Installer
# Usage:
#   ./scripts/install-server.sh [--addr 0.0.0.0:8080] [--data-dir ...] [--prefix ...] [--no-service]

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

ADDR="${FLEET_ADDR:-0.0.0.0:8080}"
if [ "$(id -u)" -eq 0 ]; then
  PREFIX="/usr/local"
  DATA_DIR="/var/lib/fleet"
  CONF_DIR="/etc/fleet"
else
  PREFIX="${HOME}/.local"
  DATA_DIR="${HOME}/.local/share/fleet"
  CONF_DIR="${HOME}/.config/fleet"
fi
NO_SERVICE=0

while [ $# -gt 0 ]; do
  case "$1" in
    --addr) ADDR="$2"; shift 2 ;;
    --data-dir) DATA_DIR="$2"; shift 2 ;;
    --prefix) PREFIX="$2"; shift 2 ;;
    --no-service) NO_SERVICE=1; shift ;;
    -h|--help)
      echo "Usage: $0 [--addr 0.0.0.0:8080] [--data-dir PATH] [--prefix PATH] [--no-service]"
      exit 0
      ;;
    *) echo "Unknown flag: $1" >&2; exit 1 ;;
  esac
done

BIN_DIR="${PREFIX}/bin"
DL_DIR="${DATA_DIR}/downloads"
mkdir -p "$BIN_DIR" "$DATA_DIR" "$DL_DIR" "$CONF_DIR"

echo "==> Checking toolchain..."
if ! command -v go >/dev/null 2>&1; then
  echo "Error: Go is required to build fleetd from source." >&2
  exit 1
fi

if [ -d "${REPO_ROOT}/web" ] && [ ! -f "${REPO_ROOT}/web/dist/index.html" ]; then
  if command -v npm >/dev/null 2>&1; then
    echo "==> Building embedded Web UI..."
    (cd "${REPO_ROOT}/web" && npm install --no-audit --no-fund && npm run build)
  else
    echo "Warning: npm not found and web/dist is missing; build web UI first if needed." >&2
  fi
fi

echo "==> Building central server binaries (fleetd, fleet-mcp)..."
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -ldflags="-s -w" -o "${BIN_DIR}/fleetd" ./cmd/fleetd)
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -ldflags="-s -w" -o "${BIN_DIR}/fleet-mcp" ./cmd/fleet-mcp)
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -ldflags="-s -w" -o "${BIN_DIR}/fleet-sim-mcu" ./cmd/fleet-sim-mcu)
chmod +x "${BIN_DIR}/fleetd" "${BIN_DIR}/fleet-mcp" "${BIN_DIR}/fleet-sim-mcu"

echo "==> Cross-compiling fleet-agent binaries into ${DL_DIR} for remote one-liner installs..."
TARGETS=(
  "linux amd64 fleet-agent-linux-amd64"
  "linux arm64 fleet-agent-linux-arm64"
  "darwin amd64 fleet-agent-darwin-amd64"
  "darwin arm64 fleet-agent-darwin-arm64"
  "windows amd64 fleet-agent-windows-amd64.exe"
)
for spec in "${TARGETS[@]}"; do
  read -r goos goarch outname <<< "$spec"
  (cd "$REPO_ROOT" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -ldflags="-s -w" -o "${DL_DIR}/${outname}" ./cmd/fleet-agent)
done

ENV_FILE="${CONF_DIR}/fleetd.env"
TOKEN_FILE="${CONF_DIR}/admin.token"
if [ -f "$TOKEN_FILE" ]; then
  ADMIN_TOKEN="$(cat "$TOKEN_FILE")"
else
  ADMIN_TOKEN="flt_adm_$(od -An -tx1 -N16 /dev/urandom | tr -d ' \n')"
  printf '%s\n' "$ADMIN_TOKEN" > "$TOKEN_FILE"
  chmod 600 "$TOKEN_FILE"
fi

cat > "$ENV_FILE" <<EOF
FLEET_ADDR=${ADDR}
FLEET_DATA_DIR=${DATA_DIR}
FLEET_BOOTSTRAP_TOKEN=${ADMIN_TOKEN}
EOF
chmod 600 "$ENV_FILE"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
SERVICE_STARTED=0

if [ "$NO_SERVICE" -eq 0 ]; then
  if [ "$OS" = "linux" ] && command -v systemctl >/dev/null 2>&1 && systemctl list-units >/dev/null 2>&1; then
    if [ "$(id -u)" -eq 0 ]; then
      UNIT_PATH="/etc/systemd/system/fleetd.service"
      cat > "$UNIT_PATH" <<EOF
[Unit]
Description=Fleet Central Management Server
After=network-online.target
Wants=network-online.target

[Service]
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_DIR}/fleetd
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
      systemctl daemon-reload
      systemctl enable --now fleetd.service
      SERVICE_STARTED=1
      echo "==> Enabled & started systemd service: fleetd.service"
    elif systemctl --user list-units >/dev/null 2>&1; then
      UNIT_DIR="${HOME}/.config/systemd/user"
      mkdir -p "$UNIT_DIR"
      cat > "${UNIT_DIR}/fleetd.service" <<EOF
[Unit]
Description=Fleet Central Management Server
After=network-online.target

[Service]
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_DIR}/fleetd
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
EOF
      systemctl --user daemon-reload
      systemctl --user enable --now fleetd.service
      SERVICE_STARTED=1
      echo "==> Enabled & started user systemd service: fleetd.service"
    fi
  elif [ "$OS" = "darwin" ] && command -v launchctl >/dev/null 2>&1; then
    PLIST="${HOME}/Library/LaunchAgents/com.fleet.server.plist"
    mkdir -p "${HOME}/Library/LaunchAgents"
    cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.fleet.server</string>
  <key>ProgramArguments</key><array><string>${BIN_DIR}/fleetd</string></array>
  <key>EnvironmentVariables</key><dict>
    <key>FLEET_ADDR</key><string>${ADDR}</string>
    <key>FLEET_DATA_DIR</key><string>${DATA_DIR}</string>
    <key>FLEET_BOOTSTRAP_TOKEN</key><string>${ADMIN_TOKEN}</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>${DATA_DIR}/fleetd.log</string>
  <key>StandardErrorPath</key><string>${DATA_DIR}/fleetd.log</string>
</dict></plist>
EOF
    launchctl unload "$PLIST" >/dev/null 2>&1 || true
    launchctl load -w "$PLIST"
    SERVICE_STARTED=1
    echo "==> Enabled & started launchd service: $PLIST"
  fi
fi

DISP_HOST="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
if [ -z "$DISP_HOST" ]; then
  DISP_HOST="127.0.0.1"
fi
PORT="${ADDR##*:}"
URL="http://${DISP_HOST}:${PORT}"

echo ""
echo "================================================================"
echo "  Fleet Central Server Installed"
echo "================================================================"
echo "  Binaries    : ${BIN_DIR}/fleetd, ${BIN_DIR}/fleet-mcp"
echo "  Data Dir    : ${DATA_DIR}"
echo "  Env Config  : ${ENV_FILE}"
echo "  Admin Token : ${ADMIN_TOKEN}"
echo "  Web UI      : ${URL}"
if [ "$SERVICE_STARTED" -eq 0 ]; then
  echo ""
  echo "  Start manually:"
  echo "    set -a; . ${ENV_FILE}; set +a; ${BIN_DIR}/fleetd"
fi
echo ""
echo "  Install the daemon on ANY other Linux/macOS machine in one line:"
echo "    curl -fsSL \"${URL}/install-agent.sh?token=${ADMIN_TOKEN}\" | sh"
echo ""
echo "  (Add &headless=1 for monitorless Linux virtual display packages.)"
echo "================================================================"
