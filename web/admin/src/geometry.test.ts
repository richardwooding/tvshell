import { describe, expect, it } from "vitest";
import { fits, freeSpot, newId, overlaps } from "./geometry";

const grid = { columns: 24, rows: 14 };
const widgets = [
  { id: "clock", widget: "builtin:clock", x: 1, y: 1, w: 8, h: 4 },
  { id: "apps", widget: "builtin:apps", x: 1, y: 9, w: 22, h: 4 },
];

describe("geometry", () => {
  it("detects overlap", () => {
    expect(overlaps({ x: 0, y: 0, w: 2, h: 2 }, { x: 1, y: 1, w: 2, h: 2 })).toBe(true);
    expect(overlaps({ x: 0, y: 0, w: 2, h: 2 }, { x: 2, y: 0, w: 2, h: 2 })).toBe(false);
  });

  it("checks fit", () => {
    expect(fits(grid, widgets, { x: 10, y: 1, w: 6, h: 3 })).toBe(true);
    expect(fits(grid, widgets, { x: 5, y: 1, w: 6, h: 3 })).toBe(false);
    expect(fits(grid, widgets, { x: 5, y: 1, w: 6, h: 3 }, "clock")).toBe(true);
    expect(fits(grid, widgets, { x: 20, y: 0, w: 6, h: 3 })).toBe(false);
  });

  it("finds a free spot", () => {
    expect(freeSpot(grid, widgets, 6, 3)).toEqual({ x: 9, y: 0 });
    expect(freeSpot(grid, widgets, 24, 14)).toBeUndefined();
  });

  it("makes unique ids", () => {
    expect(newId("builtin:clock", new Set(["clock"]))).toBe("clock-2");
    expect(newId("io.github.a.weather", new Set())).toBe("io-github-a-weather");
  });
});
