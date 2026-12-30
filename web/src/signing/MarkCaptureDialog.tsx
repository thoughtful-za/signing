import { ChangeEvent, PointerEvent as ReactPointerEvent, useCallback, useEffect, useRef, useState } from "react";
import {
  CURSIVE_STYLES,
  INK_COLOR,
  deriveInitials,
  processUploadedImageToTransparentPng,
  renderTypedMarkPng,
} from "./markRender";
import { MarkKind, MarkMethod } from "./types";
import Hint from "../components/Hint";

type StrokePoint = { x: number; y: number };
type Stroke = StrokePoint[];

const MAX_UPLOAD_BYTES = 5 * 1024 * 1024;

export function MarkCaptureDialog({
  open,
  kind,
  fieldLabel,
  defaultName,
  saving,
  error,
  onClose,
  onApply,
}: {
  open: boolean;
  kind: MarkKind;
  fieldLabel: string;
  defaultName?: string;
  saving: boolean;
  error: string;
  onClose: () => void;
  onApply: (method: MarkMethod, imagePng: string) => void;
}) {
  const [method, setMethod] = useState<MarkMethod>("draw");
  const [strokes, setStrokes] = useState<Stroke[]>([]);
  const [drawnPng, setDrawnPng] = useState("");
  const [uploadPng, setUploadPng] = useState("");
  const [uploadErr, setUploadErr] = useState("");
  const [typedText, setTypedText] = useState("");
  const [typedStyle, setTypedStyle] = useState(0);
  const [typedPng, setTypedPng] = useState("");
  const [localErr, setLocalErr] = useState("");

  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const activeStrokeRef = useRef<Stroke | null>(null);
  const activePointerIdRef = useRef<number | null>(null);
  const closeBtnRef = useRef<HTMLButtonElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const kindTitle = kind === "initials" ? "initials" : "signature";
  const kindTitleCap = kind === "initials" ? "Initials" : "Signature";

  // Reset state whenever dialog opens for a new kind/field
  useEffect(() => {
    if (!open) return;
    setLocalErr("");
    setUploadErr("");
    setStrokes([]);
    setDrawnPng("");
    setUploadPng("");
    const initialTyped =
      kind === "initials" ? deriveInitials(defaultName) : (defaultName || "").trim();
    setTypedText(initialTyped);
    setTypedStyle(0);
    window.setTimeout(() => closeBtnRef.current?.focus(), 0);
  }, [open, kind, fieldLabel, defaultName]);

  // Escape key closes dialog
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, saving, onClose]);

  // Redraw strokes onto high-DPI transparent canvas
  const redrawCanvas = useCallback((allStrokes: Stroke[], currentStroke?: Stroke | null) => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return;

    const dpr = Math.max(window.devicePixelRatio || 1, 2);
    const targetW = Math.round(rect.width * dpr);
    const targetH = Math.round(rect.height * dpr);
    if (canvas.width !== targetW || canvas.height !== targetH) {
      canvas.width = targetW;
      canvas.height = targetH;
    }

    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, rect.width, rect.height);
    ctx.strokeStyle = INK_COLOR;
    ctx.fillStyle = INK_COLOR;
    ctx.lineWidth = kind === "initials" ? 3.2 : 2.8;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";

    const list = currentStroke ? [...allStrokes, currentStroke] : allStrokes;
    for (const stroke of list) {
      if (stroke.length === 0) continue;
      if (stroke.length === 1) {
        ctx.beginPath();
        ctx.arc(stroke[0].x, stroke[0].y, ctx.lineWidth / 2, 0, Math.PI * 2);
        ctx.fill();
        continue;
      }
      ctx.beginPath();
      ctx.moveTo(stroke[0].x, stroke[0].y);
      for (let i = 1; i < stroke.length - 1; i++) {
        const midX = (stroke[i].x + stroke[i + 1].x) / 2;
        const midY = (stroke[i].y + stroke[i + 1].y) / 2;
        ctx.quadraticCurveTo(stroke[i].x, stroke[i].y, midX, midY);
      }
      const last = stroke[stroke.length - 1];
      ctx.lineTo(last.x, last.y);
      ctx.stroke();
    }
  }, [kind]);

  useEffect(() => {
    if (!open || method !== "draw") return;
    const frame = window.requestAnimationFrame(() => {
      redrawCanvas(strokes, null);
      if (strokes.length > 0 && canvasRef.current) {
        setDrawnPng(canvasRef.current.toDataURL("image/png"));
      } else {
        setDrawnPng("");
      }
    });
    return () => window.cancelAnimationFrame(frame);
  }, [open, method, strokes, redrawCanvas]);

  // Re-render typed preview PNG whenever text/style changes
  useEffect(() => {
    if (!open) return;
    if (!typedText.trim()) {
      setTypedPng("");
      return;
    }
    setTypedPng(renderTypedMarkPng(typedText, typedStyle, kind));
  }, [open, typedText, typedStyle, kind]);

  if (!open) return null;

  function pointFromEvent(e: ReactPointerEvent<HTMLCanvasElement>): StrokePoint {
    const rect = e.currentTarget.getBoundingClientRect();
    return {
      x: e.clientX - rect.left,
      y: e.clientY - rect.top,
    };
  }

  function handlePointerDown(e: ReactPointerEvent<HTMLCanvasElement>) {
    if (e.button !== 0 && e.pointerType === "mouse") return;
    e.preventDefault();
    setLocalErr("");
    activePointerIdRef.current = e.pointerId;
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // ignore if capture is unavailable
    }
    const pt = pointFromEvent(e);
    activeStrokeRef.current = [pt];
    redrawCanvas(strokes, activeStrokeRef.current);
  }

  function handlePointerMove(e: ReactPointerEvent<HTMLCanvasElement>) {
    if (activePointerIdRef.current !== e.pointerId || !activeStrokeRef.current) return;
    e.preventDefault();
    const pt = pointFromEvent(e);
    const prev = activeStrokeRef.current[activeStrokeRef.current.length - 1];
    if (!prev || Math.hypot(pt.x - prev.x, pt.y - prev.y) >= 1.2) {
      activeStrokeRef.current.push(pt);
      redrawCanvas(strokes, activeStrokeRef.current);
    }
  }

  function finishStroke(e: ReactPointerEvent<HTMLCanvasElement>) {
    if (activePointerIdRef.current !== e.pointerId || !activeStrokeRef.current) return;
    const finished = activeStrokeRef.current;
    activeStrokeRef.current = null;
    activePointerIdRef.current = null;
    try {
      if (e.currentTarget.hasPointerCapture(e.pointerId)) {
        e.currentTarget.releasePointerCapture(e.pointerId);
      }
    } catch {
      // ignore
    }
    if (finished.length > 0) {
      setStrokes((prev) => [...prev, finished]);
    }
  }

  function handleUndo() {
    setLocalErr("");
    setStrokes((prev) => prev.slice(0, -1));
  }

  function handleClear() {
    setLocalErr("");
    setStrokes([]);
    setDrawnPng("");
  }

  function handleFileChange(e: ChangeEvent<HTMLInputElement>) {
    setUploadErr("");
    setLocalErr("");
    const file = e.target.files?.[0];
    if (!file) return;
    if (!/^image\/(png|jpeg|jpg|webp)$/i.test(file.type)) {
      setUploadErr("Choose a PNG, JPG or WebP image file.");
      setUploadPng("");
      return;
    }
    if (file.size > MAX_UPLOAD_BYTES) {
      setUploadErr("That image is larger than 5 MB. Please choose a smaller picture.");
      setUploadPng("");
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      const dataUrl = typeof reader.result === "string" ? reader.result : "";
      if (!dataUrl) {
        setUploadErr("We could not read that image file. Please try another picture.");
        return;
      }
      const img = new Image();
      img.onload = () => {
        const png = processUploadedImageToTransparentPng(img, kind);
        if (!png) {
          setUploadErr("We could not prepare that image. Please try another picture.");
          return;
        }
        setUploadPng(png);
      };
      img.onerror = () => {
        setUploadErr("That file does not look like a valid image.");
      };
      img.src = dataUrl;
    };
    reader.onerror = () => {
      setUploadErr("We could not read that file. Please try again.");
    };
    reader.readAsDataURL(file);
  }

  const activePreviewPng =
    method === "draw" ? drawnPng : method === "upload" ? uploadPng : typedPng;

  function handleSubmit() {
    setLocalErr("");
    if (method === "draw") {
      if (strokes.length === 0 || !drawnPng) {
        setLocalErr("Draw your " + kindTitle + " in the white box before applying.");
        return;
      }
      onApply("draw", drawnPng);
      return;
    }
    if (method === "upload") {
      if (!uploadPng) {
        setLocalErr("Choose a picture of your " + kindTitle + " first.");
        return;
      }
      onApply("upload", uploadPng);
      return;
    }
    if (!typedText.trim() || !typedPng) {
      setLocalErr("Type your " + kindTitle + " above before applying.");
      return;
    }
    onApply("typed", typedPng);
  }

  return (
    <div
      className="sp-modal-backdrop"
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget && !saving) onClose();
      }}
    >
      <div
        className="sp-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="sp-mark-dialog-title"
      >
        <div className="sp-modal-head">
          <div>
            <h2 id="sp-mark-dialog-title" className="sp-modal-title">
              Add your {kindTitle}
            </h2>
            <p className="sp-modal-sub">
              For: <strong>{fieldLabel}</strong>.{" "}
              {kind === "initials"
                ? "Initials are kept separate from your full signature."
                : "Your signature is kept separate from your initials."}
            </p>
          </div>
          <button
            ref={closeBtnRef}
            type="button"
            className="sp-icon-btn"
            aria-label={"Close " + kindTitle + " dialog"}
            onClick={onClose}
            disabled={saving}
          >
            ×
          </button>
        </div>

        <div className="sp-tabs" role="tablist" aria-label={"Choose how to create your " + kindTitle}>
          <button
            type="button"
            role="tab"
            aria-selected={method === "draw"}
            className={"sp-tab" + (method === "draw" ? " is-active" : "")}
            onClick={() => {
              setMethod("draw");
              setLocalErr("");
            }}
          >
            Draw
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={method === "upload"}
            className={"sp-tab" + (method === "upload" ? " is-active" : "")}
            onClick={() => {
              setMethod("upload");
              setLocalErr("");
            }}
          >
            Upload
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={method === "typed"}
            className={"sp-tab" + (method === "typed" ? " is-active" : "")}
            onClick={() => {
              setMethod("typed");
              setLocalErr("");
            }}
          >
            Typed
          </button>
        </div>

        <div className="sp-modal-body">
          {method === "draw" && (
            <div className="sp-draw-panel">
              <Hint as="p" fixed="signing-markcapturedialog-a673d2a" className="sp-helper">
                Use your finger, stylus or mouse to draw your {kindTitle} inside the white box.
              </Hint>
              <div className="sp-pad-wrap">
                <canvas
                  ref={canvasRef}
                  className={"sp-pad" + (kind === "initials" ? " sp-pad-initials" : "")}
                  aria-label={"Draw your " + kindTitle + " here"}
                  onPointerDown={handlePointerDown}
                  onPointerMove={handlePointerMove}
                  onPointerUp={finishStroke}
                  onPointerCancel={finishStroke}
                />
                {strokes.length === 0 && (
                  <span className="sp-pad-placeholder" aria-hidden="true">
                    Draw your {kindTitle} here
                  </span>
                )}
              </div>
              <div className="sp-pad-actions">
                <button
                  type="button"
                  className="sa-btn sa-btn-ghost"
                  onClick={handleUndo}
                  disabled={strokes.length === 0 || saving}
                >
                  Undo last stroke
                </button>
                <button
                  type="button"
                  className="sa-btn sa-btn-ghost"
                  onClick={handleClear}
                  disabled={strokes.length === 0 || saving}
                >
                  Clear
                </button>
              </div>
            </div>
          )}

          {method === "upload" && (
            <div className="sp-upload-panel">
              <Hint as="p" fixed="signing-markcapturedialog-7edd8a7" className="sp-helper">
                Upload a photo or scan of your {kindTitle} on plain paper (PNG, JPG or WebP, up to 5 MB).
                We remove the white background so it sits cleanly on the document.
              </Hint>
              <label className="sp-upload-drop" htmlFor="sp-mark-file-input">
                <span className="sp-upload-drop-title">
                  {uploadPng ? "Choose a different image" : "Tap to choose an image"}
                </span>
                <span className="sp-upload-drop-sub">PNG, JPG or WebP (max 5 MB)</span>
                <input
                  ref={fileInputRef}
                  id="sp-mark-file-input"
                  type="file"
                  accept="image/png,image/jpeg,image/webp"
                  className="sr-only"
                  onChange={handleFileChange}
                />
              </label>
              {uploadErr && (
                <div className="sp-inline-error" role="alert">
                  {uploadErr}
                </div>
              )}
            </div>
          )}

          {method === "typed" && (
            <div className="sp-typed-panel">
              <label className="sa-label" htmlFor="sp-typed-input">
                Type your {kindTitle}
              </label>
              <input
                id="sp-typed-input"
                type="text"
                className="sa-input"
                maxLength={kind === "initials" ? 12 : 60}
                placeholder={kind === "initials" ? "e.g. T.M." : "e.g. Thabo Mokoena"}
                value={typedText}
                onChange={(e) => {
                  setTypedText(e.target.value);
                  setLocalErr("");
                }}
              />
              <fieldset className="sp-style-picker">
                <legend className="sa-label" style={{ marginTop: 12 }}>
                  Choose a cursive style
                </legend>
                <div className="sp-style-grid">
                  {CURSIVE_STYLES.map((st, idx) => (
                    <button
                      key={st.id}
                      type="button"
                      className={"sp-style-option" + (typedStyle === idx ? " is-active" : "")}
                      aria-pressed={typedStyle === idx}
                      onClick={() => setTypedStyle(idx)}
                    >
                      <span
                        className="sp-style-sample"
                        style={{
                          fontFamily: st.fontFamily,
                          fontStyle: st.italic ? "italic" : "normal",
                          fontWeight: st.weight,
                        }}
                      >
                        {typedText.trim() || (kind === "initials" ? "T.M." : "Thabo Mokoena")}
                      </span>
                      <span className="sp-style-name">{st.label}</span>
                    </button>
                  ))}
                </div>
              </fieldset>
            </div>
          )}

          <div className="sp-preview-section" aria-live="polite">
            <div className="sp-preview-label">Preview on white paper</div>
            <div className="sp-preview-paper">
              {activePreviewPng ? (
                <img
                  src={activePreviewPng}
                  alt={kindTitleCap + " preview"}
                  className={"sp-preview-img" + (kind === "initials" ? " is-initials" : "")}
                />
              ) : (
                <span className="sp-preview-empty">
                  Your {kindTitle} preview will appear here before you apply it.
                </span>
              )}
            </div>
          </div>

          {(localErr || error) && (
            <div className="sp-inline-error" role="alert">
              {localErr || error}
            </div>
          )}
        </div>

        <div className="sp-modal-foot">
          <button
            type="button"
            className="sa-btn sa-btn-ghost"
            onClick={onClose}
            disabled={saving}
          >
            Cancel
          </button>
          <button
            type="button"
            className="sa-btn sa-btn-primary"
            onClick={handleSubmit}
            disabled={saving || !activePreviewPng}
          >
            {saving ? "Applying..." : "Apply " + kindTitle}
          </button>
        </div>
      </div>
    </div>
  );
}
