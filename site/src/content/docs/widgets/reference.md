---
title: Widget reference
description: The widget manifest, the SDK, styling and the sandbox rules.
---

A widget is a small web app that tvshell runs inside a tile on the home
screen. Each widget lives in its own GitHub repository and is installed from
a release.

## Publishing

A release must have two assets:

| Asset | Contents |
| --- | --- |
| `widget.zip` | `tvshell-widget.json` at the root, plus the entry module and any assets |
| `widget.zip.sha256` | The hex SHA-256 of `widget.zip` (the output of `sha256sum` is fine) |

tvshell downloads both, checks the hash, and validates the manifest. It
rejects archives with paths that escape the bundle, links, more than 2000
files, or more than 64 MiB unpacked. Install with `owner/repo` (latest
release) or `owner/repo@v1.2.0` on the **Widgets** tab of the admin page.
The [tvshell-widget-template](https://github.com/richardwooding/tvshell-widget-template)
repo includes a release workflow that builds and uploads both assets when you push a tag.

## Manifest: `tvshell-widget.json`

```json
{
  "id": "io.github.alice.weather",
  "name": "Weather",
  "version": "1.2.0",
  "description": "Current temperature",
  "entry": "dist/index.js",
  "sizes": [{ "w": 6, "h": 3 }, { "w": 4, "h": 3 }],
  "interactive": false,
  "minRefreshSeconds": 600,
  "permissions": { "hosts": ["api.open-meteo.com", "*.tile.example.org"] },
  "settings": {
    "type": "object",
    "required": ["city"],
    "properties": {
      "city": { "type": "string", "title": "City" },
      "units": { "type": "string", "enum": ["metric", "imperial"], "default": "metric" }
    }
  }
}
```

| Field | Rules |
| --- | --- |
| `id` | Reverse-DNS style, lower case. `builtin*` is reserved. |
| `version` | Semver. |
| `entry` | ES module (`.js`/`.mjs`), a clean relative path inside the bundle. |
| `sizes` | Allowed spans on the 24×14 grid. The first is the default. |
| `interactive` | If true, the tile can be focused, and OK sends keys to the widget until Back. |
| `permissions.hosts` | DNS names `ctx.fetch` may reach. `*.example.org` matches subdomains. IP addresses aren't allowed. |
| `permissions.settingsHosts` | Names of string settings that hold https URLs, one per line (feeds, calendars). `ctx.fetch` may also reach the hosts of the URLs the user entered there. `webcal://` counts as `https://`. |
| `settings` | A JSON Schema object. The editor builds a form from properties of type string, number, integer and boolean, with `enum`, `default`, `minimum`, `maximum`, `title` and `description`. |

### Field formats

Set `format` on a string property to change its editor field:

| `format` | Field | Value |
| --- | --- | --- |
| `textarea` | Multi-line box | Text; use one item per line for lists |
| `password` | Hidden text | Text, e.g. a private calendar link |
| `date` | Date picker | `2027-01-31` |
| `date-time` | Date and time picker | `2027-01-31T18:30`, local time, no zone |

## Look

The home screen draws a card (a translucent dark panel with rounded
corners) behind every widget, so leave your page background transparent.
The frame's `body` is a size container: size text and spacing with
container units (`cqh`, `cqw`, `cqmin`) so the widget scales with its tile.
The frame defines these CSS variables:

| Variable | Use |
| --- | --- |
| `--tv-text`, `--tv-muted` | Main and secondary text colours |
| `--tv-accent` | The theme's accent colour |
| `--tv-font` | The shell's font stack (already the default font) |
| `--tv-gap` | Standard padding inside the card |

## Code

```ts
import { defineWidget } from "@richardwooding/tvshell-widget-sdk";

export default defineWidget({
  mount(root, ctx) {
    const render = () => (root.textContent = `Hello ${ctx.settings.city}`);
    render();
    return ctx.onSettings(render); // cleanup
  },
});
```

`ctx` provides:

| Member | Purpose |
| --- | --- |
| `settings`, `onSettings(cb)` | Instance settings; called again when they're edited and saved. |
| `size`, `onSize(cb)` | Grid span and pixel size. |
| `theme` | `{ accent }`; also exposed as the CSS variable `--tv-accent`. |
| `onVisibility(cb)` | The page was shown or hidden (turned away from and back to; the widget stays loaded). Stop timers while hidden. |
| `onFocus(cb)` | The tile gained or lost the focus ring. |
| `onEnter(cb)`, `onExit(cb)`, `onKey(cb)`, `exit()` | Interactive widgets: keys arrive as DOM key names (`ArrowUp`, `Enter`, `MediaPlayPause`…). Return `false` from the `onKey` callback for a key you don't use (Left and Right in a vertical list, anything while there's nothing to move through): the shell leaves the widget and moves as usual, so the remote never seems dead. Call `exit()` to give control back yourself. |
| `fetch(url)` | GET through the TV's proxy, allowed only for `permissions.hosts`. |
| `asset(path)` | URL of a file in your bundle. |

Bundle the SDK into your entry module (the template does this with Vite). It
is tiny and has no dependencies.

## Sandbox

The widget runs in `<iframe sandbox="allow-scripts">` with an opaque
origin. It can't read the shell's DOM, cookies or storage, can't call the
tvshell API, and can't open popups or navigate the top window. The host
page's Content-Security-Policy allows scripts and styles only from your
bundle, network access only through the proxy, and images and media from
your bundle, `data:`/`blob:` and your declared hosts. The proxy refuses
private and LAN addresses, never forwards cookies in either direction, and
allows 120 requests a minute per widget.

## Testing locally

`npm run pack` in the template builds `widget.zip`. During development,
point a throwaway tvshelld at a fake release server with
`githubAPI: http://127.0.0.1:PORT` in its config, the way the end-to-end test
in [`web/e2e/tvshell.spec.ts`](https://github.com/richardwooding/tvshell/blob/main/web/e2e/tvshell.spec.ts) does.
