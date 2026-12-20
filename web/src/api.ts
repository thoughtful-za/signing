let csrf = "";

async function ensureCSRF(): Promise<string> {
  if (csrf) return csrf;
  const res = await fetch("/api/v1/auth/csrf", { credentials: "include" });
  const body = (await res.json()) as { csrf: string };
  csrf = body.csrf;
  return csrf;
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method || "GET").toUpperCase();
  const headers = new Headers(init.headers);
  if (method !== "GET" && method !== "HEAD") {
    headers.set("X-CSRF-Token", await ensureCSRF());
    if (!headers.has("Content-Type") && init.body) headers.set("Content-Type", "application/json");
  }
  const res = await fetch(path, { ...init, headers, credentials: "include" });
  const text = await res.text();
  const data = text ? JSON.parse(text) : {};
  if (!res.ok) {
    throw new Error(data.error || "Request failed");
  }
  if (data.csrf) csrf = data.csrf;
  return data as T;
}

export function resetCSRF() {
  csrf = "";
}
