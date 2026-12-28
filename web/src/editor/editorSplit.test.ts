import { describe, expect, it } from "vitest";
import { clampSideWidth, EDITOR_SIDE_DEFAULT, EDITOR_SIDE_MIN, EDITOR_MAIN_MIN, EDITOR_SPLIT_HANDLE } from "./editorSplit";

describe("template editor split width", () => {
  it("keeps a remembered width when the window is wide enough", () => {
    expect(clampSideWidth(400, 1200)).toBe(400);
  });

  it("clamps a remembered width when the window is smaller", () => {
    const next = clampSideWidth(520, 700);
    expect(next).toBeLessThanOrEqual(700 - EDITOR_MAIN_MIN - EDITOR_SPLIT_HANDLE);
    expect(next).toBeGreaterThanOrEqual(EDITOR_SIDE_MIN);
  });

  it("does not let either pane shrink below a usable width on a normal desktop", () => {
    expect(clampSideWidth(80, 1100)).toBe(EDITOR_SIDE_MIN);
    expect(clampSideWidth(2000, 1100)).toBe(1100 - EDITOR_MAIN_MIN - EDITOR_SPLIT_HANDLE);
  });

  it("falls back to a usable size when the stored value is not a number", () => {
    expect(clampSideWidth(Number.NaN, 1200)).toBe(EDITOR_SIDE_DEFAULT);
  });
});
