import { describe, expect, it } from "vitest";
import { hintDuration } from "./Hint";

describe("hint duration", () => {
  it("gives short hints six seconds and fixed help eight seconds", () => {
    expect(hintDuration("Template saved.")).toBe(6000);
    expect(hintDuration("Click a page and type.", true)).toBe(8000);
  });
  it("keeps long hints visible for longer", () => {
    const text = Array.from({ length: 120 }, () => "word").join(" ");
    expect(hintDuration(text)).toBe(10000);
    expect(hintDuration(text, true)).toBe(10000);
  });
});
