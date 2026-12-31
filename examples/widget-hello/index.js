// A dependency-free tvshell widget. Real widgets would
// `import { defineWidget } from "@richardwooding/tvshell-widget-sdk"` and bundle it; the SDK
// call is equivalent to the global assignment below.
const widget = {
  mount(root, ctx) {
    root.innerHTML = `
      <div style="height:100%;display:flex;flex-direction:column;justify-content:center;padding:1.2vw;font-size:1.6vw">
        <div class="greeting" style="font-size:2.4vw;font-weight:600"></div>
        <div class="status" style="opacity:.7"></div>
        <div class="key" style="opacity:.7"></div>
      </div>`;
    const $ = (s) => root.querySelector(s);
    const render = (s) => ($(".greeting").textContent = `${s.greeting ?? "Hello"} from a widget`);
    render(ctx.settings);
    $(".status").textContent = "Press OK to interact";
    const offs = [
      ctx.onSettings(render),
      ctx.onEnter(() => ($(".status").textContent = "Interacting: press Back to leave")),
      ctx.onExit(() => ($(".status").textContent = "Press OK to interact")),
      ctx.onKey((k) => {
        // Keys this widget doesn't use go back to the shell, which leaves
        // the widget and moves on: the remote never seems dead.
        if (k === "ArrowLeft" || k === "ArrowRight" || k === "ArrowUp") return false;
        $(".key").textContent = `Last key: ${k}`;
        if (k === "Enter") ctx.exit();
      }),
    ];
    return () => offs.forEach((off) => off());
  },
};

globalThis.__tvshellWidget = widget;
export default widget;
