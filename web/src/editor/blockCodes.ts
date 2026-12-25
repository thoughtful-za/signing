import { parseFragment } from "parse5";

// Finds block codes in template HTML the same way the PDF renderer does, so
// the editor warns about exactly the codes that would print raw.
// The PDF renderer matches {{id}} and [[id]] where id uses letters, digits,
// "_", "." and "-". Spaces just inside the brackets are allowed.

type P5 = {
  nodeName: string;
  tagName?: string;
  value?: string;
  attrs?: { name: string; value: string }[];
  childNodes?: P5[];
};

const CODE_RE = /\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.-]+)\s*\]\]/g;

export type BlockCodeHit = { id: string; text: string };

export function blockCodesInHtml(html: string): BlockCodeHit[] {
  if (!html || !html.trim()) return [];
  const root = parseFragment(html) as unknown as P5;
  const out: BlockCodeHit[] = [];
  const walk = (n: P5) => {
    if (n.nodeName === "#text") {
      const text = n.value || "";
      CODE_RE.lastIndex = 0;
      let m: RegExpExecArray | null;
      while ((m = CODE_RE.exec(text))) {
        out.push({ id: m[1] || m[2], text: m[0] });
      }
      return;
    }
    const tag = (n.tagName || "").toLowerCase();
    if (tag === "script" || tag === "style") return;
    for (const a of n.attrs || []) {
      const k = a.name.toLowerCase();
      if (k === "data-field" || k === "data-field-id") {
        out.push({ id: a.value.trim(), text: k + '="' + a.value.trim() + '"' });
      }
    }
    for (const c of n.childNodes || []) walk(c);
  };
  for (const c of root.childNodes || []) walk(c);
  return out;
}

export type TemplateParts = { headerHtml: string; bodyHtml: string; footerHtml: string };

/** Warning sentences for codes that have no block with that name in this template. */
export function missingBlockCodeWarnings(parts: TemplateParts, fieldIds: string[]): string[] {
  const known = new Set(fieldIds);
  const out: string[] = [];
  const list: [keyof TemplateParts, string][] = [
    ["headerHtml", "header"],
    ["bodyHtml", "text"],
    ["footerHtml", "footer"],
  ];
  for (const [key, where] of list) {
    const codes: string[] = [];
    for (const hit of blockCodesInHtml(parts[key] || "")) {
      if (!known.has(hit.id) && !codes.includes(hit.text)) codes.push(hit.text);
    }
    if (!codes.length) continue;
    const joined = codes.length === 1 ? codes[0] : codes.slice(0, -1).join(", ") + " and " + codes[codes.length - 1];
    const many = codes.length > 1;
    let s =
      "The " + where + " of this template uses " + joined + ", but the template " + (many ? "has" : "has") +
      " no " + (many ? "blocks" : "block") + " with that name. " + (many ? "Add the blocks or remove the codes." : "Add the block or remove the code.");
    if (key !== "bodyHtml") {
      s += " A code in the header or footer can also use a block from another agreement in the same package.";
    }
    s += " A package cannot be sent while a code has no matching block.";
    out.push(s);
  }
  return out;
}
