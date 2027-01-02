// Editing the layout's radio stations. Pure functions on a layout draft.
import type { Layout, Station } from "../../shell/src/types";
import { newId } from "./geometry";

export const DEFAULT_VOLUME = 0.6;
export const MAX_STATIONS = 50;
export const MAX_NAME = 80;

/** Adds a station and returns it. The id comes from the name. */
export function addStation(l: Layout, s: { name: string; url: string; source?: string }): Station {
  l.music ??= { stations: [], volume: DEFAULT_VOLUME };
  const name = s.name.trim().slice(0, MAX_NAME) || "Radio";
  const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "radio";
  const id = newId(slug, new Set(l.music.stations.map((x) => x.id)));
  const st: Station = { id, name, url: s.url };
  if (s.source && s.source !== s.url) st.source = s.source;
  l.music.stations.push(st);
  return st;
}

/** Removes a station, turning music off on the pages that played it. */
export function removeStation(l: Layout, id: string) {
  if (!l.music) return;
  l.music.stations = l.music.stations.filter((s) => s.id !== id);
  for (const p of l.pages) if (p.music === id) delete p.music;
  if (l.music.stations.length === 0) delete l.music;
}

export function renameStation(l: Layout, id: string, name: string) {
  const st = l.music?.stations.find((s) => s.id === id);
  const n = name.trim().slice(0, MAX_NAME);
  if (st && n) st.name = n;
}

/** Sets the station a page plays, or none. */
export function setPageMusic(l: Layout, pageId: string, stationId: string) {
  const p = l.pages.find((x) => x.id === pageId);
  if (!p) return;
  if (stationId && l.music?.stations.some((s) => s.id === stationId)) p.music = stationId;
  else delete p.music;
}

export function setVolume(l: Layout, v: number) {
  if (!l.music) return;
  l.music.volume = Math.round(Math.min(1, Math.max(0.05, v)) * 100) / 100;
}
