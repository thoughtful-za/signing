import { FormEvent, useEffect, useState } from "react";
import { api } from "../api";
import Hint, { useHintState } from "./Hint";

type Check = {
  id: string;
  name: string;
  rules: string;
  response: string;
  templateIds?: string[];
  enabled: boolean;
};

type TemplateOpt = { id: string; name: string };

const RESPONSES = [
  { id: "alert", label: "Alert only" },
  { id: "hold", label: "Hold the package and pause Business Auto-Sign" },
  { id: "pause_edit", label: "Pause editing on that template or by that member" },
  { id: "pause_access", label: "Temporarily pause the member's business access" },
];

export function SecuritySettings({ businessId, actorRole }: { businessId: string; actorRole: string }) {
  const canManage = actorRole === "Admin" || actorRole === "Manager";
  const [enabled, setEnabled] = useState(false);
  const [checks, setChecks] = useState<Check[]>([]);
  const [templates, setTemplates] = useState<TemplateOpt[]>([]);
  const [name, setName] = useState("");
  const [rules, setRules] = useState("");
  const [response, setResponse] = useState("alert");
  const [picked, setPicked] = useState<string[]>([]);
  const [msg, setMsg] = useHintState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function reload() {
    const r = await api<{ enabled: boolean; checks: Check[] }>(`/api/v1/businesses/${businessId}/security`);
    setEnabled(r.enabled);
    setChecks(r.checks || []);
  }

  useEffect(() => {
    if (!canManage) return;
    reload().catch((e) => setError((e as Error).message));
    api<{ templates: TemplateOpt[] }>(`/api/v1/businesses/${businessId}/templates`)
      .then((r) => setTemplates((r.templates || []).map((t) => ({ id: t.id, name: t.name }))))
      .catch(() => undefined);
  }, [businessId, canManage]);

  if (!canManage) return null;

  async function toggle() {
    setBusy(true);
    setError("");
    try {
      const r = await api<{ enabled: boolean }>(`/api/v1/businesses/${businessId}/security`, {
        method: "PATCH",
        body: JSON.stringify({ enabled: !enabled }),
      });
      setEnabled(r.enabled);
      setMsg(r.enabled ? "Security is on for this business." : "Security is off.");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function addCheck(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/security/checks`, {
        method: "POST",
        body: JSON.stringify({ name, rules, response, templateIds: picked, enabled: true }),
      });
      setName("");
      setRules("");
      setResponse("alert");
      setPicked([]);
      await reload();
      setMsg("Security check saved.");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function remove(id: string) {
    setBusy(true);
    try {
      await api(`/api/v1/businesses/${businessId}/security/checks/${id}`, { method: "DELETE" });
      await reload();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="sa-card">
      <h2 className="sa-card-title">Security</h2>
      <Hint as="p" fixed="components-securitysettings-6d59f2c" className="sa-card-sub">
        Security is off until you turn it on. It reads a package when it is sent and tells Admins and Managers if something looks out of line. A normal result is silent.
      </Hint>
      <button className="sa-btn sa-btn-primary" type="button" disabled={busy} onClick={() => void toggle()}>
        {enabled ? "Turn Security off" : "Turn Security on"}
      </button>
      {enabled && (
        <>
          <h3 className="sa-card-title" style={{ marginTop: 24, fontSize: 18 }}>
            Security checks
          </h3>
          {checks.length === 0 && <p className="sa-hint">Add a check and write the watch rules in plain English.</p>}
          {checks.map((c) => (
            <div key={c.id} className="sa-notice" style={{ marginBottom: 10, flexWrap: "wrap", alignItems: "center" }}>
              <div style={{ flex: "1 1 240px", minWidth: 0 }}>
                <strong>{c.name}</strong>
                <div className="sa-hint" style={{ whiteSpace: "pre-wrap" }}>{c.rules}</div>
                <div className="sa-hint">
                  {RESPONSES.find((r) => r.id === c.response)?.label || "Alert only"}
                  {c.templateIds && c.templateIds.length > 0
                    ? ` · ${c.templateIds.length} ${c.templateIds.length === 1 ? "template" : "templates"}`
                    : " · All templates"}
                </div>
              </div>
              <button className="sa-btn sa-btn-ghost sa-btn-sm" type="button" disabled={busy} onClick={() => void remove(c.id)} aria-label={`Remove the Security check ${c.name}`}>
                Remove
              </button>
            </div>
          ))}
          <form onSubmit={addCheck}>
            <div className="sa-field">
              <label className="sa-label" htmlFor="sec-name">
                Check name
              </label>
              <input id="sec-name" className="sa-input" value={name} onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="sa-field">
              <label className="sa-label" htmlFor="sec-rules">
                Watch rules
              </label>
              <Hint as="span" fixed="components-securitysettings-23d3ab5" className="sa-hint">For example: flag unusual contract durations, odd quantities, or missing required details.</Hint>
              <textarea id="sec-rules" className="sa-input" rows={4} value={rules} onChange={(e) => setRules(e.target.value)} />
            </div>
            <div className="sa-field">
              <label className="sa-label" htmlFor="sec-response">
                If something is out of line
              </label>
              <select id="sec-response" className="sa-input" value={response} onChange={(e) => setResponse(e.target.value)}>
                {RESPONSES.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.label}
                  </option>
                ))}
              </select>
            </div>
            {templates.length > 0 && (
              <div className="sa-field">
                <span className="sa-label">Templates to watch</span>
                <Hint as="span" fixed="components-securitysettings-56c6ea7" className="sa-hint">Leave all unticked to watch every template.</Hint>
                {templates.map((t) => (
                  <label key={t.id} className="sa-checkbox-row">
                    <input
                      type="checkbox"
                      checked={picked.includes(t.id)}
                      onChange={(e) => setPicked(e.target.checked ? [...picked, t.id] : picked.filter((id) => id !== t.id))}
                    />
                    <span className="sa-checkbox-text">{t.name}</span>
                  </label>
                ))}
              </div>
            )}
            <button className="sa-btn sa-btn-secondary" type="submit" disabled={busy}>
              Save check
            </button>
          </form>
        </>
      )}
      {msg && (
        <Hint as="div" className="sa-notice sa-notice-ok">
          {msg}
        </Hint>
      )}
      {error && (
        <div className="sa-notice sa-notice-error" role="alert">
          {error}
        </div>
      )}
    </section>
  );
}
