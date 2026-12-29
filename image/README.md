# Device image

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

Many cheap TVs have a 1366×768 panel. The Pi 4 draws that width skewed, so
when the TV's preferred mode is 1366×768 the installer sends 1360×768
instead (`video=HDMI-A-1:1360x768M@60` in `cmdline.txt`). Then set the TV's
picture size to **Unscaled**, **Just Scan**, **Screen Fit** or
**Point-to-Point** so it neither crops nor blurs the edges.

- A `video=` setting already in `cmdline.txt` is never changed.
- To choose a mode when installing, run
  `sudo TVSHELL_VIDEO=1920x1080@60 sh install.sh`.
- To change it later, edit `video=...` in `/boot/firmware/cmdline.txt` and
  reboot.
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

An rpi-image-gen layer to produce flashable images directly, then a
read-only root filesystem.
