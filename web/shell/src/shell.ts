import { LitElement, html, nothing } from "lit";
import { repeat } from "lit/directives/repeat.js";
import { connect, getState, post, type ServerMessage } from "./api";
import { directionForKey, first, last, navigate, type Candidate, type Direction } from "./focus";
import type { App, Instance, Layout, State, WidgetInfo } from "./types";
import "./wallpaper";
import type { TvWallpaper } from "./wallpaper";
import "./widgets/clock";
import type { TvClock } from "./widgets/clock";
import { appsRow } from "./widgets/apps";
import "./widgets/music";
import type { TvMusic } from "./widgets/music";
import { music } from "./music";
import "./widget-frame";
import type { TvWidgetFrame } from "./widget-frame";

const MAX_FRAMES_PER_PAGE = 8;

const BACK_KEYS = new Set(["Escape", "Backspace", "BrowserBack", "GoBack"]);
const NEXT_KEYS = new Set(["PageDown", "MediaTrackNext"]);
const PREV_KEYS = new Set(["PageUp", "MediaTrackPrevious"]);
const MENU_KEYS = new Set(["ContextMenu", "Info", "F1"]);

interface DeviceInfo {
  hostname: string;
  version: string;
}

export class TvShell extends LitElement {
  private state?: State;
  private page = 0;
  /** Pages shown at least once. Their widgets stay loaded, hidden, when the
   *  page is turned, so coming back is instant (no iframe reload). */
  private visited = new Set<string>();
  private focused = "";
  private entered?: TvWidgetFrame;
  private pin?: { pin: string; until: number };
  private pinTimer = 0;
  private menu = false;
  private info?: DeviceInfo;
  private loadError = "";
  private readySent = false;
  private stop?: () => void;

  // Turning pages by themselves (layout.autoAdvance): the last keypress,
  // home or return from an app, and the last page turn, in ms.
  private lastInput = Date.now();
  private lastTurn = 0;
  private autoTimer = 0;

  protected createRenderRoot() {
    return this;
  }

  connectedCallback() {
    super.connectedCallback();
    window.addEventListener("keydown", this.onKey, true);
    // In the page (it has no controls, so it doesn't show) for tests and DevTools.
    if (!music.audio.isConnected) {
      music.audio.id = "tv-music";
      document.body.append(music.audio);
    }
    this.stop = connect(this.onServer, () => void this.load());
    this.autoTimer = window.setInterval(() => this.autoAdvance(), 1000);
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    window.removeEventListener("keydown", this.onKey, true);
    this.stop?.();
    clearInterval(this.autoTimer);
  }

  /**
   * Once nobody has pressed a key for layout.autoAdvance.idleSeconds, show
   * the next page every pageSeconds, wrapping round. Only on the home screen
   * itself: not while an app, the menu, the pairing PIN or an entered widget
   * is showing. Any key stops it where it is (it just counts as input).
   */
  private autoAdvance() {
    const a = this.state?.layout.autoAdvance;
    const n = this.state?.layout.pages.length ?? 0;
    const now = Date.now();
    if (!a || n < 2 || this.state!.foreground || this.entered || this.menu || this.pin) {
      this.lastTurn = 0;
      return;
    }
    if (now - this.lastInput < a.idleSeconds * 1000) {
      this.lastTurn = 0;
      return;
    }
    if (this.lastTurn === 0) {
      // Just went idle: the first turn comes a full page interval from now.
      this.lastTurn = now;
      return;
    }
    if (now - this.lastTurn < a.pageSeconds * 1000) return;
    this.lastTurn = now;
    this.setPage((this.page + 1) % n);
    this.requestUpdate();
  }

  private async load() {
    try {
      this.state = await getState();
      this.loadError = "";
      this.page = Math.min(this.page, this.state.layout.pages.length - 1);
    } catch (e) {
      this.loadError = String(e);
      setTimeout(() => void this.load(), 2000);
    }
    this.requestUpdate();
  }

  // --- server events ---------------------------------------------------

