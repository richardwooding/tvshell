import { LitElement, html, nothing } from "lit";
import type { App, Layout, State, Wallpaper, WidgetInfo } from "../../shell/src/types";
import { ApiError, api } from "./api";
import { builtins, presetShaders, type Placeable } from "./builtins";
import "./layout-editor";
import { addStation, removeStation, renameStation, setPageMusic, setVolume, MAX_STATIONS } from "./music";
import { markdown } from "./markdown";
import { asObjectSchema } from "./schema";

type Tab = "layout" | "wallpaper" | "music" | "widgets" | "apps" | "remote" | "device";

interface WallpaperItem {
  name: string;
  kind: "image" | "video";
  url: string;
  size: number;
}

interface Device {
  id: string;
  name: string;
  created: string;
  lastSeen?: string;
  current: boolean;
}

/** Nintendo Switch controllers, which often don't reconnect over Bluetooth on Linux. */
function nintendo(d: BtDevice): boolean {
  return /pro controller|joy-con|nintendo/i.test(d.name);
}

/** "just now", "5 minutes ago", "3 days ago"; a date beyond a month. */
function ago(iso: string | undefined): string {
  if (!iso) return "unknown";
  const t = new Date(iso);
  const s = (Date.now() - t.getTime()) / 1000;
  if (s < 90) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} minutes ago`;
  if (s < 2 * 3600) return "an hour ago";
  if (s < 86400) return `${Math.round(s / 3600)} hours ago`;
  if (s < 2 * 86400) return "yesterday";
  if (s < 30 * 86400) return `${Math.round(s / 86400)} days ago`;
  return t.toLocaleDateString();
}

interface UpdateStatus {
  current: string;
  dev: boolean;
  supported: boolean;
  auto: boolean;
  checking: boolean;
  lastCheck?: string;
  checkError?: string;
  latest?: { version: string; notes: string; url: string; published: string; hasAsset: boolean };
  available: boolean;
  requested?: string;
  install?: { state: string; version: string; from?: string; message?: string; at: string };
}

const installSteps: [string, string][] = [
  ["requested", "Starting"],
  ["downloading", "Downloading and checking"],
  ["installing", "Installing"],
  ["restarting", "Restarting the home screen"],
];

interface BtDevice {
  address: string;
  name: string;
  kind?: "controller" | "keyboard" | "pointer";
  paired: boolean;
  connected: boolean;
  battery?: number;
  pairing?: boolean;
}

interface BtStatus {
  available: boolean;
  powered: boolean;
  scanning: boolean;
  devices: BtDevice[];
}

interface Info {
  version: string;
  hostname: string;
  uptime: string;
  foreground: string;
  clients: number;
  screenView?: boolean;
}

const REMOTE_KEYS: Record<string, string> = {
  ArrowUp: "up",
  ArrowDown: "down",
  ArrowLeft: "left",
  ArrowRight: "right",
  Enter: "ok",
  Escape: "back",
  Backspace: "back",
  h: "home",
  m: "menu",
  " ": "playpause",
  PageDown: "next",
  PageUp: "previous",
};

export class TvAdmin extends LitElement {
  private tab: Tab = "layout";
  private paired?: boolean;
  /** This browser holds a session it can sign out of (not the TV itself). */
  private signedIn = false;
  private devices?: Device[];
  private upd?: UpdateStatus;
  private updPolling = false;
  private updError = "";
  /** The version this page was loaded from, to reload after an update. */
  private loadedVersion = "";
  private bt?: BtStatus;
  private btPolling = false;
  /** Addresses being paired from this browser. */
  private btBusy = new Set<string>();
  private btError = "";
  /** Controllers being paired again: paired automatically when they show up in the search. */
  private btRepair = new Set<string>();
  private pinRequested = false;
  private state?: State;
  private draft?: Layout;
  private dirty = false;
  private busy = false;
  private message = "";
  private error = "";
  private wallpapers: WallpaperItem[] = [];
  /** Latest release tag per installed widget, once checked. */
  private latest: Record<string, string> = {};
  private info?: Info;
  private typeText = "";
  private typeHidden = false;
  private ws?: WebSocket;

  protected createRenderRoot() {
    return this;
  }

  connectedCallback() {
    super.connectedCallback();
    void this.start();
    window.addEventListener("keydown", this.onRemoteKey);
    window.addEventListener("keyup", this.onRemoteKeyUp);
    window.addEventListener("blur", this.onBlur);
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    window.removeEventListener("keydown", this.onRemoteKey);
    window.removeEventListener("keyup", this.onRemoteKeyUp);
    window.removeEventListener("blur", this.onBlur);
    this.ws?.close();
    this.live = false;
  }

  // --- screen view (Remote tab) ---

  private screenURL = "";
  private screenAt = "";
  private screenError = "";
  private live = false;
  private grabbing = false;

  /** Fetches one screenshot of the TV. */
  private async grabScreen() {
    if (this.grabbing) return;
    this.grabbing = true;
    try {
      const r = await fetch("/api/screen", { credentials: "same-origin", cache: "no-store" });
      if (!r.ok) {
        const body = (await r.json().catch(() => ({}))) as { error?: string };
        throw new Error(body.error ?? r.statusText);
      }
      const url = URL.createObjectURL(await r.blob());
      if (this.screenURL) URL.revokeObjectURL(this.screenURL);
      this.screenURL = url;
      this.screenAt = new Date().toLocaleTimeString();
      this.screenError = "";
    } catch (e) {
      this.screenError = e instanceof Error ? e.message : String(e);
      this.live = false;
    } finally {
      this.grabbing = false;
      this.requestUpdate();
    }
  }

  /** Live view: a new screenshot about once a second, only while the Remote tab is open and visible. */
  private async runLive() {
    this.live = true;
    this.requestUpdate();
    while (this.live && this.tab === "remote" && this.isConnected) {
      if (document.visibilityState === "visible") await this.grabScreen();
      await new Promise((r) => setTimeout(r, 1000));
    }
    this.live = false;
    this.requestUpdate();
  }

  private viewScreen() {
    if (!this.info) {
      void api
        .get<Info>("/api/info")
        .then((i) => {
          this.info = i;
          this.requestUpdate();
        })
        .catch((e) => this.fail(e));
      return nothing;
    }
    if (!this.info.screenView) return nothing;
    return html`<section class="screen">
      <div class="screen-frame">
        ${this.screenURL
          ? html`<img src=${this.screenURL} alt="What's on the TV" />`
          : html`<p class="muted">See what's on the TV from anywhere on your network.</p>`}
      </div>
      <div class="row">
        <button ?disabled=${this.live || this.grabbing} @click=${() => this.grabScreen()}>Screenshot</button>
        ${this.live
          ? html`<button class="ghost" @click=${() => ((this.live = false), this.requestUpdate())}>Stop live view</button>`
          : html`<button class="ghost" @click=${() => this.runLive()}>Live view</button>`}
        ${this.screenAt ? html`<span class="muted small">${this.live ? "Live · " : ""}${this.screenAt}</span>` : nothing}
      </div>
      ${this.screenError ? html`<p class="error small">${this.screenError}</p>` : nothing}
      <p class="muted small">
        Netflix, Prime Video and Disney+ protect their video, so it shows as black here. Live view
        updates about once a second and stops when you leave this tab.
      </p>
    </section>`;
  }

  private async start() {
    const s = await api.get<{ paired: boolean; signedIn?: boolean }>("/api/pair/status");
    this.paired = s.paired;
    this.signedIn = !!s.signedIn;
    if (this.paired) await this.reload();
    this.requestUpdate();
  }

  private async reload() {
    try {
      this.state = await api.get<State>("/api/state");
      if (!this.dirty) this.draft = structuredClone(this.state.layout);
      this.wallpapers = await api.get<WallpaperItem[]>("/api/wallpapers");
      this.connectWS();
    } catch (e) {
      this.fail(e);
    }
    this.requestUpdate();
  }

  private connectWS() {
    if (this.ws) return;
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    const ws = new WebSocket(`${proto}//${location.host}/ws`);
    ws.onmessage = (ev) => {
      const m = JSON.parse(ev.data) as { type: string; data?: unknown };
      if (!this.state) return;
      if (m.type === "layout") {
        this.state.layout = m.data as Layout;
        if (!this.dirty) this.draft = structuredClone(this.state.layout);
        else this.message = "The layout was changed from another browser. Saving will report a conflict.";
      } else if (m.type === "widgets") {
        this.state.widgets = m.data as WidgetInfo[];
      } else if (m.type === "apps") {
        // Shown or hidden from another browser: refresh the full list.
        this.state.apps = m.data as App[];
        if (this.allApps) void this.loadApps();
      } else if (m.type === "foreground") {
        this.state.foreground = m.data as string;
      }
      this.requestUpdate();
    };
    ws.onclose = (ev) => {
      this.ws = undefined;
      // 1008: the server dropped this browser because it was forgotten.
      if (ev.code === 1008) {
        this.signedOut("This browser was signed out from another device. Pair again to continue.");
        return;
      }
      setTimeout(() => this.paired && this.connectWS(), 3000);
    };
    this.ws = ws;
  }

  /** Back to the pairing screen after this browser's session ended. */
  private signedOut(message: string) {
    this.paired = false;
    this.signedIn = false;
    this.pinRequested = false;
    this.state = undefined;
    this.draft = undefined;
    this.dirty = false;
    this.devices = undefined;
    this.bt = undefined;
    this.upd = undefined;
    this.info = undefined;
    this.live = false;
    this.error = "";
    this.message = message;
    this.dropWS();
    this.requestUpdate();
  }

  /** Closes the live connection without treating it as a remote sign-out. */
  private dropWS() {
    const ws = this.ws;
    this.ws = undefined;
    if (ws) {
      ws.onclose = null;
      ws.close();
    }
  }

  private unsavedWarning() {
    return this.dirty ? " Unsaved layout changes will be lost." : "";
  }

  private async signOut() {
    if (!confirm(`Sign out this browser? You'll need a new PIN from the TV to come back.${this.unsavedWarning()}`)) return;
    try {
      this.dropWS(); // the server is about to close it
      await api.send("POST", "/api/pair/signout");
      this.signedOut("Signed out.");
    } catch (e) {
      this.fail(e);
      if (this.paired) this.connectWS(); // if it was dropped for a sign-out that failed
    }
  }

  private async loadDevices() {
    try {
      this.devices = await api.get<Device[]>("/api/devices");
    } catch (e) {
      this.fail(e);
    }
    this.requestUpdate();
  }

  private async forgetDevice(d: Device) {
    const q = d.current
      ? `Forget this browser (${d.name})? It's the one you're using, so you'll be signed out.${this.unsavedWarning()}`
      : `Forget ${d.name}? It will need a new PIN from the TV to use the admin again.`;
    if (!confirm(q)) return;
    try {
      if (d.current) this.dropWS();
      await api.send("DELETE", `/api/devices/${encodeURIComponent(d.id)}`);
      if (d.current) {
        this.signedOut("This browser was forgotten. Pair again to continue.");
        return;
      }
      this.message = `Forgot ${d.name}.`;
      await this.loadDevices();
    } catch (e) {
      this.fail(e);
      if (this.paired) this.connectWS(); // if it was dropped for a sign-out that failed
    }
  }

  private async forgetAll() {
    const n = this.devices?.length ?? 0;
    const self = this.signedIn ? ", including this one" : "";
    if (
      !confirm(
        `Forget all ${n} paired device${n === 1 ? "" : "s"}? Every phone and computer${self} will need a new PIN from the TV.${this.signedIn ? this.unsavedWarning() : ""}`,
      )
    )
      return;
    try {
      if (this.signedIn) this.dropWS();
      await api.send("DELETE", "/api/devices");
      if (this.signedIn) {
        this.signedOut("All paired devices were forgotten, including this browser. Pair again to continue.");
        return;
      }
      this.message = "Forgot all paired devices.";
      await this.loadDevices();
    } catch (e) {
      this.fail(e);
      if (this.paired) this.connectWS(); // if it was dropped for a sign-out that failed
    }
  }

  // --- Software update (Device tab) ---

  private updInProgress(u = this.upd) {
    if (!u) return false;
    if (u.requested) return true;
    const i = u.install;
    return !!i && !["done", "failed", "rolled-back"].includes(i.state) && Date.now() - Date.parse(i.at) < 20 * 60_000;
  }

  private async loadUpdate() {
    try {
      this.upd = await api.get<UpdateStatus>("/api/update");
      this.loadedVersion ||= this.upd.current;
      this.updError = "";
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return this.fail(e);
      // While tvshell restarts during an update the request fails; keep quiet then.
      if (!this.updInProgress()) this.updError = e instanceof Error ? e.message : String(e);
    }
    // Updated underneath this page: reload to get the new admin.
    if (this.upd && this.loadedVersion && this.upd.current !== this.loadedVersion && !this.dirty) {
      location.reload();
      return;
    }
    this.requestUpdate();
  }

  /** Follows an install every 2 s while the Device tab is open. */
  private async pollUpdate() {
    if (this.updPolling) return;
    this.updPolling = true;
    while (this.tab === "device" && this.paired && this.isConnected && this.updInProgress()) {
      await new Promise((r) => setTimeout(r, 2000));
      await this.loadUpdate();
    }
    this.updPolling = false;
  }

  private async updCheck() {
    this.updError = "";
    if (this.upd) this.upd = { ...this.upd, checking: true };
    this.requestUpdate();
    try {
      this.upd = await api.send<UpdateStatus>("POST", "/api/update/check");
    } catch (e) {
      this.updError = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private async updInstall() {
    const v = this.upd?.latest?.version;
    if (!v) return;
    const busy = this.state?.foreground
      ? ` Something is open on the TV (${this.state.foreground}); it will close.`
      : "";
    if (!confirm(`Install tvshell ${v}? The TV goes blank for a few seconds while the home screen restarts.${busy}`))
      return;
    this.updError = "";
    try {
      this.upd = await api.send<UpdateStatus>("POST", "/api/update/install", { version: v });
      void this.pollUpdate();
    } catch (e) {
      this.updError = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private async updSetAuto(on: boolean) {
    try {
      this.upd = await api.send<UpdateStatus>("PUT", "/api/update/settings", { auto: on });
    } catch (e) {
      this.updError = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private viewUpdate() {
    if (!this.upd) {
      void this.loadUpdate();
      return html`<section class="update"><h3>Software update</h3><p class="muted">Loading…</p></section>`;
    }
    const u = this.upd;
    if (this.updInProgress()) void this.pollUpdate();
    const inst = u.install;
    const recent = inst && Date.now() - Date.parse(inst.at) < 24 * 3600_000;
    const step = u.requested ? "requested" : inst?.state;
    const progress = this.updInProgress()
      ? html`<div class="update-progress">
          <p><strong>Updating to ${u.requested && u.requested !== "?" ? u.requested : inst?.version}…</strong></p>
          <ol>
            ${installSteps.map(([k, label]) => {
              const idx = installSteps.findIndex(([s]) => s === step);
              const me = installSteps.findIndex(([s]) => s === k);
              const cls = me < idx ? "done" : me === idx ? "now" : "";
              return html`<li class=${cls}>${label}</li>`;
            })}
          </ol>
          <p class="muted small">This page reloads by itself when the update is done.</p>
        </div>`
      : nothing;
    const outcome =
      !this.updInProgress() && recent && inst
        ? inst.state === "done"
          ? html`<p class="ok-text">Updated from ${inst.from} to ${inst.version} ${ago(inst.at)}.</p>`
          : inst.state === "rolled-back"
            ? html`<p class="errors">${inst.message}</p>`
            : inst.state === "failed"
              ? html`<p class="errors">The update to ${inst.version || "a new version"} failed: ${inst.message}</p>`
              : nothing
        : nothing;
    let body;
    if (u.dev) {
      body = html`<p class="muted">
        This is a development build, so it doesn't update itself.${u.latest
          ? html` The latest release is ${u.latest.version}.`
          : nothing}
      </p>`;
    } else if (u.available && u.latest) {
      body = html`<div class="update-card">
        <p><strong>tvshell ${u.latest.version} is available</strong>
          <span class="muted small"> · released ${new Date(u.latest.published).toLocaleDateString()}</span></p>
        ${u.latest.notes ? html`<div class="notes">${markdown(u.latest.notes)}</div>` : nothing}
        <div class="row">
          <button ?disabled=${!u.supported || this.updInProgress()} @click=${() => this.updInstall()}>Install update</button>
          <a class="muted small" href=${u.latest.url} target="_blank" rel="noopener">Release page</a>
        </div>
        ${u.supported ? nothing : html`<p class="muted small">Updates can't be installed on this device.</p>`}
      </div>`;
    } else if (u.latest) {
      body = html`<p>You're up to date.</p>`;
    } else {
      body = nothing;
    }
    return html`<section class="update">
      <h3>Software update</h3>
      <p class="muted">
        Installed: <strong>${u.current}</strong>${u.lastCheck ? html` · checked ${ago(u.lastCheck)}` : nothing}
        <button class="ghost small-btn" ?disabled=${u.checking} @click=${() => this.updCheck()}>
          ${u.checking ? "Checking…" : "Check now"}
        </button>
      </p>
      ${u.checkError ? html`<p class="errors">${u.checkError}</p>` : nothing}
      ${this.updError ? html`<p class="errors">${this.updError}</p>` : nothing} ${progress} ${outcome} ${body}
      ${u.dev || !u.supported
        ? nothing
        : html`<label class="check">
            <input type="checkbox" .checked=${u.auto} @change=${(e: Event) =>
              this.updSetAuto((e.target as HTMLInputElement).checked)} />
            Install updates automatically
            <span class="muted small">at night, between 3 and 5, while the TV is off</span>
          </label>`}
    </section>`;
  }

  // --- Bluetooth controllers (Device tab) ---

  /** Refreshes the Bluetooth list every 2 s while the Device tab is open and visible. */
  private async pollBluetooth() {
    if (this.btPolling) return;
    this.btPolling = true;
    while (this.tab === "device" && this.paired && this.isConnected) {
      if (document.visibilityState === "visible") {
        try {
          this.bt = await api.get<BtStatus>("/api/bluetooth");
          for (const d of this.bt.devices) {
            if (!d.paired && this.btRepair.has(d.address) && !this.btBusy.has(d.address)) {
              this.btRepair.delete(d.address);
              void this.btPair(d);
            }
          }
          if (!this.bt.scanning) this.btRepair.clear();
        } catch (e) {
          if (e instanceof ApiError && e.status === 401) {
            this.fail(e);
            break;
          }
          this.btError = e instanceof Error ? e.message : String(e);
        }
        this.requestUpdate();
      }
      await new Promise((r) => setTimeout(r, 2000));
    }
    this.btPolling = false;
  }

  private async btScan() {
    this.btError = "";
    this.requestUpdate();
    try {
      await api.send("POST", "/api/bluetooth/scan");
      this.bt = await api.get<BtStatus>("/api/bluetooth");
    } catch (e) {
      this.btError = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private async btPair(d: BtDevice) {
    this.btError = "";
    this.btBusy.add(d.address);
    this.requestUpdate();
    try {
      await api.send("POST", `/api/bluetooth/devices/${encodeURIComponent(d.address)}/pair`);
      this.message =
        d.kind === "controller"
          ? `Paired ${d.name}. Next time, just press its PS or Home button to connect it.`
          : `Paired ${d.name}.`;
    } catch (e) {
      this.btError = e instanceof Error ? e.message : String(e);
    }
    this.btBusy.delete(d.address);
    try {
      this.bt = await api.get<BtStatus>("/api/bluetooth");
    } catch {
      /* the poll will catch up */
    }
    this.requestUpdate();
  }

  /** Forgets a controller that won't reconnect and pairs it afresh as soon as the search finds it. */
  private async btPairAgain(d: BtDevice) {
    this.btError = "";
    this.message = "";
    try {
      await api.send("DELETE", `/api/bluetooth/devices/${encodeURIComponent(d.address)}`);
      this.btRepair.add(d.address);
      await this.btScan();
      this.message = `Put ${d.name} in pairing mode now. It pairs by itself when it's found.`;
    } catch (e) {
      this.btError = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private async btForget(d: BtDevice) {
    if (!confirm(`Forget ${d.name}? To use it again, you'll need to pair it again.`)) return;
    this.btError = "";
    try {
      await api.send("DELETE", `/api/bluetooth/devices/${encodeURIComponent(d.address)}`);
      this.message = `Forgot ${d.name}.`;
      this.bt = await api.get<BtStatus>("/api/bluetooth");
    } catch (e) {
      this.btError = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private viewBluetooth() {
    void this.pollBluetooth();
    const bt = this.bt;
    const head = html`<h3>Bluetooth controllers</h3>`;
    if (!bt) return html`<section class="bt">${head}<p class="muted">Loading…</p></section>`;
    if (!bt.available)
      return html`<section class="bt">
        ${head}
        <p class="muted">This TV has no Bluetooth. Controllers still work plugged in with a USB cable.</p>
      </section>`;
    const paired = bt.devices.filter((d) => d.paired);
    const found = bt.devices.filter((d) => !d.paired);
    const kindLabel = (d: BtDevice) =>
      (d.kind && { controller: "Controller", keyboard: "Keyboard", pointer: "Mouse" }[d.kind]) || "Device";
    return html`<section class="bt">
      ${head}
      <p class="muted">
        Pair a PlayStation, Switch or Xbox controller to use it without a cable. Once paired, it connects by itself when
        you press its PS or Home button.
      </p>
      ${this.btError ? html`<p class="errors">${this.btError}</p>` : nothing}
      ${paired.length
        ? html`<table>
            ${paired.map(
              (d) =>
                html`<tr>
                  <td>
                    <strong>${d.name}</strong>
                    ${d.connected ? html`<span class="tag">Connected</span>` : nothing}
                    <div class="muted small">
                      ${kindLabel(d)}${d.battery !== undefined ? html` · battery ${d.battery}%` : nothing}
                      ${d.connected ? nothing : html` · press its PS or Home button to connect`}
                    </div>
                    ${!d.connected && nintendo(d)
                      ? html`<div class="muted small">
                          Switch controllers often won't reconnect over Bluetooth on Linux. If it doesn't, use
                          <em>Pair again</em>, or plug it in with a USB cable.
                        </div>`
                      : nothing}
                  </td>
                  <td class="actions">
                    ${d.connected
                      ? nothing
                      : html`<button class="ghost" title="Forget it and pair it again" @click=${() => this.btPairAgain(d)}>
                          Pair again
                        </button>`}
                    <button class="danger" @click=${() => this.btForget(d)}>Forget</button>
                  </td>
                </tr>`,
            )}
          </table>`
        : html`<p class="muted">No controllers paired yet.</p>`}
      ${bt.scanning
        ? html`<div class="bt-search">
            <p><strong>Searching…</strong> Put the controller in pairing mode now:</p>
            <ul class="muted">
              <li><strong>PlayStation:</strong> hold <em>Create</em> (or <em>Share</em>) and the <em>PS</em> button until the light flashes quickly.</li>
              <li><strong>Switch Pro Controller or Joy-Con:</strong> hold the small sync button until the lights run back and forth.</li>
              <li><strong>Xbox:</strong> hold the pair button on top until the Xbox button flashes quickly.</li>
            </ul>
            ${found.length
              ? html`<table>
                  ${found.map((d) => {
                    const busy = d.pairing || this.btBusy.has(d.address);
                    return html`<tr>
                      <td><strong>${d.name}</strong><div class="muted small">${kindLabel(d)} found</div></td>
                      <td class="actions">
                        <button ?disabled=${busy} @click=${() => this.btPair(d)}>${busy ? "Pairing…" : "Pair"}</button>
                      </td>
                    </tr>`;
                  })}
                </table>`
              : html`<p class="muted small">Nothing found yet.</p>`}
          </div>`
        : html`<div class="row">
            <button @click=${() => this.btScan()}>${found.length ? "Search again" : "Pair a controller"}</button>
          </div>`}
    </section>`;
  }

  private viewDevices() {
    if (!this.devices) {
      void this.loadDevices();
      return html`<section><h3>Paired devices</h3><p class="muted">Loading…</p></section>`;
    }
    const list = this.devices;
    return html`<section class="devices">
      <h3>Paired devices</h3>
      <p class="muted">
        Phones and computers that can use this admin. Forget one you no longer use, or one you've lost; it will need a
        new PIN from the TV to come back. The TV itself never needs pairing.
      </p>
      ${list.length === 0
        ? html`<p class="muted">No paired devices.</p>`
        : html`<table>
            ${list.map(
              (d) =>
                html`<tr>
                  <td>
                    <strong>${d.name}</strong>
                    ${d.current ? html`<span class="tag">This browser</span>` : nothing}
                    <div class="muted small">
                      Last used ${ago(d.lastSeen)} · paired ${new Date(d.created).toLocaleDateString()}
                    </div>
                  </td>
                  <td class="actions">
                    <button class="danger" @click=${() => this.forgetDevice(d)}>
                      ${d.current ? "Forget (sign out)" : "Forget"}
                    </button>
                  </td>
                </tr>`,
            )}
          </table>`}
      <div class="row">
        <button class="ghost" @click=${() => this.loadDevices()}>Refresh</button>
        ${list.length > 0
          ? html`<button class="danger" @click=${() => this.forgetAll()}>Forget all devices</button>`
          : nothing}
      </div>
    </section>`;
  }

  private fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) {
      this.paired = false;
      this.error = "";
    } else {
      this.error = e instanceof Error ? e.message : String(e);
    }
    this.requestUpdate();
  }

  private async run(fn: () => Promise<void>, ok?: string) {
    this.busy = true;
    this.error = "";
    this.message = "";
    this.requestUpdate();
    try {
      await fn();
      if (ok) this.message = ok;
    } catch (e) {
      this.fail(e);
    } finally {
      this.busy = false;
      this.requestUpdate();
    }
  }

  // --- pairing ---

  private async requestPIN() {
    await this.run(async () => {
      await api.send("POST", "/api/pair/start");
      this.pinRequested = true;
    });
  }

  private async confirmPIN(e: Event) {
    e.preventDefault();
    const pin = (this.querySelector("#pin") as HTMLInputElement).value;
    await this.run(async () => {
      await api.send("POST", "/api/pair/confirm", { pin });
      this.paired = true;
      await this.reload();
    });
  }

  // --- layout ---

  private placeables(): Placeable[] {
    const installed: Placeable[] = (this.state?.widgets ?? []).map((w) => ({
      id: w.id,
      name: w.name,
      description: w.description,
      sizes: w.sizes,
      settings: asObjectSchema(w.settings),
    }));
    return [...builtins, ...installed];
  }

  private async saveLayout() {
    if (!this.draft) return;
    await this.run(async () => {
      const saved = await api.send<Layout>("PUT", "/api/layout", this.draft);
      this.state!.layout = saved;
      this.draft = structuredClone(saved);
      this.dirty = false;
    }, "Saved. The TV has been updated.");
  }

  private discard() {
    if (!this.state) return;
    this.draft = structuredClone(this.state.layout);
    this.dirty = false;
    this.requestUpdate();
  }

  private setWallpaper(patch: Partial<Wallpaper>) {
    if (!this.draft) return;
    this.draft.wallpaper = { ...this.draft.wallpaper, ...patch };
    this.dirty = true;
    this.requestUpdate();
  }

  // --- remote ---

  private remote(action: string) {
    void api.send("POST", "/api/remote", { action }).catch((e) => this.fail(e));
  }

  // Held buttons: press when pushed, release when let go, like the remote,
  // so holding gives a long press or auto-repeat. Sent one after another so
  // a release never overtakes its press.
  private remoteQueue: Promise<unknown> = Promise.resolve();
  private heldKey = "";

  private remoteEdge(action: string, state: "down" | "up") {
    this.remoteQueue = this.remoteQueue
      .then(() => api.send("POST", "/api/remote", { action, state }))
      .catch((e) => this.fail(e));
  }

  private pressKey(action: string, e: PointerEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    this.heldKey = action;
    this.remoteEdge(action, "down");
  }

  private releaseKey(action: string) {
    if (this.heldKey !== action) return;
    this.heldKey = "";
    this.remoteEdge(action, "up");
  }

  /** Types into the focused field on the TV, then presses key if given. */
  private typeOnTV(key: "" | "Enter" | "Tab" | "Backspace", withText = true) {
    const text = withText ? this.typeText : "";
    if (!text && !key) return;
    void this.run(async () => {
      await api.send("POST", "/api/remote/text", { text, key });
      if (withText) this.typeText = "";
    });
  }

  private onRemoteKey = (e: KeyboardEvent) => {
    if (this.tab !== "remote" || (e.target as HTMLElement).closest("input,textarea,select")) return;
    const a = REMOTE_KEYS[e.key];
    if (a) {
      e.preventDefault();
      if (!e.repeat) {
        this.heldKey = a;
        this.remoteEdge(a, "down");
      }
    }
  };

  private onRemoteKeyUp = (e: KeyboardEvent) => {
    const a = REMOTE_KEYS[e.key];
    if (a) this.releaseKey(a);
  };

  // A key held while the window loses focus never sends keyup.
  private onBlur = () => {
    if (this.heldKey) this.releaseKey(this.heldKey);
  };

  // --- views ---

  private viewPair() {
    return html`<section class="pair">
      <h2>Pair this browser with your TV</h2>
      <p>To edit the TV's home screen from this browser, show a PIN on the TV and type it here.</p>
      <button ?disabled=${this.busy} @click=${this.requestPIN}>Show PIN on the TV</button>
      ${this.pinRequested
        ? html`<form @submit=${this.confirmPIN}>
            <input id="pin" inputmode="numeric" autocomplete="one-time-code" maxlength="6" placeholder="000000" />
            <button ?disabled=${this.busy}>Pair</button>
          </form>`
        : nothing}
    </section>`;
  }

  private viewLayout() {
    return html`
      <div class="toolbar">
        <button ?disabled=${!this.dirty || this.busy} @click=${this.saveLayout}>Save to TV</button>
        <button class="ghost" ?disabled=${!this.dirty} @click=${this.discard}>Discard changes</button>
        ${this.dirty ? html`<span class="muted">Unsaved changes</span>` : nothing}
      </div>
      ${this.viewAutoAdvance()}
      <tv-layout-editor
        .layout=${this.draft}
        .placeables=${this.placeables()}
        @change=${() => {
          this.dirty = true;
          this.requestUpdate();
        }}
        @page=${(e: CustomEvent<string>) => {
          this.editPage = e.detail;
          this.requestUpdate();
        }}
      ></tv-layout-editor>
      ${this.viewPageMusic()}
    `;
  }

  /** The page showing in the layout editor. */
  private editPage = "";

  private changeDraft(fn: (l: Layout) => void) {
    if (!this.draft) return;
    fn(this.draft);
    this.dirty = true;
    this.requestUpdate();
  }

  /** "Music on this page", under the layout editor. */
  private viewPageMusic() {
    const d = this.draft!;
    const page = d.pages.find((p) => p.id === this.editPage) ?? d.pages[0];
    const stations = d.music?.stations ?? [];
    return html`<section class="page-music">
      <label
        >Music on the ${page.name} page
        <select
          @change=${(e: Event) =>
            this.changeDraft((l) => setPageMusic(l, page.id, (e.target as HTMLSelectElement).value))}
        >
          <option value="" .selected=${!page.music}>Off</option>
          ${stations.map((st) => html`<option value=${st.id} .selected=${page.music === st.id}>${st.name}</option>`)}
        </select>
      </label>
      ${stations.length === 0
        ? html`<span class="muted small"
            >Add radio stations on the
            <button
              class="link"
              @click=${() => {
                this.tab = "music";
                this.requestUpdate();
              }}
            >
              Music</button
            >
            tab first.</span
          >`
        : nothing}
    </section>`;
  }

  // --- music ---

  private musicLink = "";
  private listening = "";
  private listenAudio?: HTMLAudioElement;

  private async addStationFromLink(e: Event) {
    e.preventDefault();
    const link = this.musicLink.trim();
    if (!link) return;
    await this.run(async () => {
      const info = await api.send<{ stream: string; name?: string }>("POST", "/api/music/resolve", { url: link });
      let name = info.name ?? "";
      if (!name) {
        try {
          name = new URL(info.stream).hostname.replace(/^www\./, "");
        } catch {
          name = "Radio";
        }
      }
      let added = "";
      this.changeDraft((l) => (added = addStation(l, { name, url: info.stream, source: link }).name));
      this.musicLink = "";
      this.message = `Added ${added}. Pick it for a page on the Layout tab, then Save to TV.`;
    });
  }

  private listen(url: string) {
    this.listenAudio ??= new Audio();
    const a = this.listenAudio;
    if (this.listening === url) {
      a.pause();
      a.removeAttribute("src");
      a.load();
      this.listening = "";
    } else {
      a.src = url;
      this.listening = url;
      a.play().catch(() => {
        this.error = "This browser couldn't play that station.";
        this.listening = "";
        this.requestUpdate();
      });
    }
    this.requestUpdate();
  }

  private viewMusic() {
    const d = this.draft!;
    const m = d.music;
    const stations = m?.stations ?? [];
    const usedOn = (id: string) => d.pages.filter((p) => p.music === id).map((p) => p.name);
    return html`
      <div class="toolbar">
        <button ?disabled=${!this.dirty || this.busy} @click=${this.saveLayout}>Save to TV</button>
        <button class="ghost" ?disabled=${!this.dirty} @click=${this.discard}>Discard changes</button>
        ${this.dirty ? html`<span class="muted">Unsaved changes</span>` : nothing}
      </div>
      <section class="form music-tab">
        <p class="muted">
          Background music is internet radio. Add stations here, then choose one for each page on the Layout tab.
          It plays while that page shows and pauses while an app is open. The remote's play/pause key pauses it.
        </p>
        <form class="add-station" @submit=${this.addStationFromLink}>
          <label
            >Add a station
            <input
              type="url"
              placeholder="https://… stream, .pls or .m3u link"
              .value=${this.musicLink}
              @input=${(e: Event) => (this.musicLink = (e.target as HTMLInputElement).value)}
            />
          </label>
          <button ?disabled=${this.busy || stations.length >= MAX_STATIONS}>Add</button>
        </form>
        ${stations.length === 0
          ? html`<p class="muted">No stations yet.</p>`
          : html`<table class="stations">
              ${stations.map((st) => {
                const pages = usedOn(st.id);
                return html`<tr>
                  <td>
                    <strong>${st.name}</strong>
                    <div class="muted small url-cell">${st.source ?? st.url}</div>
                    <div class="muted small">${pages.length ? `Plays on: ${pages.join(", ")}` : "Not on any page"}</div>
                  </td>
                  <td class="actions">
                    <button class="ghost" @click=${() => this.listen(st.url)}>
                      ${this.listening === st.url ? "Stop" : "Listen here"}
                    </button>
                    <button
                      class="ghost"
                      @click=${() => {
                        const n = prompt("Station name", st.name);
                        if (n !== null) this.changeDraft((l) => renameStation(l, st.id, n));
                      }}
                    >
                      Rename
                    </button>
                    <button
                      class="danger"
                      @click=${() => {
                        const warn = pages.length ? ` Music stops on ${pages.join(", ")}.` : "";
                        if (confirm(`Delete ${st.name}?${warn}`)) this.changeDraft((l) => removeStation(l, st.id));
                      }}
                    >
                      Delete
                    </button>
                  </td>
                </tr>`;
              })}
            </table>`}
        ${m
          ? html`<label
              >Volume <span class="muted small">(compared with the TV's own volume)</span>
              <input
                type="range"
                min="5"
                max="100"
                step="5"
                .value=${String(Math.round(m.volume * 100))}
                @change=${(e: Event) =>
                  this.changeDraft((l) => setVolume(l, Number((e.target as HTMLInputElement).value) / 100))}
              />
              <span>${Math.round(m.volume * 100)}%</span>
            </label>`
          : nothing}
        <p class="muted small">The TV shows the station name, not the song: radio streams don't pass song titles to the player.</p>
      </section>
    `;
  }

  private setAutoAdvance(a: Layout["autoAdvance"]) {
    if (!this.draft) return;
    if (a) this.draft.autoAdvance = a;
    else delete this.draft.autoAdvance;
    this.dirty = true;
    this.requestUpdate();
  }

  /** "Turn pages by themselves": off, or minutes idle and seconds per page. */
  private viewAutoAdvance() {
    const d = this.draft;
    if (!d) return nothing;
    const a = d.autoAdvance;
    const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, Math.round(v) || lo));
    const cur = a ?? { idleSeconds: 120, pageSeconds: 30 };
    return html`<section class="auto-advance">
      <label class="check">
        <input
          type="checkbox"
          .checked=${!!a}
          @change=${(e: Event) => this.setAutoAdvance((e.target as HTMLInputElement).checked ? cur : undefined)}
        />
        Turn pages by themselves when nobody is using the TV
      </label>
      ${a
        ? html`<div class="auto-fields">
            <label
              >after
              <input
                type="number"
                min="1"
                max="60"
                step="1"
                .value=${String(Math.max(1, Math.round(a.idleSeconds / 60)))}
                @change=${(e: Event) =>
                  this.setAutoAdvance({
                    ...a,
                    idleSeconds: clamp(Number((e.target as HTMLInputElement).value), 1, 60) * 60,
                  })}
              />
              minutes without a keypress,</label
            >
            <label
              >show each page for
              <input
                type="number"
                min="5"
                max="3600"
                step="1"
                .value=${String(a.pageSeconds)}
                @change=${(e: Event) =>
                  this.setAutoAdvance({
                    ...a,
                    pageSeconds: clamp(Number((e.target as HTMLInputElement).value), 5, 3600),
                  })}
              />
              seconds.</label
            >
          </div>
          <p class="muted small">
            ${d.pages.length < 2
              ? "Add a second page for this to do anything."
              : "Any key on the remote stops it on the page that's showing."}
          </p>`
        : nothing}
    </section>`;
  }

  private viewWallpaper() {
    const w = this.draft!.wallpaper;
    const images = this.wallpapers.filter((x) => x.kind === "image");
    const videos = this.wallpapers.filter((x) => x.kind === "video");
    const toggleSource = (url: string, multi: boolean) => {
      const cur = w.sources ?? [];
      const next = multi ? (cur.includes(url) ? cur.filter((s) => s !== url) : [...cur, url]) : [url];
      this.setWallpaper({ sources: next });
    };
    const library = (items: WallpaperItem[], multi: boolean) =>
      html`<div class="library">
        ${items.length === 0 ? html`<p class="muted">Nothing uploaded yet.</p>` : nothing}
        ${items.map(
          (it) => html`<figure class=${(w.sources ?? []).includes(it.url) ? "sel" : ""}>
            ${it.kind === "image"
              ? html`<img src=${it.url} alt="" loading="lazy" @click=${() => toggleSource(it.url, multi)} />`
              : html`<video src=${it.url} muted preload="metadata" @click=${() => toggleSource(it.url, multi)}></video>`}
            <figcaption>
              ${it.name}
              <button
                class="link"
                @click=${() =>
                  this.run(async () => {
                    await api.send("DELETE", `/api/wallpapers/${encodeURIComponent(it.name)}`);
                    this.wallpapers = await api.get("/api/wallpapers");
                  })}
              >
                delete
              </button>
            </figcaption>
          </figure>`,
        )}
      </div>`;
    return html`
      <div class="toolbar">
        <button ?disabled=${!this.dirty || this.busy} @click=${this.saveLayout}>Save to TV</button>
        <button class="ghost" ?disabled=${!this.dirty} @click=${this.discard}>Discard changes</button>
      </div>
      <section class="form">
        <label
          >Type
          <select @change=${(e: Event) => this.setWallpaper({ kind: (e.target as HTMLSelectElement).value as Wallpaper["kind"] })}>
            ${(["color", "image", "slideshow", "video", "shader"] as const).map(
              (k) => html`<option value=${k} .selected=${w.kind === k}>${k}</option>`,
            )}
          </select>
        </label>
        <label
          >Background colour
          <input type="color" .value=${w.color ?? "#000000"} @input=${(e: Event) => this.setWallpaper({ color: (e.target as HTMLInputElement).value })} />
        </label>
        <label
          >Dim (keeps widgets readable): ${Math.round((w.dim ?? 0) * 100)}%
          <input
            type="range"
            min="0"
            max="0.9"
            step="0.05"
            .value=${String(w.dim ?? 0)}
            @input=${(e: Event) => this.setWallpaper({ dim: Number((e.target as HTMLInputElement).value) })}
          />
        </label>
        ${w.kind === "slideshow"
          ? html`<label
              >Seconds per picture
              <input
                type="number"
                min="5"
                .value=${String(w.intervalSeconds ?? 30)}
                @change=${(e: Event) => this.setWallpaper({ intervalSeconds: Number((e.target as HTMLInputElement).value) })}
            /></label>`
          : nothing}
      </section>
      ${w.kind === "image" || w.kind === "slideshow" || w.kind === "video"
        ? html`<section>
            <h3>${w.kind === "slideshow" ? "Pick pictures (click to toggle)" : "Pick one"}</h3>
            <label class="upload"
              >Upload ${w.kind === "video" ? "an MP4 (H.264 plays smoothly on a Raspberry Pi)" : "pictures"}
              <input
                type="file"
                multiple
                accept=${w.kind === "video" ? "video/mp4,video/webm" : "image/*"}
                @change=${(e: Event) => {
                  const files = [...((e.target as HTMLInputElement).files ?? [])];
                  void this.run(async () => {
                    for (const f of files) await api.upload("/api/wallpapers", f);
                    this.wallpapers = await api.get("/api/wallpapers");
                  }, "Uploaded.");
                }}
              />
            </label>
            ${library(w.kind === "video" ? videos : images, w.kind === "slideshow")}
          </section>`
        : nothing}
      ${w.kind === "shader"
        ? html`<section>
            <h3>Shader</h3>
            <p class="muted">
              GLSL ES fragment shader with a Shadertoy-style <code>mainImage(out vec4, in vec2)</code>. Uniforms:
              <code>iTime</code>, <code>iResolution</code>.
            </p>
            <div class="row">
              ${presetShaders.map(
                (p) => html`<button class="ghost" @click=${() => this.setWallpaper({ shader: p.source })}>${p.name}</button>`,
              )}
            </div>
            <textarea
              rows="14"
              spellcheck="false"
              .value=${w.shader ?? ""}
              @change=${(e: Event) => this.setWallpaper({ shader: (e.target as HTMLTextAreaElement).value })}
            ></textarea>
          </section>`
        : nothing}
    `;
  }

  private viewWidgets() {
    const list = this.state?.widgets ?? [];
    return html`
      <section>
        <h3>Install a widget from GitHub</h3>
        <form
          class="row"
          @submit=${(e: Event) => {
            e.preventDefault();
            const ref = (this.querySelector("#ref") as HTMLInputElement).value;
            void this.run(async () => {
              await api.send("POST", "/api/widgets", { ref });
              this.state!.widgets = await api.get("/api/widgets");
            }, "Installed. Add it to a page from the Layout tab.");
          }}
        >
          <input id="ref" placeholder="owner/repo or owner/repo@v1.2.0" required />
          <button ?disabled=${this.busy}>Install</button>
        </form>
        <p class="muted">
          The repository's release must include <code>widget.zip</code> and <code>widget.zip.sha256</code>. See
          <a href="https://github.com/richardwooding/tvshell-widget-template" target="_blank" rel="noreferrer"
            >tvshell-widget-template</a
          >.
        </p>
      </section>
      <section>
        <h3>Installed</h3>
        ${list.length === 0 ? html`<p class="muted">No widgets installed yet.</p>` : nothing}
        <table>
          ${list.map(
            (w) => html`<tr>
              <td><strong>${w.name}</strong><br /><small class="muted">${w.id}</small></td>
              <td>${w.version}</td>
              <td><small>${w.source}</small></td>
              <td>${w.interactive ? "interactive" : ""}</td>
              <td class="actions">
                ${(() => {
                  // The result shows here, by the button: a banner at the
                  // top of the page is out of sight on a phone.
                  const tag = this.latest[w.id];
                  if (tag === undefined) {
                    return html`<button
                      class="ghost"
                      ?disabled=${this.busy}
                      @click=${() =>
                        this.run(async () => {
                          const r = await api.get<{ latest: string }>(`/api/widgets/${encodeURIComponent(w.id)}/latest`);
                          this.latest = { ...this.latest, [w.id]: r.latest };
                        })}
                    >
                      Check for update
                    </button>`;
                  }
                  if (tag.replace(/^v/, "") === w.version) return html`<span class="muted">Up to date</span>`;
                  return html`<button
                    ?disabled=${this.busy}
                    @click=${() =>
                      this.run(async () => {
                        await api.send("POST", "/api/widgets", { ref: `${w.source.replace(/@.*/, "")}@${tag}` });
                        this.state!.widgets = await api.get("/api/widgets");
                        const { [w.id]: _, ...rest } = this.latest;
                        this.latest = rest;
                      }, `${w.name} updated to ${tag}. The TV shows the new version now.`)}
                  >
                    Update to ${tag}
                  </button>`;
                })()}
                <button
                  class="danger"
                  @click=${() =>
                    confirm(`Remove ${w.name}?`) &&
                    this.run(async () => {
                      await api.send("DELETE", `/api/widgets/${encodeURIComponent(w.id)}`);
                      this.state!.widgets = await api.get("/api/widgets");
                    })}
                >
                  Remove
                </button>
              </td>
            </tr>`,
          )}
        </table>
      </section>
    `;
  }

  /** Every app, hidden ones included, for the Apps tab. */
  private allApps?: App[];
  private appsLoading = false;

  private async loadApps() {
    if (this.appsLoading) return;
    this.appsLoading = true;
    try {
      this.allApps = await api.get<App[]>("/api/apps?all=1");
    } catch (e) {
      this.message = String(e);
    } finally {
      this.appsLoading = false;
      this.requestUpdate();
    }
  }

  private setAppShown(a: App, show: boolean) {
    void this.run(async () => {
      this.allApps = await api.send<App[]>("PUT", `/api/apps/${encodeURIComponent(a.id)}`, { hidden: !show });
    });
  }

  private viewApps() {
    if (!this.allApps) void this.loadApps();
    const apps: App[] = this.allApps ?? this.state?.apps ?? [];
    return html`<section>
      <p>Launch an app on the TV. Press Home (or long-press Back) on the remote to return.</p>
      <p class="muted">Untick an app to take it off the TV's home screen. It stays here, so you can put it back.</p>
      <div class="apps">
        ${apps.map(
          (a) => html`<div class="app-item ${a.hidden ? "off" : ""}">
            <button
              class="app"
              style="--tile:${a.color ?? "#333"}"
              @click=${() => this.run(() => api.send("POST", `/api/apps/${a.id}/launch`))}
            >
              ${a.name}${this.state?.foreground === a.id ? html`<small>showing</small>` : nothing}
            </button>
            <label class="check">
              <input
                type="checkbox"
                .checked=${!a.hidden}
                @change=${(e: Event) => this.setAppShown(a, (e.target as HTMLInputElement).checked)}
              />
              Show on the TV
            </label>
          </div>`,
        )}
      </div>
      <button class="ghost" @click=${() => this.run(() => api.send("POST", "/api/home"))}>Back to home screen</button>
      <p class="muted">Add your own apps in <code>/var/lib/tvshell/apps.yaml</code> on the device.</p>
    </section>`;
  }

  private viewRemote() {
    const b = (action: string, label: string, cls = "") =>
      html`<button
        class="key ${cls}"
        @pointerdown=${(e: PointerEvent) => this.pressKey(action, e)}
        @pointerup=${() => this.releaseKey(action)}
        @pointercancel=${() => this.releaseKey(action)}
        @lostpointercapture=${() => this.releaseKey(action)}
        @contextmenu=${(e: Event) => e.preventDefault()}
        @keydown=${(e: KeyboardEvent) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            e.stopPropagation();
            this.remote(action);
          }
        }}
      >
        ${label}
      </button>`;
    return html`<div class="remote-page">${this.viewScreen()}<section class="remote">
      <div class="type">
        <h3>Type on the TV</h3>
        <p class="muted">
          Use the remote to select a text box on the TV (for example the email box on a sign-in
          page), then type here.
        </p>
        <input
          type=${this.typeHidden ? "password" : "text"}
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          placeholder="Text to type on the TV"
          .value=${this.typeText}
          @input=${(e: Event) => (this.typeText = (e.target as HTMLInputElement).value)}
          @keydown=${(e: KeyboardEvent) => {
            if (e.key === "Enter") {
              e.preventDefault();
              this.typeOnTV("Enter");
            }
          }}
        />
        <label class="check">
          <input
            type="checkbox"
            .checked=${this.typeHidden}
            @change=${(e: Event) => {
              this.typeHidden = (e.target as HTMLInputElement).checked;
              this.requestUpdate();
            }}
          />
          Hide what I type (for passwords)
        </label>
        <div class="row">
          <button ?disabled=${this.busy} @click=${() => this.typeOnTV("")}>Send</button>
          <button ?disabled=${this.busy} @click=${() => this.typeOnTV("Tab")}>Send, next box</button>
          <button ?disabled=${this.busy} @click=${() => this.typeOnTV("Enter")}>Send + Enter</button>
        </div>
        <div class="row">
          <button class="ghost" @click=${() => this.typeOnTV("Backspace", false)}>⌫ Delete</button>
          <button class="ghost" @click=${() => this.typeOnTV("Tab", false)}>Next box</button>
        </div>
        <p class="muted small">
          Text goes to the TV over your home network without encryption. Don't send passwords on
          shared Wi-Fi.
        </p>
      </div>
      <div class="dpad">
        <span></span>${b("up", "▲")}<span></span> ${b("left", "◀")}${b("ok", "OK", "ok")}${b("right", "▶")}
        <span></span>${b("down", "▼")}<span></span>
      </div>
      <div class="row">${b("back", "Back")}${b("home", "Home")}${b("menu", "Menu")}</div>
      <div class="row">${b("previous", "◀ Page")}${b("next", "Page ▶")}</div>
      <div class="row">${b("rewind", "⏪")}${b("playpause", "⏯")}${b("fastforward", "⏩")}</div>
      <div class="row">${b("volumedown", "Vol −")}${b("mute", "Mute")}${b("volumeup", "Vol +")}</div>
      <p class="muted">
        Hold a button to long-press it (hold Back to go home). Page buttons change home-screen
        pages.
      </p>
      <p class="muted">Keyboard: arrows, Enter, Esc (Back), H (Home), M (Menu), Space (play/pause), Page
        Up/Down (pages). Hold a key to long-press.</p>
    </section></div>`;
  }

  private viewDevice() {
    if (!this.info) {
      void api
        .get<Info>("/api/info")
        .then((i) => {
          this.info = i;
          this.requestUpdate();
        })
        .catch((e) => this.fail(e));
      return html`<p class="muted">Loading…</p>
        ${this.viewUpdate()} ${this.viewBluetooth()} ${this.viewDevices()}`;
    }
    const i = this.info;
    return html`<section>
      <table>
        <tr><th>Hostname</th><td>${i.hostname}</td></tr>
        <tr><th>Version</th><td>${i.version}</td></tr>
        <tr><th>Uptime</th><td>${i.uptime}</td></tr>
        <tr><th>Showing</th><td>${i.foreground || "home screen"}</td></tr>
        <tr><th>Connected screens</th><td>${i.clients}</td></tr>
      </table>
      <button class="ghost" @click=${() => (this.info = undefined) || this.requestUpdate()}>Refresh</button>
    </section>
    ${this.viewUpdate()} ${this.viewBluetooth()} ${this.viewDevices()}`;
  }

  protected render() {
    if (this.paired === undefined) return html`<p class="muted pad">Connecting…</p>`;
    if (!this.paired) return html`${this.banner()}${this.viewPair()}`;
    if (!this.state || !this.draft) return html`${this.banner()}<p class="muted pad">Loading…</p>`;
    const tabs: [Tab, string][] = [
      ["layout", "Layout"],
      ["wallpaper", "Wallpaper"],
      ["music", "Music"],
      ["widgets", "Widgets"],
      ["apps", "Apps"],
      ["remote", "Remote"],
      ["device", "Device"],
    ];
    const view = {
      layout: () => this.viewLayout(),
      wallpaper: () => this.viewWallpaper(),
      music: () => this.viewMusic(),
      widgets: () => this.viewWidgets(),
      apps: () => this.viewApps(),
      remote: () => this.viewRemote(),
      device: () => this.viewDevice(),
    }[this.tab];
    return html`
      <header>
        <strong>tvshell</strong>
        <nav>
          ${tabs.map(
            ([t, label]) =>
              html`<button
                class=${t === this.tab ? "tab on" : "tab"}
                @click=${() => {
                  this.tab = t;
                  this.requestUpdate();
                }}
              >
                ${label}
              </button>`,
          )}
        </nav>
        ${this.signedIn
          ? html`<button class="ghost signout" title="Forget this browser" @click=${() => this.signOut()}>
              Sign out
            </button>`
          : nothing}
      </header>
      ${this.banner()}
      <main>${view()}</main>
    `;
  }

  private banner() {
    return html`${this.error ? html`<div class="banner error">${this.error}</div>` : nothing}
    ${this.message ? html`<div class="banner ok">${this.message}</div>` : nothing}`;
  }
}

customElements.define("tv-admin", TvAdmin);
