import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import {
  previewCornerWords,
  previewFieldLabel,
  previewPartyWords,
  templateHasUnsavedEdits,
} from "./templatePreviewLabels";

const read = (p: string) => readFileSync(new URL(p, import.meta.url), "utf8");

describe("template preview labels", () => {
  it("uses the field label, or a plain word for the type when there is none", () => {
    expect(previewFieldLabel({ label: "Client full name", type: "fullname" })).toBe("Client full name");
    expect(previewFieldLabel({ label: "  ", type: "signature" })).toBe("Signature");
    expect(previewFieldLabel({ type: "unknown" })).toBe("Field");
  });
  it("names the party in words, so client and business do not rely on colour", () => {
    expect(previewPartyWords("company")).toBe("Business");
    expect(previewPartyWords("Company")).toBe("Business");
    expect(previewPartyWords("client")).toBe("Client");
    expect(previewPartyWords("")).toBe("Client");
  });
  it("describes the initials corner", () => {
    expect(previewCornerWords("top-left")).toBe("top left");
    expect(previewCornerWords("")).toBe("bottom right");
  });
});

describe("unsaved edits", () => {
  const saved = { id: "t1", name: "A", headerHtml: "", bodyHtml: "<p>x</p>", footerHtml: "", fields: [] };
  it("is false for the same saved content and true after an edit", () => {
    expect(templateHasUnsavedEdits({ ...saved }, saved)).toBe(false);
    expect(templateHasUnsavedEdits({ ...saved, bodyHtml: "<p>y</p>" }, saved)).toBe(true);
  });
  it("is false when a different or new template is open in the editor", () => {
    expect(templateHasUnsavedEdits({ ...saved, id: "t2", bodyHtml: "z" }, saved)).toBe(false);
    expect(templateHasUnsavedEdits({ ...saved, id: "", bodyHtml: "z" }, saved)).toBe(false);
  });
});

describe("preview page and share control wiring", () => {
  it("adds the public /p/:token route before the sign-in check", () => {
    const app = read("../App.tsx");
    expect(app).toContain('path="/p/:token"');
    expect(app.indexOf('location.pathname.startsWith("/p/")')).toBeLessThan(app.indexOf("if (!ready) return null;"));
  });
  it("marks the preview noindex and fetches it without cookies or caching", () => {
    const page = read("./TemplatePreviewPage.tsx");
    expect(page).toContain('setMeta("robots", "noindex, nofollow")');
    expect(page).toContain('cache: "no-store"');
    expect(page).toContain('credentials: "omit"');
    expect(page).toContain("This preview is no longer available");
    expect(page).toContain("prepareDocumentHtml");
    expect(page).toContain("blocks marked <strong>Business</strong>");
    expect(page).not.toContain("blocks marked <strong>Company</strong>");
  });
  it("has no editable controls inside the preview paper", () => {
    const page = read("./TemplatePreviewPage.tsx");
    const paper = page.slice(page.indexOf("function PreviewPaper"), page.indexOf("export function TemplatePreviewPage"));
    for (const tag of ["<input", "<textarea", "<select", "<button", "contentEditable"]) expect(paper).not.toContain(tag);
  });
  it("offers Share preview, Copy, Open preview and Turn off link with a confirmation", () => {
    const share = read("./TemplateSharePreview.tsx");
    for (const label of ["Share preview", "Copy", "Open preview", "Turn off link", "Keep link", "Create new preview link"]) {
      expect(share).toContain(label);
    }
    expect(share).toContain("/preview-link");
    expect(read("./TemplatesPanel.tsx")).toContain("<TemplateSharePreview");
  });
  it("never uses the em dash in the new copy", () => {
    for (const f of ["./TemplatePreviewPage.tsx", "./TemplateSharePreview.tsx", "./templatePreviewLabels.ts"]) {
      expect(read(f)).not.toContain("\u2014");
    }
  });
});
