---
title: Remote and controllers
description: Drive tvshell with your TV remote, a game controller, a keyboard or your phone.
---

tvshell is built to be used from the sofa. The remote that came with your
TV drives it through **HDMI-CEC**, a standard way for devices on HDMI to
pass remote presses along. Game controllers, keyboards and the admin's
on-screen remote work too.

## Buttons

| Action | TV remote | Game controller | Keyboard |
| --- | --- | --- | --- |
| Move | arrows | D-pad or left stick | arrows |
| Select | OK | A / Cross | Enter |
| Back | Back or Exit | B / Circle | Esc |
| Home (from any app) | Home, or **hold Back** | Guide / PS / Home | Home, or hold Esc |
| Next or previous page | ⏭ / ⏮ | RB / LB (R / L) | Page Down / Page Up |
| Menu | Menu | Start / + | Context-menu key |
| Volume and mute | your TV handles them | — | volume and mute keys |

Each controller works the way its own console does: Xbox **A**,
PlayStation **✕** and Nintendo **A** select. Holding a direction repeats it.

**Holding Back always takes you home**, even on TVs that keep their Home
button to themselves (many do, along with Menu and the colour buttons).

## If the remote does nothing

- Turn on HDMI-CEC in your TV's settings. Every maker names it differently:
  Samsung **Anynet+**, LG **SimpLink**, Sony **Bravia Sync**, Philips
  **EasyLink**, Panasonic **VIERA Link**, Toshiba **CE-Link**.
- On a **Samsung**, remove the Pi from **Universal Remote** if it's listed
  there; otherwise the TV tries to control it by infrared instead.
- Either of the Pi's HDMI ports works.

Tested so far on Samsung and Skyworth TVs. Which buttons a TV passes along
varies by maker, so please [report how yours behaves](https://github.com/richardwooding/tvshell/issues).

## Game controllers

Plug a controller in with a USB cable and it just works. To go wireless,
pair it over Bluetooth from the admin: **Device → Bluetooth controllers →
Pair a controller**. A paired PlayStation controller reconnects when you
press its PS button. Switch controllers pair, but sometimes can't reconnect
later; **Pair again** in the admin fixes that in one step.

Tested: PlayStation 5 DualSense and Nintendo Switch Pro Controller. Xbox and
8BitDo controllers should work but haven't been tried yet.

## Keyboards

Any USB or Bluetooth keyboard works, including the volume and mute keys,
which change the TV's volume through HDMI-CEC. A keyboard makes signing in
to apps quicker.

## Your phone

The admin's **Remote** tab is a full remote control, with a live picture of
the TV and a **Type on the TV** box for entering text. See
[Using the admin](/tvshell/admin/#remote-see-the-tv-and-control-it).
