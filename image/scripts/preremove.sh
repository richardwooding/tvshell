#!/bin/sh
set -e
if [ -d /run/systemd/system ]; then
  systemctl disable --now tvshell-kiosk.service tvshelld.service 2>/dev/null || true
  systemctl enable getty@tty1.service 2>/dev/null || true
fi
