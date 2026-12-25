import { normalizePhone, validateFullName } from "../validate";
import {
  LinkFailureKind,
  SignAppliedMark,
  SignDocument,
  SignField,
  SignFieldValue,
} from "./types";

const EMAIL_RE = /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/;
const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const NUMBER_RE = /^-?\d+(?:[.,]\d+)?$/;

export function isCompanyParty(party?: string): boolean {
  return (party || "").trim().toLowerCase() === "company";
}

export function isMarkType(type: string): boolean {
  return type === "signature" || type === "initials";
}

export function isClientEditableField(field: SignField, fv?: SignFieldValue): boolean {
  if (isCompanyParty(field.party)) return false;
  if (isMarkType(field.type)) return false;
  if (fv?.locked) return false;
  return true;
}

export function isClientMarkField(field: SignField): boolean {
  if (isCompanyParty(field.party)) return false;
  return isMarkType(field.type);
}

/**
 * Validates a 13-digit South African ID number (YYMMDD calendar date + Luhn checksum).
 */
export function isValidSouthAfricanID(raw: string): boolean {
  const digits = raw.replace(/\s+/g, "");
  if (!/^\d{13}$/.test(digits)) return false;

  const mm = Number(digits.slice(2, 4));
  const dd = Number(digits.slice(4, 6));
  if (mm < 1 || mm > 12 || dd < 1 || dd > 31) return false;
  const maxDays = [31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][mm - 1];
  if (dd > maxDays) return false;

  let sum = 0;
  for (let i = 0; i < 13; i++) {
    let d = Number(digits[i]);
    if (i % 2 === 1) {
      d *= 2;
      if (d > 9) d -= 9;
    }
    sum += d;
  }
  return sum % 10 === 0;
}

/**
 * Validates either a 13-digit South African ID number or a passport number (6 to 15 letters/digits).
 */
export function validateIdOrPassport(raw: string): string | null {
  const cleaned = raw.trim().replace(/[\s-]+/g, "");
  if (!cleaned) return "Enter your SA ID number or passport number.";
  if (/^\d+$/.test(cleaned)) {
    if (cleaned.length === 13) {
      return isValidSouthAfricanID(cleaned)
        ? null
        : "That 13-digit South African ID number does not look valid. Please check the digits.";
    }
    if (cleaned.length >= 6 && cleaned.length <= 15) {
      return "A South African ID number must be 13 digits. If this is a passport number, include its letters.";
    }
    return "Enter a 13-digit SA ID number or a passport number (6 to 15 letters and numbers).";
  }
  if (/^[A-Za-z0-9]{6,15}$/.test(cleaned)) {
    return null;
  }
  return "Enter a 13-digit SA ID number or a passport number (6 to 15 letters and numbers).";
}

export function validatePhoneField(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return "Enter a valid phone number.";
  const e164 = trimmed.startsWith("+")
    ? "+" + trimmed.replace(/\D/g, "")
    : normalizePhone("+27", trimmed);
  const digits = e164.replace(/\D/g, "");
  if (digits.length < 9 || digits.length > 15) {
    return "Enter a valid phone number, such as +27 82 123 4567.";
  }
  return null;
}

/**
 * Validates a client field value and returns a plain South African English error message or null.
 */
export function validateSignField(field: SignField, rawValue: string): string | null {
  const val = (rawValue || "").trim();
  const required = field.required !== false;

  if (field.type === "checkbox") {
    if (required && val !== "true" && val !== "yes" && val !== "1") {
      return 'Tick "' + field.label + '" to continue.';
    }
    return null;
  }

  if (!val) {
    return required ? 'Please complete "' + field.label + '".' : null;
  }

  if (field.maxLength && field.maxLength > 0 && [...val].length > field.maxLength) {
    return "Keep this to " + field.maxLength + " characters or fewer.";
  }

  switch (field.type) {
    case "fullname":
      return validateFullName(val);
    case "email":
      return EMAIL_RE.test(val) ? null : "Enter a valid email address, such as name@example.co.za.";
    case "phone":
      return validatePhoneField(val);
    case "idpassport":
      return validateIdOrPassport(val);
    case "date": {
      if (!DATE_RE.test(val)) return "Choose a valid date (YYYY-MM-DD).";
      const [y, m, d] = val.split("-").map(Number);
      const dt = new Date(Date.UTC(y, m - 1, d));
      if (dt.getUTCFullYear() !== y || dt.getUTCMonth() !== m - 1 || dt.getUTCDate() !== d) {
        return "Choose a valid calendar date.";
      }
      return null;
    }
    case "number":
      return NUMBER_RE.test(val.replace(/\s+/g, "")) ? null : "Enter a valid number.";
    case "dropdown":
    case "radio":
      if (field.options && field.options.length > 0 && !field.options.includes(val)) {
        return "Choose one of the listed options.";
      }
      return null;
    case "location":
      return val.length < 2 ? "Enter your address or city." : null;
    default:
      return null;
  }
}

