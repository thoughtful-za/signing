import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import {
  HIGHLIGHT_FIRST,
  formatControlCopy,
  highlightStillActive,
  nodeInsideParts,
  rangeInsideParts,
  savedHighlightIsUsable,
  selectionHasHighlight,
} from "./textSelection";

function fakeNode(contains: Node[] = []): Node {
  const node = {
    contains(other: Node) {
      return other === (node as unknown as Node) || contains.includes(other);
    },
  };
  return node as unknown as Node;
}

describe("template editor text highlight", () => {
  it("treats a collapsed caret as no highlight", () => {
    const part = fakeNode();
    const sel = {
      rangeCount: 1,
      isCollapsed: true,
      getRangeAt: () => ({ commonAncestorContainer: part, collapsed: true }),
    } as unknown as Selection;
    expect(selectionHasHighlight(sel, [part])).toBe(false);
  });

  it("detects highlighted text inside a header, document or footer part", () => {
    const header = fakeNode();
    const body = fakeNode();
    const footer = fakeNode();
    const inside = fakeNode();
    (body as unknown as { contains: (n: Node) => boolean }).contains = (n) => n === body || n === inside;
    const sel = {
      rangeCount: 1,
      isCollapsed: false,
      getRangeAt: () => ({ commonAncestorContainer: inside, collapsed: false }),
    } as unknown as Selection;
    expect(selectionHasHighlight(sel, [header, body, footer])).toBe(true);
    expect(selectionHasHighlight(sel, [header, footer])).toBe(false);
  });

  it("keeps a saved highlight while Style or Format holds the menu open", () => {
    expect(highlightStillActive({ liveHighlight: false, savedUsable: true, holdingMenus: true })).toBe(true);
    expect(highlightStillActive({ liveHighlight: false, savedUsable: true, holdingMenus: false })).toBe(false);
    expect(highlightStillActive({ liveHighlight: true, savedUsable: false, holdingMenus: false })).toBe(true);
  });

  it("gives the short reason on hover and to screen readers", () => {
    expect(HIGHLIGHT_FIRST).toBe("Highlight some text first");
    expect(HIGHLIGHT_FIRST).not.toContain("\u2014");
    expect(formatControlCopy("Bold", true)).toEqual({ title: "Bold", ariaLabel: "Bold" });
    expect(formatControlCopy("Bold", false)).toEqual({
      title: "Highlight some text first",
      ariaLabel: "Bold. Highlight some text first",
    });
  });

  it("rejects a collapsed or detached saved range", () => {
    const part = fakeNode();
    expect(savedHighlightIsUsable(null, [part])).toBe(false);
    expect(
      savedHighlightIsUsable({ collapsed: true, commonAncestorContainer: part } as Range, [part]),
    ).toBe(false);
    expect(nodeInsideParts(part, [part])).toBe(true);
    expect(rangeInsideParts({ commonAncestorContainer: part } as Range, [part])).toBe(true);
  });
});

describe("template editor formatting wiring", () => {
  const editor = readFileSync(join(__dirname, "TemplateEditor.tsx"), "utf8");
  const css = readFileSync(join(__dirname, "TemplateEditor.css"), "utf8");
  const helpHtml = readFileSync(join(__dirname, "..", "..", "..", "site", "help.html"), "utf8");
  const helpMd = readFileSync(join(__dirname, "..", "..", "public", "help.md"), "utf8");

  it("disables the listed formatting controls until text is highlighted", () => {
    expect(editor).toContain("HIGHLIGHT_FIRST");
    expect(editor).toContain("formatToolBtn");
    expect(editor).toContain('formatToolBtn(<b>B</b>, "Bold"');
    expect(editor).toContain('formatToolBtn(<i>I</i>, "Italic"');
    expect(editor).toContain('formatToolBtn(<u>U</u>, "Underline"');
    expect(editor).toContain('formatToolBtn("• List", "Bullet list"');
    expect(editor).toContain('formatToolBtn("1. List", "Numbered list"');
    expect(editor).toContain("aria-disabled={waitForHighlight || undefined}");
    expect(editor).toContain("holdHighlight.current = true");
  });

  it("leaves undo, redo, Add file, Table and Insert block alone", () => {
    expect(editor).toContain('{toolBtn(<span aria-hidden="true">↶</span>, "Undo"');
    expect(editor).toContain('{toolBtn(<span aria-hidden="true">↷</span>, "Redo"');
    expect(editor).toContain("Add file");
    expect(editor).toContain("Insert block");
    expect(editor).toMatch(/aria-expanded=\{tableOpen\}[\s\S]*Table/);
  });

  it("keeps Page break available when Format text tools wait for a highlight", () => {
    expect(editor).toContain("Page break");
    expect(editor).toContain("insertPageBreak");
    expect(editor).toContain("waitForHighlight");
    expect(css).toContain('.sg-tool[aria-disabled="true"]');
    expect(css).toContain(".sg-heading.is-wait");
  });

  it("tells people in both User Guides to highlight text first", () => {
    expect(helpHtml).toContain("Highlight some text first");
    expect(helpMd).toContain("Highlight some text first");
    expect(helpHtml).toContain("Page break");
    expect(helpMd).toContain("Page break");
    expect(helpHtml).not.toContain("\u2014");
    expect(helpMd).not.toContain("\u2014");
  });
});
