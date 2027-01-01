# Roadmap

| Milestone | Status |
| --- | --- |
| M0 hardware checks (boot, Widevine, YouTube TV, CEC) | Done on a Pi 4 with a Skyworth TV: home screen 24.6 s after the kernel starts; Netflix, YouTube and Prime Video play. See hardware-spike.md |
| M1 daemon, embedded shell, keyboard navigation, app tabs over DevTools, Home | Done, end-to-end tested |
| M2 pure-Go CEC, gamepads (evdev), uinput, repeat/long-press, TV power events | Done. CEC is its own module, github.com/richardwooding/cec. Verified with a Skyworth TV, Logitech keyboards (volume over CEC), a DualSense and a Switch Pro Controller, over USB and Bluetooth |
| M3 wallpapers (colour, image, slideshow, video, shader), theming | Done |
| M4 layout model and API, admin editor with drag-and-drop, PIN pairing, live update | Done, with paired-device management, a TV screen view and a phone remote. mDNS comes from avahi on Raspberry Pi OS |
| M5 widget SDK, sandboxed host, GitHub-release installer, template | Done. The SDK is on npm (@richardwooding/tvshell-widget-sdk); fourteen widgets are published |
| M6 package (.deb), installer, boot tuning, CI and releases | Done, including updates from the admin with rollback (0.2.8). A flashable image is still to do |
| M7 background music | Planned |

## Next

- **Image builds.** An rpi-image-gen layer that bakes the `.deb` and boot
  tuning into a flashable image. Then a read-only root with an overlay, and
  possibly Buildroot for faster boot.
- **Background music (M7).** tvshelld drives `mpv` over its IPC socket.
  Sources: local files, internet radio and playlists. Add a now-playing
  widget and per-page enablement in the editor. Pause when an app starts and
  resume on Home.
- **QR code** for the admin URL in the shell's menu.
- **Per-app tiles** with artwork, and app ordering in the editor.
- **Release signing**, so updates are checked against a key as well as the
  release's checksums.
- **Raspberry Pi 5** and other SBCs (Rockchip boards use `/dev/cec0` too).
