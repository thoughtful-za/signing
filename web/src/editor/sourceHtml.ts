// Source-preserving HTML model for the template editor.
//
// The editor shows template HTML as a document, but the saved HTML must stay
// exactly as it was unless the person really edits it. So every node in the
// editor remembers the exact source text it came from. When the HTML is read
// back, a node that is still as it was loaded gives back its original source,
// and only nodes that changed are written out again.
import { parseFragment } from "parse5";
import { partyBadgeText, partyTone } from "../clientParty";
import { editorPartyTypeTag } from "../templateFields";
import { parseSafeStyle, safeStyleCss } from "./formatAllow";
import { prepareChipForSelect } from "./chipSelect";
import { isPageGap } from "./pageLayout";
import { isMarkType, markSizePx, parsePlaceAttrs, placedTokenHtml, type MarkPlace } from "../markPlace";

export type FieldInfo = {
  id: string;
  label: string;
  party: string;
  type: string;
  partyLabel?: string;
  maxLength?: number;
  safeForAutoSign?: boolean;
  phoneFormat?: "" | "international" | "local";
  options?: string[];
  autoFillSigningDate?: boolean;
  placed?: boolean;
  placeDx?: number;
  placeDy?: number;
  previewName?: string;
  previewImage?: string;
};

type Loc = {
  startOffset: number;
  endOffset: number;
  startTag?: { startOffset: number; endOffset: number };
  endTag?: { startOffset: number; endOffset: number };
};

type P5Node = {
  nodeName: string;
  tagName?: string;
  value?: string;
  childNodes?: P5Node[];
  sourceCodeLocation?: Loc | null;
};

export const CHIP_CLASS = "sg-chip";
export const ID_ATTR = "data-sg-n";

const VOID_TAGS = new Set(["br", "hr", "img", "input", "meta", "link", "source", "track", "wbr", "area", "base", "col", "embed", "param"]);

// Editor-only attributes that must never reach saved HTML.
const EDITOR_ATTRS = new Set([ID_ATTR, "contenteditable", "data-sg-chip", "data-sg-dragged", "data-sg-party", "data-sg-type", "tabindex", "role", "aria-label", "aria-pressed", "data-sg-page-gap", "data-sg-page-push"]);

export const ALLOWED_TAGS = new Set([
  "p", "div", "span", "br", "hr",
  "h1", "h2", "h3", "h4", "h5", "h6",
  "strong", "b", "em", "i", "u", "s",
  "small", "sub", "sup", "mark",
  "code", "pre", "blockquote",
  "ul", "ol", "li",
  "table", "thead", "tbody", "tfoot",
  "tr", "th", "td", "caption",
  "section", "article", "header", "footer", "main",
  "a", "img",
]);

const DROP_WITH_CONTENT = new Set([
  "script", "style", "iframe", "object", "embed", "applet", "noscript",
  "svg", "math", "form", "input", "button", "textarea", "select", "option",
  "link", "meta", "base", "picture", "video", "audio", "source",
  "track", "canvas", "template", "head", "title",
]);


export function escapeText(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/\u00a0/g, "&nbsp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function escapeAttr(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/\u00a0/g, "&nbsp;").replace(/"/g, "&quot;");
}

type Range = { start: number; end: number };

type SrcInfo = {
  outer: Range | null;
  inner: Range | null; // inside an element, between its tags
  startTag: string | null;
  endTag: string | null;
};

function rangeOf(n: P5Node, src: string): Range | null {
  const l = n.sourceCodeLocation;
  if (l) return { start: l.startOffset, end: l.endOffset };
  // Nodes the parser adds (for example an implied <tbody>) have no location.
  const kids = n.childNodes || [];
  let start = -1;
  let end = -1;
  for (const k of kids) {
    const r = rangeOf(k, src);
    if (!r) continue;
    if (start < 0 || r.start < start) start = r.start;
    if (r.end > end) end = r.end;
  }
  if (start < 0) return null;
  return { start, end };
}

