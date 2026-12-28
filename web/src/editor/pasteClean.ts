// Cleans HTML pasted into the template editor: no scripts, no Word or Google Docs junk,
// only the tags and attributes the document renderer understands.
import { ALLOWED_TAGS } from "./sourceHtml";
import { parseSafeStyle, safeColor, safeFontFamily, safeStyleCss } from "./formatAllow";

const DROP_WITH_CONTENT = new Set([
  "script", "style", "iframe", "object", "embed", "applet", "noscript",
  "svg", "math", "form", "input", "button", "textarea", "select", "option",
  "link", "meta", "base", "picture", "video", "audio", "source",
  "track", "canvas", "template", "head", "title", "xml",
]);

const ALIGNABLE = new Set(["h1", "h2", "h3", "h4", "h5", "h6", "p", "div", "td", "th", "li", "blockquote"]);
const SAFE_ALIGN = new Set(["left", "center", "right", "justify"]);

function alignOf(el: Element): string {
  const style = el.getAttribute("style") || "";
  const m = /(?:^|;)\s*text-align\s*:\s*(left|center|right|justify)\b/i.exec(style);
  if (m) return m[1].toLowerCase();
  const a = (el.getAttribute("align") || "").trim().toLowerCase();
  return SAFE_ALIGN.has(a) ? a : "";
}

function safeHref(raw: string): string {
  const s = raw.trim();
  if (/^(https?:|mailto:)/i.test(s)) return s;
  return "";
}

function isBoldStyle(el: Element): boolean {
  const s = el.getAttribute("style") || "";
  const m = /(?:^|;)\s*font-weight\s*:\s*(\d+|bold|bolder)/i.exec(s);
  if (!m) return false;
  return m[1] === "bold" || m[1] === "bolder" || Number(m[1]) >= 600;
}
function isItalicStyle(el: Element): boolean {
  return /(?:^|;)\s*font-style\s*:\s*italic/i.test(el.getAttribute("style") || "");
}
function isUnderlineStyle(el: Element): boolean {
  return /(?:^|;)\s*text-decoration(?:-line)?\s*:[^;]*underline/i.test(el.getAttribute("style") || "");
}

function cleanChildren(src: Node, dest: Node, doc: Document) {
  for (const c of Array.from(src.childNodes)) {
    for (const n of cleanNode(c, doc)) dest.appendChild(n);
  }
}

function wrap(doc: Document, tag: string, nodes: Node[]): Node {
  const w = doc.createElement(tag);
  for (const n of nodes) w.appendChild(n);
  return w;
}

