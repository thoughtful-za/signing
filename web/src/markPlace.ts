/** Shared sizes and free placement for signature and initials blocks. */

export const MARK_SIZES = {
  signature: { wMm: 72, hMm: 28 },
  initials: { wMm: 40, hMm: 18 },
} as const;

export const CSS_PX_PER_MM = 96 / 25.4;

export type MarkPlace = {
  placed: boolean;
  dx: number;
  dy: number;
};

export function isMarkType(type: string | undefined): boolean {
  return type === "signature" || type === "initials";
}

export function isSignerIdentityField(field: { type?: string; party?: string }): boolean {
  const party = (field.party || "").toLowerCase();
  if (party !== "company") return false;
  return field.type === "fullname" || field.type === "signername" || field.type === "signertitle";
}

export function signerIdentityPlaceholder(field: { type?: string }): string {
  return field.type === "signertitle" ? "Signer's title" : "Signer's name";
}

export function markSizeMm(type: string): { wMm: number; hMm: number } {
  if (type === "initials") return MARK_SIZES.initials;
  return MARK_SIZES.signature;
}

export function markSizePx(type: string): { w: number; h: number } {
  const s = markSizeMm(type);
  return { w: Math.round(s.wMm * CSS_PX_PER_MM), h: Math.round(s.hMm * CSS_PX_PER_MM) };
}

export function clampPlace(n: number): number {
  if (!Number.isFinite(n)) return 0;
  const v = Math.round(n * 100) / 100;
  if (v > 200) return 200;
  if (v < -200) return -200;
  return v;
}

export function parsePlaceAttrs(el: Element | null | undefined): MarkPlace {
  if (!el) return { placed: false, dx: 0, dy: 0 };
  const placed = el.getAttribute("data-placed") === "1" || el.getAttribute("data-placed") === "true";
  if (!placed) return { placed: false, dx: 0, dy: 0 };
  return {
    placed: true,
    dx: clampPlace(Number.parseFloat(el.getAttribute("data-dx") || "0")),
    dy: clampPlace(Number.parseFloat(el.getAttribute("data-dy") || "0")),
  };
}

export function placedTokenHtml(id: string, place: MarkPlace): string {
  if (!place.placed) return "{{" + id + "}}";
  return (
    '<span data-field="' +
    id +
    '" data-placed="1" data-dx="' +
    clampPlace(place.dx).toFixed(2) +
    '" data-dy="' +
    clampPlace(place.dy).toFixed(2) +
    '">{{' +
    id +
    "}}</span>"
  );
}

const TOKEN_RE = /\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}|\[\[\s*([A-Za-z0-9_.-]+)\s*\]\]/g;
const PLACE_SPAN_RE =
  /<(span|div)\b([^>]*\bdata-field(?:-id)?=["']([A-Za-z0-9_.:-]+)["'][^>]*)>([\s\S]*?)<\/\1>/gi;

export function placementFromHtml(html: string, fieldId: string): MarkPlace {
  if (!html || !fieldId) return { placed: false, dx: 0, dy: 0 };
  PLACE_SPAN_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = PLACE_SPAN_RE.exec(html))) {
    if (m[3] !== fieldId) continue;
    const attrs = m[2] || "";
    if (!/\bdata-placed\s*=\s*["']?(?:1|true)/i.test(attrs)) continue;
    const dx = /data-dx\s*=\s*["']?(-?[\d.]+)/i.exec(attrs);
    const dy = /data-dy\s*=\s*["']?(-?[\d.]+)/i.exec(attrs);
    return {
      placed: true,
      dx: clampPlace(dx ? Number.parseFloat(dx[1]) : 0),
      dy: clampPlace(dy ? Number.parseFloat(dy[1]) : 0),
    };
  }
  return { placed: false, dx: 0, dy: 0 };
}

export function htmlHasField(html: string, fieldId: string): boolean {
  if (!html || !fieldId) return false;
  const esc = fieldId.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  if (new RegExp("\\{\\{\\s*" + esc + "\\s*\\}\\}|\\[\\[\\s*" + esc + "\\s*\\]\\]").test(html)) return true;
  return new RegExp("data-field(?:-id)?\\s*=\\s*[\"']" + esc + "[\"']").test(html);
}

export function applyPlacementToFields<T extends { id: string; type?: string; placed?: boolean; placeDx?: number; placeDy?: number }>(
  fields: T[],
  htmlParts: string[],
): T[] {
  const html = htmlParts.join("\n");
  return fields.map((f) => {
    const next = { ...f };
    if (f.type && !isMarkType(f.type)) {
      delete next.placed;
      delete next.placeDx;
      delete next.placeDy;
      return next;
    }
    const p = placementFromHtml(html, f.id);
    if (!p.placed) {
      delete next.placed;
      delete next.placeDx;
      delete next.placeDy;
      return next;
    }
    return { ...next, placed: true, placeDx: p.dx, placeDy: p.dy };
  });
}

export function wrapPlacedTokens(html: string, fields: Array<{ id: string; type?: string; placed?: boolean; placeDx?: number; placeDy?: number }>): string {
  let out = html || "";
  for (const f of fields) {
    if (f.type && !isMarkType(f.type)) continue;
    if (!f.placed) continue;
    if (placementFromHtml(out, f.id).placed) continue;
    const token = "{{" + f.id + "}}";
    if (!out.includes(token) && !out.includes("[[" + f.id + "]]")) continue;
    const wrapped = placedTokenHtml(f.id, { placed: true, dx: f.placeDx || 0, dy: f.placeDy || 0 });
    out = out.split(token).join(wrapped);
    out = out.split("[[" + f.id + "]]").join(wrapped);
  }
  return out;
}

export function clampBoxToPage(
  x: number,
  y: number,
  w: number,
  h: number,
  page: { left: number; top: number; right: number; bottom: number },
): { x: number; y: number } {
  const maxX = Math.max(page.left, page.right - w);
  const maxY = Math.max(page.top, page.bottom - h);
  return {
    x: Math.min(maxX, Math.max(page.left, x)),
    y: Math.min(maxY, Math.max(page.top, y)),
  };
}

void TOKEN_RE;
