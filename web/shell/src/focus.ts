// Spatial navigation: given the focused element's rectangle and a direction,
// pick the best candidate. Pure functions so they can be unit tested without
// a DOM.

export type Direction = "up" | "down" | "left" | "right";

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Candidate<T> {
  item: T;
  rect: Rect;
}

const center = (r: Rect) => ({ x: r.x + r.w / 2, y: r.y + r.h / 2 });

/** Overlap length of [a1,a2] and [b1,b2]. */
function overlap(a1: number, a2: number, b1: number, b2: number): number {
  return Math.max(0, Math.min(a2, b2) - Math.max(a1, b1));
}

/**
 * Returns the candidate to move to from `from` in direction `dir`, or
 * undefined if nothing lies that way. Candidates must lie strictly beyond
 * the current element's edge. Among them, ones that overlap the current
 * element on the cross axis (a "beam") win; then the nearest by distance
 * along the axis plus a penalty for cross-axis offset.
 */
export function navigate<T>(from: Rect, dir: Direction, candidates: Candidate<T>[]): T | undefined {
  const c = center(from);
  let best: { item: T; beam: boolean; score: number } | undefined;
  for (const cand of candidates) {
    const r = cand.rect;
    let primary: number; // gap along the direction
    let cross: number; // centre offset across it
    let beam: boolean;
    const rc = center(r);
    switch (dir) {
      case "right":
        if (r.x < from.x + from.w - 1) continue;
        primary = r.x - (from.x + from.w);
        cross = Math.abs(rc.y - c.y);
        beam = overlap(from.y, from.y + from.h, r.y, r.y + r.h) > 0;
        break;
      case "left":
        if (r.x + r.w > from.x + 1) continue;
        primary = from.x - (r.x + r.w);
        cross = Math.abs(rc.y - c.y);
        beam = overlap(from.y, from.y + from.h, r.y, r.y + r.h) > 0;
        break;
      case "down":
        if (r.y < from.y + from.h - 1) continue;
        primary = r.y - (from.y + from.h);
        cross = Math.abs(rc.x - c.x);
        beam = overlap(from.x, from.x + from.w, r.x, r.x + r.w) > 0;
        break;
      case "up":
        if (r.y + r.h > from.y + 1) continue;
        primary = from.y - (r.y + r.h);
        cross = Math.abs(rc.x - c.x);
        beam = overlap(from.x, from.x + from.w, r.x, r.x + r.w) > 0;
        break;
    }
    const score = Math.max(0, primary) + cross * 2;
    if (!best || (beam && !best.beam) || (beam === best.beam && score < best.score)) {
      best = { item: cand.item, beam, score };
    }
  }
  return best?.item;
}

/** Top-left-most candidate: the default focus on a page. */
export function first<T>(candidates: Candidate<T>[]): T | undefined {
  let best: Candidate<T> | undefined;
  for (const c of candidates) {
    if (!best || c.rect.y < best.rect.y - 1 || (Math.abs(c.rect.y - best.rect.y) <= 1 && c.rect.x < best.rect.x)) {
      best = c;
    }
  }
  return best?.item;
}

/**
 * Right-most candidate (top-most on a tie): the focus when arriving on a page
 * from the next page, so it lands next to where the user came from.
 */
export function last<T>(candidates: Candidate<T>[]): T | undefined {
  let best: Candidate<T> | undefined;
  for (const c of candidates) {
    const right = c.rect.x + c.rect.w;
    const bestRight = best ? best.rect.x + best.rect.w : -Infinity;
    if (!best || right > bestRight + 1 || (Math.abs(right - bestRight) <= 1 && c.rect.y < best.rect.y)) {
      best = c;
    }
  }
  return best?.item;
}

/** Map a DOM key to a navigation direction. */
export function directionForKey(key: string): Direction | undefined {
  switch (key) {
    case "ArrowUp":
      return "up";
    case "ArrowDown":
      return "down";
    case "ArrowLeft":
      return "left";
    case "ArrowRight":
      return "right";
  }
  return undefined;
}
