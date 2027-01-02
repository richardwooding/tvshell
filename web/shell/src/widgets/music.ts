import { LitElement, html } from "lit";
import { music } from "../music";

/** builtin:music: what's playing on this page. No settings. */
export class TvMusic extends LitElement {
  /** The station this widget's page plays, if any. */
  stationId = "";
  private off?: () => void;

  protected createRenderRoot() {
    return this;
  }

  connectedCallback() {
    super.connectedCallback();
    this.off = music.onChange(() => this.requestUpdate());
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this.off?.();
  }

  protected render() {
    const st = music.station;
    if (!this.stationId || !st || st.id !== this.stationId) {
      return html`<div class="music idle">
        ${note()}
        <div class="music-text"><div class="music-name">No music on this page</div></div>
      </div>`;
    }
    const line = {
      off: "",
      connecting: "Tuning in…",
      playing: "Live radio",
      paused: "Paused · press ⏯ to play",
      error: "Can't reach the station, retrying",
    }[music.status];
    return html`<div class="music ${music.status}">
      ${music.status === "playing"
        ? html`<div class="music-bars" aria-hidden="true"><i></i><i></i><i></i><i></i></div>`
        : note()}
      <div class="music-text">
        <div class="music-name">${st.name}</div>
        <div class="music-status">${line}</div>
      </div>
    </div>`;
  }
}
customElements.define("tv-music", TvMusic);

function note() {
  return html`<svg class="music-icon" viewBox="0 0 24 24" aria-hidden="true">
    <path d="M9 18V5l11-2v13" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
    <circle cx="6" cy="18" r="3" fill="none" stroke="currentColor" stroke-width="1.8" />
    <circle cx="17" cy="16" r="3" fill="none" stroke="currentColor" stroke-width="1.8" />
  </svg>`;
}
