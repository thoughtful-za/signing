import { describe, expect, it } from "vitest";
import { normalizeSignPayload } from "../signing/types";

describe("separateDocumentPdfs payload normalization", () => {
  it("preserves separateDocumentPdfs and per-document index/filename", () => {
    const out = normalizeSignPayload({
      package: {
        id: "pkg1",
        name: "Onboarding Pack",
        status: "signed",
        shortCode: "abc123def456",
        consented: true,
        separateDocumentPdfs: true,
      },
      business: { name: "AM.CO.ZA" },
      documents: [
        { index: 1, templateId: "t1", name: "Employment Agreement", filename: "Employment-Agreement-signed.pdf", signedPdfAvailable: true, fields: [] },
        { index: 2, templateId: "t2", name: "NDA", filename: "NDA-signed.pdf", signedPdfAvailable: true, fields: [] },
      ],
      values: {},
      marks: [],
    });
    expect(out.package.separateDocumentPdfs).toBe(true);
    expect(out.documents).toHaveLength(2);
    expect(out.documents[0].index).toBe(1);
    expect(out.documents[0].filename).toBe("Employment-Agreement-signed.pdf");
    expect(out.documents[1].index).toBe(2);
    expect(out.documents[1].filename).toBe("NDA-signed.pdf");
  });

  it("defaults separateDocumentPdfs to false for legacy/single-agreement payloads", () => {
    const out = normalizeSignPayload({
      package: { id: "pkg0", name: "Single", status: "signed", shortCode: "xyz", consented: true },
      business: { name: "AM.CO.ZA" },
      documents: [{ templateId: "t1", name: "Single Doc", fields: [] }],
    });
    expect(out.package.separateDocumentPdfs).toBe(false);
    expect(out.documents[0].index).toBe(1);
  });
});
