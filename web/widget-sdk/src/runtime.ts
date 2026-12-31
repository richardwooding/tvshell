// The widget runtime, served by tvshelld at /sdk/runtime.js and loaded by the
// host page inside each widget's sandboxed iframe. It imports the widget's
// entry module and bridges it to the shell over postMessage.

import { registeredWidget, type Unsubscribe, type WidgetContext } from "./index";
import { isMessage, type FromWidget, type Size, type Theme, type ToWidget } from "./protocol";

export interface BootConfig {
  id: string;
  version: string;
  entry: string;
  base: string;
  proxy: string;
  token: string;
}

type Listener<T> = (v: T) => void;

class Emitter<T> {
  private ls = new Set<Listener<T>>();
  on(cb: Listener<T>): Unsubscribe {
    this.ls.add(cb);
    return () => this.ls.delete(cb);
  }
  emit(v: T) {
    this.emitAll(v);
  }
  /** Calls every listener and returns what each returned. */
  emitAll(v: T): unknown[] {
    const out: unknown[] = [];
    for (const l of this.ls) {
      try {
        out.push((l as (v: T) => unknown)(v));
      } catch (e) {
        console.error(e);
        out.push(undefined); // a failing listener still had the key
      }
    }
    return out;
  }
}

function post(msg: FromWidget) {
  window.parent.postMessage(msg, "*");
}

export async function boot(cfg: BootConfig): Promise<void> {
  const settingsE = new Emitter<Record<string, unknown>>();
  const sizeE = new Emitter<Size>();
  const focusE = new Emitter<boolean>();
  const enterE = new Emitter<void>();
  const exitE = new Emitter<void>();
  const keyE = new Emitter<string>();
  const visE = new Emitter<boolean>();

  let init: Extract<ToWidget, { type: "init" }> | undefined;
  let resolveInit!: () => void;
  const initP = new Promise<void>((r) => (resolveInit = r));

  window.addEventListener("message", (ev) => {
    if (ev.source !== window.parent || !isMessage<ToWidget>(ev.data)) return;
    const m = ev.data;
    switch (m.type) {
      case "init":
        init = m;
        resolveInit();
        break;
      case "settings":
        if (init) init.settings = m.settings;
        settingsE.emit(m.settings);
        break;
      case "size":
        if (init) init.size = m.size;
        sizeE.emit(m.size);
        break;
      case "focus":
        focusE.emit(m.focused);
        break;
      case "enter":
        enterE.emit();
        break;
      case "exit":
        exitE.emit();
        break;
      case "key": {
        // Unhandled only if no listener used it (false from every one; a
        // widget without listeners uses nothing). Nothing returned counts
        // as handled, as before.
        const results = keyE.emitAll(m.key);
        if (results.every((r) => r === false)) post({ tvshell: 1, type: "unhandled", key: m.key });
        break;
      }
      case "visibility":
        visE.emit(m.visible);
        break;
    }
  });

  window.addEventListener("error", (e) => post({ tvshell: 1, type: "error", message: String(e.message) }));
  window.addEventListener("unhandledrejection", (e) =>
    post({ tvshell: 1, type: "error", message: String(e.reason) }),
  );

  post({ tvshell: 1, type: "ready" });

  let mod: unknown;
  try {
    mod = await import(/* @vite-ignore */ cfg.entry);
  } catch (e) {
    post({ tvshell: 1, type: "error", message: `failed to load ${cfg.entry}: ${e}` });
    return;
  }
  const def = registeredWidget(mod);
  if (!def) {
    post({ tvshell: 1, type: "error", message: "entry module did not call defineWidget()" });
    return;
  }
  await initP;
  const i = init!;

  const ctx: WidgetContext = {
    id: cfg.id,
    instanceId: i.instanceId,
    get settings() {
      return i.settings;
    },
    get theme(): Theme {
      return i.theme;
    },
    get size() {
      return i.size;
    },
    interactive: i.interactive,
    onSettings: (cb) => settingsE.on(cb),
    onSize: (cb) => sizeE.on(cb),
    onFocus: (cb) => focusE.on(cb),
    onEnter: (cb) => enterE.on(cb),
    onExit: (cb) => exitE.on(cb),
    onKey: (cb) => keyE.on(cb),
    onVisibility: (cb) => visE.on(cb),
    exit: () => post({ tvshell: 1, type: "exit" }),
    fetch: (url, init) =>
      fetch(`${cfg.proxy}?url=${encodeURIComponent(url)}`, {
        headers: { ...(init?.headers ?? {}), "X-Tvshell-Widget": cfg.token },
      }),
    asset: (p) => new URL(p.replace(/^\/+/, ""), cfg.base).href,
  };

  document.documentElement.style.setProperty("--tv-accent", i.theme.accent);
  const root = document.createElement("div");
  root.id = "widget-root";
  root.style.cssText = "width:100%;height:100%";
  document.body.append(root);
  try {
    await def.mount(root, ctx);
    post({ tvshell: 1, type: "mounted" });
  } catch (e) {
    post({ tvshell: 1, type: "error", message: `mount failed: ${e}` });
  }
}
