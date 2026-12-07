package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) handleDownloadBinary(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("filename"))
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}
	downloadsDir := filepath.Join(s.DataDir, "downloads")
	fullPath := filepath.Join(downloadsDir, name)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		http.Error(w, fmt.Sprintf("binary %q not found in %s (run `make build-agents` on the central server to populate cross-compiled binaries)", name, downloadsDir), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	http.ServeFile(w, r, fullPath)
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "127.0.0.1:8080"
	}
	return scheme + "://" + host
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func (s *Server) handleInstallAgentSH(w http.ResponseWriter, r *http.Request) {
	baseURL := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("server")), "/")
	if baseURL == "" {
		baseURL = requestBaseURL(r)
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	headless := r.URL.Query().Get("headless") == "1" || strings.EqualFold(r.URL.Query().Get("headless"), "true")

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	headlessBlock := "HEADLESS=0"
	if headless {
		headlessBlock = "HEADLESS=1"
	}

	script := fmt.Sprintf(`#!/usr/bin/env sh
set -eu

SERVER_URL=%s
FLEET_TOKEN=%s
NODE_NAME=%s
%s

if [ -z "$FLEET_TOKEN" ]; then
  echo "Error: FLEET_TOKEN is required (pass ?token=flt_dev_... in the URL or set FLEET_TOKEN)" >&2
  exit 1
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH_RAW" >&2; exit 1 ;;
esac

case "$OS" in
  linux|darwin) ;;
  *) echo "Unsupported OS: $OS (use install-agent.ps1 on Windows)" >&2; exit 1 ;;
esac

if [ "$(id -u)" -eq 0 ]; then
  BIN_DIR="/usr/local/bin"
  CONF_DIR="/etc/fleet"
else
  BIN_DIR="${HOME}/.local/bin"
  CONF_DIR="${HOME}/.config/fleet"
fi
mkdir -p "$BIN_DIR" "$CONF_DIR"

BIN_PATH="${BIN_DIR}/fleet-agent"
DL_URL="${SERVER_URL}/downloads/fleet-agent-${OS}-${ARCH}"
echo "Downloading fleet-agent (${OS}/${ARCH}) from ${DL_URL}..."
if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$DL_URL" -o "${BIN_PATH}.tmp"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "${BIN_PATH}.tmp" "$DL_URL"
else
  echo "Neither curl nor wget is installed." >&2
  exit 1
fi
chmod +x "${BIN_PATH}.tmp"
mv "${BIN_PATH}.tmp" "$BIN_PATH"

if [ -z "$NODE_NAME" ]; then
  NODE_NAME="$(hostname)"
fi

if [ "$HEADLESS" -eq 1 ] && [ "$OS" = "linux" ]; then
  echo "Installing headless virtual display dependencies..."
  SUDO=""
  if [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then
    SUDO="sudo"
  fi
  if command -v apt-get >/dev/null 2>&1; then
    $SUDO env DEBIAN_FRONTEND=noninteractive apt-get update -qq && ($SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tigervnc-standalone-server xfce4 dbus-x11 openbox xterm || $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq xvfb x11vnc xfce4 dbus-x11 openbox xterm || $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tigervnc-standalone-server openbox xterm || true)
  elif command -v pacman >/dev/null 2>&1; then
    $SUDO pacman -Sy --noconfirm tigervnc openbox xterm || true
  elif command -v dnf >/dev/null 2>&1; then
    $SUDO dnf install -y tigervnc-server openbox xterm || true
  fi
fi

ENV_FILE="${CONF_DIR}/agent.env"
cat > "$ENV_FILE" <<EOF
FLEET_SERVER=${SERVER_URL}
FLEET_TOKEN=${FLEET_TOKEN}
FLEET_NODE_NAME=${NODE_NAME}
EOF
chmod 600 "$ENV_FILE"

if [ "$OS" = "linux" ] && command -v systemctl >/dev/null 2>&1 && systemctl list-units >/dev/null 2>&1; then
  if [ "$(id -u)" -eq 0 ]; then
    UNIT_PATH="/etc/systemd/system/fleet-agent.service"
    cat > "$UNIT_PATH" <<EOF
[Unit]
Description=Fleet Remote Machine Daemon
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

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
    echo "Installed and started systemd service: fleet-agent.service"
    exit 0
  elif systemctl --user list-units >/dev/null 2>&1; then
    UNIT_DIR="${HOME}/.config/systemd/user"
    mkdir -p "$UNIT_DIR"
    cat > "${UNIT_DIR}/fleet-agent.service" <<EOF
[Unit]
Description=Fleet Remote Machine Daemon
After=network-online.target
StartLimitIntervalSec=0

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
    echo "Installed and started user systemd service: fleet-agent.service"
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
  echo "Installed and started launchd agent: $PLIST"
  exit 0
fi

# Fallback: background daemon
nohup env FLEET_SERVER="$SERVER_URL" FLEET_TOKEN="$FLEET_TOKEN" FLEET_NODE_NAME="$NODE_NAME" "$BIN_PATH" > "${CONF_DIR}/agent.log" 2>&1 </dev/null &
echo "Started fleet-agent in background (log: ${CONF_DIR}/agent.log)"
`, shellSingleQuote(baseURL), shellSingleQuote(token), shellSingleQuote(name), headlessBlock)

	_, _ = w.Write([]byte(script))
}

func (s *Server) handleInstallAgentPS1(w http.ResponseWriter, r *http.Request) {
	baseURL := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("server")), "/")
	if baseURL == "" {
		baseURL = requestBaseURL(r)
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$ServerUrl = %s
$FleetToken = %s
$NodeName = %s
if ([string]::IsNullOrWhiteSpace($NodeName)) { $NodeName = $env:COMPUTERNAME }
if ([string]::IsNullOrWhiteSpace($FleetToken)) { throw 'Fleet token is required (?token=...)' }

$InstallDir = Join-Path $env:LOCALAPPDATA 'Fleet'
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$BinPath = Join-Path $InstallDir 'fleet-agent.exe'
$DlUrl = "$ServerUrl/downloads/fleet-agent-windows-amd64.exe"
Write-Host "Downloading fleet-agent from $DlUrl..."
Invoke-WebRequest -Uri $DlUrl -OutFile $BinPath

$Runner = Join-Path $InstallDir 'start-agent.cmd'
@"
@echo off
set FLEET_SERVER=$ServerUrl
set FLEET_TOKEN=$FleetToken
set FLEET_NODE_NAME=$NodeName
"$BinPath"
"@ | Set-Content -Path $Runner -Encoding ASCII

$Action = New-ScheduledTaskAction -Execute $Runner
$Trigger = New-ScheduledTaskTrigger -AtLogOn
Register-ScheduledTask -TaskName 'FleetAgent' -Action $Action -Trigger $Trigger -Force | Out-Null
Start-ScheduledTask -TaskName 'FleetAgent'
Write-Host "Installed and started FleetAgent scheduled task ($BinPath)."
`, psSingleQuote(baseURL), psSingleQuote(token), psSingleQuote(name))

	_, _ = w.Write([]byte(script))
}
