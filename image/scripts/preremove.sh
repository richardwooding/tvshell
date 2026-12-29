#!/bin/sh
set -e
if [ -d /run/systemd/system ]; then
  systemctl disable --now tvshell-kiosk.service tvshelld.service 2>/dev/null || true
  systemctl enable getty@tty1.service 2>/dev/null || true
fi
# Symlinks made by postinstall (the package removes the files it installed).
find /usr/share/icons/tvshell-hidden/cursors -type l -delete 2>/dev/null || true
