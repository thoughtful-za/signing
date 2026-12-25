import { SignField, SignFieldValue } from "./types";

// Package-wide block lookup for the signing page and the team package page,
// matching the PDF: from renderer version 3, a header or footer code may use
// any block of the package, and a body code may use a text block of another
// agreement. Signature and initials blocks of other agreements are not shared
// into the body.

export type SharedBlocks = {
  /** Every block id in the package, for headers and footers. */
  headerFooterIds: Set<string>;
  /** Text blocks that belong to other agreements, by id. */
  bodyText: Map<string, SignField>;
};

export function sharedBlocksFor(docFields: SignField[], allDocs: { fields: SignField[] }[]): SharedBlocks {
  const own = new Set(docFields.map((f) => f.id));
  const headerFooterIds = new Set(own);
  const bodyText = new Map<string, SignField>();
  for (const d of allDocs) {
    for (const f of d.fields || []) {
      headerFooterIds.add(f.id);
      if (own.has(f.id) || bodyText.has(f.id)) continue;
      if (f.type === "signature" || f.type === "initials") continue;
      bodyText.set(f.id, f);
    }
  }
  // A block that this agreement has itself is never "shared".
  for (const id of own) bodyText.delete(id);
  return { headerFooterIds, bodyText };
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

function humanDate(raw: string): string {
  const s = raw.trim();
  const m = /^(\d{4})[-/](\d{2})[-/](\d{2})$/.exec(s);
  if (m) {
    const mo = Number(m[2]);
    if (mo >= 1 && mo <= 12) return String(Number(m[3])) + " " + MONTHS[mo - 1] + " " + m[1];
  }
  return s;
}

/** The text the PDF prints for a text block in the body. */
export function sharedBodyText(f: SignField, values: Record<string, SignFieldValue>): string {
  const val = (values[f.id]?.value || "").trim();
  if (f.type === "date") {
    if (val) return humanDate(val);
  } else if (f.type === "checkbox") {
    switch (val.toLowerCase()) {
      case "true":
      case "yes":
      case "1":
      case "checked":
      case "on":
        return "[X] Yes";
      case "":
        return "[ ] No";
      default:
        return "[ ] " + val;
    }
  } else if (val) {
    return val;
  }
  const lbl = (f.label || "").trim() || f.type;
  return lbl ? "[" + lbl + "]" : "____________________";
}

const CODE_RE = /\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.-]+)\s*\]\]/g;

function escapeHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

/**
 * Turns body codes for text blocks of other agreements into the text the PDF
 * shows, so the page never shows the raw code and never offers a second input
 * for a block that belongs to another agreement.
 */
export function fillSharedBodyCodes(
  rawHtml: string,
  shared: Map<string, SignField>,
  values: Record<string, SignFieldValue>,
): string {
  if (!rawHtml || shared.size === 0) return rawHtml;
  const textFor = (id: string) => {
    const f = shared.get(id);
    return f ? "<strong>" + escapeHtml(sharedBodyText(f, values)) + "</strong>" : null;
  };
  if (typeof DOMParser !== "undefined" && typeof document !== "undefined") {
    const parsed = new DOMParser().parseFromString("<div id=\"sg-shared-root\">" + rawHtml + "</div>", "text/html");
    const root = parsed.getElementById("sg-shared-root");
    if (!root) return rawHtml;
    const walk = (node: Node) => {
      for (const child of Array.from(node.childNodes)) {
        if (child.nodeType === 1) {
          const el = child as Element;
          const tag = el.tagName.toLowerCase();
          if (tag === "script" || tag === "style") continue;
          const df = (el.getAttribute("data-field-id") || el.getAttribute("data-field") || "").trim();
          if ((el.hasAttribute("data-field-id") || el.hasAttribute("data-field")) && shared.has(df)) {
            const tpl = document.createElement("template");
            tpl.innerHTML = textFor(df) || "";
            el.replaceWith(tpl.content);
            continue;
          }
          walk(el);
        } else if (child.nodeType === 3) {
          const text = child.textContent || "";
          CODE_RE.lastIndex = 0;
          if (!CODE_RE.test(text)) continue;
          CODE_RE.lastIndex = 0;
          let changed = false;
          const html = escapeHtml(text).replace(CODE_RE, (full, a, b) => {
            const rep = textFor(a || b);
            if (rep === null) return full;
            changed = true;
            return rep;
          });
          if (!changed) continue;
          const tpl = document.createElement("template");
          tpl.innerHTML = html;
          child.parentNode?.replaceChild(tpl.content, child);
        }
      }
    };
    walk(root);
    return root.innerHTML;
  }
  return rawHtml;
}