function cleanNode(n: Node, doc: Document): Node[] {
  if (n.nodeType === 3) {
    const t = (n.textContent || "").replace(/[\r\n\t]+/g, " ");
    return t ? [doc.createTextNode(t)] : [];
  }
  if (n.nodeType !== 1) return []; // comments, including Word conditional comments
  const el = n as Element;
  const tag = el.localName.toLowerCase();
  if (tag === "img") {
    const id = (el.getAttribute("data-pic") || "").trim();
    if (!/^[A-Za-z0-9_-]{8,64}$/.test(id)) return [];
    const pic = doc.createElement("img");
    pic.setAttribute("data-pic", id);
    pic.setAttribute("alt", (el.getAttribute("alt") || "Picture").slice(0, 120));
    const width = Math.min(100, Math.max(10, Number.parseInt(el.getAttribute("width") || "50", 10) || 50));
    pic.setAttribute("width", String(width));
    const align = (el.getAttribute("data-align") || "left").toLowerCase();
    pic.setAttribute("data-align", align === "center" || align === "right" ? align : "left");
    pic.setAttribute("style", "width: " + width + "%");
    const src = el.getAttribute("src") || "";
    if (src.startsWith("/api/v1/")) pic.setAttribute("src", src);
    return [pic];
  }
  if (DROP_WITH_CONTENT.has(tag) || tag.includes(":")) {
    // Word wraps content in <o:p> sometimes; its text is usually empty or a space.
    if (tag === "o:p") return [];
    return [];
  }
  // Google Docs wraps the whole copy in <b style="font-weight:normal">.
  if (tag === "b" && /font-weight\s*:\s*normal/i.test(el.getAttribute("style") || "")) {
    const frag = doc.createDocumentFragment();
    cleanChildren(el, frag, doc);
    return Array.from(frag.childNodes);
  }
  let kids: Node[] = [];
  const holder = doc.createDocumentFragment();
  cleanChildren(el, holder, doc);
  kids = Array.from(holder.childNodes);

  let outTag = tag;
  if (tag === "b") outTag = "strong";
  if (tag === "i") outTag = "em";
  if (tag === "strike" || tag === "del") outTag = "s";
  if (tag === "font" || tag === "center") outTag = tag === "center" ? "div" : "span";

  if (!ALLOWED_TAGS.has(outTag)) {
    // Unknown wrapper (Word spans, etc.): keep its text, carry bold/italic/underline from its style.
    let res = kids;
    if (isUnderlineStyle(el)) res = [wrap(doc, "u", res)];
    if (isItalicStyle(el)) res = [wrap(doc, "em", res)];
    if (isBoldStyle(el)) res = [wrap(doc, "strong", res)];
    return res;
  }

  const out = doc.createElement(outTag);
  const parsed = parseSafeStyle(el.getAttribute("style") || "", ALIGNABLE.has(outTag) || tag === "center");
  if (tag === "center") parsed.align = "center";
  else if (!parsed.align && ALIGNABLE.has(outTag)) parsed.align = alignOf(el);
  if (!parsed.font) parsed.font = safeFontFamily(el.getAttribute("face") || "");
  if (!parsed.color) parsed.color = safeColor(el.getAttribute("color") || "");
  const css = safeStyleCss(parsed);
  if (css) out.setAttribute("style", css);
  if (outTag === "a") {
    const href = safeHref(el.getAttribute("href") || "");
    if (href) out.setAttribute("href", href);
  }
  if (outTag === "td" || outTag === "th") {
    for (const k of ["colspan", "rowspan"]) {
      const v = Number((el.getAttribute(k) || "").trim());
      if (Number.isInteger(v) && v > 1 && v <= 20) out.setAttribute(k, String(v));
    }
  }
  if (outTag === "span") {
    for (const k of ["data-field", "data-field-id"]) {
      const v = (el.getAttribute(k) || "").trim();
      if (/^[A-Za-z0-9_.-]{1,64}$/.test(v)) out.setAttribute(k, v);
    }
    if (el.getAttribute("data-placed") === "1" || el.getAttribute("data-placed") === "true") {
      out.setAttribute("data-placed", "1");
      const clamp = (raw: string) => {
        const n = Number.parseFloat(raw);
        if (!Number.isFinite(n)) return "0.00";
        return Math.max(-200, Math.min(200, Math.round(n * 100) / 100)).toFixed(2);
      };
      out.setAttribute("data-dx", clamp(el.getAttribute("data-dx") || "0"));
      out.setAttribute("data-dy", clamp(el.getAttribute("data-dy") || "0"));
    }
  }
  for (const k of kids) out.appendChild(k);

  let res: Node = out;
  if (outTag === "span" || outTag === "div" || outTag === "p" || outTag === "li" || outTag === "td") {
    // Keep simple formatting that Word puts in styles on spans.
    if (tag === "span" || tag === "font") {
      let inner: Node = out;
      const apply = (t: string) => {
        const w = doc.createElement(t);
        while (inner.firstChild) w.appendChild(inner.firstChild);
        inner.appendChild(w);
        inner = w;
      };
      if (isBoldStyle(el)) apply("strong");
      if (isItalicStyle(el)) apply("em");
      if (isUnderlineStyle(el)) apply("u");
      res = out;
    }
  }
  if (outTag === "br" || outTag === "hr") return [out];
  return [res];
}

export function cleanPastedHtml(html: string, doc: Document): string {
  const tpl = doc.createElement("template");
  // Remove Word conditional comments and XML blocks early.
  tpl.innerHTML = html.replace(/<!--[\s\S]*?-->/g, "").replace(/<\?xml[\s\S]*?\?>/gi, "");
  const holder = doc.createElement("div");
  cleanChildren(tpl.content, holder, doc);
  return holder.innerHTML;
}

export function plainTextToHtml(text: string): string {
  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const paras = text.replace(/\r\n?/g, "\n").split(/\n{2,}/);
  return paras
    .map((p) => "<p>" + p.split("\n").map(esc).join("<br>") + "</p>")
    .join("");
}
