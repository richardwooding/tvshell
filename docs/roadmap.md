# Roadmap

| Milestone | Status |
| --- | --- |
| M0 hardware checks (boot, Widevine, YouTube TV, CEC) | Done on a Pi 4 with a Skyworth TV: home screen 24.6 s after the kernel starts; Netflix, YouTube and Prime Video play. See hardware-spike.md |
| M1 daemon, embedded shell, keyboard navigation, app tabs over DevTools, Home | Done, end-to-end tested |
| M2 pure-Go CEC, gamepads (evdev), uinput, repeat/long-press, TV power events | Done. CEC is its own module, github.com/richardwooding/cec. Verified with a Skyworth TV, Logitech keyboards (volume over CEC), a DualSense and a Switch Pro Controller, over USB and Bluetooth |
| M3 wallpapers (colour, image, slideshow, video, shader), theming | Done |
| M4 layout model and API, admin editor with drag-and-drop, PIN pairing, live update | Done, with paired-device management, a TV screen view and a phone remote. mDNS comes from avahi on Raspberry Pi OS |
| M5 widget SDK, sandboxed host, GitHub-release installer, template | Done. The SDK is on npm (@richardwooding/tvshell-widget-sdk); fifteen widgets are published |
| M6 package (.deb), installer, boot tuning, CI and releases | Done, including updates from the admin with rollback (0.2.8), and an SD card image for Raspberry Pi Imager with first-boot setup (0.2.18) |
| M7 background music | First version done: internet radio, chosen per page, played by the home screen with fades, paused while an app is open, and a now-playing widget |

## Next

- **Image hardening.** A read-only root with an overlay, and possibly
  Buildroot for faster boot.
- **More music.** Music files uploaded to the TV box, and a station
  directory to search instead of pasting links. Song titles need tvshelld
  to read the stream's metadata, since the browser doesn't pass it on.
- **QR code** for the admin URL in the shell's menu.
- **Per-app tiles** with artwork, and app ordering in the editor.
- **Release signing**, so updates are checked against a key as well as the
  release's checksums.
- **Raspberry Pi 5** and other SBCs (Rockchip boards use `/dev/cec0` too).
