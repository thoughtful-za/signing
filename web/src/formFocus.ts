// Small focus helpers shared by the sign-up, login, verification and invitation forms.

/** Keep only digits, max 6, so a pasted code like "123 456" or "123-456" works. */
export function cleanOTP(raw: string): string {
  return raw.replace(/\D/g, "").slice(0, 6);
}

function isTextEntry(el: Element | null): boolean {
  if (!el || el === document.body) return false;
  const tag = el.tagName;
  if (tag === "TEXTAREA" || tag === "SELECT") return true;
  if (tag === "INPUT") {
    const type = (el as HTMLInputElement).type;
    return !["button", "submit", "reset", "checkbox", "radio", "file", "hidden", "image"].includes(type);
  }
  return (el as HTMLElement).isContentEditable === true;
}

/**
 * Focus a field unless the user is typing in a different text field.
 * When select is true and the field has a value (an old rejected code), select it
 * so typing replaces it.
 */
export function focusField(el: HTMLElement | null | undefined, select = false): boolean {
  if (!el) return false;
  if ((el as HTMLInputElement).disabled) return false;
  const active = document.activeElement;
  // Only protect another code box the user may be typing in (the other row).
  // Submitting with Enter leaves focus in the phone/email/title field, and moving
  // on to the code box is exactly what should happen after a code is sent.
  if (active !== el && isTextEntry(active) && active instanceof HTMLInputElement && active.autocomplete === "one-time-code") return false;
  el.focus({ preventScroll: true });
  if (select && el instanceof HTMLInputElement && el.value) {
    try {
      el.select();
    } catch {
      /* some input types do not support selection */
    }
  }
  return document.activeElement === el;
}

/** Run focus now and again on the next frame, for inputs that re-render after a state change. */
export function focusSoon(get: () => HTMLElement | null | undefined, select = false): void {
  focusField(get(), select);
  window.requestAnimationFrame(() => focusField(get(), select));
}

/** True on desktop-style devices with a mouse/trackpad, where focusing on open does not pop a keyboard. */
export function isDesktopPointer(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(hover: hover) and (pointer: fine)").matches;
}
