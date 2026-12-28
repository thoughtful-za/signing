import { describe, expect, it } from "vitest";
import { footerHasInitialsForParty, markSizeMm, placementFromHtml, placedTokenHtml } from "./markPlace";

describe("signature and initials placement", () => {
  it("uses a larger signature box than initials, and a smaller footer initials box", () => {
    expect(markSizeMm("signature").wMm).toBeGreaterThan(markSizeMm("initials").wMm);
    expect(markSizeMm("initials", true).hMm).toBeLessThan(markSizeMm("initials").hMm);
  });

  it("round-trips free placement in HTML", () => {
    const html = placedTokenHtml("sig1", { placed: true, dx: 12.5, dy: -4 });
    expect(placementFromHtml(html, "sig1")).toEqual({ placed: true, dx: 12.5, dy: -4 });
    expect(placementFromHtml("{{sig1}}", "sig1").placed).toBe(false);
  });

  it("detects footer initials for the same party", () => {
    const fields = [{ id: "ini", type: "initials", party: "client" }];
    expect(footerHasInitialsForParty("<p>{{ini}}</p>", fields, "client")).toBe(true);
    expect(footerHasInitialsForParty("<p>Page X of Y</p>", fields, "client")).toBe(false);
  });
});
