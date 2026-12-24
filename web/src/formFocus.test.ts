import { describe, expect, it } from "vitest";
import { cleanOTP } from "./formFocus";

describe("cleanOTP", () => {
  it("accepts a pasted code with spaces, dashes or surrounding text", () => {
    expect(cleanOTP("123 456")).toBe("123456");
    expect(cleanOTP("123-456")).toBe("123456");
    expect(cleanOTP(" 596 238 ")).toBe("596238");
    expect(cleanOTP("code: 596238")).toBe("596238");
  });

  it("keeps leading zeros and caps at 6 digits", () => {
    expect(cleanOTP("012345")).toBe("012345");
    expect(cleanOTP("1234567")).toBe("123456");
  });
});
