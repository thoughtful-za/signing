import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { isStandaloneBoxAwaiting } from "./PreviewPages";

describe("shared preview signature box detection", () => {
  it("recognises the awaiting line of a signature or initials box outside a table", () => {
    expect(isStandaloneBoxAwaiting("Awaiting initials:  ________________________________________")).toBe(true);
    expect(isStandaloneBoxAwaiting("Awaiting signature:  ________________________________________")).toBe(true);
    expect(isStandaloneBoxAwaiting(" Awaiting signature: ______ ")).toBe(true);
  });
  it("does not treat the awaiting line of a mark inside a table cell as a box", () => {
    expect(isStandaloneBoxAwaiting("Awaiting initials")).toBe(false);
    expect(isStandaloneBoxAwaiting("Awaiting signature")).toBe(false);
    expect(isStandaloneBoxAwaiting("Awaiting company")).toBe(false);
    expect(isStandaloneBoxAwaiting("")).toBe(false);
    expect(isStandaloneBoxAwaiting(undefined)).toBe(false);
  });
  it("uses that check when deciding which rectangles are signature boxes", () => {
    const src = readFileSync(new URL("./PreviewPages.tsx", import.meta.url), "utf8");
    expect(src).toContain("isStandaloneBoxAwaiting(t.text))) {");
  });
});
