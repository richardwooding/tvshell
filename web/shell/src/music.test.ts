import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import type { MusicPlayer as Player } from "./music";
import type { Station } from "./types";

// A stand-in for the audio element: records what the player asks of it and
// lets the test fire the media events.
class FakeAudio extends EventTarget {
  src = "";
  volume = 1;
  preload = "";
  paused = true;
  loads = 0;
  plays: string[] = [];
  reject = false;
  getAttribute(name: string) {
    return name === "src" && this.src ? this.src : null;
  }
  removeAttribute() {
    this.src = "";
  }
  load() {
    this.loads++;
  }
  pause() {
    this.paused = true;
  }
  play() {
    this.plays.push(this.src);
    if (this.reject) return Promise.reject(new Error("no"));
    this.paused = false;
    return Promise.resolve();
  }
  fire(type: string) {
    this.dispatchEvent(new Event(type));
  }
}

class FakeDocument extends EventTarget {
  hidden = false;
}

let MusicPlayer: typeof Player;
const doc = new FakeDocument();

beforeAll(async () => {
  const g = globalThis as Record<string, unknown>;
  g.document = doc;
  g.window = globalThis;
  g.Audio = FakeAudio;
  g.requestAnimationFrame = (cb: (t: number) => void) => setTimeout(() => cb(performance.now()), 16) as unknown as number;
  g.cancelAnimationFrame = (id: number) => clearTimeout(id);
  ({ MusicPlayer } = await import("./music"));
});

const jazz: Station = { id: "jazz", name: "Jazz FM", url: "https://radio.example/jazz.mp3" };
const rock: Station = { id: "rock", name: "Rock FM", url: "https://radio.example/rock.mp3" };

describe("MusicPlayer", () => {
  let audio: FakeAudio;
  let p: Player;

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "performance"] });
    doc.hidden = false;
    audio = new FakeAudio();
    p = new MusicPlayer(audio as unknown as HTMLAudioElement);
  });
  afterEach(() => vi.useRealTimers());

  const settle = async () => {
    await vi.advanceTimersByTimeAsync(2000);
  };

  it("plays the page's station and fades in to the volume", async () => {
    p.set(jazz, 0.5);
    expect(p.status).toBe("connecting");
    expect(audio.plays).toEqual([jazz.url]);
    audio.fire("playing");
    await settle();
    expect(p.status).toBe("playing");
    expect(audio.volume).toBeCloseTo(0.5);
  });

  it("keeps playing without a gap when the next page has the same station", async () => {
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    p.set({ ...jazz }, 0.5);
    p.set({ ...jazz, name: "Jazz" }, 0.5);
    await settle();
    expect(audio.plays).toEqual([jazz.url]);
    expect(p.station?.name).toBe("Jazz");
  });

  it("fades over to a different station", async () => {
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    p.set(rock, 0.5);
    await settle();
    expect(audio.plays).toEqual([jazz.url, rock.url]);
    expect(p.station?.id).toBe("rock");
  });

  it("fades out and drops the connection on a page without music", async () => {
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    p.set(undefined, 0.5);
    await settle();
    expect(p.status).toBe("off");
    expect(audio.src).toBe("");
    expect(audio.paused).toBe(true);
  });

  it("pauses while an app is in front and rejoins the live stream on Home", async () => {
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    doc.hidden = true;
    doc.dispatchEvent(new Event("visibilitychange"));
    expect(audio.paused).toBe(true);
    expect(audio.src).toBe("");
    doc.hidden = false;
    doc.dispatchEvent(new Event("visibilitychange"));
    expect(audio.plays).toEqual([jazz.url, jazz.url]);
  });

  it("stops while the shell says an app is in front, though the tab stays visible", async () => {
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    p.setAway(true);
    expect(audio.src).toBe("");
    p.set(jazz, 0.5); // a layout update meanwhile doesn't restart it
    audio.fire("error"); // nor does a late error from the old stream
    await vi.advanceTimersByTimeAsync(6000);
    expect(audio.plays).toEqual([jazz.url]);
    p.setAway(false);
    expect(audio.plays).toEqual([jazz.url, jazz.url]);
  });

  it("toggles with the play/pause key, until the station changes", async () => {
    expect(p.toggle()).toBe(false); // nothing to play
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    expect(p.toggle()).toBe(true);
    await settle();
    expect(p.status).toBe("paused");
    expect(audio.src).toBe("");
    // A page with the same station stays paused.
    p.set(jazz, 0.5);
    expect(p.status).toBe("paused");
    // A different station plays.
    p.set(rock, 0.5);
    expect(p.userPaused).toBe(false);
    expect(audio.plays.at(-1)).toBe(rock.url);
  });

  it("retries a failing station with growing waits", async () => {
    p.set(jazz, 0.5);
    audio.fire("error");
    expect(p.status).toBe("error");
    await vi.advanceTimersByTimeAsync(4900);
    expect(audio.plays.length).toBe(1);
    await vi.advanceTimersByTimeAsync(200);
    expect(audio.plays.length).toBe(2);
    audio.fire("error");
    await vi.advanceTimersByTimeAsync(14_000);
    expect(audio.plays.length).toBe(2);
    await vi.advanceTimersByTimeAsync(1_100);
    expect(audio.plays.length).toBe(3);
    audio.fire("playing");
    expect(p.status).toBe("playing");
  });

  it("reconnects a stream that stalls", async () => {
    p.set(jazz, 0.5);
    audio.fire("playing");
    await settle();
    audio.fire("waiting");
    await vi.advanceTimersByTimeAsync(15_100);
    expect(p.status).toBe("error");
    await vi.advanceTimersByTimeAsync(5_100);
    expect(audio.plays.length).toBe(2);
  });
});
