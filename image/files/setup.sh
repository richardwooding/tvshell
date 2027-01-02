#!/bin/sh
# tvshell boot-time setup, run as root by small systemd units, so a fresh
# SD card image adapts to the TV it's plugged into (and to a TV swap later).
#
#   setup.sh sound           send sound to the HDMI port the TV is on
#   setup.sh cloud-init-off  turn cloud-init off after Imager's first-boot setup
set -eu

sound() {
  # ALSA's default is the headphone jack. Point it at the connected HDMI
  # port (HDMI-A-1 -> vc4hdmi0, HDMI-A-2 -> vc4hdmi1). An /etc/asound.conf
  # not written by tvshell is left alone.
  if [ -e /etc/asound.conf ] && ! grep -q "^# tvshell" /etc/asound.conf; then
    return 0
  fi
  for c in /sys/class/drm/card*-HDMI-A-*; do
    [ "$(cat "$c/status" 2>/dev/null)" = connected ] || continue
    n="${c##*-HDMI-A-}"
    card="vc4hdmi$((n - 1))"
    grep -q "\[$card" /proc/asound/cards 2>/dev/null || return 0
    want="# tvshell: play sound on the TV over HDMI (HDMI-A-$n)
pcm.!default {
  type plug
  slave.pcm \"hdmi:CARD=$card,DEV=0\"
}
ctl.!default {
  type hw
  card $card
}"
    if [ "$(cat /etc/asound.conf 2>/dev/null)" != "$want" ]; then
      printf '%s\n' "$want" >/etc/asound.conf
      echo "tvshell: sound goes to HDMI-A-$n ($card)"
    fi
    return 0
  done
}

cloud_init_off() {
  # cloud-init applies Raspberry Pi Imager's settings (user, Wi-Fi, SSH keys,
  # Raspberry Pi Connect) on the first boot, then only costs ~2 s on every
  # boot. Re-flashing the card brings it back. /etc/tvshell/keep-cloud-init
  # leaves it on.
  [ -d /etc/cloud ] || return 0
  [ -e /var/lib/cloud/instance/boot-finished ] || return 0
  [ ! -e /etc/tvshell/keep-cloud-init ] || return 0
  [ ! -e /etc/cloud/cloud-init.disabled ] || return 0
  # Raspberry Pi OS's user setup (userconf, run by cloud-init) switches the
  # boot to the console login: default target multi-user, getty on tty1,
  # which stops the kiosk. Put the TV screen back.
  if [ "$(systemctl get-default)" != graphical.target ]; then
    systemctl set-default graphical.target
  fi
  systemctl disable getty@tty1.service 2>/dev/null || true
  systemctl --no-block start tvshell-kiosk.service || true
  touch /etc/cloud/cloud-init.disabled
  echo "tvshell: cloud-init off (first-boot setup is done)"
}

case "${1:-}" in
  sound) sound ;;
  cloud-init-off) cloud_init_off ;;
  *) echo "usage: $0 sound|cloud-init-off" >&2; exit 2 ;;
esac
