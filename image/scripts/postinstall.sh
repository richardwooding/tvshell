#!/bin/sh
set -e
if ! getent passwd tvshell >/dev/null; then
  useradd --system --create-home --home-dir /var/lib/tvshell --shell /usr/sbin/nologin \
    --groups video,input,render,audio tvshell
else
  usermod -a -G video,input,render,audio tvshell
fi
install -d -o tvshell -g tvshell -m 0755 /var/lib/tvshell
udevadm control --reload-rules 2>/dev/null || true
udevadm trigger 2>/dev/null || true
modprobe uinput 2>/dev/null || true
if [ -d /run/systemd/system ]; then
  systemctl daemon-reload
  systemctl enable tvshelld.service tvshell-kiosk.service
  systemctl set-default graphical.target
  systemctl disable getty@tty1.service 2>/dev/null || true
fi
