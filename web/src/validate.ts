const junk = new Set(["test", "user", "name", "admin", "asdf", "aaaa", "demo", "sample"]);

export function collapseSpace(value: string): string {
  return value.trim().split(/\s+/).join(" ");
}

export function validateFullName(raw: string): string | null {
  const name = collapseSpace(raw);
  const words = name.split(" ").filter(Boolean);
  if (words.length < 2) return "Full name must include at least two words.";
  if (![...name].every((ch) => ch === " " || ch === "-" || ch === "'" || ch === "." || /\p{L}/u.test(ch))) {
    return "Full name may only contain letters, spaces, hyphens, apostrophes and periods.";
  }
  if (words.every((w) => junk.has(w.toLowerCase().replace(/[.\-']/g, "")))) {
    return "Full name must look like a real person's name.";
  }
  return null;
}

export function validateTitle(raw: string): string | null {
  const title = collapseSpace(raw);
  if (title.length < 2 || title.length > 60) return "Title must be 2 to 60 characters.";
  if (![...title].every((ch) => " -/&.,()".includes(ch) || /\p{L}/u.test(ch))) {
    return "Title may only contain letters, spaces and standard title punctuation.";
  }
  return null;
}

export function normalizePhone(countryCode: string, local: string): string {
  const cc = (countryCode || "+27").replace(/[^\d+]/g, "");
  const digits = local.replace(/\D/g, "").replace(/^0/, "");
  const prefix = cc.startsWith("+") ? cc : `+${cc}`;
  return `${prefix}${digits}`;
}

export function validateOTP(code: string): string | null {
  return /^\d{6}$/.test(code) ? null : "Enter the 6-digit code.";
}
