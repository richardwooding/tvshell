# Hardware checklist (milestone M0)

The code that touches hardware is unit tested against fakes and recorded
frames. These checks need a Raspberry Pi 4 and a real TV. Record results in
an issue. Anything that fails changes the plan.

## 1. Boot time

```sh
sudo sh image/install.sh && sudo reboot
# after boot:
systemd-analyze
systemd-analyze blame | head -20
journalctl -u tvshelld -b | grep "shell ready"   # since_kernel_start=…
```

The target is under 10 s from power-on to "shell ready". Write down the
kernel, userspace and Chromium-start shares.

## 2. Streaming

For each of Netflix, Disney+ and Prime Video: log in, play something, and note:

- whether it plays at all (`chrome://components` should list the Widevine
  Content Decryption Module);
- the resolution reached (Netflix: Ctrl+Shift+Alt+D shows the stats overlay);
- whether OK, Back and play/pause on the TV remote work inside the player.

If a service refuses the default user agent, try a ChromeOS user agent
in `/var/lib/tvshell/apps.yaml`.

## 3. YouTube TV interface

Launch YouTube from the home screen. You should get the leanback TV
interface, not the desktop site, and the remote should navigate it. If you get
the desktop site, try another TV user agent in `apps.yaml`.

## 4. HDMI-CEC

```sh
cec-ctl -d /dev/cec0 --playback          # is the adapter there? (stop tvshelld first)
journalctl -u tvshelld -f                 # watch "cec: adapter state"
```

- Every remote key on the TV reaches the shell: arrows, OK, Back, Home and
  play/pause. Some TVs (Samsung Anynet+, LG SimpLink) need CEC enabled in
  their settings. Some send only a subset of keys.
- Holding a direction repeats, and releasing stops it (this checks the
  release watchdog).
- Turning the TV off sends standby: any playing app is paused.
- `cec.wakeTV: true` turns the TV on and switches its input when the Pi boots.

## 5. Gamepads

Plug in a USB pad, then pair a Bluetooth pad. Both should navigate within
about 2 s of appearing. Unplugging one mid-hold must not leave a direction
stuck.

## 6. Video wallpaper

An H.264 1080p MP4 loop should play smoothly (check `top` for Chromium CPU),
and it must stop when an app is opened.
