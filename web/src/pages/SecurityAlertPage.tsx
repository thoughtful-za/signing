import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import { GuideBanner, StatusBadge } from "../components/AppUI";

type Finding = {
  block: string;
  value?: string;
  usual?: string;
  why: string;
  enteredByName?: string;
  surrounding?: string;
};

type Alert = {
  id: string;
  businessId: string;
  businessName: string;
  packageId: string;
  packageName: string;
  checkName: string;
  status: string;
  summary: string;
  findings: Finding[];
  actorName: string;
  response: string;
  actions?: string[];
  createdAt: string;
};

export function SecurityAlertPage() {
  const { id } = useParams();
  const [alert, setAlert] = useState<Alert | null>(null);
  const [snippetUrl, setSnippetUrl] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!id) return;
    api<{ alert: Alert; snippetUrl?: string }>(`/api/v1/alerts/${encodeURIComponent(id)}`)
      .then((r) => {
        setAlert(r.alert);
        setSnippetUrl(r.snippetUrl || "");
      })
      .catch((e) => setError((e as Error).message || "Could not open this alert."));
  }, [id]);

  async function clear() {
    if (!id || busy) return;
    setBusy(true);
    setError("");
    try {
      const r = await api<{ alert: Alert }>(`/api/v1/alerts/${encodeURIComponent(id)}/clear`, {
        method: "POST",
        body: "{}",
      });
      setAlert(r.alert);
    } catch (e) {
      setError((e as Error).message || "Could not clear this alert.");
    } finally {
      setBusy(false);
    }
  }

  if (error && !alert) {
    return (
      <div className="sa-notice sa-notice-error" role="alert">
        <strong>Could not open this alert.</strong> {error}
      </div>
    );
  }
  if (!alert) {
    return (
      <section className="sa-card">
        <p className="sa-card-sub">Loading alert…</p>
      </section>
    );
  }

  return (
    <>
      <GuideBanner
        title="Security alert"
        description={alert.summary}
        role="watchdog-inspecting"
        badge={<StatusBadge tone={alert.status === "open" ? "pending" : "signed"}>{alert.status === "open" ? "Open" : "Cleared"}</StatusBadge>}
      />
      <section className="sa-card">
        <h2 className="sa-card-title">{alert.packageName}</h2>
        <p className="sa-card-sub">
          {alert.businessName}. Check: {alert.checkName}. Sent by {alert.actorName}.
        </p>
        {snippetUrl && (
          <p>
            <img src={snippetUrl} alt="The flagged wording, highlighted" style={{ maxWidth: "100%", borderRadius: 12 }} />
          </p>
        )}
        {(alert.findings || []).map((f, i) => (
          <div key={i} className="sa-notice" style={{ marginBottom: 12 }}>
            <div style={{ minWidth: 0 }}>
              <strong>{f.block || "Wording"}</strong>
              {f.value ? <div>Value: {f.value}</div> : null}
              {f.usual ? <div>Usual on this template: {f.usual}</div> : null}
              <div>{f.why}</div>
              {f.enteredByName ? <div>Entered by {f.enteredByName}</div> : null}
              {f.surrounding ? <p className="sa-hint">{f.surrounding}</p> : null}
            </div>
          </div>
        ))}
        {alert.actions && alert.actions.length > 0 && (
          <p className="sa-hint">What Security did: {alert.actions.join(". ")}</p>
        )}
        {error && (
          <div className="sa-notice sa-notice-error" role="alert">
            {error}
          </div>
        )}
        <div className="sa-row" style={{ gap: 8, flexWrap: "wrap" }}>
          {alert.status === "open" && (
            <button className="sa-btn sa-btn-primary" type="button" disabled={busy} onClick={() => void clear()}>
              {busy ? "Clearing…" : "Clear alert"}
            </button>
          )}
          <Link className="sa-btn sa-btn-secondary" to={`/app/b/${encodeURIComponent(alert.businessId)}/packages/${encodeURIComponent(alert.packageId)}`}>
            Open package
          </Link>
          <Link className="sa-btn sa-btn-secondary" to={`/app/b/${encodeURIComponent(alert.businessId)}`}>
            Back to workspace
          </Link>
        </div>
      </section>
    </>
  );
}
