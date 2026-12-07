#!/usr/bin/env bash
set -euo pipefail

OPTIONS_FILE="/data/options.json"
mkdir -p /data/downloads

# Sync cross-platform fleet-agent binaries and flasher script into /data/downloads
# so remote machines can install via: curl -fsSL "http://<ha-ip>:8080/install-agent.sh?token=..." | sh
if [ -d /opt/fleet/downloads ]; then
  cp -f /opt/fleet/downloads/* /data/downloads/ 2>/dev/null || true
fi

BOOTSTRAP_TOKEN=""
ALLOWED_ORIGINS=""
PUBLIC_URL=""
if [ -f "$OPTIONS_FILE" ]; then
  BOOTSTRAP_TOKEN="$(jq -r '.bootstrap_token // empty' "$OPTIONS_FILE")"
  ALLOWED_ORIGINS="$(jq -r '.allowed_origins // empty' "$OPTIONS_FILE")"
  PUBLIC_URL="$(jq -r '.public_url // empty' "$OPTIONS_FILE")"
fi

if [ -z "$PUBLIC_URL" ]; then
  PUBLIC_URL="http://homeassistant.local:8080"
fi

# Persist a generated admin token in /data/admin.token if none was configured
if [ -z "$BOOTSTRAP_TOKEN" ]; then
  if [ -f /data/admin.token ]; then
    BOOTSTRAP_TOKEN="$(cat /data/admin.token)"
  else
    BOOTSTRAP_TOKEN="flt_adm_$(od -An -tx1 -N16 /dev/urandom | tr -d ' \n')"
    printf '%s\n' "$BOOTSTRAP_TOKEN" > /data/admin.token
    chmod 600 /data/admin.token
  fi
fi

export FLEET_ADDR="0.0.0.0:8080"
export FLEET_INGRESS_ADDR="0.0.0.0:8099"
export FLEET_INGRESS_TRUSTED_IP="172.30.32.2"
export FLEET_PUBLIC_URL="$PUBLIC_URL"
export FLEET_DATA_DIR="/data"
export FLEET_BOOTSTRAP_TOKEN="$BOOTSTRAP_TOKEN"
export FLEET_ALLOWED_ORIGINS="$ALLOWED_ORIGINS"

echo "================================================================"
echo "  Fleet Central Server — Home Assistant OS Add-on"
echo "================================================================"
echo "  Sidebar Ingress : enabled (no token needed inside Home Assistant)"
echo "  Direct Web/API  : ${FLEET_ADDR} (public URL: ${FLEET_PUBLIC_URL})"
echo "  Admin API Token : ${BOOTSTRAP_TOKEN}"
echo "  (Use the Admin API Token for direct port 8080 login or MCP)"
echo "================================================================"
exec /usr/local/bin/fleetd
