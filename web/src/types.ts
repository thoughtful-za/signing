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
  /** True when the person has turned on 2FA. */
  twoFactorEnabled?: boolean;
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
  clientCount?: number;
  clientRoles?: string[];
  viewableByTitles: string[];
  signingTitles: string[];
  autoSign: boolean;
  expiryDays: number;
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  excludeFinalSignaturePage: boolean;
  fields: Field[];
};

export type PackageClient = {
  index: number;
  role?: string;
  name: string;
  email: string;
  phone: string;
  shortCode?: string;
  pinProtected?: boolean;
  expiresAt?: string;
  consented?: boolean;
  openedAt?: string;
  completedAt?: string;
  declinedAt?: string;
  declineReason?: string;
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
  clientName?: string;
  clientEmail?: string;
  clientPhone?: string;
  clients?: PackageClient[];
  declinedBy?: string;
  declineReason?: string;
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

// Short line shown under each role picker. Keep in step with /help/roles.
export const ROLE_DESCRIPTIONS: Record<string, string> = {
  Admin: "Admin: runs the business, including the team, roles, job titles, settings and API keys. Needs 2FA.",
  Manager: "Manager: creates and edits templates, and creates and sends packages, including ones other people made. Needs 2FA.",
  Filer: "Filer: creates packages from any template, sends the ones they made, sees every package and can move packages to Trash. Needs 2FA.",
  Clerk: "Clerk: creates packages from templates their job title can use, and sends the packages they made.",
};
