export type User = {
  id: string;
  fullName: string;
  email: string;
  phone: string;
  emailVerified: boolean;
  phoneVerified: boolean;
  totpEnabled: boolean;
};

export type Member = {
  businessId: string;
  userId: string;
  name: string;
  title: string;
  role: string;
  status: string;
  specimenEnabled: boolean;
  /** True when a signature picture is saved for this business. */
  specimenSignatureSaved?: boolean;
  /** True when an initials picture is saved for this business. */
  specimenInitialsSaved?: boolean;
};

export type Business = {
  id: string;
  name: string;
  defaultExpiryDays: number;
  require2faAll: boolean;
  retentionMonths: number;
  brandColor: string;
};

export type Field = {
  id: string;
  type: string;
  label: string;
  party: string;
  maxLength: number;
  options?: string[];
  safeForAutoSign: boolean;
  autoFillSigningDate?: boolean;
};

export type Template = {
  id: string;
  name: string;
  kind: string;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  viewableByTitles: string[];
  signingTitles: string[];
  autoSign: boolean;
  expiryDays: number;
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  excludeFinalSignaturePage: boolean;
  fields: Field[];
};

export type Pack = {
  id: string;
  name: string;
  status: string;
  shortCode: string;
  snapshotKey?: string;
  autoSign: boolean;
  autoSignWarning?: string;
  templateIds: string[];
  fields: Record<string, { value: string; locked: boolean }>;
};

export type SessionInfo = {
  id: string;
  deviceLabel: string;
  lastActive: string;
};

export type SpecimenVersion = {
  version: number;
  action: string;
  createdAt: string;
  actorName: string;
};

export const FIELD_TYPES: [string, string][] = [
  ["multiline", "Multi-line Text"],
  ["short", "Short Text"],
  ["fullname", "Full Name"],
  ["location", "Location / City"],
  ["date", "Date"],
  ["idpassport", "ID / Passport Number"],
  ["phone", "Phone"],
  ["email", "Email"],
  ["number", "Number"],
  ["dropdown", "Dropdown / Select"],
  ["radio", "Single-choice Radio"],
  ["checkbox", "Tick / Checkbox"],
  ["initials", "Initials"],
  ["signature", "Signature"],
];

export const ROLE_DESCRIPTIONS: Record<string, string> = {
  Admin: "Full control of the business, settings, team, templates and documents. Needs 2FA.",
  Manager: "Manages team members, templates and signing packages. Needs 2FA.",
  Filer: "Creates and sends signing packages and manages records. Needs 2FA.",
  Clerk: "Sends and tracks signing packages for templates matching their title.",
};
