import { LitElement, html } from "lit";

/** builtin:clock. Settings: format24h (bool), showSeconds (bool), showDate (bool). */
export class TvClock extends LitElement {
  settings: Record<string, unknown> = {};
  private timer = 0;

  protected createRenderRoot() {
    return this;
  }

  connectedCallback() {
    super.connectedCallback();
    const tick = () => {
      this.requestUpdate();
      const ms = this.settings.showSeconds ? 1000 - (Date.now() % 1000) : 60_000 - (Date.now() % 60_000);
      this.timer = window.setTimeout(tick, ms + 5);
    };
    tick();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    clearTimeout(this.timer);
  }

  protected render() {
    const now = new Date();
    const s = this.settings;
    const time = now.toLocaleTimeString(undefined, {
      hour: "2-digit",
      minute: "2-digit",
      second: s.showSeconds ? "2-digit" : undefined,
      hour12: s.format24h === undefined ? undefined : !s.format24h,
    });
    const date = now.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" });
    return html`<div class="clock">
      <div class="clock-time">${time}</div>
      ${s.showDate === false ? "" : html`<div class="clock-date">${date}</div>`}
    </div>`;
  }
}
customElements.define("tv-clock", TvClock);