function infoOf(n: P5Node, src: string): SrcInfo {
  const l = n.sourceCodeLocation;
  const outer = rangeOf(n, src);
  if (!n.tagName) return { outer, inner: null, startTag: null, endTag: null };
  if (!l) {
    // Implied element: no tags of its own in the source.
    return { outer, inner: outer, startTag: null, endTag: null };
  }
  const startTagEnd = l.startTag ? l.startTag.endOffset : l.startOffset;
  const endTagStart = l.endTag ? l.endTag.startOffset : l.endOffset;
  return {
    outer,
    inner: { start: startTagEnd, end: Math.max(startTagEnd, endTagStart) },
    startTag: l.startTag ? src.slice(l.startTag.startOffset, l.startTag.endOffset) : src.slice(l.startOffset, startTagEnd),
    endTag: l.endTag ? src.slice(l.endTag.startOffset, l.endTag.endOffset) : "",
  };
}

type TextPiece = { source: string; decoded: string };

type Rec = {
  id: number;
  kind: "element" | "text" | "comment" | "chip";
  info: SrcInfo | null;
  outerSource: string | null;
  sig: string;
  tag?: string;
  attrs?: string; // attribute signature at load
  pieces?: TextPiece[]; // for text nodes split around chips
  chipSource?: string;
  chipSig?: string;
};

export type EditorModel = {
  source: string;
  recs: Map<number, Rec>;
  nextId: number;
  mapped: boolean;
  topLevelIds: number[];
  rootSig: string;
};

function attrSig(el: Element): string {
  const parts: string[] = [];
  for (const a of Array.from(el.attributes)) {
    if (EDITOR_ATTRS.has(a.name)) continue;
    parts.push(a.name + "=" + JSON.stringify(a.value));
  }
  return parts.join(" ");
}

function isChip(n: Node): n is HTMLElement {
  return n.nodeType === 1 && (n as Element).classList.contains(CHIP_CLASS);
}

function domKind(n: Node): string {
  if (n.nodeType === 1) return "element:" + (n as Element).localName;
  if (n.nodeType === 3) return "text";
  if (n.nodeType === 8) return "comment";
  return "other:" + n.nodeType;
}

function p5Kind(n: P5Node): string {
  if (n.tagName) return "element:" + n.tagName;
  if (n.nodeName === "#text") return "text";
  if (n.nodeName === "#comment") return "comment";
  return "other:" + n.nodeName;
}

function domChildren(n: Node): Node[] {
  return Array.from(n.childNodes).filter((c) => (c.nodeType === 1 || c.nodeType === 3 || c.nodeType === 8) && !isPageGap(c));
}

function p5Children(n: P5Node): P5Node[] {
  return (n.childNodes || []).filter((c) => p5Kind(c) !== "other:" + c.nodeName || c.nodeName === "#documentType");
}

/** Parse source HTML into a detached DOM fragment the same way the browser does. */
export function parseToFragment(doc: Document, src: string): DocumentFragment {
  const tpl = doc.createElement("template");
  tpl.innerHTML = src;
  return tpl.content;
}

const TOKEN_RE = /\{\{\s*([A-Za-z0-9_.:-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.:-]+)\s*\]\]/g;

function fieldIdOfElement(el: Element): string {
  const tag = el.localName;
  if (tag !== "span" && tag !== "div") return "";
  return (el.getAttribute("data-field-id") || el.getAttribute("data-field") || "").trim();
}

/**
 * Build the editor DOM for a source string and a model that remembers where
 * every node came from. fields lists the template's fields, used for chip labels.
 */
