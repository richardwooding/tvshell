import { html } from "lit";
import type { App } from "../types";

/** builtin:apps: a row of launch tiles. Each tile is focusable. */
export function appsRow(apps: App[], settings: Record<string, unknown> = {}) {
  const title = typeof settings.title === "string" ? settings.title : "Apps";
  return html`<div class="apps">
    ${title
      ? html`<div class="apps-title">
          ${title}<span class="apps-hint">Hold Back in an app to come back here</span>
        </div>`
      : ""}
    <div class="apps-row">
      ${apps.map(
        (a) => html`<div
          class="app-tile"
          data-focus-id=${"app:" + a.id}
          data-app=${a.id}
          style="--tile:${a.color ?? "#333"}"
        >
          ${a.icon ? html`<img src=${a.icon} alt="" />` : html`<span>${a.name}</span>`}
        </div>`,
      )}
    </div>
  </div>`;
}
