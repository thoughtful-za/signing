export const SHORT_HANDLE_MESSAGE = "Short handles (under 6 characters) are premium and coming soon.";

export const HANDLE_HELP =
  "Use lowercase letters a-z, numbers 0-9 and single dashes (-). Start with a letter and don't end with a dash. Use at least 6 characters, up to 100 or the length of the full name, whichever is smaller.";

export function normalizeHandle(raw: string): string {
  return raw.trim().toLowerCase();
}

export function handleProblem(raw: string, name: string, kind: "business" | "template"): string {
  const h = normalizeHandle(raw);
  if (!h) return "";
  if (!/^[a-z0-9-]+$/.test(h)) return "Use only letters a-z, numbers 0-9 and dashes (-).";
  if (/^[0-9]/.test(h)) return "A handle can't start with a number. Start with a letter.";
  if (h.startsWith("-")) return "A handle can't start with a dash.";
  if (h.endsWith("-")) return "A handle can't end with a dash.";
  if (h.includes("--")) return "A handle can't contain two dashes in a row.";
  if (h.length < 6) return SHORT_HANDLE_MESSAGE;
  if (h.length > 100) return "A handle can be at most 100 characters long.";
  const limit = Array.from(name.trim()).length;
  if (limit > 0 && h.length > limit) {
    if (limit < 6) return "The " + kind + " name has only " + limit + " characters, and a handle needs at least 6. Use a longer " + kind + " name to add a handle.";
    return "A handle can't be longer than the " + kind + " name (" + limit + " characters).";
  }
  return "";
}

export function suggestHandle(name: string): string {
  const limit = Math.min(100, Array.from(name.trim()).length);
  const s = name.toLowerCase().trim().replace(/[^a-z0-9]+/g, "-").replace(/^[^a-z]+/, "");
  const cut = s.slice(0, limit).replace(/-+$/, "");
  if (cut.length >= 6) return cut;
  return limit >= 8 ? "template" : "";
}