export function loadSource(doc: Document, source: string, fields: FieldInfo[]): { fragment: DocumentFragment; model: EditorModel } {
  const fragment = parseToFragment(doc, source);
  const model: EditorModel = { source, recs: new Map(), nextId: 1, mapped: true, topLevelIds: [], rootSig: "" };
  const p5 = parseFragment(source, { sourceCodeLocationInfo: true }) as unknown as P5Node;

  const mapNode = (dom: Node, p: P5Node) => {
    const info = infoOf(p, source);
    const rec: Rec = {
      id: model.nextId++,
      kind: dom.nodeType === 1 ? "element" : dom.nodeType === 3 ? "text" : "comment",
      info,
      outerSource: info.outer ? source.slice(info.outer.start, info.outer.end) : null,
      sig: "",
    };
    model.recs.set(rec.id, rec);
    nodeRec.set(dom, rec);
    if (dom.nodeType === 1) {
      const el = dom as Element;
      rec.tag = el.localName;
      el.setAttribute(ID_ATTR, String(rec.id));
      const dk = domChildren(dom);
      const pk = p5Children(p);
      if (dk.length !== pk.length || dk.some((c, i) => domKind(c) !== p5Kind(pk[i]))) {
        model.mapped = false;
        return;
      }
      dk.forEach((c, i) => mapNode(c, pk[i]));
    }
  };

  const dk = domChildren(fragment);
  const pk = p5Children(p5);
  if (dk.length !== pk.length || dk.some((c, i) => domKind(c) !== p5Kind(pk[i]))) {
    model.mapped = false;
  } else {
    dk.forEach((c, i) => mapNode(c, pk[i]));
  }

  decorateChips(doc, fragment, model, fields);
  snapshot(fragment);
  model.topLevelIds = domChildren(fragment).map((c) => recOf(c, model)?.id ?? -1);
  model.rootSig = domChildren(fragment).map(signature).join("");
  return { fragment, model };
}

const nodeRec = new WeakMap<Node, Rec>();

