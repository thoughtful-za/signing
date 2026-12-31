import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api";
import { formatShortDateTime } from "../lib/templateDiff";
import type { CommentAnchor, TemplateComment } from "../types";
import "./SharedCommentsDrawer.css";

type SharedCommentsResponse = {
  allowComments: boolean;
  signedIn: boolean;
  viewerName?: string;
  comments: TemplateComment[];
  openCount?: number;
  versionNumber?: number;
  versionLabel?: string;
};

type Props = {
  apiBase: string; // e.g. "/v1/template-previews/<token>" or "/v1/public/doc/<a>/<b>"
  allowComments?: boolean;
  paperSelector?: string; // CSS selector for the rendered document container
};

export function SharedCommentsDrawer({ apiBase, allowComments, paperSelector = ".tp-paper, .pd-paper" }: Props) {
  const [data, setData] = useState<SharedCommentsResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState("");
  const [kind, setKind] = useState<"comment" | "suggestion">("comment");
  const [anchor, setAnchor] = useState<CommentAnchor>({ type: "document" });
  const [body, setBody] = useState("");
  const [suggestionText, setSuggestionText] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [selectionQuote, setSelectionQuote] = useState("");
  const [replyOpen, setReplyOpen] = useState<Record<string, boolean>>({});
  const [replyText, setReplyText] = useState<Record<string, string>>({});
  const [replyBusy, setReplyBusy] = useState<string | null>(null);
  const composerRef = useRef<HTMLTextAreaElement | null>(null);

  const load = useCallback(async () => {
    if (!allowComments) return;
    setLoading(true);
    try {
      const res = await api<SharedCommentsResponse>(`${apiBase}/comments`);
      setData(res);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load comments");
    } finally {
      setLoading(false);
    }
  }, [apiBase, allowComments]);

  useEffect(() => {
    void load();
  }, [load]);

  // Listen for text selections inside the rendered document so signed-in reviewers
  // can anchor comments or suggestions to selected words or lines.
  useEffect(() => {
    if (!allowComments || !data?.signedIn) return;
    const onSelection = () => {
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed) {
        setSelectionQuote("");
        return;
      }
      const txt = sel.toString().replace(/\s+/g, " ").trim();
      if (!txt || txt.length < 2) {
        setSelectionQuote("");
        return;
      }
      const node = sel.anchorNode;
      const el = node instanceof HTMLElement ? node : node?.parentElement;
      if (!el || !el.closest(paperSelector)) {
        setSelectionQuote("");
        return;
      }
      setSelectionQuote(txt.slice(0, 260));
    };
    document.addEventListener("mouseup", onSelection);
    document.addEventListener("keyup", onSelection);
    return () => {
      document.removeEventListener("mouseup", onSelection);
      document.removeEventListener("keyup", onSelection);
    };
  }, [allowComments, data?.signedIn, paperSelector]);

  if (!allowComments) return null;

  const signInHref = `/?next=${encodeURIComponent(window.location.pathname + window.location.search)}`;

  const startSelectionReview = (nextKind: "comment" | "suggestion") => {
    const q = selectionQuote;
    if (!q) return;
    setKind(nextKind);
    setAnchor({ type: "selection", part: "bodyHtml", quote: q });
    if (nextKind === "suggestion") {
      setSuggestionText(q);
    }
    setSelectionQuote("");
    window.getSelection()?.removeAllRanges();
    setTimeout(() => composerRef.current?.focus(), 20);
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submitting) return;
    setSubmitting(true);
    setErr("");
    try {
      await api(`${apiBase}/comments`, {
        method: "POST",
        body: JSON.stringify({
          kind,
          anchor,
          body,
          suggestionText: kind === "suggestion" ? suggestionText : "",
        }),
      });
      setBody("");
      setSuggestionText("");
      setAnchor({ type: "document" });
      setKind("comment");
      await load();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not post comment");
    } finally {
      setSubmitting(false);
    }
  };

  const submitReply = async (cid: string) => {
    const txt = (replyText[cid] || "").trim();
    if (!txt || replyBusy) return;
    setReplyBusy(cid);
    setErr("");
    try {
      await api(`${apiBase}/comments/${encodeURIComponent(cid)}/replies`, {
        method: "POST",
        body: JSON.stringify({ body: txt }),
      });
      setReplyText((prev) => ({ ...prev, [cid]: "" }));
      setReplyOpen((prev) => ({ ...prev, [cid]: false }));
      await load();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not post reply");
    } finally {
      setReplyBusy(null);
    }
  };

  return (
    <section className="sc-wrap" aria-label="Template review comments">
      {selectionQuote && data?.signedIn && (
        <div className="sc-selection-bar" role="region" aria-label="Selected text actions">
          <span className="sc-selection-quote">Selected: "{selectionQuote}"</span>
          <div style={{ display: "flex", gap: 8 }}>
            <button type="button" className="sa-btn sa-btn-secondary sa-btn-sm" onClick={() => startSelectionReview("comment")}>
              Comment on selection
            </button>
            <button type="button" className="sa-btn sa-btn-primary sa-btn-sm" onClick={() => startSelectionReview("suggestion")}>
              Suggest wording
            </button>
          </div>
        </div>
      )}

      <div className="sc-head">
        <h2 className="sc-title">
          Comments and suggestions
          {data?.versionLabel && <span className="sc-badge">{data.versionLabel}</span>}
        </h2>
        {data?.signedIn && (
          <span style={{ fontSize: 12, color: "#64748b" }}>
            Highlight words in the document to anchor a comment, or comment on the whole document.
          </span>
        )}
      </div>

      {!data?.signedIn && (
        <div className="sc-signin-box">
          <span style={{ fontSize: 14 }}>Only signed-in Signing.co.za users can leave comments or suggestions.</span>
          <a className="sa-btn sa-btn-primary sa-btn-sm" href={signInHref}>
            Sign in to comment
          </a>
        </div>
      )}

      {data?.signedIn && (
        <form className="sc-composer" onSubmit={(e) => void submit(e)}>
          <div className="sc-composer-row">
            <div className="sc-kind-tabs" role="tablist" aria-label="Comment type">
              <button
                type="button"
                role="tab"
                aria-selected={kind === "comment"}
                className={"sc-kind-btn" + (kind === "comment" ? " is-on" : "")}
                onClick={() => setKind("comment")}
              >
                Comment
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={kind === "suggestion"}
                className={"sc-kind-btn" + (kind === "suggestion" ? " is-on" : "")}
                onClick={() => setKind("suggestion")}
              >
                Suggest wording
              </button>
            </div>
            <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
              {anchor.type !== "document" && anchor.quote ? (
                <>
                  <span className="sc-anchor-pill" title={anchor.quote}>
                    On: "{anchor.quote}"
                  </span>
                  <button
                    type="button"
                    className="sa-btn sa-btn-ghost sa-btn-sm"
                    onClick={() => setAnchor({ type: "document" })}
                  >
                    Whole doc
                  </button>
                </>
              ) : (
                <span style={{ fontSize: 12, color: "#64748b" }}>Whole document</span>
              )}
            </div>
          </div>

          {kind === "suggestion" && (
            <div style={{ marginBottom: 8 }}>
              <label style={{ display: "block", fontSize: 12, fontWeight: 600, marginBottom: 4 }} htmlFor="sc-suggest-input">
                Suggested replacement text
              </label>
              <textarea
                id="sc-suggest-input"
                ref={composerRef}
                className="sc-textarea"
                placeholder="Write the replacement wording..."
                value={suggestionText}
                onChange={(e) => setSuggestionText(e.target.value)}
                required
              />
            </div>
          )}

          <textarea
            ref={kind === "comment" ? composerRef : undefined}
            className="sc-textarea"
            aria-label={kind === "suggestion" ? "Note about your suggestion (optional)" : "Write a comment"}
            placeholder={kind === "suggestion" ? "Optional note explaining your suggestion..." : "Write a comment..."}
            value={body}
            onChange={(e) => setBody(e.target.value)}
            required={kind === "comment"}
          />

          <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 8 }}>
            <button type="submit" className="sa-btn sa-btn-primary sa-btn-sm" disabled={submitting}>
              {submitting ? "Posting..." : kind === "suggestion" ? "Post suggestion" : "Post comment"}
            </button>
          </div>
        </form>
      )}

      {err && (
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginBottom: 12 }}>
          <span>{err}</span>
        </div>
      )}

      {loading && !data && <p style={{ fontSize: 13, color: "#64748b" }}>Loading comments...</p>}

      {data && data.comments.length === 0 && (
        <p style={{ fontSize: 13, color: "#64748b", margin: 0 }}>No comments yet.</p>
      )}

      {data && data.comments.length > 0 && (
        <div className="sc-list">
          {data.comments.map((c) => (
            <article key={c.id} className={"sc-item" + (c.status !== "open" ? " is-resolved" : "")}>
              <div className="sc-item-head">
                <span className="sc-author">{c.authorName}</span>
                <div className="sc-meta">
                  <span>{c.versionLabel}</span>
                  <span>{formatShortDateTime(c.createdAt)}</span>
                  <span className={`sc-status sc-status-${c.status}`}>{c.status}</span>
                  {c.outdated && <span className="sc-status sc-status-outdated">Outdated</span>}
                </div>
              </div>

              {c.anchor?.type !== "document" && c.anchor?.quote && (
                <div className="sc-quote">"{c.anchor.quote}"</div>
              )}

              {c.kind === "suggestion" && c.suggestionText && (
                <div className="sc-suggestion-box">
                  <strong>Suggested:</strong> {c.suggestionText}
                  {c.appliedText && c.status === "reworded" && (
                    <div style={{ marginTop: 4 }}>
                      <strong>Applied wording:</strong> {c.appliedText}
                    </div>
                  )}
                </div>
              )}

              {c.body && <p className="sc-body">{c.body}</p>}

              {c.replies && c.replies.length > 0 && (
                <div className="sc-replies">
                  {c.replies.map((r) => (
                    <div key={r.id} className="sc-reply">
                      <strong>{r.authorName}</strong>{" "}
                      <span style={{ fontSize: 11, color: "#64748b" }}>{formatShortDateTime(r.createdAt)}</span>
                      <div>{r.body}</div>
                    </div>
                  ))}
                </div>
              )}

              {data.signedIn && (
                <div style={{ marginTop: 8 }}>
                  {replyOpen[c.id] ? (
                    <div className="sc-reply-form">
                      <input
                        className="sc-reply-input"
                        placeholder="Write a reply..."
                        value={replyText[c.id] || ""}
                        onChange={(e) => setReplyText((prev) => ({ ...prev, [c.id]: e.target.value }))}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" && !e.shiftKey) {
                            e.preventDefault();
                            void submitReply(c.id);
                          }
                        }}
                        autoFocus
                      />
                      <button
                        type="button"
                        className="sa-btn sa-btn-primary sa-btn-sm"
                        disabled={replyBusy === c.id}
                        onClick={() => void submitReply(c.id)}
                      >
                        Reply
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      className="sa-btn sa-btn-ghost sa-btn-sm"
                      onClick={() => setReplyOpen((prev) => ({ ...prev, [c.id]: true }))}
                    >
                      Reply
                    </button>
                  )}
                </div>
              )}
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
