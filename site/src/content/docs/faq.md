---
title: FAQ and beta notes
description: Common questions, what "beta" means for tvshell, and where to get help.
---

## What does "beta" mean?

tvshell is **beta software**. It runs every day on the TVs it's developed
on, updates itself safely (rolling back if a new version doesn't start),
and has automated tests. But it has only been tried on a few TVs and
controllers, and you may hit rough edges: a remote button that doesn't do
what you expect, a widget setting that's confusing, a slow first start.

If something goes wrong, please
[open an issue on GitHub](https://github.com/richardwooding/tvshell/issues)
and say which TV and tvshell version you have (the admin's **Device** tab
shows the version).

## Known rough edges

- **First start is slow**, two to three minutes, while it sets itself up.
  Later starts take about 25 seconds.
- **Which remote buttons work depends on your TV.** Many TVs keep Home, Menu
  and the colour buttons for themselves. Holding **Back** always goes home.
- **Switch controllers** sometimes need **Pair again** to reconnect over
  Bluetooth.
- **Netflix, Prime Video and Disney+** run as desktop websites; see
  [Streaming apps](/tvshell/apps/).
- Only tested on the **Raspberry Pi 4** so far.

## Does it cost anything? Is there tracking?

No and no. tvshell is free and open source (MIT licence). It has no
accounts, no adverts and no analytics. It talks to GitHub to check for
updates and install widgets, and each widget talks only to the sites it
lists (the weather service for the weather, your feed for headlines).

## Will it replace my TV's smart features?

It sits alongside them. tvshell is on one HDMI input; your TV's own apps are
still there. A good way to use it is as the screen that's on when nobody's
watching anything, switching to the TV's apps for films.

## Can I use it without a Raspberry Pi?

Not yet. The Raspberry Pi 4 is the supported device. Other single-board
computers may come later.

## Can my family edit the screen too?

Yes. Anyone on your home network can open the admin and pair their phone
with a PIN shown on the TV. Guests can't change anything without that PIN,
and you can remove paired devices at any time.

## How do I make a widget?

See [Make your own widget](/tvshell/widgets/make/). If you can write a
little JavaScript, it's an afternoon's work.

## Where's the code?

On GitHub at
[richardwooding/tvshell](https://github.com/richardwooding/tvshell). The
[README](https://github.com/richardwooding/tvshell#readme) covers building
it yourself.
