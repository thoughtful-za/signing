import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";

type EnlargeTarget = { src: string; label: string };
type OpenFn = (target: EnlargeTarget, opener: HTMLElement | null) => void;

const EnlargeContext = createContext<OpenFn | null>(null);

/**
 * Lets any saved Specimen picture open a large, view-only view.
 * Esc, a click outside the picture and Close all close it, and focus goes
 * back to the picture that was opened.
 */
export function EnlargeProvider({ children }: { children: ReactNode }) {
  const [target, setTarget] = useState<EnlargeTarget | null>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const openerRef = useRef<HTMLElement | null>(null);

  const open = useCallback<OpenFn>((t, opener) => {
    openerRef.current = opener;
    setTarget(t);
  }, []);

  useEffect(() => {
    const dlg = dialogRef.current;
    if (!dlg) return;
    if (target && !dlg.open) {
      dlg.showModal();
      closeRef.current?.focus();
    } else if (!target && dlg.open) {
      dlg.close();
    }
  }, [target]);

  const close = useCallback(() => {
    setTarget(null);
    window.setTimeout(() => openerRef.current?.focus(), 0);
  }, []);

  return (
    <EnlargeContext.Provider value={open}>
      {children}
      <dialog
        ref={dialogRef}
        className="sp-enlarge"
        aria-labelledby="sp-enlarge-title"
        onCancel={(e) => {
          e.preventDefault();
          close();
        }}
        onClose={() => {
          if (target) close();
        }}
        onClick={(e) => {
          // A click on the backdrop lands on the dialog element itself.
          if (e.target === dialogRef.current) close();
        }}
      >
        {target && (
          <div className="sp-enlarge-body">
            <div className="sp-enlarge-head">
              <h2 id="sp-enlarge-title" className="sp-enlarge-title">
                {target.label}
              </h2>
              <button ref={closeRef} className="sa-btn sa-btn-secondary" type="button" onClick={close}>
                Close
              </button>
            </div>
            <div className="sp-enlarge-pic">
              <img src={target.src} alt={target.label} draggable={false} />
            </div>
            <p className="sp-enlarge-note">View only. This picture is locked and cannot be changed here.</p>
          </div>
        )}
      </dialog>
    </EnlargeContext.Provider>
  );
}

/** A saved picture shown as a button that opens the large view. */
export function EnlargeButton({
  src,
  label,
  className,
  imgClassName,
}: {
  src: string;
  label: string;
  className?: string;
  imgClassName?: string;
}) {
  const open = useContext(EnlargeContext);
  return (
    <button
      type="button"
      className={"sp-enlarge-btn" + (className ? " " + className : "")}
      aria-label={"Enlarge " + label}
      title={"Enlarge " + label}
      onClick={(e) => {
        e.stopPropagation();
        open?.({ src, label }, e.currentTarget);
      }}
    >
      <img className={imgClassName} src={src} alt={label} draggable={false} />
    </button>
  );
}
