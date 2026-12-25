import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import {
  classifyOpenError,
  computeSigningChecklist,
  isValidSouthAfricanID,
  validateIdOrPassport,
  validateSignField,
} from "./fieldValidation";
import { deriveInitials } from "./markRender";
import { prepareDocumentHtml, renderStaticDocumentHtml,
  renderScreenFooterHtml, sanitizeDocumentHtml } from "./sanitizeHtml";
import { SignDocument, SignField, normalizeSignPayload } from "./types";

describe("normalizeSignPayload", () => {
  it("reads the new documents, values and marks contract", () => {
    const out = normalizeSignPayload({
      package: {
        id: "pkg1",
        name: "Staff Contract Renewal",
        status: "sent",
        shortCode: "ABC123DEF456",
        consented: true,
      },
      business: { name: "AM.CO.ZA", brandColor: "#017D47" },
      documents: [
        {
          templateId: "t1",
          name: "Renewal Agreement",
          headerHtml: "<h2>AM.CO.ZA</h2>",
          bodyHtml: "<p>Hello {{empName}}</p>",
          footerHtml: "<p>Page 1</p>",
          fields: [{ id: "empName", type: "fullname", label: "Full Name", party: "client" }],
          requireInitialsEveryPage: true,
          initialsCorner: "bottom-right",
        },
      ],
      values: { empName: { value: "Thabo Mokoena", locked: false } },
      marks: [{ fieldId: "sig1", kind: "signature", method: "draw", appliedAt: "2026-12-25T01:00:00Z" }],
    });

    expect(out.documents).toHaveLength(1);
    expect(out.documents[0].templateId).toBe("t1");
    expect(out.values.empName.value).toBe("Thabo Mokoena");
    expect(out.marks).toHaveLength(1);
    expect(out.marks[0].kind).toBe("signature");
    expect(out.package.consented).toBe(true);
  });

  it("falls back to legacy templates, package.fields and package.marks", () => {
    const out = normalizeSignPayload({
      package: {
        id: "pkg2",
        name: "Legacy Pack",
        status: "half-signed",
        shortCode: "XYZ987654321",
        fields: { city: { value: "Johannesburg", locked: true } },
        marks: [{ fieldId: "ini1", kind: "initials", method: "typed" }],
      },
      business: { name: "Thought (Pty) Ltd" },
      templates: [
        {
          id: "t2",
          name: "NDA",
          bodyHtml: "<p>NDA body</p>",
          fields: [{ id: "city", type: "location", label: "City", party: "company" }],
        },
      ],
    });

    expect(out.documents).toHaveLength(1);
    expect(out.documents[0].templateId).toBe("t2");
    expect(out.values.city.value).toBe("Johannesburg");
    expect(out.values.city.locked).toBe(true);
    expect(out.marks[0].kind).toBe("initials");
  });
});

