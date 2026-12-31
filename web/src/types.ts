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
  logoKey?: string;
  handle?: string;
  website?: string;
};

export type Field = {
  id: string;
  type: string;
  label: string;
  party: string;
  maxLength: number;
  options?: string[];
  safeForAutoSign: boolean;
  phoneFormat?: "" | "international" | "local";
  autoFillSigningDate?: boolean;
  placed?: boolean;
  placeDx?: number;
  placeDy?: number;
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
  companySignerId?: string;
  autoSign: boolean;
  expiryDays: number;
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  excludeFinalSignaturePage: boolean;
  fields: Field[];
  publishState?: string;
  saveAsDraft?: boolean;
  publicId?: string;
  handle?: string;
  publicProfile?: boolean;
  category?: string;
  summary?: string;
  sourceKind?: string;
  sourceName?: string;
  sourceUrl?: string;
  license?: string;
  allowComments?: boolean;
  currentVersion?: number;
  currentVersionMajor?: number;
  currentVersionMinor?: number;
  currentVersionLabel?: string;
  publishedVersion?: number;
  publishedVersionLabel?: string;
  openCommentCount?: number;
};

export type TemplateVersion = {
  templateId: string;
  businessId: string;
  versionNumber: number;
  major: number;
  minor: number;
  label: string;
  changeKind?: string;
  note?: string;
  restoredFrom?: number;
  name: string;
  kind: string;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  fields: Field[];
  clientCount?: number;
  clientRoles?: string[];
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  excludeFinalSignaturePage: boolean;
  createdBy: string;
  createdByName: string;
  createdAt: string;
};

export type CommentAnchor = {
  type: "document" | "block" | "selection";
  part?: "headerHtml" | "bodyHtml" | "footerHtml";
  blockIndex?: number;
  quote?: string;
  contextBefore?: string;
  contextAfter?: string;
  startOffset?: number;
  endOffset?: number;
};

export type CommentReply = {
  id: string;
  authorId: string;
  authorName: string;
  body: string;
  createdAt: string;
};

export type TemplateComment = {
  id: string;
  businessId: string;
  templateId: string;
  versionNumber: number;
  versionLabel: string;
  kind: "comment" | "suggestion";
  anchor: CommentAnchor;
  body: string;
  suggestionText?: string;
  appliedText?: string;
  status: "open" | "resolved" | "accepted" | "rejected" | "reworded";
  authorId: string;
  authorName: string;
  createdAt: string;
  updatedAt: string;
  decidedBy?: string;
  decidedByName?: string;
  decidedAt?: string;
  decisionNote?: string;
  replies?: CommentReply[];
  outdated?: boolean;
};

export type TemplateAuditEvent = {
  id: string;
  businessId: string;
  templateId: string;
  action: string;
  actorId: string;
  actorName: string;
  versionNumber?: number;
  versionLabel?: string;
  commentId?: string;
  details?: Record<string, unknown>;
  createdAt: string;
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
  deviceName?: string;
  deviceKind?: "computer" | "mobile" | "tablet" | "app" | "unknown";
  current?: boolean;
};

export type SpecimenVersion = {
  version: number;
  action: string;
  createdAt: string;
  actorName: string;
};

export const FIELD_TYPES: [string, string][] = [
  ["signature", "Signature"],
  ["initials", "Initials"],
  ["signername", "Signer's name"],
  ["signertitle", "Signer's title"],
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
];

export const SIGNING_FIELD_TYPES: [string, string][] = FIELD_TYPES.filter(([id]) => id === "signature" || id === "initials" || id === "signername" || id === "signertitle");
export const INPUT_FIELD_TYPES: [string, string][] = FIELD_TYPES.filter(([id]) => id !== "signature" && id !== "initials" && id !== "signername" && id !== "signertitle");

