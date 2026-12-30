export type EditorPart = "headerHtml" | "bodyHtml" | "footerHtml";

/** A block the Helper adds that is not in the template yet. */
export type HelperNewField = {
  id: string;
  type: string;
  label: string;
  party: string;
  maxLength?: number;
  options?: string[];
  safeForAutoSign?: boolean;
  phoneFormat?: "" | "international" | "local";
  autoFillSigningDate?: boolean;
  required?: boolean;
};

export type HelperProposal = {
  part: EditorPart;
  find: string;
  replace: string;
  summary: string;
  newFields?: HelperNewField[];
  requireInitialsEveryPage?: boolean;
};

export type HelperFocus = {
  part: EditorPart;
  quote: string;
};

export type HelperTurn = { role: "user" | "assistant"; content: string };

const TOKEN_RE = /\{\{\s*([A-Za-z0-9_.:-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.:-]+)\s*\]\]/g;
const DATA_FIELD_RE = /data-field(?:-id)?\s*=\s*["']([A-Za-z0-9_.-]+)["']/gi;

export function cleanPart(part: string | undefined): EditorPart {
  if (part === "headerHtml" || part === "header") return "headerHtml";
  if (part === "footerHtml" || part === "footer") return "footerHtml";
  return "bodyHtml";
}

export function countOnce(haystack: string, needle: string): number {
  if (!needle) return 0;
  let n = 0;
  let from = 0;
  while (from <= haystack.length) {
    const i = haystack.indexOf(needle, from);
    if (i < 0) return n;
    n += 1;
    if (n > 1) return n;
    from = i + needle.length;
  }
  return n;
}

export function applyFindReplace(html: string, find: string, replace: string): string | null {
  if (countOnce(html, find) !== 1) return null;
  return html.replace(find, replace);
}

function collectIds(html: string): string[] {
  const ids: string[] = [];
  TOKEN_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = TOKEN_RE.exec(html))) {
    const id = m[1] || m[2];
    if (id) ids.push(id);
  }
  DATA_FIELD_RE.lastIndex = 0;
  while ((m = DATA_FIELD_RE.exec(html))) {
    if (m[1]) ids.push(m[1]);
  }
  return ids;
}

export function blockCounts(header: string, body: string, footer: string): Record<string, number> {
  const out: Record<string, number> = {};
  for (const html of [header, body, footer]) {
    for (const id of collectIds(html)) out[id] = (out[id] || 0) + 1;
  }
  return out;
}

export function preservesBlocks(before: Record<string, number>, after: Record<string, number>): boolean {
  for (const [id, n] of Object.entries(before)) {
    if ((after[id] || 0) < n) return false;
  }
  return true;
}

export function docStamp(header: string, body: string, footer: string): string {
  const s = header + "\n" + body + "\n" + footer;
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return `${header.length}:${body.length}:${footer.length}:${h >>> 0}`;
}

export function isYesReply(text: string): boolean {
  return /^(yes|yes please|yep|yeah|apply|apply it|do it|ok|okay|please do|go ahead|please apply)\b/i.test(text.trim());
}

export function isNoReply(text: string): boolean {
  return /^(no|no thanks|don't|do not|cancel|stop|leave it|not now)\b/i.test(text.trim());
}

export function prefersReducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export function isPhoneEditor(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(max-width: 599px)").matches;
}

export function stripTags(html: string): string {
  return html.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim();
}

/** Compare editor blocks without dropping style, so alignment-only edits count as a change. */
export function blockSignature(html: string): string {
  return html.replace(/ data-sg-n="\d+"/g, "").replace(/\s+/g, " ").trim();
}

export function formattingOnlyChange(before: string, after: string): boolean {
  return stripTags(before) === stripTags(after) && blockSignature(before) !== blockSignature(after);
}

export function waitMs(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}
