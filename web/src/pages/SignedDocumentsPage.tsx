import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api, resolveApiUrl } from "../api";
import { clearAfterAuth } from "../afterAuth";
import { EmptyState, StatusBadge } from "../components/AppUI";

type Agreement = { index: number; name: string; filename?: string };

type SignedDoc = {
  businessId: string;
  businessName: string;
  packageId: string;
  packageName: string;
  status: string;
  signedAt: string;
  finishedPdfAvailable: boolean;
  combinedPdfAvailable?: boolean;
  waitingForCompany?: boolean;
  separateDocumentPdfs?: boolean;
  agreements: Agreement[];
};

function formatWhen(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  try {
    return new Intl.DateTimeFormat("en-ZA", {
      timeZone: "Africa/Johannesburg",
      day: "numeric",
      month: "long",
      year: "numeric",
    }).format(d);
  } catch {
    return d.toISOString().slice(0, 10);
  }
}

async function openPdf(path: string, downloadName: string) {
  const res = await fetch(resolveApiUrl(path), { credentials: "include" });
  if (!res.ok) {
    throw new Error("We could not open the PDF right now. Please try again.");
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const win = window.open(url, "_blank", "noopener,noreferrer");
  if (!win) {
    const a = document.createElement("a");
    a.href = url;
    a.download = downloadName;
    document.body.appendChild(a);
    a.click();
    a.remove();
  }
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

export function SignedDocumentsPage() {
  const [docs, setDocs] = useState<SignedDoc[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [nextCursor, setNextCursor] = useState("");
  const [moreBusy, setMoreBusy] = useState(false);

  useEffect(() => {
    clearAfterAuth();
    api<{ documents: SignedDoc[]; nextCursor?: string }>("/api/v1/signed-documents")
      .then((r) => {
        setDocs(r.documents || []);
        setNextCursor(r.nextCursor || "");
      })
      .catch((e) => setError((e as Error).message || "Could not load your signed documents."))
      .finally(() => setLoading(false));
  }, []);

  function showMore() {
    if (!nextCursor || moreBusy) return;
    setMoreBusy(true);
    api<{ documents: SignedDoc[]; nextCursor?: string }>("/api/v1/signed-documents?cursor=" + encodeURIComponent(nextCursor))
      .then((r) => {
        setDocs((prev) => prev.concat(r.documents || []));
        setNextCursor(r.nextCursor || "");
      })
      .catch((e) => setError((e as Error).message || "Could not load more signed documents."))
      .finally(() => setMoreBusy(false));
  }

  return (
    <section className="sa-card">
      <h1 className="sa-card-title">Signed documents</h1>
      <p className="sa-card-sub">
        These are the documents you have signed. They stay here and cannot be deleted.
      </p>
      {loading && <p className="sa-card-sub">Loading your signed documents…</p>}
      {error && (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{error}</span>
        </div>
      )}
      {!loading && !error && docs.length === 0 && (
        <EmptyState
          role="rescue-resting"
          title="No signed documents yet"
          description="When you sign a document with the email or WhatsApp number on this account, it will appear here."
        />
      )}
      {!loading && docs.length > 0 && (
        <div className="sa-table-wrap">
          <table className="sa-table">
            <thead>
              <tr>
                <th>Document</th>
                <th>From</th>
                <th>Signed</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {docs.map((d) => (
                <tr key={d.businessId + "/" + d.packageId}>
                  <td>
                    <strong>{d.packageName}</strong>
                  </td>
                  <td>{d.businessName || "A business"}</td>
                  <td>{formatWhen(d.signedAt)}</td>
                  <td style={{ textAlign: "right" }}>
                    <Link
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      to={"/app/signed/" + encodeURIComponent(d.businessId) + "/" + encodeURIComponent(d.packageId)}
                    >
                      Open
                    </Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {nextCursor && (
        <div className="sa-row" style={{ marginTop: 14 }}>
          <button type="button" className="sa-btn sa-btn-secondary sa-btn-sm" disabled={moreBusy} onClick={showMore}>
            {moreBusy ? "Loading…" : "Show more"}
          </button>
        </div>
      )}
    </section>
  );
}

export function SignedDocumentDetailPage() {
  const { biz = "", pid = "" } = useParams();
  const [doc, setDoc] = useState<SignedDoc | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api<{ document: SignedDoc }>(
      "/api/v1/signed-documents/" + encodeURIComponent(biz) + "/" + encodeURIComponent(pid),
    )
      .then((r) => setDoc(r.document))
      .catch((e) => setError((e as Error).message || "Could not open this signed document."));
  }, [biz, pid]);

  async function download(path: string, name: string) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await openPdf(path, name);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  if (error && !doc) {
    return (
      <section className="sa-card">
        <Link to="/app/signed">Back to signed documents</Link>
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
          <span>{error}</span>
        </div>
      </section>
    );
  }
  if (!doc) {
    return (
      <section className="sa-card">
        <p className="sa-card-sub">Opening your signed document…</p>
      </section>
    );
  }

  const base = "/api/v1/signed-documents/" + encodeURIComponent(doc.businessId) + "/" + encodeURIComponent(doc.packageId);

  return (
    <section className="sa-card">
      <p className="sa-card-sub">
        <Link to="/app/signed">Back to signed documents</Link>
      </p>
      <h1 className="sa-card-title">{doc.packageName}</h1>
      <p className="sa-card-sub">
        From {doc.businessName || "a business"}. Signed {formatWhen(doc.signedAt)}. This copy stays here and cannot be deleted.
      </p>
      <StatusBadge tone={doc.finishedPdfAvailable ? "signed" : "pending"}>
        {doc.finishedPdfAvailable ? "Signed" : doc.waitingForCompany ? "Waiting for the business" : "Signed by you"}
      </StatusBadge>
      {doc.agreements.length > 1 && (
        <ul className="sa-card-sub" style={{ marginTop: 16 }}>
          {doc.agreements.map((a) => (
            <li key={a.index} style={{ marginBottom: 8 }}>
              {a.name}{" "}
              <button
                type="button"
                className="sa-btn sa-btn-ghost sa-btn-sm"
                disabled={busy}
                onClick={() => void download(base + "/documents/" + a.index + "/pdf?download=1", a.filename || a.name + ".pdf")}
              >
                Download PDF
              </button>
            </li>
          ))}
        </ul>
      )}
      {(doc.combinedPdfAvailable !== false || doc.agreements.length <= 1) && (
        <div className="sa-row" style={{ marginTop: 16 }}>
          <button
            type="button"
            className="sa-btn sa-btn-primary"
            disabled={busy}
            onClick={() => void download(base + "/pdf?download=1", "signed-" + doc.packageName + ".pdf")}
          >
            {busy ? "Opening…" : doc.finishedPdfAvailable ? "Download signed PDF" : "Open PDF"}
          </button>
        </div>
      )}
      {error && (
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 12 }}>
          <span>{error}</span>
        </div>
      )}
    </section>
  );
}