function decodedIndexMap(source: string): { decoded: string; map: number[] } {
  // map[i] = source offset where decoded character i starts; map[len] = end.
  const ta = typeof document !== "undefined" ? document.createElement("textarea") : null;
  let decoded = "";
  const map: number[] = [];
  let i = 0;
  while (i < source.length) {
    const ch = source[i];
    if (ch === "&") {
      const m = /^&(#x[0-9a-fA-F]+|#\d+|[a-zA-Z][a-zA-Z0-9]*);?/.exec(source.slice(i));
      if (m && ta) {
        ta.innerHTML = m[0].endsWith(";") ? m[0] : m[0] + ";";
        const d = ta.value;
        if (d && d !== m[0] + (m[0].endsWith(";") ? "" : ";")) {
          for (let k = 0; k < d.length; k++) map.push(i);
          decoded += d;
          i += m[0].length;
          continue;
        }
      }
    }
    map.push(i);
    decoded += ch;
    i++;
  }
  map.push(source.length);
  return { decoded, map };
}

function makeChip(doc: Document, fieldId: string, fields: FieldInfo[], block: boolean, place?: MarkPlace): HTMLElement {
  const chip = doc.createElement("span");
  chip.className = CHIP_CLASS + (block ? " sg-chip-block" : "");
  chip.setAttribute("contenteditable", "false");
  chip.setAttribute("data-sg-chip", fieldId);
  const f = fields.find((x) => x.id === fieldId);
  const label = doc.createElement("span");
  label.className = "sg-chip-label";
  label.textContent = f ? (f.previewName || f.label || f.type || fieldId) : fieldId;
  chip.appendChild(label);
  if (f) {
    chip.setAttribute("data-sg-type", f.type || "");
    chip.setAttribute("data-sg-party", partyTone(f.party));
    chip.setAttribute("data-sg-type", f.type || "");
    const party = doc.createElement("span");
    party.className = "sg-chip-party";
    party.textContent = editorPartyTypeTag(f.partyLabel || partyBadgeText(f.party), f.type, f.autoFillSigningDate);
    chip.appendChild(party);
    if (f.safeForAutoSign && !isMarkType(f.type)) chip.classList.add("is-autosign");
    if (isMarkType(f.type)) {
      chip.classList.add("sg-chip-mark");
      chip.classList.add(f.type === "initials" ? "sg-chip-initials" : "sg-chip-signature");
      const size = markSizePx(f.type);
      chip.style.minWidth = size.w + "px";
      chip.style.minHeight = size.h + "px";
      chip.style.width = size.w + "px";
      chip.style.height = size.h + "px";
      if (f.previewImage) {
        const img = doc.createElement("img");
        img.className = "sg-chip-specimen";
        img.alt = "";
        img.src = f.previewImage;
        chip.appendChild(img);
      }
      const line = doc.createElement("span");
      line.className = "sg-chip-sign-line";
      line.setAttribute("aria-hidden", "true");
      chip.appendChild(line);
      const placed = place?.placed || f.placed;
      if (placed) {
        const dx = place?.placed ? place.dx : f.placeDx || 0;
        const dy = place?.placed ? place.dy : f.placeDy || 0;
        chip.classList.add("sg-chip-placed");
        chip.setAttribute("data-placed", "1");
        chip.setAttribute("data-dx", dx.toFixed(2));
        chip.setAttribute("data-dy", dy.toFixed(2));
        chip.style.position = "relative";
        chip.style.left = dx + "mm";
        chip.style.top = dy + "mm";
        chip.style.zIndex = "4";
      }
    }
  }
  prepareChipForSelect(chip);
  return chip;
}

const BLOCK_PARENTS = new Set(["p", "div", "li", "blockquote", "section", "article", "header", "footer", "main"]);

function aloneInBlock(parent: Node | null, nodes: Node[]): boolean {
  if (!parent || parent.nodeType !== 1) return false;
  if (!BLOCK_PARENTS.has((parent as Element).localName)) return false;
  return Array.from(parent.childNodes).every((c) => nodes.includes(c) || (c.nodeType === 3 && !(c.textContent || "").trim()));
}

function decorateChips(doc: Document, root: Node, model: EditorModel, fields: FieldInfo[]) {
  const known = new Set(fields.map((f) => f.id));
  const walk = (parent: Node) => {
    for (const child of Array.from(parent.childNodes)) {
      if (child.nodeType === 1) {
        const el = child as Element;
        const fid = fieldIdOfElement(el);
        if (fid) {
          const block = el.localName === "div" || aloneInBlock(parent, [child]);
          const chip = makeChip(doc, fid, fields, block, parsePlaceAttrs(el));
          const rec0 = nodeRec.get(el);
          const rec: Rec = {
            id: model.nextId++,
            kind: "chip",
            info: rec0 ? rec0.info : null,
            outerSource: rec0 ? rec0.outerSource : null,
            sig: "",
            chipSource: rec0 && rec0.outerSource !== null ? rec0.outerSource : undefined,
          };
          model.recs.set(rec.id, rec);
          nodeRec.set(chip, rec);
          chip.setAttribute(ID_ATTR, String(rec.id));
          parent.replaceChild(chip, el);
          continue;
        }
        if (DROP_WITH_CONTENT.has(el.localName)) continue;
        walk(el);
      } else if (child.nodeType === 3) {
        const text = child.textContent || "";
        TOKEN_RE.lastIndex = 0;
        const hits: { start: number; end: number; id: string }[] = [];
        let m: RegExpExecArray | null;
        while ((m = TOKEN_RE.exec(text))) {
          const id = m[1] || m[2];
          if (known.has(id)) hits.push({ start: m.index, end: m.index + m[0].length, id });
        }
        if (!hits.length) continue;
        const rec = nodeRec.get(child);
        const srcText = rec && rec.outerSource !== null ? rec.outerSource : null;
        let dmap: { decoded: string; map: number[] } | null = null;
        if (srcText !== null) {
          dmap = decodedIndexMap(srcText);
          if (dmap.decoded !== text) dmap = null;
        }
        const pieces: Node[] = [];
        const pieceInfo: { node: Node; piece?: TextPiece; chipSource?: string }[] = [];
        let pos = 0;
        const addText = (a: number, b: number) => {
          if (b <= a) return;
          const t = doc.createTextNode(text.slice(a, b));
          pieces.push(t);
          pieceInfo.push({
            node: t,
            piece: dmap ? { source: srcText!.slice(dmap.map[a], dmap.map[b]), decoded: text.slice(a, b) } : undefined,
          });
        };
        for (const h of hits) {
          addText(pos, h.start);
          const chip = makeChip(doc, h.id, fields, false);
          pieces.push(chip);
          pieceInfo.push({ node: chip, chipSource: dmap ? srcText!.slice(dmap.map[h.start], dmap.map[h.end]) : undefined });
          pos = h.end;
        }
        addText(pos, text.length);
        const block = aloneInBlock(parent, [child]);
        for (const p of pieces) if (isChip(p) && block) p.classList.add("sg-chip-block");
        for (const pi of pieceInfo) {
          if (isChip(pi.node)) {
            const r: Rec = { id: model.nextId++, kind: "chip", info: null, outerSource: null, sig: "", chipSource: pi.chipSource };
            model.recs.set(r.id, r);
            nodeRec.set(pi.node, r);
            pi.node.setAttribute(ID_ATTR, String(r.id));
          } else if (pi.piece) {
            const r: Rec = { id: model.nextId++, kind: "text", info: null, outerSource: null, sig: "", pieces: [pi.piece] };
            model.recs.set(r.id, r);
            nodeRec.set(pi.node, r);
          }
        }
        for (const p of pieces) parent.insertBefore(p, child);
        parent.removeChild(child);
      }
    }
  };
  walk(root);
}

function signature(n: Node): string {
  if (isChip(n)) {
    return (
      "chip:" +
      (n.getAttribute("data-sg-chip") || "") +
      ":" +
      (n.classList.contains("sg-chip-block") ? "b" : "i") +
      ":" +
      (n.getAttribute("data-placed") || "") +
      ":" +
      (n.getAttribute("data-dx") || "") +
      ":" +
      (n.getAttribute("data-dy") || "")
    );
  }
  if (n.nodeType === 3) return "t" + JSON.stringify(n.textContent || "");
  if (n.nodeType === 8) return "c" + JSON.stringify(n.textContent || "");
  if (n.nodeType === 1) {
    const el = n as Element;
    return "<" + el.localName + " " + attrSig(el) + ">" + domChildren(el).map(signature).join("") + "</>";
  }
  return "";
}

function snapshot(root: Node) {
  const walk = (n: Node) => {
    const rec = nodeRec.get(n);
    if (rec) {
      rec.sig = signature(n);
      if (n.nodeType === 1 && !isChip(n)) rec.attrs = attrSig(n as Element);
    }
    if (n.nodeType === 1 && !isChip(n)) for (const c of domChildren(n)) walk(c);
  };
  for (const c of domChildren(root)) walk(c);
}

function recOf(n: Node, model: EditorModel): Rec | undefined {
  if (n.nodeType === 1) {
    const id = Number((n as Element).getAttribute(ID_ATTR));
    if (id) return model.recs.get(id);
  }
  return nodeRec.get(n);
}

function unchanged(n: Node, model: EditorModel): Rec | null {
  const rec = recOf(n, model);
  if (!rec) return null;
  return rec.sig === signature(n) ? rec : null;
}

function serializeChildren(parent: Node, model: EditorModel): string {
  return domChildren(parent).map((c) => serializeNode(c, model)).join("");
}

function cleanStartTag(el: Element): string {
  const tag = el.localName;
  let out = "<" + tag;
  for (const a of Array.from(el.attributes)) {
    if (EDITOR_ATTRS.has(a.name)) continue;
    if (a.name === "style") {
      const st = parseSafeStyle(a.value, ALIGN_TAGS.has(tag));
      if (!PAGE_BREAK_TAGS.has(tag)) st.pageBreak = "";
      const css = safeStyleCss(st);
      if (css) out += ' style="' + escapeAttr(css) + '"';
      continue;
    }
    if (a.name.startsWith("on")) continue;
    out += " " + a.name + '="' + escapeAttr(a.value) + '"';
  }
  return out + ">";
}

const ALIGN_TAGS = new Set(["h1", "h2", "h3", "h4", "h5", "h6", "p", "div", "td", "th", "li", "blockquote"]);
const PAGE_BREAK_TAGS = new Set(["hr", "div", "p", "h1", "h2", "h3", "h4", "h5", "h6"]);

function serializePicture(el: Element): string {
  const id = (el.getAttribute("data-pic") || "").trim();
  if (!/^[A-Za-z0-9_-]{8,64}$/.test(id)) return "";
  const width = Math.min(100, Math.max(10, Number.parseInt(el.getAttribute("width") || "50", 10) || 50));
  const align = (el.getAttribute("data-align") || "left").toLowerCase();
  const safeAlign = align === "center" || align === "right" ? align : "left";
  const alt = (el.getAttribute("alt") || "Picture").slice(0, 120);
  return '<img data-pic="' + escapeAttr(id) + '" alt="' + escapeAttr(alt) + '" width="' + width + '" data-align="' + safeAlign + '" style="width: ' + width + '%" />';
}

function serializeNewElement(el: Element, model: EditorModel): string {
  const tag = el.localName;
  if (DROP_WITH_CONTENT.has(tag)) return "";
  if (!ALLOWED_TAGS.has(tag)) return serializeChildren(el, model);
  if (tag === "img") return serializePicture(el);
  if (VOID_TAGS.has(tag)) return "<" + tag + ">";
  // Browser editing sometimes leaves a <b> or <span> with only a style. Keep tags, drop editor bits.
  return cleanStartTag(el) + serializeChildren(el, model) + "</" + tag + ">";
}

function rebuildStartTag(original: string, el: Element): string {
  // Keep the original start tag text, but bring alignment attributes in line
  // with what the element has now.
  let tag = original;
  const styleNow = el.getAttribute("style");
  const alignNow = el.getAttribute("align");
  const hadStyle = /\sstyle\s*=/i.test(tag);
  const hadAlign = /\salign\s*=/i.test(tag);
  if (hadStyle && styleNow === null) tag = tag.replace(/\sstyle\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)/i, "");
  if (hadAlign && alignNow === null) tag = tag.replace(/\salign\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)/i, "");
  const setAttr = (name: string, value: string) => {
    const re = new RegExp("\\s" + name + "\\s*=\\s*(\"[^\"]*\"|'[^']*'|[^\\s>]+)", "i");
    if (re.test(tag)) tag = tag.replace(re, " " + name + '=\"' + escapeAttr(value) + '"');
    else tag = tag.replace(/\s*\/?>$/, (end) => " " + name + '=\"' + escapeAttr(value) + '"' + end);
  };
  if (styleNow !== null) setAttr("style", styleNow);
  if (alignNow !== null) setAttr("align", alignNow);
  // Other attribute changes (rare) are copied from the element.
  return tag;
}

