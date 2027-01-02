// End-to-end: a real tvshelld attached (browser.mode=connect, like the
// kiosk) to a real Chromium, with Playwright observing the shell. This
// exercises remote action -> router -> CDP key injection -> shell focus, the
// admin API -> WebSocket -> live shell update path, and widget installation
// from a (fake) GitHub release into a sandboxed iframe.

import { chromium, expect, test, type BrowserContext, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { inflateSync } from "node:zlib";

const repo = resolve(import.meta.dirname, "../..");
const DAEMON = "http://127.0.0.1:8098";
const CDP_PORT = 9333;

let tmp: string;
let daemon: ChildProcess;
let fake: Server;
let fakeURL: string;
let latestHello = "v1.0.0";
let context: BrowserContext;
let shell: Page;
let daemonLog = "";
const seenUserAgents: string[] = [];

async function api(method: string, path: string, body?: unknown) {
  const r = await fetch(DAEMON + path, {
    method,
    headers: { "Content-Type": "application/json", "X-Tvshell-Client": "e2e" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await r.text();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${text}`);
  return text ? JSON.parse(text) : undefined;
}

async function waitForPage(match: (url: string) => boolean, timeout = 20_000): Promise<Page> {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    const p = context.pages().find((pg) => match(pg.url()));
    if (p) return p;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("timed out waiting for page");
}

let radioWAV: Buffer;

/** Seconds of 8 kHz 8-bit mono silence as a WAV: the e2e "radio station". */
function silenceWAV(seconds: number): Buffer {
  const n = 8000 * seconds;
  const b = Buffer.alloc(44 + n, 128);
  b.write("RIFF", 0);
  b.writeUInt32LE(36 + n, 4);
  b.write("WAVEfmt ", 8);
  b.writeUInt32LE(16, 16);
  b.writeUInt16LE(1, 20);
  b.writeUInt16LE(1, 22);
  b.writeUInt32LE(8000, 24);
  b.writeUInt32LE(8000, 28);
  b.writeUInt16LE(1, 32);
  b.writeUInt16LE(8, 34);
  b.write("data", 36);
  b.writeUInt32LE(n, 40);
  return b;
}

const focusedApp = () => shell.locator(".app-tile.focused").getAttribute("data-app");

test.beforeAll(async () => {
  tmp = mkdtempSync(join(tmpdir(), "tvshell-e2e-"));

  // Widget fixture: zip examples/widget-hello and publish it on a fake GitHub.
  const zip = join(tmp, "widget.zip");
  execFileSync("zip", ["-q", "-j", zip, "tvshell-widget.json", "index.js"], {
    cwd: join(repo, "examples/widget-hello"),
  });
  const bundle = readFileSync(zip);
  const sum = createHash("sha256").update(bundle).digest("hex");

  latestHello = "v1.0.0";
  radioWAV = silenceWAV(120);
  fake = createServer((req, res) => {
    const url = req.url ?? "";
    if (url === "/repos/richardwooding/tvshell/releases/latest") {
      res.setHeader("Content-Type", "application/json");
      res.end(
        JSON.stringify({
          tag_name: "v0.2.99",
          body: "Fake release notes",
          html_url: "https://example.com/v0.2.99",
          published_at: "2026-12-31T10:00:00Z",
          assets: [{ name: "tvshell_0.2.99_linux_arm64.deb" }, { name: "checksums.txt" }],
        }),
      );
    } else if (url.startsWith("/repos/test/hello/releases/")) {
      res.setHeader("Content-Type", "application/json");
      const tag = url.endsWith("/latest") ? latestHello : url.slice(url.lastIndexOf("/") + 1);
      res.end(
        JSON.stringify({
          tag_name: tag,
          assets: [
            { name: "widget.zip", browser_download_url: `${fakeURL}/dl/widget.zip` },
            { name: "widget.zip.sha256", browser_download_url: `${fakeURL}/dl/widget.zip.sha256` },
          ],
        }),
      );
    } else if (url === "/radio.pls") {
      res.setHeader("Content-Type", "audio/x-scpls");
      res.end(`[playlist]\nNumberOfEntries=1\nFile1=${fakeURL}/radio.wav\nTitle1=E2E Radio\nVersion=2\n`);
    } else if (url === "/radio.wav") {
      // Like SomaFM: a stream requested from another site's page is hotlinking.
      if (req.headers.referer) {
        res.statusCode = 403;
        res.end("no hotlinking");
        return;
      }
      res.setHeader("Content-Type", "audio/wav");
      res.setHeader("icy-name", "E2E Radio stream");
      res.end(radioWAV);
    } else if (url === "/dl/widget.zip") {
      res.end(bundle);
    } else if (url === "/dl/widget.zip.sha256") {
      res.end(`${sum}  widget.zip\n`);
    } else if (url === "/rows" || url === "/rows?passkey") {
      // A Netflix-like page: a menu, then a full-width row of 12 titles of which 4 fit,
      // paged by a transparent "next" arrow at the row's edge.
      res.setHeader("Content-Type", "text/html");
      const cards = Array.from({ length: 12 }, (_, i) => `<a href="#t${i}" class="card">T${i}</a>`).join("");
      res.end(`<!doctype html><title>Rows</title><style>
        body { margin: 0; } nav a { display: inline-block; width: 120px; height: 40px; margin: 8px; }
        .row { position: relative; overflow: hidden; width: 100vw; height: 160px; margin-top: 40px; }
        .track { display: flex; gap: 10px; transition: transform .2s; }
        .card { flex: none; width: calc((100vw - 30px) / 4); height: 140px; background: #345; }
        .next { position: absolute; right: 0; top: 40px; width: 28px; height: 56px; opacity: 0; }
      </style><nav><a href="#home">Home</a><a href="#shows">Shows</a></nav>
      <div class="row"><div class="track">${cards}</div><button class="next" aria-label="See more titles"></button></div>
      <script>
        let page = 0;
        document.querySelector(".next").onclick = () => {
          page = Math.min(page + 1, 2);
          document.querySelector(".track").style.transform = "translateX(calc(" + -page + " * (100vw + 10px)))";
        };
      </script>`);
    } else if (url === "/app" || url === "/app?page=2") {
      seenUserAgents.push(req.headers["user-agent"] ?? "");
      res.setHeader("Content-Type", "text/html");
      res.end(
        "<!doctype html><title>Test app</title><h1>Test app</h1>" +
          `<form onsubmit="event.preventDefault(); document.title = 'signed in'">` +
          '<input id="email"><input id="password" type="password"><button>Sign in</button></form>' +
          '<button id="card" data-left="0" onmouseleave="this.dataset.left++">Card</button>',
      );
    } else {
      res.statusCode = 404;
      res.end();
    }
  });
  await new Promise<void>((r) => fake.listen(0, "127.0.0.1", r));
  fakeURL = `http://127.0.0.1:${(fake.address() as AddressInfo).port}`;

  // Chromium with a DevTools port, as the kiosk unit starts it.
  context = await chromium.launchPersistentContext(join(tmp, "chromium"), {
    channel: process.env.PW_CHANNEL || undefined,
    headless: true,
    viewport: { width: 1280, height: 720 },
    // The autoplay flag is what image/files/kiosk.sh gives the TV's browser.
    args: [`--remote-debugging-port=${CDP_PORT}`, "--autoplay-policy=no-user-gesture-required"],
  });

  // tvshelld in kiosk-like connect mode.
  const state = join(tmp, "state");
  mkdirSync(state, { recursive: true });
  writeFileSync(
    join(state, "apps.yaml"),
    `apps:\n  - id: passkey\n    name: Passkey\n    url: ${fakeURL.replace("127.0.0.1", "localhost")}/rows?passkey\n    hidden: true\n  - id: rows\n    name: Rows\n    url: ${fakeURL}/rows\n    assist: true\n    hidden: true\n  - id: testapp\n    name: Test App\n    url: ${fakeURL}/app\n    userAgent: TVShellTest/1.0\n    assist: true\n    keys:\n      back: BrowserBack\n`,
  );
  const config = join(tmp, "config.yaml");
  writeFileSync(
    config,
    [
      `listen: 127.0.0.1:8098`,
      `stateDir: ${state}`,
      `browser: {mode: connect, debugURL: "http://127.0.0.1:${CDP_PORT}", maxBackgroundApps: 1}`,
      `cec: {enabled: false}`,
      `input: {gamepads: false, keySink: cdp}`,
      `admin: {requirePairing: false}`,
      `githubAPI: ${fakeURL}`,
    ].join("\n"),
  );
  const bin = join(tmp, "tvshelld");
  execFileSync("go", ["build", "-o", bin, "./cmd/tvshelld"], { cwd: repo, stdio: "inherit" });
  daemon = spawn(bin, ["-config", config, "-v"], { stdio: ["ignore", "pipe", "pipe"] });
  daemon.stdout?.on("data", (d) => (daemonLog += d));
  daemon.stderr?.on("data", (d) => (daemonLog += d));

  // The daemon opens the shell tab itself. A new tab starts at about:blank,
  // so poll the URLs rather than matching the "page" event.
  try {
    shell = await waitForPage((u) => u.includes("/shell/"));
    await expect(shell.locator(".app-tile").first()).toBeVisible();
  } catch (e) {
    console.log("tvshelld log:\n" + daemonLog);
    throw e;
  }
});

test.afterAll(async () => {
  daemon?.kill("SIGTERM");
  await context?.close();
  fake?.close();
});

test.afterEach(async ({}, info) => {
  if (info.status !== info.expectedStatus) console.log("tvshelld log:\n" + daemonLog);
});

test("shell renders the default layout and reports ready", async () => {
  await expect(shell.locator("tv-clock .clock-time")).toBeVisible();
  await expect(shell.locator(".app-tile")).toHaveCount(5); // 4 built-in + testapp
  await expect.poll(focusedApp).toBe("youtube");
  await expect.poll(() => daemonLog).toContain("shell ready");
});

test("remote actions reach the shell through DevTools key injection", async () => {
  await api("POST", "/api/remote", { action: "right" });
  await expect.poll(focusedApp).toBe("netflix");
  await api("POST", "/api/remote", { action: "right" });
  await expect.poll(focusedApp).toBe("disneyplus");
});

test("holding an admin remote button repeats it, like the real remote", async () => {
  await api("POST", "/api/remote", { action: "home" });
  await expect.poll(focusedApp).toBe("youtube");
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.getByRole("button", { name: "Remote" }).click();
  const right = admin.getByRole("button", { name: "▶", exact: true });
  const box = (await right.boundingBox())!;
  await admin.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await admin.mouse.down();
  await admin.waitForTimeout(1200); // past the repeat delay: several steps
  await admin.mouse.up();
  await expect.poll(focusedApp).toBe("testapp"); // the last tile
  await admin.waitForTimeout(500);
  expect(await focusedApp()).toBe("testapp"); // released: no more moves
  await admin.close();
  // Leave focus where the next test expects it.
  await api("POST", "/api/remote", { action: "left" });
  await api("POST", "/api/remote", { action: "left" });
  await expect.poll(focusedApp).toBe("disneyplus");
});

test("browser shortcuts like F12 (DevTools) are swallowed in the shell", async () => {
  await shell.evaluate(() => {
    (window as unknown as { __prevented: string[] }).__prevented = [];
    window.addEventListener("keydown", (e) => (window as unknown as { __prevented: string[] }).__prevented.push(`${e.key}:${e.defaultPrevented}`));
  });
  await shell.keyboard.press("F12");
  await shell.keyboard.press("Control+Shift+KeyI");
  await shell.keyboard.press("Control+KeyU");
  const seen = await shell.evaluate(() => (window as unknown as { __prevented: string[] }).__prevented);
  expect(seen).toEqual(expect.arrayContaining(["F12:true", "I:true", "u:true"]));
});

test("keyboard navigation works in the shell", async () => {
  await shell.keyboard.press("ArrowLeft");
  await expect.poll(focusedApp).toBe("netflix");
  await shell.keyboard.press("ArrowLeft");
  await expect.poll(focusedApp).toBe("youtube");
  await shell.keyboard.press("ArrowLeft"); // edge: stays put
  await expect.poll(focusedApp).toBe("youtube");
});

test("a layout saved by the editor appears on the TV without reload", async () => {
  const layout = await api("GET", "/api/layout");
  await expect(shell.locator(".clock-date")).toBeVisible();
  layout.pages[0].widgets.find((w: { id: string }) => w.id === "clock").settings = { showDate: false };
  await api("PUT", "/api/layout", layout);
  await expect(shell.locator(".clock-date")).toHaveCount(0);
});

test("a page with nothing to select doesn't trap the remote", async () => {
  const original = await api("GET", "/api/layout");
  const layout = structuredClone(original);
  layout.pages.push(
    { id: "clocks", name: "Clocks", widgets: [{ id: "c2", widget: "builtin:clock", x: 1, y: 1, w: 8, h: 4 }] },
    { id: "more", name: "More", widgets: [{ id: "a2", widget: "builtin:apps", x: 1, y: 9, w: 22, h: 4 }] },
  );
  await api("PUT", "/api/layout", layout);
  const page = () => shell.evaluate(() => (document.querySelector("tv-shell") as unknown as { page: number }).page);
  await expect.poll(() => shell.locator(".dots *").count()).toBe(3);
  // Right along the apps row until it runs off the end onto page 2.
  for (let i = 0; i < 10 && (await page()) === 0; i++) {
    await api("POST", "/api/remote", { action: "right" });
    await shell.waitForTimeout(150);
  }
  await expect.poll(page).toBe(1);
  await api("POST", "/api/remote", { action: "right" }); // only a clock here: on to the next page
  await expect.poll(page).toBe(2);
  await api("POST", "/api/remote", { action: "left" }); // back off the first app
  await expect.poll(page).toBe(1);
  await api("POST", "/api/remote", { action: "left" });
  await expect.poll(page).toBe(0);
  await expect.poll(focusedApp).toBe("testapp"); // arrives next to where we came from

  await api("PUT", "/api/layout", { ...original, revision: (await api("GET", "/api/layout")).revision });
  await api("POST", "/api/remote", { action: "home" });
});

test("changing a shader wallpaper takes effect at once", async () => {
  const shader = (r: number) =>
    `void mainImage(out vec4 c, in vec2 p) { c = vec4(${r.toFixed(1)}, 0.0, 0.0, 1.0); }`;
  // Red channel of one screen pixel in the wallpaper (a 1x1 PNG: after
  // inflating, a filter byte then RGB(A); with nothing before it, every PNG
  // filter leaves the values as they are).
  const red = async () => {
    const png = await shell.screenshot({ clip: { x: 5, y: 5, width: 1, height: 1 } });
    let i = 8;
    const idat: Buffer[] = [];
    while (i < png.length) {
      const len = png.readUInt32BE(i);
      const type = png.toString("ascii", i + 4, i + 8);
      if (type === "IDAT") idat.push(png.subarray(i + 8, i + 8 + len));
      i += 12 + len;
    }
    return inflateSync(Buffer.concat(idat))[1];
  };
  for (const r of [1, 0.5, 0]) {
    const layout = await api("GET", "/api/layout");
    layout.wallpaper = { kind: "shader", color: "#000", shader: shader(r), dim: 0 };
    await api("PUT", "/api/layout", layout);
    await expect.poll(red).toBeGreaterThanOrEqual(Math.round(r * 255) - 2);
    await expect.poll(red).toBeLessThanOrEqual(Math.round(r * 255) + 2);
  }
});

test("a widget installs from a GitHub release and runs sandboxed", async () => {
  const installed = await api("POST", "/api/widgets", { ref: "test/hello@v1.0.0" });
  expect(installed.manifest.id).toBe("io.github.richardwooding.hello");

  const layout = await api("GET", "/api/layout");
  layout.pages[0].widgets.push({
    id: "hello",
    widget: "io.github.richardwooding.hello",
    x: 10,
    y: 1,
    w: 6,
    h: 3,
    settings: { greeting: "Howzit" },
  });
  await api("PUT", "/api/layout", layout);

  const frame = shell.frameLocator("tv-widget-frame iframe");
  await expect(frame.locator(".greeting")).toHaveText("Howzit from a widget");

  // Transparent over the wallpaper: the frame's colour scheme must match
  // the shell's, or Chromium paints the frame white.
  await expect(frame.locator(":root")).toHaveCSS("color-scheme", "dark");
  // Widgets size themselves to their tile (cq units), and the clock and
  // installed widgets sit on the same card.
  await expect(frame.locator("body")).toHaveCSS("container-type", "size");
  const cardBg = (sel: string) => shell.locator(sel).first().evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(await cardBg("tv-widget-frame")).toBe(await cardBg('.cell[data-instance="clock"]'));
  expect(await cardBg("tv-widget-frame")).not.toBe("rgba(0, 0, 0, 0)");
  // The iframe fills its tile.
  const fill = await shell.locator("tv-widget-frame").evaluate((f) => {
    const a = f.getBoundingClientRect(), b = f.querySelector("iframe")!.getBoundingClientRect();
    return Math.round(b.width - a.width) + "," + Math.round(b.height - a.height);
  });
  expect(fill).toBe("0,0");

  // The widget's frame must not be same-origin with the shell.
  const sandbox = await shell.locator("tv-widget-frame iframe").getAttribute("sandbox");
  expect(sandbox).toBe("allow-scripts");

  // Focus it from the app row, enter it, and send it a key.
  await expect.poll(focusedApp).toBe("youtube");
  await api("POST", "/api/remote", { action: "up" });
  await expect(shell.locator("tv-widget-frame.focused")).toHaveCount(1);
  await api("POST", "/api/remote", { action: "ok" });
  await expect(frame.locator(".status")).toHaveText(/Interacting/);
  // Entered shows as a white ring.
  await expect(shell.locator("tv-widget-frame.entered")).toHaveCSS("outline-color", "rgb(255, 255, 255)");
  await api("POST", "/api/remote", { action: "down" });
  await expect(frame.locator(".key")).toHaveText("Last key: ArrowDown");
  // Keys went to the widget, not the shell's focus.
  await expect(shell.locator("tv-widget-frame.focused")).toHaveCount(1);
  await api("POST", "/api/remote", { action: "back" });
  await expect(frame.locator(".status")).toHaveText("Press OK to interact");
  // A key the widget doesn't use takes the remote back to the shell.
  await api("POST", "/api/remote", { action: "ok" });
  await expect(shell.locator("tv-widget-frame.entered")).toHaveCount(1);
  await api("POST", "/api/remote", { action: "up" }); // the widget passes Up back
  await expect(shell.locator("tv-widget-frame.entered")).toHaveCount(0);
  await expect(frame.locator(".status")).toHaveText("Press OK to interact");
  await expect(frame.locator(".key")).toHaveText("Last key: ArrowDown"); // Up never reached it
  // Down from the widget lands on whichever app tile sits beneath it.
  await api("POST", "/api/remote", { action: "down" });
  await expect(shell.locator("tv-widget-frame.focused")).toHaveCount(0);
  await expect(shell.locator(".app-tile.focused")).toHaveCount(1);
});

test("apps launch in their own tab with their user agent, and Home returns", async () => {
  await api("POST", "/api/apps/testapp/launch");
  const app = await waitForPage((u) => u.endsWith("/app"));
  await expect(app.locator("h1")).toHaveText("Test app");
  expect(seenUserAgents).toContain("TVShellTest/1.0");
  expect((await api("GET", "/api/info")).foreground).toBe("testapp");

  await api("POST", "/api/remote", { action: "home" });
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("");
});

test("text typed on a phone fills in a sign-in form in the app", async () => {
  await api("POST", "/api/apps/testapp/launch");
  const app = await waitForPage((u) => u.endsWith("/app"));
  await app.locator("#email").focus(); // on a TV: selected with the remote

  await api("POST", "/api/remote/text", { text: "me@example.com", key: "Tab" });
  await api("POST", "/api/remote/text", { text: "pässwörd 🔑x" });
  await api("POST", "/api/remote/text", { key: "Backspace" });
  await api("POST", "/api/remote/text", { key: "Enter" });

  await expect(app.locator("#email")).toHaveValue("me@example.com");
  await expect(app.locator("#password")).toHaveValue("pässwörd 🔑");
  await expect(app).toHaveTitle("signed in");

  await api("POST", "/api/remote", { action: "home" });
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("");
});

test("an app behind the home screen can't start playing media", async () => {
  await api("POST", "/api/apps/testapp/launch");
  const app = await waitForPage((u) => u.endsWith("/app"));
  await expect(app.locator("h1")).toHaveText("Test app");
  // A second of silence as a WAV, in an <audio> the test can play at will.
  await app.evaluate(() => {
    const rate = 8000, n = rate, buf = new ArrayBuffer(44 + n), v = new DataView(buf);
    const str = (o: number, t: string) => [...t].forEach((c, i) => v.setUint8(o + i, c.charCodeAt(0)));
    str(0, "RIFF"); v.setUint32(4, 36 + n, true); str(8, "WAVEfmt "); v.setUint32(16, 16, true);
    v.setUint16(20, 1, true); v.setUint16(22, 1, true); v.setUint32(24, rate, true); v.setUint32(28, rate, true);
    v.setUint16(32, 1, true); v.setUint16(34, 8, true); str(36, "data"); v.setUint32(40, n, true);
    for (let i = 0; i < n; i++) v.setUint8(44 + i, 128);
    const a = document.createElement("audio");
    a.src = URL.createObjectURL(new Blob([buf], { type: "audio/wav" }));
    a.loop = true;
    a.muted = true;
    document.body.append(a);
  });
  const play = () =>
    app.evaluate(async () => {
      const a = document.querySelector("audio")!;
      await a.play().catch(() => {});
      await new Promise((r) => setTimeout(r, 300));
      return a.paused;
    });
  expect(await play()).toBe(false); // in front: plays

  await api("POST", "/api/remote", { action: "home" });
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("");
  await expect.poll(() => app.evaluate(() => document.querySelector("audio")!.paused)).toBe(true);
  // The site tries to start it again (YouTube does) while the home screen is up.
  expect(await play()).toBe(true);

  await api("POST", "/api/apps/testapp/launch");
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("testapp");
  expect(await play()).toBe(false); // in front again: plays
  await app.evaluate(() => document.querySelector("audio")!.remove());
  await api("POST", "/api/remote", { action: "home" });
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("");
});

test("Back on an app's first page goes home, and relaunching shows the app", async () => {
  await api("POST", "/api/apps/testapp/launch");
  const app = await waitForPage((u) => u.includes("/app"));
  await app.goto(`${fakeURL}/app?page=2`); // a page inside the app
  await api("POST", "/api/remote", { action: "back" });
  await expect(app).toHaveURL(`${fakeURL}/app`); // back within the app
  expect((await api("GET", "/api/info")).foreground).toBe("testapp");

  await api("POST", "/api/remote", { action: "back" }); // first page: leave the app
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("");
  expect(app.url()).toBe(`${fakeURL}/app`); // not the blank page the tab started on

  await api("POST", "/api/apps/testapp/launch");
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("testapp");
  await expect(app.locator("h1")).toHaveText("Test app");
  await api("POST", "/api/remote", { action: "home" });
});

test("the TV helper hides the pointer, rings the selection and closes hover on leave", async () => {
  await api("POST", "/api/apps/testapp/launch");
  const app = await waitForPage((u) => u.includes("/app"));
  await expect(app.locator("h1")).toHaveText("Test app");
  await expect.poll(() => app.evaluate(() => getComputedStyle(document.body).cursor)).toBe("none");

  const card = app.locator("#card");
  await card.focus();
  const ring = app.locator("#tvshell-focus-ring");
  await expect(ring).toBeVisible();
  await expect
    .poll(async () => {
      const [r, c] = [await ring.boundingBox(), await card.boundingBox()];
      return !!r && !!c && r.x < c.x && r.y < c.y && r.x + r.width > c.x + c.width && r.y + r.height > c.y + c.height;
    })
    .toBe(true);

  await app.locator("#email").focus(); // the selection moves on
  await expect(card).toHaveAttribute("data-left", "1");
  await api("POST", "/api/remote", { action: "home" });
});

test("the TV helper's arrow navigation walks rows and pages them", async () => {
  await api("POST", "/api/apps/rows/launch");
  const page = await waitForPage((u) => u.endsWith("/rows"));
  await expect(page.locator(".card")).toHaveCount(12);
  const focused = () => page.evaluate(() => document.activeElement?.textContent?.trim());
  const press = async (action: string, expected: string) => {
    await api("POST", "/api/remote", { action });
    await expect.poll(focused).toBe(expected);
  };
  await press("down", "Home"); // nothing selected: start top-left
  await press("right", "Shows");
  await press("down", "T0"); // into the row
  await press("right", "T1");
  await press("right", "T2");
  await press("right", "T3");
  await press("right", "T4"); // the row pages via its hidden arrow
  await press("up", "Shows"); // the menu item nearest above T4
  await api("POST", "/api/remote", { action: "home" });
});

test("app tabs never register or offer a passkey", async () => {
  // localhost, not 127.0.0.1: an IP address can't be a WebAuthn site.
  await api("POST", "/api/apps/passkey/launch");
  const page = await waitForPage((u) => u.endsWith("/rows?passkey"));
  const result = await page.evaluate(async () => {
    const opts = { timeout: 1500, challenge: new Uint8Array(32) };
    const create = navigator.credentials
      .create({ publicKey: { ...opts, rp: { name: "t" }, user: { id: new Uint8Array(8), name: "u", displayName: "u" }, pubKeyCredParams: [{ type: "public-key", alg: -7 }] } })
      .then(() => "created", (e) => e.name);
    const get = navigator.credentials.get({ publicKey: opts }).then(() => "signed in", (e) => e.name);
    return Promise.all([create, get]);
  });
  // Both fail (the error name varies by request); neither may succeed.
  expect(result).not.toContain("created");
  expect(result).not.toContain("signed in");
  expect(result.every((r) => r.endsWith("Error"))).toBe(true);
  await api("POST", "/api/remote", { action: "home" });
});

test("the editor checks a widget for updates and updates it in place", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.getByRole("button", { name: "Widgets" }).click();
  const row = admin.locator("tr", { hasText: "io.github.richardwooding.hello" });
  await row.getByRole("button", { name: "Check for update" }).click();
  await expect(row.getByText("Up to date")).toBeVisible();

  latestHello = "v1.1.0";
  await admin.reload();
  await admin.getByRole("button", { name: "Widgets" }).click();
  await row.getByRole("button", { name: "Check for update" }).click();
  await row.getByRole("button", { name: "Update to v1.1.0" }).click();
  await expect(admin.locator(".banner.ok")).toContainText("updated to v1.1.0");
  const installed = await api("GET", "/api/widgets");
  expect(installed.find((w: { id: string }) => w.id === "io.github.richardwooding.hello").source).toContain("@v1.1.0");
  latestHello = "v1.0.0";
  radioWAV = silenceWAV(120);
  await admin.close();
});

test("the admin editor loads and shows the layout", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await expect(admin.getByRole("button", { name: "Layout" })).toBeVisible();
  await expect(admin.locator(".canvas .box")).toHaveCount(3); // clock, apps, hello
  await admin.close();
});

test("the Remote tab shows what's on the TV", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.getByRole("button", { name: "Remote" }).click();
  await admin.getByRole("button", { name: "Screenshot" }).click();
  const img = admin.locator(".screen-frame img");
  await expect(img).toBeVisible();
  // A real picture of the shell, at the TV's size.
  await expect.poll(() => img.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(300);
  await admin.getByRole("button", { name: "Live view" }).click();
  await expect(admin.getByRole("button", { name: "Stop live view" })).toBeVisible();
  await expect(admin.locator(".screen .row .muted")).toContainText("Live");
  await admin.getByRole("button", { name: "Layout" }).click(); // leaving the tab stops it
  await admin.close();
});

test("the Device tab lists paired browsers; forgetting this one signs it out", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  // Pair this browser the way a phone would: ask, read the PIN off the TV.
  await admin.evaluate(() =>
    fetch("/api/pair/start", { method: "POST", headers: { "X-Tvshell-Client": "admin" } }),
  );
  const pin = (await shell.locator(".overlay.pin .pin-code").textContent())!.trim();
  expect(pin).toMatch(/^\d{6}$/);
  const status = await admin.evaluate(
    (p) =>
      fetch("/api/pair/confirm", {
        method: "POST",
        headers: { "X-Tvshell-Client": "admin", "Content-Type": "application/json" },
        body: JSON.stringify({ pin: p }),
      }).then((r) => r.status),
    pin,
  );
  expect(status).toBe(200);
  await expect(shell.locator(".overlay.pin")).toHaveCount(0);

  await admin.reload();
  await expect(admin.getByRole("button", { name: "Sign out" })).toBeVisible();
  await admin.getByRole("button", { name: "Device" }).click();
  // No Bluetooth on the test machine: the section says so instead of failing.
  await expect(admin.locator("section.bt")).toContainText("This TV has no Bluetooth");
  const row = admin.locator(".devices tr").filter({ hasText: "This browser" });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText("Last used just now");

  admin.once("dialog", (d) => d.accept());
  await row.getByRole("button", { name: "Forget (sign out)" }).click();
  await expect(admin.getByRole("heading", { name: "Pair this browser with your TV" })).toBeVisible();
  await expect(admin.locator(".banner.ok")).toContainText("forgotten");
  expect(await api("GET", "/api/devices")).toEqual([]);
  await admin.close();
});

test("the Device tab checks for tvshell updates; a development build doesn't offer them", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.getByRole("button", { name: "Device" }).click();
  const sec = admin.locator("section.update");
  await expect(sec).toContainText("Installed: dev");
  await sec.getByRole("button", { name: "Check now" }).click();
  await expect(sec).toContainText("development build");
  await expect(sec).toContainText("The latest release is 0.2.99");
  await expect(sec.getByRole("button", { name: "Install update" })).toHaveCount(0);
  await expect(sec.getByText("Install updates automatically")).toHaveCount(0);
  const st = await api("GET", "/api/update");
  expect(st).toMatchObject({ current: "dev", dev: true, available: false, latest: { version: "0.2.99" } });
  await admin.close();
});

