# Device image

## The SD card image

Every release includes `tvshell-<version>-arm64.img.xz`, built by
`build-image.sh` on GitHub's arm64 runners (`.github/workflows/image.yml`):
a pinned Raspberry Pi OS Lite (64-bit) base with `install.sh` run in a
chroot. Alongside it, `tvshell-<version>-imager.json` (and the same file as
`tvshell-imager.json`) is a Raspberry Pi Imager repository entry. Imager
offers its settings (user, Wi-Fi, SSH, Raspberry Pi Connect) only for an
image it knows from such an entry, so use it as a custom repository, as the
main README describes. To build a test image without releasing, run the
`image` workflow by hand with an empty tag: the image is kept as a workflow
artifact for 7 days.

### First boot

cloud-init applies Imager's settings, then tvshell finishes the setup:

- cloud-init's final stage waits (at most 90 s) for the clock to be set from
  the network. The card starts at the image's build date, and apt rejects
  Debian's signatures as not yet valid until the clock is right.
- Raspberry Pi OS's user setup switches the boot to the console login.
  `tvshell-cloud-init-off.service` (run after cloud-init's final stage) puts
  the TV screen back, starts the kiosk, and turns cloud-init off.
- Chromium's very first start can show a dead page instead of the home
  screen. tvshelld loads the home screen again if it hasn't started 45 s
  after the browser is ready.

Measured on a Pi 4 from an SD card (0.2.18): the home screen about 2 min
50 s after power-on on the first boot, then about 26 s on later boots.

Raspberry Pi OS (trixie) asks for the user's password for `sudo`.

## install.sh

`install.sh` turns a fresh Raspberry Pi OS Lite (64-bit) into a tvshell box:
packages, the `tvshell` .deb, the hostname and boot tuning. The `.deb` (built
by GoReleaser from `files/` and `scripts/`) installs:

| File | Installed to |
| --- | --- |
| `files/tvshelld.service` | `/usr/lib/systemd/system/` |
| `files/tvshell-kiosk.service` | `/usr/lib/systemd/system/` (cage + Chromium on tty1) |
| `files/kiosk.sh` | `/usr/lib/tvshell/kiosk.sh` (Chromium flags) |
| `files/70-tvshell.rules` | `/usr/lib/udev/rules.d/` (uinput, cec device permissions) |
| `files/modules-load.conf` | `/usr/lib/modules-load.d/tvshell.conf` |
| `files/chromium-policy.json` | `/etc/chromium/policies/managed/tvshell.json` (no permission, password or translate prompts) |
| `files/config.yaml` | `/etc/tvshell/config.yaml` (kept on upgrade) |

## Boot tuning applied

- `config.txt`: `disable_splash=1`, `boot_delay=0`, `initial_turbo=30`
  (full clock speed for the first 30 s), `avoid_warnings=1`.
- `cmdline.txt`: `quiet loglevel=3 logo.nologo vt.global_cursor_default=0 consoleblank=0`.
- Masked services: `NetworkManager-wait-online`, ModemManager, the apt and
  man-db timers, swap, the EEPROM update check and triggerhappy. Bluetooth
  stays on for wireless gamepads.
- cloud-init is turned off once its first-boot setup has finished (user,
  Wi-Fi, SSH keys and Raspberry Pi Connect from Raspberry Pi Imager); it
  cost ~2 s on every boot. `TVSHELL_KEEP_CLOUD_INIT=1` leaves it on.
- tvshelld and the kiosk have no network dependency, the UI is embedded in
  the binary, and the kiosk waits at most 5 s for the daemon (usually under
  100 ms).

### Where boot time goes (Pi 4, SD card)

About 7 s for Linux and the system, then ~10 s for Chromium's first start
and ~3–6 s for the home screen: about 25 s from kernel start. Chromium's
start is reading ~300 MB from the SD card, which the Pi 4's card slot can't
do much faster (a warm restart takes 3 s). Booting from a USB 3 SSD is the
way to cut it substantially. With HDMI-CEC the Pi usually stays on, so a
full boot is rare.

## Picture size and overscan

tvshell picks the screen mode each time it starts, from the TV that's
connected, so the Pi can move between TVs:

- **1366×768 TVs** (common on cheap sets) get 1360×768: the Pi 4 draws
  1366 pixels wide skewed. Set the TV's picture size to **Unscaled**,
  **Just Scan**, **Screen Fit** or **Point-to-Point** so it neither crops
  nor blurs the edges.
- **4K TVs** get 1920×1080: Chromium on a Pi 4 is sluggish at 3840×2160,
  and 1080p looks sharp on a 4K panel.
- **Other TVs** keep their own preferred mode.

It checks again every few seconds, so turning the TV off and on, or
plugging into another TV, puts the right mode back.

- To fix one mode instead, add `video=HDMI-A-1:1280x720@60` (for example)
  to `/boot/firmware/cmdline.txt` and reboot, or install with
  `sudo TVSHELL_VIDEO=1280x720@60 sh install.sh`. A `video=` setting is
  never changed.
- If the TV still crops the picture, the shell keeps its content about 4%
  away from the edges anyway.

## Sound

ALSA's default output on a Pi is the headphone jack. The installer writes
`/etc/asound.conf` to send sound to the HDMI port the TV is on. It leaves an
`/etc/asound.conf` it didn't write alone.

## Measuring

```sh
systemd-analyze
journalctl -u tvshelld -b | grep "shell ready"
```

The `shell ready` line logs `since_kernel_start`, measured when the shell has
painted its first frame.

## Later

A read-only root filesystem, and booting from a USB 3 SSD to cut Chromium's
first start.
