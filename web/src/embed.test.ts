import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

describe("embed widget", () => {
  it("opens a short signing path without query strings", () => {
    const src = readFileSync(new URL("../public/embed.js", import.meta.url), "utf8");
    expect(src).toContain("/s/");
    expect(src).not.toContain("?code=");
    expect(src).toContain("signing.completed");
  });
});
