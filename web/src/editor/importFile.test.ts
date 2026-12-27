import { describe, expect, it } from "vitest";
import { DIRECT_UPLOAD_BYTES, IMPORT_SIZE_MESSAGE, MAX_UPLOAD_BYTES } from "./importFile";

describe("template import limits", () => {
  it("allows 20 MB and names that limit in the error", () => {
    expect(MAX_UPLOAD_BYTES).toBe(20 * 1024 * 1024);
    expect(DIRECT_UPLOAD_BYTES).toBe(4 * 1024 * 1024);
    expect(IMPORT_SIZE_MESSAGE).toContain("20 MB");
    expect(IMPORT_SIZE_MESSAGE).not.toContain("\u2014");
  });
});