describe("sanitizeDocumentHtml, prepareDocumentHtml and renderStaticDocumentHtml", () => {
  it("strips scripts, iframes, remote images, inline handlers, styles and javascript hrefs while keeping safe alignment", () => {
    const dirty =
      '<h1 onclick="alert(1)" style="text-align: center">Contract</h1>' +
      '<img src="https://tracker.example/pixel.png" alt="tracker" />' +
      '<script>window.hacked=true<\/script>' +
      '<iframe src="https://evil.test"></iframe>' +
      '<p><a href="javascript:alert(2)">Bad link</a> and <strong>safe text</strong></p>';
    const clean = sanitizeDocumentHtml(dirty);
    expect(clean).not.toContain("<script");
    expect(clean).not.toContain("window.hacked");
    expect(clean).not.toContain("<iframe");
    expect(clean).not.toContain("<img");
    expect(clean).not.toContain("tracker.example");
    expect(clean).not.toContain("onclick");
    expect(clean).not.toContain("style=");
    expect(clean).not.toContain("javascript:");
    expect(clean).toContain('class="sp-align-center"');
    expect(clean).toContain("<strong>safe text</strong>");
  });

  it("keeps sentence paragraphs intact with inline slots", () => {
    const html =
      "<p>This agreement is between AM.CO.ZA and {{empName}}, ID {{idNumber}}, who starts on {{startDate}}.</p>";
    const known = new Set(["empName", "idNumber", "startDate"]);
    const res = prepareDocumentHtml(html, known);

    expect(res.html.startsWith("<p>This agreement is between AM.CO.ZA and <span")).toBe(true);
    expect(res.html.endsWith(".</p>")).toBe(true);
    expect(res.slots.map((s) => [s.fieldId, s.display])).toEqual([
      ["empName", "inline"],
      ["idNumber", "inline"],
      ["startDate", "inline"],
    ]);
  });

  it("keeps table and list structure intact with inline slots", () => {
    const tableHtml =
      "<table><tr><td>Name</td><td>{{empName}}</td></tr><tr><td>Signature</td><td>{{sigMain}}</td></tr></table>";
    const listHtml = "<ul><li>Branch: {{workMode}}</li><li>Initials: {{ini1}}</li></ul>";
    const known = new Set(["empName", "sigMain", "workMode", "ini1"]);

    const tRes = prepareDocumentHtml(tableHtml, known);
    expect(tRes.html).toMatch(/^<table><tr><td>Name<\/td><td><span[^>]+data-sp-field="empName"[^>]*><\/span><\/td><\/tr><tr><td>Signature<\/td><td><span[^>]+data-sp-field="sigMain"[^>]*><\/span><\/td><\/tr><\/table>$/);
    expect(tRes.slots.every((s) => s.display === "inline")).toBe(true);

    const lRes = prepareDocumentHtml(listHtml, known);
    expect(lRes.html).toMatch(/^<ul><li>Branch: <span[^>]+data-sp-field="workMode"[^>]*><\/span><\/li><li>Initials: <span[^>]+data-sp-field="ini1"[^>]*><\/span><\/li><\/ul>$/);
    expect(lRes.slots.every((s) => s.display === "inline")).toBe(true);
  });

  it("handles repeated field ids with unique occurrences and preserves block cards for standalone or adjacent tokens", () => {
    const html =
      "<p>Employee {{empName}} agrees below.</p>" +
      "<table><tr><td>Full Name</td><td>{{empName}}</td></tr></table>" +
      "<div>{{idNumber}}{{sigMain}}</div>";
    const known = new Set(["empName", "idNumber", "sigMain"]);
    const res = prepareDocumentHtml(html, known);

    expect(res.slots.map((s) => ({ f: s.fieldId, occ: s.occurrence, d: s.display }))).toEqual([
      { f: "empName", occ: 0, d: "inline" },
      { f: "empName", occ: 1, d: "inline" },
      { f: "idNumber", occ: 0, d: "block" },
      { f: "sigMain", occ: 0, d: "block" },
    ]);
    expect(res.placedFieldIds.size).toBe(3);
  });

  it("supports all three marker styles: {{id}}, [[id]], and data-field / data-field-id elements", () => {
    const html =
      '<p>A: {{empName}}, B: [[idNumber]], C: <span data-field="ini1">x</span>, D: <div data-field-id="sig1">y</div>, E: {{unknown}}</p>';
    const known = new Set(["empName", "idNumber", "ini1", "sig1"]);
    const res = prepareDocumentHtml(html, known);

    expect(res.slots.map((s) => s.fieldId)).toEqual(["empName", "idNumber", "ini1", "sig1"]);
    expect(res.html).toContain("{{unknown}}");
  });

  it("substitutes known field tokens in headerHtml and footerHtml without leaking raw tokens", () => {
    const known = new Set(["companyReg", "empName", "emptyField"]);
    const header = "<p>{{companyReg}} | Prepared for [[empName]] <span data-field=\"emptyField\"></span></p>";
    const out = renderStaticDocumentHtml(header, known, {
      companyReg: { value: "AM.CO.ZA (Pty) Ltd", locked: true },
      empName: { value: "Thabo <Mokoena>" },
    });

    expect(out).toContain("AM.CO.ZA (Pty) Ltd");
    expect(out).toContain("Thabo &lt;Mokoena&gt;");
    expect(out).not.toContain("{{companyReg}}");
    expect(out).not.toContain("[[empName]]");
    expect(out).not.toContain("emptyField");
  });
});

describe("SA ID, passport and field validation", () => {
  it("validates 13-digit South African IDs with calendar date and Luhn checksum", () => {
    // 9001015009086: valid date 90-01-01, Luhn valid
    expect(isValidSouthAfricanID("9001015009086")).toBe(true);
    expect(isValidSouthAfricanID("900101 5009 086")).toBe(true);
    // Bad check digit
    expect(isValidSouthAfricanID("9001015009088")).toBe(false);
    // Invalid month 13
    expect(isValidSouthAfricanID("9013015009081")).toBe(false);
  });

  it("accepts either a valid SA ID or a passport number", () => {
    expect(validateIdOrPassport("9001015009086")).toBeNull();
    expect(validateIdOrPassport("A01234567")).toBeNull();
    expect(validateIdOrPassport("9001015009088")).toContain("does not look valid");
    expect(validateIdOrPassport("12345678")).toContain("13 digits");
    expect(validateIdOrPassport("AB")).toContain("6 to 15");
  });

  it("validates all client field types in plain English", () => {
    const f = (type: string, extra: Partial<SignField> = {}): SignField => ({
      id: "f1",
      type,
      label: "Test Field",
      party: "client",
      required: true,
      ...extra,
    });

    expect(validateSignField(f("fullname"), "Thabo Mokoena")).toBeNull();
    expect(validateSignField(f("fullname"), "Thabo")).toContain("two words");

    expect(validateSignField(f("email"), "thabo@am.co.za")).toBeNull();
    expect(validateSignField(f("email"), "not-an-email")).toContain("valid email");

    expect(validateSignField(f("phone"), "+27821234567")).toBeNull();
    expect(validateSignField(f("phone"), "082 123 4567")).toBeNull();
    expect(validateSignField(f("phone"), "123")).toContain("valid phone");

    expect(validateSignField(f("date"), "2026-12-25")).toBeNull();
    expect(validateSignField(f("date"), "2026-02-31")).toContain("valid calendar date");

    expect(validateSignField(f("number"), "18500.50")).toBeNull();
    expect(validateSignField(f("number"), "abc")).toContain("valid number");

    expect(validateSignField(f("radio", { options: ["Full-time", "Part-time"] }), "Full-time")).toBeNull();
    expect(validateSignField(f("radio", { options: ["Full-time", "Part-time"] }), "Other")).toContain("listed options");

    expect(validateSignField(f("checkbox"), "true")).toBeNull();
    expect(validateSignField(f("checkbox"), "")).toContain("Tick");

    expect(validateSignField(f("short", { maxLength: 5 }), "123456")).toContain("5 characters");
    expect(validateSignField(f("short", { required: false }), "")).toBeNull();
  });
});

