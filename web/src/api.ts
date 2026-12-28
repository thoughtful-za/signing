let csrf = "";

export class ApiError extends Error {
  status: number;
  code?: string;
  problems?: string[];

  constructor(message: string, status: number, code?: string, problems?: string[]) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.problems = problems;
  }
}

export const TWO_FA_REQUIRED_EVENT = "signing:2fa-required";

export type TwoFARequiredDetail = { message: string; path: string };

/**
 * True when a 2fa_required error is about another person (a member whose role is
 * being changed, or whose Specimen is being enabled), not the signed-in user.
 */
export function isOtherPerson2FA(message: string): boolean {
  const m = (message || "").toLowerCase();
  return m.includes("this member must enable 2fa") || m.includes("the member must enable 2fa");
}

export function is2FARequiredError(err: unknown): boolean {
  if (!err || typeof err !== "object") return false;
  const e = err as { code?: string; message?: string };
  if (typeof e.code === "string" && e.code.toLowerCase() === "2fa_required") {
    return true;
  }
  const msg = typeof e.message === "string" ? e.message.toLowerCase() : "";
  return msg.includes("enable 2fa before creating a business") || msg.includes("2fa_required");
}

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

export async function ensureCSRF(): Promise<string> {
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
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text) as Record<string, unknown>;
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const message = typeof data.error === "string" && data.error ? data.error : "Request failed";
    const code = typeof data.code === "string" ? data.code : undefined;
    const problems = Array.isArray(data.problems) ? data.problems.filter((p): p is string => typeof p === "string") : undefined;
    const err = new ApiError(message, res.status, code, problems);
    if (typeof window !== "undefined") {
      const lower = (code || "").toLowerCase();
      if (res.status === 403 && lower === "2fa_pending") {
        // The session is signed in but still waiting for the authenticator code.
        if (!window.location.pathname.startsWith("/login")) {
          window.location.assign("/login?step=2fa");
        }
      } else if (lower === "2fa_required") {
        window.dispatchEvent(
          new CustomEvent(TWO_FA_REQUIRED_EVENT, {
            detail: { message, path: path },
          }),
        );
      }
    }
    throw err;
  }
  if (typeof data.csrf === "string" && data.csrf) csrf = data.csrf;
  return data as T;
}

export function setCSRF(token: string) {
  if (token) csrf = token;
}

export function resetCSRF() {
  csrf = "";
}