// Short line shown under each role picker. Keep in step with /help/roles.
export const ROLE_DESCRIPTIONS: Record<string, string> = {
  Admin: "Admin: runs the business, including the team, roles, job titles, settings and API keys. Needs 2FA.",
  Manager: "Manager: creates and edits templates, and creates and sends packages, including ones other people made. Needs 2FA.",
  Filer: "Filer: creates packages from any template, sends the ones they made, sees every package and can move packages to Trash. Needs 2FA.",
  Clerk: "Clerk: creates packages from templates their job title can use, and sends the packages they made.",
};

export type ClientContact = {
  id: string;
  name: string;
  role?: string;
  email?: string;
  phone?: string;
};

export type ClientField = {
  id: string;
  key: string;
  label: string;
  value: string;
  sensitive?: boolean;
  masked?: boolean;
  current: boolean;
  sourceKind: "package" | "manual" | "ai_approved" | string;
  sourcePackageId?: string;
  sourcePackageName?: string;
  sourceActorId?: string;
  sourceActorName?: string;
  recordedAt: string;
};

export type ClientPackageLink = {
  packageId: string;
  packageName: string;
  clientIndex: number;
  status: string;
  updatedAt: string;
  linkedAt: string;
};

export type ClientMergeRef = {
  mergeId: string;
  sourceClientId: string;
  sourceName: string;
  mergedBy: string;
  mergedByName: string;
  mergedAt: string;
  undone?: boolean;
  undoneAt?: string;
};

export type ClientRecord = {
  id: string;
  businessId: string;
  kind: "person" | "company";
  status: string;
  displayName: string;
  needsName?: boolean;
  email?: string;
  phone?: string;
  companyName?: string;
  contacts?: ClientContact[];
  tags?: string[];
  notes?: string;
  fields?: ClientField[];
  packageLinks?: ClientPackageLink[];
  merges?: ClientMergeRef[];
  createdBy?: string;
  createdByName?: string;
  hiddenAt?: string;
  hiddenByName?: string;
  hiddenByRole?: string;
  createdAt: string;
  updatedAt: string;
  lastActivityAt: string;
};

export type ClientHistoryEvent = {
  id: string;
  action: string;
  actorName?: string;
  actorRole?: string;
  fieldLabel?: string;
  summary: string;
  createdAt: string;
};

export type ClientSuggestion = {
  id: string;
  kind: "tidy_phone" | "tidy_email" | "tidy_name" | "merge_duplicate" | "add_tag";
  title: string;
  reason: string;
  source: "rule" | "ai";
  clientId: string;
  clientName: string;
  otherClientId?: string;
  otherName?: string;
  proposedValue?: string;
  proposedTags?: string[];
};

export type ClientTidyItem = {
  id: string;
  kind: "format" | "merged" | "flagged";
  clientId: string;
  clientName: string;
  sourceClientId?: string;
  sourceName?: string;
  mergeId?: string;
  summary: string;
  reason?: string;
  undone?: boolean;
};

export type ClientTidyReport = {
  lastRunAt?: string;
  nextRunAt?: string;
  status: string;
  message?: string;
  justRan?: boolean;
  formattedCount: number;
  mergedCount: number;
  flaggedCount: number;
  items: ClientTidyItem[];
};

export type ClientsAIConsent = {
  enabled: boolean;
  decided: boolean;
  canChange: boolean;
  changedByName?: string;
  changedAt?: string;
  message?: string;
};

export type ClientsOrganizeSummary = {
  people: number;
  companies: number;
  missingEmail: number;
  missingPhone: number;
  waitingToSign: number;
  signedAgreements: number;
  possibleDuplicates: number;
};

export type ClientsComparePair = {
  clientId: string;
  clientName: string;
  otherClientId: string;
  otherName: string;
  shared: string[];
  differences: string[];
};

export type ClientsAutofillSuggestion = {
  id: string;
  clientId: string;
  clientName: string;
  field: string;
  proposedValue: string;
  sourceClientId: string;
  sourceName: string;
  reason: string;
};

export type ClientsOrganizeResult = {
  enabled: boolean;
  message?: string;
  summary: ClientsOrganizeSummary;
  comparisons: ClientsComparePair[];
  autofill: ClientsAutofillSuggestion[];
};