  private onServer = (m: ServerMessage) => {
    if (!this.state) return;
    switch (m.type) {
      case "layout":
        this.state.layout = m.data as Layout;
        this.page = Math.min(this.page, this.state.layout.pages.length - 1);
        break;
      case "widgets":
        this.state.widgets = m.data as WidgetInfo[];
        break;
      case "apps":
        this.state.apps = m.data as App[];
        break;
      case "foreground":
        this.state.foreground = m.data as string;
        this.lastInput = Date.now(); // opening or leaving an app is use
        break;
      case "pair": {
        const d = m.data as { pin: string; expiresIn: number };
        this.pin = { pin: d.pin, until: Date.now() + d.expiresIn * 1000 };
        clearInterval(this.pinTimer);
        this.pinTimer = window.setInterval(() => {
          if (this.pin && Date.now() > this.pin.until) {
            this.pin = undefined;
            clearInterval(this.pinTimer);
          }
          this.requestUpdate();
        }, 1000);
        break;
      }
      case "pair-done":
        this.pin = undefined;
        clearInterval(this.pinTimer);
        break;
      case "home":
        this.lastInput = Date.now();
        this.goHome();
        break;
    }
    this.requestUpdate();
  };

  private goHome() {
    this.exitWidget();
    this.menu = false;
    this.page = 0;
    this.focused = "";
  }

  // --- input -------------------------------------------------------------

  private focusables(): Candidate<string>[] {
    return [...this.querySelectorAll<HTMLElement>(".grid.on [data-focus-id]")].map((el) => ({
      item: el.dataset.focusId!,
      rect: layoutRect(el),
    }));
  }

  private el(id: string): HTMLElement | null {
    return this.querySelector(`.grid.on [data-focus-id="${CSS.escape(id)}"]`);
  }

  private onKey = (e: KeyboardEvent) => {
    this.lastInput = Date.now();
    if (!this.state) return;
    const key = e.key;
    let handled = true;

    if (this.entered) {
      if (BACK_KEYS.has(key)) this.exitWidget();
      else this.entered.key(key);
      e.preventDefault();
      return;
    }
    if (this.menu) {
      if (BACK_KEYS.has(key) || MENU_KEYS.has(key) || key === "Enter") this.menu = false;
      e.preventDefault();
      this.requestUpdate();
      return;
    }

    const dir = directionForKey(key);
    if (dir) this.move(dir);
    else if (key === "Enter" || key === " ") this.activate();
    else if (BACK_KEYS.has(key)) this.back();
    else if (NEXT_KEYS.has(key)) this.setPage(this.page + 1);
    else if (PREV_KEYS.has(key)) this.setPage(this.page - 1, "right");
    else if (MENU_KEYS.has(key)) void this.openMenu();
    else if (key === "MediaPlayPause") handled = music.toggle();
    else if (key === "MediaPlay") handled = music.play();
    else if (key === "MediaPause") handled = music.pause();
    else handled = false;

    if (handled) {
      e.preventDefault();
      this.requestUpdate();
    }
  };

  /**
   * The entered widget didn't use a key. For a navigation key, leave the
   * widget and move as if it hadn't been entered, so an entered widget never
   * makes the remote seem dead. Other keys (OK, media keys) are dropped:
   * OK would only enter the widget again.
   */
  private onUnhandled(frame: TvWidgetFrame, key: string) {
    this.lastInput = Date.now();
    if (this.entered !== frame) return;
    const dir = directionForKey(key);
    if (!dir && !NEXT_KEYS.has(key) && !PREV_KEYS.has(key) && !MENU_KEYS.has(key)) return;
    this.exitWidget();
    if (dir) this.move(dir);
    else if (NEXT_KEYS.has(key)) this.setPage(this.page + 1);
    else if (PREV_KEYS.has(key)) this.setPage(this.page - 1, "right");
    else void this.openMenu();
    this.requestUpdate();
  }

  private move(dir: Direction) {
    const cands = this.focusables();
    const cur = this.el(this.focused);
    if (!cur) {
      if (cands.length > 0) {
        this.focused = (dir === "left" ? last(cands) : first(cands)) ?? "";
        return;
      }
      // Nothing to select on this page (display-only widgets): left and
      // right still turn the page, or the user would be stuck here.
      if (dir === "right") this.setPage(this.page + 1);
      else if (dir === "left") this.setPage(this.page - 1, "right");
      return;
    }
    const next = navigate(
      layoutRect(cur),
      dir,
      cands.filter((c) => c.item !== this.focused),
    );
    if (next) this.focused = next;
    else if (dir === "right") this.setPage(this.page + 1);
    else if (dir === "left") this.setPage(this.page - 1, "right");
  }

