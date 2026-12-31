#!/bin/sh
# Turn a fresh Raspberry Pi OS Lite (64-bit, Trixie) into a tvshell box.
#
#   curl -fsSL https://raw.githubusercontent.com/richardwooding/tvshell/main/image/install.sh | sudo sh
#   # or, with a locally built package:
#   sudo sh image/install.sh ./tvshell_0.1.0_arm64.deb
#
# Idempotent: safe to run again after an upgrade.
set -eu

[ "$(id -u)" -eq 0 ] || { echo "run as root (sudo)"; exit 1; }

DEB="${1:-}"
BOOT=/boot/firmware
[ -d "$BOOT" ] || BOOT=/boot

echo "==> Installing packages"
apt-get update
# chromium + Widevine (Netflix, Disney+, Prime Video), cage (kiosk Wayland
# compositor), fonts, wlr-randr (screen mode under cage), and v4l-utils for
# cec-ctl when debugging the remote.
DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
  cage chromium libwidevinecdm0 fonts-noto-core fonts-noto-color-emoji \
  v4l-utils avahi-daemon wlr-randr wget ca-certificates

echo "==> Installing tvshell"
if [ -z "$DEB" ]; then
  ARCH="$(dpkg --print-architecture)"
  URL="$(wget -qO- https://api.github.com/repos/richardwooding/tvshell/releases/latest \
    | grep -o "https://[^\"]*_linux_${ARCH}\.deb" | head -n1)"
  [ -n "$URL" ] || { echo "no release .deb for $ARCH"; exit 1; }
  DEB="/tmp/tvshell.deb"
  wget -qO "$DEB" "$URL"
fi
apt-get install -y "$DEB"

echo "==> Hostname: tvshell (edit at http://tvshell.local/admin/)"
# Building an SD card image (TVSHELL_IMAGE=1) runs this in a chroot: no
# running system to ask, so edit the files.
if [ "${TVSHELL_IMAGE:-}" = 1 ]; then
  echo tvshell >/etc/hostname
  sed -i 's/\braspberrypi\b/tvshell/g' /etc/hosts
elif [ "$(hostname)" = "raspberrypi" ]; then
  hostnamectl set-hostname tvshell
  sed -i 's/\braspberrypi\b/tvshell/g' /etc/hosts
fi

echo "==> Boot tuning"
CONFIG="$BOOT/config.txt"
if ! grep -q "# tvshell" "$CONFIG"; then
  cat >>"$CONFIG" <<'CFG'

# tvshell: fast, quiet boot
[all]
disable_splash=1
boot_delay=0
initial_turbo=30
avoid_warnings=1
dtoverlay=vc4-kms-v3d
CFG
fi
CMDLINE="$BOOT/cmdline.txt"
for opt in quiet loglevel=3 logo.nologo vt.global_cursor_default=0 consoleblank=0; do
  grep -qw "$opt" "$CMDLINE" || sed -i "1 s/\$/ $opt/" "$CMDLINE"
done

# Screen mode. A video= setting already in cmdline.txt is always kept.
# TVSHELL_VIDEO=1360x768M@60 (or 1280x720@60, 1920x1080@60...) forces one.
# Otherwise: many cheap TVs have 1366x768 panels, and the Pi 4 draws that
# width skewed, so use 1360x768 instead (set the TV's picture size to
# "Unscaled"/"Just Scan" for a sharp, uncropped picture).
if ! grep -q "video=HDMI" "$CMDLINE"; then
  for c in /sys/class/drm/card*-HDMI-A-*; do
    [ "$(cat "$c/status" 2>/dev/null)" = connected ] || continue
    name="${c##*/card[0-9]-}"
    mode="${TVSHELL_VIDEO:-}"
    if [ -z "$mode" ] && [ "$(head -n1 "$c/modes")" = 1366x768 ]; then
      mode=1360x768M@60
    fi
    if [ -n "$mode" ]; then
      echo "    $name: video mode $mode"
      sed -i "1 s/\$/ video=$name:$mode/" "$CMDLINE"
    fi
    break
  done
fi

# Sound: send it to the HDMI port the TV is on (also done at every boot by
# tvshell-sound.service, so a fresh image adapts to its TV).
/usr/lib/tvshell/setup.sh sound || true

# Services that cost boot time and are not needed on a TV box. Bluetooth is
# kept: wireless game controllers use it.
for unit in NetworkManager-wait-online.service ModemManager.service \
  apt-daily.timer apt-daily-upgrade.timer man-db.timer e2scrub_reap.service \
  dphys-swapfile.service rpi-eeprom-update.service triggerhappy.service; do
  systemctl mask "$unit" 2>/dev/null || true
done

# cloud-init applies Raspberry Pi Imager's settings on the first boot, then
# only costs ~2 s per boot: tvshell-cloud-init-off.service turns it off
# once that first boot has finished. TVSHELL_KEEP_CLOUD_INIT=1 leaves it on.
if [ "${TVSHELL_KEEP_CLOUD_INIT:-}" = 1 ]; then
  mkdir -p /etc/tvshell && touch /etc/tvshell/keep-cloud-init
fi
/usr/lib/tvshell/setup.sh cloud-init-off || true

if [ "${TVSHELL_IMAGE:-}" = 1 ]; then
  apt-get clean
  rm -rf /var/lib/apt/lists/*
  echo "==> Done (image)."
else
  echo "==> Done. Reboot to start tvshell."
fi
