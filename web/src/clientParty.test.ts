import { describe, expect, it } from "vitest";
import {
  clientPartyValue,
  clientRoleLabel,
  effectiveClientCount,
  markBelongsToClient,
  mergeTemplateClientRoles,
  orphanedFieldsForCount,
  pageInitialsFieldId,
  partyBadgeText,
  partyClientIndex,
} from "./clientParty";

describe("clientParty helpers", () => {
  it("parses legacy and multi-client party values", () => {
    expect(partyClientIndex("")).toBe(1);
    expect(partyClientIndex("client")).toBe(1);
    expect(partyClientIndex("client:1")).toBe(1);
    expect(partyClientIndex("client:2")).toBe(2);
    expect(partyClientIndex("client:10")).toBe(10);
    expect(partyClientIndex("company")).toBe(0);
    expect(clientPartyValue(1)).toBe("client");
    expect(clientPartyValue(3)).toBe("client:3");
  });

  it("formats readable labels with optional role names", () => {
    expect(clientRoleLabel(1, undefined, 1)).toBe("Client");
    expect(clientRoleLabel(1, ["Tenant"], 1)).toBe("Client (Tenant)");
    expect(clientRoleLabel(2, ["Tenant", "Guarantor"], 2)).toBe("Client 2 (Guarantor)");
    expect(partyBadgeText("company", ["Tenant"], 2)).toBe("Business");
    expect(partyBadgeText("client:2", ["Tenant", "Guarantor"], 2)).toBe("Client 2 (Guarantor)");
  });

  it("detects orphaned blocks when lowering client count", () => {
    const fields = [
      { id: "a", label: "Name", party: "client" },
      { id: "b", label: "Co-name", party: "client:2" },
      { id: "c", label: "Guarantor Sig", party: "client:3" },
      { id: "d", label: "Company Sig", party: "company" },
    ];
    expect(orphanedFieldsForCount(fields, 2).map((f) => f.id)).toEqual(["c"]);
    expect(orphanedFieldsForCount(fields, 1).map((f) => f.id)).toEqual(["b", "c"]);
    expect(orphanedFieldsForCount(fields, 3)).toEqual([]);
  });

  it("merges max client count and roles across templates", () => {
    const merged = mergeTemplateClientRoles([
      { clientCount: 1, clientRoles: ["Primary"] },
      { clientCount: 3, clientRoles: ["", "Spouse", "Guarantor"] },
    ]);
    expect(merged.count).toBe(3);
    expect(merged.roles).toEqual(["Primary", "Spouse", "Guarantor"]);
    expect(effectiveClientCount(0, [{ party: "client:4" }])).toBe(4);
  });

  it("matches marks and page initials to their client", () => {
    const fields = [
      { id: "s1", party: "client" },
      { id: "s2", party: "client:2" },
    ];
    expect(pageInitialsFieldId(1)).toBe("page-initials");
    expect(pageInitialsFieldId(2)).toBe("page-initials:2");
    expect(markBelongsToClient({ fieldId: "page-initials" }, fields, 1)).toBe(true);
    expect(markBelongsToClient({ fieldId: "page-initials:2" }, fields, 2)).toBe(true);
    expect(markBelongsToClient({ fieldId: "page-initials:2" }, fields, 1)).toBe(false);
    expect(markBelongsToClient({ fieldId: "s2" }, fields, 2)).toBe(true);
    expect(markBelongsToClient({ fieldId: "s2" }, fields, 1)).toBe(false);
  });
});
