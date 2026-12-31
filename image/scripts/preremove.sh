#!/bin/sh
set -e
# dpkg also runs this before an upgrade ("upgrade"); rpm passes 1 then.
# Only a real removal stops the TV services; an upgrade restarts them in
# postinstall.
case "$1" in
  upgrade | failed-upgrade | 1) exit 0 ;;
esac
if [ -d /run/systemd/system ]; then
  systemctl disable --now tvshell-update.path tvshell-kiosk.service tvshelld.service \
    tvshell-sound.service tvshell-cloud-init-off.service 2>/dev/null || true
  systemctl enable getty@tty1.service 2>/dev/null || true
fi
# Symlinks made by postinstall (the package removes the files it installed).
find /usr/share/icons/tvshell-hidden/cursors -type l -delete 2>/dev/null || true
