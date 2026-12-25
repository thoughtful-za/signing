import { Member } from "./types";

export type TitleAlertInfo = {
  title: string;
  kind: string;
  templateId?: string;
  templateName?: string;
  reason?: string;
  holders?: { userId: string; name: string; specimenEnabled?: boolean }[] | null;
};

export type AlertCase = "specimen_off" | "no_holder" | "viewer";

/**
 * Works out what a Title alert really means. The API now sends "reason", but
 * alerts saved before that field existed have none, so fall back to comparing
 * the alert title with the active team.
 */
export function alertCase(alert: TitleAlertInfo, people: Member[]): AlertCase {
  if (alert.kind === "viewer") return "viewer";
  if (alert.reason === "specimen_off" || alert.reason === "no_holder") return alert.reason;
  const holders = people.filter((p) => p.status === "active" && p.title === alert.title);
  if (holders.length > 0 && !holders.some((p) => p.specimenEnabled)) return "specimen_off";
  return "no_holder";
}

export function alertHolders(alert: TitleAlertInfo, people: Member[]): Member[] {
  return people.filter((p) => p.status === "active" && p.title === alert.title);
}

export function joinNames(names: string[]): string {
  const clean = names.map((n) => (n || "").trim() || "A team member");
  if (clean.length === 0) return "A team member";
  if (clean.length === 1) return clean[0];
  if (clean.length === 2) return clean[0] + " and " + clean[1];
  return clean.slice(0, -1).join(", ") + " and " + clean[clean.length - 1];
}

/** Titles already used on templates, for suggesting a job title. */
export function templateTitles(templates: { signingTitles?: string[] | null; viewableByTitles?: string[] | null; archived?: boolean }[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const t of templates) {
    if (t.archived) continue;
    for (const title of [...(t.signingTitles || []), ...(t.viewableByTitles || [])]) {
      const v = (title || "").trim();
      if (v && !seen.has(v)) {
        seen.add(v);
        out.push(v);
      }
    }
  }
  return out.sort((a, b) => a.localeCompare(b));
}
