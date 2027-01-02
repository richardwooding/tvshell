# Architecture

## Processes

| Unit | Runs | Why |
| --- | --- | --- |
| `tvshelld.service` | `/usr/bin/tvshelld` as user `tvshell` | Input, apps, layout, widgets, HTTP. Starts in ~50 ms and never waits for the network. |
| `tvshell-kiosk.service` | `cage -- kiosk.sh` → `chromium --kiosk --remote-debugging-port=9222 http://localhost/shell/` on tty1 | Draws the screen. cage is a single-app Wayland compositor. |

The two are separate so that restarting or upgrading the daemon doesn't kill
the browser. tvshelld attaches to Chromium over the DevTools protocol
(`browser.mode: connect`). In development, `tvshelld --dev` starts Chromium
itself instead (`browser.mode: launch`).

## Input pipeline

```
/dev/cec0 ── cec.Device ──┐
evdev pads ─ gamepad ─────┤ Edge{action, pressed, source}
virtual remote (/api) ────┘
          │
          ▼
   actions.Router  ── repeat (400 ms, then every 110 ms) for directions and volume
          │          ── long press: Back held 800 ms → Home
          │          ── CEC release watchdog (TVs drop "released" messages)
          ▼
   Trigger{action} ──► daemon.execute
                        ├─ Home  → show the shell tab
                        ├─ Power → CEC: standby the TV, or One Touch Play
                        └─ other → keys.Resolve(action, app overrides) → Sink.Tap
```

