import { useState } from "react";
import { api } from "../api";
import { formatShortDateTime, summarizeTemplateChanges, type TemplateSnapshotLike } from "../lib/templateDiff";
import type { TemplateComment, TemplateVersion } from "../types";
import "./TemplateReviewPanel.css";

type CommentsProps = {
  businessId: string;
  templateId: string;
  allowComments: boolean;
  publishedLock: boolean;
  canManage: boolean;
  comments: TemplateComment[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onApplySuggestion: (comment: TemplateComment, replacementText: string) => boolean;
};

export function TemplateCommentsTab({
  businessId,
  templateId,
  allowComments,
  publishedLock,
  canManage,
  comments,
  loading,
  onRefresh,
  onApplySuggestion,
}: CommentsProps) {
  const [filter, setFilter] = useState<"open" | "all">("open");
  const [newBody, setNewBody] = useState("");
  const [posting, setPosting] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [rewordId, setRewordId] = useState<string | null>(null);
  const [rewordText, setRewordText] = useState("");
  const [replyOpen, setReplyOpen] = useState<Record<string, boolean>>({});
  const [replyText, setReplyText] = useState<Record<string, string>>({});
  const [err, setErr] = useState("");
  const [info, setInfo] = useState("");

  if (!templateId) {
    return (
      <p className="sa-hint">Save this template first to view or add review comments.</p>
    );
  }

  const visible = filter === "open" ? comments.filter((c) => c.status === "open") : comments;

  const postNew = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newBody.trim() || posting) return;
    setPosting(true);
    setErr("");
    try {
      await api(`/api/v1/businesses/${businessId}/templates/${templateId}/comments`, {
        method: "POST",
        body: JSON.stringify({
          kind: "comment",
          anchor: { type: "document" },
          body: newBody.trim(),
        }),
      });
      setNewBody("");
      await onRefresh();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not add comment");
    } finally {
      setPosting(false);
    }
  };

  const sendReply = async (cid: string) => {
    const txt = (replyText[cid] || "").trim();
    if (!txt || busyId) return;
    setBusyId(cid);
    setErr("");
    try {
      await api(`/api/v1/businesses/${businessId}/templates/${templateId}/comments/${cid}/replies`, {
        method: "POST",
        body: JSON.stringify({ body: txt }),
      });
      setReplyText((p) => ({ ...p, [cid]: "" }));
      setReplyOpen((p) => ({ ...p, [cid]: false }));
      await onRefresh();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not add reply");
    } finally {
      setBusyId(null);
    }
  };

  const toggleResolve = async (c: TemplateComment, resolved: boolean) => {
    if (busyId) return;
    setBusyId(c.id);
    setErr("");
    try {
      await api(`/api/v1/businesses/${businessId}/templates/${templateId}/comments/${c.id}/resolve`, {
        method: "POST",
        body: JSON.stringify({ resolved }),
      });
      await onRefresh();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not update comment");
    } finally {
      setBusyId(null);
    }
  };

  const decide = async (c: TemplateComment, decision: "accept" | "reject" | "reword", appliedText?: string) => {
    if (busyId) return;
    setBusyId(c.id);
    setErr("");
    setInfo("");
    try {
      const textToApply = decision === "reword" ? (appliedText || "").trim() : (c.suggestionText || "").trim();
      if (decision === "accept" || decision === "reword") {
        if (!textToApply) {
          setErr("Enter the wording to apply.");
          setBusyId(null);
          return;
        }
        const replaced = onApplySuggestion(c, textToApply);
        await api(`/api/v1/businesses/${businessId}/templates/${templateId}/comments/${c.id}/decision`, {
          method: "POST",
          body: JSON.stringify({ decision, appliedText: textToApply }),
        });
        setRewordId(null);
        setInfo(
          replaced
            ? "Wording updated in the editor. Save or Save as new version when ready."
            : "Decision logged. The original quote was not found verbatim in the current draft, so check the wording manually."
        );
      } else {
        await api(`/api/v1/businesses/${businessId}/templates/${templateId}/comments/${c.id}/decision`, {
          method: "POST",
          body: JSON.stringify({ decision: "reject" }),
        });
        setInfo("Suggestion rejected and logged.");
      }
      await onRefresh();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not record decision");
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="tr-panel" aria-label="Template comments panel">
      <div className="tr-panel-head">
        <div className="tr-filter" role="tablist" aria-label="Filter comments">
          <button
            type="button"
            role="tab"
            aria-selected={filter === "open"}
            className={"tr-filter-btn" + (filter === "open" ? " is-on" : "")}
            onClick={() => setFilter("open")}
          >
            Open ({comments.filter((c) => c.status === "open").length})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={filter === "all"}
            className={"tr-filter-btn" + (filter === "all" ? " is-on" : "")}
            onClick={() => setFilter("all")}
          >
            All ({comments.length})
          </button>
        </div>
        <span className="tr-pill">{allowComments ? "Shared comments on" : "Shared comments off"}</span>
      </div>

      {publishedLock && (
        <p className="sa-hint" style={{ margin: 0 }}>
          Unpublish this template before accepting or rewording suggestions.
        </p>
      )}

      {info && (
        <div className="sa-notice sa-notice-ok" role="status">
          <span>{info}</span>
        </div>
      )}
      {err && (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{err}</span>
        </div>
      )}

      <form onSubmit={(e) => void postNew(e)} style={{ display: "grid", gap: 6 }}>
        <textarea
          className="sa-input"
          rows={2}
          placeholder="Add an internal comment on this template..."
          value={newBody}
          onChange={(e) => setNewBody(e.target.value)}
        />
        <div style={{ display: "flex", justifyContent: "flex-end" }}>
          <button type="submit" className="sa-btn sa-btn-secondary sa-btn-sm" disabled={posting || !newBody.trim()}>
            {posting ? "Adding..." : "Add comment"}
          </button>
        </div>
      </form>

      {loading && comments.length === 0 && <p className="sa-hint">Loading comments...</p>}
      {!loading && visible.length === 0 && (
        <p className="sa-hint" style={{ margin: 0 }}>
          {filter === "open" ? "No open comments." : "No comments yet."}
        </p>
      )}

      {visible.map((c) => (
        <article key={c.id} className={"tr-card" + (c.status !== "open" ? " is-muted" : "")}>
          <div className="tr-card-head">
            <span className="tr-author">{c.authorName}</span>
            <div className="tr-meta">
              <span>{c.versionLabel}</span>
              <span>{formatShortDateTime(c.createdAt)}</span>
              <span className={`tr-pill tr-pill-${c.status}`}>{c.status}</span>
              {c.outdated && <span className="tr-pill tr-pill-outdated">Outdated</span>}
            </div>
          </div>

          {c.anchor?.type !== "document" && c.anchor?.quote && (
            <div className="tr-quote">"{c.anchor.quote}"</div>
          )}

          {c.kind === "suggestion" && c.suggestionText && (
            <div className="tr-suggest">
              <strong>Suggestion:</strong> {c.suggestionText}
              {c.appliedText && c.status === "reworded" && (
                <div style={{ marginTop: 4 }}>
                  <strong>Applied:</strong> {c.appliedText}
                </div>
              )}
            </div>
          )}

          {c.body && <p className="tr-body">{c.body}</p>}

          {c.decidedByName && c.status !== "open" && (
            <div className="tr-meta">
              {c.status} by {c.decidedByName} {c.decidedAt ? formatShortDateTime(c.decidedAt) : ""}
            </div>
          )}

          {c.replies && c.replies.length > 0 && (
            <div className="tr-replies">
              {c.replies.map((r) => (
                <div key={r.id}>
                  <strong>{r.authorName}</strong>{" "}
                  <span style={{ fontSize: 11, color: "#64748b" }}>{formatShortDateTime(r.createdAt)}</span>
                  <div>{r.body}</div>
                </div>
              ))}
            </div>
          )}

          {rewordId === c.id && (
            <div className="tr-reword-box">
              <label className="sa-label" htmlFor={`reword-${c.id}`}>Reword before applying</label>
              <textarea
                id={`reword-${c.id}`}
                className="sa-input"
                rows={2}
                value={rewordText}
                onChange={(e) => setRewordText(e.target.value)}
                autoFocus
              />
              <div className="tr-actions">
                <button
                  type="button"
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  disabled={busyId === c.id || publishedLock}
                  onClick={() => void decide(c, "reword", rewordText)}
                >
                  Apply rewording
                </button>
                <button type="button" className="sa-btn sa-btn-ghost sa-btn-sm" onClick={() => setRewordId(null)}>
                  Cancel
                </button>
              </div>
            </div>
          )}

          {replyOpen[c.id] && (
            <div className="tr-reply-row">
              <input
                className="sa-input"
                placeholder="Write a reply..."
                value={replyText[c.id] || ""}
                onChange={(e) => setReplyText((p) => ({ ...p, [c.id]: e.target.value }))}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.shiftKey) {
                    e.preventDefault();
                    void sendReply(c.id);
                  }
                }}
                autoFocus
              />
              <button
                type="button"
                className="sa-btn sa-btn-primary sa-btn-sm"
                disabled={busyId === c.id}
                onClick={() => void sendReply(c.id)}
              >
                Send
              </button>
            </div>
          )}

          <div className="tr-actions">
            {canManage && c.kind === "suggestion" && c.status === "open" && rewordId !== c.id && (
              <>
                <button
                  type="button"
                  className="sa-btn sa-btn-primary sa-btn-sm"
                  disabled={busyId === c.id || publishedLock}
                  onClick={() => void decide(c, "accept")}
                >
                  Accept
                </button>
                <button
                  type="button"
                  className="sa-btn sa-btn-secondary sa-btn-sm"
                  disabled={busyId === c.id || publishedLock}
                  onClick={() => {
                    setRewordId(c.id);
                    setRewordText(c.suggestionText || "");
                  }}
                >
                  Reword
                </button>
                <button
                  type="button"
                  className="sa-btn sa-btn-ghost sa-btn-sm"
                  disabled={busyId === c.id}
                  onClick={() => void decide(c, "reject")}
                >
                  Reject
                </button>
              </>
            )}
            <button
              type="button"
              className="sa-btn sa-btn-ghost sa-btn-sm"
              onClick={() => setReplyOpen((p) => ({ ...p, [c.id]: !p[c.id] }))}
            >
              Reply
            </button>
            {canManage && c.status === "open" && c.kind === "comment" && (
              <button
                type="button"
                className="sa-btn sa-btn-ghost sa-btn-sm"
                disabled={busyId === c.id}
                onClick={() => void toggleResolve(c, true)}
              >
                Resolve
              </button>
            )}
            {canManage && c.status === "resolved" && (
              <button
                type="button"
                className="sa-btn sa-btn-ghost sa-btn-sm"
                disabled={busyId === c.id}
                onClick={() => void toggleResolve(c, false)}
              >
                Reopen
              </button>
            )}
          </div>
        </article>
      ))}
    </div>
  );
}

