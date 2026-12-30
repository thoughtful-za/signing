import { useEffect, useMemo, useState } from "react";
import { api } from "../api";
import { Template } from "../types";
import { HANDLE_HELP, SHORT_HANDLE_MESSAGE, handleProblem, normalizeHandle, suggestHandle } from "../handleRules";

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
  const suggested = useMemo(() => suggestHandle(template.name || ""), [template.name]);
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

  const [check, setCheck] = useState<{ value: string; available: boolean; reason?: string } | null>(null);
  const normalized = normalizeHandle(draftHandle);
  const localProblem = normalized === (template.handle || "") ? "" : handleProblem(normalized, template.name || "", "template");

  useEffect(() => {
    if (!canManage || !template.id || !normalized || normalized === (template.handle || "")) return;
    const problem = handleProblem(normalized, template.name || "", "template");
    if (problem && problem !== SHORT_HANDLE_MESSAGE) return;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      api<{ available: boolean; reason?: string }>(
        "/api/v1/businesses/" + encodeURIComponent(businessId) + "/templates/" + encodeURIComponent(template.id) + "/handle-check?handle=" + encodeURIComponent(normalized)
      ).then((r) => {
        if (!cancelled) setCheck({ value: normalized, available: r.available, reason: r.reason });
      }).catch(() => {
        // Saving still checks the handle on the server.
      });
    }, 300);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [businessId, template.id, template.handle, template.name, normalized, canManage]);

  const currentCheck = check && check.value === normalized && normalized !== (template.handle || "") ? check : null;
  const inlineError =
    err ||
    (currentCheck && !currentCheck.available
      ? currentCheck.reason || "This template handle is already taken. Choose a different one."
      : currentCheck?.available ? "" : localProblem);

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
    nextHandle = normalizeHandle(nextHandle);
    const problem = handleProblem(nextHandle, template.name || "", "template");
    const granted = currentCheck?.available && currentCheck.value === nextHandle;
    if (problem && !granted) {
      setErr(problem);
      document.getElementById("tpl-handle-input")?.focus();
      return;
    }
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
              onChange={(e) => { setDraftHandle(e.target.value.toLowerCase()); setErr(""); setMsg(""); }}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  if (normalized && normalized !== (template.handle || "")) void saveHandle(normalized);
                }
              }}
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              aria-invalid={Boolean(inlineError)}
              aria-describedby={inlineError ? "tpl-handle-help tpl-handle-error" : "tpl-handle-help"}
              style={{ flex: 1, minWidth: 180 }}
              disabled={busy}
            />
            <button
              type="button"
              className="sa-btn sa-btn-secondary sa-btn-sm"
              disabled={busy || normalized === (template.handle || "") || (!normalized && !suggested)}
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
          <span className="sa-hint" id="tpl-handle-help">
            Must be different from other template handles in this business. {HANDLE_HELP}
          </span>
          {inlineError && <p id="tpl-handle-error" className="sa-hint" style={{ color: "#fca5a5", marginTop: 6 }} role="alert">{inlineError}</p>}
          {!inlineError && currentCheck?.available && <p className="sa-hint" style={{ color: "#86efac", marginTop: 6 }} aria-live="polite">This template handle is available.</p>}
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
      {!canManage && err && <p className="sa-hint" style={{ color: "#fca5a5", marginTop: 6 }} role="alert">{err}</p>}
    </div>
  );
}