test("a pasted setting can be saved without leaving the field first", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.locator(".canvas .box").filter({ hasText: /apps/i }).first().click();
  const field = admin.getByLabel("Row title");
  await field.fill("Watch");
  // Still focused in the field: Save must already be live.
  await expect(field).toBeFocused();
  await admin.getByRole("button", { name: "Save to TV" }).click();
  await expect(admin.locator(".banner.ok")).toContainText("Saved");
  const l = await api("GET", "/api/layout");
  expect(l.pages[0].widgets.find((w: { widget: string }) => w.widget === "builtin:apps").settings.title).toBe("Watch");
  await admin.close();
});

test("an app ticked off in the admin leaves the TV's home screen, and comes back", async () => {
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.locator("header nav").getByRole("button", { name: "Apps", exact: true }).click();
  const netflix = admin.locator(".app-item", { hasText: "Netflix" });
  const box = netflix.getByRole("checkbox", { name: "Show on the TV" });
  await expect(box).toBeChecked();
  await box.uncheck();
  await expect(shell.locator('.app-tile[data-app="netflix"]')).toHaveCount(0);
  await expect(shell.locator(".app-tile")).toHaveCount(4);
  await expect(netflix).toHaveClass(/off/); // still listed in the admin
  await box.check();
  await expect(shell.locator('.app-tile[data-app="netflix"]')).toHaveCount(1);
  await expect(shell.locator(".app-tile")).toHaveCount(5);
  await admin.close();
});

