import { describe, expect, it } from "vitest";
import { cleanKeyName, validateKeyName } from "./keyName";

describe("validateKeyName", () => {
  it("trims spaces around the name", () => {
    expect(cleanKeyName("  he3 sync  ")).toBe("he3 sync");
    expect(validateKeyName("  he3 sync  ")).toBeNull();
  });
  it("refuses an empty name and says why", () => {
    expect(validateKeyName("")).toBe("Enter a name for this key.");
    expect(validateKeyName("    ")).toBe("Enter a name for this key.");
  });
  it("refuses line breaks and hidden characters", () => {
    expect(validateKeyName("two\nlines")).toMatch(/hidden characters/);
    expect(validateKeyName("tab\there")).toMatch(/hidden characters/);
  });
  it("allows up to 80 characters and refuses 81", () => {
    expect(validateKeyName("é".repeat(80))).toBeNull();
    expect(validateKeyName("a".repeat(81))).toBe("Use 80 characters or fewer for the key name.");
  });
});
