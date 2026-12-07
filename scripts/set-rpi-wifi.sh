#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 2 ] || [ $# -gt 4 ]; then
  echo "Usage: sudo $0 <device e.g. /dev/sda> <wifi-ssid> [wifi-pass] [country=US]" >&2
  exit 1
fi

DEVICE="$1"
WIFI_SSID="$2"
WIFI_PASS="${3:-}"
WIFI_COUNTRY="$(printf '%s' "${4:-US}" | tr '[:lower:]' '[:upper:]')"

if [ "$(id -u)" -ne 0 ]; then
  echo "Error: run with sudo." >&2
  exit 1
fi

if [ ! -b "$DEVICE" ]; then
  echo "Error: ${DEVICE} is not a block device." >&2
  exit 1
fi

if [ -b "${DEVICE}p1" ] && [ -b "${DEVICE}p2" ]; then
  BOOT_PART="${DEVICE}p1"
  ROOT_PART="${DEVICE}p2"
elif [ -b "${DEVICE}1" ] && [ -b "${DEVICE}2" ]; then
  BOOT_PART="${DEVICE}1"
  ROOT_PART="${DEVICE}2"
else
  echo "Error: could not find boot/root partitions on ${DEVICE}." >&2
  exit 1
fi

# Unmount if already mounted (e.g. /mnt/pi-boot or automounter)
umount "$BOOT_PART" 2>/dev/null || true
umount "$ROOT_PART" 2>/dev/null || true

MNT_BASE="$(mktemp -d /tmp/fleet-wifi-mnt.XXXXXX)"
BOOT_MNT="${MNT_BASE}/bootfs"
ROOT_MNT="${MNT_BASE}/rootfs"
mkdir -p "$BOOT_MNT" "$ROOT_MNT"

cleanup() {
  sync || true
  umount "$BOOT_MNT" 2>/dev/null || true
  umount "$ROOT_MNT" 2>/dev/null || true
  rmdir "$BOOT_MNT" "$ROOT_MNT" "$MNT_BASE" 2>/dev/null || true
}
trap cleanup EXIT

mount "$BOOT_PART" "$BOOT_MNT"
mount "$ROOT_PART" "$ROOT_MNT"

NM_DIR="${ROOT_MNT}/etc/NetworkManager/system-connections"
mkdir -p "$NM_DIR"
CONN_UUID="$(cat /proc/sys/kernel/random/uuid)"

{
  cat <<EOF
[connection]
id=fleet-wifi
uuid=${CONN_UUID}
type=wifi
autoconnect=true
permissions=

[wifi]
mode=infrastructure
ssid=${WIFI_SSID}
EOF
  if [ -n "$WIFI_PASS" ]; then
    cat <<EOF

[wifi-security]
key-mgmt=wpa-psk
psk=${WIFI_PASS}
EOF
  fi
  cat <<EOF

[ipv4]
method=auto

[ipv6]
method=auto
EOF
} > "${NM_DIR}/fleet-wifi.nmconnection"
chmod 0600 "${NM_DIR}/fleet-wifi.nmconnection"

cat > "${ROOT_MNT}/etc/systemd/system/fleet-wifi-unblock.service" <<'EOF'
[Unit]
Description=Unblock Wi-Fi rfkill for headless onboarding
Before=NetworkManager.service
DefaultDependencies=no

[Service]
Type=oneshot
ExecStart=/bin/sh -c 'command -v rfkill >/dev/null 2>&1 && rfkill unblock wifi || true'

[Install]
WantedBy=multi-user.target
EOF
mkdir -p "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants"
ln -sf /etc/systemd/system/fleet-wifi-unblock.service "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants/fleet-wifi-unblock.service"

if [ -f "${BOOT_MNT}/cmdline.txt" ]; then
  sed -i 's/\r$//' "${BOOT_MNT}/cmdline.txt"
  if ! grep -q "cfg80211.ieee80211_regdom=" "${BOOT_MNT}/cmdline.txt"; then
    sed -i "s|$| cfg80211.ieee80211_regdom=${WIFI_COUNTRY}|" "${BOOT_MNT}/cmdline.txt"
  fi
fi

echo "==> Wi-Fi configured: SSID='${WIFI_SSID}', country=${WIFI_COUNTRY}"
echo "==> Fleet agent config on SD card:"
cat "${ROOT_MNT}/etc/fleet/agent.env"
sync
echo "==> Done! Safe to eject SD card and boot your Raspberry Pi."
