/** Drag signature and initials blocks freely, anchored to nearby text. */

import { clampBoxToPage, clampPlace, isMarkType } from "../markPlace";

const DRAG_THRESHOLD_PX = 4;

/** Screen pixels to millimetres, undoing the editor page scale. */
export function screenPxToMm(px: number, scale: number): number {
  const s = Number.isFinite(scale) && scale > 0.05 ? scale : 1;
  return (px / s) * (25.4 / 96);
}

export function visualScaleOf(chip: HTMLElement): number {
  const desk = chip.closest(".sg-desk-scale") as HTMLElement | null;
  if (!desk || !desk.offsetWidth) return 1;
  const scale = desk.getBoundingClientRect().width / desk.offsetWidth;
  return Number.isFinite(scale) && scale > 0.05 ? scale : 1;
}

export type DragSession = {
  chip: HTMLElement;
  startX: number;
  startY: number;
  origDx: number;
  origDy: number;
  moved: boolean;
};

export function chipIsMark(chip: HTMLElement, typeOf: (id: string) => string): boolean {
  const id = (chip.getAttribute("data-sg-chip") || "").trim();
  return isMarkType(typeOf(id) || chip.getAttribute("data-sg-type") || "");
}

export function readChipPlace(chip: HTMLElement): { dx: number; dy: number; placed: boolean } {
  return {
    placed: chip.getAttribute("data-placed") === "1",
    dx: Number.parseFloat(chip.getAttribute("data-dx") || "0") || 0,
    dy: Number.parseFloat(chip.getAttribute("data-dy") || "0") || 0,
  };
}


function placeLiftedChip(chip: HTMLElement, dx: number, dy: number) {
  const id = chip.getAttribute("data-sg-lift");
  if (!id) return;
  const sheet = chip.closest(".sg-sheet") as HTMLElement | null;
  if (!sheet) return;
  const anchor = sheet.querySelector<HTMLElement>('.sg-placed-anchor[data-sg-lift="' + id + '"]');
  if (!anchor) return;
  const sheetRect = sheet.getBoundingClientRect();
  const anchorRect = anchor.getBoundingClientRect();
  const scale = sheet.offsetWidth ? sheetRect.width / sheet.offsetWidth : 1;
  const safe = Number.isFinite(scale) && scale > 0.05 ? scale : 1;
  const leftPx = (anchorRect.left - sheetRect.left) / safe - sheet.clientLeft;
  const topPx = (anchorRect.top - sheetRect.top) / safe - sheet.clientTop;
  chip.style.position = "absolute";
  chip.style.left = "calc(" + leftPx.toFixed(2) + "px + " + dx + "mm)";
  chip.style.top = "calc(" + topPx.toFixed(2) + "px + " + dy + "mm)";
}

export function writeChipPlace(chip: HTMLElement, dx: number, dy: number) {
  const x = clampPlace(dx);
  const y = clampPlace(dy);
  chip.classList.add("sg-chip-placed");
  chip.setAttribute("data-placed", "1");
  chip.setAttribute("data-dx", x.toFixed(2));
  chip.setAttribute("data-dy", y.toFixed(2));
  chip.style.position = chip.parentElement?.classList.contains("sg-placed-anchor") || chip.hasAttribute("data-sg-lift") ? "absolute" : "relative";
  chip.style.left = x + "mm";
  chip.style.top = y + "mm";
  chip.style.zIndex = "4";
  placeLiftedChip(chip, x, y);
}

