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
import { parseDocumentSegments, sanitizeDocumentHtml } from "./sanitizeHtml";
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

describe("sanitizeDocumentHtml and parseDocumentSegments", () => {
  it("strips scripts, iframes, inline handlers, styles and javascript hrefs", () => {
    const dirty =
      '<h1 onclick="alert(1)" style="color:red">Contract</h1>' +
      '<script>window.hacked=true<\/script>' +
      '<iframe src="https://evil.test"></iframe>' +
      '<p><a href="javascript:alert(2)">Bad link</a> and <strong>safe text</strong></p>';
    const clean = sanitizeDocumentHtml(dirty);
    expect(clean).not.toContain("<script");
    expect(clean).not.toContain("window.hacked");
    expect(clean).not.toContain("<iframe");
    expect(clean).not.toContain("onclick");
    expect(clean).not.toContain("style=");
    expect(clean).not.toContain("javascript:");
    expect(clean).toContain("<strong>safe text</strong>");
  });

  it("extracts inline field placements from {{id}}, [[id]] and data-field spans", () => {
    const html =
      '<p>Employee: {{empName}}</p>' +
      '<p>ID: <span data-field="idNum">placeholder</span></p>' +
      '<p>Unknown: {{notAField}}</p>' +
      '<p>Sign here: [[sig1]]</p>';
    const known = new Set(["empName", "idNum", "sig1"]);
    const { segments, placedFieldIds } = parseDocumentSegments(html, known);

    expect(Array.from(placedFieldIds)).toEqual(["empName", "idNum", "sig1"]);
    const fieldSegs = segments.filter((s) => s.kind === "field").map((s) => s.fieldId);
    expect(fieldSegs).toEqual(["empName", "idNum", "sig1"]);
    const htmlJoined = segments
      .filter((s) => s.kind === "html")
      .map((s) => s.html)
      .join("");
    expect(htmlJoined).toContain("{{notAField}}");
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
