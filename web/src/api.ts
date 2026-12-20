let csrf = "";

export function apiBaseUrl(): string {
  const configured = import.meta.env.VITE_API_BASE_URL;
  if (typeof configured === "string" && configured.trim() !== "") {
    return configured.trim().replace(/\/+$/, "");
  }
  return "/api";
}

export function resolveApiUrl(path: string): string {
  const base = apiBaseUrl();
  let suffix = path.startsWith("/") ? path : `/${path}`;
  if (suffix === "/api" || suffix.startsWith("/api/")) {
    suffix = suffix.slice(4) || "/";
  }
  if (suffix === "/") {
    return base;
  }
  return `${base}${suffix}`;
}

async function ensureCSRF(): Promise<string> {
  if (csrf) return csrf;
  const res = await fetch(resolveApiUrl("/v1/auth/csrf"), { credentials: "include" });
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
  const res = await fetch(resolveApiUrl(path), { ...init, headers, credentials: "include" });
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
