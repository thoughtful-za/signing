// Plain-language status and helpers for the package list and the
// "Review and sign" page. Kept free of React so it can be unit tested.

export type PackLike = {
  id: string;
  name: string;
  status: string;
  shortCode?: string;
  snapshotKey?: string;
  clientCompletedAt?: string | null;
  expiresAt?: string;
  deletedAt?: string | null;
  declineReason?: string;
  autoSign?: boolean;
};

export type StatusTone = "signed" | "pending" | "expired" | "draft" | "info" | "required";

export type StatusInfo = {
  label: string;
  tone: StatusTone;
  /** True when the client has finished and the business still has to sign. */
  waitingForCompany: boolean;
};

export function isExpired(p: PackLike, now: Date = new Date()): boolean {
  if (!p.expiresAt || p.status === "signed" || p.status === "declined" || p.status === "draft") return false;
  const t = Date.parse(p.expiresAt);
  return Number.isFinite(t) && t > 0 && t < now.getTime() && new Date(t).getUTCFullYear() > 1971;
}

export function packageStatus(p: PackLike, now: Date = new Date()): StatusInfo {
  const s = (p.status || "").toLowerCase();
  const done = Boolean(p.clientCompletedAt);
  if (s === "signed") return { label: "Signed by everyone", tone: "signed", waitingForCompany: false };
  if (s === "declined") return { label: "Declined by the business", tone: "expired", waitingForCompany: false };
  if (s === "cancelled") return { label: "Cancelled", tone: "expired", waitingForCompany: false };
  if (s === "draft") return { label: "Draft, not sent yet", tone: "draft", waitingForCompany: false };
  if (isExpired(p, now)) return { label: "Expired before it was finished", tone: "expired", waitingForCompany: false };
  if (s === "pending_review" || ((s === "half-signed" || s === "half_signed") && done)) {
    return { label: "Client finished, waiting for business signature", tone: "required", waitingForCompany: true };
  }
  if (s === "half-signed" || s === "half_signed") {
    return { label: "Client started, not finished yet", tone: "pending", waitingForCompany: false };
  }
  if (s === "sent") {
    if (done) return { label: "Client finished, waiting for business signature", tone: "required", waitingForCompany: true };
    return { label: "Sent, waiting for the client", tone: "pending", waitingForCompany: false };
  }
  return { label: p.status || "Unknown", tone: "draft", waitingForCompany: false };
}

export function packageDetailPath(businessId: string, packageId: string): string {
  return "/app/b/" + encodeURIComponent(businessId) + "/packages/" + encodeURIComponent(packageId);
}

/** Packages waiting for the business first, then newest first. */
export function sortForList<T extends PackLike & { updatedAt?: string; createdAt?: string }>(list: T[], now: Date = new Date()): T[] {
  return [...list].sort((a, b) => {
    const wa = packageStatus(a, now).waitingForCompany ? 0 : 1;
    const wb = packageStatus(b, now).waitingForCompany ? 0 : 1;
    if (wa !== wb) return wa - wb;
    const ta = Date.parse(a.updatedAt || a.createdAt || "") || 0;
    const tb = Date.parse(b.updatedAt || b.createdAt || "") || 0;
    return tb - ta;
  });
}

export function formatWhen(iso?: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime()) || d.getUTCFullYear() < 1972) return "";
  return d.toLocaleString("en-ZA", {
    timeZone: "Africa/Johannesburg",
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }) + " SAST";
}

const AUDIT_LABELS: Record<string, string> = {
  drafted: "Package drafted",
  sent: "Signing link created",
  resent: "Resent signing link",
  viewed: "Opened signing link",
  viewed_dashboard: "Opened in the dashboard",
  downloaded: "PDF downloaded",
  downloaded_sent_pdf: "Client downloaded the PDF",
  consented: "Client agreed to sign electronically",
  field_filled: "Client filled in a field",
  signed_box: "Client signed a signature box",
  initialled_box: "Client initialled a box",
  signed_box_bulk: "Client signed a signature box (applied to all)",
  initialled_box_bulk: "Client initialled a box (applied to all)",
  client_completed: "Client finished and submitted",
  pending_review: "Waiting for the business signature",
  auto_signed: "Signed for the business automatically",
  countersigned: "Signed for the business",
  sealed: "Finished PDF created",
  declined: "Declined by the business",
  deleted: "Moved to Trash",
  restored: "Restored from Trash",
};

export function auditLabel(action: string, actorType?: string): string {
  if (action === "viewed" && actorType === "member") {
    return "Opened in the dashboard";
  }
  return AUDIT_LABELS[action] || action.replace(/_/g, " ");
}

export type Blocker = { code: string; message: string };

export type BlockerHelp = { text: string; linkLabel?: string; href?: string };

/** Next step for each reason the member cannot sign. */
export function blockerHelp(b: Blocker, businessId: string, viewer: { role: string; name: string }): BlockerHelp {
  const base = "/app/b/" + encodeURIComponent(businessId);
  switch (b.code) {
    case "no_2fa":
      return {
        text: "Turn on 2FA with an authenticator app. It takes about two minutes, then come back to this page.",
        linkLabel: "Set up 2FA",
        href: "/app/security",
      };
    case "specimen_not_enabled":
      return viewer.role === "Admin"
        ? {
            text: "As an Admin, open the Team tab and press Enable Specimen next to your own name.",
            linkLabel: "Open the Team tab",
            href: base + "?tab=team",
          }
        : {
            text: "Ask an Admin of this business to enable your Specimen on the Team tab.",
          };
    case "specimen_not_enabled_not_saved":
      return viewer.role === "Admin"
        ? {
            text: "Open the Specimen tab and save your signature and initials. Then, as an Admin, open the Team tab and press Enable Specimen next to your own name.",
            linkLabel: "Open the Specimen tab",
            href: base + "?tab=specimen",
          }
        : {
            text: "Open the Specimen tab and save your signature and initials. Then ask an Admin of this business to enable your Specimen on the Team tab.",
            linkLabel: "Open the Specimen tab",
            href: base + "?tab=specimen",
          };
    case "specimen_not_saved":
      return {
        text: "Open the Specimen tab, draw or upload your signature and initials, and save them.",
        linkLabel: "Open the Specimen tab",
        href: base + "?tab=specimen",
      };
    case "wrong_title":
      return {
        text: "Only a member whose Title matches, or the chosen business signer, can sign this one. Ask that person to open this page.",
      };
    case "client_not_finished":
      return {
        text: "Nothing is needed from you yet. When the client presses finish on their signing page, this package will show as waiting for the business signature.",
      };
    case "draft":
      return {
        text: "Create the signing link from the Packages tab and send it to the client.",
        linkLabel: "Open the Packages tab",
        href: base,
      };
    default:
      return { text: "" };
  }
}
