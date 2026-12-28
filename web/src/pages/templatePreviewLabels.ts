// Small pure helpers for the public template preview page and the Share preview control.

export const PREVIEW_TYPE_WORDS: Record<string, string> = {
  multiline: "Long answer",
  short: "Short answer",
  fullname: "Full name",
  location: "Address or place",
  date: "Date",
  idpassport: "ID or passport number",
  phone: "Phone number",
  email: "Email address",
  number: "Number",
  dropdown: "Choose one",
  radio: "Choose one",
  checkbox: "Tick box",
  initials: "Initials",
  signature: "Signature",
  signername: "Signer's name",
  signertitle: "Signer's title",
};

export function previewFieldLabel(f: { label?: string; type: string }): string {
  const label = (f.label || "").trim();
  return label || PREVIEW_TYPE_WORDS[f.type] || "Field";
}

import { partyBadgeText } from "../clientParty";

export function previewPartyWords(party?: string, clientRoles?: string[], clientCount = 1): string {
  return partyBadgeText(party, clientRoles, clientCount);
}

export function previewCornerWords(corner?: string): string {
  const map: Record<string, string> = {
    "bottom-right": "bottom right",
    "bottom-left": "bottom left",
    "top-right": "top right",
    "top-left": "top left",
  };
  return map[(corner || "bottom-right").toLowerCase()] || "bottom right";
}

/** True when the editor holds changes to this saved template that are not saved yet. */
export function templateHasUnsavedEdits(
  current: Record<string, unknown> & { id?: string },
  saved: Record<string, unknown> & { id?: string },
): boolean {
  if (!saved.id || current.id !== saved.id) return false;
  const keys = [
    "name",
    "headerHtml",
    "bodyHtml",
    "footerHtml",
    "fields",
    "clientCount",
    "clientRoles",
    "requireInitialsEveryPage",
    "initialsCorner",
    "excludeFinalSignaturePage",
  ];
  return JSON.stringify(keys.map((k) => current[k])) !== JSON.stringify(keys.map((k) => saved[k]));
}
