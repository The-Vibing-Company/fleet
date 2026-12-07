#!/usr/bin/env bash
set -euo pipefail

# Zero-Touch Raspberry Pi 4 & Pi 5 Flasher + Fleet Onboarding
#
# Flashes 64-bit Raspberry Pi OS Lite (arm64 — compatible with both Raspberry Pi 4 & Pi 5)
# onto an SD card, USB drive, or NVMe drive and pre-installs:
#   - /usr/local/bin/fleet-agent (linux/arm64)
#   - /etc/fleet/agent.env (server URL, onboarding token, node name)
#   - Enabled systemd service: fleet-agent.service (with StartLimitIntervalSec=0)
#   - SSH enabled (+ optional userconf.txt password or key-only '*' & authorized_keys)
#   - Optional Wi-Fi NetworkManager connection + rfkill unblock + regulatory domain
#   - Optional first-boot headless desktop package installer (--headless)
#   - Optional Pi 5 PCIe Gen 3 NVMe boost (--pcie-gen3)
#
# Examples:
#   Interactive wizard:
#     sudo ./scripts/flash-rpi-agent.sh
#
#   Non-interactive:
#     sudo ./scripts/flash-rpi-agent.sh \
#       --device /dev/sdX \
#       --server http://homeassistant.local:8080 \
#       --token flt_dev_... \
#       --name rpi5-lab \
#       --model pi5 \
#       --wifi-ssid "MyWiFi" --wifi-pass "MyPassword" --wifi-country US \
#       --ssh-user pi --ssh-pass "changeme" --headless

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

DEVICE=""
SERVER_URL=""
FLEET_TOKEN=""
NODE_NAME="rpi-fleet"
PI_MODEL="auto"
WIFI_SSID=""
WIFI_PASS=""
WIFI_COUNTRY="US"
SSH_USER="admin"
SSH_PASS="password"
SSH_PASS_SET=0
SSH_PUBKEY=""
IMAGE_PATH=""
HEADLESS=0
PCIE_GEN3=0
INTERACTIVE=0
AUTO_YES=0
DRY_RUN=0

REAL_USER="${SUDO_USER:-${USER:-}}"
if [ -n "$REAL_USER" ] && command -v getent >/dev/null 2>&1; then
  REAL_HOME="$(getent passwd "$REAL_USER" 2>/dev/null | cut -d: -f6 || true)"
else
  REAL_HOME="$HOME"
fi
REAL_HOME="${REAL_HOME:-$HOME}"

