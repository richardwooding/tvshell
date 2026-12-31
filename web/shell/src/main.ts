import "./styles.css";
import "./shell";

// Browser shortcuts a keyboard can hit by accident (Logitech volume keys
// send F12 without Fn): DevTools, view source, print, save, open. In the
// kiosk they only bring up dialogs that the remote can't close. App tabs get
// the same guard from tvshelld.
window.addEventListener(
  "keydown",
  (e) => {
    const k = e.key.toLowerCase();
    const mod = e.ctrlKey || e.metaKey;
    if (e.key === "F12" || (mod && e.shiftKey && "ijck".includes(k)) || (mod && !e.shiftKey && "upso".includes(k))) {
      e.preventDefault();
    }
  },
  true,
);
