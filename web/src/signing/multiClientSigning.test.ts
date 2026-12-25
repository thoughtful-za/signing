import { describe, expect, it } from "vitest";
import { packageChecklist } from "./agreementProgress";
import { normalizeSignPayload, SignDocument } from "./types";

describe("multi-client signing checklist and payload", () => {
  const doc: SignDocument = {
    templateId: "tpl-1",
    name: "Lease",
    bodyHtml: "<p>Lease</p>",
    headerHtml: "",
    footerHtml: "",
    requireInitialsEveryPage: false,
    initialsCorner: "bottom-right",
    clientCount: 3,
    clientRoles: ["Tenant", "Co-tenant", "Guarantor"],
    fields: [
      { id: "c1_name", label: "Tenant Name", type: "text", party: "client", required: true },
      { id: "c1_sig", label: "Tenant Signature", type: "signature", party: "client", required: true },
      { id: "c2_name", label: "Co-tenant Name", type: "text", party: "client:2", required: true },
      { id: "c2_sig", label: "Co-tenant Signature", type: "signature", party: "client:2", required: true },
      { id: "c3_sig", label: "Guarantor Signature", type: "signature", party: "client:3", required: true },
      { id: "co_sig", label: "Landlord Signature", type: "signature", party: "company", required: true },
    ],
  };

  it("counts only currentClient's fields in packageChecklist", () => {
    const c1 = packageChecklist([doc], {}, [], false, false, 1);
    const c2 = packageChecklist([doc], {}, [], false, false, 2);
    const c3 = packageChecklist([doc], {}, [], false, false, 3);
    expect(c1.map((x) => x.fieldId)).toEqual(["c1_name", "c1_sig", ""]);
    expect(c2.map((x) => x.fieldId)).toEqual(["c2_name", "c2_sig", ""]);
    expect(c3.map((x) => x.fieldId)).toEqual(["c3_sig", ""]);
  });

  it("normalizes clients, currentClient, maskedFields, and declinedBy from API payload", () => {
    const norm = normalizeSignPayload({
      package: { id: "pkg-1", status: "sent", clientName: "Alice", declinedBy: "Bob" },
      business: { name: "Acme" },
      documents: [doc],
      clients: [
        { index: 1, name: "Alice", role: "Tenant", status: "signed" },
        { index: 2, name: "Bob", role: "Co-tenant", status: "sent" },
      ],
      currentClient: { index: 2, name: "Bob", role: "Co-tenant", status: "sent" },
      maskedFields: ["c1_id"],
    });
    expect(norm.currentClient?.index).toBe(2);
    expect(norm.currentClient?.name).toBe("Bob");
    expect(norm.clients?.length).toBe(2);
    expect(norm.maskedFields).toEqual(["c1_id"]);
    expect(norm.package.declinedBy).toBe("Bob");
  });
});
