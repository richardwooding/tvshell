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

# A crash or power cut must not bring up the "restore pages?" bubble.
if [ -f "$PROFILE/Default/Preferences" ]; then
  sed -i 's/"exited_cleanly":false/"exited_cleanly":true/; s/"exit_type":"[^"]*"/"exit_type":"Normal"/' \
    "$PROFILE/Default/Preferences" || true
fi

exec chromium \
  --kiosk \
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
  --password-store=basic \
  "$URL"
