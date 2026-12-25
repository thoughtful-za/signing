/**
 * Client-side defence-in-depth HTML sanitiser and inline field segment parser.
 * Never allows scripts, event handlers, iframes, styles, forms, or javascript: URLs.
 */

const ALLOWED_TAGS = new Set([
  "a", "abbr", "b", "blockquote", "br", "caption", "code", "col", "colgroup",
  "dd", "del", "div", "dl", "dt", "em", "figcaption", "figure",
  "h1", "h2", "h3", "h4", "h5", "h6", "hr", "i", "img", "ins",
  "li", "mark", "ol", "p", "pre", "q", "s", "section", "article", "header", "footer",
  "small", "span", "strong", "sub", "sup", "table", "tbody", "td", "tfoot", "th", "thead", "tr", "u", "ul",
]);

const DROP_WITH_CONTENT = new Set([
  "script", "style", "iframe", "object", "embed", "applet", "noscript",
  "template", "svg", "math", "form", "input", "textarea", "select", "button",
  "link", "meta", "base", "title", "head",
]);

const ALLOWED_ATTRS: Record<string, Set<string>> = {
  "*": new Set(["class", "dir", "lang", "title", "data-field", "data-field-id", "data-page"]),
  a: new Set(["href", "target", "rel"]),
  img: new Set(["src", "alt", "width", "height"]),
  td: new Set(["colspan", "rowspan", "align"]),
  th: new Set(["colspan", "rowspan", "align", "scope"]),
  ol: new Set(["start", "type"]),
};

const SAFE_URL_RE = /^(https?:|mailto:|tel:|\/(?!\/)|#)/i;
const SAFE_IMG_DATA_RE = /^data:image\/(png|jpeg|jpg|webp|gif);base64,[A-Za-z0-9+/=\s]+$/i;

export function isSafeHref(url: string): boolean {
  const trimmed = url.trim();
  if (!trimmed) return false;
  const cleaned = trimmed.replace(/[\u0000-\u001f\u007f\s]+/g, "");
  return SAFE_URL_RE.test(cleaned);
}

export function isSafeImgSrc(url: string): boolean {
  const trimmed = url.trim();
  if (!trimmed) return false;
  if (SAFE_IMG_DATA_RE.test(trimmed)) return true;
  const cleaned = trimmed.replace(/[\u0000-\u001f\u007f\s]+/g, "");
  return /^(https?:|\/(?!\/))/i.test(cleaned);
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
  if (!ALLOWED_TAGS.has(tag)) {
    const frag = doc.createDocumentFragment();
    for (const child of Array.from(el.childNodes)) {
      const cleanChild = sanitizeElementTree(child, doc);
      if (cleanChild) frag.appendChild(cleanChild);
    }
    return frag;
  }

  const out = doc.createElement(tag);
  const globalAllowed = ALLOWED_ATTRS["*"];
  const tagAllowed = ALLOWED_ATTRS[tag];

  for (const attr of Array.from(el.attributes)) {
    const name = attr.name.toLowerCase();
    if (name.startsWith("on") || name === "style" || name === "srcdoc") continue;
    if (!globalAllowed.has(name) && !(tagAllowed && tagAllowed.has(name))) continue;

    const val = attr.value;
    if (name === "href") {
      if (!isSafeHref(val)) continue;
      out.setAttribute("href", val.trim());
      out.setAttribute("target", "_blank");
      out.setAttribute("rel", "noopener noreferrer");
      continue;
    }
    if (name === "src") {
      if (!isSafeImgSrc(val)) continue;
      out.setAttribute("src", val.trim());
      continue;
    }
    if (name === "target" || name === "rel") {
      continue;
    }
    out.setAttribute(name, val);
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
  s = s.replace(/\son[a-z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi, "");
  s = s.replace(/\sstyle\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi, "");
  s = s.replace(/href\s*=\s*(["'])\s*(?:javascript|vbscript|data):[^"']*\1/gi, 'href="#"');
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

export type DocumentSegment =
  | { kind: "html"; html: string }
  | { kind: "field"; fieldId: string };

/**
 * Splits sanitised HTML into HTML chunks and inline field placements.
 * Recognises {{fieldId}}, [[fieldId]], and <span|div data-field(-id)="fieldId">.
 */
export function parseDocumentSegments(
  sanitizedHtml: string,
  knownFieldIds: Set<string>,
): { segments: DocumentSegment[]; placedFieldIds: Set<string> } {
  if (!sanitizedHtml) {
    return { segments: [], placedFieldIds: new Set() };
  }

  const withNormalizedAnchors = sanitizedHtml.replace(
    /<(span|div)\b[^>]*\bdata-field(?:-id)?=["']([^"']+)["'][^>]*>[\s\S]*?<\/\1>/gi,
    (match, _tag, id: string) => (knownFieldIds.has(id) ? "{{" + id + "}}" : match),
  );

  const tokenRe = /\{\{\s*([A-Za-z0-9_.:-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.:-]+)\s*\]\]/g;
  const segments: DocumentSegment[] = [];
  const placedFieldIds = new Set<string>();
  let lastIndex = 0;
  let m: RegExpExecArray | null;

  while ((m = tokenRe.exec(withNormalizedAnchors)) !== null) {
    const id = m[1] || m[2];
    if (!knownFieldIds.has(id)) continue;

    if (m.index > lastIndex) {
      const chunk = withNormalizedAnchors.slice(lastIndex, m.index);
      if (chunk) segments.push({ kind: "html", html: chunk });
    }
    segments.push({ kind: "field", fieldId: id });
    placedFieldIds.add(id);
    lastIndex = m.index + m[0].length;
  }

  if (lastIndex < withNormalizedAnchors.length) {
    const tail = withNormalizedAnchors.slice(lastIndex);
    if (tail) segments.push({ kind: "html", html: tail });
  }

  return { segments, placedFieldIds };
}
