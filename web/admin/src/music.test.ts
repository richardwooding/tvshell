import { describe, expect, it } from "vitest";
import type { Layout } from "../../shell/src/types";
import { addStation, removeStation, renameStation, setPageMusic, setVolume } from "./music";

const layout = (): Layout => ({
  version: 1,
  revision: 1,
  grid: { columns: 24, rows: 14 },
  theme: {},
  wallpaper: { kind: "color", color: "#000" },
  pages: [
    { id: "home", name: "Home", widgets: [] },
    { id: "relax", name: "Relax", widgets: [] },
  ],
});

describe("stations", () => {
  it("adds stations with ids from their names", () => {
    const l = layout();
    const a = addStation(l, { name: "Jazz FM!", url: "https://r.example/jazz.mp3", source: "https://r.example/jazz.pls" });
    const b = addStation(l, { name: "Jazz FM", url: "https://r.example/jazz2.mp3", source: "https://r.example/jazz2.mp3" });
    expect(a).toEqual({ id: "jazz-fm", name: "Jazz FM!", url: "https://r.example/jazz.mp3", source: "https://r.example/jazz.pls" });
    expect(b.id).toBe("jazz-fm-2");
    expect(b.source).toBeUndefined();
    expect(l.music?.volume).toBe(0.6);
    expect(addStation(l, { name: "  ", url: "https://r.example/x" }).name).toBe("Radio");
  });

  it("sets page music only to stations that exist", () => {
    const l = layout();
    const a = addStation(l, { name: "Jazz", url: "https://r.example/jazz.mp3" });
    setPageMusic(l, "relax", a.id);
    expect(l.pages[1].music).toBe("jazz");
    setPageMusic(l, "home", "nope");
    expect(l.pages[0].music).toBeUndefined();
    setPageMusic(l, "relax", "");
    expect(l.pages[1].music).toBeUndefined();
  });

  it("turns music off on pages when their station is removed", () => {
    const l = layout();
    const a = addStation(l, { name: "Jazz", url: "https://r.example/jazz.mp3" });
    const b = addStation(l, { name: "Rock", url: "https://r.example/rock.mp3" });
    setPageMusic(l, "home", a.id);
    setPageMusic(l, "relax", b.id);
    removeStation(l, a.id);
    expect(l.pages[0].music).toBeUndefined();
    expect(l.pages[1].music).toBe("rock");
    removeStation(l, b.id);
    expect(l.music).toBeUndefined();
  });

  it("renames and clamps the volume", () => {
    const l = layout();
    const a = addStation(l, { name: "Jazz", url: "https://r.example/jazz.mp3" });
    renameStation(l, a.id, "  Smooth Jazz ");
    renameStation(l, a.id, "   ");
    expect(l.music?.stations[0].name).toBe("Smooth Jazz");
    setVolume(l, 0);
    expect(l.music?.volume).toBe(0.05);
    setVolume(l, 0.333);
    expect(l.music?.volume).toBe(0.33);
  });
});
