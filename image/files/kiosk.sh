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

# Screen mode. cage picks the TV's preferred mode, ignoring video= on the
# kernel command line, so apply that setting here too (e.g. 1360x768 on
# 1366x768 TVs, which the Pi 4 draws skewed).
# video=HDMI-A-1:1360x768M@60 -> output HDMI-A-1, 1360x768, 60 Hz.
VIDEO="$(tr ' ' '\n' </proc/cmdline | sed -n 's/^video=\(HDMI-[^:]*\):\([0-9]*x[0-9]*\)[A-Za-z]*\(@[0-9.]*\)\{0,1\}.*/\1 \2\3/p' | head -n1)"
if [ -n "$VIDEO" ] && command -v wlr-randr >/dev/null; then
  set -- $VIDEO
  out="$1"; mode="$2"
  case "$mode" in *@*) ;; *) mode="$mode@60" ;; esac
  wlr-randr --output "$out" --mode "$mode" 2>/dev/null ||
    wlr-randr --output "$out" --custom-mode "$mode" ||
    echo "kiosk: could not set $out to $mode" >&2
fi

# A crash or power cut must not bring up the "restore pages?" bubble.
if [ -f "$PROFILE/Default/Preferences" ]; then
  sed -i 's/"exited_cleanly":false/"exited_cleanly":true/; s/"exit_type":"[^"]*"/"exit_type":"Normal"/' \
    "$PROFILE/Default/Preferences" || true
fi

# Start-up screen until the home screen has rendered: Chromium's first
# start takes 10-15 s on a Pi 4 booting from an SD card. tvshelld is already
# in memory, so this costs nothing. It quits by itself once the home
# screen reports ready (or after a minute).
/usr/bin/tvshelld -splash http://127.0.0.1 &

exec chromium \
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
