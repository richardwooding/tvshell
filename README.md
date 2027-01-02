# tvshell

A TV home screen you control. tvshell turns a Raspberry Pi 4 into a home
screen that shows what you choose, with widgets you pick and arrange from
your phone: the weather, your calendar, headlines, photos, an aquarium.
Writing your own widget takes an afternoon.

> [!NOTE]
> tvshell is **beta** software: it runs every day on a few TVs, but expect
> rough edges. Please [report anything that goes wrong](https://github.com/richardwooding/tvshell/issues).

**Website and guides: [richardwooding.github.io/tvshell](https://richardwooding.github.io/tvshell/)**
(install, using the admin, the widget gallery, making your own widget).

![The tvshell home screen: a clock, the weather and a row of streaming apps](docs/images/home.png)

- **Widgets.** Everything on the screen is a widget you chose: weather,
  forecast, calendar, news feeds, photo frame, world clocks, air quality, on
  this day, an aquarium, a fireplace, a birdfeeder and
  [more](https://richardwooding.github.io/tvshell/widgets/). Widgets live in
  their own GitHub repos and install from a release. Each one runs in a
  sandboxed iframe and can only reach the hosts it declares.
- **Write your own.** A widget is a small web page. Start from
  [the template](https://github.com/richardwooding/tvshell-widget-template),
  tag a release, and install it by name. See
  [Make your own widget](https://richardwooding.github.io/tvshell/widgets/make/).
- **Edit from your phone or laptop.** Open `http://tvshell.local/admin/`,
  pair with a PIN shown on the TV, then drag widgets around. Reorder pages
  with the Move buttons or by dragging their tabs. The TV updates as soon
  as you save. Pages can turn by themselves when nobody is using the TV,
  like a photo frame.
- **Wallpapers.** Colour, picture, slideshow, H.264 video loop, or a live
  GLSL shader. Live wallpapers pause while an app is showing.
- **Background music.** Add internet radio stations by pasting a stream,
  `.pls` or `.m3u` link, and choose one for each page. It fades between
  stations as pages turn, pauses while an app is open, and the remote's
  play/pause key pauses it.
- **Remote first.** Your TV's own remote drives everything over HDMI-CEC
  (a pure-Go driver for the Linux CEC framework, with no libcec:
  [richardwooding/cec](https://github.com/richardwooding/cec)). Game
  controllers (USB or Bluetooth) and keyboards work too.
- **Apps, as a bonus.** YouTube's TV interface works well. Netflix, Prime
  Video and Disney+ open as their desktop sites with remote keys translated,
  so your TV's own apps are usually better for those. Hide any you don't
  use on the admin's **Apps** tab.

```
TV remote ──CEC──┐
Gamepad ──evdev──┤                tvshelld (Go, one static binary)
Keyboard ────────┼──► action router ──► key injection (DevTools or uinput) ──► Chromium tab in front
                 │    app manager: shell tab ⇄ YouTube / Netflix / Disney+ / Prime tabs
                 │    layout, widgets, wallpapers ── HTTP :80 /shell /admin /api /ws
systemd ──► cage ──► chromium --kiosk http://localhost/shell/
```

See [docs/architecture.md](docs/architecture.md) for how the pieces fit together.

## Screenshots

A second home-screen page with widgets, each from its own repo: a
forecast, world clocks, tech news headlines, a photo of the day and a
countdown.

![A home-screen page of widgets: a weather forecast, world clocks, news headlines, a photo and a countdown](docs/images/widgets.png)

The admin page, from a phone or laptop on the same network. Arrange widgets
on a grid that matches the TV:

![The admin layout editor: the clock, weather and apps row placed on a grid, with a list of widgets to add](docs/images/admin-layout.png)

See what's on the TV and drive it with an on-screen remote, from another
room:

![The admin Remote tab: a live picture of the TV beside the remote buttons](docs/images/admin-remote.png)

## Install on a Raspberry Pi

Each release has an SD card image for a Raspberry Pi 4: Raspberry Pi OS Lite
(64-bit) with tvshell installed.

1. In **Raspberry Pi Imager** (2.0 or later), open **App Options**, choose
   **Edit** next to **Content Repository**, pick **Use custom URL** and enter:
   ```
   https://github.com/richardwooding/tvshell/releases/latest/download/tvshell-imager.json
   ```
   Then **Apply & Restart**.

   <img src="docs/images/imager-repository.png" width="510" alt="Raspberry Pi Imager's Content Repository dialog with Use custom URL selected and the tvshell-imager.json address entered">
2. Choose **Raspberry Pi 4** as the device, **tvshell** as the OS, and your
   SD card.

   <img src="docs/images/imager-device.png" width="400" alt="Imager's device step with Raspberry Pi 4 selected"> <img src="docs/images/imager-os.png" width="400" alt="Imager's operating system step listing tvshell 0.2.18, selected">
3. When Imager offers to customise the image, set a hostname, a user and
   password, Wi-Fi, and SSH (ideally with your public key). Raspberry Pi
   Connect works too.
4. Put the card in the Pi, connect the TV (either HDMI port) and power on.

The first boot takes two to three minutes: it applies Imager's settings and
installs updates once, then shows the home screen. Later boots take about
25 seconds. On a phone or laptop on the same network, open
`http://<hostname>.local/admin/`.

Imager can also write a downloaded `tvshell-<version>-arm64.img.xz`
through **Use custom**, but it may not offer its settings for a file picked
that way.

**On an existing Raspberry Pi OS Lite (64-bit)** install, run the installer
instead:

```sh
curl -fsSL https://raw.githubusercontent.com/richardwooding/tvshell/main/image/install.sh | sudo sh
sudo reboot
```

It adds Chromium, Widevine, cage and the `tvshell` package, sets the
hostname to `tvshell`, and tunes the boot. Either way, configuration lives
in `/etc/tvshell/config.yaml` and state in `/var/lib/tvshell`.
[image/README.md](image/README.md) covers the image, boot tuning and how to
measure it.

## Remote, gamepad and keyboard

| Action | TV remote | Gamepad | Keyboard |
| --- | --- | --- | --- |
| Move | arrows | D-pad / left stick | arrows |
| Select | OK | A / Cross | Enter |
| Back | Back / Exit | B / Circle | Esc |
| Home (from any app) | Home, or hold Back | Guide / PS / Home | Home key, or hold Esc |
| Next / previous page | ⏭ / ⏮ | RB / LB (R / L) | PgDn / PgUp |
| Menu | Menu | Start / + | Context-menu key |
| Volume, mute | the TV handles them | — | volume and mute keys |

Each controller works the way its own console does: Xbox A, PlayStation ✕
and Nintendo A select.

To use a controller without a cable, pair it over Bluetooth from the admin:
**Device → Bluetooth controllers → Pair a controller**. A paired DualSense
reconnects when you press its PS button. Switch controllers pair, but
Linux often can't reconnect them later; **Pair again** fixes that in one
step, or use a USB cable. Keyboard volume and mute keys change the TV's volume
over HDMI-CEC.

Holding a direction repeats it. The remote also works inside the streaming
apps. Many TVs keep their remote's Home, Menu and colour buttons for
themselves and never send them over HDMI-CEC; holding Back always works. Home and Power are handled by tvshell itself and never reach the apps.

If the remote does nothing, check that the TV's HDMI-CEC setting is on
(Samsung calls it Anynet+, LG SimpLink, Sony Bravia Sync). On a Samsung,
also remove the Pi from the TV's **Universal Remote** setup if it's there:
the TV then controls it by infrared instead of HDMI-CEC. Either of the
Pi's HDMI ports works.

To sign in to Netflix, Disney+ or Prime Video without a keyboard, open the
admin page on your phone, go to **Remote → Type on the TV**, select the
text box on the TV with the remote, and type (or paste) on your phone.

## Updates

The admin's **Device** tab shows when a new tvshell release is out, with
its notes and an **Install update** button. The TV goes blank for a few
seconds while the home screen restarts. If the new version doesn't bring
the home screen back within 3 minutes, the previous one is put back by
itself. Automatic updates (at night, while the TV is off) can be switched
on there too. To check from the command line instead:
`sudo apt-get install ./tvshell_<version>_linux_arm64.deb` still works.

## Develop

You need Go 1.25+, Node 24+ and pnpm.

```sh
make dev        # builds everything, opens a Chrome window with the shell
                # admin editor: http://127.0.0.1:8080/admin/
make test       # Go (with -race) and web unit tests
make e2e        # real tvshelld + Chromium + Playwright (PW_CHANNEL=chrome to use installed Chrome)
make pi         # static linux/arm64 binary
make snapshot   # .deb packages via GoReleaser
```

For UI work with hot reload, keep `bin/tvshelld --dev` running and run
`pnpm dev` in `web/shell` or `web/admin`. Vite proxies the API to the daemon.

## Widgets

Published widgets. Install one from the admin's **Widgets** tab with its
name, such as `richardwooding/tvshell-widget-art`:

| Widget | What it shows |
| --- | --- |
| [Calendar](https://github.com/richardwooding/tvshell-widget-calendar) | Upcoming events from private iCal links (Google, iCloud, Outlook) |
| [Countdown](https://github.com/richardwooding/tvshell-widget-countdown) | Days until a date, or since it |
| [Feed](https://github.com/richardwooding/tvshell-widget-feed) | Headlines from RSS, Atom and JSON Feed |
| [Forecast](https://github.com/richardwooding/tvshell-widget-forecast) | Today's weather and the next few days |
| [Weather](https://github.com/richardwooding/tvshell-widget-weather) | Current temperature and conditions |
| [World clocks](https://github.com/richardwooding/tvshell-widget-worldclock) | The time in several places |
| [Photo frame](https://github.com/richardwooding/tvshell-widget-photos) | A slideshow from image links and photo feeds |
| [Slow art](https://github.com/richardwooding/tvshell-widget-art) | A public-domain artwork from the Cleveland Museum of Art, changing every few minutes |
| [On this day](https://github.com/richardwooding/tvshell-widget-onthisday) | Today's date in history from Wikipedia, with a picture |
| [Wi-Fi QR code](https://github.com/richardwooding/tvshell-widget-wifi) | A code guests scan to join your Wi-Fi |
| [Air quality and UV](https://github.com/richardwooding/tvshell-widget-airquality) | The air quality index and UV index, with today's UV by the hour |
| [Word, quote or fact of the day](https://github.com/richardwooding/tvshell-widget-daily) | A new word, quote and fact each day, from built-in lists |
| [Aquarium](https://github.com/richardwooding/tvshell-widget-aquarium) | An animated fish tank |
| [Fireplace](https://github.com/richardwooding/tvshell-widget-fireplace) | An animated fire, in a brick or stone fireplace |

To make your own, start from the
[tvshell-widget-template](https://github.com/richardwooding/tvshell-widget-template)
repo: on GitHub, **Use this template** gives you a widget repo with a build
and a release workflow. The widgets shown above were all made from it.
The manifest, sandbox and SDK are described in
[docs/widgets.md](docs/widgets.md).

## Status

An early project, in daily use on one setup: a Raspberry Pi 4 booting from
an SD card, on a Skyworth TV with a 1366×768 panel, and on a Samsung 4K TV
(the remote, and the 1080p screen mode).

**Tested on that hardware:**

| Area | What works |
| --- | --- |
| TV remote (HDMI-CEC) | Arrows, OK and Back (hold Back for Home) in the shell and in the apps; the TV wakes and switches input when tvshell starts, and tvshell notices standby |
| Streaming | YouTube, Netflix and Prime Video sign in and play, with sound over HDMI |
| Controllers | PlayStation 5 DualSense and Nintendo Switch Pro Controller, over USB and over Bluetooth (the Switch controller needs **Pair again** to reconnect) |
| Keyboard | Logitech MX Keys, including the volume and mute keys |
| Phone or laptop | Pairing with a PIN, editing the layout, the Remote tab and typing on the TV |
| Updates | Installing a release from the admin, and rolling back by itself when a new version doesn't start |
| Power and boot | Recovers from a power cut; the home screen is up about 25 s after the kernel starts |

**Not tested yet:** Disney+ (Disney's sign-in codes were rate-limited),
Xbox and 8BitDo controllers, TV makes other than Skyworth and Samsung (which buttons a TV forwards
over HDMI-CEC varies by maker), and the Raspberry Pi 5.

**Automated tests** run on every push: Go unit tests (the CEC, input and
update code against recorded frames and fakes), web unit tests, and
end-to-end tests that drive a real tvshelld and Chromium with Playwright.

Background music is planned; see [docs/roadmap.md](docs/roadmap.md).

## License

MIT
