# @richardwooding/tvshell-widget-sdk

Build widgets for [tvshell](https://github.com/richardwooding/tvshell).

```ts
import { defineWidget } from "@richardwooding/tvshell-widget-sdk";

export default defineWidget({
  mount(root, ctx) {
    const render = () => (root.textContent = `Hello, ${ctx.settings.name ?? "world"}`);
    render();
    return ctx.onSettings(render);
  },
});
```

A widget is published as a GitHub release with two assets:

- `widget.zip`, with `tvshell-widget.json` at its root, plus your built entry module;
- `widget.zip.sha256`, the hex SHA-256 of `widget.zip`.

The widget runs in a sandboxed iframe. Its only network access is `ctx.fetch`,
which goes through the TV's proxy and only reaches the hosts listed in
`permissions.hosts`. See `docs/widgets.md` in the tvshell repo for the
manifest format, and start from the
[tvshell-widget-template](https://github.com/richardwooding/tvshell-widget-template)
repo.
