// Background music: one audio element that plays the current page's radio
// station. It fades between stations as pages turn, keeps playing without a
// gap when the next page has the same station, pauses while an app is in
// front and rejoins the live stream on Home.

import type { Station } from "./types";

export type MusicStatus = "off" | "connecting" | "playing" | "paused" | "error";

const FADE_MS = 900;
const RETRY_SECONDS = [5, 15, 60];
/** Buffering this long means the stream has stalled: reconnect. */
const STALL_MS = 15_000;

export class MusicPlayer {
  readonly audio: HTMLAudioElement;
  station?: Station;
  status: MusicStatus = "off";
  /** Paused with the remote's play/pause key, until pressed again or the station changes. */
  userPaused = false;

  private volume = 0.6;
  private listeners = new Set<() => void>();
  private fade = 0;
  private retryTimer = 0;
  private stallTimer = 0;
  private retries = 0;
  /** An app is in front. The kiosk's Chromium never marks the shell tab
   *  hidden when it switches to an app, so the shell says so itself. */
  private away = false;

  constructor(audio: HTMLAudioElement = new Audio()) {
    this.audio = audio;
    audio.preload = "none";
    audio.addEventListener("playing", () => {
      this.retries = 0;
      clearTimeout(this.stallTimer);
      this.setStatus("playing");
    });
    audio.addEventListener("waiting", () => {
      clearTimeout(this.stallTimer);
      this.stallTimer = window.setTimeout(() => this.failed(), STALL_MS);
    });
    audio.addEventListener("error", () => this.failed());
    // A live stream that "ends" has dropped: reconnect.
    audio.addEventListener("ended", () => this.failed());
    document.addEventListener("visibilitychange", () => {
      if (document.hidden) this.halt();
      else this.start();
    });
  }

  /** An app came in front (true) or went away (false). */
  setAway(away: boolean) {
    if (away === this.away) return;
    this.away = away;
    if (away) this.halt();
    else this.start();
  }

  private get hidden() {
    return this.away || document.hidden;
  }

  /** Called whenever the page or the layout may have changed. */
  set(station: Station | undefined, volume: number) {
    this.volume = Math.min(1, Math.max(0, volume));
    if (this.status === "playing" && !this.fade) this.audio.volume = this.volume;
    const same = station && this.station && station.id === this.station.id && station.url === this.station.url;
    if (same) {
      if (station.name !== this.station!.name) {
        this.station = station;
        this.notify();
      }
      return;
    }
    if (!station && !this.station) return;
    this.station = station;
    this.userPaused = false;
    this.retries = 0;
    clearTimeout(this.retryTimer);
    if (!station) {
      this.fadeTo(0, () => this.disconnect("off"));
      return;
    }
    this.notify();
    if (this.status === "playing") {
      this.fadeTo(0, () => {
        this.setStatus("connecting");
        this.start();
      });
    } else this.start();
  }

  /** The remote's play/pause key. Returns false when there's nothing to play. */
  toggle(): boolean {
    if (!this.station) return false;
    this.userPaused = !this.userPaused;
    if (this.userPaused) {
      clearTimeout(this.retryTimer);
      this.fadeTo(0, () => this.disconnect("paused"));
    } else {
      this.retries = 0;
      this.start();
    }
    return true;
  }

  play(): boolean {
    return this.userPaused ? this.toggle() : !!this.station;
  }

  pause(): boolean {
    return this.userPaused || !this.station ? !!this.station : this.toggle();
  }

  onChange(cb: () => void): () => void {
    this.listeners.add(cb);
    return () => this.listeners.delete(cb);
  }

  private start() {
    clearTimeout(this.retryTimer);
    const st = this.station;
    if (!st || this.userPaused || this.hidden) return;
    cancelAnimationFrame(this.fade);
    this.fade = 0;
    if (this.status !== "playing") this.setStatus("connecting");
    // Always set the source again: for live radio that rejoins the stream
    // now instead of carrying on from a stale buffer.
    this.audio.src = st.url;
    this.audio.volume = 0;
    this.audio.play().then(
      () => this.fadeTo(this.volume),
      () => this.failed(),
    );
  }

  /** Stop for now (an app is in front), keeping the station. */
  private halt() {
    clearTimeout(this.retryTimer);
    cancelAnimationFrame(this.fade);
    this.fade = 0;
    if (this.station && !this.userPaused) this.disconnect("connecting");
  }

  private disconnect(status: MusicStatus) {
    clearTimeout(this.stallTimer);
    this.audio.pause();
    // Drop the connection, so a paused station uses no bandwidth.
    this.audio.removeAttribute("src");
    this.audio.load();
    this.setStatus(status);
  }

  private failed() {
    clearTimeout(this.stallTimer);
    if (!this.station || this.userPaused || this.hidden || !this.audio.getAttribute("src")) return;
    const wait = RETRY_SECONDS[Math.min(this.retries, RETRY_SECONDS.length - 1)];
    this.retries++;
    this.disconnect("error");
    clearTimeout(this.retryTimer);
    this.retryTimer = window.setTimeout(() => this.start(), wait * 1000);
  }

  private fadeTo(target: number, then?: () => void) {
    cancelAnimationFrame(this.fade);
    const from = this.audio.volume;
    const t0 = performance.now();
    const stepFn = (now: number) => {
      const k = Math.min(1, (now - t0) / FADE_MS);
      this.audio.volume = from + (target - from) * k;
      if (k < 1) this.fade = requestAnimationFrame(stepFn);
      else {
        this.fade = 0;
        then?.();
      }
    };
    if (Math.abs(target - from) < 0.01 || this.hidden) {
      this.audio.volume = target;
      this.fade = 0;
      then?.();
      return;
    }
    this.fade = requestAnimationFrame(stepFn);
  }

  private setStatus(s: MusicStatus) {
    if (this.status === s) return;
    this.status = s;
    this.notify();
  }

  private notify() {
    for (const cb of this.listeners) cb();
  }
}

/** The shell's one player. */
export const music = new MusicPlayer();
