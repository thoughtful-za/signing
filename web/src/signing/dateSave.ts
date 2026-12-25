import { validateSignField } from "./fieldValidation";
import { SignField } from "./types";

/** Wait this long after the last change before saving a date the signer has not left. */
export const DATE_SAVE_DELAY_MS = 1200;

/**
 * True when a date is complete and safe to save.
 * While a year is typed one digit at a time, the browser reports years such as
 * 0002, 0020 or 0202. Those are never saved. An empty value is left to the
 * normal field validation.
 */
export function dateReadyToSave(field: SignField, raw: string): boolean {
  const val = (raw || "").trim();
  if (!val) return validateSignField(field, val) === null;
  const m = /^(\d{4})-\d{2}-\d{2}$/.exec(val);
  if (!m) return false;
  if (Number(m[1]) < 1000) return false;
  return validateSignField(field, val) === null;
}

function pendingKey(code: string, fieldId: string): string {
  return "signing.pendingDate." + code + "." + fieldId;
}

/** Keep a complete date in this tab until the server confirms it. */
export function writePendingDate(code: string, fieldId: string, value: string) {
  try {
    sessionStorage.setItem(pendingKey(code, fieldId), value);
  } catch {
    // Storage can be unavailable (private mode); the leave-page save still runs.
  }
}

export function readPendingDate(code: string, fieldId: string): string | null {
  try {
    return sessionStorage.getItem(pendingKey(code, fieldId));
  } catch {
    return null;
  }
}

export function clearPendingDate(code: string, fieldId: string) {
  try {
    sessionStorage.removeItem(pendingKey(code, fieldId));
  } catch {
    // ignore
  }
}
