const KEY = "signing.afterAuth";

const SAFE_DOC_LIB_RE = /^\/(?:doc|lib)\/[a-z0-9-]+(?:\/[a-z0-9-]+)?(?:\?copy=1)?$/;

function isAllowedNext(next: string | null): next is string {
  if (!next) return false;
  if (next === "/app/signed") return true;
  return SAFE_DOC_LIB_RE.test(next);
}

// Only approved in-app paths may be requested after sign-in or sign-up.
export function rememberAfterAuth(next: string | null) {
  try {
    if (isAllowedNext(next)) localStorage.setItem(KEY, next);
  } catch {
    /* storage unavailable */
  }
}

function storedNext(): string | null {
  try {
    const v = localStorage.getItem(KEY);
    return isAllowedNext(v) ? v : null;
  } catch {
    return null;
  }
}

export function afterAuthPath(fallback: string): string {
  if (fallback !== "/app") return fallback;
  return storedNext() || fallback;
}

export function afterAuthQuery(path: string): string {
  const next = storedNext();
  return next ? path + "?next=" + encodeURIComponent(next) : path;
}

export function clearAfterAuth() {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}
