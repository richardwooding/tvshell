import { describe, expect, it } from "vitest";
import { parseBlocks, parseInline } from "./markdown";

describe("release-note markdown", () => {
  it("splits headings, paragraphs and lists", () => {
    const md = "## What's new\n\n- **SD card image.** Flash it.\n  More about it.\n- Focus fix\n\nExisting boxes:\nupdate.";
    expect(parseBlocks(md)).toEqual([
      { kind: "h", level: 2, text: "What's new" },
      { kind: "ul", items: ["**SD card image.** Flash it. More about it.", "Focus fix"] },
      { kind: "p", text: "Existing boxes: update." },
    ]);
  });

  it("parses bold, italic, code and links", () => {
    expect(parseInline("a **b** `c` *d* [e](https://x.y/z) f")).toEqual([
      { kind: "text", text: "a " },
      { kind: "strong", text: "b" },
      { kind: "text", text: " " },
      { kind: "code", text: "c" },
      { kind: "text", text: " " },
      { kind: "em", text: "d" },
      { kind: "text", text: " " },
      { kind: "link", text: "e", href: "https://x.y/z" },
      { kind: "text", text: " f" },
    ]);
  });

  it("only links http(s)", () => {
    expect(parseInline("[x](javascript:alert(1))")[0]).toEqual({ kind: "text", text: "x" });
  });

  it("keeps HTML as text", () => {
    expect(parseInline("<img src=x onerror=alert(1)>")).toEqual([
      { kind: "text", text: "<img src=x onerror=alert(1)>" },
    ]);
  });

  it("leaves stray asterisks alone", () => {
    expect(parseInline("2 * 3 = 6")).toEqual([{ kind: "text", text: "2 * 3 = 6" }]);
  });
});