test("pages turn by themselves after a while without a keypress, and a key stops them", async () => {
  const before = await api("GET", "/api/layout");
  // Two pages, and the setting switched on from the admin's Layout tab.
  const two = structuredClone(before);
  two.pages.push({ id: "second", name: "Second", widgets: [] });
  await api("PUT", "/api/layout", two);
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.getByRole("checkbox", { name: "Turn pages by themselves" }).check();
  await admin.getByRole("button", { name: "Save to TV" }).click();
  await expect.poll(async () => (await api("GET", "/api/layout")).autoAdvance).toEqual({
    idleSeconds: 120,
    pageSeconds: 30,
  });
  await admin.close();

  type Shell = { page: number; lastInput: number; lastTurn: number };
  const page = () => shell.evaluate(() => (document.querySelector("tv-shell") as unknown as Shell).page);
  // Pretend nobody has pressed a key for 2 minutes, then that a page
  // interval has passed since turning started.
  await shell.evaluate(() => {
    (document.querySelector("tv-shell") as unknown as Shell).lastInput -= 121_000;
  });
  await expect
    .poll(() => shell.evaluate(() => (document.querySelector("tv-shell") as unknown as Shell).lastTurn))
    .toBeGreaterThan(0);
  expect(await page()).toBe(0); // the first turn waits a full interval
  await shell.evaluate(() => {
    (document.querySelector("tv-shell") as unknown as Shell).lastTurn -= 31_000;
  });
  await expect.poll(page).toBe(1);

  // A key stops it where it is.
  await shell.keyboard.press("Shift");
  await shell.evaluate(() => {
    (document.querySelector("tv-shell") as unknown as Shell).lastTurn -= 31_000;
  });
  await shell.waitForTimeout(1500);
  expect(await page()).toBe(1);

  const cur = await api("GET", "/api/layout");
  await api("PUT", "/api/layout", { ...before, revision: cur.revision });
  await expect.poll(page).toBe(0);
});

