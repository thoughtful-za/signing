import { describe, expect, it } from "vitest";
import { applyPlacementToFields, markSizeMm, placementFromHtml, placedTokenHtml } from "./markPlace";

describe("signature and initials placement", () => {
  it("uses a larger signature box than initials", () => {
    expect(markSizeMm("signature").wMm).toBeGreaterThan(markSizeMm("initials").wMm);
    expect(markSizeMm("signature").hMm).toBeGreaterThan(markSizeMm("initials").hMm);
  });

  it("round-trips free placement in HTML", () => {
    const html = placedTokenHtml("sig1", { placed: true, dx: 12.5, dy: -4 });
    expect(placementFromHtml(html, "sig1")).toEqual({ placed: true, dx: 12.5, dy: -4 });
    expect(placementFromHtml("{{sig1}}", "sig1").placed).toBe(false);
  });

  it("never copies floating placement onto a text block", () => {
    const html = placedTokenHtml("name", { placed: true, dx: 10, dy: 4 });
    const [field] = applyPlacementToFields([{ id: "name", type: "fullname", placed: true, placeDx: 10, placeDy: 4 }], [html]);
    expect(field.placed).toBeUndefined();
    const [sig] = applyPlacementToFields([{ id: "sig", type: "signature", placed: false, placeDx: 0, placeDy: 0 }], [placedTokenHtml("sig", { placed: true, dx: 10, dy: 4 })]);
    expect(sig.placed).toBe(true);
  });
});
