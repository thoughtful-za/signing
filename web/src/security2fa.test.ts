import { describe, expect, it } from "vitest";
import { encode } from "uqr";
import { ApiError, is2FARequiredError } from "./api";

describe("2FA gate error detection", () => {
  it("recognises machine-readable 2fa_required error code", () => {
    const err = new ApiError("Two-factor authentication required", 403, "2fa_required");
    expect(is2FARequiredError(err)).toBe(true);
  });

  it("recognises legacy server text before backend code update", () => {
    const err = new ApiError("enable 2FA before creating a business", 400);
    expect(is2FARequiredError(err)).toBe(true);
  });

  it("does not misclassify unrelated errors as 2FA gate", () => {
    const err = new ApiError("Company name is required", 400, "invalid_input");
    expect(is2FARequiredError(err)).toBe(false);
    expect(is2FARequiredError(null)).toBe(false);
  });
});

describe("Local browser QR generation for TOTP", () => {
  it("encodes an otpauth URI locally without external requests", () => {
    const uri =
      "otpauth://totp/Signing.co.za:eric%40am.co.za?secret=JBSWY3DPEHPK3PXP&issuer=Signing.co.za";
    const qr = encode(uri, { ecc: "M", border: 2 });
    expect(qr.size).toBeGreaterThan(21);
    expect(qr.data.length).toBe(qr.size);
  });
});
