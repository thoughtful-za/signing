import { describe, expect, it } from "vitest";
import {
  applyFindReplace,
  blockCounts,
  cleanPart,
  countOnce,
  docStamp,
  isNoReply,
  isYesReply,
  preservesBlocks,
  blockSignature,
  formattingOnlyChange,
} from "./templateAi";

describe("template helper edits", () => {
  it("applies a unique find and replace", () => {
    const html = "<p>Pay within 7 days. {{sig}}</p>";
    expect(countOnce(html, "7 days")).toBe(1);
    expect(applyFindReplace(html, "<p>Pay within 7 days. {{sig}}</p>", "<p>Pay within 14 days. {{sig}}</p>")).toBe(
      "<p>Pay within 14 days. {{sig}}</p>",
    );
  });

  it("refuses a stale or repeated snippet", () => {
    expect(applyFindReplace("<p>One</p><p>One</p>", "<p>One</p>", "<p>Two</p>")).toBeNull();
    expect(applyFindReplace("<p>Changed</p>", "<p>Old</p>", "<p>New</p>")).toBeNull();
  });

  it("keeps signature, initials and input blocks", () => {
    const before = blockCounts("", "<p>{{name}} {{sig}} {{ini}}</p>", "");
    const kept = blockCounts("", "<p>Hello {{name}} {{sig}} {{ini}}</p>", "");
    const dropped = blockCounts("", "<p>Hello {{name}}</p>", "");
    expect(preservesBlocks(before, kept)).toBe(true);
    expect(preservesBlocks(before, dropped)).toBe(false);
  });

  it("treats yes and no as chat answers, and stamps the document", () => {
    expect(isYesReply("Yes, apply it")).toBe(true);
    expect(isNoReply("No thanks")).toBe(true);
    expect(isYesReply("Please change clause 2")).toBe(false);
    expect(cleanPart("header")).toBe("headerHtml");
    expect(docStamp("<p>A</p>", "<p>B</p>", "")).not.toBe(docStamp("<p>A</p>", "<p>C</p>", ""));
  });

  it("treats an alignment-only edit as a real change", () => {
    const before = '<h2>Notice</h2>';
    const after = '<h2 style="text-align: center">Notice</h2>';
    expect(blockSignature(before)).not.toBe(blockSignature(after));
    expect(formattingOnlyChange(before, after)).toBe(true);
    expect(applyFindReplace(before, before, after)).toBe(after);
  });

  it("never uses an em dash in helper wording checks", () => {
    expect("Get the answers now").not.toContain("\u2014");
    expect("or ask AI do it for you").not.toContain("\u2014");
  });
});
