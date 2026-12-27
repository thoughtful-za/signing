import { describe, expect, it } from "vitest";
import { parseSafeStyle, safeColor, safeFontFamily, safeFontSize, safeStyleCss } from "./formatAllow";

describe("template format allowlist", () => {
  it("maps Word fonts and rejects unknown ones", () => {
    expect(safeFontFamily("Arial")).toBe("Liberation Sans");
    expect(safeFontFamily("Times New Roman")).toBe("Liberation Serif");
    expect(safeFontFamily("Comic Sans MS")).toBe("");
  });

  it("bounds sizes and colours", () => {
    expect(safeFontSize("14pt")).toBe("14pt");
    expect(safeFontSize("99px")).toBe("");
    expect(safeColor("#017D47")).toBe("#017d47");
    expect(safeColor("url(https://evil.example)")).toBe("");
  });

  it("keeps safe styles and drops unsafe ones", () => {
    const css = safeStyleCss(parseSafeStyle("font-family: Arial; font-size: 14pt; color: #112034; background: url(https://evil.example/x)", true));
    expect(css).toContain("Liberation Sans");
    expect(css).toContain("14pt");
    expect(css).not.toContain("evil.example");
    expect(safeStyleCss(parseSafeStyle("color: red; font-size: 12pt", false))).toContain("color: #b91c1c");
  });
});
