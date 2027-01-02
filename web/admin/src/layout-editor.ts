import { LitElement, html, nothing } from "lit";
import type { Instance, Layout } from "../../shell/src/types";
import type { Placeable } from "./builtins";
import { fits, freeSpot, newId, type Box } from "./geometry";
import { asObjectSchema, coerce, validate, withDefaults, type PropSchema } from "./schema";

interface Drag {
  id: string;
  mode: "move" | "resize";
  startX: number;
  startY: number;
  orig: Box;
  cellW: number;
  cellH: number;
}

/**
 * Drag-and-drop editor for one layout. It mutates `layout` in place and fires
 * a "change" event; the parent decides when to save.
 */
export class TvLayoutEditor extends LitElement {
  layout!: Layout;
  placeables: Placeable[] = [];
  private pageIdx = 0;
  /** The page tab being dragged, to reorder pages. */
  private dragPage = -1;
  private selected = "";
  private drag?: Drag;
  private preview?: Box;

  protected createRenderRoot() {
    return this;
  }

  private get page() {
    return this.layout.pages[Math.min(this.pageIdx, this.layout.pages.length - 1)];
  }

  private changed() {
    this.dispatchEvent(new CustomEvent("change"));
    this.requestUpdate();
  }

  private placeable(id: string) {
    return this.placeables.find((p) => p.id === id);
  }

  // --- pages ---

  private addPage() {
    const taken = new Set(this.layout.pages.map((p) => p.id));
    const id = newId("page", taken);
    this.layout.pages.push({ id, name: `Page ${this.layout.pages.length + 1}`, widgets: [] });
    this.pageIdx = this.layout.pages.length - 1;
    this.changed();
  }

  private renamePage() {
    const name = prompt("Page name", this.page.name);
    if (name) {
      this.page.name = name;
      this.changed();
    }
  }

  /** Moves a page to another place in the order; the TV shows pages in this order. */
  private movePage(from: number, to: number) {
    const pages = this.layout.pages;
    if (from === to || from < 0 || to < 0 || from >= pages.length || to >= pages.length) return;
    const [p] = pages.splice(from, 1);
    pages.splice(to, 0, p);
    this.pageIdx = to;
    this.changed();
  }

  private deletePage() {
    if (this.layout.pages.length <= 1) return;
    if (!confirm(`Delete page "${this.page.name}"?`)) return;
    this.layout.pages.splice(this.pageIdx, 1);
    this.pageIdx = Math.max(0, this.pageIdx - 1);
    this.selected = "";
    this.changed();
  }

  // --- widgets ---

  private add(p: Placeable) {
    const size = p.sizes[0] ?? { w: 4, h: 3 };
    const spot = freeSpot(this.layout.grid, this.page.widgets, size.w, size.h);
    if (!spot) {
      alert("There is no free space on this page for that widget.");
      return;
    }
    const taken = new Set(this.page.widgets.map((w) => w.id));
    const inst: Instance = {
      id: newId(p.id, taken),
      widget: p.id,
      ...spot,
      ...size,
      settings: withDefaults(p.settings, {}),
    };
    this.page.widgets.push(inst);
    this.selected = inst.id;
    this.changed();
  }

  private removeWidget(id: string) {
    this.page.widgets = this.page.widgets.filter((w) => w.id !== id);
    this.selected = "";
    this.changed();
  }

  private setBox(inst: Instance, box: Partial<Box>) {
    const next = { x: inst.x, y: inst.y, w: inst.w, h: inst.h, ...box };
    if (!fits(this.layout.grid, this.page.widgets, next, inst.id)) return false;
    Object.assign(inst, next);
    this.changed();
    return true;
  }

  // --- drag ---

  private onPointerDown(e: PointerEvent, inst: Instance, mode: Drag["mode"]) {
    e.preventDefault();
    e.stopPropagation();
    const canvas = this.querySelector<HTMLElement>(".canvas")!;
    const r = canvas.getBoundingClientRect();
    this.selected = inst.id;
    this.drag = {
      id: inst.id,
      mode,
      startX: e.clientX,
      startY: e.clientY,
      orig: { x: inst.x, y: inst.y, w: inst.w, h: inst.h },
      cellW: r.width / this.layout.grid.columns,
      cellH: r.height / this.layout.grid.rows,
    };
    (e.target as Element).setPointerCapture(e.pointerId);
    this.requestUpdate();
  }

