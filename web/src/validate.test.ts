import { describe, expect, it } from "vitest";
import { normalizePhone, validateFullName, validateTitle } from "./validate";

describe("phone", () => {
  it("strips a leading zero for South Africa", () => {
    expect(normalizePhone("+27", "071 777 2233")).toBe("+27717772233");
  });
});

describe("name and title", () => {
  it("rejects junk names", () => {
    expect(validateFullName("Erc 9922")).toBeTruthy();
    expect(validateFullName("Thandi Mokoena")).toBeNull();
  });
  it("collapses title spaces", () => {
    expect(validateTitle("HR Manager")).toBeNull();
    expect(validateTitle("HR 2")).toBeTruthy();
  });
});
