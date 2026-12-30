import { FormEvent, useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, ApiError } from "../api";
import { asList, normalizeTemplates } from "../lists";
import { EmptyState } from "../components/AppUI";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { focusSoon } from "../formFocus";
import { Pack, PackageClient, Template } from "../types";
import {
  clientRoleLabel,
  effectiveClientCount,
  mergeTemplateClientRoles,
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
import Hint, { useHintState } from "../components/Hint";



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
  const navigate = useNavigate();
  const [packages, setPackages] = useState<Pack[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [draftOnly, setDraftOnly] = useState(false);
  const [loading, setLoading] = useState(true);
  const [picked, setPicked] = useState<string[]>([]);
  const [name, setName] = useState("");
  const [warning, setWarning] = useHintState("");
  const [error, setError] = useState("");
  const [limitHit, setLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");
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
    const listed = normalizeTemplates(t.templates);
    const usable = listed.filter((tmpl) => tmpl.publishState !== "draft");
    setTemplates(usable);
    setDraftOnly(usable.length === 0 && listed.some((tmpl) => tmpl.publishState === "draft"));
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
    setLimitHit("");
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
      if (res.package?.id) {
        navigate("/app/b/" + encodeURIComponent(businessId) + "/packages/" + encodeURIComponent(res.package.id));
      }
    } catch (err) {
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not draft this package.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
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
              <strong>You need at least one published template first.</strong>{" "}
              {draftOnly
                ? "Publish a template with your agreement text and signature fields, then come back here to send it."
                : "Create a template with your agreement text and signature fields, publish it, then come back here to send it."}
              <div style={{ marginTop: 10 }}>
                <button
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  type="button"
                  onClick={onGoTemplates}
                >
                  {draftOnly ? "Publish a template" : "Create your first template"}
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
              <Hint as="span" fixed="pages-workspacepanelsa-9e3d598" className="sa-hint">
                Helps you find this document later. Example: Lerato Dlamini Employment Contract 2027
              </Hint>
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
              <Hint as="span" fixed="pages-workspacepanelsa-7e42a75" className="sa-hint">
                {requiredClientCount > 1
                  ? "Each client gets their own signing link and can sign in any order. You can save a draft now, and every client needs a name before you create the signing links."
                  : "You can save a draft now, and the client needs a name before you create the signing link. Email, phone and PIN are optional."}
              </Hint>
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
              <Hint as="span" fixed="pages-workspacepanelsa-888fc3c" className="sa-hint" id="pkg-exp-help">
                {packageExpiry > 0
                  ? "This package uses its own number for its new signing link. Choose 1 to 90 days."
                  : packageExpiryHint(templates, picked, businessExpiry)}
              </Hint>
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
          <Hint as="div" className="sa-notice sa-notice-warn" style={{ marginTop: 14 }}>
            <span>{warning}</span>
          </Hint>
        )}
        {error && !limitHit && (
          <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
            <span>{error}</span>
          </div>
        )}
        {error && limitHit && (
          <div style={{ marginTop: 14 }}>
            <LimitPrompt businessId={businessId} limit={limitHit} message={error} />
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

export { TemplatesPanel } from "./TemplatesPanel";
