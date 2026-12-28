import { useLayoutEffect, type RefObject } from "react";

const SLOT_SELECTOR = '.sp-portal-slot[data-placed="1"], .cs-placed-slot[data-placed="1"]';
const EDGE_GAP_PX = 6;

function visibleBox(slot: HTMLElement): DOMRect | null {
  const child = slot.firstElementChild as HTMLElement | null;
  const target = child && child.getBoundingClientRect().width > 0 ? child : slot;
  const r = target.getBoundingClientRect();
  return r.width > 0 && r.height > 0 ? r : null;
}

/**
 * Keep floating signature and initials blocks inside the white paper.
 * Blocks that would cross the left or right edge are moved back in, and the
 * paper's bottom padding grows so a block near the end stays on the paper.
 */
export function fitFloatingBlocks(paper: HTMLElement) {
  const slots = Array.from(paper.querySelectorAll<HTMLElement>(SLOT_SELECTOR));
  paper.style.paddingBottom = "";
  for (const slot of slots) {
    const base = slot.getAttribute("data-fit-left");
    const applied = slot.getAttribute("data-fit-applied");
    // Only undo our own shift; a new saved offset written by React wins.
    if (base !== null && applied !== null && slot.style.left === applied) slot.style.left = base;
    slot.removeAttribute("data-fit-left");
    slot.removeAttribute("data-fit-applied");
  }
  if (!slots.length) return;
  const cs = getComputedStyle(paper);
  const pr = paper.getBoundingClientRect();
  const scale = paper.offsetWidth ? pr.width / paper.offsetWidth : 1;
  const safe = Number.isFinite(scale) && scale > 0.05 ? scale : 1;
  const innerLeft = pr.left + (parseFloat(cs.borderLeftWidth) || 0) * safe + EDGE_GAP_PX;
  const innerRight = pr.right - (parseFloat(cs.borderRightWidth) || 0) * safe - EDGE_GAP_PX;
  for (const slot of slots) {
    if (getComputedStyle(slot).position === "static") continue;
    const box = visibleBox(slot);
    if (!box) continue;
    let shift = 0;
    if (box.right > innerRight) shift = innerRight - box.right;
    if (box.left + shift < innerLeft) shift = innerLeft - box.left;
    if (Math.abs(shift) < 0.5) continue;
    if (!slot.hasAttribute("data-fit-left")) slot.setAttribute("data-fit-left", slot.style.left || "0mm");
    const cur = parseFloat(getComputedStyle(slot).left) || 0;
    slot.style.left = (cur + shift / safe).toFixed(2) + "px";
    slot.setAttribute("data-fit-applied", slot.style.left);
  }
  const pr2 = paper.getBoundingClientRect();
  const limit = pr2.bottom - (parseFloat(cs.borderBottomWidth) || 0) * safe - EDGE_GAP_PX;
  let over = 0;
  for (const slot of slots) {
    const box = visibleBox(slot);
    if (!box) continue;
    over = Math.max(over, box.bottom - limit);
  }
  if (over > 0.5) {
    const basePad = parseFloat(cs.paddingBottom) || 0;
    paper.style.paddingBottom = (basePad + over / safe + 2).toFixed(1) + "px";
  }
}

export function useFitFloatingBlocks(ref: RefObject<HTMLElement | null>, deps: unknown[]) {
  useLayoutEffect(() => {
    const paper = ref.current;
    if (!paper) return;
    let frame = 0;
    const run = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => fitFloatingBlocks(paper));
    };
    fitFloatingBlocks(paper);
    run();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(run) : null;
    ro?.observe(paper);
    const mo = new MutationObserver(run);
    mo.observe(paper, { childList: true, subtree: true, attributes: true, attributeFilter: ["class", "src"] });
    window.addEventListener("resize", run);
    return () => {
      cancelAnimationFrame(frame);
      ro?.disconnect();
      mo.disconnect();
      window.removeEventListener("resize", run);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
}
