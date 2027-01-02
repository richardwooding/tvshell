#!/bin/sh
# Build a flashable tvshell SD card image: Raspberry Pi OS Lite (64-bit) with
# tvshell installed by install.sh, ready for Raspberry Pi Imager.
#
#   sudo sh image/build-image.sh ./tvshell_0.3.0_linux_arm64.deb 0.3.0 ./out
#
# Run as root on an arm64 Debian or Ubuntu machine (GitHub's ubuntu-24.04-arm
# runners): the new system is set up in a chroot, natively, without QEMU.
# Writes to the output directory:
#   tvshell-<version>-arm64.img.xz   the image
#   tvshell-<version>-imager.json    an Imager repository entry for it
set -eu

DEB="$(realpath "$1")"
VERSION="$2"
OUT="$(realpath "$3")"

# The base image, pinned and checked. To move to a newer Raspberry Pi OS,
# take url and image_download_size... from the "Raspberry Pi OS Lite
# (64-bit)" entry in https://downloads.raspberrypi.com/os_list_imagingutility_v4.json
# and the sha256 from "<url>.sha256".
BASE_URL=https://downloads.raspberrypi.com/raspios_lite_arm64/images/raspios_lite_arm64-2026-12-24/2026-12-24-raspios-trixie-arm64-lite.img.xz
BASE_SHA256=32c714792587ada27dc9fb56fce9fe6f5232705d2321635ee6866078427e8e34
# Room for Chromium, cage and fonts. The root partition grows to fill the
# card on first boot, as on stock Raspberry Pi OS.
GROW=1536M

HERE="$(dirname "$(realpath "$0")")"
[ "$(id -u)" -eq 0 ] || { echo "run as root (sudo)"; exit 1; }
[ "$(uname -m)" = aarch64 ] || { echo "run on an arm64 machine"; exit 1; }

WORK="$(mktemp -d)"
ROOT="$WORK/root"
LOOP=
cleanup() {
  set +e
  for m in boot/firmware dev/pts dev proc sys; do
    mountpoint -q "$ROOT/$m" && umount -l "$ROOT/$m"
  done
  mountpoint -q "$ROOT" && umount -l "$ROOT"
  [ -n "$LOOP" ] && losetup -d "$LOOP"
  rm -rf "$WORK"
}
trap cleanup EXIT

echo "==> Base image"
wget -q -O "$WORK/base.img.xz" "$BASE_URL"
echo "$BASE_SHA256  $WORK/base.img.xz" | sha256sum -c -
IMG="$WORK/tvshell-$VERSION-arm64.img"
xz -dc "$WORK/base.img.xz" >"$IMG"
rm "$WORK/base.img.xz"

echo "==> Grow the root partition by $GROW"
truncate -s "+$GROW" "$IMG"
echo ", +" | sfdisk -q -N 2 "$IMG"
LOOP="$(losetup -P --show -f "$IMG")"
udevadm settle 2>/dev/null || true
e2fsck -fy "${LOOP}p2" >/dev/null || [ $? -le 1 ]
resize2fs "${LOOP}p2"

echo "==> Mount"
mkdir -p "$ROOT"
mount "${LOOP}p2" "$ROOT"
mount "${LOOP}p1" "$ROOT/boot/firmware"
mount --bind /dev "$ROOT/dev"
mount --bind /dev/pts "$ROOT/dev/pts"
mount -t proc proc "$ROOT/proc"
# /sys is left out on purpose: install.sh then finds no TV, so the screen
# mode and sound are chosen on the Pi at boot (kiosk.sh, tvshell-sound).

# Network for apt inside the chroot, without leaving the build machine's
# resolver behind in the image.
RESOLV="$ROOT/etc/resolv.conf"
if [ -e "$RESOLV" ] || [ -L "$RESOLV" ]; then mv "$RESOLV" "$WORK/resolv.conf.orig"; fi
cp -L /etc/resolv.conf "$RESOLV"
# Packages must not start services inside the chroot.
printf '#!/bin/sh\nexit 101\n' >"$ROOT/usr/sbin/policy-rc.d"
chmod 755 "$ROOT/usr/sbin/policy-rc.d"

echo "==> Install tvshell"
cp "$HERE/install.sh" "$ROOT/tmp/tvshell-install.sh"
cp "$DEB" "$ROOT/tmp/tvshell.deb"
chroot "$ROOT" env TVSHELL_IMAGE=1 DEBIAN_FRONTEND=noninteractive \
  sh /tmp/tvshell-install.sh /tmp/tvshell.deb
