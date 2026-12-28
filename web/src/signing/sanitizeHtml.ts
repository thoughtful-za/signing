import { SignAppliedMark, SignFieldValue } from "./types";
import { parseSafeStyle, safeColor, safeFontFamily, safeStyleCss } from "../editor/formatAllow";

/**
 * Client-side defence-in-depth HTML sanitiser and whole-tree field slot builder.
 *
 * Matches backend/internal/pdf/sanitize.go strictly:
 * - Drops scripts, styles, iframes, objects, embeds, svg, math, forms, inputs,
 *   and all media/image tags (img, picture, video, audio) so no remote resources
 *   can load or leak the client's visit to a third party.
 * - Preserves safe document structure (paragraphs, headings, lists, tables,
 *   colspan/rowspan, safe text alignment via CSS class, safe http/https/mailto links).
 * - Replaces known field tokens ({{id}}, [[id]], and data-field / data-field-id
 *   elements) in-place inside the DOM tree with stable placeholder spans so React
 *   portals mount controls without breaking sentences, lists, or tables.
 */

const ALLOWED_TAGS = new Set([
  "p", "div", "span", "br", "hr",
  "h1", "h2", "h3", "h4", "h5", "h6",
  "strong", "b", "em", "i", "u", "s",
  "small", "sub", "sup", "mark",
  "code", "pre", "blockquote",
  "ul", "ol", "li",
  "table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption",
  "section", "article", "header", "footer", "main",
  "a", "img",
]);

const DROP_WITH_CONTENT = new Set([
  "script", "style", "iframe", "object", "embed", "applet", "noscript",
  "svg", "math", "form", "input", "button", "textarea", "select", "option",
  "link", "meta", "base", "picture", "video", "audio", "source",
  "track", "canvas", "template", "head", "title",
]);

const SAFE_PIC_ID = /^[A-Za-z0-9_-]{8,64}$/;
const SAFE_PIC_SRC = /^\/api\/v1\/(sign\/[A-Za-z0-9]+\/pictures\/|template-previews\/[a-z0-9]+\/pictures\/|businesses\/[A-Za-z0-9]+\/pictures\/)[A-Za-z0-9_-]{8,64}$/;

const BLOCK_TAGS = new Set([
  "p", "div", "li", "td", "th", "caption", "blockquote",
  "h1", "h2", "h3", "h4", "h5", "h6",
  "section", "article", "header", "footer", "main",
]);

const ALWAYS_INLINE_ANCESTORS = new Set([
  "td", "th", "caption", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote",
  "strong", "b", "em", "i", "u", "s", "small", "sub", "sup", "mark", "a", "code",
]);

const SAFE_FIELD_ID_RE = /^[A-Za-z0-9_.:-]{1,64}$/;
const TOKEN_RE = /\{\{\s*([A-Za-z0-9_.:-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.:-]+)\s*\]\]/g;
const SAFE_ALIGN_VALUES = new Set(["left", "center", "right", "justify"]);
const SAFE_CLASSES = new Set(["page-break", "sp-align-left", "sp-align-center", "sp-align-right", "sp-align-justify"]);

export type SlotDisplay = "inline" | "block";

export type PreparedSlot = {
  slotId: string;
  fieldId: string;
  occurrence: number;
  display: SlotDisplay;
  placed?: boolean;
  placeDx?: number;
  placeDy?: number;
};

export type PreparedDocumentHtml = {
  html: string;
  slots: PreparedSlot[];
  placedFieldIds: Set<string>;
};

export function isSafeHref(url: string): boolean {
  const trimmed = url.trim();
  if (!trimmed) return false;
  const cleaned = trimmed.replace(/[\u0000-\u001f\u007f\s]+/g, "");
  return /^(https?:|mailto:)/i.test(cleaned);
}

