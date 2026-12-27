import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { ApiError, api, resolveApiUrl } from "../api";
import { AgreementDownloads } from "../components/AgreementDownloads";
import { StatusBadge } from "../components/AppUI";
import { focusSoon } from "../formFocus";
import { SignFieldValue } from "../signing/types";
import { PackageClient } from "../types";
import { clientRoleLabel } from "../clientParty";
import { ReviewDocumentData, ReviewMark, ReviewPaper } from "./ReviewPaper";
import { agreementPosition, checklistForFields, countProgress } from "../signing/agreementProgress";
import {
  Blocker,
  auditLabel,
  blockerHelp,
  formatWhen,
  packageStatus,
} from "./packageStatus";
import "../components/AppShell.css";
import "./SignPage.css";
import "./PackageDetail.css";

type ReviewPackage = {
  id: string;
  name: string;
  status: string;
  shortCode: string;
  snapshotKey?: string;
  clientName?: string;
  clientEmail?: string;
  clientPhone?: string;
  clients?: PackageClient[];
  message?: string;
  expiresAt?: string;
  createdAt?: string;
  createdByName?: string;
  clientCompletedAt?: string | null;
  companySignedBy?: string;
  declineReason?: string;
  declinedBy?: string;
  deletedAt?: string | null;
  duplicatedFrom?: string;
  duplicateNeedsCheck?: boolean;
  fields?: Record<string, SignFieldValue>;
  autoSign?: boolean;
  documentPdfs?: { index: number; templateId?: string; name: string; pdfHash?: string; signedHash?: string }[];
};

type CompanyAgreement = {
  index: number;
  name: string;
  needsCompany: boolean;
  signed: boolean;
  signedBy?: string;
  signedByName?: string;
  signedByTitle?: string;
  needed?: string;
  canSign: boolean;
  viewerSigned?: boolean;
  someoneCanSign: boolean;
  eligible?: string[];
};

type Eligible = { userId: string; name: string; title: string; specimenEnabled: boolean; specimenSaved: boolean };

type ReviewResponse = {
  package: ReviewPackage;
  businessName: string;
  documents: ReviewDocumentData[];
  marks: ReviewMark[];
  legacy: boolean;
  packageBlockLookup?: boolean;
  company: {
    needsCompany: boolean;
    signingTitles: string[];
    eligible: Eligible[];
    signedBy: string;
    signedByName: string;
    specimenVer: number;
    autoSign: boolean;
    waitingCompany: boolean;
    signedSignaturePng?: string;
    signedInitialsPng?: string;
  };
  viewer: {
    userId: string;
    name: string;
    title: string;
    role: string;
    totpEnabled: boolean;
    specimenEnabled: boolean;
    specimenSaved: boolean;
    specimenVersion: number;
    signaturePng: string;
    initialsPng: string;
    routed: boolean;
    viaApiKey: boolean;
    canManageTeam: boolean;
  };
  countersign: { canSign: boolean; waiting: boolean; blockers: Blocker[] };
  companyAgreements?: CompanyAgreement[];
  companyStillNeeded?: string;
  companyStuck?: string;
  canDecline: boolean;
  canMoveToTrash?: boolean;
  trashBlockedReason?: string;
};

type AuditEvent = {
  id: string;
  action: string;
  viaApi?: boolean;
  name: string;
  title?: string;
  actorType: string;
  detail?: string;
  createdAt: string;
};

type SignPhase = "idle" | "confirm" | "signing" | "done" | "failed";