test("pages can be reordered in the admin with the move buttons and by dragging a tab", async () => {
  const before = await api("GET", "/api/layout");
  const three = structuredClone(before);
  const first = three.pages[0].name;
  three.pages.push({ id: "second", name: "Second", widgets: [] }, { id: "third", name: "Third", widgets: [] });
  await api("PUT", "/api/layout", three);
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  const tabs = admin.locator(".pages button.tab");
  await expect(tabs).toHaveText([first, "Second", "Third"]);

  // Move buttons act on the open page; the first page can't move earlier.
  await expect(admin.getByRole("button", { name: "◀ Move" })).toBeDisabled();
  await tabs.filter({ hasText: "Third" }).click();
  await expect(admin.getByRole("button", { name: "Move ▶" })).toBeDisabled();
  await admin.getByRole("button", { name: "◀ Move" }).click();
  await expect(tabs).toHaveText([first, "Third", "Second"]);
  await expect(tabs.filter({ hasText: "Third" })).toHaveClass(/on/); // still open

  // Drag "Second" onto the first tab.
  await tabs.filter({ hasText: "Second" }).dragTo(tabs.first());
  await expect(tabs).toHaveText(["Second", first, "Third"]);

  await admin.getByRole("button", { name: "Save to TV" }).click();
  await expect(admin.locator(".banner.ok")).toContainText("Saved");
  const l = await api("GET", "/api/layout");
  expect(l.pages.map((p: { name: string }) => p.name)).toEqual(["Second", first, "Third"]);
  await admin.close();
  const cur = await api("GET", "/api/layout");
  await api("PUT", "/api/layout", { ...before, revision: cur.revision });
});