function serializeNode(n: Node, model: EditorModel): string {
  if (n.nodeType === 1 && (n as Element).classList.contains("sg-placed-anchor")) {
    return Array.from(n.childNodes).map((c) => serializeNode(c, model)).join("");
  }
  const same = unchanged(n, model);
  if (isChip(n)) {
    const rec = recOf(n, model);
    const id = n.getAttribute("data-sg-chip") || "";
    const placed = n.getAttribute("data-placed") === "1";
    if (rec && rec.chipSource !== undefined && same && !placed) return rec.chipSource;
    if (placed) {
      return placedTokenHtml(id, {
        placed: true,
        dx: Number.parseFloat(n.getAttribute("data-dx") || "0"),
        dy: Number.parseFloat(n.getAttribute("data-dy") || "0"),
      });
    }
    if (rec && rec.chipSource !== undefined && same) return rec.chipSource;
    return "{{" + id + "}}";
  }
  if (n.nodeType === 3) {
    const rec = recOf(n, model);
    const text = n.textContent || "";
    if (rec && same) {
      if (rec.outerSource !== null) return rec.outerSource;
      if (rec.pieces && rec.pieces.length === 1 && rec.pieces[0].decoded === text) return rec.pieces[0].source;
    }
    return escapeText(text);
  }
  if (n.nodeType === 8) {
    const rec = recOf(n, model);
    if (rec && same && rec.outerSource !== null) return rec.outerSource;
    return "";
  }
  if (n.nodeType !== 1) return "";
  const el = n as Element;
  const rec = recOf(n, model);
  if (same && rec && rec.outerSource !== null) return rec.outerSource;
  if (!rec || rec.kind !== "element" || !rec.info || rec.tag !== el.localName) {
    return serializeNewElement(el, model);
  }
  const info = rec.info;
  if (VOID_TAGS.has(el.localName)) return rec.outerSource ?? "<" + el.localName + ">";
  const attrsSame = rec.attrs === attrSig(el);
  let startTag: string;
  if (info.startTag === null) startTag = ""; // implied element
  else if (attrsSame) startTag = info.startTag;
  else startTag = rebuildStartTag(info.startTag, el);
  const endTag = info.startTag === null ? "" : info.endTag ?? "</" + el.localName + ">";

  // Children: if the children as a whole are unchanged, reuse the original inner source.
  const kids = domChildren(el);
  const innerSame = rec.sig !== "" && childrenUnchanged(el, rec);
  let inner: string;
  if (innerSame && info.inner) inner = model.source.slice(info.inner.start, info.inner.end);
  else inner = kids.map((c) => serializeNode(c, model)).join("");
  return startTag + inner + endTag;
}

