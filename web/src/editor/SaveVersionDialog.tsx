import { useEffect, useMemo, useRef, useState } from "react";
import { nextVersionLabel, summarizeTemplateChanges, type TemplateSnapshotLike } from "../lib/templateDiff";

type Props = {
  open: boolean;
  currentMajor: number;
  currentMinor: number;
  lastVersion: TemplateSnapshotLike | null;
  currentSnapshot: TemplateSnapshotLike;
  existingLabels: string[];
  busy: boolean;
  error?: string;
  onCancel: () => void;
  onConfirm: (opts: { changeKind: "major" | "minor"; label: string; note: string }) => void;
};

export function SaveVersionDialog({
  open,
  currentMajor,
  currentMinor,
  lastVersion,
  currentSnapshot,
  existingLabels,
  busy,
  error,
  onCancel,
  onConfirm,
}: Props) {
  const summary = useMemo(
    () => summarizeTemplateChanges(lastVersion, currentSnapshot),
    [lastVersion, currentSnapshot]
  );

  const [changeKind, setChangeKind] = useState<"major" | "minor">(summary.recommendedKind);
  const [label, setLabel] = useState(() => nextVersionLabel(currentMajor, currentMinor, summary.recommendedKind));
  const [labelTouched, setLabelTouched] = useState(false);
  const [note, setNote] = useState("");
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    setChangeKind(summary.recommendedKind);
    setLabel(nextVersionLabel(currentMajor, currentMinor, summary.recommendedKind));
    setLabelTouched(false);
    setNote("");
    setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    }, 20);
  }, [open, summary.recommendedKind, currentMajor, currentMinor]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onCancel();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onCancel]);

  if (!open) return null;

  const trimmedLabel = label.trim();
  const duplicate = existingLabels.some((l) => l.trim().toLowerCase() === trimmedLabel.toLowerCase());
  const tooLong = trimmedLabel.length > 30;
  const canSubmit = Boolean(trimmedLabel) && !duplicate && !tooLong && !busy;

  const pickKind = (k: "major" | "minor") => {
    setChangeKind(k);
    if (!labelTouched) {
      setLabel(nextVersionLabel(currentMajor, currentMinor, k));
    }
  };

  return (
    <div
      className="sa-dialog-backdrop"
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) onCancel();
      }}
    >
      <div
        className="sa-dialog tr-version-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="save-ver-title"
      >
        <h3 id="save-ver-title" className="sa-dialog-title">Save as new version</h3>

        <div className="tr-diff-summary">
          <div className="tr-diff-summary-head">Edited portion</div>
          <ul className="tr-diff-bullets">
            {summary.bullets.map((b, idx) => (
              <li key={idx}>{b}</li>
            ))}
          </ul>
          {summary.lines.some((l) => l.kind !== "same") && (
            <div className="tr-diff-preview">
              {summary.lines
                .filter((l) => l.kind !== "same")
                .slice(0, 4)
                .map((l, idx) => (
                  <div key={idx} className={`tr-diff-line is-${l.kind}`}>
                    {l.before && <div className="tr-diff-del">- {l.before.slice(0, 140)}</div>}
                    {l.after && <div className="tr-diff-add">+ {l.after.slice(0, 140)}</div>}
                  </div>
                ))}
            </div>
          )}
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (canSubmit) onConfirm({ changeKind, label: trimmedLabel, note: note.trim() });
          }}
        >
          <div className="sa-field" style={{ marginBottom: 12 }}>
            <span className="sa-label">Change size</span>
            <div className="tr-kind-choice" role="radiogroup" aria-label="Change size">
              <label className={"tr-kind-opt" + (changeKind === "minor" ? " is-on" : "")}>
                <input
                  type="radio"
                  name="ver-kind"
                  checked={changeKind === "minor"}
                  onChange={() => pickKind("minor")}
                />
                <span>
                  <strong>Minor</strong> ({nextVersionLabel(currentMajor, currentMinor, "minor")})
                </span>
              </label>
              <label className={"tr-kind-opt" + (changeKind === "major" ? " is-on" : "")}>
                <input
                  type="radio"
                  name="ver-kind"
                  checked={changeKind === "major"}
                  onChange={() => pickKind("major")}
                />
                <span>
                  <strong>Major</strong> ({nextVersionLabel(currentMajor, currentMinor, "major")})
                </span>
              </label>
            </div>
            <p className="sa-hint" style={{ marginTop: 4 }}>{summary.reason}</p>
          </div>

          <div className="sa-field" style={{ marginBottom: 12 }}>
            <label className="sa-label" htmlFor="save-ver-label">
              Version label
            </label>
            <input
              id="save-ver-label"
              ref={inputRef}
              className="sa-input"
              maxLength={30}
              value={label}
              onChange={(e) => {
                setLabel(e.target.value);
                setLabelTouched(true);
              }}
              placeholder="v1.1 or Lawyer reviewed"
            />
            <p className="sa-hint" style={{ marginTop: 4 }}>
              Prefilled from your choice. You can type your own label (up to 30 characters, unique in this template).
            </p>
            {duplicate && (
              <p className="tr-field-err" role="alert">That version label is already used on this template.</p>
            )}
          </div>

          <div className="sa-field" style={{ marginBottom: 14 }}>
            <label className="sa-label" htmlFor="save-ver-note">
              Note (optional)
            </label>
            <input
              id="save-ver-note"
              className="sa-input"
              maxLength={300}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="What changed in this version?"
            />
          </div>

          {error && (
            <div className="sa-notice sa-notice-error" role="alert" style={{ marginBottom: 12 }}>
              <span>{error}</span>
            </div>
          )}

          <div className="sa-dialog-actions">
            <button type="button" className="sa-btn sa-btn-ghost" disabled={busy} onClick={onCancel}>
              Cancel
            </button>
            <button type="submit" className="sa-btn sa-btn-primary" disabled={!canSubmit}>
              {busy ? "Saving version..." : "Save version"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