test("a page's widgets stay loaded when the page is turned, and are told they're hidden", async () => {
  const before = await api("GET", "/api/layout");
  await api("POST", "/api/widgets", { ref: "test/hello@v1.0.0" });
  const two = structuredClone(before);
  two.pages[0].widgets = two.pages[0].widgets.filter((w: { id: string }) => w.id !== "hello");
  two.pages[0].widgets.push({ id: "hello", widget: "io.github.richardwooding.hello", x: 10, y: 1, w: 6, h: 3 });
  const apps = two.pages[0].widgets.find((w: { widget: string }) => w.widget === "builtin:apps");
  two.pages.push({ id: "second", name: "Second", widgets: [{ ...apps, id: "apps2" }] });
  await api("PUT", "/api/layout", two);

  await expect(shell.locator("nav.dots span")).toHaveCount(2); // the TV has the two pages
  const hello = shell.frameLocator("tv-widget-frame iframe");
  await expect(hello.locator(".greeting")).toBeVisible();
  const frame = () => shell.frames().find((f) => f.url().includes("widget-host/io.github.richardwooding.hello"))!;
  // A mark inside the widget, gone if its iframe is reloaded; and a log of
  // the visibility messages it gets.
  await frame().evaluate(() => {
    const w = window as unknown as { mark: number; vis: boolean[] };
    w.mark = 42;
    w.vis = [];
    addEventListener("message", (e) => {
      if (e.data?.type === "visibility") w.vis.push(e.data.visible);
    });
  });

  await shell.keyboard.press("PageDown");
  await expect(shell.locator(".grid.on")).toHaveAttribute("data-page", "second");
  // Focus is on the showing page, never on the hidden widget.
  await expect(shell.locator(".grid.on .focused")).toHaveCount(1);
  await expect(shell.locator("tv-widget-frame.focused")).toHaveCount(0);
  await expect(shell.locator("tv-widget-frame")).toHaveCount(1); // kept, not removed
  await expect(shell.locator("tv-widget-frame")).not.toBeVisible();
  for (let i = 0; i < 3; i++) await shell.keyboard.press("ArrowDown");
  await expect(shell.locator(".grid.on .focused")).toHaveCount(1);

  await shell.keyboard.press("PageUp");
  await expect(shell.locator(".grid.on")).not.toHaveAttribute("data-page", "second");
  await expect(hello.locator(".greeting")).toBeVisible();
  // Chromium can deliver messages to a frame on a hidden page late, so wait
  // for them rather than reading once.
  await expect
    .poll(() =>
      frame().evaluate(() => {
        const w = window as unknown as { mark: number; vis: boolean[] };
        return { mark: w.mark, vis: w.vis };
      }),
    )
    .toEqual({ mark: 42, vis: [false, true] });

  const cur = await api("GET", "/api/layout");
  await api("PUT", "/api/layout", { ...before, revision: cur.revision });
});

