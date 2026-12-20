import { afterEach, describe, expect, it, vi } from "vitest";
import { apiBaseUrl, resolveApiUrl } from "./api";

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
