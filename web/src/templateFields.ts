// Shared helpers for adding fillable input blocks to a template.
// The Template settings "Add fillable input blocks" buttons and the editor
// Insert block "Create a new block" form both use these, so a new block gets
// the same id, party, defaults and settings either way.

import { partyBadgeText, partyClientIndex, clientPartyValue, isCompanyParty } from "./clientParty";
import { Field, FIELD_TYPES } from "./types";
import { isMarkType } from "./markPlace";

export function fieldTypeLabel(type: string): string {
  return FIELD_TYPES.find(([id]) => id === type)?.[1] || type;
}

export function isKnownFieldType(type: string): boolean {
  return FIELD_TYPES.some(([id]) => id === type);
}

/** Keep a new block on the Business side or on a client this template still has. */
export function clampNewFieldParty(party: string, clientCount: number): string {
  if (isCompanyParty(party)) return "company";
  const idx = partyClientIndex(party);
  if (idx > clientCount || idx < 1) return "client";
  return clientPartyValue(idx);
}

/**
 * Default label used when Template settings adds a block: the type name,
 * prefixed with the party when the block is for the Business or when more
 * than one client signs.
 */
export function defaultNewFieldLabel(
  typeLabel: string,
  party: string,
  clientCount: number,
  clientRoles?: string[],
): string {
  if (isCompanyParty(party) || clientCount > 1) {
    return partyBadgeText(party, clientRoles, clientCount) + " " + typeLabel;
  }
  return typeLabel;
}

export type NewTemplateFieldInput = {
  type: string;
  party: string;
  existingCount: number;
  clientCount: number;
  clientRoles?: string[];
  /** When set, this is the block name. When empty, the settings-panel default label is used. */
  name?: string;
  now?: number;
};

/** Build a new template field with the same defaults as Add fillable input blocks. */
export function makeTemplateField(input: NewTemplateFieldInput): Field {
  const type = isKnownFieldType(input.type) ? input.type : "short";
  const clientCount = input.clientCount >= 1 ? input.clientCount : 1;
  const party = type === "signername" || type === "signertitle" ? "company" : clampNewFieldParty(input.party, clientCount);
  const typed = (input.name || "").trim();
  const label = typed || defaultNewFieldLabel(fieldTypeLabel(type), party, clientCount, input.clientRoles);
  const stamp = (input.now ?? Date.now()).toString(36).slice(-4);
  const field: Field = {
    id: `${type}-${stamp}-${input.existingCount + 1}`,
    type,
    label,
    party,
    maxLength: isMarkType(type) || type === "signername" || type === "signertitle" ? 0 : 80,
    safeForAutoSign: type !== "multiline" && !isMarkType(type),
  };
  if (type === "phone") field.phoneFormat = "international";
  if (isMarkType(type)) {
    field.placed = true;
    field.placeDx = 0;
    field.placeDy = 0;
  }
  return field;
}

/** True when header, body or footer HTML still contains this block's code. */
export function fieldCodeInHtml(html: string, id: string): boolean {
  if (!id) return false;
  const esc = id.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return new RegExp("\\{\\{\\s*" + esc + "\\s*\\}\\}|\\[\\[\\s*" + esc + "\\s*\\]\\]").test(html);
}

export function fieldCodeInDocument(
  doc: { headerHtml: string; bodyHtml: string; footerHtml: string },
  id: string,
): boolean {
  return fieldCodeInHtml(doc.headerHtml, id) || fieldCodeInHtml(doc.bodyHtml, id) || fieldCodeInHtml(doc.footerHtml, id);
}

const SHORT_TYPE_NAMES: Record<string, string> = {
  short: "Text",
  multiline: "Multiline",
  fullname: "Name",
  location: "Location",
  date: "Date",
  idpassport: "ID",
  phone: "Phone",
  email: "Email",
  number: "Number",
  dropdown: "Dropdown",
  radio: "Radio",
  checkbox: "Checkbox",
  initials: "Initials",
  signature: "Signature",
  signername: "Signer name",
  signertitle: "Signer title",
};

/** Editor-only chip tag, for example Client/Text or Business/Signing day. */
export function editorPartyTypeTag(partyLabel: string, type: string, signingDay?: boolean): string {
  const t = type === "date" && signingDay ? "Signing day" : SHORT_TYPE_NAMES[type] || type;
  return partyLabel + "/" + t;
}
