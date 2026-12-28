/** A4 page layout for the template editor. Matches backend/internal/pdf millimetre constants. */

export const PAGE_GAP_ATTR = "data-sg-page-gap";

export const A4 = {
  widthMm: 210,
  heightMm: 297,
  marginLeftMm: 18,
  marginRightMm: 18,
  bodyTopMm: 24,
  bodyBottomMm: 26,
  headerRuleMm: 19.5,
  footerRuleMm: 277,
  breakTriggerMm: 271,
  gapPx: 28,
} as const;

export const CSS_PX_PER_MM = 96 / 25.4;

export function mmToPx(mm: number): number {
  return mm * CSS_PX_PER_MM;
}

export function pageBodyHeightPx(headerMm = A4.bodyTopMm, footerMm = A4.bodyBottomMm): number {
  return mmToPx(A4.heightMm - headerMm - footerMm);
}

export function isPageGap(n: Node | null | undefined): boolean {
  return !!n && n.nodeType === 1 && (n as Element).hasAttribute(PAGE_GAP_ATTR);
}

export function isManualPageBreak(el: Element): boolean {
  const style = (el.getAttribute("style") || "").toLowerCase();
  if (style.includes("page-break-before") && style.includes("always")) return true;
  if (style.includes("break-before") && style.includes("page")) return true;
  return false;
}

/** Footer text as the PDF draws it, including the page number. */
export function footerPageLabel(footerPlain: string, pageNo: number, pageCount: number): string {
  const pageLabel = "Page " + pageNo + " of " + pageCount;
  const s = footerPlain.replace(/\s+/g, " ").trim();
  if (!s) return "Signing.co.za  |  " + pageLabel;
  if (s.includes("Page X of Y")) return s.replace(/Page X of Y/g, pageLabel);
  if (s.includes("{nb}")) return s.replace(/\{nb\}/g, String(pageCount)).replace(/Page \d+ of \d+/g, pageLabel);
  if (/Page \d+ of \d+/.test(s)) return s;
  return s + "  |  " + pageLabel;
}

export function footerAddsPageNumber(footerPlain: string): boolean {
  const s = footerPlain.replace(/\s+/g, " ").trim();
  if (!s) return true;
  if (s.includes("Page X of Y") || s.includes("{nb}")) return true;
  if (/Page \d+ of \d+/.test(s)) return false;
  return true;
}

export type MeasuredBlock = {
  top: number;
  height: number;
  breakBefore?: boolean;
};

export type PlannedBreak = {
  /** Insert a gap before this block index. */
  index: number;
  /** Unused body space on the page that is ending, in px. */
  remainPx: number;
};

/**
 * Decide which blocks start a new page. Positions are in continuous body
 * coordinates with no gaps inserted. A block that is taller than one page
 * stays on its page so a later split pass can divide it.
 */
export function planPageBreaks(blocks: MeasuredBlock[], bodyHeight: number): PlannedBreak[] {
  const breaks: PlannedBreak[] = [];
  if (bodyHeight <= 0) return breaks;
  let pageOrigin = 0;
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i];
    const top = b.top;
    const bottom = b.top + Math.max(0, b.height);
    const used = top - pageOrigin;
    const overflow = bottom > pageOrigin + bodyHeight + 0.5;
    const force = Boolean(b.breakBefore) && used > 0.5;
    if ((overflow || force) && used > 0.5) {
      breaks.push({ index: i, remainPx: Math.max(0, bodyHeight - used) });
      pageOrigin = top;
    } else if (overflow && used <= 0.5 && b.height > bodyHeight + 0.5) {
      // Taller than a page: keep it here; the splitter may divide it later.
      pageOrigin = top;
    }
  }
  return breaks;
}

export function pageCountFromBreaks(breakCount: number): number {
  return Math.max(1, breakCount + 1);
}

export function spacerHeightPx(remainPx: number, headerPx: number, footerPx: number, gapPx: number = A4.gapPx): number {
  return Math.max(0, remainPx) + footerPx + gapPx + headerPx;
}

export function deskHeightPx(pageCount: number, pageHeightPx: number, gapPx: number = A4.gapPx): number {
  const n = Math.max(1, pageCount);
  return n * pageHeightPx + (n - 1) * gapPx;
}

export function pageIndexAtY(y: number, pageHeightPx: number, gapPx: number = A4.gapPx): number {
  const stride = pageHeightPx + gapPx;
  if (stride <= 0) return 0;
  return Math.max(0, Math.floor(y / stride));
}
