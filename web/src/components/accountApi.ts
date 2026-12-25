// Small request helper for the disable and re-enable screens.
// It keeps the HTTP status and error code, which the shared api() helper drops.
import { resolveApiUrl } from "../api";

let csrf = "";

async function csrfToken(): Promise<string> {
  if (csrf) return csrf;
  const res = await fetch(resolveApiUrl("/v1/auth/csrf"), { credentials: "include" });
  const body = (await res.json()) as { csrf?: string };
  csrf = body.csrf || "";
  return csrf;
}

export type ApiResult<T> = { ok: boolean; status: number; data: T & { error?: string; code?: string } };

export async function accountRequest<T>(path: string, init: { method?: string; body?: unknown } = {}): Promise<ApiResult<T>> {
  const method = (init.method || "GET").toUpperCase();
  const headers = new Headers();
  if (method !== "GET") {
    headers.set("X-CSRF-Token", await csrfToken());
    headers.set("Content-Type", "application/json");
  }
  const res = await fetch(resolveApiUrl(path), {
    method,
    headers,
    credentials: "include",
    body: init.body === undefined ? undefined : JSON.stringify(init.body),
  });
  const text = await res.text();
  let data = {} as T & { error?: string; code?: string; csrf?: string };
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    data = {} as typeof data;
  }
  if (data.csrf) csrf = data.csrf;
  return { ok: res.ok, status: res.status, data };
}

/** Codes from an authenticator app are 6 digits. Spare codes are 8 letters or digits. */
export function cleanAccountCode(raw: string): string {
  return raw.replace(/[^0-9a-zA-Z]/g, "").slice(0, 8);
}
