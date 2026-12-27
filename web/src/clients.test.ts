import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

describe("Clients UI copy & rules", () => {
  const panelSrc = readFileSync(resolve(__dirname, "pages/ClientsPanel.tsx"), "utf8");
  const pickerSrc = readFileSync(resolve(__dirname, "components/ClientPicker.tsx"), "utf8");

  it("never uses em dashes in Clients UI copy", () => {
    expect(panelSrc).not.toContain("—");
    expect(pickerSrc).not.toContain("—");
  });

  it("never labels anything 'Ask a question'", () => {
    expect(panelSrc.toLowerCase()).not.toContain("ask a question");
    expect(pickerSrc.toLowerCase()).not.toContain("ask a question");
  });

  it("includes stable data-guide attributes for guided steps", () => {
    expect(panelSrc).toContain('data-guide="clients-panel"');
    expect(panelSrc).toContain('data-guide="clients-search"');
    expect(pickerSrc).toContain('data-guide="client-picker"');
  });

  it("links Google Gemini API Terms in the privacy note", () => {
    expect(panelSrc).toContain("https://ai.google.dev/gemini-api/terms");
  });
  it("renders weekly AI tidy report and role-aware delete/undelete controls without em dashes", () => {
    expect(panelSrc).toContain("clients-tidy-report");
    expect(panelSrc).toContain("/clients/tidy-report");
    expect(panelSrc).toContain("/hide");
    expect(panelSrc).toContain("/undelete");
    expect(panelSrc).toContain("Filer can view and search only");
    expect(panelSrc).not.toContain("—");
  });

  it("asks an Admin once and keeps AI organizing off until they opt in", () => {
    const consentSrc = readFileSync(resolve(__dirname, "components/ClientsAIOrganize.tsx"), "utf8");
    expect(panelSrc).toContain("ClientsAIConsentDialog");
    expect(panelSrc).toContain("/clients/organize");
    expect(panelSrc).toContain("An Admin needs to turn on AI organizing of client data.");
    expect(consentSrc).toContain("Yes, I have permission");
    expect(consentSrc).toContain("Not now");
    expect(consentSrc).toContain("confirmedPermission");
    expect(consentSrc).not.toContain("—");
    expect(panelSrc).not.toContain("Ask a question");
  });
});
