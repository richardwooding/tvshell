import { isMessage, type FromWidget, type ToWidget } from "@richardwooding/tvshell-widget-sdk/protocol";
import type { Instance, WidgetInfo } from "./types";

// Hosts one third-party widget in a sandboxed iframe. "allow-scripts"
// without "allow-same-origin" gives the frame an opaque origin: it cannot
// read the shell's DOM, cookies or storage, nor call the API as the shell.

export class TvWidgetFrame extends HTMLElement {
  private frame?: HTMLIFrameElement;
  private ready = false;
  private queue: ToWidget[] = [];
  private info?: WidgetInfo;
  private instance?: Instance;
  private accent = "#4f8cff";
  error = "";
  onExit?: () => void;
  onUnhandled?: (key: string) => void;

  configure(info: WidgetInfo, instance: Instance, accent: string) {
    const changedSource = !this.info || this.info.id !== info.id || this.info.version !== info.version;
    const settingsChanged = JSON.stringify(this.instance?.settings ?? {}) !== JSON.stringify(instance.settings ?? {});
    this.info = info;
    this.instance = instance;
    this.accent = accent;
    if (changedSource) {
      this.load();
    } else {
      if (settingsChanged) this.send({ tvshell: 1, type: "settings", settings: instance.settings ?? {} });
      this.send({ tvshell: 1, type: "size", size: this.size() });
    }
  }

  get interactive() {
    return !!this.info?.interactive;
  }

  private size() {
    const r = this.getBoundingClientRect();
    return { w: this.instance?.w ?? 1, h: this.instance?.h ?? 1, width: r.width, height: r.height };
  }

  private load() {
    this.ready = false;
    this.queue = [];
    this.error = "";
    this.frame?.remove();
    const f = document.createElement("iframe");
    f.setAttribute("sandbox", "allow-scripts");
    f.setAttribute("allow", "");
    f.setAttribute("tabindex", "-1");
    f.setAttribute("title", this.info!.name);
    f.setAttribute("loading", "eager");
    f.src = this.info!.host;
    this.frame = f;
    this.append(f);
  }

  connectedCallback() {
    window.addEventListener("message", this.onMessage);
  }

  disconnectedCallback() {
    window.removeEventListener("message", this.onMessage);
  }

  private onMessage = (ev: MessageEvent) => {
    if (!this.frame || ev.source !== this.frame.contentWindow || !isMessage<FromWidget>(ev.data)) return;
    const m = ev.data;
    switch (m.type) {
      case "ready":
        this.ready = true;
        this.post({
          tvshell: 1,
          type: "init",
          instanceId: this.instance!.id,
          settings: this.instance!.settings ?? {},
          theme: { accent: this.accent },
          size: this.size(),
          interactive: this.interactive,
        });
        for (const q of this.queue) this.post(q);
        this.queue = [];
        break;
      case "exit":
        this.onExit?.();
        break;
      case "unhandled":
        this.onUnhandled?.(m.key);
        break;
      case "error":
        this.error = m.message;
        console.warn(`widget ${this.info?.id}: ${m.message}`);
        break;
    }
  };

  private post(m: ToWidget) {
    // The frame's origin is opaque, so "*" is the only usable target.
    this.frame?.contentWindow?.postMessage(m, "*");
  }

  send(m: ToWidget) {
    if (this.ready) this.post(m);
    else this.queue.push(m);
  }

  setFocused(focused: boolean) {
    this.send({ tvshell: 1, type: "focus", focused });
  }
  enter() {
    this.send({ tvshell: 1, type: "enter" });
  }
  exit() {
    this.send({ tvshell: 1, type: "exit" });
  }
  key(key: string) {
    this.send({ tvshell: 1, type: "key", key });
  }
  setVisible(visible: boolean) {
    this.send({ tvshell: 1, type: "visibility", visible });
  }
  private shown = true;
  /** Whether this frame's page is the one showing. Tells the widget only on a
   *  change, so it can stop timers while its page is turned away. */
  setShown(shown: boolean) {
    if (shown === this.shown) return;
    this.shown = shown;
    this.setVisible(shown);
  }
}

customElements.define("tv-widget-frame", TvWidgetFrame);
