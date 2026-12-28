export type MarkKind = "signature" | "initials";
export type MarkMethod = "draw" | "upload" | "typed";

export type SignField = {
  id: string;
  type: string;
  label: string;
  party: string;
  maxLength?: number;
  options?: string[];
  required?: boolean;
  safeForAutoSign?: boolean;
  autoFillSigningDate?: boolean;
  placed?: boolean;
  placeDx?: number;
  placeDy?: number;
  page?: number;
};

export type SignDocument = {
  index?: number;
  templateId: string;
  name: string;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  fields: SignField[];
  clientCount?: number;
  clientRoles?: string[];
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  filename?: string;
  signedPdfAvailable?: boolean;
};

export type SignFieldValue = {
  value: string;
  locked?: boolean;
  filledBy?: string;
};

export type SignAppliedMark = {
  fieldId: string;
  kind: MarkKind;
  method: MarkMethod;
  clientIndex?: number;
  signerName?: string;
  appliedAt?: string;
  imagePng?: string;
  bulk?: boolean;
};

export type SignClientSummary = {
  index: number;
  role?: string;
  name: string;
  status: "waiting" | "opened" | "signed" | "declined" | string;
  completedAt?: string;
  declinedAt?: string;
};

export type SignCurrentClient = {
  index: number;
  role?: string;
  name: string;
  consented: boolean;
  openedAt?: string;
  completedAt?: string;
  declinedAt?: string;
};

export type SignPackageMeta = {
  id: string;
  name: string;
  status: string;
  shortCode: string;
  expiresAt?: string;
  clientName?: string;
  clientEmail?: string;
  clientPhone?: string;
  pinProtected?: boolean;
  consented: boolean;
  redirectUrl?: string;
  message?: string;
  declineReason?: string;
  declinedBy?: string;
  deletedAt?: string | null;
  separateDocumentPdfs?: boolean;
};

export type SignPayload = {
  package: SignPackageMeta;
  business: {
    name: string;
    brandColor?: string;
    hasLogo?: boolean;
  };
  documents: SignDocument[];
  values: Record<string, SignFieldValue>;
  marks: SignAppliedMark[];
  clients?: SignClientSummary[];
  currentClient?: SignCurrentClient;
  maskedFields?: string[];
  /** True when codes may use a block from another agreement, as the PDF does. */
  packageBlockLookup?: boolean;
};

export type LinkFailureKind =
  | "pin_required"
  | "invalid"
  | "expired"
  | "declined"
  | "deleted"
  | "legacy"
  | "network";

function asRecord(v: unknown): Record<string, unknown> {
  return v && typeof v === "object" ? (v as Record<string, unknown>) : {};
}

function asString(v: unknown, fallback = ""): string {
  return typeof v === "string" ? v : fallback;
}

function normalizeField(raw: unknown): SignField {
  const r = asRecord(raw);
  return {
    id: asString(r.id),
    type: asString(r.type, "short"),
    label: asString(r.label, asString(r.id, "Field")),
    party: asString(r.party, "client"),
    maxLength: typeof r.maxLength === "number" ? r.maxLength : 0,
    options: Array.isArray(r.options) ? r.options.filter((x): x is string => typeof x === "string") : undefined,
    required: typeof r.required === "boolean" ? r.required : true,
    safeForAutoSign: Boolean(r.safeForAutoSign),
    autoFillSigningDate: Boolean(r.autoFillSigningDate),
    placed: Boolean(r.placed),
    placeDx: typeof r.placeDx === "number" ? r.placeDx : undefined,
    placeDy: typeof r.placeDy === "number" ? r.placeDy : undefined,
    page: typeof r.page === "number" ? r.page : undefined,
  };
}

function normalizeDocument(raw: unknown, index: number): SignDocument {
  const r = asRecord(raw);
  const rawFields = Array.isArray(r.fields) ? r.fields : [];
  return {
    index: typeof r.index === "number" && r.index > 0 ? r.index : index + 1,
    templateId: asString(r.templateId, asString(r.id, "doc-" + (index + 1))),
    name: asString(r.name, "Document " + (index + 1)),
    headerHtml: asString(r.headerHtml),
    bodyHtml: asString(r.bodyHtml),
    footerHtml: asString(r.footerHtml),
    fields: rawFields.map(normalizeField),
    clientCount: typeof r.clientCount === "number" ? r.clientCount : undefined,
    clientRoles: Array.isArray(r.clientRoles) ? r.clientRoles.filter((x): x is string => typeof x === "string") : undefined,
    requireInitialsEveryPage: Boolean(r.requireInitialsEveryPage),
    initialsCorner: asString(r.initialsCorner, "bottom-right"),
    filename: asString(r.filename) || undefined,
    signedPdfAvailable: Boolean(r.signedPdfAvailable),
  };
}