function childrenUnchanged(el: Element, rec: Rec): boolean {
  const open = "<" + rec.tag + " " + (rec.attrs ?? "") + ">";
  const loadedChildrenSig = rec.sig.startsWith(open) ? rec.sig.slice(open.length, rec.sig.length - 3) : null;
  if (loadedChildrenSig === null) return false;
  return domChildren(el).map(signature).join("") === loadedChildrenSig;
}

/** Read the HTML back out of an editor root. Unchanged nodes return their original source. */
export function serializeRoot(root: Node, model: EditorModel): string {
  const kids = domChildren(root);
  if (kids.map(signature).join("") === model.rootSig) {
    // Nothing changed at all, including order. Give back the source exactly.
    const ids = kids.map((k) => recOf(k, model)?.id ?? -1);
    if (!model.mapped || ids.join(",") === model.topLevelIds.join(",")) return model.source;
  }
  if (!model.mapped && kids.every((k) => !recOf(k, model))) {
    // The source could not be matched to the page nodes. Write clean HTML.
    return kids.map((c) => serializeNode(c, model)).join("");
  }
  return kids.map((c) => serializeNode(c, model)).join("");
}

export function rootIsUnchanged(root: Node, model: EditorModel): boolean {
  return domChildren(root).map(signature).join("") === model.rootSig;
}

