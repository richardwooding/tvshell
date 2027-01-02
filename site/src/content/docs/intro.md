---
title: What is tvshell?
description: What tvshell is for, what you need, and what it isn't.
---

tvshell is a home screen for your TV. It runs on a small computer, a
**Raspberry Pi**, that plugs into one of your TV's HDMI ports. When you
switch to it, instead of a wall of adverts and "recommended" shows, you see
a screen you arranged yourself: the time, the weather, what's on your
calendar, headlines from sites you actually read, a slideshow of your
photos, or just a calm aquarium.

![The tvshell home screen: a clock, the weather, a fact of the day and a row of apps](../../assets/tv/home.jpg)

## The idea: you're in charge of the screen

Everything on a tvshell screen is a **widget**: a small tile that shows one
thing. You choose which widgets to install, where they go, how big they
are, and what they show (which city's weather, which news feed, which
calendar). You can have several **pages** of widgets and flick between
them with the remote.

There are [fourteen ready-made widgets](/tvshell/widgets/) to start with,
and [making your own](/tvshell/widgets/make/) is deliberately easy: a
widget is a little web page that lives in its own GitHub repository.

## What you need

- A **Raspberry Pi 4** (tested on the 4 GB model) with its power supply. Use
  the official 5 V / 3 A supply, or one as good: weak supplies cause
  slowdowns and random restarts.
- A **microSD card**, 16 GB or bigger.
- A **micro-HDMI to HDMI cable** for the TV.
- A **TV with HDMI-CEC** (almost all TVs from the last ten years; Samsung
  calls it Anynet+, LG SimpLink, Sony Bravia Sync) so your remote works.
- A **home network** (Wi-Fi or a cable) and a phone or computer to set it up.

The Raspberry Pi 5 is likely to work but hasn't been tested yet.

## What tvshell isn't

- **Not a replacement for your TV's streaming apps.** tvshell can open
  YouTube (very well), Netflix, Prime Video and Disney+, but the last three
  run as their desktop websites, so your TV's own apps are usually nicer.
  See [Streaming apps](/tvshell/apps/).
- **Not a media centre.** It doesn't play films from a hard drive; Kodi and
  Plex do that well.
- **Not finished.** tvshell is [beta software](/tvshell/faq/#what-does-beta-mean).

## How it works, briefly

The Pi starts straight into a full-screen browser showing the home screen.
A small program, `tvshelld`, listens to your TV remote, game controllers and
keyboard, runs the admin page you use from your phone, and installs and
updates widgets. Widgets run in a locked-down sandbox: each one can only
reach the websites it declares, and can't see anything else on your TV or
your network. If you're curious, the
[architecture notes](https://github.com/richardwooding/tvshell/blob/main/docs/architecture.md)
go deeper.