describe("checklist, error classification and initials", () => {
  it("tracks client fields, separate initials and signature, and consent while skipping company fields", () => {
    const docs: SignDocument[] = [
      {
        templateId: "t1",
        name: "Contract",
        headerHtml: "",
        bodyHtml: "",
        footerHtml: "",
        requireInitialsEveryPage: true,
        initialsCorner: "bottom-right",
        fields: [
          { id: "coName", type: "short", label: "Company", party: "company" },
          { id: "empEmail", type: "email", label: "Email", party: "client", required: true },
          { id: "ini1", type: "initials", label: "Page 1 Initials", party: "client" },
          { id: "sig1", type: "signature", label: "Employee Signature", party: "client" },
        ],
      },
    ];

    const list = computeSigningChecklist(
      docs,
      {
        coName: { value: "AM.CO.ZA", locked: true },
        empEmail: { value: "thabo@am.co.za" },
      },
      [{ fieldId: "ini1", kind: "initials", method: "draw" }],
      false,
    );

    expect(list.map((i) => i.id)).toEqual(["empEmail", "ini1", "sig1", "__consent__"]);
    expect(list.filter((i) => i.done).map((i) => i.id)).toEqual(["empEmail", "ini1"]);
  });

  it("classifies link errors cleanly", () => {
    expect(classifyOpenError(400, "enter the PIN to open this document").kind).toBe("pin_required");
    expect(classifyOpenError(400, "this signing link has expired").kind).toBe("expired");
    expect(classifyOpenError(400, "this signing link is not valid").kind).toBe("invalid");
    expect(classifyOpenError(400, "this document is no longer available").kind).toBe("deleted");
    expect(classifyOpenError(400, "this agreement was declined").kind).toBe("declined");
    expect(classifyOpenError(500, "server unavailable").kind).toBe("network");
  });

  it("derives initials cleanly", () => {
    expect(deriveInitials("Thabo Mokoena")).toBe("T.M.");
    expect(deriveInitials("Naledi Grace Sithole")).toBe("N.G.S.");
    expect(deriveInitials("")).toBe("");
  });

  it("contains zero em dashes in client signing page source files", () => {
    const files = [
      "../pages/SignPage.tsx",
      "../pages/SignPage.css",
      "./MarkCaptureDialog.tsx",
      "./SignFieldControl.tsx",
      "./fieldValidation.ts",
      "./markRender.ts",
      "./sanitizeHtml.ts",
      "./types.ts",
    ];
    for (const rel of files) {
      const content = readFileSync(new URL(rel, import.meta.url), "utf8");
      expect(content, rel + " should not contain an em dash").not.toContain("\u2014");
    }
  });
});

describe("legacy package classification and mark method normalisation", () => {
  it("classifies legacy_package errors as plain older-version guidance", () => {
    const res = classifyOpenError(
      410,
      "This signing link was made with an older version of Signing.co.za. Please ask the sender to send you a new link.",
      "legacy_package",
    );
    expect(res.kind).toBe("legacy");
    expect(res.detail.toLowerCase()).toContain("older version");
  });

  it("normalises drawn, upload, and typed marks cleanly on reload", () => {
    const norm = normalizeSignPayload({
      package: { id: "p1", name: "Test", status: "half_signed", shortCode: "ABC123456789" },
      business: { name: "AM.CO.ZA" },
      documents: [],
      values: {},
      marks: [
        { fieldId: "s1", kind: "signature", method: "drawn" },
        { fieldId: "s2", kind: "signature", method: "upload" },
        { fieldId: "i1", kind: "initials", method: "typed" },
      ],
    });
    expect(norm.marks.map((m) => m.method)).toEqual(["draw", "upload", "typed"]);
  });
});

describe("renderScreenFooterHtml", () => {
  it("omits literal Page X of Y on screen while keeping other footer text", () => {
    const known = new Set(["company"]);
    expect(renderScreenFooterHtml("Page X of Y", known, {})).toBe("");
    expect(renderScreenFooterHtml("<p>Page X of Y</p>", known, {})).toBe("");
    expect(renderScreenFooterHtml("<p>{{company}} | Page X of Y</p>", known, { company: { value: "Thought (Pty) Ltd" } }))
      .toBe("<p>Thought (Pty) Ltd</p>");
    expect(renderScreenFooterHtml("<p>Confidential</p>", known, {})).toBe("<p>Confidential</p>");
  });
});