/**
 * Turn {{id}} / [[id]] text tokens typed or inserted after loading into chips.
 * The chip remembers the exact token text, so reading back gives the same code.
 */
export function chipifyNewTokens(doc: Document, root: Node, model: EditorModel, fields: FieldInfo[]): void {
  const known = new Set(fields.map((f) => f.id));
  const texts: Text[] = [];
  const placed: Element[] = [];
  const collect = (n: Node) => {
    for (const c of Array.from(n.childNodes)) {
      if (c.nodeType === 3) texts.push(c as Text);
      else if (c.nodeType === 1 && !isChip(c) && !isPageGap(c)) {
        const el = c as Element;
        if (fieldIdOfElement(el) && known.has(fieldIdOfElement(el))) placed.push(el);
        else collect(c);
      }
    }
  };
  collect(root);
  for (const el of placed) {
    const fid = fieldIdOfElement(el);
    if (!fid || !el.parentNode) continue;
    const chip = makeChip(doc, fid, fields, false, parsePlaceAttrs(el));
    const rec: Rec = { id: model.nextId++, kind: "chip", info: null, outerSource: null, sig: "", chipSource: undefined };
    model.recs.set(rec.id, rec);
    nodeRec.set(chip, rec);
    chip.setAttribute(ID_ATTR, String(rec.id));
    el.parentNode.replaceChild(chip, el);
  }
  for (const t of texts) {
    const text = t.textContent || "";
    TOKEN_RE.lastIndex = 0;
    const hits: { start: number; end: number; id: string }[] = [];
    let m: RegExpExecArray | null;
    while ((m = TOKEN_RE.exec(text))) {
      const id = m[1] || m[2];
      if (known.has(id)) hits.push({ start: m.index, end: m.index + m[0].length, id });
    }
    if (!hits.length || !t.parentNode) continue;
    const parent = t.parentNode;
    let pos = 0;
    const add = (node: Node) => parent.insertBefore(node, t);
    for (const h of hits) {
      if (h.start > pos) add(doc.createTextNode(text.slice(pos, h.start)));
      const chip = makeChip(doc, h.id, fields, false);
      const rec: Rec = { id: model.nextId++, kind: "chip", info: null, outerSource: null, sig: "", chipSource: text.slice(h.start, h.end) };
      model.recs.set(rec.id, rec);
      nodeRec.set(chip, rec);
      chip.setAttribute(ID_ATTR, String(rec.id));
      add(chip);
      pos = h.end;
    }
    if (pos < text.length) add(doc.createTextNode(text.slice(pos)));
    parent.removeChild(t);
  }
}

/** Insert a field token at the caret as plain text, then show it as a chip. */
export function insertTokenAtCaret(doc: Document, token: string): boolean {
  return doc.execCommand("insertText", false, token);
}

