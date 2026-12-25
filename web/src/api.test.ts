import { afterEach, describe, expect, it, vi } from "vitest";
import { api, apiBaseUrl, resetCSRF, resolveApiUrl } from "./api";
import { accountRequest } from "./components/accountApi";

describe("api base url", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("defaults to same-origin /api so session cookies stay on signing.co.za", () => {
    expect(apiBaseUrl()).toBe("/api");
    expect(resolveApiUrl("/v1/auth/csrf")).toBe("/api/v1/auth/csrf");
    expect(resolveApiUrl("/api/v1/auth/me")).toBe("/api/v1/auth/me");
  });

  it("uses VITE_API_BASE_URL for the external REST API host", () => {
    vi.stubEnv("VITE_API_BASE_URL", "https://s.thought.bz/");
    expect(apiBaseUrl()).toBe("https://s.thought.bz");
    expect(resolveApiUrl("/api/v1/businesses")).toBe("https://s.thought.bz/v1/businesses");
    expect(resolveApiUrl("/health")).toBe("https://s.thought.bz/health");
  });
});

describe("shared CSRF between api() and accountRequest()", () => {
  it("accountRequest shares CSRF token with api() so login/magic never diverges", async () => {
    resetCSRF();
    const calls: { url: string; csrf?: string }[] = [];
    const origFetch = globalThis.fetch;
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const headers = new Headers(init?.headers);
      calls.push({ url, csrf: headers.get("X-CSRF-Token") || undefined });
      if (url.endsWith("/v1/auth/csrf")) {
        return new Response(JSON.stringify({ csrf: "tok-shared-1" }), { status: 200 });
      }
      if (url.endsWith("/v1/auth/magic/consume")) {
        return new Response(JSON.stringify({ csrf: "tok-rotated-2", pending2fa: true }), { status: 200 });
      }
      return new Response(JSON.stringify({ ok: true }), { status: 200 });
    }) as typeof fetch;
    try {
      await accountRequest("/v1/auth/magic/consume", { method: "POST", body: { token: "abc" } });
      await api("/api/v1/auth/2fa/login", { method: "POST", body: JSON.stringify({ code: "123456" }) });
      const csrfFetches = calls.filter((c) => c.url.endsWith("/v1/auth/csrf"));
      expect(csrfFetches.length).toBe(1);
      expect(calls.find((c) => c.url.endsWith("/v1/auth/2fa/login"))?.csrf).toBe("tok-rotated-2");
    } finally {
      globalThis.fetch = origFetch;
      resetCSRF();
    }
  });
});