expand_path() {
  case "$1" in
    "~"/*) printf '%s/%s\n' "$REAL_HOME" "${1#~/}" ;;
    "~")   printf '%s\n' "$REAL_HOME" ;;
    *)     printf '%s\n' "$1" ;;
  esac
}

RASPIOS_URL="https://downloads.raspberrypi.com/raspios_lite_arm64_latest"
CACHE_DIR="${REAL_HOME}/.cache/fleet"

usage() {
  cat <<EOF
Usage: sudo $0 [options]
       sudo $0 --device /dev/sdX --server URL --token TOKEN [options]

Run with no arguments in a terminal (or pass --interactive) to launch the guided wizard.
Works with both Raspberry Pi 4 and Raspberry Pi 5 (SD card, USB, or NVMe).

Required (unless using --interactive):
  --device PATH         Target block device (e.g. /dev/sdb, /dev/mmcblk0, /dev/nvme1n1)
  --server URL          Fleet central server URL (e.g. http://homeassistant.local:8080)
  --token TOKEN         Fleet device or admin API token (flt_dev_... or flt_adm_...)

Optional:
  --name NAME           Hostname & Fleet node name (default: rpi-fleet)
  --model MODEL         Target board: auto, pi4, or pi5 (default: auto)
  --wifi-ssid SSID      Pre-configure Wi-Fi SSID (NetworkManager; leave pass empty for open Wi-Fi)
  --wifi-pass PASS      Pre-configure Wi-Fi WPA-PSK password
  --wifi-country CODE   2-letter regulatory country code (default: US)
  --ssh-user USER       Initial Raspberry Pi OS username (default: admin)
  --ssh-pass PASS       Initial password (default: password; auto-disabled when --ssh-pubkey is set unless specified)
  --ssh-pubkey PATH     Path to SSH public key to authorize on first boot (enables key-only SSH)
  --headless            Auto-install Xvnc + XFCE desktop (Openbox backup) on first boot
  --pcie-gen3           Enable dtparam=pciex1_gen=3 under [pi5] in config.txt (Pi 5 NVMe)
  --image PATH          Use a local .img or .img.xz instead of downloading RPi OS Lite arm64
  --interactive         Run guided interactive setup wizard
  --yes                 Skip interactive confirmation prompt
  --dry-run             Validate arguments and arm64 agent binary without touching disks
EOF
}

if [ $# -eq 0 ] && [ -t 0 ]; then
  INTERACTIVE=1
fi

while [ $# -gt 0 ]; do
  case "$1" in
    --device) DEVICE="$2"; shift 2 ;;
    --server) SERVER_URL="${2%/}"; shift 2 ;;
    --token) FLEET_TOKEN="$2"; shift 2 ;;
    --name) NODE_NAME="$2"; shift 2 ;;
    --model) PI_MODEL="$2"; shift 2 ;;
    --wifi-ssid) WIFI_SSID="$2"; shift 2 ;;
    --wifi-pass) WIFI_PASS="$2"; shift 2 ;;
    --wifi-country) WIFI_COUNTRY="$(printf '%s' "$2" | tr '[:lower:]' '[:upper:]')"; shift 2 ;;
    --ssh-user) SSH_USER="$2"; shift 2 ;;
    --ssh-pass) SSH_PASS="$2"; SSH_PASS_SET=1; shift 2 ;;
    --ssh-pubkey) SSH_PUBKEY="$(expand_path "$2")"; shift 2 ;;
    --image) IMAGE_PATH="$2"; shift 2 ;;
    --headless) HEADLESS=1; shift ;;
    --pcie-gen3) PCIE_GEN3=1; shift ;;
    --interactive) INTERACTIVE=1; shift ;;
    --yes) AUTO_YES=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown flag: $1" >&2; usage; exit 1 ;;
  esac
done

case "$PI_MODEL" in
  auto|pi4|pi5) ;;
  *) echo "Error: --model must be auto, pi4, or pi5 (got: $PI_MODEL)" >&2; exit 1 ;;
esac

# Guided interactive wizard
if [ "$INTERACTIVE" -eq 1 ]; then
  echo "================================================================"
  echo "  Fleet Zero-Touch Raspberry Pi 4 & Pi 5 Flasher"
  echo "================================================================"
  echo ""
  echo "Available disks (avoid your main OS disk!):"
  lsblk -d -o NAME,SIZE,TRAN,RM,MODEL | sed 's/^/  /'
  echo ""
  read -r -p "Target device path (e.g. /dev/sdb or /dev/mmcblk0) [${DEVICE}]: " in_dev
  DEVICE="${in_dev:-$DEVICE}"

  default_srv="${SERVER_URL:-http://homeassistant.local:8080}"
  read -r -p "Fleet Server URL [${default_srv}]: " in_srv
  SERVER_URL="${in_srv:-$default_srv}"
  SERVER_URL="${SERVER_URL%/}"

  read -r -p "Fleet Device Token (flt_dev_...) [${FLEET_TOKEN}]: " in_tok
  FLEET_TOKEN="${in_tok:-$FLEET_TOKEN}"

  read -r -p "Pi Node Name / Hostname [${NODE_NAME}]: " in_name
  NODE_NAME="${in_name:-$NODE_NAME}"

  read -r -p "Pi Model (auto / pi4 / pi5) [${PI_MODEL}]: " in_model
  PI_MODEL="${in_model:-$PI_MODEL}"

  read -r -p "Wi-Fi SSID (leave blank for Ethernet) [${WIFI_SSID}]: " in_ssid
  WIFI_SSID="${in_ssid:-$WIFI_SSID}"
  if [ -n "$WIFI_SSID" ]; then
    read -r -s -p "Wi-Fi Password (leave blank for open network): " in_wpass
    echo ""
    WIFI_PASS="${in_wpass:-$WIFI_PASS}"
    read -r -p "Wi-Fi Country Code [${WIFI_COUNTRY}]: " in_wcc
    WIFI_COUNTRY="$(printf '%s' "${in_wcc:-$WIFI_COUNTRY}" | tr '[:lower:]' '[:upper:]')"
  fi

  read -r -p "SSH Username [${SSH_USER}]: " in_suser
  SSH_USER="${in_suser:-$SSH_USER}"

  default_pubkey="$SSH_PUBKEY"
  if [ -z "$default_pubkey" ]; then
    for cand in "${REAL_HOME}/.ssh/id_ed25519.pub" "${REAL_HOME}/.ssh/id_rsa.pub"; do
      if [ -f "$cand" ]; then
        default_pubkey="$cand"
        break
      fi
    done
  fi
  read -r -p "SSH Public Key Path (recommended for key-only SSH) [${default_pubkey:-none}]: " in_skey
  if [ -n "$in_skey" ]; then
    if [ "$in_skey" = "none" ]; then
      SSH_PUBKEY=""
    else
      SSH_PUBKEY="$(expand_path "$in_skey")"
    fi
  else
    SSH_PUBKEY="$default_pubkey"
  fi

  if [ -n "$SSH_PUBKEY" ]; then
    [ "$SSH_PASS_SET" -eq 0 ] && SSH_PASS=""
    read -r -s -p "Optional fallback SSH password (leave blank for key-only SSH): " in_spass
    echo ""
    if [ -n "$in_spass" ]; then
      SSH_PASS="$in_spass"
    fi
  else
    read -r -s -p "SSH Password (Enter for '${SSH_PASS}'): " in_spass
    echo ""
    SSH_PASS="${in_spass:-$SSH_PASS}"
  fi

  read -r -p "Install Headless Desktop (Xvnc + XFCE, Openbox backup) on first boot? [y/N]: " in_hl
  case "${in_hl:-n}" in [yY]*) HEADLESS=1 ;; esac

  if [ "$PI_MODEL" = "pi5" ] || [ "$PI_MODEL" = "auto" ]; then
    read -r -p "Enable Pi 5 NVMe PCIe Gen 3 speed boost? [y/N]: " in_gen3
    case "${in_gen3:-n}" in [yY]*) PCIE_GEN3=1 ;; esac
  fi

  echo ""
  echo "Equivalent command:"
  echo "  sudo $0 --device ${DEVICE} --server ${SERVER_URL} --token <TOKEN> --name ${NODE_NAME} --model ${PI_MODEL}$([ -n "$WIFI_SSID" ] && echo " --wifi-ssid \"${WIFI_SSID}\" --wifi-country ${WIFI_COUNTRY}")$([ "$HEADLESS" -eq 1 ] && echo " --headless")$([ "$PCIE_GEN3" -eq 1 ] && echo " --pcie-gen3")"
  echo ""
fi

if [ -n "$SSH_PUBKEY" ]; then
  SSH_PUBKEY="$(expand_path "$SSH_PUBKEY")"
  if [ ! -f "$SSH_PUBKEY" ]; then
    echo "Error: SSH public key file not found: ${SSH_PUBKEY}" >&2
    exit 1
  fi
  if [ "$SSH_PASS_SET" -eq 0 ]; then
    SSH_PASS=""
  fi
fi

if [ -z "$SERVER_URL" ] || [ -z "$FLEET_TOKEN" ]; then
  echo "Error: --server and --token are required." >&2
  usage
  exit 1
fi
if [ "$DRY_RUN" -eq 0 ] && [ -z "$DEVICE" ]; then
  echo "Error: --device is required (e.g. /dev/sdb, /dev/mmcblk0, or /dev/nvme1n1)." >&2
  usage
  exit 1
fi

is_elf_arm64() {
  local bin="$1"
  [ -f "$bin" ] || return 1
  # Check ELF magic (7f 45 4c 46), 64-bit class (02), little-endian (01), and e_machine AArch64 (b7 00 at offset 18)
  local hdr
  hdr="$(od -An -tx1 -N20 "$bin" 2>/dev/null | tr -s ' \n' ' ' | sed 's/^ //; s/ $//')"
  local magic class endian mach_lo mach_hi
  magic="$(printf '%s' "$hdr" | awk '{print $1$2$3$4}')"
  class="$(printf '%s' "$hdr" | awk '{print $5}')"
  endian="$(printf '%s' "$hdr" | awk '{print $6}')"
  mach_lo="$(printf '%s' "$hdr" | awk '{print $19}')"
  mach_hi="$(printf '%s' "$hdr" | awk '{print $20}')"
  [ "$magic" = "7f454c46" ] && [ "$class" = "02" ] && [ "$endian" = "01" ] && [ "$mach_lo" = "b7" ] && [ "$mach_hi" = "00" ]
}

# Locate, download, or build fleet-agent-linux-arm64 (works on both Pi 4 & Pi 5 64-bit OS)
AGENT_BIN=""
CANDIDATES=(
  "${REPO_ROOT}/data/downloads/fleet-agent-linux-arm64"
  "${REPO_ROOT}/fleet-addon/bins/downloads/fleet-agent-linux-arm64"
  "${CACHE_DIR}/fleet-agent-linux-arm64"
)
for cand in "${CANDIDATES[@]}"; do
  if [ -f "$cand" ] && is_elf_arm64 "$cand"; then
    AGENT_BIN="$cand"
    chmod +x "$AGENT_BIN" 2>/dev/null || true
    break
  fi
done

if [ -z "$AGENT_BIN" ]; then
  DL_BIN="${CACHE_DIR}/fleet-agent-linux-arm64"
  if command -v curl >/dev/null 2>&1; then
    mkdir -p "$CACHE_DIR"
    echo "==> Downloading fleet-agent-linux-arm64 from ${SERVER_URL}/downloads/fleet-agent-linux-arm64..."
    if curl -fsSL "${SERVER_URL}/downloads/fleet-agent-linux-arm64" -o "${DL_BIN}.tmp" 2>/dev/null && is_elf_arm64 "${DL_BIN}.tmp"; then
      chmod +x "${DL_BIN}.tmp"
      mv "${DL_BIN}.tmp" "$DL_BIN"
      AGENT_BIN="$DL_BIN"
    else
      rm -f "${DL_BIN}.tmp"
    fi
  fi
fi

if [ -z "$AGENT_BIN" ] && command -v go >/dev/null 2>&1 && [ -f "${REPO_ROOT}/go.mod" ]; then
  echo "==> Building fleet-agent-linux-arm64..."
  mkdir -p "${REPO_ROOT}/data/downloads"
  AGENT_BIN="${REPO_ROOT}/data/downloads/fleet-agent-linux-arm64"
  (cd "$REPO_ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o "$AGENT_BIN" ./cmd/fleet-agent)
fi

if [ -z "$AGENT_BIN" ] || ! is_elf_arm64 "$AGENT_BIN"; then
  echo "Error: valid AArch64 fleet-agent-linux-arm64 binary not found." >&2
  echo "Run 'make build-agents' inside the repo or verify ${SERVER_URL}/downloads/fleet-agent-linux-arm64 is reachable." >&2
  exit 1
fi

if [ "$DRY_RUN" -eq 1 ]; then
  echo "==> [DRY RUN] Configuration valid:"
  echo "    Device       : ${DEVICE:-<none>}"
  echo "    Pi Model     : ${PI_MODEL} (64-bit arm64 OS supports Pi 4 & Pi 5)"
  echo "    Agent Binary : ${AGENT_BIN} ($(du -h "$AGENT_BIN" | awk '{print $1}'), verified ELF AArch64)"
  echo "    Fleet Server : ${SERVER_URL}"
  echo "    Node Name    : ${NODE_NAME}"
  echo "    Wi-Fi SSID   : ${WIFI_SSID:-<ethernet>} (country: ${WIFI_COUNTRY})"
  echo "    SSH User     : ${SSH_USER} (pass=$([ -n "$SSH_PASS" ] && echo "set$([ "$SSH_PASS" = "password" ] && echo " [default: password]")" || echo "disabled (key-only)"), key=$([ -n "$SSH_PUBKEY" ] && echo "set (${SSH_PUBKEY})" || echo "none"))"
  echo "    Headless     : ${HEADLESS}"
  echo "    PCIe Gen 3   : ${PCIE_GEN3}"
  exit 0
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "Error: Please run with sudo to flash and mount target partitions." >&2
  exit 1
fi

if [ ! -b "$DEVICE" ]; then
  echo "Error: ${DEVICE} is not a block device." >&2
  exit 1
fi

# Resolve physical top-level disk for a device node (handles NVMe, LVM, LUKS, btrfs subvols)
resolve_root_disks() {
  local mp src clean_src cur parent
  for mp in / /boot /boot/firmware /home /var; do
    src="$(findmnt -no SOURCE "$mp" 2>/dev/null || true)"
    clean_src="${src%%\[*}"
    [ -b "$clean_src" ] || continue
    cur="$clean_src"
    while [ -n "$cur" ]; do
      printf '%s\n' "$(readlink -f "$cur" 2>/dev/null || echo "$cur")"
      parent="$(lsblk -no PKNAME "$cur" 2>/dev/null | head -n1 || true)"
      if [ -n "$parent" ] && [ -b "/dev/${parent}" ]; then
        cur="/dev/${parent}"
      else
        break
      fi
    done
  done
}

TARGET_REAL="$(readlink -f "$DEVICE" 2>/dev/null || echo "$DEVICE")"
if resolve_root_disks | grep -Fxq "$TARGET_REAL"; then
  echo "ABORT: ${DEVICE} hosts an active OS mount (/, /boot, /home, or /var)!" >&2
  exit 1
fi

# Also refuse if any child partition on DEVICE is currently mounted on critical paths
if lsblk -lnpo MOUNTPOINT "$DEVICE" 2>/dev/null | grep -Eq '^/(|boot|boot/firmware|home|var)$'; then
  echo "ABORT: A partition on ${DEVICE} is mounted on a critical system path!" >&2
  exit 1
fi

echo "==> Target block device:"
lsblk -o NAME,SIZE,TYPE,TRAN,RM,MODEL,MOUNTPOINT "$DEVICE" || true
echo ""
echo "ALL DATA ON ${DEVICE} WILL BE ERASED."
echo "Fleet onboarding: server=${SERVER_URL}, name=${NODE_NAME}, model=${PI_MODEL}, headless=${HEADLESS}, pcie_gen3=${PCIE_GEN3}"
if [ "$AUTO_YES" -ne 1 ]; then
  read -r -p "Type YES to continue: " CONFIRM
  if [ "$CONFIRM" != "YES" ]; then
    echo "Aborted."
    exit 1
  fi
fi

# Unmount any currently mounted partitions on DEVICE
for part in $(lsblk -lnpo NAME "$DEVICE" | tail -n +2); do
  umount "$part" 2>/dev/null || true
done

# Acquire Raspberry Pi OS Lite (64-bit arm64 — boots on both Pi 4 and Pi 5)
if [ -z "$IMAGE_PATH" ]; then
  mkdir -p "$CACHE_DIR"
  IMAGE_PATH="${CACHE_DIR}/raspios-lite-arm64.img.xz"
  if [ ! -f "$IMAGE_PATH" ]; then
    echo "==> Downloading Raspberry Pi OS Lite (64-bit, Pi 4 & Pi 5) to ${IMAGE_PATH}..."
    curl -fL --progress-bar "$RASPIOS_URL" -o "${IMAGE_PATH}.tmp"
    mv "${IMAGE_PATH}.tmp" "$IMAGE_PATH"
  else
    echo "==> Using cached Raspberry Pi OS image: ${IMAGE_PATH}"
  fi
fi

echo "==> Flashing ${IMAGE_PATH} -> ${DEVICE}..."
case "$IMAGE_PATH" in
  *.xz)
    xz -dc "$IMAGE_PATH" | dd of="$DEVICE" bs=4M conv=fsync status=progress
    ;;
  *.img)
    dd if="$IMAGE_PATH" of="$DEVICE" bs=4M conv=fsync status=progress
    ;;
  *)
    echo "Error: Unsupported image extension (expected .img or .img.xz): ${IMAGE_PATH}" >&2
    exit 1
    ;;
esac
sync

echo "==> Refreshing partition table..."
partprobe "$DEVICE" 2>/dev/null || blockdev --rereadpt "$DEVICE" 2>/dev/null || true
udevadm settle 2>/dev/null || true
sleep 2

if [ -b "${DEVICE}p1" ] && [ -b "${DEVICE}p2" ]; then
  BOOT_PART="${DEVICE}p1"
  ROOT_PART="${DEVICE}p2"
elif [ -b "${DEVICE}1" ] && [ -b "${DEVICE}2" ]; then
  BOOT_PART="${DEVICE}1"
  ROOT_PART="${DEVICE}2"
else
  echo "Error: Could not find boot/root partitions on ${DEVICE}." >&2
  exit 1
fi

MNT_BASE="$(mktemp -d /tmp/fleet-rpi-mnt.XXXXXX)"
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

echo "==> Pre-installing fleet-agent (linux/arm64) and onboarding credentials..."
install -m 0755 "$AGENT_BIN" "${ROOT_MNT}/usr/local/bin/fleet-agent"
mkdir -p "${ROOT_MNT}/etc/fleet"
cat > "${ROOT_MNT}/etc/fleet/agent.env" <<EOF
FLEET_SERVER=${SERVER_URL}
FLEET_TOKEN=${FLEET_TOKEN}
FLEET_NODE_NAME=${NODE_NAME}
EOF
chmod 0600 "${ROOT_MNT}/etc/fleet/agent.env"

cat > "${ROOT_MNT}/etc/systemd/system/fleet-agent.service" <<'EOF'
[Unit]
Description=Fleet Remote Machine Daemon
After=network-online.target avahi-daemon.service
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
EnvironmentFile=/etc/fleet/agent.env
ExecStart=/usr/local/bin/fleet-agent
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
mkdir -p "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants"
ln -sf /etc/systemd/system/fleet-agent.service "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants/fleet-agent.service"

echo "==> Configuring hostname (${NODE_NAME}) and SSH..."
printf '%s\n' "$NODE_NAME" > "${ROOT_MNT}/etc/hostname"
if grep -q "127.0.1.1" "${ROOT_MNT}/etc/hosts"; then
  sed -i "s/^127\.0\.1\.1.*/127.0.1.1\t${NODE_NAME}/" "${ROOT_MNT}/etc/hosts"
else
  printf '127.0.1.1\t%s\n' "$NODE_NAME" >> "${ROOT_MNT}/etc/hosts"
fi

touch "${BOOT_MNT}/ssh"

if [ -n "$SSH_PASS" ]; then
  HASH=""
  if command -v openssl >/dev/null 2>&1; then
    HASH="$(openssl passwd -6 "$SSH_PASS")"
  elif command -v python3 >/dev/null 2>&1; then
    HASH="$(SSH_PASS_ENV="$SSH_PASS" python3 -c 'import crypt, os; print(crypt.crypt(os.environ["SSH_PASS_ENV"], crypt.mksalt(crypt.METHOD_SHA512)))')"
  fi
  if [ -n "$HASH" ]; then
    printf '%s:%s\n' "$SSH_USER" "$HASH" > "${BOOT_MNT}/userconf.txt"
    echo "    Configured userconf.txt for user '${SSH_USER}' (password auth)."
  else
    echo "Warning: neither openssl nor python3 available; skipping userconf.txt generation." >&2
  fi
elif [ -n "$SSH_PUBKEY" ]; then
  # Pre-create user with locked password and disable SSH password auth (key-only SSH)
  printf '%s:*\n' "$SSH_USER" > "${BOOT_MNT}/userconf.txt"
  mkdir -p "${ROOT_MNT}/etc/ssh/sshd_config.d"
  cat > "${ROOT_MNT}/etc/ssh/sshd_config.d/99-fleet-keyonly.conf" <<'EOF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
EOF
  echo "    Configured userconf.txt & sshd for user '${SSH_USER}' (key-only SSH, passwords disabled)."
else
  echo "    Note: neither --ssh-pass nor --ssh-pubkey set; fleet-agent still connects automatically."
fi

if [ -n "$SSH_PUBKEY" ] && [ -f "$SSH_PUBKEY" ]; then
  PUBKEY_CONTENT="$(cat "$SSH_PUBKEY")"
  mkdir -p "${ROOT_MNT}/etc/fleet"
  printf '%s\n' "$PUBKEY_CONTENT" > "${ROOT_MNT}/etc/fleet/authorized_keys"
  cat > "${ROOT_MNT}/etc/systemd/system/fleet-ssh-key-setup.service" <<EOF
[Unit]
Description=Install pre-seeded SSH public key
After=userconfig.service
ConditionPathExists=/etc/fleet/authorized_keys

[Service]
Type=oneshot
ExecStart=/bin/sh -c 'mkdir -p /home/${SSH_USER}/.ssh && cat /etc/fleet/authorized_keys >> /home/${SSH_USER}/.ssh/authorized_keys && chmod 700 /home/${SSH_USER}/.ssh && chmod 600 /home/${SSH_USER}/.ssh/authorized_keys && chown -R ${SSH_USER}:${SSH_USER} /home/${SSH_USER}/.ssh && rm -f /etc/fleet/authorized_keys'

[Install]
WantedBy=multi-user.target
EOF
  ln -sf /etc/systemd/system/fleet-ssh-key-setup.service "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants/fleet-ssh-key-setup.service"
fi

if [ -n "$WIFI_SSID" ]; then
  echo "==> Pre-configuring Wi-Fi (${WIFI_SSID}, country=${WIFI_COUNTRY})..."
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

  # Unblock Wi-Fi rfkill before NetworkManager starts so Bookworm/Trixie Pi 4 & Pi 5 connect headlessly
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
  ln -sf /etc/systemd/system/fleet-wifi-unblock.service "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants/fleet-wifi-unblock.service"

  if [ -f "${BOOT_MNT}/cmdline.txt" ]; then
    sed -i 's/\r$//' "${BOOT_MNT}/cmdline.txt"
    if ! grep -q "cfg80211.ieee80211_regdom=" "${BOOT_MNT}/cmdline.txt"; then
      sed -i "s|$| cfg80211.ieee80211_regdom=${WIFI_COUNTRY}|" "${BOOT_MNT}/cmdline.txt"
    fi
  fi
fi

if [ "$PCIE_GEN3" -eq 1 ] && [ -f "${BOOT_MNT}/config.txt" ]; then
  echo "==> Enabling Pi 5 PCIe Gen 3 (NVMe) in bootfs/config.txt..."
  if ! grep -q "dtparam=pciex1_gen=3" "${BOOT_MNT}/config.txt"; then
    {
      echo ""
      echo "[pi5]"
      echo "dtparam=pciex1_gen=3"
    } >> "${BOOT_MNT}/config.txt"
  fi
fi

if [ "$HEADLESS" -eq 1 ]; then
  echo "==> Adding first-boot headless virtual display installer (Xvnc + XFCE, Openbox backup)..."
  cat > "${ROOT_MNT}/etc/systemd/system/fleet-headless-setup.service" <<'EOF'
[Unit]
Description=Fleet First-Boot Headless Desktop Setup
After=network-online.target
Wants=network-online.target
ConditionPathExists=!/var/lib/fleet/.headless-installed

[Service]
Type=oneshot
ExecStart=/bin/sh -c 'mkdir -p /var/lib/fleet && DEBIAN_FRONTEND=noninteractive apt-get update -qq && (DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tigervnc-standalone-server xfce4 dbus-x11 openbox xterm || DEBIAN_FRONTEND=noninteractive apt-get install -y -qq xvfb x11vnc xfce4 dbus-x11 openbox xterm || DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tigervnc-standalone-server openbox xterm) && touch /var/lib/fleet/.headless-installed'

[Install]
WantedBy=multi-user.target
EOF
  ln -sf /etc/systemd/system/fleet-headless-setup.service "${ROOT_MNT}/etc/systemd/system/multi-user.target.wants/fleet-headless-setup.service"
fi

sync
echo ""
echo "================================================================"
echo "  Drive Ready for Raspberry Pi 4 & Pi 5!"
echo "================================================================"
echo "  Node Name    : ${NODE_NAME}"
echo "  Target Model : ${PI_MODEL} (arm64)"
echo "  Fleet Server : ${SERVER_URL}"
echo "  SSH Enabled  : yes (user: ${SSH_USER}$([ -n "$SSH_PASS" ] && ([ "$SSH_PASS" = "password" ] && echo ", default pass: password — change after login!" || echo ", password auth") || echo ", key-only auth — passwords disabled"))"
echo "  Wi-Fi        : $([ -n "$WIFI_SSID" ] && echo "${WIFI_SSID} (${WIFI_COUNTRY})" || echo "Ethernet / DHCP")"
echo "  Headless VNC : $([ "$HEADLESS" -eq 1 ] && echo "auto-install XFCE (Openbox backup) on first boot" || echo "off (pass --headless to enable)")"
echo "  Pi 5 PCIe G3 : $([ "$PCIE_GEN3" -eq 1 ] && echo "enabled" || echo "default")"
echo ""
echo "  Insert the drive into your Raspberry Pi 4 or Pi 5 and power on."
echo "  It will automatically connect to Fleet within ~30-60 seconds."
echo "================================================================"