export function pageBoxForChip(chip: HTMLElement): { left: number; top: number; right: number; bottom: number } | null {
  const sheet = chip.closest(".sg-sheet") as HTMLElement | null;
  if (sheet) {
    const r = sheet.getBoundingClientRect();
    return { left: r.left + 8, top: r.top + 8, right: r.right - 8, bottom: r.bottom - 8 };
  }
  const desk = chip.closest(".sg-desk") || chip.ownerDocument;
  const box = chip.getBoundingClientRect();
  const midY = (box.top + box.bottom) / 2;
  const sheets = Array.from(desk.querySelectorAll<HTMLElement>(".sg-sheet"));
  let best: HTMLElement | null = null;
  let bestDist = Infinity;
  for (const s of sheets) {
    const r = s.getBoundingClientRect();
    if (midY >= r.top && midY <= r.bottom) {
      best = s;
      break;
    }
    const dist = midY < r.top ? r.top - midY : midY - r.bottom;
    if (dist < bestDist) {
      bestDist = dist;
      best = s;
    }
  }
  if (!best) return null;
  const r = best.getBoundingClientRect();
  return { left: r.left + 8, top: r.top + 8, right: r.right - 8, bottom: r.bottom - 8 };
}

export function clampChipToPage(chip: HTMLElement, dx: number, dy: number): { dx: number; dy: number } {
  writeChipPlace(chip, dx, dy);
  const page = pageBoxForChip(chip);
  if (!page) return { dx: clampPlace(dx), dy: clampPlace(dy) };
  const box = chip.getBoundingClientRect();
  const next = clampBoxToPage(box.left, box.top, box.width, box.height, page);
  const scale = visualScaleOf(chip);
  const adjX = screenPxToMm(next.x - box.left, scale);
  const adjY = screenPxToMm(next.y - box.top, scale);
  const out = { dx: clampPlace(dx + adjX), dy: clampPlace(dy + adjY) };
  writeChipPlace(chip, out.dx, out.dy);
  return out;
}

export function beginMarkDrag(chip: HTMLElement, clientX: number, clientY: number): DragSession {
  const cur = readChipPlace(chip);
  return { chip, startX: clientX, startY: clientY, origDx: cur.dx, origDy: cur.dy, moved: false };
}

export function moveMarkDrag(session: DragSession, clientX: number, clientY: number): boolean {
  const dist = Math.hypot(clientX - session.startX, clientY - session.startY);
  if (!session.moved && dist < DRAG_THRESHOLD_PX) return false;
  session.moved = true;
  session.chip.setAttribute("data-sg-dragged", "1");
  const scale = visualScaleOf(session.chip);
  const dxMm = screenPxToMm(clientX - session.startX, scale);
  const dyMm = screenPxToMm(clientY - session.startY, scale);
  clampChipToPage(session.chip, session.origDx + dxMm, session.origDy + dyMm);
  return true;
}

/** Keep a placed signature or initials block fully on its page, without changing saved offsets. */
export function clampPlacedMarksInView(root: ParentNode) {
  const chips = Array.from(root.querySelectorAll<HTMLElement>('.sg-chip-placed[data-placed="1"]'));
  for (const chip of chips) {
    const dx = Number.parseFloat(chip.getAttribute("data-dx") || "0") || 0;
    const dy = Number.parseFloat(chip.getAttribute("data-dy") || "0") || 0;
    chip.style.position = chip.parentElement?.classList.contains("sg-placed-anchor") || chip.hasAttribute("data-sg-lift") ? "absolute" : "relative";
    chip.style.left = dx + "mm";
    chip.style.top = dy + "mm";
    placeLiftedChip(chip, dx, dy);
    const page = pageBoxForChip(chip);
    if (!page) continue;
    const box = chip.getBoundingClientRect();
    if (!box.width || !box.height) continue;
    const next = clampBoxToPage(box.left, box.top, box.width, box.height, page);
    const scale = visualScaleOf(chip);
    const adjX = screenPxToMm(next.x - box.left, scale);
    const adjY = screenPxToMm(next.y - box.top, scale);
    if (Math.abs(adjX) < 0.05 && Math.abs(adjY) < 0.05) continue;
    chip.style.left = (dx + adjX) + "mm";
    chip.style.top = (dy + adjY) + "mm";
    placeLiftedChip(chip, dx + adjX, dy + adjY);
  }
}
