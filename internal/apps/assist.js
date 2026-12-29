// tvshell TV helper. Injected (in an isolated world) into streaming sites
// that are built for a mouse, such as Netflix, Disney+ and Prime Video, to
// make them usable with a TV remote:
//
//  1. Hide the mouse pointer.
//  2. Ignore hover from a pointer that isn't moving. Content scrolling
//     under a parked pointer would otherwise open hover previews; a real
//     mouse that moves still works.
//  3. Arrow-key navigation of our own: rows of titles left/right, the
//     nearest title in the row above/below, row "next" arrows clicked at a
//     row's end. Chromium's built-in spatial navigation gets stuck on the
//     small row arrows of sites like Netflix.
//  4. A large focus ring around the selection, which these sites hide.
//  5. When the selection moves on, tell the old element the pointer left,
//     so pending hover previews close, and keep the selection centred.
//  6. Per-site rules: hide preview pop-ups, and silence autoplaying
//     trailers outside the player.
(() => {
  if (window.__tvshellAssist) return;
  window.__tvshellAssist = true;

  const REAL_MOVE_GRACE_MS = 2000;
  const PARK_MARGIN = 3; // px from the bottom-right corner

  // --- site rules ------------------------------------------------------------
  const SITES = {
    "www.netflix.com": {
      // The "mini modal" opens over a title when it is selected and takes
      // the next arrow press. The full details modal (OK) is kept.
      hide: [".previewModal--wrapper.mini-modal"],
      // Trailers in the billboard and previews play with sound; only the
      // player (/watch/...) should.
      player: /^\/watch\//,
    },
    "www.primevideo.com": {
      // Menus (account and "Sign In", categories, My Stuff) open only on
      // hover: hover what is selected in the top bar, as a mouse would.
      // Not titles: a hovered title grows over its neighbours.
      hover: "[data-testid^='pv-nav']",
      // Each row's own paging buttons: used to page, never selected.
      next: "[data-testid='right-arrow']",
      prev: "[data-testid='left-arrow']",
      // Extra stops in and above rows.
      skip: "[data-testid='see-more'], [data-testid='details-icon'], [data-testid='draper-player-link']",
    },
  };
  const site = SITES[location.hostname] || {};

  // --- 1. pointer hidden, 6. hidden elements --------------------------------
  const style = document.createElement("style");
  style.textContent = `
    *, *::before, *::after { cursor: none !important; }
    html, body { scrollbar-width: none !important; }
    ::-webkit-scrollbar { display: none !important; }
    #tvshell-focus-ring {
      position: fixed; z-index: 2147483647; pointer-events: none; display: none;
      border: 4px solid #fff; border-radius: 10px;
      box-shadow: 0 0 0 3px rgba(0, 0, 0, 0.65), 0 0 28px rgba(255, 255, 255, 0.55);
      transition: left 0.12s ease-out, top 0.12s ease-out, width 0.12s ease-out, height 0.12s ease-out;
    }
    ${(site.hide || []).map((s) => `${s} { display: none !important; }`).join("\n")}`;
  const ring = document.createElement("div");
  ring.id = "tvshell-focus-ring";
  const attach = () => {
    const root = document.documentElement;
    if (!root) return false;
    if (!style.isConnected) root.appendChild(style);
    if (!ring.isConnected) root.appendChild(ring);
    return true;
  };
  if (!attach()) document.addEventListener("readystatechange", attach, { once: true });

  // --- 2. hover only from a pointer that really moves ------------------------
  let lastRealMove = -Infinity;
  const parked = (e) =>
    e.clientX >= innerWidth - PARK_MARGIN && e.clientY >= innerHeight - PARK_MARGIN;
  const stale = () => performance.now() - lastRealMove > REAL_MOVE_GRACE_MS;
  const onMove = (e) => {
    if (!e.isTrusted) return;
    if ((e.movementX || e.movementY) && !parked(e)) {
      lastRealMove = performance.now();
      return;
    }
    if (stale()) e.stopImmediatePropagation();
  };
  addEventListener("pointermove", onMove, true);
  addEventListener("mousemove", onMove, true);
  for (const type of ["pointerover", "pointerenter", "mouseover", "mouseenter"]) {
    addEventListener(type, (e) => e.isTrusted && stale() && e.stopImmediatePropagation(), true);
  }

  // --- 3. arrow-key navigation ---------------------------------------------
  const FOCUSABLE =
    'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"]), [role="button"], [role="link"], [role="tab"], [role="menuitem"], [role="option"]';
  const MIN_W = 36; // narrower than this: row scroll arrows and the like
  const MIN_H = 16;

  const visible = (el, r) => {
    if (r.width < 1 || r.height < 1) return false;
    if (r.right <= 0 || r.left >= innerWidth) return false; // off-screen in a slider
    if (el.closest("[aria-hidden='true'], [inert]")) return false;
    const cs = getComputedStyle(el);
    return cs.visibility !== "hidden" && cs.opacity !== "0";
  };

  // Elements in an open dialog take over navigation.
  const scope = () => {
    const dialogs = [...document.querySelectorAll("[role='dialog'], [aria-modal='true'], dialog[open]")].filter((d) => {
      const r = d.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && getComputedStyle(d).visibility !== "hidden";
    });
    return dialogs.at(-1) || document;
  };

  const candidates = (root) => {
    const out = [];
    const skip = [site.skip, site.next, site.prev].filter(Boolean).join(", ");
    for (const el of root.querySelectorAll(FOCUSABLE)) {
      if (el.disabled || el === ring) continue;
      if (skip && el.closest(skip)) continue;
      const r = el.getBoundingClientRect();
      if (!visible(el, r) || r.width < MIN_W || r.height < MIN_H) continue;
      // Skip an element whose focusable child is also a candidate.
      out.push({ el, r });
    }
    return out.filter((c) => !out.some((o) => o !== c && c.el.contains(o.el) && o.r.width * o.r.height > 0.6 * c.r.width * c.r.height));
  };

  const overlap = (a0, a1, b0, b1) => Math.max(0, Math.min(a1, b1) - Math.max(a0, b0));

  // Best candidate from rect `cur` in direction `dir`.
  const pick = (cands, cur, dir) => {
    const horizontal = dir === "left" || dir === "right";
    const sign = dir === "right" || dir === "down" ? 1 : -1;
    const cx = (r) => r.left + r.width / 2;
    let best = null;
    let bestScore = Infinity;
    if (horizontal) {
      // Same row first: enough vertical overlap.
      for (const c of cands) {
        const d = (cx(c.r) - cx(cur)) * sign;
        if (d <= 2) continue;
        // Mostly level with each other, and not a small item beside a big
        // one behind it (a menu bar over a full-width banner).
        const ov = overlap(cur.top, cur.bottom, c.r.top, c.r.bottom);
        if (ov < Math.min(cur.height, c.r.height) * 0.5 || ov < Math.max(cur.height, c.r.height) * 0.3) continue;
        if (d < bestScore) [best, bestScore] = [c, d];
      }
      return best;
    }
    // Up/down: the nearest row in that direction, then the closest in x.
    // Above or below by centre; never a backdrop the current item sits on
    // (a banner behind the menu bar).
    const cy = (r) => r.top + r.height / 2;
    const behind = (r) => r.left <= cur.left + 2 && r.right >= cur.right - 2 && r.top <= cur.top + 2 && r.bottom >= cur.bottom - 2;
    const ahead = cands.filter((c) => (cy(c.r) - cy(cur)) * sign > Math.min(cur.height, c.r.height) / 2 && !behind(c.r));
    if (!ahead.length) return null;
    const rowDist = (c) => Math.max(0, sign > 0 ? c.r.top - cur.bottom : cur.top - c.r.bottom);
    const nearest = Math.min(...ahead.map(rowDist));
    for (const c of ahead) {
      if (rowDist(c) > nearest + 48) continue;
      const score = Math.abs(cx(c.r) - cx(cur)) + rowDist(c) * 0.1;
      if (score < bestScore) [best, bestScore] = [c, score];
    }
    return best;
  };

  // A row's own "next"/"previous" arrow, for when the row continues
  // off-screen. It sits at the screen edge of the row, often on top of the
  // half-visible last title.
  const rowArrow = (cur, dir, el) => {
    const pager = dir === "right" ? site.next : site.prev;
    if (pager && el) {
      // The site's own button, in the nearest container that has one.
      for (let x = el.parentElement, i = 0; x && i < 10; x = x.parentElement, i++) {
        const b = x.querySelector(pager);
        if (!b) continue;
        // It must belong to this row: level with the selection.
        const r = b.getBoundingClientRect();
        if (overlap(cur.top, cur.bottom, r.top, r.bottom) < Math.min(cur.height, r.height) * 0.5) return null;
        return b.disabled || b.getAttribute("aria-disabled") === "true" ? null : b;
      }
      return null;
    }
    let best = null;
    for (const el of scope().querySelectorAll("button, [role='button']")) {
      const r = el.getBoundingClientRect();
      // Not visible(): these arrows are often transparent until the row is
      // hovered, which never happens here.
      if (r.width < 1 || r.width >= MIN_W * 2 || r.right <= 0 || r.left >= innerWidth) continue;
      if (el.disabled || el.closest("[aria-hidden='true']") || getComputedStyle(el).visibility === "hidden") continue;
      if (overlap(cur.top, cur.bottom, r.top, r.bottom) < Math.min(cur.height, r.height) * 0.5) continue;
      const x = r.left + r.width / 2;
      if (dir === "right" ? x < innerWidth / 2 : x > innerWidth / 2) continue;
      if (!best || (dir === "right" ? x > best.x : x < best.x)) best = { el, x };
    }
    return best && best.el;
  };

  // After a row pages: the first fully visible title in that row, from the
  // side we came from.
  const firstInRow = (band, dir) => {
    const row = candidates(scope()).filter(
      (c) => overlap(band.top, band.bottom, c.r.top, c.r.bottom) >= Math.min(band.height, c.r.height) * 0.5 && c.r.left >= 0 && c.r.right <= innerWidth,
    );
    row.sort((a, b) => (dir === "right" ? a.r.left - b.r.left : b.r.left - a.r.left));
    return row[0];
  };

  const focusEl = (el) => {
    el.focus({ preventScroll: true });
    if (document.activeElement !== el) {
      // Not natively focusable (e.g. a div with a click handler).
      el.setAttribute("tabindex", "-1");
      el.focus({ preventScroll: true });
    }
  };

  const current = () => {
    let el = document.activeElement;
    while (el && el.shadowRoot && el.shadowRoot.activeElement) el = el.shadowRoot.activeElement;
    if (!el || el === document.body || el === document.documentElement) return null;
    return el;
  };

  const inPlayer = () => {
    if (site.player && site.player.test(location.pathname)) return true;
    return [...document.querySelectorAll("video")].some((v) => {
      const r = v.getBoundingClientRect();
      return !v.paused && r.width * r.height > 0.8 * innerWidth * innerHeight;
    });
  };

  let busy = false;
  const navigate = (dir) => {
    const root = scope();
    const cands = candidates(root);
    if (!cands.length) return;
    const cur = current();
    const curRect = cur && root.contains(cur) ? cur.getBoundingClientRect() : null;
    if (!curRect || curRect.width === 0) {
      // Nothing selected yet: start at the top-left of what's on screen.
      const onScreen = cands.filter((c) => c.r.top >= 0 && c.r.bottom <= innerHeight);
      const first = (onScreen.length ? onScreen : cands).sort((a, b) => a.r.top - b.r.top || a.r.left - b.r.left)[0];
      focusEl(first.el);
      return;
    }
    const next = pick(cands.filter((c) => c.el !== cur && !c.el.contains(cur)), curRect, dir);
    const horizontal = dir === "left" || dir === "right";
    // A title mostly off the edge of its row: page the row instead.
    const onScreen = (r) => overlap(0, innerWidth, r.left, r.right) / r.width;
    const paged = horizontal && (!next || onScreen(next.r) < 0.5) && rowArrow(curRect, dir, cur);
    if (next && !paged) {
      focusEl(next.el);
      return;
    }
    if (horizontal) {
      // End of the visible part of a row: page the row, then carry on.
      const arrow = rowArrow(curRect, dir, cur);
      if (!arrow || busy) return;
      busy = true;
      const band = { top: curRect.top, bottom: curRect.bottom, height: curRect.height };
      arrow.click();
      // Wait for the row to stop sliding (sites animate at different
      // speeds), then select the first title that came into view.
      // Some start sliding only after a pause: wait for movement, then
      // for it to stop (at most ~3 s; ~1.2 s if the row never moves).
      const start = cur.getBoundingClientRect().left;
      let last = start;
      let tries = 0;
      const settle = () => {
        const x = cur.getBoundingClientRect().left;
        const moved = Math.abs(x - start) > 1;
        const still = Math.abs(x - last) <= 1;
        last = x;
        tries++;
        if (!(moved && still) && tries < 25 && (moved || tries < 10)) {
          setTimeout(settle, 120);
          return;
        }
        busy = false;
        const after = firstInRow(band, dir);
        if (after) focusEl(after.el);
      };
      setTimeout(settle, 150);
    }
  };

  // For debugging over DevTools: this world is private to tvshell.
  window.__tvshellNav = { navigate, candidates, scope, pick, rowArrow, current, inPlayer };

  const DIRS = { ArrowUp: "up", ArrowDown: "down", ArrowLeft: "left", ArrowRight: "right" };
  addEventListener(
    "keydown",
    (e) => {
      const dir = DIRS[e.key];
      if (!dir || e.altKey || e.ctrlKey || e.metaKey) return;
      if (inPlayer()) return; // the player uses arrows to seek and for volume
      const el = current();
      const editing =
        el && (el.isContentEditable || el.tagName === "TEXTAREA" || (el.tagName === "INPUT" && !/^(button|checkbox|radio|submit|reset)$/.test(el.type)));
      if (editing && (dir === "left" || dir === "right")) return;
      if (el && el.tagName === "SELECT") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      navigate(dir);
    },
    true,
  );

  // --- 4. focus ring -------------------------------------------------------
  const place = () => {
    attach();
    const el = current();
    const r = el && el.tagName !== "IFRAME" && el.tagName !== "VIDEO" && el.getBoundingClientRect();
    if (!r || (r.width === 0 && r.height === 0) || document.fullscreenElement || inPlayer()) {
      ring.style.display = "none";
      return;
    }
    const pad = 5;
    ring.style.display = "block";
    ring.style.left = `${r.left - pad}px`;
    ring.style.top = `${r.top - pad}px`;
    ring.style.width = `${r.width + 2 * pad}px`;
    ring.style.height = `${r.height + 2 * pad}px`;
  };

  // --- 5. move "hover" with the selection, centre the new one --------------
  // As a mouse moving from one element to the other would: out/over on the
  // two, leave on what is left behind, enter (on hover sites) on what is
  // entered. A menu stays open while the selection moves into it.
  const chain = (el) => {
    const list = [];
    for (let x = el; x && x !== document.documentElement; x = x.parentElement) list.push(x);
    return list;
  };
  const fire = (el, Ctor, type, bubbles, related) =>
    el.dispatchEvent(new Ctor(type, { bubbles, cancelable: true, view: window, relatedTarget: related }));
  const moveHover = (from, to) => {
    const enter = !!(to && site.hover && to.closest(site.hover));
    if (from) {
      const rel = enter ? to : document.body;
      fire(from, PointerEvent, "pointerout", true, rel);
      fire(from, MouseEvent, "mouseout", true, rel);
      for (const x of chain(from)) {
        if (enter && x.contains(to)) break;
        fire(x, PointerEvent, "pointerleave", false, rel);
        fire(x, MouseEvent, "mouseleave", false, rel);
      }
    }
    if (enter) {
      fire(to, PointerEvent, "pointerover", true, from);
      fire(to, MouseEvent, "mouseover", true, from);
      const entered = chain(to).filter((x) => !from || !x.contains(from)).reverse();
      for (const x of entered) {
        fire(x, PointerEvent, "pointerenter", false, from);
        fire(x, MouseEvent, "mouseenter", false, from);
      }
    }
  };
  document.addEventListener(
    "focusin",
    (e) => {
      const el = e.target;
      if (el instanceof Element && el.tagName !== "IFRAME") {
        const r = el.getBoundingClientRect();
        if (r.top < innerHeight * 0.2 || r.bottom > innerHeight * 0.8) {
          el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
        }
        if (!(e.relatedTarget instanceof Element)) moveHover(null, el);
      }
      place();
    },
    true,
  );
  document.addEventListener(
    "focusout",
    (e) => {
      if (e.target instanceof Element) moveHover(e.target, e.relatedTarget instanceof Element ? e.relatedTarget : null);
      requestAnimationFrame(place);
    },
    true,
  );
  addEventListener("scroll", place, { capture: true, passive: true });
  addEventListener("resize", place);
  document.addEventListener("fullscreenchange", place);

  // --- 6. silence trailers outside the player --------------------------------
  const silence = () => {
    if (!site.player || site.player.test(location.pathname)) return;
    for (const v of document.querySelectorAll("video")) {
      if (!v.muted) v.muted = true;
      if (!v.paused) v.pause();
    }
  };

  // Catch each video the moment it starts (play doesn't bubble, but it
  // does pass through the capture phase); the interval is a backstop.
  if (site.player) {
    const onPlay = (e) => {
      const v = e.target;
      if (v instanceof HTMLMediaElement && !site.player.test(location.pathname)) {
        v.muted = true;
        v.pause();
      }
    };
    document.addEventListener("play", onPlay, true);
    document.addEventListener("playing", onPlay, true);
  }

  setInterval(() => {
    place(); // cards grow and slide in animations; keep the ring on them
    silence();
  }, 200);
})();
