import { describe, expect, it } from "vitest";
import { first, last, navigate, type Candidate } from "./focus";

// A layout like the default home page:
//
//   [clock      ]   [weather]
//
//   [yt] [nf] [dp] [pv]
const clock = { x: 0, y: 0, w: 400, h: 200 };
const weather = { x: 900, y: 0, w: 300, h: 200 };
const yt = { x: 0, y: 500, w: 200, h: 120 };
const nf = { x: 220, y: 500, w: 200, h: 120 };
const dp = { x: 440, y: 500, w: 200, h: 120 };
const pv = { x: 660, y: 500, w: 200, h: 120 };

const all: Candidate<string>[] = [
  { item: "clock", rect: clock },
  { item: "weather", rect: weather },
  { item: "yt", rect: yt },
  { item: "nf", rect: nf },
  { item: "dp", rect: dp },
  { item: "pv", rect: pv },
];
const others = (self: string) => all.filter((c) => c.item !== self);

describe("navigate", () => {
  it("moves along a row", () => {
    expect(navigate(yt, "right", others("yt"))).toBe("nf");
    expect(navigate(nf, "left", others("nf"))).toBe("yt");
  });

  it("stops at the edge", () => {
    expect(navigate(yt, "left", others("yt"))).toBeUndefined();
    expect(navigate(yt, "down", others("yt"))).toBeUndefined();
  });

  it("prefers candidates in the beam", () => {
    // From nf going up, the clock overlaps horizontally; weather does not.
    expect(navigate(nf, "up", others("nf"))).toBe("clock");
  });

  it("falls back to the nearest when nothing is in the beam", () => {
    // From pv going up: nothing overlaps x 660-860, weather (900) is nearer than clock.
    expect(navigate(pv, "up", others("pv"))).toBe("weather");
  });

  it("goes down from a wide tile to the nearest under its centre", () => {
    expect(navigate(clock, "down", others("clock"))).toBe("yt");
  });
});

describe("first", () => {
  it("picks the top-left element", () => {
    expect(first(all)).toBe("clock");
    expect(first(all.filter((c) => c.item.length === 2))).toBe("yt");
    expect(first<string>([])).toBeUndefined();
  });
});

describe("last", () => {
  it("picks the right-most element, top-most on a tie", () => {
    const feeds: Candidate<string>[] = [
      { item: "left", rect: { x: 0, y: 0, w: 500, h: 600 } },
      { item: "right", rect: { x: 540, y: 0, w: 500, h: 600 } },
      { item: "under", rect: { x: 540, y: 700, w: 500, h: 50 } },
    ];
    expect(last(feeds)).toBe("right");
    expect(last<string>([])).toBeUndefined();
  });
});
