#!/usr/bin/env bash
set -euo pipefail

# Installs headless virtual X11 + VNC dependencies for monitorless Linux machines.
SUDO=""
if [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then
  SUDO="sudo"
fi

if command -v apt-get >/dev/null 2>&1; then
  $SUDO env DEBIAN_FRONTEND=noninteractive apt-get update -qq
  $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tigervnc-standalone-server xfce4 dbus-x11 openbox xterm || $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq xvfb x11vnc xfce4 dbus-x11 openbox xterm || $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tigervnc-standalone-server openbox xterm
elif command -v pacman >/dev/null 2>&1; then
  $SUDO pacman -Sy --noconfirm tigervnc openbox xterm
elif command -v dnf >/dev/null 2>&1; then
  $SUDO dnf install -y tigervnc-server openbox xterm
elif command -v apk >/dev/null 2>&1; then
  $SUDO apk add xvfb x11vnc openbox xterm
else
  echo "Unsupported package manager. Install Xvnc (tigervnc) or Xvfb + x11vnc + openbox." >&2
  exit 1
fi
echo "Headless display dependencies installed."
