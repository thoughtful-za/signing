/** Display-only pagination for the template editor. Gaps never reach saved HTML. */

import {
  A4,
  PAGE_GAP_ATTR,
  isManualPageBreak,
  isPageGap,
  mmToPx,
  planPageBreaks,
  spacerHeightPx,
  type MeasuredBlock,
} from "./pageLayout";

const SKIP_TAGS = new Set(["script", "style"]);

export function clearPageGaps(root: ParentNode) {
  root.querySelectorAll("[" + PAGE_GAP_ATTR + "]").forEach((n) => n.remove());
}

function makeGap(doc: Document, heightPx: number, tag: "div" | "tr" | "span" | "li"): HTMLElement {
  const el = doc.createElement(tag);
  el.setAttribute(PAGE_GAP_ATTR, "1");
  el.setAttribute("contenteditable", "false");
  el.setAttribute("aria-hidden", "true");
  el.className = "sg-page-gap";
  if (tag === "tr") {
    const td = doc.createElement("td");
    td.colSpan = 99;
    td.className = "sg-page-gap-cell";
    td.style.height = heightPx + "px";
    el.appendChild(td);
  } else {
    (el as HTMLElement).style.height = heightPx + "px";
  }
  return el;
}

function contentKids(el: HTMLElement): HTMLElement[] {
  return Array.from(el.children).filter((c) => !isPageGap(c) && !SKIP_TAGS.has(c.localName)) as HTMLElement[];
}

function measureBlocks(body: HTMLElement): { els: HTMLElement[]; blocks: MeasuredBlock[] } {
  const origin = body.getBoundingClientRect().top;
  const els = contentKids(body);
  const blocks = els.map((el) => {
    const r = el.getBoundingClientRect();
    return {
      top: r.top - origin,
      height: r.height,
      breakBefore: isManualPageBreak(el),
    };
  });
  return { els, blocks };
}

function insertGapBefore(el: HTMLElement, heightPx: number) {
  const parent = el.parentElement;
  if (!parent) return;
  const tag = el.localName === "tr" ? "tr" : el.localName === "li" ? "li" : "div";
  const gap = makeGap(el.ownerDocument, heightPx, tag);
  parent.insertBefore(gap, el);
}

function splitTable(table: HTMLElement, body: HTMLElement, bodyHeight: number, headerPx: number, footerPx: number): boolean {
  const rows = Array.from(table.querySelectorAll(":scope > tbody > tr, :scope > tr, :scope > thead > tr")) as HTMLElement[];
  if (rows.length < 2) return false;
  const origin = body.getBoundingClientRect().top;
  let pageOrigin = 0;
  // Find the page this table starts on from its current top, after earlier gaps.
  const tableTop = table.getBoundingClientRect().top - origin;
  // Reconstruct page origin from existing gaps above the table.
  const gaps = Array.from(body.querySelectorAll("[" + PAGE_GAP_ATTR + "]")) as HTMLElement[];
  let consumed = 0;
  for (const g of gaps) {
    const gt = g.getBoundingClientRect().top - origin;
    if (gt < tableTop) consumed += g.getBoundingClientRect().height;
  }
  pageOrigin = Math.floor((tableTop - consumed) / bodyHeight) * bodyHeight;
  let split = false;
  for (const row of rows) {
    if (isPageGap(row)) continue;
    const r = row.getBoundingClientRect();
    const top = r.top - origin;
    const bottom = r.bottom - origin;
    const visualTop = top; // already includes earlier gaps
    void visualTop;
    const pageStart = pageOrigin;
    if (bottom > pageStart + bodyHeight + 1 && top - pageStart > 1) {
      const remain = Math.max(0, pageStart + bodyHeight - top);
      const gap = makeGap(row.ownerDocument, spacerHeightPx(remain, headerPx, footerPx), "tr");
      row.parentElement?.insertBefore(gap, row);
      split = true;
      pageOrigin += bodyHeight;
    }
  }
  return split;
}

