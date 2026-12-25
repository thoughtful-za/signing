import { isClientEditableField, isClientMarkField, validateSignField } from "./fieldValidation";
import { partyClientIndex } from "../clientParty";
import { ChecklistItem } from "./fieldValidation";
import { SignAppliedMark, SignDocument, SignField, SignFieldValue } from "./types";

/**
 * Progress for the agreement list. Every function here counts only the fields
 * it is given, so a later version can pass just the fields that belong to one
 * client.
 */

export type AgreementItem = ChecklistItem & {
  /** Index of the agreement this item belongs to, or -1 for the consent box. */
  docIndex: number;
  fieldId: string;
};

/** DOM id of a field. With several agreements on one link, ids are scoped per agreement so two agreements that share a field id never share an element id. */
export function fieldDomId(fieldId: string, docIndex: number, scopePerAgreement: boolean, occurrence = 0): string {
  const base = scopePerAgreement ? "sign-field-d" + docIndex + "-" + fieldId : "sign-field-" + fieldId;
  return occurrence === 0 ? base : base + "-occ-" + occurrence;
}

/** The fields of one agreement that this client fills in or signs. */
export function clientFieldsToCount(
  fields: SignField[],
  values: Record<string, SignFieldValue>,
  clientIndex?: number,
): SignField[] {
  const out: SignField[] = [];
  const seen = new Set<string>();
  for (const f of fields) {
    if (seen.has(f.id)) continue;
    seen.add(f.id);
    if (typeof clientIndex === "number" && clientIndex >= 1 && partyClientIndex(f.party) !== clientIndex) {
      continue;
    }
    if (isClientEditableField(f, values[f.id])) {
      const val = values[f.id]?.value || "";
      const required = f.required !== false;
      if (required || val.trim() !== "") out.push(f);
    } else if (isClientMarkField(f)) {
      out.push(f);
    }
  }
  return out;
}

/** Checklist items for the given fields of one agreement (no consent box). */
export function checklistForFields(
  fields: SignField[],
  values: Record<string, SignFieldValue>,
  marks: SignAppliedMark[],
  docIndex: number,
  scopePerAgreement: boolean,
  clientIndex?: number,
): AgreementItem[] {
  const applied = new Set(marks.map((m) => m.fieldId));
  return clientFieldsToCount(fields, values, clientIndex).map((f) => {
    const domId = fieldDomId(f.id, docIndex, scopePerAgreement);
    if (isClientMarkField(f)) {
      return {
        id: docIndex + ":" + f.id,
        domId,
        label: f.label,
        kind: f.type === "initials" ? "initials" : "signature",
        done: applied.has(f.id),
        docIndex,
        fieldId: f.id,
      };
    }
    const val = values[f.id]?.value || "";
    const err = validateSignField(f, val);
    const required = f.required !== false;
    return {
      id: docIndex + ":" + f.id,
      domId,
      label: f.label,
      kind: "field",
      done: err === null && (!required || val.trim() !== ""),
      error: err,
      docIndex,
      fieldId: f.id,
    };
  });
}

export function consentItem(consented: boolean): AgreementItem {
  return {
    id: "__consent__",
    domId: "sign-consent-box",
    label: "Agree to sign electronically",
    kind: "consent",
    done: consented,
    docIndex: -1,
    fieldId: "",
  };
}

export type ProgressCount = { done: number; total: number };

/** How many of the given items are done. */
export function countProgress(items: { done: boolean }[]): ProgressCount {
  let done = 0;
  for (const it of items) if (it.done) done++;
  return { done, total: items.length };
}

export type AgreementState = "not_opened" | "in_progress" | "done";

export type AgreementStatus = ProgressCount & {
  index: number;
  name: string;
  opened: boolean;
  state: AgreementState;
  label: string;
};

/**
 * Status of one agreement. An agreement counts as done only after it has been
 * opened, even when it has nothing to fill in.
 */
export function agreementStatus(
  index: number,
  name: string,
  items: { done: boolean }[],
  opened: boolean,
): AgreementStatus {
  const { done, total } = countProgress(items);
  let state: AgreementState;
  let label: string;
  if (!opened) {
    state = "not_opened";
    label = "Not opened";
  } else if (done === total) {
    state = "done";
    label = "Done";
  } else {
    state = "in_progress";
    label = done + " of " + total + " done";
  }
  return { index, name, opened, done, total, state, label };
}

/** The agreement to do next: the first one not opened, else the first not done, else -1. */
export function suggestNextAgreement(statuses: AgreementStatus[]): number {
  const unopened = statuses.find((s) => !s.opened);
  if (unopened) return unopened.index;
  const notDone = statuses.find((s) => s.state !== "done");
  if (notDone) return notDone.index;
  return -1;
}

/** Items of every agreement, in order, followed by the consent box. */
export function packageChecklist(
  documents: SignDocument[],
  values: Record<string, SignFieldValue>,
  marks: SignAppliedMark[],
  consented: boolean,
  scopePerAgreement: boolean,
  clientIndex?: number,
): AgreementItem[] {
  const items: AgreementItem[] = [];
  documents.forEach((doc, i) => {
    items.push(...checklistForFields(doc.fields, values, marks, i, scopePerAgreement, clientIndex));
  });
  items.push(consentItem(consented));
  return items;
}

export type FinishBlock =
  | { kind: "unopened"; docIndex: number }
  | { kind: "item"; item: AgreementItem };

/**
 * What stops the client finishing a package with several agreements: an
 * agreement not opened yet, or the first item still to complete. Null when
 * everything is ready.
 */
export function firstFinishBlock(
  statuses: AgreementStatus[],
  items: AgreementItem[],
): FinishBlock | null {
  const unopened = statuses.find((s) => !s.opened);
  const missing = items.find((it) => !it.done) || null;
  if (unopened && (!missing || missing.docIndex === -1 || unopened.index <= missing.docIndex)) {
    return { kind: "unopened", docIndex: unopened.index };
  }
  if (missing) return { kind: "item", item: missing };
  return null;
}

function openedKey(code: string): string {
  return "signing.openedAgreements." + code;
}

export function readOpenedAgreements(code: string, count: number): Set<number> {
  const out = new Set<number>();
  try {
    const raw = window.sessionStorage.getItem(openedKey(code));
    if (!raw) return out;
    const arr = JSON.parse(raw);
    if (Array.isArray(arr)) {
      for (const n of arr) if (typeof n === "number" && n >= 0 && n < count) out.add(n);
    }
  } catch {
    // Storage unavailable: opened agreements are remembered on this page only.
  }
  return out;
}

export function writeOpenedAgreements(code: string, opened: Set<number>) {
  try {
    window.sessionStorage.setItem(openedKey(code), JSON.stringify([...opened].sort((a, b) => a - b)));
  } catch {
    // ignore
  }
}

/** "Agreement 2 of 3" */
export function agreementPosition(index: number, total: number): string {
  return "Agreement " + (index + 1) + " of " + total;
}