type VersionsProps = {
  templateId: string;
  currentVersion: number;
  publishedVersion?: number;
  publishedLock: boolean;
  canManage: boolean;
  versions: TemplateVersion[];
  currentSnapshot: TemplateSnapshotLike;
  loading: boolean;
  restoringVersion: number | null;
  onRestore: (v: TemplateVersion) => Promise<void>;
  onOpenSaveVersion: () => void;
};

export function TemplateVersionsTab({
  templateId,
  currentVersion,
  publishedVersion,
  publishedLock,
  canManage,
  versions,
  currentSnapshot,
  loading,
  restoringVersion,
  onRestore,
  onOpenSaveVersion,
}: VersionsProps) {
  const [viewVer, setViewVer] = useState<TemplateVersion | null>(null);
  const [compareVer, setCompareVer] = useState<TemplateVersion | null>(null);

  if (!templateId) {
    return <p className="sa-hint">Save this template first to track versions.</p>;
  }

  const compareDiff = compareVer ? summarizeTemplateChanges(compareVer, currentSnapshot) : null;

  return (
    <div className="tr-panel" aria-label="Template version history">
      <div className="tr-panel-head">
        <strong style={{ fontSize: 13 }}>Version history</strong>
        {canManage && !publishedLock && (
          <button type="button" className="sa-btn sa-btn-secondary sa-btn-sm" onClick={onOpenSaveVersion}>
            Save as new version
          </button>
        )}
      </div>

      {publishedLock && (
        <p className="sa-hint" style={{ margin: 0 }}>
          Published on version {versions.find((v) => v.versionNumber === publishedVersion)?.label || `v${publishedVersion || currentVersion}`}. Unpublish to save or restore a version.
        </p>
      )}

      {loading && versions.length === 0 && <p className="sa-hint">Loading versions...</p>}

      {versions.map((v) => (
        <article key={v.versionNumber} className="tr-card">
          <div className="tr-card-head">
            <strong style={{ fontSize: 13.5 }}>{v.label}</strong>
            <div className="tr-meta">
              {v.versionNumber === currentVersion && <span className="tr-pill tr-pill-open">Current</span>}
              {publishedVersion === v.versionNumber && <span className="tr-pill tr-pill-published">Published</span>}
            </div>
          </div>
          <div className="tr-meta">
            <span>{formatShortDateTime(v.createdAt)}</span>
            {v.createdByName && <span>by {v.createdByName}</span>}
          </div>
          {v.note && <p className="tr-ver-note">{v.note}</p>}
          <div className="tr-actions">
            <button type="button" className="sa-btn sa-btn-ghost sa-btn-sm" onClick={() => setViewVer(v)}>
              View
            </button>
            <button type="button" className="sa-btn sa-btn-ghost sa-btn-sm" onClick={() => setCompareVer(v)}>
              Compare
            </button>
            {canManage && !publishedLock && v.versionNumber !== currentVersion && (
              <button
                type="button"
                className="sa-btn sa-btn-secondary sa-btn-sm"
                disabled={restoringVersion !== null}
                onClick={() => void onRestore(v)}
              >
                {restoringVersion === v.versionNumber ? "Restoring..." : "Restore"}
              </button>
            )}
          </div>
        </article>
      ))}

      {viewVer && (
        <div className="sa-dialog-backdrop" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) setViewVer(null); }}>
          <div className="sa-dialog tr-version-dialog" role="dialog" aria-modal="true" aria-labelledby="ver-view-title">
            <h3 id="ver-view-title" className="sa-dialog-title">
              {viewVer.label} ({formatShortDateTime(viewVer.createdAt)})
            </h3>
            {viewVer.note && <p className="sa-hint" style={{ marginTop: 0 }}>{viewVer.note}</p>}
            <div className="tr-modal-body">
              <div style={{ fontWeight: 700, marginBottom: 8 }}>{viewVer.name}</div>
              {viewVer.headerHtml && <div dangerouslySetInnerHTML={{ __html: viewVer.headerHtml }} />}
              <div dangerouslySetInnerHTML={{ __html: viewVer.bodyHtml }} />
              {viewVer.footerHtml && <div dangerouslySetInnerHTML={{ __html: viewVer.footerHtml }} />}
            </div>
            <div className="sa-dialog-actions">
              <button type="button" className="sa-btn sa-btn-primary" onClick={() => setViewVer(null)}>
                Close
              </button>
            </div>
          </div>
        </div>
      )}

      {compareVer && compareDiff && (
        <div className="sa-dialog-backdrop" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) setCompareVer(null); }}>
          <div className="sa-dialog tr-version-dialog" role="dialog" aria-modal="true" aria-labelledby="ver-cmp-title">
            <h3 id="ver-cmp-title" className="sa-dialog-title">
              Compare {compareVer.label} to current draft
            </h3>
            <div className="tr-diff-summary">
              <ul className="tr-diff-bullets">
                {compareDiff.bullets.map((b, i) => <li key={i}>{b}</li>)}
              </ul>
            </div>
            <div className="tr-modal-body">
              {compareDiff.lines.filter((l) => l.kind !== "same").length === 0 ? (
                <p className="sa-hint" style={{ margin: 0 }}>No wording differences between {compareVer.label} and the current draft.</p>
              ) : (
                <div style={{ display: "grid", gap: 6, fontSize: 13 }}>
                  {compareDiff.lines.filter((l) => l.kind !== "same").map((l, idx) => (
                    <div key={idx}>
                      {l.before && <div className="tr-diff-del">- {l.before}</div>}
                      {l.after && <div className="tr-diff-add">+ {l.after}</div>}
                    </div>
                  ))}
                </div>
              )}
            </div>
            <div className="sa-dialog-actions">
              <button type="button" className="sa-btn sa-btn-primary" onClick={() => setCompareVer(null)}>
                Close
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
