import { describe, expect, it } from "vitest";
import { partyBadgeText } from "./clientParty";
import {
  clampNewFieldParty,
  defaultNewFieldLabel,
  fieldCodeInDocument,
  fieldCodeInHtml,
  makeTemplateField,
} from "./templateFields";

describe("makeTemplateField", () => {
  it("matches the Template settings defaults for a client Short Text block", () => {
    const field = makeTemplateField({
      type: "short",
      party: "client",
      existingCount: 2,
      clientCount: 1,
      now: 1_700_000_000_000,
    });
    expect(field.type).toBe("short");
    expect(field.party).toBe("client");
    expect(field.label).toBe("Short Text");
    expect(field.maxLength).toBe(80);
    expect(field.safeForAutoSign).toBe(true);
    expect(field.phoneFormat).toBeUndefined();
    expect(field.id).toBe("short-" + (1_700_000_000_000).toString(36).slice(-4) + "-3");
  });

  it("uses the typed name from the editor and still applies phone and multiline defaults", () => {
    const phone = makeTemplateField({
      type: "phone",
      party: "company",
      existingCount: 0,
      clientCount: 1,
      name: "  Mobile number  ",
      now: 1_700_000_000_000,
    });
    expect(phone.label).toBe("Mobile number");
    expect(phone.party).toBe("company");
    expect(phone.phoneFormat).toBe("international");
    expect(phone.safeForAutoSign).toBe(true);

    const multi = makeTemplateField({
      type: "multiline",
      party: "client",
      existingCount: 0,
      clientCount: 1,
      name: "Notes",
      now: 1_700_000_000_000,
    });
    expect(multi.safeForAutoSign).toBe(false);
  });

  it("prefixes the default label with the shared party helper", () => {
    expect(defaultNewFieldLabel("Signature", "company", 1)).toBe(partyBadgeText("company") + " Signature");
    expect(defaultNewFieldLabel("Short Text", "client:2", 2, ["Tenant", "Guarantor"])).toBe(
      partyBadgeText("client:2", ["Tenant", "Guarantor"], 2) + " Short Text",
    );
    const field = makeTemplateField({
      type: "signature",
      party: "company",
      existingCount: 0,
      clientCount: 1,
      now: 1,
    });
    expect(field.label).toBe(partyBadgeText("company") + " Signature");
    expect(field.maxLength).toBe(0);
    expect(field.safeForAutoSign).toBe(false);
    expect(field.placed).toBe(true);
  });

  it("clamps a party that this template no longer has", () => {
    expect(clampNewFieldParty("client:4", 2)).toBe("client");
    expect(clampNewFieldParty("company", 1)).toBe("company");
    expect(clampNewFieldParty("client:2", 2)).toBe("client:2");
    const field = makeTemplateField({
      type: "short",
      party: "client:9",
      existingCount: 0,
      clientCount: 1,
      now: 1,
    });
    expect(field.party).toBe("client");
  });

  it("falls back to Short Text for an unknown type", () => {
    const field = makeTemplateField({
      type: "not-a-type",
      party: "client",
      existingCount: 0,
      clientCount: 1,
      now: 1,
    });
    expect(field.type).toBe("short");
  });
});

describe("field codes in template HTML", () => {
  it("finds {{id}} and [[id]] codes and ignores a missing block", () => {
    expect(fieldCodeInHtml("<p>{{emp_name}}</p>", "emp_name")).toBe(true);
    expect(fieldCodeInHtml("<p>[[ emp_name ]]</p>", "emp_name")).toBe(true);
    expect(fieldCodeInHtml("<p>{{other}}</p>", "emp_name")).toBe(false);
    expect(
      fieldCodeInDocument({ headerHtml: "", bodyHtml: "<p>Hello</p>", footerHtml: "<p>{{sig}}</p>" }, "sig"),
    ).toBe(true);
  });
});