test("a radio station added in the admin plays on its page, and stops while an app is open", async () => {
  const before = await api("GET", "/api/layout");
  const admin = await context.newPage();
  await admin.goto(`${DAEMON}/admin/`);
  await admin.getByRole("navigation").getByRole("button", { name: "Music" }).click();
  await admin.getByLabel("Add a station").fill(`${fakeURL}/radio.pls`);
  await admin.getByRole("button", { name: "Add", exact: true }).click();
  // The playlist's title names it, and the stream behind it is what's stored.
  await expect(admin.locator(".stations strong")).toHaveText("E2E Radio");
  await admin.getByRole("navigation").getByRole("button", { name: "Layout" }).click();
  await admin.getByLabel(/Music on the .* page/).selectOption({ label: "E2E Radio" });
  await admin.getByRole("button", { name: "Save to TV" }).click();
  await expect.poll(async () => (await api("GET", "/api/layout")).pages[0].music).toBe("e2e-radio");
  const saved = await api("GET", "/api/layout");
  expect(saved.music.stations[0]).toMatchObject({ url: `${fakeURL}/radio.wav`, source: `${fakeURL}/radio.pls` });
  await admin.close();

  const audio = () =>
    shell.evaluate(() => {
      const a = document.querySelector<HTMLAudioElement>("#tv-music")!;
      return { paused: a.paused, time: a.currentTime, src: a.getAttribute("src") ?? "" };
    });
  await expect.poll(async () => (await audio()).paused).toBe(false);
  const t0 = (await audio()).time;
  await expect.poll(async () => (await audio()).time).toBeGreaterThan(t0 + 0.3);
  expect((await audio()).src).toBe(`${fakeURL}/radio.wav`);

  // An app in front hides the shell tab: the music stops, and drops the stream.
  await api("POST", "/api/apps/testapp/launch");
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("testapp");
  await expect.poll(async () => (await audio()).src).toBe("");
  await api("POST", "/api/remote", { action: "home" });
  await expect.poll(async () => (await api("GET", "/api/info")).foreground).toBe("");
  await expect.poll(async () => (await audio()).paused).toBe(false);

  // The remote's play/pause key pauses it, and plays it again.
  await api("POST", "/api/remote", { action: "playpause" });
  await expect.poll(async () => (await audio()).paused).toBe(true);
  await api("POST", "/api/remote", { action: "playpause" });
  await expect.poll(async () => (await audio()).paused).toBe(false);

  const cur = await api("GET", "/api/layout");
  await api("PUT", "/api/layout", { ...before, revision: cur.revision });
  await expect.poll(async () => (await audio()).src).toBe("");
});
