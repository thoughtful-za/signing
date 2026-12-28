import { describe, expect, it } from "vitest";
import {
  A4,
  deskHeightPx,
  footerAddsPageNumber,
  footerPageLabel,
  mmToPx,
  pageBodyHeightPx,
  pageCountFromBreaks,
  pageIndexAtY,
  planPageBreaks,
  spacerHeightPx,
} from "./pageLayout";

describe("A4 editor geometry", () => {
  it("matches the PDF page size and margins", () => {
    expect(A4.widthMm).toBe(210);
    expect(A4.heightMm).toBe(297);
    expect(A4.marginLeftMm).toBe(18);
    expect(A4.bodyTopMm).toBe(24);
    expect(A4.breakTriggerMm).toBe(271);
    expect(pageBodyHeightPx()).toBeCloseTo(mmToPx(247), 5);
  });
});

describe("planPageBreaks", () => {
  it("keeps a short document on one page", () => {
    expect(planPageBreaks([{ top: 0, height: 40 }, { top: 40, height: 40 }], 200)).toEqual([]);
  });

  it("starts a new page when the next block does not fit", () => {
    const breaks = planPageBreaks(
      [
        { top: 0, height: 120 },
        { top: 120, height: 120 },
        { top: 240, height: 40 },
      ],
      200,
    );
    expect(breaks).toEqual([{ index: 1, remainPx: 80 }]);
    expect(pageCountFromBreaks(breaks.length)).toBe(2);
  });

  it("honours a manual page break even when there is room", () => {
    const breaks = planPageBreaks(
      [
        { top: 0, height: 40 },
        { top: 40, height: 20, breakBefore: true },
        { top: 60, height: 20 },
      ],
      200,
    );
    expect(breaks).toEqual([{ index: 1, remainPx: 160 }]);
  });

  it("does not break before the first block", () => {
    expect(planPageBreaks([{ top: 0, height: 20, breakBefore: true }], 200)).toEqual([]);
  });
});

describe("page chrome", () => {
  it("fills the rest of the page, the footer, the gap and the next header", () => {
    expect(spacerHeightPx(80, 90, 98, 28)).toBe(80 + 98 + 28 + 90);
  });

  it("stacks pages with a gap between them", () => {
    expect(deskHeightPx(3, 1000, 28)).toBe(3 * 1000 + 2 * 28);
    expect(pageIndexAtY(0, 1000, 28)).toBe(0);
    expect(pageIndexAtY(1028, 1000, 28)).toBe(1);
  });
});

describe("footer page numbers", () => {
  it("adds a page number the same way the PDF does", () => {
    expect(footerPageLabel("", 1, 3)).toBe("Signing.co.za  |  Page 1 of 3");
    expect(footerPageLabel("Confidential. Page X of Y", 2, 4)).toBe("Confidential. Page 2 of 4");
    expect(footerPageLabel("Made Up Co", 2, 4)).toBe("Made Up Co  |  Page 2 of 4");
    expect(footerAddsPageNumber("Made Up Co")).toBe(true);
    expect(footerAddsPageNumber("Page 1 of 2")).toBe(false);
  });
});