function normalizeValues(raw: unknown): Record<string, SignFieldValue> {
  const out: Record<string, SignFieldValue> = {};
  const rec = asRecord(raw);
  for (const [k, v] of Object.entries(rec)) {
    if (typeof v === "string") {
      out[k] = { value: v };
    } else if (v && typeof v === "object") {
      const vr = asRecord(v);
      out[k] = {
        value: asString(vr.value),
        locked: Boolean(vr.locked),
        filledBy: asString(vr.filledBy) || undefined,
      };
    }
  }
  return out;
}

function normalizeMarks(raw: unknown): SignAppliedMark[] {
  if (!Array.isArray(raw)) return [];
  const out: SignAppliedMark[] = [];
  for (const item of raw) {
    const r = asRecord(item);
    const kind = r.kind === "initials" ? "initials" : r.kind === "signature" ? "signature" : null;
    if (!kind) continue;
    const rawMethod = typeof r.method === "string" ? r.method.toLowerCase() : "";
    const method: MarkMethod =
      rawMethod === "upload" || rawMethod === "uploaded"
        ? "upload"
        : rawMethod === "typed"
          ? "typed"
          : "draw";
    out.push({
      fieldId: asString(r.fieldId),
      kind,
      method,
      clientIndex: typeof r.clientIndex === "number" ? r.clientIndex : undefined,
      signerName: asString(r.signerName) || undefined,
      appliedAt: asString(r.appliedAt) || undefined,
      imagePng: asString(r.imagePng) || undefined,
      bulk: Boolean(r.bulk),
    });
  }
  return out;
}

/**
 * Normalises GET /api/v1/sign/{code} from either the new contract
 * (documents, values, marks) or the legacy shape (templates, package.fields, package.marks).
 */
export function normalizeSignPayload(raw: unknown): SignPayload {
  const root = asRecord(raw);
  const pkg = asRecord(root.package);
  const biz = asRecord(root.business);

  const rawDocs = Array.isArray(root.documents)
    ? root.documents
    : Array.isArray(root.templates)
      ? root.templates
      : [];

  const valuesSource = root.values !== undefined ? root.values : pkg.fields;
  const marksSource = Array.isArray(root.marks) ? root.marks : pkg.marks;

  return {
    package: {
      id: asString(pkg.id),
      name: asString(pkg.name, "Agreement"),
      status: asString(pkg.status, "sent"),
      shortCode: asString(pkg.shortCode),
      expiresAt: asString(pkg.expiresAt) || undefined,
      clientName: asString(pkg.clientName) || undefined,
      clientEmail: asString(pkg.clientEmail) || undefined,
      clientPhone: asString(pkg.clientPhone) || undefined,
      pinProtected: Boolean(pkg.pinProtected),
      consented: Boolean(pkg.consented),
      redirectUrl: asString(pkg.redirectUrl) || undefined,
      message: asString(pkg.message) || undefined,
      declineReason: asString(pkg.declineReason) || undefined,
      declinedBy: asString(pkg.declinedBy) || undefined,
      deletedAt: typeof pkg.deletedAt === "string" ? pkg.deletedAt : null,
      separateDocumentPdfs: Boolean(pkg.separateDocumentPdfs),
    },
    business: {
      name: asString(biz.name, "Sender"),
      brandColor: asString(biz.brandColor) || undefined,
      hasLogo: Boolean(biz.hasLogo),
    },
    documents: rawDocs.map(normalizeDocument),
    values: normalizeValues(valuesSource),
    marks: normalizeMarks(marksSource),
    clients: Array.isArray(root.clients)
      ? root.clients.map((item, idx) => {
          const cr = asRecord(item);
          return {
            index: typeof cr.index === "number" ? cr.index : idx + 1,
            role: asString(cr.role) || undefined,
            name: asString(cr.name),
            status: asString(cr.status, "waiting"),
            completedAt: asString(cr.completedAt) || undefined,
            declinedAt: asString(cr.declinedAt) || undefined,
          };
        })
      : undefined,
    currentClient: root.currentClient && typeof root.currentClient === "object"
      ? (() => {
          const cc = asRecord(root.currentClient);
          return {
            index: typeof cc.index === "number" ? cc.index : 1,
            role: asString(cc.role) || undefined,
            name: asString(cc.name),
            consented: Boolean(cc.consented),
            openedAt: asString(cc.openedAt) || undefined,
            completedAt: asString(cc.completedAt) || undefined,
            declinedAt: asString(cc.declinedAt) || undefined,
          };
        })()
      : undefined,
    maskedFields: Array.isArray(root.maskedFields)
      ? root.maskedFields.filter((x): x is string => typeof x === "string")
      : undefined,
    packageBlockLookup: root.packageBlockLookup === true,
  };
}
