import { useEffect, useMemo, useState } from "react";
import { api } from "../api";
import { Template } from "../types";

function suggestSlug(name: string): string {
  const s = name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 80)
    .replace(/-+$/g, "");
  return s.length >= 2 ? s : "template";
}

export function TemplatePermalinkCard({
  businessId,
  businessHandle,
  template,
  canManage,
  onUpdated,
}: {
  businessId: string;
  businessHandle: string;
  template: Template;
  canManage: boolean;
  onUpdated: (t: Template) => void;
}) {
  const suggested = useMemo(() => suggestSlug(template.name || ""), [template.name]);
  const [draftHandle, setDraftHandle] = useState(template.handle || "");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    setDraftHandle(template.handle || "");
    setMsg("");
    setErr("");
  }, [template.id, template.handle]);

  const isPublished = Boolean(template.id) && template.publishState !== "draft";
  const hasBizHandle = Boolean(businessHandle.trim());
  const hasTplHandle = Boolean((template.handle || "").trim());
  const hasPermalink = hasBizHandle && hasTplHandle;
  const origin = typeof window !== "undefined" ? window.location.origin : "https://signing.co.za";

  const shareUrl = hasPermalink
    ? `${origin}/doc/${businessHandle}/${template.handle}`
    : template.publicId
      ? `${origin}/doc/${template.publicId}`
      : "";

  async function saveHandle(nextHandle: string) {
    if (!template.id || busy) return;
    setBusy(true);
    setMsg("");
    setErr("");
    try {
      const res = await api<{ template: Template }>(
        `/api/v1/businesses/${encodeURIComponent(businessId)}/templates/${encodeURIComponent(template.id)}/permalink`,
        {
          method: "PATCH",
          body: JSON.stringify({ handle: nextHandle }),
        }
      );
      onUpdated(res.template);
      setMsg(nextHandle ? "Template handle saved." : "Template handle removed.");
    } catch (e) {
      setErr((e as Error).message || "Could not update template handle.");
    } finally {
      setBusy(false);
    }
  }

  async function togglePublicProfile(nextVal: boolean) {
    if (!template.id || busy) return;
    setBusy(true);
    setMsg("");
    setErr("");
    try {
      const res = await api<{ template: Template }>(
        `/api/v1/businesses/${encodeURIComponent(businessId)}/templates/${encodeURIComponent(template.id)}/permalink`,
        {
          method: "PATCH",
          body: JSON.stringify({ publicProfile: nextVal }),
        }
      );
      onUpdated(res.template);
      setMsg(nextVal ? "Listed on your public profile." : "Unlisted from your public profile.");
    } catch (e) {
      setErr((e as Error).message || "Could not update public listing.");
    } finally {
      setBusy(false);
    }
  }

  function copyLink() {
    if (!shareUrl || !isPublished) return;
    void navigator.clipboard?.writeText(shareUrl).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  }

  if (!template.id) return null;

  const listDisabled = !canManage || !hasPermalink || busy;
  const listReason = !hasBizHandle
    ? "Claim a business handle in Business settings first."
    : !hasTplHandle
      ? "Save a template handle above first."
      : "";

  return (
    <div className="sa-field" style={{ marginTop: 18, paddingTop: 14, borderTop: "1px solid rgba(148,163,184,0.18)" }}>
      <span className="sa-label">Template link and public profile</span>
      <span className="sa-hint">
        Anyone with the link can view and copy a published template.
      </span>

      <div className="sa-row" style={{ gap: 8, alignItems: "center", flexWrap: "wrap", marginTop: 8 }}>
        <button
          type="button"
          className="sa-btn sa-btn-secondary sa-btn-sm"
          disabled={!isPublished || !shareUrl}
          title={!isPublished ? "Publish this template first to share its link." : shareUrl}
          onClick={copyLink}
        >
          {copied ? "Link copied" : "Copy link"}
        </button>
        {!isPublished ? (
          <span className="sa-hint" style={{ margin: 0 }}>
            Publish this template first to share its link.
          </span>
        ) : (
          <span className="sa-hint" style={{ margin: 0, wordBreak: "break-all" }}>
            {shareUrl}
          </span>
        )}
      </div>

      {canManage && (
        <div style={{ marginTop: 12 }}>
          <label className="sa-label" htmlFor="tpl-handle-input" style={{ fontSize: 13 }}>
            Template handle (optional permalink)
          </label>
          <span className="sa-hint">
            {hasBizHandle
              ? `Permalink: ${origin}/doc/${businessHandle}/${draftHandle || suggested}`
              : "Claim a business handle in Business settings to activate /doc/<business>/<template> permalinks."}
          </span>
          <div className="sa-row" style={{ gap: 8, alignItems: "center", flexWrap: "wrap", marginTop: 6 }}>
            <input
              id="tpl-handle-input"
              className="sa-input"
              type="text"
              value={draftHandle}
              placeholder={suggested}
              onChange={(e) => setDraftHandle(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""))}
              style={{ flex: 1, minWidth: 180 }}
              disabled={busy}
            />
            <button
              type="button"
              className="sa-btn sa-btn-secondary sa-btn-sm"
              disabled={busy || draftHandle === (template.handle || "")}
              onClick={() => void saveHandle(draftHandle || suggested)}
            >
              {draftHandle ? "Save handle" : "Use suggested"}
            </button>
            {hasTplHandle && (
              <button
                type="button"
                className="sa-btn sa-btn-ghost sa-btn-sm"
                disabled={busy}
                onClick={() => void saveHandle("")}
              >
                Remove
              </button>
            )}
          </div>
        </div>
      )}

      <label
        className="sa-checkbox-row"
        style={{ marginTop: 12, opacity: listDisabled ? 0.6 : 1 }}
        title={listReason || "Show this template on your public /doc/<business> page"}
      >
        <input
          type="checkbox"
          checked={Boolean(template.publicProfile)}
          disabled={listDisabled}
          onChange={(e) => void togglePublicProfile(e.target.checked)}
        />
        <span className="sa-checkbox-text">
          List on public profile
          <span className="sa-checkbox-sub">
            {listReason || "Shows this published template on your public /doc/" + businessHandle + " page and allows search indexing."}
          </span>
        </span>
      </label>

      {msg && <p className="sa-hint" style={{ color: "#86efac", marginTop: 6 }}>{msg}</p>}
      {err && <p className="sa-hint" style={{ color: "#fca5a5", marginTop: 6 }} role="alert">{err}</p>}
    </div>
  );
}