export function PackageDetailPage() {
  const { id = "", pid = "" } = useParams();
  const [data, setData] = useState<ReviewResponse | null>(null);
  const [audit, setAudit] = useState<AuditEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [phase, setPhase] = useState<SignPhase>("idle");
  const [signError, setSignError] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [confirmError, setConfirmError] = useState("");
  const [downloading, setDownloading] = useState(false);
  const [downloadingDocIdx, setDownloadingDocIdx] = useState<number | null>(null);
  const [downloadError, setDownloadError] = useState("");
  const [declineOpen, setDeclineOpen] = useState(false);
  const [declineReason, setDeclineReason] = useState("");
  const [declineError, setDeclineError] = useState("");
  const [declining, setDeclining] = useState(false);
  const [copiedClientLink, setCopiedClientLink] = useState<string | null>(null);
  const [resendingClient, setResendingClient] = useState<number | null>(null);
  const [clientActionMsg, setClientActionMsg] = useState("");
  const [clientActionErr, setClientActionErr] = useState("");
  const [draftClients, setDraftClients] = useState<Array<{ name: string; email: string; phone: string; role?: string }>>([]);
  const [sendingDraft, setSendingDraft] = useState(false);
  const draftNameRefs = useRef<Array<HTMLInputElement | null>>([]);

  useEffect(() => {
    if (!data || data.package.status !== "draft") return;
    const list = data.package.clients && data.package.clients.length > 0
      ? data.package.clients
      : [{ index: 1, name: data.package.clientName || "", email: data.package.clientEmail || "", phone: data.package.clientPhone || "" }];
    setDraftClients(list.map((c) => ({ name: c.name || "", email: c.email || "", phone: c.phone || "", role: c.role })));
  }, [data?.package.id, data?.package.status]);

  async function copyClientUrl(url: string) {
    try {
      await navigator.clipboard.writeText(url);
      setCopiedClientLink(url);
      window.setTimeout(() => setCopiedClientLink(null), 2500);
    } catch {
      setClientActionErr("Could not copy automatically. Highlight the link and copy it manually.");
    }
  }

  async function resendClientLink(clientIndex: number) {
    if (resendingClient !== null) return;
    setResendingClient(clientIndex);
    setClientActionErr("");
    setClientActionMsg("");
    try {
      await api(`/api/v1/businesses/${id}/packages/${pid}/send`, {
        method: "POST",
        body: JSON.stringify({ clientIndex }),
      });
      setClientActionMsg("Link expiry refreshed. The same link now works again.");
      await load();
    } catch (err) {
      setClientActionErr((err as Error).message || "Could not resend this link.");
    } finally {
      setResendingClient(null);
    }
  }

  async function saveAndSendDraft() {
    if (sendingDraft || !data) return;
    setClientActionErr("");
    setClientActionMsg("");
    for (let i = 0; i < draftClients.length; i++) {
      if (!draftClients[i].name.trim()) {
        const who = clientRoleLabel(i + 1, draftClients.map((c) => c.role || ""), draftClients.length);
        setClientActionErr(`Add a name for ${who} before sending.`);
        focusSoon(() => draftNameRefs.current[i]);
        return;
      }
    }
    setSendingDraft(true);
    try {
      const body = draftClients.length > 1
        ? { clients: draftClients.map((c) => ({ name: c.name.trim(), email: c.email.trim(), phone: c.phone.trim(), ...(c.role ? { role: c.role } : {}) })) }
        : { clientName: draftClients[0]?.name.trim() || "", clientEmail: draftClients[0]?.email.trim() || "", clientPhone: draftClients[0]?.phone.trim() || "" };
      await api(`/api/v1/businesses/${id}/packages/${pid}`, {
        method: "PATCH",
        body: JSON.stringify(body),
      });
      await api(`/api/v1/businesses/${id}/packages/${pid}/send`, {
        method: "POST",
        body: "{}",
      });
      setClientActionMsg(draftClients.length > 1 ? "Signing links created." : "Signing link created.");
      await load();
    } catch (err) {
      setClientActionErr((err as Error).message || "Could not create signing links.");
    } finally {
      setSendingDraft(false);
    }
  }
  const busyRef = useRef(false);
  const confirmBoxRef = useRef<HTMLInputElement>(null);
  const signPanelRef = useRef<HTMLDivElement>(null);
  const declineRef = useRef<HTMLTextAreaElement>(null);
  // Several agreements: null shows the list, a number shows that one agreement.
  const [openDoc, setOpenDoc] = useState<number | null>(null);
  const openDocRef = useRef<number | null>(null);
  const docViewChangedRef = useRef(false);
  const docListHeadingRef = useRef<HTMLHeadingElement>(null);
  const docHeadingRef = useRef<HTMLHeadingElement>(null);

  function showDoc(i: number | null, push: boolean) {
    if (i !== null && push && openDocRef.current === null) {
      window.history.pushState({ signingTeamAgreement: i }, "");
    } else if (i !== null && window.history.state && typeof window.history.state.signingTeamAgreement === "number") {
      window.history.replaceState({ signingTeamAgreement: i }, "");
    }
    openDocRef.current = i;
    docViewChangedRef.current = true;
    setOpenDoc(i);
  }

  function backToDocList() {
    if (window.history.state && typeof window.history.state.signingTeamAgreement === "number") {
      window.history.back();
      return;
    }
    showDoc(null, false);
  }

  useEffect(() => {
    const st = window.history.state as { signingTeamAgreement?: number } | null;
    if (st && typeof st.signingTeamAgreement === "number") {
      openDocRef.current = st.signingTeamAgreement;
      setOpenDoc(st.signingTeamAgreement);
    }
    const onPop = (e: PopStateEvent) => {
      const s2 = e.state as { signingTeamAgreement?: number } | null;
      const next = s2 && typeof s2.signingTeamAgreement === "number" ? s2.signingTeamAgreement : null;
      if (next === openDocRef.current) return;
      openDocRef.current = next;
      docViewChangedRef.current = true;
      setOpenDoc(next);
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  useEffect(() => {
    if (!docViewChangedRef.current) return;
    docViewChangedRef.current = false;
    const target = openDoc === null ? docListHeadingRef.current : docHeadingRef.current;
    if (target) {
      target.scrollIntoView({ block: "start" });
      target.focus({ preventScroll: true });
    }
  }, [openDoc]);

  const load = useCallback(async () => {
    setError("");
    try {
      const r = await api<ReviewResponse>(
        "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/review",
      );
      setData(r);
      try {
        const a = await api<{ events: AuditEvent[] }>(
          "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/audit",
        );
        setAudit(a.events || []);
      } catch {
        setAudit([]);
      }
    } catch (e) {
      const err = e as ApiError;
      if (err.status === 404) setError("This package could not be found. It may have been removed.");
      else if (err.status === 403) setError("You do not have access to this package. Ask an Admin of this business if you think you should.");
      else setError(err.message || "Could not load this package.");
    } finally {
      setLoading(false);
    }
  }, [id, pid]);

  useEffect(() => {
    setLoading(true);
    void load();
  }, [load]);

  useEffect(() => {
    if (phase === "confirm") focusSoon(() => confirmBoxRef.current);
  }, [phase]);

  useEffect(() => {
    if (declineOpen) focusSoon(() => declineRef.current);
  }, [declineOpen]);

  async function countersign() {
    if (busyRef.current) return;
    if (!confirmed) {
      setConfirmError("Tick the box to confirm you have read the document and want to sign it for the company.");
      focusSoon(() => confirmBoxRef.current);
      return;
    }
    busyRef.current = true;
    setPhase("signing");
    setSignError("");
    try {
      await api("/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/countersign", {
        method: "POST",
        body: "{}",
      });
      setPhase("done");
      await load();
      window.scrollTo({ top: 0, behavior: "smooth" });
    } catch (e) {
      const err = e as ApiError;
      const raw = err.message || "";
      setSignError(
        raw.startsWith("cannot seal")
          ? "The finished PDF could not be created. Please try again, and contact sterling@thoughtful.co.za if it keeps failing."
          : raw || "The company signature could not be added.",
      );
      setPhase("failed");
      await load();
    } finally {
      busyRef.current = false;
    }
  }

  async function downloadPdf(name: string, originalAsSent = false) {
    if (downloading) return;
    setDownloading(true);
    setDownloadError("");
    try {
      const res = await fetch(
        resolveApiUrl("/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/pdf" + (originalAsSent ? "?original=1" : "")),
        { credentials: "include" },
      );
      if (!res.ok) throw new Error("The PDF is not ready yet.");
      const blob = await res.blob();
      const kind = res.headers.get("X-Signing-Pdf-Kind") || "";
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      const base = (name || "document").replace(/[\\/:*?"<>|]+/g, "-");
      a.download =
        kind === "waiting"
          ? base + "-not-final-waiting-for-company-signature.pdf"
          : originalAsSent || kind === "sent"
            ? base + "-as-sent.pdf"
            : base + ".pdf";
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 4000);
    } catch (e) {
      setDownloadError((e as Error).message || "Could not download the PDF.");
    } finally {
      setDownloading(false);
    }
  }

  async function downloadAgreementPdf(docIndex: number, docName: string) {
    if (downloadingDocIdx !== null) return;
    setDownloadingDocIdx(docIndex);
    setDownloadError("");
    try {
      const res = await fetch(
        resolveApiUrl(
          "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/documents/" + (docIndex + 1) + "/pdf?download=1",
        ),
        { credentials: "include" },
      );
      if (!res.ok) throw new Error("The PDF is not ready yet.");
      const blob = await res.blob();
      const cd = res.headers.get("Content-Disposition") || "";
      const m = cd.match(/filename="([^"]+)"/i);
      const fallback = (docName || "agreement-" + (docIndex + 1)).replace(/[^A-Za-z0-9._-]+/g, "-") + ".pdf";
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = m && m[1] ? m[1] : fallback;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
    } catch (e) {
      setDownloadError((e as Error).message || "Could not download the PDF.");
    } finally {
      setDownloadingDocIdx(null);
    }
  }

  async function decline() {
    if (declining) return;
    const reason = declineReason.trim();
    if (!reason) {
      setDeclineError("Write a short reason so the team knows why this package was declined.");
      focusSoon(() => declineRef.current);
      return;
    }
    setDeclining(true);
    setDeclineError("");
    try {
      await api("/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/decline", {
        method: "POST",
        body: JSON.stringify({ reason }),
      });
      setDeclineOpen(false);
      setDeclineReason("");
      await load();
    } catch (e) {
      setDeclineError((e as Error).message || "Could not decline this package.");
    } finally {
      setDeclining(false);
    }
  }

  const backLink = (
    <Link className="cs-back" to={"/app/b/" + encodeURIComponent(id)}>
      &larr; Back to Packages
    </Link>
  );

  if (loading) {
    return (
      <section className="sa-card">
        <p className="sa-card-sub" style={{ marginBottom: 0 }} aria-live="polite">
          Loading package…
        </p>
      </section>
    );
  }

  if (error || !data) {
    return (
      <section className="sa-card">
        {backLink}
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
          <div>
            <strong>Could not open this package.</strong> {error}
            <div style={{ marginTop: 10 }}>
              <button className="sa-btn sa-btn-secondary sa-btn-sm" type="button" onClick={() => { setLoading(true); void load(); }}>
                Try again
              </button>
            </div>
          </div>
        </div>
      </section>
    );
  }

  const p = data.package;
  const st = packageStatus(p);
  const signed = p.status === "signed";
  // Same rule as the PDF endpoint: the client finished and the company has not
  // signed yet, even if the client link has since expired.
  const waitingCopy =
    Boolean(p.clientCompletedAt) &&
    ["pending_review", "half-signed", "half_signed"].includes((p.status || "").toLowerCase());
  const values = p.fields || {};
  const companySigned = signed && Boolean(p.companySignedBy);
  const companyView = {
    signed: companySigned,
    // The images recorded when the company signed, so this matches the finished PDF.
    signaturePng: companySigned ? data.company.signedSignaturePng || (p.companySignedBy === data.viewer.userId ? data.viewer.signaturePng : undefined) : undefined,
    initialsPng: companySigned ? data.company.signedInitialsPng || (p.companySignedBy === data.viewer.userId ? data.viewer.initialsPng : undefined) : undefined,
    signerName: companySigned ? data.company.signedByName : undefined,
  };
  const clientName = p.clientName || "the client";
  const splitAgreements =
    Array.isArray(p.documentPdfs) && p.documentPdfs.length > 1
      ? p.documentPdfs.map((d, i) => ({ index: i + 1, name: d.name || "Agreement " + (i + 1) }))
      : [];
  const canSign = data.countersign.canSign && (phase !== "done" || !signed);
  const companyAgreements = (data.companyAgreements || []).filter((a) => a.needsCompany);
  const mineToSign = companyAgreements.filter((a) => a.canSign);
  const blockers = data.countersign.blockers || [];

  let steps: { label: string; state: "done" | "now" | "todo" }[] = [];
  if (p.status !== "draft" && p.status !== "declined") {
    steps = [
      { label: "Sent to the client", state: "done" },
      {
        label: p.clientCompletedAt ? "Client finished" : "Client signs",
        state: p.clientCompletedAt ? "done" : "now",
      },
    ];
    if (data.company.needsCompany || companySigned) {
      steps.push({
        label: "Company signs",
        state: signed ? "done" : p.clientCompletedAt ? "now" : "todo",
      });
    }
    steps.push({ label: "Finished PDF", state: signed ? "done" : "todo" });
  }

  return (
    <div className="cs-page">
      <section className="sa-card cs-head">
        {backLink}
        <div className="cs-head-row">
          <div className="cs-head-main">
            <h1 className="sa-card-title cs-title">{p.name}</h1>
            <p className="sa-card-sub cs-sub">
              {data.businessName}
              {p.clients && p.clients.length > 1
                ? " · Clients: " + p.clients.map((c) => c.name || `Client ${c.index}`).join(", ")
                : p.clientName
                  ? " · Client: " + p.clientName
                  : ""}
              {p.createdByName ? " · Sent by " + p.createdByName : ""}
            </p>
          </div>
          <StatusBadge tone={st.tone}>{st.label}</StatusBadge>
          <Link
            className="sa-btn sa-btn-secondary sa-btn-sm dup-list-btn"
            to={"/app/b/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/duplicate"}
          >
            Duplicate
          </Link>
        </div>

        {steps.length > 0 && (
          <ol className="cs-steps" aria-label="Signing progress">
            {steps.map((s, i) => (
              <li key={s.label} className={"cs-step cs-step-" + s.state}>
                <span className="cs-step-num" aria-hidden="true">
                  {s.state === "done" ? "✓" : i + 1}
                </span>
                <span>{s.label}</span>
              </li>
            ))}
          </ol>
        )}

        {phase === "done" && !signed && p.status !== "declined" && (
          <div className="sa-notice sa-notice-ok" role="status">
            <div>
              <strong>Signed for the company.</strong>{" "}
              {data.companyStillNeeded
                ? "The package is not finished yet. " + data.companyStillNeeded
                : "The package is waiting for the other company signatures."}
            </div>
          </div>
        )}
        {phase === "done" || (signed && data.company.waitingCompany === false && companySigned) ? (
          signed && (
            <div className="sa-notice sa-notice-ok" role="status">
              <div>
                <strong>{phase === "done" ? "Signed for the company." : "This package is signed by everyone."}</strong>{" "}
                The finished PDF has the client's details and marks
                {companySigned ? " and the company signature" : ""}.
                {splitAgreements.length > 1 ? (
                  <AgreementDownloads
                    agreements={splitAgreements}
                    packageName={p.name}
                    mode="signed"
                    documentPdfPath={(n) =>
                      "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/documents/" + n + "/pdf?download=1"
                    }
                    zipPath={() =>
                      "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/documents.zip"
                    }
                  />
                ) : (
                  <div className="cs-actions">
                    <button
                      className="sa-btn sa-btn-primary"
                      type="button"
                      disabled={downloading}
                      aria-busy={downloading}
                      onClick={() => downloadPdf(p.name)}
                    >
                      {downloading ? "Preparing PDF…" : "Download finished PDF"}
                    </button>
                  </div>
                )}
                {downloadError && (
                  <p className="cs-inline-error" role="alert">
                    {downloadError}
                  </p>
                )}
              </div>
            </div>
          )
        ) : null}

        {signed && !companySigned && phase !== "done" && (
          <div className="sa-notice sa-notice-ok" role="status">
            <div>
              <strong>This package is signed.</strong> The finished PDF is ready.
              {splitAgreements.length > 1 ? (
                <AgreementDownloads
                  agreements={splitAgreements}
                  packageName={p.name}
                  mode="signed"
                  documentPdfPath={(n) =>
                    "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/documents/" + n + "/pdf?download=1"
                  }
                  zipPath={() =>
                    "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/documents.zip"
                  }
                />
              ) : (
                <div className="cs-actions">
                  <button className="sa-btn sa-btn-primary" type="button" disabled={downloading} onClick={() => downloadPdf(p.name)}>
                    {downloading ? "Preparing PDF…" : "Download finished PDF"}
                  </button>
                </div>
              )}
            </div>
          </div>
        )}

        {p.status === "declined" && (
          <div className="sa-notice sa-notice-warn" role="status">
            <div>
              <strong>
                This package was declined{p.declinedBy ? " by " + p.declinedBy : ""}.
              </strong>
              {p.declineReason ? " Reason: " + p.declineReason : ""}
            </div>
          </div>
        )}
        {p.duplicatedFrom && p.duplicateNeedsCheck && (
          <div className="sa-notice sa-notice-warn" role="status">
            <div>
              <strong>This duplicate is not ready to send yet.</strong> Check the details copied from the original package first.
              <div style={{ marginTop: 10 }}>
                <Link
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  to={
                    "/app/b/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(p.duplicatedFrom) +
                    "/duplicate?resume=" + encodeURIComponent(pid)
                  }
                >
                  Check copied details
                </Link>
              </div>
            </div>
          </div>
        )}
        {p.deletedAt && (
          <div className="sa-notice sa-notice-warn" role="status">
            <span>This package is in the Trash.</span>
          </div>
        )}
        {data.trashBlockedReason && (
          <div className="sa-notice sa-notice-info" role="status">
            <span>{data.trashBlockedReason}</span>
          </div>
        )}
        {data.canMoveToTrash && !p.deletedAt && (
          <div className="sa-row" style={{ marginTop: 12 }}>
            <button
              className="sa-btn sa-btn-secondary sa-btn-sm"
              type="button"
              onClick={() => {
                void api(`/api/v1/businesses/${id}/packages/${pid}/delete`, { method: "POST", body: "{}" })
                  .then(() => load())
                  .catch((e) => setError((e as Error).message || "Could not move this package to Trash."));
              }}
            >
              Move to Trash
            </button>
          </div>
        )}
        {data.legacy && (
          <div className="sa-notice sa-notice-warn" role="status">
            <span>This package was sent with an older version of Signing.co.za, so it cannot be reviewed here.</span>
          </div>
        )}
      </section>

      <div className="cs-layout">
        <div className="cs-main">
          <section className="sa-card cs-doc-card" aria-labelledby="cs-doc-heading">
            <h2 id="cs-doc-heading" className="sa-card-title">
              {data.documents.length > 1 ? "The " + data.documents.length + " agreements" : "The document"}
            </h2>
            <p className="sa-card-sub">
              {p.clientCompletedAt
                ? "This is what " + clientName + " completed and signed, shown on the page as it will appear in the PDF." +
                  (waitingCopy ? " The company has not signed yet, so there is no finished PDF yet." : "")
                : p.status === "draft"
                  ? "This package has not been sent yet."
                  : "This is the document as it stands now. " + clientName + " has not finished yet, so some boxes may still be empty."}
            </p>
            {signed && companySigned && p.companySignedBy !== data.viewer.userId && (
              <div className="sa-notice sa-notice-info cs-doc-note">
                <span>
                  The company signature from {data.company.signedByName || "the company signer"} is placed in the finished
                  PDF. Download it to see the final page.
                </span>
              </div>
            )}
            {data.documents.length > 1 && (openDoc === null || openDoc >= data.documents.length) ? (
              <TeamAgreementList
                documents={data.documents}
                values={values}
                marks={data.marks || []}
                clientDone={Boolean(p.clientCompletedAt) || signed}
                signed={signed}
                headingRef={docListHeadingRef}
                onOpen={(i) => showDoc(i, true)}
                onDownloadAgreement={
                  p.status !== "draft" && splitAgreements.length > 1
                    ? (docIdx, docName) => void downloadAgreementPdf(docIdx, docName)
                    : undefined
                }
                downloadingDocIdx={downloadingDocIdx}
                downloadLabel={signed ? "Download signed PDF" : waitingCopy ? "Download copy" : "Download PDF"}
              />
            ) : null}
            {data.documents.length > 1 && openDoc !== null && openDoc < data.documents.length && (
              <div className="cs-agree-open-head">
                <button type="button" className="cs-agree-back" onClick={backToDocList}>
                  <span aria-hidden="true">&larr;</span> All {data.documents.length} agreements
                </button>
                <h3 className="cs-agree-open-title" ref={docHeadingRef} tabIndex={-1}>
                  {agreementPosition(openDoc, data.documents.length)}: {data.documents[openDoc].name}
                </h3>
              </div>
            )}
            <div className="cs-papers">
              {data.documents.length === 0 ? (
                <div className="sa-paper cs-paper-empty">
                  <p>The document text is not available for this package.</p>
                  {p.status !== "draft" && (
                    <button className="sa-btn sa-btn-secondary" type="button" disabled={downloading} onClick={() => downloadPdf(p.name)}>
                      {downloading ? "Preparing PDF…" : signed ? "Download finished PDF" : waitingCopy ? "Download copy with the client's details" : "Download PDF as sent"}
                    </button>
                  )}
                </div>
              ) : (
                data.documents.map((d, i) =>
                  data.documents.length > 1 && i !== openDoc ? null : (
                  <ReviewPaper
                    key={d.templateId + "-" + i}
                    doc={d}
                    docNumber={i + 1}
                    totalDocs={data.documents.length}
                    hideDocTag={data.documents.length > 1}
                    values={values}
                    marks={data.marks || []}
                    company={companyView}
                    packageDocs={data.documents}
                    packageBlockLookup={data.packageBlockLookup}
                  />
                  ),
                )
              )}
            </div>
            {data.documents.length > 1 && openDoc !== null && openDoc < data.documents.length && (
              <nav className="cs-agree-nav" aria-label="Move between agreements">
                <button className="sa-btn sa-btn-secondary" type="button" disabled={openDoc === 0} onClick={() => showDoc(openDoc - 1, false)}>
                  <span aria-hidden="true">&larr;</span> Previous
                </button>
                <button className="sa-btn sa-btn-secondary" type="button" onClick={backToDocList}>
                  All agreements
                </button>
                <button
                  className="sa-btn sa-btn-secondary"
                  type="button"
                  disabled={openDoc >= data.documents.length - 1}
                  onClick={() => showDoc(openDoc + 1, false)}
                >
                  Next <span aria-hidden="true">&rarr;</span>
                </button>
              </nav>
            )}
            {p.status !== "draft" && data.documents.length > 0 && !signed && (
              <>
              {splitAgreements.length > 1 ? (
                <AgreementDownloads
                  agreements={splitAgreements}
                  packageName={p.name}
                  mode={waitingCopy ? "waiting" : "sent"}
                  showOriginalOption={waitingCopy}
                  documentPdfPath={(n, orig) =>
                    "/api/v1/businesses/" +
                    encodeURIComponent(id) +
                    "/packages/" +
                    encodeURIComponent(pid) +
                    "/documents/" +
                    n +
                    "/pdf?download=1" +
                    (orig ? "&original=1" : "")
                  }
                  zipPath={(orig) =>
                    "/api/v1/businesses/" +
                    encodeURIComponent(id) +
                    "/packages/" +
                    encodeURIComponent(pid) +
                    "/documents.zip" +
                    (orig ? "?original=1" : "")
                  }
                />
              ) : (
                <div className="cs-actions">
                  <button className="sa-btn sa-btn-ghost sa-btn-sm" type="button" disabled={downloading} onClick={() => downloadPdf(p.name)}>
                    {downloading
                      ? "Preparing PDF…"
                      : waitingCopy
                        ? "Download copy with the client's details"
                        : p.status === "declined" && p.clientCompletedAt
                          ? "Download PDF as sent, without the client's details"
                          : "Download PDF as sent"}
                  </button>
                  {waitingCopy && (
                    <button className="sa-btn sa-btn-ghost sa-btn-sm" type="button" disabled={downloading} onClick={() => downloadPdf(p.name, true)}>
                      Download PDF as sent
                    </button>
                  )}
                </div>
              )}
              {waitingCopy && (
                <p className="sa-hint cs-pdf-note">
                  The copy shows what {clientName} filled in and signed. The company has not signed yet, so it is not the
                  final document. The finished PDF is made when the company signs.
                </p>
              )}
              </>
            )}
          </section>

          <section className="sa-card" aria-labelledby="cs-audit-heading">
            <h2 id="cs-audit-heading" className="sa-card-title">
              Audit trail
            </h2>
            <p className="sa-card-sub">Every step on this package, oldest first. Times are South African time.</p>
            {audit.length === 0 ? (
              <p className="sa-hint">No audit events yet.</p>
            ) : (
              <ol className="cs-audit">
                {audit.map((e) => (
                  <li key={e.id} className="cs-audit-item">
                    <div className="cs-audit-what">{auditLabel(e.action, e.actorType)}</div>
                    <div className="cs-audit-who">
                      {e.name}
                      {e.title ? " (" + e.title + ")" : ""}
                      {e.viaApi ? " (via API)" : ""} · {formatWhen(e.createdAt)}
                    </div>
                  </li>
                ))}
              </ol>
            )}
          </section>
        </div>

        <aside className="cs-side">
          <section className="sa-card" aria-labelledby="cs-clients-heading">
            <h2 id="cs-clients-heading" className="sa-card-title">
              {p.clients && p.clients.length > 1 ? `Clients (${p.clients.length})` : "Client"}
            </h2>
            {p.status === "draft" ? (
              <div>
                <p className="sa-card-sub">
                  Add every client&apos;s name before creating their signing link.
                </p>
                {draftClients.map((c, idx) => {
                  const who = clientRoleLabel(idx + 1, draftClients.map((x) => x.role || ""), draftClients.length);
                  return (
                    <div key={idx} className="sa-field" style={{ marginBottom: 10 }}>
                      <label className="sa-label" htmlFor={`cs-draft-client-${idx}`} style={{ fontSize: 12.5 }}>
                        {who} name
                      </label>
                      <input
                        ref={(el) => { draftNameRefs.current[idx] = el; }}
                        id={`cs-draft-client-${idx}`}
                        className="sa-input"
                        placeholder={`Full name for ${who}`}
                        value={c.name}
                        onChange={(e) => {
                          const next = [...draftClients];
                          next[idx] = { ...c, name: e.target.value };
                          setDraftClients(next);
                        }}
                      />
                    </div>
                  );
                })}
                {clientActionErr && (
                  <p className="cs-inline-error" role="alert" style={{ marginBottom: 8 }}>
                    {clientActionErr}
                  </p>
                )}
                {clientActionMsg && (
                  <p className="sa-hint" role="status" style={{ marginBottom: 8 }}>
                    {clientActionMsg}
                  </p>
                )}
                <button
                  className="sa-btn sa-btn-primary cs-full"
                  type="button"
                  disabled={sendingDraft}
                  aria-busy={sendingDraft}
                  onClick={() => void saveAndSendDraft()}
                >
                  {sendingDraft
                    ? "Creating links…"
                    : draftClients.length > 1
                      ? "Create signing links"
                      : "Create signing link"}
                </button>
              </div>
            ) : (
              <div>
                {(p.clients && p.clients.length > 0
                  ? p.clients
                  : [{ index: 1, name: p.clientName || "", email: p.clientEmail || "", phone: p.clientPhone || "", shortCode: p.shortCode, expiresAt: p.expiresAt, completedAt: p.clientCompletedAt || undefined }]
                ).map((c) => {
                  const total = p.clients?.length || 1;
                  const roleTag = clientRoleLabel(c.index, c.role ? Array.from({ length: c.index }, (_, k) => (k === c.index - 1 ? c.role! : "")) : undefined, total);
                  const expired = !c.completedAt && !c.declinedAt && !!c.expiresAt && new Date(c.expiresAt).getTime() < Date.now();
                  const link = c.shortCode ? `https://signing.co.za/s/${c.shortCode}` : "";
                  const statusText = c.declinedAt
                    ? "Declined"
                    : c.completedAt
                      ? "Signed"
                      : expired
                        ? "Link expired"
                        : c.openedAt
                          ? "Opened"
                          : "Waiting";
                  const tone = c.declinedAt ? "expired" : c.completedAt ? "signed" : expired ? "expired" : "pending";
                  return (
                    <div key={c.index} className="cs-client-row">
                      <div className="sa-between" style={{ gap: 8, alignItems: "flex-start" }}>
                        <div style={{ minWidth: 0 }}>
                          <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                            {c.name || roleTag}
                          </div>
                          {c.name && (total > 1 || c.role) && (
                            <div className="sa-hint" style={{ fontSize: 12 }}>{roleTag}</div>
                          )}
                          {(c.email || c.phone) && (
                            <div className="sa-hint" style={{ fontSize: 12 }}>
                              {[c.email, c.phone].filter(Boolean).join(" · ")}
                            </div>
                          )}
                        </div>
                        <StatusBadge tone={tone}>{statusText}</StatusBadge>
                      </div>
                      {link && p.status !== "declined" && !p.deletedAt && (
                        <div className="sa-row" style={{ marginTop: 8, gap: 6, flexWrap: "wrap" }}>
                          <button
                            type="button"
                            className="sa-btn sa-btn-secondary sa-btn-sm"
                            onClick={() => void copyClientUrl(link)}
                          >
                            {copiedClientLink === link ? "Copied link" : "Copy link"}
                          </button>
                          {expired && !c.completedAt && (
                            <button
                              type="button"
                              className="sa-btn sa-btn-primary sa-btn-sm"
                              disabled={resendingClient === c.index}
                              onClick={() => void resendClientLink(c.index)}
                            >
                              {resendingClient === c.index ? "Resending…" : "Resend link"}
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })}
                {clientActionErr && (
                  <p className="cs-inline-error" role="alert" style={{ marginTop: 8 }}>
                    {clientActionErr}
                  </p>
                )}
                {clientActionMsg && (
                  <p className="sa-hint" role="status" style={{ marginTop: 8 }}>
                    {clientActionMsg}
                  </p>
                )}
              </div>
            )}
          </section>

          <section className="sa-card" aria-labelledby="cs-who-heading">
            <h2 id="cs-who-heading" className="sa-card-title">
              Who still has to sign
            </h2>
            <ul className="cs-who">
              <li>
                <span className="cs-who-name">{p.clientName || "Client"}</span>
                <span className="cs-who-role">Client</span>
                <StatusBadge tone={p.clientCompletedAt || signed ? "signed" : "pending"}>
                  {p.clientCompletedAt || signed ? "Finished" : p.status === "draft" ? "Not sent yet" : "Not finished yet"}
                </StatusBadge>
              </li>
              {(data.company.needsCompany || companySigned) && (
                <li>
                  <span className="cs-who-name">
                    {companySigned
                      ? data.company.signedByName || "Company signer"
                      : data.company.signingTitles.length > 0
                        ? data.company.signingTitles.join(", ")
                        : "Chosen company signer"}
                  </span>
                  <span className="cs-who-role">Company</span>
                  <StatusBadge tone={signed ? "signed" : data.company.waitingCompany ? "required" : "draft"}>
                    {signed ? "Signed" : p.status === "declined" ? "Declined" : data.company.waitingCompany ? "Waiting to sign" : "After the client finishes"}
                  </StatusBadge>
                </li>
              )}
            </ul>
            {companyAgreements.length > 0 && p.status !== "draft" && (
              <div className="cs-company-agreements">
                <p className="sa-hint">Company signature on each agreement:</p>
                <ul className="cs-who">
                  {companyAgreements.map((a) => (
                    <li key={a.index}>
                      <span className="cs-who-name">
                        Agreement {a.index}: {a.name}
                      </span>
                      <span className="cs-who-role">
                        {a.signed
                          ? "Signed by " + (a.signedByName || "the company signer") + (a.signedByTitle ? " (" + a.signedByTitle + ")" : "")
                          : "Needs " + (a.needed || "a company signer")}
                      </span>
                      <StatusBadge tone={a.signed ? "signed" : data.company.waitingCompany ? "required" : "draft"}>
                        {a.signed
                          ? "Signed"
                          : p.status === "declined"
                            ? "Declined"
                            : data.company.waitingCompany
                              ? a.canSign
                                ? "You can sign"
                                : "Waiting to sign"
                              : "After the client finishes"}
                      </StatusBadge>
                    </li>
                  ))}
                </ul>
                {!signed && data.companyStuck && (
                  <p className="sa-notice sa-notice-error" role="status">
                    {data.companyStuck}
                  </p>
                )}
              </div>
            )}
            {!companySigned && data.company.needsCompany && data.company.eligible.length > 0 && (
              <p className="sa-hint cs-eligible">
                Can sign for the company:{" "}
                {data.company.eligible.map((m) => m.name + " (" + m.title + ")").join(", ")}
              </p>
            )}
            {p.expiresAt && !signed && formatWhen(p.expiresAt) && (
              <p className="sa-hint">Client link expires {formatWhen(p.expiresAt)}.</p>
            )}
          </section>

          {!signed && p.status !== "declined" && (
            <section className="sa-card cs-sign-card" aria-labelledby="cs-sign-heading" ref={signPanelRef}>
              <h2 id="cs-sign-heading" className="sa-card-title">
                Sign for the company
              </h2>

              {canSign ? (
                <>
                  <p className="sa-card-sub">
                    {mineToSign.length > 0 && mineToSign.length < companyAgreements.filter((a) => !a.signed).length
                      ? "Read the agreements first. When you sign, your saved company signature and initials below are placed only on " +
                        mineToSign.map((a) => "Agreement " + a.index + " (" + a.name + ")").join(" and ") +
                        ". The other agreements wait for their own company signer."
                      : mineToSign.length > 0 && companyAgreements.some((a) => a.signed)
                        ? "Read the agreements first. When you sign, your saved company signature and initials below are placed on " +
                          mineToSign.map((a) => "Agreement " + a.index + " (" + a.name + ")").join(" and ") +
                          "."
                        : data.documents.length > 1
                          ? "Read all " + data.documents.length + " agreements first. When you sign, your saved company signature and initials below are placed on every agreement that needs them."
                          : "Read the document first. When you sign, your saved company signature and initials below are placed on it."}
                  </p>
                  <div className="cs-specimen" aria-label="Your saved company signature and initials">
                    <figure className="cs-specimen-box">
                      <div className="cs-specimen-img">
                        {data.viewer.signaturePng ? (
                          <img src={data.viewer.signaturePng} alt="Your saved company signature" />
                        ) : (
                          <span className="cs-fld-empty">Signature image not available</span>
                        )}
                      </div>
                      <figcaption>Signature</figcaption>
                    </figure>
                    <figure className="cs-specimen-box">
                      <div className="cs-specimen-img">
                        {data.viewer.initialsPng ? (
                          <img src={data.viewer.initialsPng} alt="Your saved company initials" />
                        ) : (
                          <span className="cs-fld-empty">No separate initials saved</span>
                        )}
                      </div>
                      <figcaption>Initials</figcaption>
                    </figure>
                  </div>
                  <p className="sa-hint">
                    Saved Specimen version {data.viewer.specimenVersion}, for {data.viewer.name} ({data.viewer.title}).{" "}
                    <Link to={"/app/b/" + encodeURIComponent(id) + "?tab=specimen"}>Change your Specimen</Link>
                  </p>

                  {phase !== "confirm" && phase !== "signing" && (
                    <button
                      className="sa-btn sa-btn-primary cs-full"
                      type="button"
                      onClick={() => {
                        setPhase("confirm");
                        setConfirmError("");
                      }}
                    >
                      Sign for the company
                    </button>
                  )}

                  {(phase === "confirm" || phase === "signing" || phase === "failed") && (
                    <div className="cs-confirm">
                      <label className="sa-checkbox-row">
                        <input
                          ref={confirmBoxRef}
                          type="checkbox"
                          checked={confirmed}
                          disabled={phase === "signing"}
                          onChange={(e) => {
                            setConfirmed(e.target.checked);
                            if (e.target.checked) setConfirmError("");
                          }}
                        />
                        <span className="sa-checkbox-text">
                          {data.documents.length > 1
                            ? "I have read all " + data.documents.length + " agreements (" + data.documents.map((d) => d.name).join("; ") + ") and what " + clientName + " completed, and I sign them for " + data.businessName + "."
                            : "I have read this document and what " + clientName + " completed, and I sign it for " + data.businessName + "."}
                        </span>
                      </label>
                      {confirmError && (
                        <p className="cs-inline-error" role="alert">
                          {confirmError}
                        </p>
                      )}
                      {phase === "signing" && (
                        <p className="cs-progress" role="status" aria-live="polite">
                          <span className="cs-spinner" aria-hidden="true" /> Adding the company signature and preparing the
                          finished PDF…
                        </p>
                      )}
                      {phase === "failed" && (
                        <div className="sa-notice sa-notice-error" role="alert">
                          <div>
                            <strong>The company signature was not added.</strong> {signError} Nothing was lost. You can try
                            again.
                          </div>
                        </div>
                      )}
                      <div className="cs-actions">
                        <button
                          className="sa-btn sa-btn-primary"
                          type="button"
                          disabled={phase === "signing"}
                          aria-busy={phase === "signing"}
                          data-sg-control="pkg.countersign" data-sg-serious="true" onClick={() => void countersign()}
                        >
                          {phase === "signing" ? "Signing…" : phase === "failed" ? "Try signing again" : "Confirm and sign"}
                        </button>
                        <button
                          className="sa-btn sa-btn-secondary"
                          type="button"
                          disabled={phase === "signing"}
                          onClick={() => {
                            setPhase("idle");
                            setConfirmed(false);
                            setConfirmError("");
                          }}
                        >
                          Cancel
                        </button>
                      </div>
                    </div>
                  )}
                </>
              ) : (
                <>
                  <p className="sa-card-sub">
                    {data.company.waitingCompany
                      ? "You cannot sign this package yet. Here is why:"
                      : "There is nothing for the company to sign right now. Here is where it stands:"}
                  </p>
                  <ul className="cs-blockers">
                    {blockers.map((b) => {
                      const help = blockerHelp(b, id, data.viewer);
                      return (
                        <li key={b.code} className="cs-blocker">
                          <strong>{b.message}</strong>
                          {help.text && <span className="cs-blocker-help">{help.text}</span>}
                          {help.href && help.linkLabel && (
                            <Link className="sa-btn sa-btn-secondary sa-btn-sm" to={help.href}>
                              {help.linkLabel}
                            </Link>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                </>
              )}

              {data.canDecline && !p.deletedAt && (
                <div className="cs-decline">
                  {!declineOpen ? (
                    <button className="sa-btn sa-btn-ghost sa-btn-sm" type="button" data-sg-control="pkg.decline" data-sg-serious="true" onClick={() => setDeclineOpen(true)}>
                      Decline this package
                    </button>
                  ) : (
                    <div>
                      <div className="sa-field">
                        <label className="sa-label" htmlFor="cs-decline-reason">
                          Why are you declining?
                        </label>
                        <span className="sa-hint">The client will not be able to sign after this. The reason is saved in the audit trail.</span>
                        <textarea
                          ref={declineRef}
                          id="cs-decline-reason"
                          className="sa-input cs-textarea"
                          rows={3}
                          maxLength={500}
                          value={declineReason}
                          onChange={(e) => setDeclineReason(e.target.value)}
                        />
                      </div>
                      {declineError && (
                        <p className="cs-inline-error" role="alert">
                          {declineError}
                        </p>
                      )}
                      <div className="cs-actions">
                        <button className="sa-btn sa-btn-danger" type="button" disabled={declining} aria-busy={declining} onClick={() => void decline()}>
                          {declining ? "Declining…" : "Decline package"}
                        </button>
                        <button
                          className="sa-btn sa-btn-secondary"
                          type="button"
                          disabled={declining}
                          onClick={() => {
                            setDeclineOpen(false);
                            setDeclineError("");
                          }}
                        >
                          Keep package
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              )}
            </section>
          )}
        </aside>
      </div>
    </div>
  );
}

function TeamAgreementList({
  documents,
  values,
  marks,
  clientDone,
  signed,
  headingRef,
  onOpen,
  onDownloadAgreement,
  downloadingDocIdx,
  downloadLabel = "Download PDF",
}: {
  documents: ReviewDocumentData[];
  values: Record<string, SignFieldValue>;
  marks: ReviewMark[];
  clientDone: boolean;
  signed: boolean;
  headingRef: React.RefObject<HTMLHeadingElement | null>;
  onOpen: (i: number) => void;
  onDownloadAgreement?: (i: number, name: string) => void;
  downloadingDocIdx?: number | null;
  downloadLabel?: string;
}) {
  const n = documents.length;
  return (
    <div className="cs-agree-list-wrap">
      <h3 className="cs-agree-list-title" ref={headingRef} tabIndex={-1}>
        {n} agreements in this package
      </h3>
      <p className="sa-hint cs-agree-list-hint">Open one agreement at a time to read it.</p>
      <ol className="sp-agree-list">
        {documents.map((d, i) => {
          const items = checklistForFields(d.fields, values, marks, i, true);
          const { done, total } = countProgress(items);
          const label = signed || clientDone ? "Signed by the client" : total === 0 ? "Nothing for the client to fill in" : done + " of " + total + " filled in by the client";
          return (
            <li key={i} className="sp-agree-row" data-agreement-index={i}>
              <span className="sp-agree-num" aria-hidden="true">
                {i + 1}
              </span>
              <div className="sp-agree-main">
                <span className="sp-agree-pos">{agreementPosition(i, n)}</span>
                <span className="sp-agree-name" id={"cs-agree-name-" + i}>
                  {d.name}
                </span>
                <span className="sp-agree-status">{label}</span>
              </div>
              <div className="sp-agree-download" data-agreement-download={i}>
                {onDownloadAgreement && (
                  <button
                    type="button"
                    className="sa-btn sa-btn-ghost sa-btn-sm"
                    disabled={downloadingDocIdx !== null && downloadingDocIdx !== undefined}
                    aria-busy={downloadingDocIdx === i}
                    aria-describedby={"cs-agree-name-" + i}
                    onClick={() => onDownloadAgreement(i, d.name)}
                  >
                    {downloadingDocIdx === i ? "Preparing..." : downloadLabel}
                  </button>
                )}
              </div>
              <button
                type="button"
                className="sa-btn sa-btn-secondary sp-agree-open"
                aria-describedby={"cs-agree-name-" + i}
                onClick={() => onOpen(i)}
              >
                Open
                <span className="sp-visually-hidden"> {agreementPosition(i, n)}</span>
              </button>
            </li>
          );
        })}
      </ol>
    </div>
  );
}