  /** Which side of the page focus starts on after the next page change. */
  private enterFrom: "left" | "right" = "left";

  private setPage(p: number, enterFrom: "left" | "right" = "left") {
    const n = this.state!.layout.pages.length;
    if (p < 0 || p >= n || p === this.page) return;
    this.page = p;
    this.focused = "";
    this.enterFrom = enterFrom;
  }

  private activate() {
    const el = this.el(this.focused);
    if (!el) return;
    if (el.dataset.app) {
      void post(`/api/apps/${encodeURIComponent(el.dataset.app)}/launch`).catch((e) => console.error(e));
      return;
    }
    if (el instanceof HTMLElement && el.tagName === "TV-WIDGET-FRAME") {
      const f = el as TvWidgetFrame;
      if (f.interactive) {
        this.entered = f;
        f.classList.add("entered");
        f.enter();
      }
    }
  }

  private exitWidget() {
    if (!this.entered) return;
    this.entered.exit();
    this.entered.classList.remove("entered");
    this.entered = undefined;
  }

  private back() {
    if (this.page !== 0) {
      this.setPage(0);
      return;
    }
    this.focused = "";
  }

  private async openMenu() {
    this.menu = true;
    this.requestUpdate();
    try {
      const r = await fetch("/api/info");
      if (r.ok) this.info = await r.json();
    } catch {
      /* offline is fine */
    }
    this.requestUpdate();
  }

  // --- rendering -----------------------------------------------------------

  private widgetInfo(id: string): WidgetInfo | undefined {
    return this.state?.widgets?.find((w) => w.id === id);
  }

  private cell(inst: Instance, frameBudget: { n: number }) {
    const style = `grid-column:${inst.x + 1} / span ${inst.w};grid-row:${inst.y + 1} / span ${inst.h}`;
    let body: unknown;
    switch (inst.widget) {
      case "builtin:clock":
        body = html`<tv-clock .settings=${inst.settings ?? {}}></tv-clock>`;
        break;
      case "builtin:apps":
        body = appsRow(this.state!.apps, inst.settings);
        break;
      case "builtin:music":
        body = html`<tv-music></tv-music>`;
        break;
      default: {
        const info = this.widgetInfo(inst.widget);
        if (!info) {
          body = html`<div class="widget-missing">Widget ${inst.widget} is not installed</div>`;
        } else if (frameBudget.n++ >= MAX_FRAMES_PER_PAGE) {
          body = html`<div class="widget-missing">Too many widgets on this page</div>`;
        } else {
          return html`<tv-widget-frame
            class="cell widget panel"
            style=${style}
            data-instance=${inst.id}
            data-focus-id=${info.interactive ? "w:" + inst.id : nothing}
          ></tv-widget-frame>`;
        }
      }
    }
    const panel = inst.widget === "builtin:apps" ? "" : " panel";
    return html`<div class="cell${panel}" style=${style} data-instance=${inst.id}>${body}</div>`;
  }

  protected render() {
    if (!this.state) {
      return html`<div class="boot">${this.loadError ? html`<p>Waiting for tvshelld…</p>` : ""}</div>`;
    }
    const l = this.state.layout;
    const page = l.pages[this.page];
    this.visited.add(page.id);
    const ids = new Set(l.pages.map((p) => p.id));
    for (const id of this.visited) if (!ids.has(id)) this.visited.delete(id);
    const style = `grid-template-columns:repeat(${l.grid.columns},1fr);grid-template-rows:repeat(${l.grid.rows},1fr);--accent:${
      l.theme.accent ?? "#4f8cff"
    }`;
    return html`
      <tv-wallpaper></tv-wallpaper>
      ${repeat(
        l.pages.filter((p) => this.visited.has(p.id)),
        (p) => p.id,
        (p) => {
          const budget = { n: 0 };
          return html`<main class=${p.id === page.id ? "grid on" : "grid"} data-page=${p.id} style=${style}>
            ${repeat(
              p.widgets,
              (w) => w.id,
              (w) => this.cell(w, budget),
            )}
          </main>`;
        },
      )}
      ${l.pages.length > 1
        ? html`<nav class="dots">
            ${l.pages.map((p, i) => html`<span class=${i === this.page ? "on" : ""} title=${p.name}></span>`)}
          </nav>`
        : nothing}
      ${this.pin
        ? html`<div class="overlay pin">
            <div class="card">
              <h2>Pair a device</h2>
              <p>Enter this PIN in the browser that asked to pair:</p>
              <div class="pin-code">${this.pin.pin}</div>
              <p class="muted">Expires in ${Math.max(0, Math.ceil((this.pin.until - Date.now()) / 1000))}s</p>
            </div>
          </div>`
        : nothing}
      ${this.menu
        ? html`<div class="overlay">
            <div class="card">
              <h2>tvshell</h2>
              <p>To edit this screen, open this address on a phone or computer on the same network:</p>
              <div class="url">http://${this.info?.hostname ?? location.hostname}.local/admin/</div>
              <p class="muted">Version ${this.info?.version ?? this.state.version}</p>
              <p class="muted">Press Back to close</p>
            </div>
          </div>`
        : nothing}
    `;
  }