  private onPointerMove(e: PointerEvent) {
    const d = this.drag;
    if (!d) return;
    const dx = Math.round((e.clientX - d.startX) / d.cellW);
    const dy = Math.round((e.clientY - d.startY) / d.cellH);
    const box =
      d.mode === "move"
        ? { ...d.orig, x: d.orig.x + dx, y: d.orig.y + dy }
        : { ...d.orig, w: Math.max(1, d.orig.w + dx), h: Math.max(1, d.orig.h + dy) };
    if (fits(this.layout.grid, this.page.widgets, box, d.id)) {
      this.preview = box;
      this.requestUpdate();
    }
  }

  private onPointerUp() {
    const d = this.drag;
    this.drag = undefined;
    if (d && this.preview) {
      const inst = this.page.widgets.find((w) => w.id === d.id);
      if (inst) this.setBox(inst, this.preview);
    }
    this.preview = undefined;
    this.requestUpdate();
  }

  // --- rendering ---

  private settingsForm(inst: Instance) {
    const p = this.placeable(inst.widget);
    const schema = asObjectSchema(p?.settings);
    const props = Object.entries(schema?.properties ?? {});
    if (!props.length) return html`<p class="muted">This widget has no settings.</p>`;
    const settings = inst.settings ?? (inst.settings = {});
    const errs = validate(schema, settings);
    const field = (key: string, prop: PropSchema) => {
      const label = prop.title ?? key;
      const v = settings[key];
      const set = (raw: string | boolean) => {
        const val = coerce(prop, raw);
        if (val === undefined) delete settings[key];
        else settings[key] = val;
        this.changed();
      };
      if (prop.type === "boolean") {
        return html`<label class="check"
          ><input type="checkbox" .checked=${!!v} @change=${(e: Event) => set((e.target as HTMLInputElement).checked)} />
          ${label}</label
        >`;
      }
      if (prop.enum) {
        return html`<label
          >${label}
          <select @change=${(e: Event) => set((e.target as HTMLSelectElement).value)}>
            ${prop.enum.map((o) => html`<option .selected=${String(v) === String(o)} value=${o}>${o}</option>`)}
          </select></label
        >`;
      }
      if (prop.format === "textarea") {
        return html`<label
          >${label}
          <textarea
            rows="4"
            spellcheck="false"
            .value=${v === undefined ? "" : String(v)}
            @input=${(e: Event) => set((e.target as HTMLTextAreaElement).value)}
          ></textarea>
          ${prop.description ? html`<small>${prop.description}</small>` : nothing}
        </label>`;
      }
      const numeric = prop.type === "number" || prop.type === "integer";
      const inputType = numeric
        ? "number"
        : prop.format === "password"
          ? "password"
          : prop.format === "date"
            ? "date"
            : prop.format === "date-time"
              ? "datetime-local"
              : "text";
      return html`<label
        >${label}
        <input
          type=${inputType}
          .value=${v === undefined ? "" : String(v)}
          min=${prop.minimum ?? nothing}
          max=${prop.maximum ?? nothing}
          @input=${(e: Event) => !numeric && set((e.target as HTMLInputElement).value)}
          @change=${(e: Event) => numeric && set((e.target as HTMLInputElement).value)}
        />
        ${prop.description ? html`<small>${prop.description}</small>` : nothing}
      </label>`;
    };
    return html`${props.map(([k, p]) => field(k, p))}
    ${errs.length ? html`<ul class="errors">${errs.map((e) => html`<li>${e}</li>`)}</ul>` : nothing}`;
  }

  private inspector() {
    const inst = this.page.widgets.find((w) => w.id === this.selected);
    if (!inst) return html`<p class="muted">Select a widget to edit it, or add one from the list.</p>`;
    const p = this.placeable(inst.widget);
    const num = (key: keyof Box) =>
      html`<label class="small"
        >${key}
        <input
          type="number"
          .value=${String(inst[key])}
          @change=${(e: Event) => {
            const ok = this.setBox(inst, { [key]: Number((e.target as HTMLInputElement).value) });
            if (!ok) (e.target as HTMLInputElement).value = String(inst[key]);
          }}
      /></label>`;
    return html`
      <h3>${p?.name ?? inst.widget}</h3>
      ${p ? nothing : html`<p class="errors">This widget is not installed.</p>`}
      <div class="row">${num("x")}${num("y")}${num("w")}${num("h")}</div>
      ${p && p.sizes.length > 1
        ? html`<div class="row">
            ${p.sizes.map(
              (s) => html`<button class="ghost" @click=${() => this.setBox(inst, s)}>${s.w}×${s.h}</button>`,
            )}
          </div>`
        : nothing}
      <h4>Settings</h4>
      ${this.settingsForm(inst)}
      <button class="danger" @click=${() => this.removeWidget(inst.id)}>Remove from page</button>
    `;
  }

