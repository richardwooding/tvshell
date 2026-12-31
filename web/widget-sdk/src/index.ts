// @richardwooding/tvshell-widget-sdk: build widgets for tvshell.
//
//   import { defineWidget } from "@richardwooding/tvshell-widget-sdk";
//
//   export default defineWidget({
//     mount(root, ctx) {
//       root.textContent = `Hello from ${ctx.settings.name ?? "tvshell"}`;
//       return ctx.onSettings((s) => (root.textContent = `Hello ${s.name}`));
//     },
//   });
//
// The widget runs in a sandboxed iframe with no network access except
// ctx.fetch, which goes through the TV's proxy and only reaches the hosts
// listed in permissions.hosts of tvshell-widget.json.

import type { Size, Theme } from "./protocol";

export type { Size, Theme } from "./protocol";

export type Unsubscribe = () => void;

export interface WidgetContext {
  /** The widget id from the manifest. */
  readonly id: string;
  /** This placement's id in the layout. */
  readonly instanceId: string;
  /** Current settings (validated against the manifest's JSON Schema by the editor). */
  readonly settings: Readonly<Record<string, unknown>>;
  readonly theme: Theme;
  readonly size: Size;
  /** True when the manifest declares the widget interactive. */
  readonly interactive: boolean;

  onSettings(cb: (settings: Record<string, unknown>) => void): Unsubscribe;
  onSize(cb: (size: Size) => void): Unsubscribe;
  /** The tile gained or lost the shell's focus ring. */
  onFocus(cb: (focused: boolean) => void): Unsubscribe;
  /** Interactive widgets: the user pressed OK on the tile and keys now come to you. */
  onEnter(cb: () => void): Unsubscribe;
  /** Interactive widgets: keys go back to the shell (Back was pressed or you called exit()). */
  onExit(cb: () => void): Unsubscribe;
  /**
   * Interactive widgets: a key while entered. Keys are DOM key names such
   * as "ArrowUp", "Enter", "MediaPlayPause".
   *
   * Return false for a key you don't use (Left and Right in a vertical list,
   * anything while there is nothing to move through): the shell then leaves
   * the widget and handles the key itself, so the remote never seems dead.
   * Returning nothing counts as handled. A widget with no key listener
   * passes every key back.
   */
  onKey(cb: (key: string) => boolean | void): Unsubscribe;
  /** The page holding the widget was shown or hidden; pause work when hidden. */
  onVisibility(cb: (visible: boolean) => void): Unsubscribe;

  /** Give keys back to the shell. */
  exit(): void;
  /** Fetch through the tvshell proxy. Only GET is supported. */
  fetch(url: string, init?: { headers?: Record<string, string> }): Promise<Response>;
  /** URL of a file in your bundle, relative to the bundle root. */
  asset(path: string): string;
}

export interface WidgetDefinition {
  /**
   * Render into root. Return a cleanup function (or a promise of one) if
   * you hold timers or subscriptions.
   */
  mount(
    root: HTMLElement,
    ctx: WidgetContext,
  ): void | Unsubscribe | Promise<void | Unsubscribe>;
}

const GLOBAL_KEY = "__tvshellWidget";

/** Register the widget. Export the result as the module's default export. */
export function defineWidget(def: WidgetDefinition): WidgetDefinition {
  (globalThis as Record<string, unknown>)[GLOBAL_KEY] = def;
  return def;
}

/** @internal used by the runtime */
export function registeredWidget(mod: unknown): WidgetDefinition | undefined {
  const fromModule = (mod as { default?: WidgetDefinition } | undefined)?.default;
  if (fromModule && typeof fromModule.mount === "function") return fromModule;
  const g = (globalThis as Record<string, unknown>)[GLOBAL_KEY] as WidgetDefinition | undefined;
  return g && typeof g.mount === "function" ? g : undefined;
}
