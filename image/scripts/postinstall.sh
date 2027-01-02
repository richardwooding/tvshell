#!/bin/sh
set -e
if ! getent passwd tvshell >/dev/null; then
  useradd --system --create-home --home-dir /var/lib/tvshell --shell /usr/sbin/nologin \
    --groups video,input,render,audio tvshell
else
  usermod -a -G video,input,render,audio tvshell
fi
install -d -o tvshell -g tvshell -m 0755 /var/lib/tvshell
# Where tvshelld asks for updates (watched by tvshell-update.path).
install -d -o tvshell -g tvshell -m 0755 /var/lib/tvshell/update
# Invisible pointer for the kiosk: every cursor name in the tvshell-hidden
# theme points at one transparent 1x1 image.
CURSORS=/usr/share/icons/tvshell-hidden/cursors
for name in default left_ptr arrow top_left_arrow pointer hand1 hand2 text xterm ibeam \
  wait watch progress left_ptr_watch crosshair cell grab grabbing openhand closedhand \
  move fleur all-scroll dnd-move not-allowed no-drop crossed_circle help question_arrow \
  context-menu copy alias col-resize row-resize ew-resize ns-resize nesw-resize nwse-resize \
  n-resize s-resize e-resize w-resize ne-resize nw-resize se-resize sw-resize \
  sb_h_double_arrow sb_v_double_arrow top_side bottom_side left_side right_side \
  top_left_corner top_right_corner bottom_left_corner bottom_right_corner \
  zoom-in zoom-out vertical-text; do
  [ "$name" = left_ptr ] || ln -sf left_ptr "$CURSORS/$name"
done
# Enabling units works without a running systemd too: SD card images are
# built in a chroot. Only starting and restarting need it.
if command -v systemctl >/dev/null; then
  systemctl enable tvshelld.service tvshell-kiosk.service tvshell-update.path \
    tvshell-sound.service
  # reenable: before 0.2.17 it was wanted by multi-user.target (a cycle).
  systemctl reenable tvshell-cloud-init-off.service
  systemctl set-default graphical.target
  systemctl disable getty@tty1.service 2>/dev/null || true
fi
# A running system (not an image build in a chroot, where these would
# touch the build machine's devices).
if [ -d /run/systemd/system ]; then
  udevadm control --reload-rules 2>/dev/null || true
  udevadm trigger 2>/dev/null || true
  modprobe uinput 2>/dev/null || true
  systemctl daemon-reload
  systemctl start tvshell-update.path || true
  # Upgrade (dpkg: "configure <old version>"; rpm: 2): run the new version
  # now. Restart, not try-restart: packages before 0.2.1 stopped the services
  # in preremove, even on upgrade.
  if { [ "$1" = configure ] && [ -n "$2" ]; } || [ "$1" = 2 ]; then
    systemctl restart tvshelld.service tvshell-kiosk.service || true
  fi
fi
