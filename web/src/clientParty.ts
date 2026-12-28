// Shared multi-client party helpers for template editing, previews, package drafting and signing.

export const MAX_CLIENT_COUNT = 10;

export function isCompanyParty(party?: string): boolean {
  return (party || "").trim().toLowerCase() === "company";
}

/**
 * Returns:
 * - 0 for "company"
 * - 1 for "", "client", or "client:1"
 * - 2..MAX_CLIENT_COUNT for "client:2" .. "client:10"
 */
export function partyClientIndex(party?: string): number {
  const p = (party || "").trim().toLowerCase();
  if (p === "company") return 0;
  if (!p || p === "client" || p === "client:1") return 1;
  if (p.startsWith("client:")) {
    const n = Number(p.slice(7));
    if (Number.isInteger(n) && n >= 1 && n <= MAX_CLIENT_COUNT) return n;
  }
  return 1;
}

export function clientPartyValue(index: number): string {
  if (index <= 1) return "client";
  return `client:${Math.min(index, MAX_CLIENT_COUNT)}`;
}

export function effectiveClientCount(
  clientCount?: number,
  fields?: Array<{ party?: string }>,
): number {
  let n = typeof clientCount === "number" && clientCount >= 1 ? Math.min(Math.floor(clientCount), MAX_CLIENT_COUNT) : 1;
  if (fields) {
    for (const f of fields) {
      const idx = partyClientIndex(f.party);
      if (idx > n) n = idx;
    }
  }
  return n;
}

export function clientRoleName(index: number, roles?: string[]): string {
  if (!roles || index < 1 || index - 1 >= roles.length) return "";
  return (roles[index - 1] || "").trim();
}

export function clientRoleLabel(index: number, roles?: string[], totalClients = 1): string {
  const role = clientRoleName(index, roles);
  if (totalClients <= 1 && index <= 1) {
    return role ? `Client (${role})` : "Client";
  }
  return role ? `Client ${index} (${role})` : `Client ${index}`;
}

export function partyBadgeText(party?: string, roles?: string[], totalClients = 1): string {
  if (isCompanyParty(party)) return "Business";
  return clientRoleLabel(partyClientIndex(party), roles, totalClients);
}

/**
 * Distinct CSS tone key per signer. Never used alone without text labels.
 */
export function partyTone(party?: string): string {
  if (isCompanyParty(party)) return "company";
  const idx = partyClientIndex(party);
  return `c${idx}`;
}

export function orphanedFieldsForCount<T extends { id: string; label?: string; party?: string }>(
  fields: T[],
  newCount: number,
): T[] {
  return fields.filter((f) => partyClientIndex(f.party) > newCount);
}

export function pageInitialsFieldId(clientIndex: number): string {
  return clientIndex <= 1 ? "page-initials" : `page-initials:${clientIndex}`;
}

export function pageInitialsClientIndex(fieldId: string): number {
  if (fieldId === "page-initials" || fieldId === "page-initials:1") return 1;
  if (fieldId.startsWith("page-initials:")) {
    const n = Number(fieldId.slice("page-initials:".length));
    if (Number.isInteger(n) && n >= 1 && n <= MAX_CLIENT_COUNT) return n;
  }
  return 0;
}

export function markBelongsToClient(
  mark: { fieldId: string; clientIndex?: number },
  fields: Array<{ id: string; party?: string }>,
  clientIndex: number,
): boolean {
  if (typeof mark.clientIndex === "number" && mark.clientIndex > 0) {
    return mark.clientIndex === clientIndex;
  }
  const pi = pageInitialsClientIndex(mark.fieldId);
  if (pi > 0) return pi === clientIndex;
  const f = fields.find((x) => x.id === mark.fieldId);
  if (f) return partyClientIndex(f.party) === clientIndex;
  return clientIndex === 1;
}

export function mergeTemplateClientRoles(
  templates: Array<{ clientCount?: number; clientRoles?: string[]; fields?: Array<{ party?: string }> }>,
): { count: number; roles: string[] } {
  let count = 1;
  for (const t of templates) {
    const n = effectiveClientCount(t.clientCount, t.fields);
    if (n > count) count = n;
  }
  const roles = Array.from({ length: count }, () => "");
  for (const t of templates) {
    for (let i = 0; i < count; i++) {
      if (!roles[i]) {
        const r = clientRoleName(i + 1, t.clientRoles);
        if (r) roles[i] = r;
      }
    }
  }
  return { count, roles };
}