rm -f "$ROOT/tmp/tvshell-install.sh" "$ROOT/tmp/tvshell.deb" "$ROOT/usr/sbin/policy-rc.d"
rm -f "$RESOLV"
if [ -e "$WORK/resolv.conf.orig" ] || [ -L "$WORK/resolv.conf.orig" ]; then
  mv "$WORK/resolv.conf.orig" "$RESOLV"
fi

echo "==> Check"
chroot "$ROOT" dpkg-query -W -f='    tvshell ${Version}\n' tvshell
chroot "$ROOT" sh -c 'command -v cage chromium >/dev/null' || { echo "cage/chromium missing"; exit 1; }
for unit in tvshelld tvshell-kiosk tvshell-update.path tvshell-sound tvshell-cloud-init-off; do
  [ "$(chroot "$ROOT" systemctl is-enabled "$unit" 2>/dev/null)" = enabled ] ||
    { echo "$unit is not enabled"; exit 1; }
done
[ "$(cat "$ROOT/etc/hostname")" = tvshell ] || { echo "hostname not set"; exit 1; }
[ ! -e "$ROOT/etc/cloud/cloud-init.disabled" ] || { echo "cloud-init must stay on for Imager's settings"; exit 1; }
[ -e "$ROOT/etc/systemd/system/cloud-final.service.wants/tvshell-cloud-init-off.service" ] ||
  { echo "tvshell-cloud-init-off must be wanted by cloud-final"; exit 1; }
[ -e "$ROOT/usr/lib/systemd/system/cloud-final.service.d/tvshell-time.conf" ] ||
  { echo "cloud-final time wait missing"; exit 1; }
# The earliest time the Pi's clock can start at (systemd-timesyncd moves the
# clock up to this file's date at boot): the build, not the base image.
if [ -d "$ROOT/var/lib/systemd/timesync" ]; then
  touch "$ROOT/var/lib/systemd/timesync/clock"
  chroot "$ROOT" chown systemd-timesync:systemd-timesync /var/lib/systemd/timesync/clock 2>/dev/null || true
fi
echo "    cmdline: $(cat "$ROOT/boot/firmware/cmdline.txt")"
df -h "$ROOT" | tail -n1 | awk '{print "    root: " $3 " used, " $4 " free"}'

echo "==> Shrink free space for compression"
fstrim "$ROOT" 2>/dev/null || true
fstrim "$ROOT/boot/firmware" 2>/dev/null || true

for m in boot/firmware dev/pts dev proc; do umount "$ROOT/$m"; done
umount "$ROOT"
e2fsck -fy "${LOOP}p2" >/dev/null || [ $? -le 1 ]
losetup -d "$LOOP"
LOOP=

echo "==> Compress"
mkdir -p "$OUT"
EXTRACT_SIZE="$(stat -c %s "$IMG")"
EXTRACT_SHA256="$(sha256sum "$IMG" | cut -d' ' -f1)"
xz -T0 -6 -c "$IMG" >"$OUT/tvshell-$VERSION-arm64.img.xz"
DOWNLOAD_SIZE="$(stat -c %s "$OUT/tvshell-$VERSION-arm64.img.xz")"

# A Raspberry Pi Imager repository entry. Imager only offers its settings
# (user, Wi-Fi, SSH, Raspberry Pi Connect) for images listed in a repository
# with init_format cloudinit-rpi, not for a file picked with "Use custom".
cat >"$OUT/tvshell-$VERSION-imager.json" <<JSON
{
  "os_list": [
    {
      "name": "tvshell $VERSION",
      "description": "TV home screen for Raspberry Pi: apps, widgets, HDMI-CEC remote and game controllers. Based on Raspberry Pi OS Lite (64-bit).",
      "icon": "https://raw.githubusercontent.com/richardwooding/tvshell/main/docs/images/icon.png",
      "url": "https://github.com/richardwooding/tvshell/releases/download/v$VERSION/tvshell-$VERSION-arm64.img.xz",
      "website": "https://github.com/richardwooding/tvshell",
      "extract_size": $EXTRACT_SIZE,
      "extract_sha256": "$EXTRACT_SHA256",
      "image_download_size": $DOWNLOAD_SIZE,
      "release_date": "$(date -u +%Y-%m-%d)",
      "init_format": "cloudinit-rpi",
      "devices": ["pi4-64bit"],
      "capabilities": ["rpi_connect"]
    }
  ]
}
JSON
ls -l "$OUT"
echo "==> Done"
