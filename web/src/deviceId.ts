// A random id kept by this browser so sign-ins from the same browser can be
// grouped on the Active sessions page, and a new sign-in can replace this
// browser's earlier session. It is not a secret and is never used to sign in.
const COOKIE = "signing_device";
const STORE = "signing_device";

function readCookie(): string {
  const m = document.cookie.match(/(?:^|;\s*)signing_device=([a-f0-9]{32})(?:;|$)/);
  return m ? m[1] : "";
}

function randomId(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

export function ensureDeviceId(): void {
  try {
    let id = readCookie();
    if (!id) {
      try {
        const saved = localStorage.getItem(STORE) || "";
        if (/^[a-f0-9]{32}$/.test(saved)) id = saved;
      } catch {
        // Storage can be blocked; fall through to a new id.
      }
    }
    if (!id) id = randomId();
    const secure = location.protocol === "https:" ? "; Secure" : "";
    document.cookie = `${COOKIE}=${id}; Path=/; Max-Age=34560000; SameSite=Lax${secure}`;
    try {
      localStorage.setItem(STORE, id);
    } catch {
      // Ignore blocked storage.
    }
  } catch {
    // Without a device id the server still groups by browser, system and IP.
  }
}