  private shownPage = "";

  /** Tells the admin which page is showing, for its "Music on this page" select. */
  protected updated() {
    const id = this.layout ? this.page.id : "";
    if (id !== this.shownPage) {
      this.shownPage = id;
      this.dispatchEvent(new CustomEvent("page", { detail: id }));
    }
  }

  protected render() {
    if (!this.layout) return nothing;
    const g = this.layout.grid;
    const page = this.page;
    return html`
      <div class="pages">
        ${this.layout.pages.map(
          (p, i) =>
            html`<button
              class=${i === this.pageIdx ? "tab on" : "tab"}
              draggable="true"
              title="Drag to move this page"
              @dragstart=${(e: DragEvent) => {
                this.dragPage = i;
                e.dataTransfer?.setData("text/plain", p.name);
                if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
              }}
              @dragover=${(e: DragEvent) => {
                if (this.dragPage >= 0) e.preventDefault();
              }}
              @drop=${(e: DragEvent) => {
                e.preventDefault();
                this.movePage(this.dragPage, i);
                this.dragPage = -1;
              }}
              @dragend=${() => (this.dragPage = -1)}
              @click=${() => {
                this.pageIdx = i;
                this.selected = "";
                this.requestUpdate();
              }}
            >
              ${p.name}
            </button>`,
        )}
        <button class="ghost" @click=${this.addPage}>+ Page</button>
        <span class="spacer"></span>
        <button
          class="ghost"
          title="Move this page earlier"
          ?disabled=${this.pageIdx === 0}
          @click=${() => this.movePage(this.pageIdx, this.pageIdx - 1)}
        >
          ◀ Move
        </button>
        <button
          class="ghost"
          title="Move this page later"
          ?disabled=${this.pageIdx >= this.layout.pages.length - 1}
          @click=${() => this.movePage(this.pageIdx, this.pageIdx + 1)}
        >
          Move ▶
        </button>
        <button class="ghost" @click=${this.renamePage}>Rename</button>
        <button class="ghost" ?disabled=${this.layout.pages.length <= 1} @click=${this.deletePage}>Delete page</button>
      </div>
      <div class="editor">
        <div
          class="canvas"
          style="--cols:${g.columns};--rows:${g.rows}"
          @pointermove=${this.onPointerMove}
          @pointerup=${this.onPointerUp}
          @pointercancel=${this.onPointerUp}
          @pointerdown=${() => {
            this.selected = "";
            this.requestUpdate();
          }}
        >
          ${page.widgets.map((w) => {
            const box = this.drag?.id === w.id && this.preview ? this.preview : w;
            const p = this.placeable(w.widget);
            return html`<div
              class="box ${w.id === this.selected ? "sel" : ""} ${p ? "" : "missing"}"
              style="left:${(box.x / g.columns) * 100}%;top:${(box.y / g.rows) * 100}%;width:${(box.w / g.columns) *
              100}%;height:${(box.h / g.rows) * 100}%"
              @pointerdown=${(e: PointerEvent) => this.onPointerDown(e, w, "move")}
            >
              <span>${p?.name ?? w.widget}</span>
              <i class="handle" @pointerdown=${(e: PointerEvent) => this.onPointerDown(e, w, "resize")}></i>
            </div>`;
          })}
        </div>
        <aside class="inspector">
          ${this.inspector()}
          <h4>Add a widget</h4>
          <div class="palette">
            ${this.placeables.map(
              (p) =>
                html`<button class="ghost" title=${p.description ?? ""} @click=${() => this.add(p)}>${p.name}</button>`,
            )}
          </div>
        </aside>
      </div>
    `;
  }
}

customElements.define("tv-layout-editor", TvLayoutEditor);
