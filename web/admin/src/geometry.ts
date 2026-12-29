import type { Instance } from "../../shell/src/types";

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export const overlaps = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/** Whether box fits in the grid without overlapping others (except ignoreId). */
export function fits(grid: { columns: number; rows: number }, widgets: Instance[], box: Box, ignoreId?: string) {
  if (box.x < 0 || box.y < 0 || box.w < 1 || box.h < 1) return false;
  if (box.x + box.w > grid.columns || box.y + box.h > grid.rows) return false;
  return widgets.every((w) => w.id === ignoreId || !overlaps(w, box));
}

/** First free position for a w x h box, scanning rows top to bottom. */
export function freeSpot(grid: { columns: number; rows: number }, widgets: Instance[], w: number, h: number) {
  for (let y = 0; y + h <= grid.rows; y++) {
    for (let x = 0; x + w <= grid.columns; x++) {
      if (fits(grid, widgets, { x, y, w, h })) return { x, y };
    }
  }
  return undefined;
}

/** A short unique id for a new instance. */
export function newId(prefix: string, taken: Set<string>) {
  const base = prefix.replace(/^builtin:/, "").replace(/[^A-Za-z0-9_-]/g, "-").slice(0, 40) || "w";
  for (let i = 1; ; i++) {
    const id = i === 1 ? base : `${base}-${i}`;
    if (!taken.has(id)) return id;
  }
}
