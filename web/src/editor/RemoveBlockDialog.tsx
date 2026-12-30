import { useEffect, useId, useRef } from "react";

export function isBlockRemoveKey(e: KeyboardEvent): boolean {
  // The key labelled "delete" on a Mac keyboard sends Backspace.
  return e.key === "Delete" || e.key === "Del" || e.key === "Backspace";
}

export default function RemoveBlockDialog({
  name,
  onConfirm,
  onCancel,
}: {
  name: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const titleId = useId();
  const descId = useId();
  const removeRef = useRef<HTMLButtonElement>(null);
  const cancelRef = useRef<HTMLButtonElement>(null);
  const actions = useRef({ onConfirm, onCancel });
  actions.current = { onConfirm, onCancel };

  useEffect(() => {
    removeRef.current?.focus({ preventScroll: true });
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopImmediatePropagation();
        actions.current.onCancel();
      } else if (e.key === "Enter") {
        e.preventDefault();
        e.stopImmediatePropagation();
        if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
        // Enter on a Cancel button the user moved to activates that button.
        if (document.activeElement === cancelRef.current) actions.current.onCancel();
        else actions.current.onConfirm();
      } else if (e.key === "Tab") {
        e.preventDefault();
        e.stopImmediatePropagation();
        const next = document.activeElement === removeRef.current ? cancelRef.current : removeRef.current;
        next?.focus({ preventScroll: true });
      } else if (e.key === "Delete" || e.key === "Backspace") {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("keydown", onKey, true);
    };
  }, []);

  return (
    <div
      className="sa-dialog-backdrop sg-remove-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget) onCancel();
      }}
    >
      <div className="sa-dialog sg-remove-dialog" role="alertdialog" aria-modal="true" aria-labelledby={titleId} aria-describedby={descId}>
        <h2 id={titleId}>Remove {name}?</h2>
        <p id={descId}>This removes every copy of this block from the document. Press Undo if you need it back.</p>
        <div className="sa-dialog-actions">
          <button ref={cancelRef} type="button" className="sa-btn sa-btn-secondary" onClick={onCancel}>Cancel</button>
          <button ref={removeRef} type="button" className="sa-btn sg-btn-remove" onClick={onConfirm}>Remove</button>
        </div>
      </div>
    </div>
  );
}
