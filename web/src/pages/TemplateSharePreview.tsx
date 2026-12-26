import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import { focusSoon } from "../formFocus";
import { Template } from "../types";
import { templateHasUnsavedEdits } from "./templatePreviewLabels";
import "./TemplatePreviewPage.css";

type PreviewLink = {
  templateId: string;
  enabled: boolean;
  archived?: boolean;
  token?: string;
  url?: string;
  createdAt?: string;
};

/**
 * Share preview: lets someone who can use a saved template make a link that
 * anyone can open without signing in. The link shows the latest saved version
 * and can be turned off at any time.
 */
export function TemplateSharePreview({
  businessId,
  templates,
  current,
  onlyTemplateId,
}: {
  businessId: string;
  templates: Template[];
  current: Template;
  /** When set, show the Share preview control for this one template only (template detail view). */
  onlyTemplateId?: string;
}) {
  const saved = templates.filter(
    (t) => t.id && !(t as Template & { archived?: boolean }).archived && (!onlyTemplateId || t.id === onlyTemplateId),
  );
  const only = Boolean(onlyTemplateId);
  const [openId, setOpenId] = useState<string | null>(null);
  const [links, setLinks] = useState<Record<string, PreviewLink>>({});
  const [busyId, setBusyId] = useState<string | null>(null);
  const [confirmOffId, setConfirmOffId] = useState<string | null>(null);
  const [status, setStatus] = useState<Record<string, { text: string; error?: boolean }>>({});
  const linkInputRefs = useRef<Record<string, HTMLInputElement | null>>({});
  const shareButtonRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const keepButtonRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const confirmButtonRefs = useRef<Record<string, HTMLButtonElement | null>>({});

  useEffect(() => {
    setOpenId(null);
    setLinks({});
    setConfirmOffId(null);
    setStatus({});
  }, [businessId]);

  const path = (tid: string) => "/api/v1/businesses/" + businessId + "/templates/" + tid + "/preview-link";

  function say(tid: string, text: string, error = false) {
    setStatus((s) => ({ ...s, [tid]: { text, error } }));
  }

  async function openShare(t: Template) {
    if (busyId) return;
    setOpenId(t.id);
    setConfirmOffId(null);
    say(t.id, "");
    setBusyId(t.id);
    try {
      const r = await api<{ previewLink: PreviewLink }>(path(t.id));
      let link = r.previewLink;
      if (!link.enabled) {
        const made = await api<{ previewLink: PreviewLink }>(path(t.id), { method: "POST", body: "{}" });
        link = made.previewLink;
        say(t.id, "Preview link created. Copy it and send it to anyone who should see this template.");
      }
      setLinks((l) => ({ ...l, [t.id]: link }));
      focusSoon(() => linkInputRefs.current[t.id], true);
    } catch (err) {
      say(t.id, (err as Error).message || "Could not create the preview link.", true);
    } finally {
      setBusyId(null);
    }
  }

  async function copyLink(t: Template) {
    const input = linkInputRefs.current[t.id];
    const url = links[t.id]?.url || "";
    try {
      await navigator.clipboard.writeText(url);
      say(t.id, "Link copied.");
    } catch {
      input?.focus();
      input?.select();
      say(t.id, "Could not copy automatically. The link is selected, so press Ctrl+C or Cmd+C to copy it.", true);
    }
  }

  function askTurnOff(t: Template) {
    setConfirmOffId(t.id);
    say(t.id, "");
    focusSoon(() => keepButtonRefs.current[t.id]);
  }

  function cancelTurnOff(t: Template) {
    setConfirmOffId(null);
    focusSoon(() => confirmButtonRefs.current[t.id]);
  }

  async function turnOff(t: Template) {
    if (busyId) return;
    setBusyId(t.id);
    try {
      await api(path(t.id) + "/off", { method: "POST", body: "{}" });
      setLinks((l) => ({ ...l, [t.id]: { templateId: t.id, enabled: false } }));
      setConfirmOffId(null);
      say(t.id, "Preview link turned off. Anyone who opens the old link will see that the preview is no longer available.");
      focusSoon(() => shareButtonRefs.current[t.id]);
    } catch (err) {
      say(t.id, (err as Error).message || "Could not turn off the preview link.", true);
    } finally {
      setBusyId(null);
    }
  }

  function closeShare(t: Template) {
    setOpenId(null);
    setConfirmOffId(null);
    focusSoon(() => shareButtonRefs.current[t.id]);
  }

  return (
    <div className="tp-share">
      <h3 className="tp-share-title">Share a preview</h3>
      <p className="tp-share-sub">
        Make a link that anyone can open without signing in, to see what a template looks like. They can read it, but
        they cannot fill it in or sign it.
      </p>
      {saved.length === 0 ? (
        <p className="tp-share-sub">
          {only
            ? current.id
              ? "This template is archived, so it cannot be shared for preview. Unarchive it to share a preview link."
              : "Save this template first. Then you can make a preview link here."
            : current.id ? "No saved templates yet." : "Save this template first. Then it will appear here with a Share preview button."}
        </p>
      ) : (
        <ul className="tp-share-list">
          {saved.map((t) => {
            const link = links[t.id];
            const open = openId === t.id;
            const st = status[t.id];
            const panelId = "tp-share-panel-" + t.id;
            return (
              <li key={t.id} className="tp-share-item">
                <div className="tp-share-row">
                  {!only && (
                    <span className="tp-share-name">
                      {t.name}
                      {link?.enabled && <span className="tp-share-state">Preview link on</span>}
                    </span>
                  )}
                  {only && link?.enabled && <span className="tp-share-state">Preview link on</span>}
                  <button
                    ref={(el) => {
                      shareButtonRefs.current[t.id] = el;
                    }}
                    className="sa-btn sa-btn-secondary sa-btn-sm"
                    type="button"
                    aria-expanded={open}
                    aria-controls={panelId}
                    data-sg-control="tpl.preview_toggle"
                    data-sg-serious="true"
                    disabled={busyId === t.id}
                    onClick={() => (open ? closeShare(t) : void openShare(t))}
                  >
                    {busyId === t.id && !link ? "Creating link..." : open ? "Hide preview link" : "Share preview"}
                  </button>
                </div>
                {open && (
                  <div className="tp-share-panel" id={panelId}>
                    {link?.enabled && link.url ? (
                      <>
                        <label className="sa-label" htmlFor={"tp-share-url-" + t.id}>
                          Preview link for {t.name}
                        </label>
                        <div className="tp-share-link-row">
                          <input
                            ref={(el) => {
                              linkInputRefs.current[t.id] = el;
                            }}
                            id={"tp-share-url-" + t.id}
                            className="sa-input"
                            type="text"
                            readOnly
                            value={link.url}
                            onFocus={(e) => e.currentTarget.select()}
                          />
                          <button className="sa-btn sa-btn-primary sa-btn-sm" type="button" onClick={() => void copyLink(t)}>
                            Copy
                          </button>
                          <a
                            className="sa-btn sa-btn-secondary sa-btn-sm"
                            href={link.url}
                            target="_blank"
                            rel="noopener noreferrer"
                          >
                            Open preview
                          </a>
                        </div>
                        <p className="tp-share-sub" style={{ marginTop: 10, marginBottom: 0 }}>
                          This link always shows the latest saved version of this template.
                          {templateHasUnsavedEdits(current as never, t as never) &&
                            " You have unsaved changes, so the preview shows the last saved version until you save."}
                        </p>
                        {confirmOffId === t.id ? (
                          <div className="tp-share-confirm" role="group" aria-labelledby={"tp-off-q-" + t.id}>
                            <p id={"tp-off-q-" + t.id}>
                              Turn off this link? Anyone who has it will see that the preview is no longer available. If
                              you share a preview again later, you get a new link.
                            </p>
                            <div className="tp-share-actions" style={{ marginTop: 0 }}>
                              <button
                                ref={(el) => {
                                  keepButtonRefs.current[t.id] = el;
                                }}
                                className="sa-btn sa-btn-secondary sa-btn-sm"
                                type="button"
                                onClick={() => cancelTurnOff(t)}
                              >
                                Keep link
                              </button>
                              <button
                                className="sa-btn sa-btn-primary sa-btn-sm"
                                type="button"
                                disabled={busyId === t.id}
                                onClick={() => void turnOff(t)}
                              >
                                {busyId === t.id ? "Turning off..." : "Turn off link"}
                              </button>
                            </div>
                          </div>
                        ) : (
                          <div className="tp-share-actions">
                            <button
                              ref={(el) => {
                                confirmButtonRefs.current[t.id] = el;
                              }}
                              className="sa-btn sa-btn-ghost sa-btn-sm"
                              type="button"
                              onClick={() => askTurnOff(t)}
                            >
                              Turn off link
                            </button>
                          </div>
                        )}
                      </>
                    ) : link && !link.enabled ? (
                      <>
                        <p>The preview link is off.</p>
                        <div className="tp-share-actions" style={{ marginTop: 0 }}>
                          <button
                            className="sa-btn sa-btn-primary sa-btn-sm"
                            type="button"
                            disabled={busyId === t.id}
                            onClick={() => void openShare(t)}
                          >
                            {busyId === t.id ? "Creating link..." : "Create new preview link"}
                          </button>
                        </div>
                      </>
                    ) : null}
                    <p
                      className={"tp-share-status" + (st?.error ? " is-error" : "")}
                      role={st?.error ? "alert" : "status"}
                    >
                      {st?.text || ""}
                    </p>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
