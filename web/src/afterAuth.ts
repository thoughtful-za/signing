const KEY = "signing.afterAuth";

// Only this in-app page may be requested after sign-in or sign-up.
export function rememberAfterAuth(next: string | null) {
  try {
    if (next === "/app/signed") localStorage.setItem(KEY, next);
  } catch {
    /* storage unavailable */
  }
}

function wanted(): boolean {
  try {
    return localStorage.getItem(KEY) === "/app/signed";
  } catch {
    return false;
  }
}

export function afterAuthPath(fallback: string): string {
  if (fallback !== "/app") return fallback;
  return wanted() ? "/app/signed" : fallback;
}

export function afterAuthQuery(path: string): string {
  return wanted() ? path + "?next=/app/signed" : path;
}

export function clearAfterAuth() {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
}
