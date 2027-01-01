import { html, nothing, type TemplateResult } from "lit";

// A small markdown renderer for release notes: headings, paragraphs, bullet
// lists, **bold**, *italic*, `code` and [links](https://...). It builds lit
// templates from text, never HTML strings, so nothing in the notes can
// inject markup. Only http(s) links are made clickable.

type Inline = { kind: "text" | "strong" | "em" | "code"; text: string } | { kind: "link"; text: string; href: string };

const inlineRe = /\*\*(.+?)\*\*|`([^`]+)`|\[([^\]]+)\]\(([^)\s]+)\)|(?<![*\w])\*(?!\s)(.+?)(?<!\s)\*(?![*\w])/g;

export function parseInline(s: string): Inline[] {
  const out: Inline[] = [];
  let last = 0;
  for (const m of s.matchAll(inlineRe)) {
    if (m.index! > last) out.push({ kind: "text", text: s.slice(last, m.index) });
    if (m[1] !== undefined) out.push({ kind: "strong", text: m[1] });
    else if (m[2] !== undefined) out.push({ kind: "code", text: m[2] });
    else if (m[3] !== undefined) {
      if (/^https?:\/\//i.test(m[4]!)) out.push({ kind: "link", text: m[3], href: m[4]! });
      else out.push({ kind: "text", text: m[3] });
    } else out.push({ kind: "em", text: m[5]! });
    last = m.index! + m[0].length;
  }
  if (last < s.length) out.push({ kind: "text", text: s.slice(last) });
  return out;
}

export type Block =
  | { kind: "h"; level: number; text: string }
  | { kind: "p"; text: string }
  | { kind: "ul"; items: string[] };

export function parseBlocks(md: string): Block[] {
  const blocks: Block[] = [];
  let para: string[] = [];
  let list: string[] | undefined;
  const flush = () => {
    if (para.length) blocks.push({ kind: "p", text: para.join(" ") });
    para = [];
    if (list) blocks.push({ kind: "ul", items: list });
    list = undefined;
  };
  for (const raw of md.replace(/\r\n?/g, "\n").split("\n")) {
    const line = raw.trimEnd();
    const h = /^(#{1,6})\s+(.*)$/.exec(line);
    const li = /^\s*[-*+]\s+(.*)$/.exec(line);
    if (!line.trim()) flush();
    else if (h) {
      flush();
      blocks.push({ kind: "h", level: h[1]!.length, text: h[2]!.replace(/\s+#+$/, "") });
    } else if (li) {
      if (para.length) flush();
      (list ??= []).push(li[1]!);
    } else if (list && /^\s{2,}\S/.test(raw)) {
      list[list.length - 1] += " " + line.trim(); // continuation of a list item
    } else {
      if (list) flush();
      para.push(line.trim());
    }
  }
  flush();
  return blocks;
}

function inline(s: string): TemplateResult[] {
  return parseInline(s).map((n) => {
    switch (n.kind) {
      case "strong":
        return html`<strong>${n.text}</strong>`;
      case "em":
        return html`<em>${n.text}</em>`;
      case "code":
        return html`<code>${n.text}</code>`;
      case "link":
        return html`<a href=${n.href} target="_blank" rel="noreferrer">${n.text}</a>`;
      default:
        return html`${n.text}`;
    }
  });
}

/** Renders release-note markdown. Headings start at h4 to fit the page. */
export function markdown(md: string): TemplateResult {
  return html`${parseBlocks(md).map((b) => {
    if (b.kind === "p") return html`<p>${inline(b.text)}</p>`;
    if (b.kind === "ul") return html`<ul>${b.items.map((i) => html`<li>${inline(i)}</li>`)}</ul>`;
    const t = inline(b.text);
    return b.level <= 2 ? html`<h4>${t}</h4>` : b.level === 3 ? html`<h5>${t}</h5>` : html`<h6>${t}</h6>`;
  })}${nothing}`;
}