  protected updated() {
    if (!this.state) return;
    const l = this.state.layout;
    const page = l.pages[this.page];
    const wp = this.querySelector<TvWallpaper>("tv-wallpaper");
    wp?.set(page.wallpaper ?? l.wallpaper);

    for (const clock of this.querySelectorAll<TvClock>("tv-clock")) clock.requestUpdate();

    const station = page.music ? l.music?.stations.find((st) => st.id === page.music) : undefined;
    music.setAway(!!this.state.foreground);
    music.set(station, l.music?.volume ?? 0.6);
    for (const m of this.querySelectorAll<TvMusic>("tv-music")) {
      const own = l.pages.find((p) => p.id === m.closest<HTMLElement>(".grid")?.dataset.page);
      m.stationId = own?.music ?? "";
      m.requestUpdate();
    }

    for (const f of this.querySelectorAll<TvWidgetFrame>("tv-widget-frame")) {
      const grid = f.closest<HTMLElement>(".grid");
      const own = l.pages.find((p) => p.id === grid?.dataset.page);
      const inst = own?.widgets.find((w) => w.id === f.dataset.instance);
      f.setShown(!!grid?.classList.contains("on"));
      const info = inst && this.widgetInfo(inst.widget);
      if (inst && info) {
        f.configure(info, inst, l.theme.accent ?? "#4f8cff");
        f.onExit = () => {
          this.exitWidget();
          this.requestUpdate();
        };
        f.onUnhandled = (key) => this.onUnhandled(f, key);
      }
    }
    if (this.entered && !this.entered.isConnected) this.entered = undefined;

    // Keep focus valid.
    if (!this.focused || !this.el(this.focused)) {
      const cands = this.focusables();
      const firstId = this.enterFrom === "right" ? last(cands) : first(cands);
      if (firstId && firstId !== this.focused) {
        this.focused = firstId;
      }
      this.enterFrom = "left";
    }
    for (const el of this.querySelectorAll<HTMLElement>(".grid [data-focus-id]")) {
      // Only the showing page can hold focus; hidden pages drop theirs.
      const on = el.dataset.focusId === this.focused && !!el.closest(".grid.on");
      if (el.classList.contains("focused") !== on) {
        el.classList.toggle("focused", on);
        if (el.tagName === "TV-WIDGET-FRAME") (el as TvWidgetFrame).setFocused(on);
      }
    }

    if (!this.readySent) {
      this.readySent = true;
      requestAnimationFrame(() =>
        requestAnimationFrame(() => void post("/api/ready").catch(() => (this.readySent = false))),
      );
    }
  }
}

customElements.define("tv-shell", TvShell);

/**
 * Where an element sits on screen without its transform. The focused tile
 * is scaled up (with a short transition), so its box, and the box of a tile
 * still shrinking back, are a few pixels off; comparing those put Home on
 * the wrong tile when it came in mid-animation. Assumes a centred scale,
 * which is all the focus style uses.
 */
function layoutRect(el: HTMLElement): { x: number; y: number; w: number; h: number } {
  const r = el.getBoundingClientRect();
  const t = getComputedStyle(el).transform;
  if (t && t !== "none") {
    const m = new DOMMatrixReadOnly(t);
    if (m.a > 0 && m.d > 0) {
      const w = r.width / m.a;
      const h = r.height / m.d;
      return { x: r.left + (r.width - w) / 2, y: r.top + (r.height - h) / 2, w, h };
    }
  }
  return { x: r.left, y: r.top, w: r.width, h: r.height };
}