/** Wrap a placed signature or initials chip in a zero-size anchor so it floats over the text. */
export function wrapPlacedMarks(root: ParentNode) {
  const chips = Array.from(root.querySelectorAll<HTMLElement>('.sg-chip-placed[data-placed="1"]'));
  for (const chip of chips) {
    const parent = chip.parentElement;
    if (!parent || parent.classList.contains("sg-placed-anchor")) {
      const anchor = parent && parent.classList.contains("sg-placed-anchor") ? parent : null;
      if (anchor) {
        chip.style.position = "absolute";
        chip.style.left = (chip.getAttribute("data-dx") || "0") + "mm";
        chip.style.top = (chip.getAttribute("data-dy") || "0") + "mm";
      }
      continue;
    }
    const anchor = chip.ownerDocument.createElement("span");
    anchor.className = "sg-placed-anchor";
    anchor.setAttribute("contenteditable", "false");
    parent.insertBefore(anchor, chip);
    anchor.appendChild(chip);
    chip.style.position = "absolute";
    chip.style.left = (chip.getAttribute("data-dx") || "0") + "mm";
    chip.style.top = (chip.getAttribute("data-dy") || "0") + "mm";
    chip.style.zIndex = "6";
  }
}

let liftSeq = 0;

/** Put header/footer placed blocks back inside their anchors before the HTML is read or copied. */
export function restoreBandMarks(root: ParentNode) {
  const lifted = Array.from(root.querySelectorAll<HTMLElement>(".sg-chip-placed[data-sg-lift]"));
  for (const chip of lifted) {
    const id = chip.getAttribute("data-sg-lift") || "";
    const scope = chip.closest(".sg-sheet") || root;
    const anchor = scope.querySelector<HTMLElement>('.sg-placed-anchor[data-sg-lift="' + id + '"]');
    chip.removeAttribute("data-sg-lift");
    if (!anchor) {
      chip.remove();
      continue;
    }
    anchor.appendChild(chip);
    chip.style.position = "absolute";
    chip.style.left = (chip.getAttribute("data-dx") || "0") + "mm";
    chip.style.top = (chip.getAttribute("data-dy") || "0") + "mm";
  }
}

/**
 * Header and footer bands clip long text. A placed block inside a band is moved
 * onto the page sheet so the band can stay clipped while the block stays visible.
 */
export function liftBandMarks(root: ParentNode) {
  restoreBandMarks(root);
  const bands = Array.from(root.querySelectorAll<HTMLElement>(".sg-band"));
  for (const band of bands) {
    const sheet = band.closest(".sg-sheet") as HTMLElement | null;
    if (!sheet) continue;
    const chips = Array.from(band.querySelectorAll<HTMLElement>('.sg-chip-placed[data-placed="1"]'));
    for (const chip of chips) {
      const anchor = chip.parentElement;
      if (!anchor || !anchor.classList.contains("sg-placed-anchor")) continue;
      let id = anchor.getAttribute("data-sg-lift");
      if (!id) {
        liftSeq += 1;
        id = "lift" + liftSeq;
        anchor.setAttribute("data-sg-lift", id);
      }
      const sheetRect = sheet.getBoundingClientRect();
      const anchorRect = anchor.getBoundingClientRect();
      const scale = sheet.offsetWidth ? sheetRect.width / sheet.offsetWidth : 1;
      const safe = Number.isFinite(scale) && scale > 0.05 ? scale : 1;
      const leftPx = (anchorRect.left - sheetRect.left) / safe - sheet.clientLeft;
      const topPx = (anchorRect.top - sheetRect.top) / safe - sheet.clientTop;
      const dx = chip.getAttribute("data-dx") || "0";
      const dy = chip.getAttribute("data-dy") || "0";
      sheet.appendChild(chip);
      chip.setAttribute("data-sg-lift", id);
      chip.style.position = "absolute";
      chip.style.left = "calc(" + leftPx.toFixed(2) + "px + " + dx + "mm)";
      chip.style.top = "calc(" + topPx.toFixed(2) + "px + " + dy + "mm)";
      chip.style.zIndex = "8";
    }
  }
}
