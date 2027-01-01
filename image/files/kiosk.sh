#!/bin/sh
# Started by cage. Runs Chromium full screen with a DevTools port on
# localhost that tvshelld attaches to (browser.mode: connect).
set -eu

URL="${TVSHELL_URL:-http://localhost/shell/}"
PROFILE="${TVSHELL_PROFILE:-/var/lib/tvshell/chromium}"

# tvshelld starts in well under a second; wait briefly so the first paint is
# the shell rather than an error page.
i=0
while [ $i -lt 50 ] && ! wget -q -O /dev/null http://localhost/api/info 2>/dev/null; do
  sleep 0.1
  i=$((i + 1))
done

# Screen mode. cage picks the TV's preferred mode, which is wrong for some
# TVs, so choose it here and keep it:
#   - video=HDMI-A-1:1360x768M@60 on the kernel command line always wins
#     (cage ignores it, so apply it ourselves);
#   - otherwise, worked out from the connected TV each time: 1360x768 on TVs
#     that prefer 1366x768 (the Pi 4 draws that width skewed), and 1920x1080
#     on 4K TVs (Chromium on a Pi 4 is sluggish at 3840x2160). Other TVs keep
#     their preferred mode.
CMDLINE_VIDEO="$(tr ' ' '\n' </proc/cmdline | sed -n 's/^video=\(HDMI-[^:]*\):\([0-9]*x[0-9]*\)[A-Za-z]*\(@[0-9.]*\)\{0,1\}.*/\1 \2\3/p' | head -n1)"
want_mode() {
  if [ -n "$CMDLINE_VIDEO" ]; then
    echo "$CMDLINE_VIDEO"
    return
  fi
  for c in /sys/class/drm/card*-HDMI-A-*; do
    [ "$(cat "$c/status" 2>/dev/null)" = connected ] || continue
    out="${c##*/card[0-9]-}"
    pref="$(head -n1 "$c/modes" 2>/dev/null)"
    w="${pref%x*}"
    case "$pref" in
      1366x768) echo "$out 1360x768@60" ;;
      *x*) if [ "$w" -gt 1920 ] 2>/dev/null && grep -qx 1920x1080 "$c/modes"; then echo "$out 1920x1080"; fi ;;
    esac
    return
  done
}
apply_mode() { # output WxH[@Hz]
  wlr-randr --output "$1" --mode "$2" 2>/dev/null ||
    wlr-randr --output "$1" --custom-mode "$2" 2>/dev/null
}
current_mode() { # output -> WxH
  wlr-randr 2>/dev/null | awk -v o="$1" '$1 == o { f = 1 } f && /current/ { print $1; exit }'
}
keep_mode() {
  # shellcheck disable=SC2046 # "output mode": two words on purpose
  set -- $(want_mode)
  [ $# -eq 2 ] || return 0
  cur="$(current_mode "$1")"
  if [ -n "$cur" ] && [ "$cur" != "${2%@*}" ]; then
    apply_mode "$1" "$2" && echo "kiosk: $1 was $cur; set $2" >&2
  fi
}
if command -v wlr-randr >/dev/null; then
  keep_mode
  # A TV turning off and on (or being swapped) reconnects HDMI, and the
  # compositor goes back to the TV's preferred mode. Put ours back.
  (while sleep 3; do keep_mode; done) &
fi

# A crash or power cut must not bring up the "restore pages?" bubble.
mark_clean_exit() {
  if [ -f "$PROFILE/Default/Preferences" ]; then
    sed -i 's/"exited_cleanly":false/"exited_cleanly":true/; s/"exit_type":"[^"]*"/"exit_type":"Normal"/' \
      "$PROFILE/Default/Preferences" || true
  fi
}
mark_clean_exit

# Start-up screen until the home screen has rendered: Chromium's first
# start takes 10-15 s on a Pi 4 booting from an SD card. tvshelld is already
# in memory, so this costs nothing. It quits by itself once the home
# screen reports ready (or after a minute).
# In a subshell that exits at once, so the splash isn't left as a zombie.
(/usr/bin/tvshelld -splash http://127.0.0.1 &)

run_chromium() {
  chromium \
    --kiosk \
    --force-dark-mode \
    --ozone-platform=wayland \
    --user-data-dir="$PROFILE" \
    --remote-debugging-port=9222 \
    --no-first-run \
    --noerrdialogs \
    --disable-infobars \
    --disable-session-crashed-bubble \
    --disable-features=Translate,MediaRouter,HardwareMediaKeyHandling \
    --autoplay-policy=no-user-gesture-required \
    --check-for-update-interval=31536000 \
    --overscroll-history-navigation=0 \
    --disable-pinch \
    --enable-spatial-navigation \
    --hide-scrollbars \
    --password-store=basic \
    "$URL"
}

# Chromium can quit while the kiosk runs: a crash, or a keyboard shortcut
# such as Alt+F4 or Ctrl+Q on a plugged-in keyboard. Start it again at
# once. This script (cage's client) stays running, so the TV never sits on
# a black screen until someone restarts the service; tvshelld reconnects by
# itself.
#
# Chromium also exits when cage is shutting down (the service stopping or
# restarting). This script then has to exit too, or cage waits for it until
# systemd kills it: it runs in the login session, so systemd's stop signal
# only reaches cage. A compositor that's shutting down no longer answers.
compositor_running() {
  command -v wlr-randr >/dev/null || return 0
  timeout 2 wlr-randr >/dev/null 2>&1
}
quick=0
while :; do
  started=$(date +%s)
  run_chromium || true
  if ! compositor_running; then
    exit 0
  fi
  # Several quick exits in a row: let cage and systemd start over.
  if [ $(($(date +%s) - started)) -lt 10 ]; then quick=$((quick + 1)); else quick=0; fi
  if [ "$quick" -ge 3 ]; then
    echo "kiosk: chromium keeps exiting; restarting the kiosk" >&2
    exit 1
  fi
  echo "kiosk: chromium exited; starting it again" >&2
  mark_clean_exit
  sleep 1
done