function extractSafeAlign(alignAttr: string | null, styleAttr: string | null): string | null {
  if (alignAttr) {
    const a = alignAttr.trim().toLowerCase();
    if (SAFE_ALIGN_VALUES.has(a)) return a;
  }
  if (styleAttr) {
    const m = styleAttr.match(/(?:^|;)\s*text-align\s*:\s*(left|center|right|justify)\s*(?:;|$)/i);
    if (m) return m[1].toLowerCase();
  }
  return null;
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function sanitizeElementTree(node: Node, doc: Document): Node | null {
  if (node.nodeType === 3) {
    return doc.createTextNode(node.textContent || "");
  }
  if (node.nodeType !== 1) {
    return null;
  }
  const el = node as Element;
  const tag = el.tagName.toLowerCase();
  if (DROP_WITH_CONTENT.has(tag)) {
    return null;
  }
  if (tag === "img") {
    const id = (el.getAttribute("data-pic") || "").trim();
    const src = (el.getAttribute("src") || "").trim();
    if (!SAFE_PIC_ID.test(id) || (src && !SAFE_PIC_SRC.test(src))) return null;
    const out = doc.createElement("img");
    out.setAttribute("data-pic", id);
    if (src) out.setAttribute("src", src);
    const alt = (el.getAttribute("alt") || "Picture").slice(0, 120);
    out.setAttribute("alt", alt);
    const width = Math.min(100, Math.max(10, Number.parseInt(el.getAttribute("width") || "50", 10) || 50));
    out.setAttribute("width", String(width));
    const align = (el.getAttribute("data-align") || "left").toLowerCase();
    out.setAttribute("data-align", align === "center" || align === "right" ? align : "left");
    out.setAttribute("style", "width: " + width + "%");
    out.className = "sp-pic sp-pic-" + (align === "center" || align === "right" ? align : "left");
    return out;
  }
  if (!ALLOWED_TAGS.has(tag)) {
    const frag = doc.createDocumentFragment();
    for (const child of Array.from(el.childNodes)) {
      const cleanChild = sanitizeElementTree(child, doc);
      if (cleanChild) frag.appendChild(cleanChild);
    }
    return frag;
  }

  const out = doc.createElement(tag);

  // Safe classes (page-break + safe alignment converted from align/style)
  const keptClasses: string[] = [];
  const rawClass = el.getAttribute("class") || "";
  for (const cls of rawClass.split(/\s+/)) {
    if (SAFE_CLASSES.has(cls)) keptClasses.push(cls);
  }
  const safeAlign = extractSafeAlign(el.getAttribute("align"), el.getAttribute("style"));
  if (safeAlign) {
    const alignCls = "sp-align-" + safeAlign;
    if (!keptClasses.includes(alignCls)) keptClasses.push(alignCls);
  }
  if (keptClasses.length > 0) {
    out.setAttribute("class", keptClasses.join(" "));
  }
  const isBlockLike = BLOCK_TAGS.has(tag);
  const parsed = parseSafeStyle(el.getAttribute("style") || "", isBlockLike);
  if (!parsed.font) parsed.font = safeFontFamily(el.getAttribute("face") || "");
  if (!parsed.color) parsed.color = safeColor(el.getAttribute("color") || "");
  const allowPb = tag === "hr" || isBlockLike;
  const css = safeStyleCss({
    align: "",
    font: parsed.font,
    size: parsed.size,
    color: parsed.color,
    bgColor: parsed.bgColor,
    lineHeight: isBlockLike ? parsed.lineHeight : "",
    pageBreak: allowPb ? parsed.pageBreak : "",
    indent: isBlockLike ? parsed.indent : "",
  });
  if (css) out.setAttribute("style", css);

  if (tag === "a") {
    const href = el.getAttribute("href");
    if (href && isSafeHref(href)) {
      out.setAttribute("href", href.trim());
      out.setAttribute("target", "_blank");
      out.setAttribute("rel", "noopener noreferrer");
    }
  } else if (tag === "td" || tag === "th") {
    for (const spanAttr of ["colspan", "rowspan"] as const) {
      const v = el.getAttribute(spanAttr);
      if (v) {
        const n = Number.parseInt(v.trim(), 10);
        if (Number.isFinite(n) && n >= 1 && n <= 20) {
          out.setAttribute(spanAttr, String(n));
        }
      }
    }
  } else if (tag === "span" || tag === "div") {
    const df = (el.getAttribute("data-field-id") || el.getAttribute("data-field") || "").trim();
    if (df && SAFE_FIELD_ID_RE.test(df)) {
      out.setAttribute("data-field-id", df);
      const placed = el.getAttribute("data-placed");
      if (placed === "1" || placed === "true") {
        out.setAttribute("data-placed", "1");
        const dx = Number.parseFloat(el.getAttribute("data-dx") || "0");
        const dy = Number.parseFloat(el.getAttribute("data-dy") || "0");
        const clamp = (n: number) => {
          if (!Number.isFinite(n)) return 0;
          return Math.max(-200, Math.min(200, Math.round(n * 100) / 100));
        };
        out.setAttribute("data-dx", clamp(dx).toFixed(2));
        out.setAttribute("data-dy", clamp(dy).toFixed(2));
      }
    }
  }

  for (const child of Array.from(el.childNodes)) {
    const cleanChild = sanitizeElementTree(child, doc);
    if (cleanChild) out.appendChild(cleanChild);
  }
  return out;
}

function sanitizeHtmlStringFallback(html: string): string {
  let s = html;
  for (const tag of DROP_WITH_CONTENT) {
    const blockRe = new RegExp("<" + tag + "\\b[^>]*>[\\s\\S]*?<\\/" + tag + ">", "gi");
    s = s.replace(blockRe, "");
    const selfRe = new RegExp("<" + tag + "\\b[^>]*\\/?>", "gi");
    s = s.replace(selfRe, "");
  }
  s = s.replace(/<img\b[^>]*>/gi, (tag) => {
    const id = /data-pic\s*=\s*["']([A-Za-z0-9_-]{8,64})["']/i.exec(tag);
    if (!id) return "";
    const src = /src\s*=\s*["']([^"']+)["']/i.exec(tag);
    if (src && !SAFE_PIC_SRC.test(src[1])) return "";
    return tag;
  });
  // Convert safe text-align to a class, and keep allowlisted font, size and colour.
  s = s.replace(
    /\sstyle\s*=\s*(["'])([^"']*)\1/gi,
    (_m, _q, val: string) => {
      const align = extractSafeAlign(null, val);
      const parsed = parseSafeStyle(val, true);
      const css = safeStyleCss({
        align: "",
        font: parsed.font,
        size: parsed.size,
        color: parsed.color,
        bgColor: parsed.bgColor,
        lineHeight: parsed.lineHeight,
        pageBreak: parsed.pageBreak,
        indent: parsed.indent,
      });
      let out = "";
      if (align) out += ' class="sp-align-' + align + '"';
      if (css) out += ' style="' + css + '"';
      return out;
    },
  );
  s = s.replace(/\son[a-z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi, "");
  s = s.replace(/\shref\s*=\s*(["'])\s*(?:javascript|vbscript|data):[^"']*\1/gi, "");
  return s;
}

export function sanitizeDocumentHtml(rawHtml: string): string {
  if (!rawHtml) return "";
  if (typeof DOMParser !== "undefined" && typeof document !== "undefined") {
    const parser = new DOMParser();
    const parsed = parser.parseFromString(rawHtml, "text/html");
    const container = document.createElement("div");
    for (const child of Array.from(parsed.body.childNodes)) {
      const clean = sanitizeElementTree(child, document);
      if (clean) container.appendChild(clean);
    }
    return container.innerHTML;
  }
  return sanitizeHtmlStringFallback(rawHtml);
}

/**
 * Checks whether a DOM element contains any real content besides whitespace
 * and field placeholder slots.
 */
function hasNonSlotContent(el: Element): boolean {
  for (const child of Array.from(el.childNodes)) {
    if (child.nodeType === 3) {
      if ((child.textContent || "").trim() !== "") return true;
    } else if (child.nodeType === 1) {
      const ce = child as Element;
      if (ce.hasAttribute("data-sp-slot")) continue;
      if (ce.tagName.toLowerCase() === "br") continue;
      return true;
    }
  }
  return false;
}

function determineSlotDisplayInDom(slotEl: Element, root: Element): SlotDisplay {
  let cur: Element | null = slotEl.parentElement;
  while (cur && cur !== root) {
    const tag = cur.tagName.toLowerCase();
    if (ALWAYS_INLINE_ANCESTORS.has(tag)) {
      return "inline";
    }
    if (BLOCK_TAGS.has(tag)) {
      return hasNonSlotContent(cur) ? "inline" : "block";
    }
    cur = cur.parentElement;
  }
  // Directly under root container: check if adjacent non-whitespace text exists in same text run
  const prev = slotEl.previousSibling;
  const next = slotEl.nextSibling;
  const prevHasText = Boolean(prev && prev.nodeType === 3 && (prev.textContent || "").trim() !== "");
  const nextHasText = Boolean(next && next.nodeType === 3 && (next.textContent || "").trim() !== "");
  return prevHasText || nextHasText ? "inline" : "block";
}

function prepareDocumentHtmlDom(
  rawHtml: string,
  knownFieldIds: Set<string>,
  markFieldIds?: Set<string>,
): PreparedDocumentHtml {
  const parser = new DOMParser();
  const parsed = parser.parseFromString(rawHtml, "text/html");
  const root = document.createElement("div");
  for (const child of Array.from(parsed.body.childNodes)) {
    const clean = sanitizeElementTree(child, document);
    if (clean) root.appendChild(clean);
  }

  const slots: PreparedSlot[] = [];
  const placedFieldIds = new Set<string>();
  const occCount = new Map<string, number>();

  function makePlaceholder(fieldId: string): HTMLSpanElement {
    const occ = occCount.get(fieldId) || 0;
    occCount.set(fieldId, occ + 1);
    const slotId = "slot-" + slots.length;
    const span = document.createElement("span");
    span.setAttribute("data-sp-slot", slotId);
    span.setAttribute("data-sp-field", fieldId);
    span.setAttribute("data-sp-occ", String(occ));
    span.className = "sp-portal-slot";
    slots.push({ slotId, fieldId, occurrence: occ, display: "inline" });
    placedFieldIds.add(fieldId);
    return span;
  }

  function walk(node: Node) {
    if (node.nodeType === 1) {
      const el = node as Element;
      const tag = el.tagName.toLowerCase();
      if (tag === "span" || tag === "div") {
        const df = el.getAttribute("data-field-id") || el.getAttribute("data-field");
        if (df && knownFieldIds.has(df)) {
          const ph = makePlaceholder(df);
          if (el.getAttribute("data-placed") === "1" && (!markFieldIds || markFieldIds.has(df))) {
            ph.setAttribute("data-placed", "1");
            ph.setAttribute("data-dx", el.getAttribute("data-dx") || "0");
            ph.setAttribute("data-dy", el.getAttribute("data-dy") || "0");
            const slot = slots[slots.length - 1];
            if (slot) {
              slot.placed = true;
              slot.placeDx = Number.parseFloat(el.getAttribute("data-dx") || "0");
              slot.placeDy = Number.parseFloat(el.getAttribute("data-dy") || "0");
            }
          }
          el.replaceWith(ph);
          return;
        }
      }
      for (const child of Array.from(el.childNodes)) {
        walk(child);
      }
      return;
    }

    if (node.nodeType === 3) {
      const text = node.textContent || "";
      TOKEN_RE.lastIndex = 0;
      let match: RegExpExecArray | null;
      let lastIndex = 0;
      let replaced = false;
      const frag = document.createDocumentFragment();

      while ((match = TOKEN_RE.exec(text)) !== null) {
        const id = match[1] || match[2];
        if (!knownFieldIds.has(id)) continue;
        replaced = true;
        if (match.index > lastIndex) {
          frag.appendChild(document.createTextNode(text.slice(lastIndex, match.index)));
        }
        frag.appendChild(makePlaceholder(id));
        lastIndex = match.index + match[0].length;
      }

      if (replaced) {
        if (lastIndex < text.length) {
          frag.appendChild(document.createTextNode(text.slice(lastIndex)));
        }
        node.parentNode?.replaceChild(frag, node);
      }
    }
  }

  walk(root);

  // Second pass: determine inline vs block display once all placeholders are in place
  const slotEls = root.querySelectorAll("[data-sp-slot]");
  for (let i = 0; i < slotEls.length; i++) {
    const el = slotEls[i];
    // A placed signature or initials block always uses the compact floating button,
    // even when it is the only thing in its paragraph.
    const display = el.getAttribute("data-placed") === "1" ? "inline" : determineSlotDisplayInDom(el, root);
    el.setAttribute("data-sp-display", display);
    el.className = display === "block" ? "sp-portal-slot sp-portal-slot-block" : "sp-portal-slot sp-portal-slot-inline";
    if (slots[i]) {
      slots[i].display = display;
    }
  }

  return { html: root.innerHTML, slots, placedFieldIds };
}

/**
 * Lightweight Node-only implementation used in Vitest (where DOMParser is absent).
 * Keeps HTML balanced, detects inline vs block context (sentences, tables, lists,
 * standalone/adjacent blocks), and handles all 3 marker styles.
 */
function prepareDocumentHtmlNode(
  rawHtml: string,
  knownFieldIds: Set<string>,
): PreparedDocumentHtml {
  const sanitized = sanitizeHtmlStringFallback(rawHtml);
  const slots: PreparedSlot[] = [];
  const placedFieldIds = new Set<string>();
  const occCount = new Map<string, number>();

  // First replace data-field / data-field-id elements with {{id}} markers
  const normalized = sanitized.replace(
    /<(span|div)\b[^>]*\bdata-field(?:-id)?=["']([^"']+)["'][^>]*>[\s\S]*?<\/\1>/gi,
    (m, _tag, id: string) => (knownFieldIds.has(id) ? "{{" + id + "}}" : m),
  );

  // Split into HTML tags vs text runs while tracking open tag stack
  const tagOrTextRe = /(<\/?[A-Za-z][A-Za-z0-9]*(?:\s[^>]*)?\/?>)|([^<]+)/g;
  const tokens: Array<{ isTag: boolean; raw: string; tagName?: string; isClose?: boolean; isSelf?: boolean }> = [];
  let m: RegExpExecArray | null;
  while ((m = tagOrTextRe.exec(normalized)) !== null) {
    if (m[1]) {
      const raw = m[1];
      const isClose = raw.startsWith("</");
      const isSelf = raw.endsWith("/>") || /^<(br|hr)\b/i.test(raw);
      const nameMatch = raw.match(/^<\/?([A-Za-z][A-Za-z0-9]*)/);
      tokens.push({
        isTag: true,
        raw,
        tagName: nameMatch ? nameMatch[1].toLowerCase() : "",
        isClose,
        isSelf,
      });
    } else if (m[2]) {
      tokens.push({ isTag: false, raw: m[2] });
    }
  }

  // Helper: inspect surrounding tokens inside the same innermost block to decide inline vs block
  function inferDisplay(tokenIdx: number, stack: string[], textRun: string): SlotDisplay {
    for (let i = stack.length - 1; i >= 0; i--) {
      if (ALWAYS_INLINE_ANCESTORS.has(stack[i])) return "inline";
      if (BLOCK_TAGS.has(stack[i])) break;
    }
    // Check if the current text run itself has non-token text
    const stripped = textRun.replace(TOKEN_RE, (full, a, b) =>
      knownFieldIds.has(a || b) ? "" : full,
    );
    if (stripped.trim() !== "") return "inline";

    // Check sibling text runs inside the same parent element
    const depth = stack.length;
    if (depth > 0) {
      // Scan backwards to opening tag of parent
      let d = depth;
      for (let j = tokenIdx - 1; j >= 0; j--) {
        const t = tokens[j];
        if (t.isTag) {
          if (t.isClose) d++;
          else if (!t.isSelf) {
            d--;
            if (d < depth) break;
          }
        } else if (d === depth) {
          const st = t.raw.replace(TOKEN_RE, (full, a, b) => (knownFieldIds.has(a || b) ? "" : full));
          if (st.trim() !== "") return "inline";
        }
      }
      // Scan forwards to closing tag of parent
      d = depth;
      for (let j = tokenIdx + 1; j < tokens.length; j++) {
        const t = tokens[j];
        if (t.isTag) {
          if (t.isClose) {
            d--;
            if (d < depth) break;
          } else if (!t.isSelf) {
            d++;
          }
        } else if (d === depth) {
          const st = t.raw.replace(TOKEN_RE, (full, a, b) => (knownFieldIds.has(a || b) ? "" : full));
          if (st.trim() !== "") return "inline";
        }
      }
    }
    return "block";
  }

  const stack: string[] = [];
  const outParts: string[] = [];

  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i];
    if (tok.isTag) {
      if (tok.isClose) {
        const idx = stack.lastIndexOf(tok.tagName || "");
        if (idx >= 0) stack.splice(idx, 1);
      } else if (!tok.isSelf && tok.tagName) {
        stack.push(tok.tagName);
      }
      outParts.push(tok.raw);
      continue;
    }

    const display = inferDisplay(i, stack, tok.raw);
    const replaced = tok.raw.replace(TOKEN_RE, (full, a, b) => {
      const id = a || b;
      if (!knownFieldIds.has(id)) return full;
      const occ = occCount.get(id) || 0;
      occCount.set(id, occ + 1);
      const slotId = "slot-" + slots.length;
      slots.push({ slotId, fieldId: id, occurrence: occ, display });
      placedFieldIds.add(id);
      const cls = display === "block" ? "sp-portal-slot sp-portal-slot-block" : "sp-portal-slot sp-portal-slot-inline";
      return (
        '<span class="' + cls + '" data-sp-slot="' + slotId +
        '" data-sp-field="' + id + '" data-sp-occ="' + occ +
        '" data-sp-display="' + display + '"></span>'
      );
    });
    outParts.push(replaced);
  }

  return { html: outParts.join(""), slots, placedFieldIds };
}

/**
 * Sanitises document body HTML as a whole tree and replaces known field tokens
 * with stable placeholder spans for React portals.
 */
export function prepareDocumentHtml(
  rawHtml: string,
  knownFieldIds: Set<string>,
  markFieldIds?: Set<string>,
): PreparedDocumentHtml {
  if (!rawHtml) {
    return { html: "", slots: [], placedFieldIds: new Set() };
  }
  if (typeof DOMParser !== "undefined" && typeof document !== "undefined") {
    return prepareDocumentHtmlDom(rawHtml, knownFieldIds, markFieldIds);
  }
  return prepareDocumentHtmlNode(rawHtml, knownFieldIds);
}

/**
 * Sanitises headerHtml or footerHtml and substitutes any known field tokens with
 * their current text values (never leaving raw {{id}} / [[id]] / data-field tokens).
 */
export function renderStaticDocumentHtml(
  rawHtml: string,
  knownFieldIds: Set<string>,
  values: Record<string, SignFieldValue>,
  marks?: SignAppliedMark[],
): string {
  if (!rawHtml) return "";

  const markByField = new Map<string, SignAppliedMark>();
  if (marks) {
    for (const m of marks) markByField.set(m.fieldId, m);
  }

  function resolveTokenText(id: string): string {
    const v = values[id]?.value;
    if (v && v.trim()) return v.trim();
    const mk = markByField.get(id);
    if (mk) return mk.kind === "initials" ? "[Initialled]" : "[Signed]";
    return "";
  }

  if (typeof DOMParser !== "undefined" && typeof document !== "undefined") {
    const parser = new DOMParser();
    const parsed = parser.parseFromString(rawHtml, "text/html");
    const root = document.createElement("div");
    for (const child of Array.from(parsed.body.childNodes)) {
      const clean = sanitizeElementTree(child, document);
      if (clean) root.appendChild(clean);
    }

    function walkStatic(node: Node) {
      if (node.nodeType === 1) {
        const el = node as Element;
        const tag = el.tagName.toLowerCase();
        if (tag === "span" || tag === "div") {
          const df = el.getAttribute("data-field-id") || el.getAttribute("data-field");
          if (df && knownFieldIds.has(df)) {
            el.replaceWith(document.createTextNode(resolveTokenText(df)));
            return;
          }
        }
        for (const child of Array.from(el.childNodes)) {
          walkStatic(child);
        }
        return;
      }
      if (node.nodeType === 3) {
        const text = node.textContent || "";
        TOKEN_RE.lastIndex = 0;
        const next = text.replace(TOKEN_RE, (full, a, b) => {
          const id = a || b;
          return knownFieldIds.has(id) ? resolveTokenText(id) : full;
        });
        if (next !== text) {
          node.textContent = next;
        }
      }
    }

    walkStatic(root);
    return root.innerHTML;
  }

  // Node fallback
  let clean = sanitizeHtmlStringFallback(rawHtml);
  clean = clean.replace(
    /<(span|div)\b[^>]*\bdata-field(?:-id)?=["']([^"']+)["'][^>]*>[\s\S]*?<\/\1>/gi,
    (m, _tag, id: string) => (knownFieldIds.has(id) ? escapeHtml(resolveTokenText(id)) : m),
  );
  clean = clean.replace(TOKEN_RE, (full, a, b) => {
    const id = a || b;
    return knownFieldIds.has(id) ? escapeHtml(resolveTokenText(id)) : full;
  });
  return clean;
}

/**
 * Renders footerHtml for on-screen display. HTML documents on screen do not
 * have fixed A4 page numbers, so the literal "Page X of Y" placeholder (which
 * is replaced with real page numbers in the finished PDF) is omitted on screen.
 * Returns "" when nothing remains so the footer element is not shown empty.
 */
export function renderScreenFooterHtml(
  rawHtml: string,
  knownFieldIds: Set<string>,
  values: Record<string, SignFieldValue>,
  marks?: SignAppliedMark[],
): string {
  let html = renderStaticDocumentHtml(rawHtml, knownFieldIds, values, marks);
  if (!html) return "";
  // Remove literal "Page X of Y" along with any adjacent separator ("|", "-", "/", middle dot)
  html = html.replace(/\s*[|\u00B7\u2022/-]\s*Page\s+X\s+of\s+Y\b/gi, "");
  html = html.replace(/\bPage\s+X\s+of\s+Y\s*[|\u00B7\u2022/-]\s*/gi, "");
  html = html.replace(/\bPage\s+X\s+of\s+Y\b/gi, "");
  // Strip now-empty wrapper elements
  let prev = "";
  while (prev !== html) {
    prev = html;
    html = html.replace(/<(p|div|span|small|em|strong|b|i)\b[^>]*>\s*(?:&nbsp;|\u00A0)*\s*<\/\1>/gi, "");
  }
  const plainText = html
    .replace(/<[^>]+>/g, " ")
    .replace(/&nbsp;/gi, " ")
    .replace(/[\s|\u00B7\u2022]+/g, "")
    .trim();
  if (!plainText) return "";
  return html.trim();
}
