import { FormEvent, Suspense, lazy, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { asList, normalizeTemplate, normalizeTemplates } from "../lists";
import { EmptyState } from "../components/AppUI";
import { focusSoon } from "../formFocus";
import { FIELD_TYPES, Pack, PackageClient, Template } from "../types";
import {
  MAX_CLIENT_COUNT,
  clientPartyValue,
  clientRoleLabel,
  effectiveClientCount,
  mergeTemplateClientRoles,
  orphanedFieldsForCount,
  partyBadgeText,
  partyClientIndex,
} from "../clientParty";
import {
  PackageNameLink,
  PackageOpenAction,
  PackageStatusCell,
  WaitingForCompanyBanner,
  packageRowClass,
  sortPackagesForList,
} from "./PackageListBits";
import { ClientPicker, ClientPickerValue } from "../components/ClientPicker";
import { TemplateSharePreview } from "./TemplateSharePreview";

// The document editor (with its HTML parser) loads only when the templates tab opens.
const TemplateEditor = lazy(() => import("../editor/TemplateEditor"));


function inheritedExpiry(templates: Template[], picked: string[], businessExpiry: number): number {
  let min = 0;
  for (const t of templates) {
    if (!picked.includes(t.id)) continue;
    if (t.expiryDays > 0 && (min === 0 || t.expiryDays < min)) min = t.expiryDays;
  }
  if (min > 0) return min;
  return businessExpiry || 30;
}

function packageExpiryHint(templates: Template[], picked: string[], businessExpiry: number): string {
  const days = inheritedExpiry(templates, picked, businessExpiry);
  const unit = days === 1 ? "day" : "days";
  const chosen = templates.some((t) => picked.includes(t.id) && t.expiryDays > 0);
  if (chosen) return `This package uses the template setting (${days} ${unit}).`;
  return `This package uses the business setting (${days} ${unit}).`;
}

export function PackagesPanel({
  businessId,
  onGoTemplates,
}: {
  businessId: string;
  onGoTemplates: () => void;
}) {
  const [packages, setPackages] = useState<Pack[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [loading, setLoading] = useState(true);
  const [picked, setPicked] = useState<string[]>([]);
  const [name, setName] = useState("");
  const [warning, setWarning] = useState("");
  const [error, setError] = useState("");
  const [drafting, setDrafting] = useState(false);
  const [sendingId, setSendingId] = useState<string | null>(null);
  const [lastLink, setLastLink] = useState("");
  const [lastLinks, setLastLinks] = useState<Array<{ index: number; role?: string; name: string; link: string }>>([]);
  const [copiedLink, setCopiedLink] = useState<string | null>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const [businessExpiry, setBusinessExpiry] = useState(0);
  const [packageExpiry, setPackageExpiry] = useState(0);
  const [clientDrafts, setClientDrafts] = useState<Array<{ clientId: string; name: string; email: string; phone: string; pin: string }>>([
    { clientId: "", name: "", email: "", phone: "", pin: "" },
  ]);

  const pickedTemplates = templates.filter((t) => picked.includes(t.id));
  const mergedClients = mergeTemplateClientRoles(pickedTemplates);
  const requiredClientCount = pickedTemplates.length > 0 ? mergedClients.count : 1;
  const requiredClientRoles = pickedTemplates.length > 0 ? mergedClients.roles : [""];

  useEffect(() => {
    setClientDrafts((prev) => {
      if (prev.length === requiredClientCount) return prev;
      return Array.from({ length: requiredClientCount }, (_, idx) => prev[idx] || { clientId: "", name: "", email: "", phone: "", pin: "" });
    });
  }, [requiredClientCount]);

  async function reload() {
    setError("");
    const [p, t] = await Promise.all([
      api<{ packages: Pack[] }>(`/api/v1/businesses/${businessId}/packages`),
      api<{ templates: Template[] }>(`/api/v1/businesses/${businessId}/templates`),
    ]);
    setPackages(asList(p.packages));
    setTemplates(normalizeTemplates(t.templates));
  }

  useEffect(() => {
    setLoading(true);
    reload()
      .catch((e) => setError((e as Error).message || "Could not load packages."))
      .finally(() => setLoading(false));
    api<{ business: { defaultExpiryDays: number } }>(`/api/v1/businesses/${businessId}`)
      .then((r) => setBusinessExpiry(r.business.defaultExpiryDays || 30))
      .catch(() => setBusinessExpiry(0));
  }, [businessId]);

  async function copyUrl(url: string) {
    try {
      await navigator.clipboard.writeText(url);
      setCopiedLink(url);
      window.setTimeout(() => setCopiedLink(null), 2500);
    } catch {
      setError("Could not copy automatically. Highlight the link and copy it manually.");
    }
  }

  async function draft(e: FormEvent) {
    e.preventDefault();
    if (drafting) return;
    setError("");
    setWarning("");
    if (!name.trim()) {
      setError("Give this signing package a clear name, such as the client's name and document.");
      focusSoon(() => nameRef.current);
      return;
    }
    if (picked.length === 0) {
      setError("Tick at least one template to include in this package.");
      return;
    }
    setDrafting(true);
    try {
      const payload: Record<string, unknown> = {
        name: name.trim(),
        templateIds: picked,
        fields: {},
        ...(packageExpiry > 0 ? { expiryDays: packageExpiry } : {}),
      };
      if (requiredClientCount > 1) {
        const slice = clientDrafts.slice(0, requiredClientCount);
        payload.clients = slice.map((c, idx) => ({
          name: c.name.trim(),
          email: c.email.trim(),
          phone: c.phone.trim(),
          ...(c.pin.trim() ? { pin: c.pin.trim() } : {}),
          ...(requiredClientRoles[idx] ? { role: requiredClientRoles[idx] } : {}),
        }));
        if (slice.some((c) => c.clientId)) {
          payload.clientIds = slice.map((c) => c.clientId || "");
        }
      } else {
        const c0 = clientDrafts[0] || { clientId: "", name: "", email: "", phone: "", pin: "" };
        if (c0.clientId) payload.clientId = c0.clientId;
        if (c0.name.trim()) payload.clientName = c0.name.trim();
        if (c0.email.trim()) payload.clientEmail = c0.email.trim();
        if (c0.phone.trim()) payload.clientPhone = c0.phone.trim();
        if (c0.pin.trim()) payload.pin = c0.pin.trim();
      }
      const res = await api<{ package: Pack; autoSign: { warning?: string } }>(
        `/api/v1/businesses/${businessId}/packages`,
        {
          method: "POST",
          body: JSON.stringify(payload),
        },
      );
      setWarning(res.autoSign?.warning || "");
      setName("");
      setPicked([]);
      setPackageExpiry(0);
      setClientDrafts([{ clientId: "", name: "", email: "", phone: "", pin: "" }]);
      await reload();
    } catch (err) {
      setError((err as Error).message || "Could not draft this package.");
    } finally {
      setDrafting(false);
    }
  }

  async function send(id: string) {
    if (sendingId) return;
    setSendingId(id);
    setError("");
    try {
      const res = await api<{ link: string; links?: Array<{ index: number; role?: string; name: string; link: string }> }>(
        `/api/v1/businesses/${businessId}/packages/${id}/send`,
        { method: "POST", body: "{}" },
      );
      setLastLink(res.link);
      setLastLinks(res.links || []);
      await reload();
    } catch (err) {
      setError((err as Error).message || "Could not create a signing link.");
    } finally {
      setSendingId(null);
    }
  }

  return (
    <>
      <section className="sa-card">
        <h2 className="sa-card-title">Create a signing package</h2>
        <p className="sa-card-sub">
          A Package bundles one or more templates into a single short link you send to a client or
          staff member. They open the link, read, sign, and finish without creating an account.
        </p>

        {loading ? (
          <p className="sa-card-sub" aria-live="polite">
            Loading templates and packages…
          </p>
        ) : templates.length === 0 ? (
          <div className="sa-notice sa-notice-info">
            <div>
              <strong>You need at least one template first.</strong> Create a template with your
              agreement text and signature fields, then come back here to send it.
              <div style={{ marginTop: 10 }}>
                <button
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  type="button"
                  onClick={onGoTemplates}
                >
                  Create your first template
                </button>
              </div>
            </div>
          </div>
        ) : (
          <form onSubmit={draft} noValidate>
            <div className="sa-field">
              <label className="sa-label" htmlFor="pkg-name">
                Package name
              </label>
              <span className="sa-hint">
                Helps you find this document later. Example: Lerato Dlamini Employment Contract 2027
              </span>
              <input
                ref={nameRef}
                id="pkg-name" data-sg-control="pkg.name"
                className="sa-input"
                placeholder="e.g. Client Quote #1042"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </div>


            <fieldset
              data-sg-control="pkg.templates"
              style={{
                border: "1px solid var(--signing-border)",
                borderRadius: 12,
                padding: 14,
                marginBottom: 16,
              }}
            >
              <legend style={{ padding: "0 8px", fontWeight: 700, fontSize: 13.5, color: "var(--signing-text-primary)" }}>
                Templates visible to your job title
              </legend>
              {templates.map((t) => (
                <label className="sa-checkbox-row" key={t.id} style={{ marginBottom: 8 }}>
                  <input
                    type="checkbox"
                    checked={picked.includes(t.id)}
                    onChange={(e) =>
                      setPicked(
                        e.target.checked ? [...picked, t.id] : picked.filter((x) => x !== t.id),
                      )
                    }
                  />
                  <span className="sa-checkbox-text">
                    {t.name}
                    <span className="sa-checkbox-sub">
                      {t.expiryDays > 0
                        ? `Signing links expire after ${t.expiryDays} ${t.expiryDays === 1 ? "day" : "days"}`
                        : `Uses the business setting${businessExpiry ? ` (${businessExpiry} ${businessExpiry === 1 ? "day" : "days"})` : ""}`}
                      {" · "}
                      {t.fields?.length || 0} fields
                      {effectiveClientCount(t.clientCount, t.fields) > 1
                        ? ` · ${effectiveClientCount(t.clientCount, t.fields)} clients`
                        : ""}
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>

            <div className="sa-field" style={{ marginTop: 14 }}>
              <label className="sa-label">
                {requiredClientCount > 1 ? `Clients (${requiredClientCount})` : "Client details"}
              </label>
              <span className="sa-hint">
                {requiredClientCount > 1
                  ? "Each client gets their own signing link and can sign in any order. You can save a draft now, and every client needs a name before you create the signing links."
                  : "You can save a draft now, and the client needs a name before you create the signing link. Email, phone and PIN are optional."}
              </span>
              {clientDrafts.slice(0, requiredClientCount).map((c, idx) => {
                const heading = clientRoleLabel(idx + 1, requiredClientRoles, requiredClientCount);
                return (
                  <div
                    key={idx}
                    className="sa-card sa-card-elevated"
                    style={{ padding: 12, marginTop: 8 }}
                  >
                    <div style={{ fontWeight: 600, fontSize: 13.5, marginBottom: 8 }}>{heading}</div>
                    <ClientPicker
                      businessId={businessId}
                      hideInputs
                      value={{ clientId: c.clientId, clientName: c.name, clientEmail: c.email, clientPhone: c.phone }}
                      onChange={(next: ClientPickerValue) =>
                        setClientDrafts((prev) =>
                          prev.map((item, i) =>
                            i === idx
                              ? { ...item, clientId: next.clientId, name: next.clientName, email: next.clientEmail, phone: next.clientPhone }
                              : item,
                          ),
                        )
                      }
                    />
                    <div className="sa-grid-2" style={{ gap: 10 }}>
                      <div>
                        <label className="sa-label" htmlFor={`pkg-client-name-${idx}`} style={{ fontSize: 12.5 }}>
                          Full name
                        </label>
                        <input
                          id={`pkg-client-name-${idx}`}
                          className="sa-input"
                          placeholder={idx === 0 ? "e.g. Lerato Dlamini" : `Full name for ${heading}`}
                          value={c.name}
                          onChange={(e) => {
                            const next = [...clientDrafts];
                            next[idx] = { ...c, name: e.target.value };
                            setClientDrafts(next);
                          }}
                        />
                      </div>
                      <div>
                        <label className="sa-label" htmlFor={`pkg-client-email-${idx}`} style={{ fontSize: 12.5 }}>
                          Email (optional)
                        </label>
                        <input
                          id={`pkg-client-email-${idx}`}
                          className="sa-input"
                          type="email"
                          placeholder="name@example.co.za"
                          value={c.email}
                          onChange={(e) => {
                            const next = [...clientDrafts];
                            next[idx] = { ...c, email: e.target.value };
                            setClientDrafts(next);
                          }}
                        />
                      </div>
                      <div>
                        <label className="sa-label" htmlFor={`pkg-client-phone-${idx}`} style={{ fontSize: 12.5 }}>
                          Phone (optional)
                        </label>
                        <input
                          id={`pkg-client-phone-${idx}`}
                          className="sa-input"
                          type="tel"
                          placeholder="+27 82 123 4567"
                          value={c.phone}
                          onChange={(e) => {
                            const next = [...clientDrafts];
                            next[idx] = { ...c, phone: e.target.value };
                            setClientDrafts(next);
                          }}
                        />
                      </div>
                      <div>
                        <label className="sa-label" htmlFor={`pkg-client-pin-${idx}`} style={{ fontSize: 12.5 }}>
                          PIN (optional)
                        </label>
                        <input
                          id={`pkg-client-pin-${idx}`}
                          className="sa-input"
                          placeholder="Leave blank for no PIN"
                          value={c.pin}
                          onChange={(e) => {
                            const next = [...clientDrafts];
                            next[idx] = { ...c, pin: e.target.value };
                            setClientDrafts(next);
                          }}
                        />
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>

            <div className="sa-field">
              <label className="sa-label" htmlFor="pkg-exp">
                Signing links expire after
              </label>
              <span className="sa-hint" id="pkg-exp-help">
                {packageExpiry > 0
                  ? "This package uses its own number for its new signing link. Choose 1 to 90 days."
                  : packageExpiryHint(templates, picked, businessExpiry)}
              </span>
              <label className="sa-checkbox-row">
                <input
                  type="checkbox"
                  checked={packageExpiry === 0}
                  onChange={(e) => setPackageExpiry(e.target.checked ? 0 : inheritedExpiry(templates, picked, businessExpiry))}
                />
                <span className="sa-checkbox-text">Use the template or business setting</span>
              </label>
              {packageExpiry > 0 && (
                <div className="sa-row" style={{ alignItems: "center", gap: 8 }}>
                  <input
                    id="pkg-exp" data-sg-control="pkg.expiry"
                    className="sa-input"
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={90}
                    step={1}
                    aria-describedby="pkg-exp-help"
                    value={packageExpiry}
                    onChange={(e) => setPackageExpiry(e.target.value === "" ? 0 : Number(e.target.value))}
                    style={{ width: 96 }}
                  />
                  <span>days</span>
                </div>
              )}
            </div>

            <button
              className="sa-btn sa-btn-primary"
              type="submit" data-sg-control="pkg.draft_submit"
              disabled={drafting}
              aria-busy={drafting}
            >
              {drafting ? "Creating draft…" : "Draft package"}
            </button>
          </form>
        )}

        {warning && (
          <div className="sa-notice sa-notice-warn" role="status" style={{ marginTop: 14 }}>
            <span>{warning}</span>
          </div>
        )}
        {error && (
          <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
            <span>{error}</span>
          </div>
        )}
        {(lastLinks.length > 0 || lastLink) && (
          <div className="sa-notice sa-notice-ok" role="status" style={{ marginTop: 14 }}>
            <div style={{ flex: 1 }}>
              <strong>{lastLinks.length > 1 ? "Signing links ready." : "Signing link ready."}</strong>{" "}
              Share each link with that person over WhatsApp or email:
              {(lastLinks.length > 0 ? lastLinks : [{ index: 1, name: "", link: lastLink }]).map((item) => {
                const who = item.name
                  ? item.role
                    ? `${item.name} (${item.role})`
                    : lastLinks.length > 1
                      ? `${item.name} (Client ${item.index})`
                      : item.name
                  : `Client ${item.index}`;
                return (
                  <div key={item.index} className="sa-secret-box" style={{ marginTop: 8 }}>
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 2 }}>{who}</div>
                      <code className="sa-mono">{item.link}</code>
                    </div>
                    <button
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      type="button"
                      onClick={() => copyUrl(item.link)}
                    >
                      {copiedLink === item.link ? "Copied" : "Copy link"}
                    </button>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </section>

      <section className="sa-card" data-sg-control="pkg.list">
        <h2 className="sa-card-title">Sent and drafted packages</h2>
        <p className="sa-card-sub">
          Press &ldquo;Create signing link&rdquo; on a draft when you are ready to share it.
        </p>

        {!loading && <WaitingForCompanyBanner businessId={businessId} packages={packages} />}
        {!loading && packages.length === 0 ? (
          <EmptyState
            role="rescue-nudging"
            title="No packages yet"
            description="Draft your first package above to generate a short signing link for a client or employee."
          />
        ) : (
          <div className="sa-table-wrap cs-pkg-table">
            <table className="sa-table">
              <thead>
                <tr>
                  <th>Package name</th>
                  <th>Status</th>
                  <th>Signing link</th>
                </tr>
              </thead>
              <tbody>
                {sortPackagesForList(packages).map((p) => {
                  const fullUrl = p.shortCode ? `https://signing.co.za/s/${p.shortCode}` : "";
                  return (
                    <tr key={p.id} className={packageRowClass(p)}>
                      <td>
                        <PackageNameLink businessId={businessId} pkg={p} />
                      </td>
                      <td>
                        <PackageStatusCell pkg={p} />
                        {p.status !== "draft" && !p.snapshotKey && (
                          <div className="sa-hint" style={{ marginTop: 6, color: "var(--signing-warning-text, #92400e)" }}>
                            Sent with an older version. Create and send a new package if the client still needs to sign.
                          </div>
                        )}
                      </td>
                      <td>
                        <div className="sa-row">
                          <PackageOpenAction businessId={businessId} pkg={p} />
                          {p.status === "draft" && (
                            <button
                              className="sa-btn sa-btn-primary sa-btn-sm"
                              type="button"
                              disabled={sendingId === p.id}
                              aria-busy={sendingId === p.id}
                              data-sg-control="pkg.send" data-sg-serious="true" onClick={() => send(p.id)}
                            >
                              {sendingId === p.id ? "Creating link…" : "Create signing link"}
                            </button>
                          )}
                          <Link
                            className="sa-btn sa-btn-secondary sa-btn-sm dup-list-btn"
                            to={"/app/b/" + encodeURIComponent(businessId) + "/packages/" + encodeURIComponent(p.id) + "/duplicate"}
                            aria-label={"Duplicate " + p.name + " for a different client"}
                          >
                            Duplicate
                          </Link>
                          {p.clients && p.clients.length > 1 ? (
                            <span className="sa-hint">
                              {p.clients.filter((c: PackageClient) => !!c.completedAt).length} of {p.clients.length} clients signed
                            </span>
                          ) : fullUrl ? (
                            <>
                              <code className="sa-mono">{fullUrl}</code>
                              <button
                                className="sa-btn sa-btn-ghost sa-btn-sm"
                                type="button"
                                onClick={() => copyUrl(fullUrl)}
                              >
                                {copiedLink === fullUrl ? "Copied" : "Copy"}
                              </button>
                            </>
                          ) : null}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}

function defaultTemplate(): Template {
  return {
    id: "",
    name: "New template",
    kind: "html",
    headerHtml: "",
    bodyHtml: "Agreement between the parties.",
    footerHtml: "Page X of Y",
    clientCount: 1,
    clientRoles: [],
    viewableByTitles: ["Administrator"],
    signingTitles: ["Administrator"],
    autoSign: true,
    expiryDays: 0,
    requireInitialsEveryPage: true,
    initialsCorner: "bottom-right",
    excludeFinalSignaturePage: true,
    fields: [
      { id: "sig", type: "signature", label: "Signature", party: "client", maxLength: 0, safeForAutoSign: false },
      { id: "ini", type: "initials", label: "Initials", party: "client", maxLength: 0, safeForAutoSign: false },
    ],
  };
}

export function TemplatesPanel({ businessId }: { businessId: string }) {
  const [businessExpiry, setBusinessExpiry] = useState(0);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [current, setCurrent] = useState<Template>(defaultTemplate);
  const [panel, setPanel] = useState(true);
  const hideSettingsRef = useRef<HTMLButtonElement>(null);
  const showSettingsRef = useRef<HTMLButtonElement>(null);
  const settingsTogglePending = useRef(false);

  function toggleSettings() {
    settingsTogglePending.current = true;
    setPanel((v) => !v);
  }

  // After Hide settings or Show settings, move keyboard focus to the button that replaced it.
  useEffect(() => {
    if (!settingsTogglePending.current) return;
    settingsTogglePending.current = false;
    const target = panel ? hideSettingsRef.current : showSettingsRef.current;
    target?.focus({ preventScroll: true });
  }, [panel]);
  const [saving, setSaving] = useState(false);
  const [savedMsg, setSavedMsg] = useState("");
  const [error, setError] = useState("");
  const [newFieldParty, setNewFieldParty] = useState("client");
  const [orphanBlockMsg, setOrphanBlockMsg] = useState<{ targetCount: number; blocks: Array<{ id: string; label: string; party: string }> } | null>(null);
  // Bumped when a different template is opened or a new one started.
  const [editorKey, setEditorKey] = useState("new-0");
  const editorSeq = useRef(0);
  function bumpEditorKey(id: string) {
    editorSeq.current += 1;
    setEditorKey((id || "new") + "-" + editorSeq.current);
  }

  async function loadTemplates() {
    const r = await api<{ templates: Template[] }>(`/api/v1/businesses/${businessId}/templates`);
    setTemplates(normalizeTemplates(r.templates));
  }

  useEffect(() => {
    loadTemplates().catch((e) => setError((e as Error).message || "Could not load templates."));
    api<{ business: { defaultExpiryDays: number } }>(`/api/v1/businesses/${businessId}`)
      .then((r) => setBusinessExpiry(r.business.defaultExpiryDays || 30))
      .catch(() => setBusinessExpiry(0));
  }, [businessId]);

  async function save() {
    if (saving) return;
    setError("");
    setSavedMsg("");
    if (!current.name.trim()) {
      setError("Give this template a name before saving.");
      return;
    }
    setSaving(true);
    try {
      const path = current.id
        ? `/api/v1/businesses/${businessId}/templates/${current.id}`
        : `/api/v1/businesses/${businessId}/templates`;
      const res = await api<{ template: Template }>(path, {
        method: current.id ? "PUT" : "POST",
        body: JSON.stringify(current),
      });
      setCurrent(normalizeTemplate(res.template));
      setSavedMsg("Template saved.");
      await loadTemplates();
    } catch (err) {
      setError((err as Error).message || "Could not save this template.");
    } finally {
      setSaving(false);
    }
  }

  const currentClientCount = effectiveClientCount(current.clientCount, current.fields);
  const currentClientRoles = current.clientRoles || [];

  function handleClientCountChange(nextCount: number) {
    const orphans = orphanedFieldsForCount(current.fields, nextCount);
    if (orphans.length > 0) {
      setOrphanBlockMsg({
        targetCount: nextCount,
        blocks: orphans.map((f) => ({ id: f.id, label: f.label || f.id, party: f.party })),
      });
      return;
    }
    setOrphanBlockMsg(null);
    const nextRoles = currentClientRoles.slice(0, nextCount);
    if (partyClientIndex(newFieldParty) > nextCount) {
      setNewFieldParty("client");
    }
    setCurrent({ ...current, clientCount: nextCount, clientRoles: nextRoles });
  }

  function reassignOrphansAndLower() {
    if (!orphanBlockMsg) return;
    const { targetCount } = orphanBlockMsg;
    const nextFields = current.fields.map((f) =>
      partyClientIndex(f.party) > targetCount ? { ...f, party: "client" } : f,
    );
    setOrphanBlockMsg(null);
    if (partyClientIndex(newFieldParty) > targetCount) setNewFieldParty("client");
    setCurrent({
      ...current,
      clientCount: targetCount,
      clientRoles: currentClientRoles.slice(0, targetCount),
      fields: nextFields,
    });
  }

  function addField(type: string, label: string) {
    const party = partyClientIndex(newFieldParty) > currentClientCount ? "client" : newFieldParty;
    const whoPrefix = party === "company"
      ? "Company "
      : currentClientCount > 1
        ? `${clientRoleLabel(partyClientIndex(party), currentClientRoles, currentClientCount)} `
        : "";
    setCurrent({
      ...current,
      fields: [
        ...current.fields,
        {
          id: `${type}-${Date.now().toString(36).slice(-4)}-${current.fields.length + 1}`,
          type,
          label: whoPrefix + label,
          party,
          maxLength: 80,
          safeForAutoSign: type !== "multiline",
        },
      ],
    });
  }

  return (
    <>
      <section className="sa-card">
        <div className="sa-between" style={{ marginBottom: 12 }}>
          <div>
            <h2 className="sa-card-title" style={{ marginBottom: 4 }}>
              Document templates
            </h2>
            <p className="sa-card-sub" style={{ marginBottom: 0 }}>
              A Template is a reusable document layout. Edit the white A4 document page on the left,
              and set who can use it and which fields the signer fills in on the right.
            </p>
          </div>
          <div className="sa-row">
            <button
              className="sa-btn sa-btn-secondary sa-btn-sm"
              type="button"
              onClick={() => {
                setCurrent(defaultTemplate());
                bumpEditorKey("");
                setSavedMsg("");
                setError("");
              }}
              data-sg-control="tpl.new"
            >
              + New template
            </button>
          </div>
        </div>

        {templates.length > 0 && (
          <div className="sa-row" data-sg-control="tpl.list">
            {templates.map((t) => (
              <button
                key={t.id}
                className={`sa-btn sa-btn-sm ${current.id === t.id ? "sa-btn-primary" : "sa-btn-secondary"}`}
                type="button"
                onClick={() => {
                  setCurrent(normalizeTemplate(t));
                  bumpEditorKey(t.id);
                  setSavedMsg("");
                  setError("");
                }}
              >
                {t.name}
              </button>
            ))}
          </div>
        )}
        <TemplateSharePreview businessId={businessId} templates={templates} current={current} />
      </section>

      {!panel && (
        <div className="sa-tpl-show-settings">
          <button
            ref={showSettingsRef}
            className="sa-btn sa-btn-ghost sa-btn-sm"
            type="button"
            aria-expanded={false}
            aria-controls="template-settings-panel"
            onClick={toggleSettings}
          >
            Show settings
          </button>
        </div>
      )}

      <div className={panel ? "sg-m3-supporting-pane" : ""}>
        <div data-sg-control="tpl.editor"><Suspense fallback={<div className="sa-paper" aria-busy="true">Loading the document editor…</div>}>
          <TemplateEditor
            value={{ headerHtml: current.headerHtml, bodyHtml: current.bodyHtml, footerHtml: current.footerHtml }}
            fields={current.fields.map((f) => ({
                    ...f,
                    partyLabel: partyBadgeText(f.party, currentClientRoles, currentClientCount),
                  }))}
            docKey={editorKey}
            onChange={(v) =>
              setCurrent((c) => ({ ...c, headerHtml: v.headerHtml, bodyHtml: v.bodyHtml, footerHtml: v.footerHtml }))
            }
            onSave={save}
            saving={saving}
            savedMsg={savedMsg}
            error={error}
          />
        </Suspense></div>

        <aside className="sa-card sg-m3-pane-sticky" id="template-settings-panel" hidden={!panel}>
            <div className="sa-tpl-settings-head">
              <h2 className="sa-card-title">Template settings</h2>
              <button
                ref={hideSettingsRef}
                className="sa-btn sa-btn-ghost sa-btn-sm"
                type="button"
                aria-expanded={true}
                aria-controls="template-settings-panel"
                onClick={toggleSettings}
              >
                Hide settings
              </button>
            </div>

            <div className="sa-field">
              <label className="sa-label" htmlFor="tpl-name">
                Template name
              </label>
              <input
                id="tpl-name" data-sg-control="tpl.name"
                className="sa-input"
                value={current.name}
                onChange={(e) => setCurrent({ ...current, name: e.target.value })}
              />
            </div>

            <div className="sa-field">
              <label className="sa-label" htmlFor="view-titles">
                Viewable by job title(s)
              </label>
              <span className="sa-hint">
                Comma-separated titles who can send this template. Example: Administrator, Sales
              </span>
              <input
                id="view-titles" data-sg-control="tpl.view_titles"
                className="sa-input"
                value={current.viewableByTitles.join(", ")}
                onChange={(e) =>
                  setCurrent({
                    ...current,
                    viewableByTitles: e.target.value
                      .split(",")
                      .map((s) => s.trim())
                      .filter(Boolean),
                  })
                }
              />
            </div>

            <div className="sa-field">
              <label className="sa-label" htmlFor="sign-titles">
                Signing job title(s)
              </label>
              <span className="sa-hint">
                Titles authorised to sign on behalf of your company.
              </span>
              <input
                id="sign-titles" data-sg-control="tpl.sign_titles"
                className="sa-input"
                value={current.signingTitles.join(", ")}
                onChange={(e) =>
                  setCurrent({
                    ...current,
                    signingTitles: e.target.value
                      .split(",")
                      .map((s) => s.trim())
                      .filter(Boolean),
                  })
                }
              />
            </div>

            <label className="sa-checkbox-row">
              <input
                type="checkbox"
                checked={current.autoSign}
                onChange={(e) => setCurrent({ ...current, autoSign: e.target.checked })}
              />
              <span className="sa-checkbox-text">
                Company Auto-Sign
                <span className="sa-checkbox-sub">
                  Applies the company Specimen automatically once the client signs.
                </span>
              </span>
            </label>

            <label className="sa-checkbox-row">
              <input
                type="checkbox"
                checked={current.requireInitialsEveryPage}
                onChange={(e) =>
                  setCurrent({ ...current, requireInitialsEveryPage: e.target.checked })
                }
              />
              <span className="sa-checkbox-text">Require initials on every page</span>
            </label>

            <div className="sa-field">
              <label className="sa-label" htmlFor="corner">
                Initials corner
              </label>
              <select
                id="corner"
                className="sa-select"
                value={current.initialsCorner}
                onChange={(e) => setCurrent({ ...current, initialsCorner: e.target.value })}
              >
                <option value="bottom-right">Bottom right</option>
                <option value="bottom-left">Bottom left</option>
                <option value="top-right">Top right</option>
                <option value="top-left">Top left</option>
              </select>
            </div>

            <label className="sa-checkbox-row">
              <input
                type="checkbox"
                checked={current.excludeFinalSignaturePage}
                onChange={(e) =>
                  setCurrent({ ...current, excludeFinalSignaturePage: e.target.checked })
                }
              />
              <span className="sa-checkbox-text">Exclude initials on the final signature page</span>
            </label>

            <div className="sa-field">
              <label className="sa-label" htmlFor="exp">
                Signing links expire after
              </label>
              <span className="sa-hint" id="exp-help">
                {current.expiryDays > 0
                  ? "This template uses its own number for new signing links. Choose 1 to 90 days."
                  : `This template uses the business setting${businessExpiry ? ` (${businessExpiry} ${businessExpiry === 1 ? "day" : "days"})` : ""}.`}
              </span>
              <label className="sa-checkbox-row">
                <input
                  type="checkbox"
                  checked={!current.expiryDays}
                  onChange={(e) =>
                    setCurrent({
                      ...current,
                      expiryDays: e.target.checked ? 0 : businessExpiry || 30,
                    })
                  }
                />
                <span className="sa-checkbox-text">
                  Use the business setting
                  {businessExpiry ? ` (${businessExpiry} ${businessExpiry === 1 ? "day" : "days"})` : ""}
                </span>
              </label>
              {current.expiryDays > 0 && (
                <div className="sa-row" style={{ alignItems: "center", gap: 8 }}>
                  <input
                    id="exp"
                    className="sa-input"
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={90}
                    step={1}
                    aria-describedby="exp-help"
                    value={current.expiryDays}
                    onChange={(e) =>
                      setCurrent({ ...current, expiryDays: e.target.value === "" ? 0 : Number(e.target.value) })
                    }
                    style={{ width: 96 }}
                  />
                  <span>days</span>
                </div>
              )}
            </div>

            <div className="sa-field" style={{ marginTop: 18 }}>
              <label className="sa-label" htmlFor="tpl-client-count">
                How many clients sign?
              </label>
              <span className="sa-hint">
                Each client gets their own signing link and fills in only the blocks assigned to them.
              </span>
              <select
                id="tpl-client-count"
                className="sa-input"
                value={currentClientCount}
                onChange={(e) => handleClientCountChange(Number(e.target.value))}
              >
                {Array.from({ length: MAX_CLIENT_COUNT }, (_, idx) => idx + 1).map((n) => (
                  <option key={n} value={n}>
                    {n === 1 ? "1 client" : `${n} clients`}
                  </option>
                ))}
              </select>
            </div>

            {orphanBlockMsg && (
              <div className="sa-notice sa-notice-warn" role="alert" style={{ marginBottom: 12 }}>
                <div>
                  <strong>
                    Cannot lower to {orphanBlockMsg.targetCount} {orphanBlockMsg.targetCount === 1 ? "client" : "clients"} yet.
                  </strong>{" "}
                  These blocks still belong to a removed client:{" "}
                  {orphanBlockMsg.blocks
                    .map((b) => `${b.label} (${partyBadgeText(b.party, currentClientRoles, currentClientCount)})`)
                    .join(", ")}
                  . Reassign or delete them below first.
                  <div className="sa-row" style={{ marginTop: 8 }}>
                    <button
                      type="button"
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      onClick={reassignOrphansAndLower}
                    >
                      Move them to Client 1 and lower
                    </button>
                    <button
                      type="button"
                      className="sa-btn sa-btn-ghost sa-btn-sm"
                      onClick={() => setOrphanBlockMsg(null)}
                    >
                      Keep {currentClientCount} clients
                    </button>
                  </div>
                </div>
              </div>
            )}

            {currentClientCount > 1 && (
              <div className="sa-field" style={{ marginBottom: 14 }}>
                <span className="sa-label">Client role names (optional)</span>
                <span className="sa-hint">
                  Example: Tenant, Co-Tenant, Guarantor. Leave blank to show Client 1, Client 2.
                </span>
                <div style={{ display: "grid", gap: 6, marginTop: 6 }}>
                  {Array.from({ length: currentClientCount }, (_, idx) => (
                    <input
                      key={idx}
                      className="sa-input"
                      aria-label={`Role name for Client ${idx + 1}`}
                      placeholder={`Client ${idx + 1} role (optional)`}
                      value={currentClientRoles[idx] || ""}
                      onChange={(e) => {
                        const next = Array.from({ length: currentClientCount }, (_, j) => currentClientRoles[j] || "");
                        next[idx] = e.target.value;
                        setCurrent({ ...current, clientRoles: next });
                      }}
                    />
                  ))}
                </div>
              </div>
            )}

            <h3 className="sa-card-title" style={{ fontSize: 15, marginTop: 18 }}>
              Add fillable input blocks
            </h3>
            <div className="sa-field" style={{ marginBottom: 10 }}>
              <label className="sa-label" htmlFor="tpl-new-party" style={{ fontSize: 12.5 }}>
                Assign new blocks to
              </label>
              <select
                id="tpl-new-party"
                className="sa-input"
                value={newFieldParty}
                onChange={(e) => setNewFieldParty(e.target.value)}
              >
                {Array.from({ length: currentClientCount }, (_, idx) => idx + 1).map((n) => (
                  <option key={n} value={clientPartyValue(n)}>
                    {clientRoleLabel(n, currentClientRoles, currentClientCount)}
                  </option>
                ))}
                <option value="company">Company</option>
              </select>
            </div>
            <div className="sa-row" style={{ marginBottom: 14 }}>
              {FIELD_TYPES.map(([id, label]) => (
                <button
                  key={id}
                  className="sa-btn sa-btn-ghost sa-btn-sm"
                  type="button"
                  onClick={() => addField(id, label)}
                >
                  + {label}
                </button>
              ))}
            </div>

            {current.fields.map((f, i) => (
              <div
                key={f.id}
                className="sa-card sa-card-elevated"
                style={{ padding: 14, marginBottom: 10 }}
              >
                <div className="sa-between" style={{ marginBottom: 8, gap: 8 }}>
                  <strong style={{ fontSize: 13.5 }}>{f.label || f.type}</strong>
                  <div className="sa-row" style={{ gap: 6 }}>
                    <span className="sa-pill" style={{ fontSize: 11.5 }}>
                      {partyBadgeText(f.party, currentClientRoles, currentClientCount)}
                    </span>
                    <button
                      type="button"
                      className="sa-btn sa-btn-ghost sa-btn-sm"
                      aria-label={`Remove block ${f.label || f.id}`}
                      onClick={() => {
                        const next = current.fields.filter((_, idx) => idx !== i);
                        setCurrent({ ...current, fields: next });
                        setOrphanBlockMsg(null);
                      }}
                    >
                      Remove
                    </button>
                  </div>
                </div>
                <div className="sa-field" style={{ marginBottom: 8 }}>
                  <label className="sa-label" style={{ fontSize: 12.5 }}>
                    Label
                    <input
                      className="sa-input"
                      value={f.label}
                      onChange={(e) => {
                        const fields = [...current.fields];
                        fields[i] = { ...f, label: e.target.value };
                        setCurrent({ ...current, fields });
                      }}
                    />
                  </label>
                </div>
                <div className="sa-field" style={{ marginBottom: 8 }}>
                  <label className="sa-label" style={{ fontSize: 12.5 }}>
                    Who fills this in?
                    <select
                      className="sa-input"
                      value={f.party || "client"}
                      onChange={(e) => {
                        const fields = [...current.fields];
                        fields[i] = { ...f, party: e.target.value };
                        setCurrent({ ...current, fields });
                        setOrphanBlockMsg(null);
                      }}
                    >
                      {Array.from({ length: currentClientCount }, (_, idx) => idx + 1).map((n) => (
                        <option key={n} value={clientPartyValue(n)}>
                          {clientRoleLabel(n, currentClientRoles, currentClientCount)}
                        </option>
                      ))}
                      <option value="company">Company</option>
                    </select>
                  </label>
                </div>
                {f.type !== "signature" && f.type !== "initials" && (
                  <>
                    <div className="sa-field" style={{ marginBottom: 8 }}>
                      <label className="sa-label" style={{ fontSize: 12.5 }}>
                        Max length
                        <input
                          className="sa-input"
                          type="number"
                          value={f.maxLength}
                          onChange={(e) => {
                            const fields = [...current.fields];
                            fields[i] = { ...f, maxLength: Number(e.target.value) };
                            setCurrent({ ...current, fields });
                          }}
                        />
                      </label>
                    </div>
                    <label className="sa-checkbox-row" style={{ marginBottom: 0 }}>
                      <input
                        type="checkbox"
                        checked={f.safeForAutoSign}
                        onChange={(e) => {
                          const fields = [...current.fields];
                          fields[i] = { ...f, safeForAutoSign: e.target.checked };
                          setCurrent({ ...current, fields });
                        }}
                      />
                      <span className="sa-checkbox-text">Safe for Auto-Sign</span>
                    </label>
                  </>
                )}
              </div>
            ))}

            {savedMsg && (
              <div className="sa-notice sa-notice-ok" role="status">
                <span>{savedMsg}</span>
              </div>
            )}
            {error && (
              <div className="sa-notice sa-notice-error" role="alert">
                <span>{error}</span>
              </div>
            )}

            <button
              className="sa-btn sa-btn-primary"
              type="button"
              style={{ width: "100%" }}
              disabled={saving}
              aria-busy={saving}
              data-sg-control={current.id ? "tpl.save_existing" : "tpl.save"} data-sg-serious={current.id ? "true" : undefined} onClick={save}
            >
              {saving ? "Saving template…" : "Save template"}
            </button>
        </aside>
      </div>
    </>
  );
}
