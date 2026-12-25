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

/**
 * Date boxes where the signer pressed a key that edits the date by keyboard
 * (a digit, Backspace, Delete, ArrowUp or ArrowDown without Alt) and the
 * matching change has not arrived yet.
 *
 * The browser calendar changes a date input's value while it is still open:
 * in desktop Chrome, moving to the next or previous month, or moving the
 * highlighted day with the arrow keys, updates the value straight away and
 * fires only an input event. Phone wheel and dialog pickers can also change
 * the value step by step. None of these send a keydown to the input, so a
 * change that follows an editing key is typing, and any other change comes
 * from the picker. Alt+ArrowDown opens the calendar without changing the
 * value, so it is not counted as typing.
 */
const keyboardEditPending = new Set<string>();

export function noteDateKeyDown(
  fieldId: string,
  e: { key: string; altKey?: boolean; ctrlKey?: boolean; metaKey?: boolean },
) {
  if (e.altKey || e.ctrlKey || e.metaKey) return;
  const k = e.key;
  if (/^[0-9]$/.test(k) || k === "Backspace" || k === "Delete" || k === "ArrowUp" || k === "ArrowDown") {
    keyboardEditPending.add(fieldId);
  }
}

/** True when the date change just made came from keyboard typing or arrow keys. */
export function takeDateKeyboardEdit(fieldId: string): boolean {
  const had = keyboardEditPending.has(fieldId);
  keyboardEditPending.delete(fieldId);
  return had;
}

export function forgetDateKeyboardEdit(fieldId: string) {
  keyboardEditPending.delete(fieldId);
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
