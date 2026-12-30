import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api";
import { EnlargeButton } from "./SpecimenEnlarge";
import Hint, { useHintState } from "../components/Hint";

export type CopyPart = "signature" | "initials";

export type CopySource = {
  businessId: string;
  businessName: string;
  png: string;
  savedAt: string;
};

function formatWhen(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return (
    d.toLocaleString("en-ZA", {
      timeZone: "Africa/Johannesburg",
      day: "numeric",
      month: "short",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    }) + " SAST"
  );
}

/** Loads the other businesses this person can copy each part from. */
export function useCopySources(businessId: string, reloadKey: unknown) {
  const [sources, setSources] = useState<Record<CopyPart, CopySource[] | null>>({ signature: null, initials: null });
  const load = useCallback(async () => {
    const get = async (part: CopyPart) => {
      try {
        const r = await api<{ sources: CopySource[] | null }>(
          "/api/v1/businesses/" + businessId + "/specimen/copy-sources?part=" + part,
        );
        return r.sources || [];
      } catch {
        return [];
      }
    };
    const [signature, initials] = await Promise.all([get("signature"), get("initials")]);
    setSources({ signature, initials });
  }, [businessId]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  return { sources, reloadSources: load };
}

export function CopyFromOtherBusiness({
  businessId,
  part,
  sources,
  specimenEnabled,
  onCopied,
}: {
  businessId: string;
  part: CopyPart;
  sources: CopySource[] | null;
  specimenEnabled: boolean;
  onCopied: () => Promise<void>;
}) {
  const label = part;
  const title = part === "signature" ? "Signature" : "Initials";
  const other = part === "signature" ? "initials were" : "signature was";
  const [open, setOpen] = useState(false);
  const [copying, setCopying] = useState<string | null>(null);
  const [notice, setNotice] = useHintState("");
  const [error, setError] = useState("");
  const dialogRef = useRef<HTMLDialogElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const reasonId = "sp-copy-reason-" + part;
  const loading = sources === null;
  const none = sources !== null && sources.length === 0;
  const reason = none ? "No saved " + label + " in your other businesses yet" : "";

  useEffect(() => {
    const dlg = dialogRef.current;
    if (!dlg) return;
    if (open && !dlg.open) {
      dlg.showModal();
      const first = listRef.current?.querySelector<HTMLElement>("button.sp-copy-pick");
      (first || listRef.current)?.focus();
    } else if (!open && dlg.open) {
      dlg.close();
    }
  }, [open]);

  const close = useCallback(() => {
    if (copying) return;
    setOpen(false);
    window.setTimeout(() => buttonRef.current?.focus(), 0);
  }, [copying]);

  async function pick(src: CopySource) {
    if (copying) return;
    setCopying(src.businessId);
    setError("");
    try {
      await api("/api/v1/businesses/" + businessId + "/specimen/copy", {
        method: "POST",
        body: JSON.stringify({ part, sourceBusinessId: src.businessId }),
      });
      await onCopied();
      setNotice(
        title +
          " copied from " +
          src.businessName +
          ". It is now your Current " +
          label +
          " here. Your " +
          other +
          " not changed." +
          (specimenEnabled ? "" : " It will not be used on documents until your Specimen is enabled."),
      );
      setCopying(null);
      setOpen(false);
      window.setTimeout(() => buttonRef.current?.focus(), 0);
    } catch (e) {
      setCopying(null);
      setError((e as Error).message || "Could not copy your " + label + ". Please try again.");
    }
  }

  return (
    <div className="sp-copy">
      <button
        ref={buttonRef}
        type="button"
        className="sa-btn sa-btn-secondary sp-copy-btn"
        aria-disabled={none || loading ? true : undefined}
        aria-describedby={none ? reasonId : undefined}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => {
          if (none || loading) return;
          setNotice("");
          setError("");
          setOpen(true);
        }}
      >
        {part === "initials" ? (
          <>
            <span aria-hidden="true">Copy from another business</span>
            <span className="sr-only">Copy initials from my other business</span>
          </>
        ) : (
          "Copy from my other business"
        )}
      </button>
      {none && (
        <p id={reasonId} className="sp-copy-reason">
          {reason}
        </p>
      )}
      <div aria-live="polite">
        {notice && (
          <Hint as="div" className="sa-notice sa-notice-ok sp-msg">
            <span>{notice}</span>
          </Hint>
        )}
      </div>

      <dialog
        ref={dialogRef}
        className="sp-copy-dialog"
        aria-labelledby={"sp-copy-title-" + part}
        onCancel={(e) => {
          e.preventDefault();
          close();
        }}
        onClick={(e) => {
          if (e.target === dialogRef.current) close();
        }}
      >
        {open && (
          <div className="sp-copy-body">
            <div className="sp-enlarge-head">
              <h2 id={"sp-copy-title-" + part} className="sp-enlarge-title">
                Copy your {label} from another business
              </h2>
              <button className="sa-btn sa-btn-secondary" type="button" onClick={close} disabled={copying !== null}>
                Close
              </button>
            </div>
            <Hint as="p" fixed="pages-specimencopy-68918ee" className="sp-copy-help">
              Choose a business below to copy its {label} into this business. It is saved as a new version, and your{" "}
              {other} not changed. Click a picture to see it larger.
            </Hint>
            <div ref={listRef} className="sp-copy-list" tabIndex={-1}>
              {(sources || []).map((s) => (
                <div className="sp-copy-row" key={s.businessId}>
                  <EnlargeButton src={s.png} label={title + " from " + s.businessName} className="sp-copy-pic" imgClassName="sp-copy-img" />
                  <div className="sp-copy-info">
                    <strong className="sp-copy-name">{s.businessName}</strong>
                    <span className="sp-copy-when">Saved {formatWhen(s.savedAt)}</span>
                  </div>
                  <button
                    type="button"
                    className="sa-btn sa-btn-primary sp-copy-pick"
                    disabled={copying !== null}
                    aria-busy={copying === s.businessId}
                    onClick={() => pick(s)}
                  >
                    {copying === s.businessId ? "Copying…" : "Copy this " + label}
                  </button>
                </div>
              ))}
            </div>
            {error && (
              <div className="sa-notice sa-notice-error sp-msg" role="alert">
                <span>{error}</span>
              </div>
            )}
          </div>
        )}
      </dialog>
    </div>
  );
}
