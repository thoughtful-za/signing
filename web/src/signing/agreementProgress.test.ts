import { describe, expect, it } from "vitest";
import {
  agreementStatus,
  checklistForFields,
  countProgress,
  fieldDomId,
  firstFinishBlock,
  packageChecklist,
  suggestNextAgreement,
} from "./agreementProgress";
import { computeSigningChecklist } from "./fieldValidation";
import { SignDocument, SignField } from "./types";

const f = (id: string, type = "short", extra: Partial<SignField> = {}): SignField => ({
  id,
  type,
  label: id,
  party: "client",
  required: true,
  ...extra,
});

const doc = (name: string, fields: SignField[]): SignDocument => ({
  templateId: name,
  name,
  headerHtml: "",
  bodyHtml: "",
  footerHtml: "",
  fields,
  requireInitialsEveryPage: false,
  initialsCorner: "bottom-right",
});

describe("agreement progress", () => {
  it("counts only the fields it is given", () => {
    const fields = [f("a"), f("b"), f("sig", "signature"), f("co", "signature", { party: "company" })];
    const items = checklistForFields(fields, { a: { value: "x" } }, [], 0, true);
    expect(items.map((i) => i.fieldId)).toEqual(["a", "b", "sig"]);
    expect(countProgress(items)).toEqual({ done: 1, total: 3 });
    // A later per-client filter can pass a subset.
    expect(countProgress(checklistForFields(fields.slice(2, 3), {}, [], 0, true))).toEqual({ done: 0, total: 1 });
  });

  it("matches the existing checklist for one agreement", () => {
    const docs = [doc("One", [f("a"), f("sig", "signature")])];
    const values = { a: { value: "x" } };
    const old = computeSigningChecklist(docs, values, [], true);
    const now = packageChecklist(docs, values, [], true, false);
    expect(now.map((i) => [i.domId, i.done])).toEqual(old.map((i) => [i.domId, i.done]));
  });

  it("keeps shared field ids apart per agreement in the DOM", () => {
    expect(fieldDomId("name", 0, false)).toBe("sign-field-name");
    expect(fieldDomId("name", 1, true)).toBe("sign-field-d1-name");
    expect(fieldDomId("name", 1, true, 2)).toBe("sign-field-d1-name-occ-2");
    const docs = [doc("A", [f("name")]), doc("B", [f("name")])];
    const items = packageChecklist(docs, {}, [], false, true);
    expect(items.filter((i) => i.kind !== "consent").map((i) => i.domId)).toEqual([
      "sign-field-d0-name",
      "sign-field-d1-name",
    ]);
  });

  it("labels status plainly and needs the agreement to be opened", () => {
    expect(agreementStatus(0, "A", [{ done: true }], false).label).toBe("Not opened");
    expect(agreementStatus(0, "A", [{ done: true }, { done: false }, { done: true }], true).label).toBe("2 of 3 done");
    expect(agreementStatus(0, "A", [{ done: true }], true).label).toBe("Done");
    expect(agreementStatus(0, "Empty", [], true).label).toBe("Done");
    expect(agreementStatus(0, "Empty", [], false).label).toBe("Not opened");
  });

  it("suggests the next agreement and finds what blocks finishing", () => {
    const s = [
      agreementStatus(0, "A", [{ done: true }], true),
      agreementStatus(1, "B", [], false),
      agreementStatus(2, "C", [{ done: false }], true),
    ];
    expect(suggestNextAgreement(s)).toBe(1);
    const items = packageChecklist([doc("A", [f("a")]), doc("B", []), doc("C", [f("c")])], { a: { value: "1" } }, [], true, true);
    expect(firstFinishBlock(s, items)).toEqual({ kind: "unopened", docIndex: 1 });
    const s2 = s.map((x) => ({ ...x, opened: true }));
    const block = firstFinishBlock(s2, items);
    expect(block && block.kind === "item" ? block.item.docIndex : null).toBe(2);
    const allDone = packageChecklist([doc("A", [f("a")])], { a: { value: "1" } }, [], true, true);
    expect(firstFinishBlock([agreementStatus(0, "A", [{ done: true }], true)], allDone)).toBeNull();
    expect(suggestNextAgreement([agreementStatus(0, "A", [{ done: true }], true)])).toBe(-1);
  });
});
