import type { Field } from "../types";

export type TemplateSnapshotLike = {
  name: string;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  fields: Field[];
  clientCount?: number;
  clientRoles?: string[];
};

export type DiffLine = {
  kind: "added" | "removed" | "changed" | "same";
  before?: string;
  after?: string;
};

export type TemplateChangeSummary = {
  recommendedKind: "major" | "minor";
  reason: string;
  bullets: string[];
  lines: DiffLine[];
  addedFields: string[];
  removedFields: string[];
  partiesChanged: boolean;
  sectionsChanged: boolean;
  wordingChanged: boolean;
};

function stripTags(html: string): string {
  return html
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<\/(p|div|li|h[1-6]|tr|blockquote)>/gi, "\n")
    .replace(/<[^>]+>/g, " ")
    .replace(/&nbsp;/gi, " ")
    .replace(/&amp;/gi, "&")
    .replace(/&lt;/gi, "<")
    .replace(/&gt;/gi, ">")
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'")
    .replace(/[ \t]+/g, " ")
    .trim();
}

export function extractParagraphs(html: string): string[] {
  const plain = stripTags(html);
  if (!plain) return [];
  return plain
    .split(/\n+/)
    .map((s) => s.replace(/\s+/g, " ").trim())
    .filter(Boolean);
}

function isHeadingHtml(html: string): string[] {
  const out: string[] = [];
  const re = /<h[1-6][^>]*>([\s\S]*?)<\/h[1-6]>/gi;
  let m: RegExpExecArray | null;
  while ((m = re.exec(html))) {
    const txt = stripTags(m[1]);
    if (txt) out.push(txt);
  }
  return out;
}

export function nextVersionLabel(major: number, minor: number, kind: "major" | "minor"): string {
  const safeMajor = major >= 1 ? major : 1;
  const safeMinor = minor >= 0 ? minor : 0;
  return kind === "major" ? `v${safeMajor + 1}.0` : `v${safeMajor}.${safeMinor + 1}`;
}