- [`github.com/richardwooding/cec`](https://github.com/richardwooding/cec)
  (a separate module, extracted from tvshell) is a pure-Go CEC playback
  device: ioctls on `/dev/cecN`, with no cgo. tvshelld uses the CEC device
  of the HDMI port the TV is on (`cec.device: auto`: the one whose physical
  address isn't f.f.f.f), and moves to the other port if the cable does. It reports remote keys as CEC
  key codes, which `internal/input/cecmap` turns into tvshell actions. It claims a logical address, answers OSD-name,
  power-status and menu requests, tracks the active source, and reports
  standby. The protocol logic doesn't depend on the OS and is unit tested
  against a fake transport. The kernel's CEC core answers the generic queries
  (physical address, vendor ID, CEC version).
- `internal/input/gamepad` maps the Linux gamepad layout (buttons, hat,
  left stick with hysteresis) to actions and rescans `/dev/input` every 2 s,
  so hotplugged pads just work. Nintendo pads (USB vendor 057e) have the
  south and east buttons swapped, so A selects as on a Switch. Media
  keyboards' Home, volume and mute keys are picked up here; volume and mute
  from anything but the TV remote go to the TV as CEC key presses.
  Other keyboard keys go straight to Chromium.
- **Key injection.** By default (`input.keySink: cdp`) keys are dispatched
  with `Input.dispatchKeyEvent` to the tab in front. This needs no
  permissions and works the same on a laptop. `uinput` creates a system-wide
  virtual keyboard instead.

Each app in the catalogue can remap keys. Netflix, Disney+ and Prime map Back
to `BrowserBack` and swallow Menu. YouTube's TV interface understands the
defaults.

## Browser and apps

`internal/apps.Browser` keeps the shell as a permanent tab and opens each app
in its own tab, with that app's user agent set through
`Emulation.setUserAgentOverride` (YouTube serves its TV interface only to TV
user agents). Home pauses media in the app tab and activates the shell tab.
At most `browser.maxBackgroundApps` app tabs stay alive, least recently used
first out, to protect RAM on 2 GB boards. The shell tab stays loaded, so
returning to it is instant.

## Shell (web/shell)

The TV interface is a Lit app embedded into the binary. It renders the
current page of the layout as a CSS grid over the safe area. Spatial
navigation (`focus.ts`) picks the next focusable element in the pressed
direction, preferring elements that overlap on the cross axis. The shell
receives keys as ordinary DOM events, so a plugged-in keyboard and injected
keys behave the same.

With `autoAdvance` set in the layout (`{idleSeconds, pageSeconds}`, from
the admin's Layout tab), the shell shows the next page every `pageSeconds`
once no key has arrived for `idleSeconds`, wrapping round. It only does so
on the home screen itself (not over an app, the menu, the pairing PIN or an
entered widget), and any key stops it on the page that's showing.

A page's widgets load the first time it's shown and then stay loaded: the
shell keeps one grid per visited page and hides the others (CSS
`visibility`, so they keep their size), and focus only moves on the
showing page. Turning back is instant, with no iframe reload. Widgets on a
hidden page get a `visibility` message with `visible: false`, and `true`
when their page comes back.

Background music (`music.ts`) is one `<audio>` element in the shell page.
The layout holds the stations (`music.stations`, each a playable stream URL)
and a volume, and each page names a station or none (`page.music`). As pages
turn, the player keeps the stream when the station is the same, fades over
when it changes, and fades out on a page without music. It drops the stream
while an app is in front, going by the `foreground` event rather than
`document.hidden` (the kiosk's Chromium never marks the shell tab hidden),
and sets the source again on Home so live radio rejoins now. Errors and
stalls retry after 5 s, 15 s, then every 60 s. Playing in the browser keeps
the Pi's one HDMI audio device (`plug` onto `hdmi:`) shared with the apps'
tabs, which an outside player such as mpv would hold on its own.
`POST /api/music/resolve` turns a pasted link into a stream: it follows
`.pls` and `.m3u` playlists (two levels at most), returns HLS and direct
streams as they are, reads the `icy-name` header for a name, and reads at
most 64 KB in 10 s.

Widgets render as `<tv-widget-frame>` sandboxed iframes. Interactive widgets
can be "entered" with OK. Keys are then forwarded to them over postMessage
until Back, and the iframe itself never takes DOM focus.

A WebSocket (`/ws`) pushes layout changes, widget installs, the foreground
app, pairing PINs and Home to the shell.

## Admin editor (web/admin)

Served at `/admin/`. LAN browsers must pair first: the browser asks, the TV
shows a 6-digit PIN for 2 minutes, five wrong tries invalidate it, and a
success sets an HttpOnly, SameSite=Strict session cookie. Loopback (the TV
itself) is trusted.

The Device tab lists paired browsers by a name taken from the User-Agent
("iPhone · Safari") with when each was last used, and can forget one or
all of them; "Sign out" in the header forgets the current browser. The list
names browsers by a short hash of their token, never the token. A forgotten
browser's WebSocket is closed at once (code 1008), so it stops receiving
updates and returns to the pairing screen. "Last used" is written to disk at
most every 10 minutes per browser, to spare the SD card.

## HTTP security

- **DNS rebinding.** The Host header must be localhost, an IP, a `*.local`
  name, the device hostname, or one listed in `admin.hostnames`.
- **CSRF from sites in app tabs.** State-changing `/api` calls need a
  same-origin `Origin` (or none) and an `X-Tvshell-Client` header. A
  cross-origin page can't send that header without a CORS preflight, which
  tvshelld never approves.
- **Widgets.** Each widget's iframe has an opaque origin
  (`sandbox="allow-scripts"`) and a CSP that only allows its own files, the
  SDK and the fetch proxy. The proxy (`/api/proxy`) identifies the widget by
  an HMAC token embedded in its host page, allows only HTTPS to hosts in that
  widget's manifest, refuses private, loopback and link-local addresses at
  dial time (so redirects and DNS can't get around it), strips cookies, and
  rate-limits each widget.

## State on disk (`/var/lib/tvshell`)

| Path | Contents |
| --- | --- |
| `layout.json` | Layout document (versioned, with revisions for optimistic concurrency) |
| `apps.yaml` | Optional user app catalogue, merged over the built-ins |
| `widgets/registry.json`, `widgets/<id>/<version>/` | Installed widgets |
| `wallpapers/` | Uploaded pictures and videos |
| `sessions.json` | Paired admin browsers |
| `chromium/` | Browser profile (streaming-service logins) |

## Updates (internal/update)

tvshelld checks GitHub's latest release of richardwooding/tvshell twice a
day (first 2 minutes after start) and on "Check now" in the admin's Device
tab, which shows the notes and an **Install update** button. Development
builds never update. Installing is split by privilege:

1. tvshelld (unprivileged) writes `/var/lib/tvshell/update/request.json`
   naming only a version. It never downloads or hands over a package.
2. `tvshell-update.path` starts `tvshell-update.service`, which runs
   `tvshelld apply-update` as root. It removes the request at once, refuses
   anything that isn't a newer release version, then downloads that
   release's `.deb` and `checksums.txt` from GitHub itself, checks the
   SHA-256, the package name, version and architecture, and the free space.
3. It also downloads the installed version's package, then runs
   `apt-get install` on the new one. The package's postinstall restarts
   tvshelld and the kiosk.
4. It waits up to 3 minutes for `/api/info` to report the new version with
   a ready home screen. If that doesn't happen it reinstalls the previous
   version (`--allow-downgrades`).

Progress and the outcome go to `/var/lib/tvshell-update/status.json`
(root-owned, world-readable), which the admin polls; the admin reloads
itself when the version changes. Automatic installs (off by default, a
setting in the admin, kept in `update/settings.json`) happen only between
3 and 5 a.m. with nothing open and the TV in standby or no input for 30
minutes. Release signing is a possible next step; today authenticity rests
on GitHub over HTTPS and the release's checksums.
