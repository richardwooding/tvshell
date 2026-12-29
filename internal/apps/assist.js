// tvshell TV helper. Injected (in an isolated world) into streaming sites
// that are built for a mouse, such as Netflix, Disney+ and Prime Video, to
// make them usable with a TV remote and Chromium's spatial navigation:
//
//  1. Hide the mouse pointer. tvshelld parks it in the bottom-right corner.
//  2. Ignore hover from a pointer that is not moving. Content scrolling
//     under the parked pointer would otherwise open hover previews. A real
//     mouse that moves still works.
//  3. Draw a large focus ring around the selected element, which these
//     sites hide.
//  4. When the selection moves on, tell the old element the pointer left,
//     so pending hover previews close, and keep the selection centred.
(() => {
  if (window.__tvshellAssist) return;
  window.__tvshellAssist = true;

  const REAL_MOVE_GRACE_MS = 2000;
  const PARK_MARGIN = 3; // px from the bottom-right corner

  // --- 1. pointer hidden ---------------------------------------------------
  const style = document.createElement("style");
  style.textContent = `
    *, *::before, *::after { cursor: none !important; }
    #tvshell-focus-ring {
      position: fixed; z-index: 2147483647; pointer-events: none; display: none;
      border: 4px solid #fff; border-radius: 10px;
      box-shadow: 0 0 0 3px rgba(0, 0, 0, 0.65), 0 0 28px rgba(255, 255, 255, 0.55);
      transition: left 0.12s ease-out, top 0.12s ease-out, width 0.12s ease-out, height 0.12s ease-out;
    }`;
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
    addEventListener(
      type,
      (e) => {
        if (e.isTrusted && stale()) e.stopImmediatePropagation();
      },
      true,
    );
  }

  // --- 3. focus ring -------------------------------------------------------
  const focused = () => {
    let el = document.activeElement;
    while (el && el.shadowRoot && el.shadowRoot.activeElement) el = el.shadowRoot.activeElement;
    if (!el || el === document.body || el === document.documentElement) return null;
    if (el.tagName === "IFRAME" || el.tagName === "VIDEO") return null;
    return el;
  };
  const place = () => {
    attach();
    const el = focused();
    const r = el && el.getBoundingClientRect();
    if (!r || (r.width === 0 && r.height === 0) || document.fullscreenElement) {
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

  // --- 4. leave the old element, centre the new one ------------------------
  const leave = (el) => {
    const init = { bubbles: true, cancelable: true, view: window, relatedTarget: document.body };
    el.dispatchEvent(new PointerEvent("pointerout", init));
    el.dispatchEvent(new MouseEvent("mouseout", init));
    const once = { ...init, bubbles: false };
    el.dispatchEvent(new PointerEvent("pointerleave", once));
    el.dispatchEvent(new MouseEvent("mouseleave", once));
  };

  document.addEventListener(
    "focusin",
    (e) => {
      const el = e.target;
      if (el instanceof Element && el.tagName !== "IFRAME") {
        el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
      }
      place();
    },
    true,
  );
  document.addEventListener(
    "focusout",
    (e) => {
      if (e.target instanceof Element) leave(e.target);
      requestAnimationFrame(place);
    },
    true,
  );
  addEventListener("scroll", place, { capture: true, passive: true });
  addEventListener("resize", place);
  document.addEventListener("fullscreenchange", place);
  // Cards grow and slide in animations; keep the ring on them.
  setInterval(place, 200);
})();
