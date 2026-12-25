// A "signed in" hint for the public pages. It holds no secret: only the
// value "1", meaning this browser was signed in the last time Signing.co.za
// checked. The session itself stays in HttpOnly cookies. The hint lets the
// top bar show "Dashboard" straight away, before the sign-in check answers,
// so a signed-in person does not see "Sign in" flash first. It is removed
// when the check says the browser is signed out, and when the person logs out.
export const SIGNED_IN_HINT_KEY = "signing-signed-in";

export function readSignedInHint(): boolean {
  try {
    return window.localStorage.getItem(SIGNED_IN_HINT_KEY) === "1";
  } catch {
    return false;
  }
}

export function writeSignedInHint(signedIn: boolean): void {
  try {
    if (signedIn) window.localStorage.setItem(SIGNED_IN_HINT_KEY, "1");
    else window.localStorage.removeItem(SIGNED_IN_HINT_KEY);
  } catch {
    // Storage can be blocked. The page still works from the sign-in check.
  }
}
