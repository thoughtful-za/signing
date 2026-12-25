import { describe, expect, it } from "vitest";
import { asList, normalizeMatcherView, normalizeTemplate, normalizeTemplates } from "./lists";
import { Template } from "./types";

// The API encodes empty Go slices as JSON null.
const nullTemplate = {
  id: "t1",
  businessId: "b1",
  name: "Null titles template",
  fields: null,
  viewableByTitles: null,
  signingTitles: null,
} as unknown as Template;

describe("asList", () => {
  it("turns null and missing lists into empty lists", () => {
    expect(asList(null)).toEqual([]);
    expect(asList(undefined)).toEqual([]);
    expect(asList([1, 2])).toEqual([1, 2]);
  });
});

describe("normalizeTemplate", () => {
  it("fills null fields and title lists so join and map are safe", () => {
    const t = normalizeTemplate(nullTemplate);
    expect(t.fields).toEqual([]);
    expect(t.signingTitles.join(", ")).toBe("");
    expect(t.viewableByTitles.join(", ")).toBe("");
    expect(t.name).toBe("Null titles template");
  });

  it("keeps existing values", () => {
    const t = normalizeTemplate({
      ...nullTemplate,
      fields: [{ id: "sig" }],
      signingTitles: ["Director"],
      viewableByTitles: ["Administrator"],
    } as unknown as Template);
    expect(t.fields).toHaveLength(1);
    expect(t.signingTitles).toEqual(["Director"]);
    expect(t.viewableByTitles).toEqual(["Administrator"]);
  });

  it("handles a null templates list", () => {
    expect(normalizeTemplates(null)).toEqual([]);
    expect(normalizeTemplates(undefined)).toEqual([]);
    expect(normalizeTemplates([nullTemplate])[0].fields).toEqual([]);
  });
});

describe("normalizeMatcherView", () => {
  it("handles a brand-new business where templates is null", () => {
    const v = normalizeMatcherView({ people: [{ userId: "u1" }], templates: null, alerts: [] });
    expect(v.templates).toEqual([]);
    expect(v.templates.length).toBe(0);
    expect(v.people).toHaveLength(1);
    expect(v.alerts).toEqual([]);
  });

  it("handles null people, alerts and a missing response", () => {
    const v = normalizeMatcherView({ people: null, templates: null, alerts: null });
    expect(v).toEqual({ people: [], templates: [], alerts: [] });
    expect(normalizeMatcherView(null)).toEqual({ people: [], templates: [], alerts: [] });
  });

  it("handles templates whose title lists are null", () => {
    const v = normalizeMatcherView({ people: [], templates: [nullTemplate], alerts: null });
    expect(v.templates[0].signingTitles.join(", ")).toBe("");
    expect(v.templates[0].viewableByTitles.join(", ")).toBe("");
  });
});
