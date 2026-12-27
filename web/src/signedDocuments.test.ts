import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const src = join(__dirname);

describe("Signed document pages", () => {
  it("offers a quiet account link after signing and keeps signed packages", () => {
    const sign = readFileSync(join(src, "pages", "SignPage.tsx"), "utf8");
    const list = readFileSync(join(src, "pages", "SignedDocumentsPage.tsx"), "utf8");
    const detail = readFileSync(join(src, "pages", "PackageDetailPage.tsx"), "utf8");
    expect(sign).toContain("Create an account");
    expect(sign).toContain("See the documents you have signed");
    expect(list).toContain("cannot be deleted");
    expect(detail).toContain("trashBlockedReason");
    expect(detail).toContain("Move to Trash");
    expect(sign).not.toContain("\u2014");
    expect(list).not.toContain("\u2014");
  });
});
