import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const editor = readFileSync(join(__dirname, "TemplateEditor.tsx"), "utf8");
const panel = readFileSync(join(__dirname, "..", "pages", "TemplatesPanel.tsx"), "utf8");
const settings = readFileSync(join(__dirname, "..", "pages", "FieldBlockSettings.tsx"), "utf8");
const source = readFileSync(join(__dirname, "sourceHtml.ts"), "utf8");

describe("Insert block can create a new block", () => {
  it("reuses the shared field helper from Template settings and the editor", () => {
    expect(panel).toContain("makeTemplateField");
    expect(editor).toContain("makeTemplateField");
    expect(panel).toContain("onAddField={addFieldFromEditor}");
    expect(panel).toContain("onRemoveField={removeFieldFromEditor}");
  });

  it("lets the Insert block menu create a block, including when the template has none", () => {
    expect(editor).toContain("Create a new block");
    expect(editor).toContain("This template has no blocks yet. Create one here.");
    expect(editor).toContain("fields.length === 0 && onAddField");
    expect(editor).toContain("Add block");
    expect(editor).toContain("Give this block a name.");
    expect(editor).toContain("newBlockNameRef");
  });

  it("uses the shared party label helper instead of a hardcoded Company label", () => {
    expect(editor).toContain("partyBadgeText");
    expect(editor).not.toContain('pLow === "company" ? "Company"');
    expect(source).toContain("partyBadgeText");
    expect(source).not.toContain('pLow === "company" ? "Company"');
    expect(panel).toContain('partyBadgeText');
    expect(panel).toContain('<option value="company">Business</option>');
  });

  it("groups signing blocks separately from input blocks", () => {
    expect(editor).toContain('sg-pop-group">Signing');
    expect(editor).toContain('sg-pop-group">Input blocks');
    expect(editor).toContain('<optgroup label="Signing">');
    expect(panel).toContain("SIGNING_FIELD_TYPES");
    expect(panel).toContain("INPUT_FIELD_TYPES");
    expect(settings).toContain("Signing box");
    expect(settings).toContain("isMarkType");
    expect(settings).toContain("Block type");
    expect(settings).toContain("readOnly");
    expect(settings).toContain("INPUT_FIELD_TYPES");
    expect(settings).toContain("Max length");
    expect(editor).toContain("Put initials on every page?");
    expect(editor).toContain("requireInitialsEveryPage");
    expect(editor).not.toContain("Put this initials block in the footer");
    expect(panel).toContain("onRequireInitialsEveryPage");
    const signingBranch = settings.slice(settings.indexOf("{signing || automatic ?"), settings.indexOf("Max length"));
    expect(signingBranch).not.toContain("Safe for Auto-Sign");
    expect(signingBranch).not.toContain("Max length");
  });

  it("keeps user-facing create text free of em dashes", () => {
    expect(editor).not.toContain("\u2014");
    const createCopy = editor.slice(editor.indexOf("Create a new block"), editor.indexOf("Create a new block") + 800);
    expect(createCopy).not.toContain("\u2014");
  });
});
