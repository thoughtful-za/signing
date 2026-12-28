import { describe, expect, it } from "vitest";
import { screenPxToMm } from "./markDrag";

describe("mark drag scale", () => {
  it("moves a block by the pointer distance even when the page is scaled down", () => {
    const unscaled = screenPxToMm(62, 1);
    const scaled = screenPxToMm(62, 0.62);
    expect(scaled).toBeCloseTo(unscaled / 0.62, 5);
    expect(screenPxToMm(62, 0)).toBeCloseTo(unscaled, 5);
  });
});
