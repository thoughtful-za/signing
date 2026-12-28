/** Helpers for template-editor formatting that waits for highlighted text. */

export const HIGHLIGHT_FIRST = "Highlight some text first";

export type PartRoot = Node | null | undefined;

export function nodeInsideParts(node: Node | null | undefined, parts: PartRoot[]): boolean {
  if (!node) return false;
  return parts.some((part) => Boolean(part && (part === node || part.contains(node))));
}

export function rangeInsideParts(range: Range | null | undefined, parts: PartRoot[]): boolean {
  if (!range) return false;
  return nodeInsideParts(range.commonAncestorContainer, parts);
}

/** True when the live selection covers text in the header, document or footer. */
export function selectionHasHighlight(sel: Selection | null | undefined, parts: PartRoot[]): boolean {
  if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return false;
  return rangeInsideParts(sel.getRangeAt(0), parts);
}

export function cloneHighlightRange(sel: Selection | null | undefined, parts: PartRoot[]): Range | null {
  if (!selectionHasHighlight(sel, parts) || !sel) return null;
  try {
    return sel.getRangeAt(0).cloneRange();
  } catch {
    return null;
  }
}

export function savedHighlightIsUsable(range: Range | null | undefined, parts: PartRoot[]): boolean {
  if (!range || range.collapsed) return false;
  try {
    return rangeInsideParts(range, parts);
  } catch {
    return false;
  }
}

/**
 * Keep a saved highlight while Style or Format is in use, even if the live
 * selection collapses because a menu took focus.
 */
export function highlightStillActive(opts: {
  liveHighlight: boolean;
  savedUsable: boolean;
  holdingMenus: boolean;
}): boolean {
  if (opts.liveHighlight) return true;
  return opts.holdingMenus && opts.savedUsable;
}

export function formatControlCopy(actionTitle: string, enabled: boolean): { title: string; ariaLabel: string } {
  if (enabled) return { title: actionTitle, ariaLabel: actionTitle };
  return { title: HIGHLIGHT_FIRST, ariaLabel: actionTitle + ". " + HIGHLIGHT_FIRST };
}

export function restoreRange(range: Range | null | undefined): boolean {
  if (!range) return false;
  const sel = typeof document === "undefined" ? null : document.getSelection();
  if (!sel) return false;
  try {
    sel.removeAllRanges();
    sel.addRange(range);
    return true;
  } catch {
    return false;
  }
}

export function textOffsetIn(root: Node, node: Node, offset: number): number {
  const range = document.createRange();
  range.selectNodeContents(root);
  try {
    range.setEnd(node, offset);
  } catch {
    return 0;
  }
  return range.toString().length;
}

export function rangeFromTextOffsets(root: Node, start: number, end: number): Range | null {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  let pos = 0;
  let startNode: Text | null = null;
  let startOff = 0;
  let endNode: Text | null = null;
  let endOff = 0;
  while (walker.nextNode()) {
    const n = walker.currentNode as Text;
    const len = (n.textContent || "").length;
    if (!startNode && (start < pos + len || (start === pos + len && start === end))) {
      startNode = n;
      startOff = Math.max(0, start - pos);
    }
    if (pos + len >= end) {
      endNode = n;
      endOff = Math.max(0, end - pos);
      break;
    }
    pos += len;
  }
  if (!startNode) return null;
  if (!endNode) {
    endNode = startNode;
    endOff = (startNode.textContent || "").length;
  }
  try {
    const range = document.createRange();
    range.setStart(startNode, Math.min(startOff, (startNode.textContent || "").length));
    range.setEnd(endNode, Math.min(endOff, (endNode.textContent || "").length));
    return range;
  } catch {
    return null;
  }
}
