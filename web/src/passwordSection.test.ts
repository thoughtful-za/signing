import { describe, expect, it } from "vitest";
import { isOtherPerson2FA } from "./api";
import { passwordRuleError, PASSWORD_MIN_LENGTH } from "./components/PasswordSection";

describe("Password rules (same as backend validate.Password)", () => {
  it("requires a password", () => {
    expect(passwordRuleError("", "")?.field).toBe("password");
  });
  it("requires at least 10 characters", () => {
    expect(PASSWORD_MIN_LENGTH).toBe(10);
    expect(passwordRuleError("123456789", "123456789")?.message).toContain("at least 10");
    expect(passwordRuleError("1234567890", "1234567890")).toBeNull();
  });
  it("counts characters, not UTF-16 units", () => {
    expect(passwordRuleError("😀😀😀😀😀", "😀😀😀😀😀")?.field).toBe("password");
  });
  it("asks for confirmation and matching passwords", () => {
    expect(passwordRuleError("correct horse", "")?.field).toBe("confirm");
    expect(passwordRuleError("correct horse", "correct horsE")?.field).toBe("confirm");
  });
});

describe("2fa_required about another person", () => {
  it("detects role change and Specimen enable for another member", () => {
    expect(isOtherPerson2FA("this member must enable 2FA before taking that role")).toBe(true);
    expect(isOtherPerson2FA("the member must enable 2FA before a Specimen can be enabled")).toBe(true);
  });
  it("treats the signed-in user's own missing 2FA as their own", () => {
    expect(isOtherPerson2FA("enable 2FA before creating a business")).toBe(false);
    expect(isOtherPerson2FA("enable 2FA to access this business")).toBe(false);
    expect(isOtherPerson2FA("enable 2FA before joining with this role")).toBe(false);
    expect(isOtherPerson2FA("enable 2FA to update your Specimen")).toBe(false);
    expect(isOtherPerson2FA("Specimen swap requires an enabled Specimen and 2FA")).toBe(false);
    expect(isOtherPerson2FA("enable 2FA before creating an API key with this role")).toBe(false);
  });
});
