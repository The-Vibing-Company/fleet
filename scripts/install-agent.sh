#!/usr/bin/env bash
set -euo pipefail

# Fleet Remote Machine Daemon One-Script Installer
# Usage:
#   ./scripts/install-agent.sh --server http://192.168.1.10:8080 --token flt_dev_... [--name lab-box] [--headless] [--prefix ...] [--no-service]

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

SERVER_URL="${FLEET_SERVER:-}"
FLEET_TOKEN="${FLEET_TOKEN:-}"
NODE_NAME="${FLEET_NODE_NAME:-$(hostname)}"
HEADLESS=0
NO_SERVICE=0
if [ "$(id -u)" -eq 0 ]; then
  PREFIX="/usr/local"
  CONF_DIR="/etc/fleet"
else
  PREFIX="${HOME}/.local"
  CONF_DIR="${HOME}/.config/fleet"
fi

while [ $# -gt 0 ]; do
  case "$1" in
    --server) SERVER_URL="$2"; shift 2 ;;
    --token) FLEET_TOKEN="$2"; shift 2 ;;
    --name) NODE_NAME="$2"; shift 2 ;;
    --prefix) PREFIX="$2"; shift 2 ;;
    --headless) HEADLESS=1; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    -h|--help)
      echo "Usage: $0 --server URL --token TOKEN [--name NAME] [--headless] [--prefix PATH] [--no-service]"
      exit 0
      ;;
    *) echo "Unknown flag: $1" >&2; exit 1 ;;
  esac
done

if [ -z "$SERVER_URL" ] || [ -z "$FLEET_TOKEN" ]; then
  echo "Error: --server and --token are required." >&2
  exit 1
fi

SERVER_URL="${SERVER_URL%/}"
BIN_DIR="${PREFIX}/bin"
BIN_PATH="${BIN_DIR}/fleet-agent"
mkdir -p "$BIN_DIR" "$CONF_DIR"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH_RAW" >&2; exit 1 ;;
esac

DL_URL="${SERVER_URL}/downloads/fleet-agent-${OS}-${ARCH}"
echo "==> Attempting download from ${DL_URL}..."
DOWNLOADED=0
if command -v curl >/dev/null 2>&1 && curl -fsSL "$DL_URL" -o "${BIN_PATH}.tmp" 2>/dev/null; then
  DOWNLOADED=1
elif command -v wget >/dev/null 2>&1 && wget -qO "${BIN_PATH}.tmp" "$DL_URL" 2>/dev/null; then
  DOWNLOADED=1
fi

if [ "$DOWNLOADED" -eq 1 ]; then
  chmod +x "${BIN_PATH}.tmp"
  mv "${BIN_PATH}.tmp" "$BIN_PATH"
elif [ -f "${REPO_ROOT}/go.mod" ] && command -v go >/dev/null 2>&1; then
  rm -f "${BIN_PATH}.tmp"
  echo "==> Server binary unavailable; building fleet-agent locally with Go..."
  (cd "$REPO_ROOT" && CGO_ENABLED=0 go build -ldflags="-s -w" -o "$BIN_PATH" ./cmd/fleet-agent)
  chmod +x "$BIN_PATH"
else
  rm -f "${BIN_PATH}.tmp"
  echo "Error: Could not download ${DL_URL} and local Go source is not available." >&2
  exit 1
fi

if [ "$HEADLESS" -eq 1 ] && [ "$OS" = "linux" ]; then
  echo "==> Installing headless virtual display packages..."
  "${SCRIPT_DIR}/install-headless-deps.sh" || true
fi

ENV_FILE="${CONF_DIR}/agent.env"
cat > "$ENV_FILE" <<EOF
FLEET_SERVER=${SERVER_URL}
FLEET_TOKEN=${FLEET_TOKEN}
FLEET_NODE_NAME=${NODE_NAME}
EOF
chmod 600 "$ENV_FILE"

if [ "$NO_SERVICE" -eq 1 ]; then
  echo "==> Installed ${BIN_PATH} and ${ENV_FILE} (--no-service specified)."
  exit 0
fi

if [ "$OS" = "linux" ] && command -v systemctl >/dev/null 2>&1 && systemctl list-units >/dev/null 2>&1; then
  if [ "$(id -u)" -eq 0 ]; then
    cat > /etc/systemd/system/fleet-agent.service <<EOF
[Unit]
Description=Fleet Remote Machine Daemon
After=network-online.target
Wants=network-online.target

[Service]
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH}
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable --now fleet-agent.service
    echo "==> Installed and started systemd service: fleet-agent.service"
    exit 0
  elif systemctl --user list-units >/dev/null 2>&1; then
    UNIT_DIR="${HOME}/.config/systemd/user"
    mkdir -p "$UNIT_DIR"
    cat > "${UNIT_DIR}/fleet-agent.service" <<EOF
[Unit]
Description=Fleet Remote Machine Daemon
After=network-online.target

[Service]
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH}
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
EOF
    systemctl --user daemon-reload
    systemctl --user enable --now fleet-agent.service
    echo "==> Installed and started user systemd service: fleet-agent.service"
    exit 0
  fi
fi

if [ "$OS" = "darwin" ] && command -v launchctl >/dev/null 2>&1; then
  PLIST="${HOME}/Library/LaunchAgents/com.fleet.agent.plist"
  mkdir -p "${HOME}/Library/LaunchAgents"
  cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.fleet.agent</string>
  <key>ProgramArguments</key><array><string>${BIN_PATH}</string></array>
  <key>EnvironmentVariables</key><dict>
    <key>FLEET_SERVER</key><string>${SERVER_URL}</string>
    <key>FLEET_TOKEN</key><string>${FLEET_TOKEN}</string>
    <key>FLEET_NODE_NAME</key><string>${NODE_NAME}</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>${CONF_DIR}/agent.log</string>
  <key>StandardErrorPath</key><string>${CONF_DIR}/agent.log</string>
</dict></plist>
EOF
  launchctl unload "$PLIST" >/dev/null 2>&1 || true
  launchctl load -w "$PLIST"
  echo "==> Installed and started launchd agent: $PLIST"
  exit 0
fi

nohup env FLEET_SERVER="$SERVER_URL" FLEET_TOKEN="$FLEET_TOKEN" FLEET_NODE_NAME="$NODE_NAME" "$BIN_PATH" > "${CONF_DIR}/agent.log" 2>&1 </dev/null &
echo "==> Started fleet-agent in background (log: ${CONF_DIR}/agent.log)"