export function summarizeTemplateChanges(
  prev: TemplateSnapshotLike | null | undefined,
  curr: TemplateSnapshotLike
): TemplateChangeSummary {
  if (!prev) {
    return {
      recommendedKind: "minor",
      reason: "Initial saved state",
      bullets: ["Current template content"],
      lines: extractParagraphs(curr.bodyHtml).slice(0, 6).map((t) => ({ kind: "same", after: t })),
      addedFields: [],
      removedFields: [],
      partiesChanged: false,
      sectionsChanged: false,
      wordingChanged: false,
    };
  }

  const prevIds = new Map(prev.fields.map((f) => [f.id, f]));
  const currIds = new Map(curr.fields.map((f) => [f.id, f]));
  const addedFields: string[] = [];
  const removedFields: string[] = [];
  for (const f of curr.fields) {
    if (!prevIds.has(f.id)) addedFields.push(f.label || f.id);
  }
  for (const f of prev.fields) {
    if (!currIds.has(f.id)) removedFields.push(f.label || f.id);
  }

  const prevClients = prev.clientCount || 1;
  const currClients = curr.clientCount || 1;
  const prevRoles = (prev.clientRoles || []).join("|");
  const currRoles = (curr.clientRoles || []).join("|");
  const partiesChanged = prevClients !== currClients || prevRoles !== currRoles;

  const prevHeadings = isHeadingHtml(prev.bodyHtml);
  const currHeadings = isHeadingHtml(curr.bodyHtml);
  const headingsChanged = prevHeadings.length !== currHeadings.length;

  const prevParas = extractParagraphs(`${prev.headerHtml}\n${prev.bodyHtml}\n${prev.footerHtml}`);
  const currParas = extractParagraphs(`${curr.headerHtml}\n${curr.bodyHtml}\n${curr.footerHtml}`);

  const lines: DiffLine[] = [];
  const prevSet = new Set(prevParas);
  const currSet = new Set(currParas);
  let i = 0;
  let j = 0;
  let addedCount = 0;
  let removedCount = 0;
  let changedCount = 0;

  while (i < prevParas.length || j < currParas.length) {
    const a = prevParas[i];
    const b = currParas[j];
    if (a === b) {
      lines.push({ kind: "same", before: a, after: b });
      i++;
      j++;
    } else if (a !== undefined && b !== undefined && !currSet.has(a) && !prevSet.has(b)) {
      lines.push({ kind: "changed", before: a, after: b });
      changedCount++;
      i++;
      j++;
    } else if (a !== undefined && !currSet.has(a)) {
      lines.push({ kind: "removed", before: a });
      removedCount++;
      i++;
    } else if (b !== undefined && !prevSet.has(b)) {
      lines.push({ kind: "added", after: b });
      addedCount++;
      j++;
    } else {
      if (a !== undefined) {
        lines.push({ kind: "removed", before: a });
        removedCount++;
        i++;
      }
      if (b !== undefined) {
        lines.push({ kind: "added", after: b });
        addedCount++;
        j++;
      }
    }
  }

  const sectionsChanged = headingsChanged || addedCount >= 2 || removedCount >= 2;
  const wordingChanged = changedCount > 0 || addedCount > 0 || removedCount > 0 || prev.name !== curr.name;

  const bullets: string[] = [];
  if (prev.name !== curr.name) bullets.push(`Renamed from "${prev.name}" to "${curr.name}"`);
  if (addedFields.length) bullets.push(`Added ${addedFields.length} block${addedFields.length === 1 ? "" : "s"}: ${addedFields.slice(0, 3).join(", ")}`);
  if (removedFields.length) bullets.push(`Removed ${removedFields.length} block${removedFields.length === 1 ? "" : "s"}: ${removedFields.slice(0, 3).join(", ")}`);
  if (partiesChanged) bullets.push(`Signing parties changed (${prevClients} to ${currClients} client${currClients === 1 ? "" : "s"})`);
  if (changedCount > 0) bullets.push(`${changedCount} paragraph${changedCount === 1 ? "" : "s"} reworded`);
  if (addedCount > 0) bullets.push(`${addedCount} paragraph${addedCount === 1 ? "" : "s"} added`);
  if (removedCount > 0) bullets.push(`${removedCount} paragraph${removedCount === 1 ? "" : "s"} removed`);
  if (bullets.length === 0) bullets.push("No text or block changes since the last saved version");

  const isMajor = addedFields.length > 0 || removedFields.length > 0 || partiesChanged || sectionsChanged;
  const reason = isMajor
    ? "Major suggested because blocks, parties, or sections changed."
    : "Minor suggested because only wording changed.";

  return {
    recommendedKind: isMajor ? "major" : "minor",
    reason,
    bullets,
    lines,
    addedFields,
    removedFields,
    partiesChanged,
    sectionsChanged,
    wordingChanged,
  };
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/**
 * Replaces the first occurrence of a quoted string inside HTML text nodes.
 * Returns { html, replaced } so the caller knows whether the wording was found.
 */
export function applySuggestionToHtml(html: string, quote: string, replacement: string): { html: string; replaced: boolean } {
  const cleanQuote = quote.replace(/\u00a0/g, " ").replace(/\s+/g, " ").trim();
  if (!cleanQuote) return { html, replaced: false };

  // Fast path: direct escaped match inside HTML
  const escapedQuote = escapeHtml(cleanQuote);
  const escapedRep = escapeHtml(replacement.trim());
  if (html.includes(escapedQuote)) {
    return { html: html.replace(escapedQuote, escapedRep), replaced: true };
  }
  if (html.includes(cleanQuote)) {
    return { html: html.replace(cleanQuote, escapedRep), replaced: true };
  }

  // DOM-based text-node match when formatting tags or whitespace differ
  if (typeof document !== "undefined") {
    const wrap = document.createElement("div");
    wrap.innerHTML = html;
    const walker = document.createTreeWalker(wrap, NodeFilter.SHOW_TEXT);
    const nodes: Text[] = [];
    let cur = walker.nextNode();
    while (cur) {
      nodes.push(cur as Text);
      cur = walker.nextNode();
    }
    for (const node of nodes) {
      const val = node.nodeValue || "";
      const norm = val.replace(/\u00a0/g, " ");
      const idx = norm.indexOf(cleanQuote);
      if (idx !== -1) {
        node.nodeValue = val.slice(0, idx) + replacement.trim() + val.slice(idx + cleanQuote.length);
        return { html: wrap.innerHTML, replaced: true };
      }
    }
    // Cross-node fallback inside a single block element
    const blocks = Array.from(wrap.querySelectorAll("p, li, div, td, th, h1, h2, h3, h4, h5, h6, blockquote"));
    for (const blk of blocks) {
      const txt = (blk.textContent || "").replace(/\u00a0/g, " ").replace(/\s+/g, " ").trim();
      if (txt.includes(cleanQuote)) {
        const nextText = txt.replace(cleanQuote, replacement.trim());
        blk.textContent = nextText;
        return { html: wrap.innerHTML, replaced: true };
      }
    }
  }
  return { html, replaced: false };
}

export function formatShortDateTime(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(undefined, {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}