function splitTallBlock(block: HTMLElement, body: HTMLElement, bodyHeight: number, headerPx: number, footerPx: number) {
  if (block.localName === "table" || block.localName === "ul" || block.localName === "ol") return;
  const origin = body.getBoundingClientRect().top;
  const rect = block.getBoundingClientRect();
  if (rect.height <= bodyHeight + 1) return;
  // Find the first line that would cross the current page body.
  const pageTop = origin + Math.floor((rect.top - origin) / (bodyHeight + headerPx + footerPx + A4.gapPx)) * (bodyHeight + headerPx + footerPx + A4.gapPx);
  const limit = pageTop + bodyHeight;
  const walker = block.ownerDocument.createTreeWalker(block, NodeFilter.SHOW_TEXT);
  let node: Node | null;
  while ((node = walker.nextNode())) {
    const text = node as Text;
    if (!text.textContent) continue;
    const range = block.ownerDocument.createRange();
    range.selectNodeContents(text);
    const rects = Array.from(range.getClientRects());
    const hit = rects.find((ln) => ln.bottom > limit + 1 && ln.top < limit);
    if (!hit) continue;
    // Place a block spacer at the start of the overflowing line.
    const gap = makeGap(block.ownerDocument, spacerHeightPx(Math.max(0, limit - hit.top), headerPx, footerPx), "span");
    gap.style.display = "block";
    const at = block.ownerDocument.createRange();
    at.setStart(text, 0);
    at.collapse(true);
    // Insert before the text node so the overflowing line moves down.
    text.parentNode?.insertBefore(gap, text);
    return;
  }
}

export type PaginateResult = { pageCount: number };

export function paginateBody(
  body: HTMLElement,
  opts: { headerPx: number; footerPx: number; bodyHeightPx: number; phone?: boolean },
): PaginateResult {
  const sel = body.ownerDocument.getSelection();
  const saved =
    sel && sel.rangeCount > 0 && body.contains(sel.getRangeAt(0).commonAncestorContainer)
      ? sel.getRangeAt(0).cloneRange()
      : null;

  clearPageGaps(body);

  const headerPx = opts.headerPx;
  const footerPx = opts.footerPx;
  const bodyHeight = Math.max(80, opts.bodyHeightPx);

  const applyBreaks = () => {
    const { els, blocks } = measureBlocks(body);
    const planned = planPageBreaks(blocks, bodyHeight);
    for (let i = planned.length - 1; i >= 0; i--) {
      const br = planned[i];
      const el = els[br.index];
      if (!el) continue;
      insertGapBefore(el, spacerHeightPx(br.remainPx, headerPx, footerPx));
    }
    return planned.length + 1;
  };

  let pages = applyBreaks();

  // Split tables that still overflow a page, then lists.
  for (const table of Array.from(body.querySelectorAll(":scope > table")) as HTMLElement[]) {
    splitTable(table, body, bodyHeight, headerPx, footerPx);
  }
  for (const list of Array.from(body.querySelectorAll(":scope > ul, :scope > ol")) as HTMLElement[]) {
    const items = contentKids(list);
    const origin = body.getBoundingClientRect().top;
    const blocks: MeasuredBlock[] = items.map((el) => {
      const r = el.getBoundingClientRect();
      return { top: r.top - origin, height: r.height };
    });
    // List items are measured in desk coordinates that already include gaps
    // above the list. Convert to a local origin at the first item.
    if (blocks.length) {
      const base = blocks[0].top;
      const local = blocks.map((b) => ({ ...b, top: b.top - base }));
      const planned = planPageBreaks(local, bodyHeight);
      for (let i = planned.length - 1; i >= 0; i--) {
        const item = items[planned[i].index];
        if (item) insertGapBefore(item, spacerHeightPx(planned[i].remainPx, headerPx, footerPx));
      }
    }
  }

  // Split a paragraph that is taller than one page.
  for (const block of contentKids(body)) {
    splitTallBlock(block, body, bodyHeight, headerPx, footerPx);
  }

  const gaps = body.querySelectorAll("[" + PAGE_GAP_ATTR + "]").length;
  pages = Math.max(1, gaps + 1);

  if (saved && sel) {
    try {
      sel.removeAllRanges();
      sel.addRange(saved);
    } catch {
      // The saved range can disappear if a gap landed on it.
    }
  }
  return { pageCount: Math.min(Math.max(1, pages), 80) };
}

export function stripPageGapsFromHtml(html: string): string {
  return html.replace(/<(div|tr|span)[^>]*data-sg-page-gap[^>]*>[\s\S]*?<\/\1>/gi, "");
}

export function bodyContentHeightPx(phone: boolean, pageWidthPx: number): number {
  if (phone) {
    const h = Math.max(420, Math.round(pageWidthPx * 1.35));
    return Math.max(240, h - 72 - 64);
  }
  return pageBodyHeightPxSafe();
}

function pageBodyHeightPxSafe(): number {
  return mmToPx(A4.heightMm - A4.bodyTopMm - A4.bodyBottomMm);
}