export type ChecklistItem = {
  id: string;
  domId: string;
  label: string;
  kind: "field" | "initials" | "signature" | "consent";
  done: boolean;
  error?: string | null;
};

export function computeSigningChecklist(
  documents: SignDocument[],
  values: Record<string, SignFieldValue>,
  marks: SignAppliedMark[],
  consented: boolean,
): ChecklistItem[] {
  const items: ChecklistItem[] = [];
  const appliedByField = new Map<string, SignAppliedMark>();
  for (const m of marks) {
    appliedByField.set(m.fieldId, m);
  }

  const seenFields = new Set<string>();

  for (const doc of documents) {
    for (const f of doc.fields) {
      if (seenFields.has(f.id)) continue;
      seenFields.add(f.id);

      if (isClientEditableField(f, values[f.id])) {
        const val = values[f.id]?.value || "";
        const err = validateSignField(f, val);
        const required = f.required !== false;
        if (required || val.trim() !== "") {
          items.push({
            id: f.id,
            domId: "sign-field-" + f.id,
            label: f.label,
            kind: "field",
            done: err === null && (!required || val.trim() !== ""),
            error: err,
          });
        }
      } else if (isClientMarkField(f)) {
        const mark = appliedByField.get(f.id);
        items.push({
          id: f.id,
          domId: "sign-field-" + f.id,
          label: f.label,
          kind: f.type === "initials" ? "initials" : "signature",
          done: Boolean(mark),
        });
      }
    }
  }

  items.push({
    id: "__consent__",
    domId: "sign-consent-box",
    label: "Agree to sign electronically",
    kind: "consent",
    done: consented,
  });

  return items;
}

export function classifyOpenError(
  status: number,
  message: string,
  code?: string,
): { kind: LinkFailureKind; title: string; detail: string } {
  const lower = (message || "").toLowerCase();
  const c = (code || "").toLowerCase();

  if (c === "pin_required" || c === "invalid_pin" || lower.includes("pin")) {
    return {
      kind: "pin_required",
      title: "Enter your PIN to open this agreement",
      detail: "The sender protected this document with a PIN. Enter it below to read and sign.",
    };
  }
  if (
    c === "legacy_package" ||
    lower.includes("older version") ||
    lower.includes("immutable document snapshot")
  ) {
    return {
      kind: "legacy",
      title: "This signing link needs to be sent again",
      detail:
        "This link was made with an older version of Signing.co.za. Please ask the person who sent it to create and send you a fresh link.",
    };
  }
  if (c === "expired" || lower.includes("expired")) {
    return {
      kind: "expired",
      title: "This signing link has expired",
      detail:
        "For your security, signing links close after their expiry date. Please ask the person who sent this link to send you a fresh one.",
    };
  }
  if (c === "declined" || lower.includes("declined")) {
    return {
      kind: "declined",
      title: "This agreement was declined",
      detail:
        "This document is no longer open for signing. Contact the sender if you need a revised agreement.",
    };
  }
  if (
    c === "deleted" ||
    lower.includes("no longer available") ||
    lower.includes("cancelled") ||
    lower.includes("deleted")
  ) {
    return {
      kind: "deleted",
      title: "This document is no longer available",
      detail:
        "The sender removed or cancelled this signing package. Contact them if you still need to sign.",
    };
  }
  if (status === 404 || lower.includes("not valid") || lower.includes("not found")) {
    return {
      kind: "invalid",
      title: "We could not find this signing link",
      detail:
        "Check that you opened the full link from your email or WhatsApp message, or ask the sender to share it again.",
    };
  }
  return {
    kind: "network",
    title: "We could not load this document right now",
    detail:
      message ||
      "Check your internet connection and try again. Nothing has been lost.",
  };
}
