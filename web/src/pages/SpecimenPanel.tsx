import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { processUploadedImageToTransparentPng } from "../signing/markRender";
import { EnlargeButton, EnlargeProvider } from "./SpecimenEnlarge";
import { CopyFromOtherBusiness, useCopySources, type CopySource } from "./SpecimenCopy";

type Part = "signature" | "initials";

type SpecimenNow = {
  specimenEnabled: boolean;
  role?: string;
  userId?: string;
  totpEnabled?: boolean;
  activeVersion: number;
  signaturePng: string;
  initialsPng: string;
  initialsCopiedFromSignature: boolean;
};

type VersionRow = {
  version: number;
  action: string;
  createdAt: string;
  actorName: string;
  signaturePng?: string;
  initialsPng?: string;
  initialsCopiedFromSignature?: boolean;
  signatureKey?: string;
  initialsKey?: string;
  restoredVersion?: number;
};

type Point = { x: number; y: number };
type Stroke = Point[];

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

function actionLabel(action: string): string {
  switch (action) {
    case "capture":
      return "Saved signature and initials";
    case "capture_signature":
      return "Saved signature";
    case "capture_initials":
      return "Saved initials";
    case "swap":
      return "Swapped back";
    case "copy_signature":
      return "Copied signature from another of your businesses";
    case "copy_initials":
      return "Copied initials from another of your businesses";
    default:
      return action;
  }
}

/** True when a PNG data URL has no visible ink (all transparent or all white). */
async function isBlankImage(dataUrl: string): Promise<boolean> {
  if (!dataUrl) return true;
  const img = new Image();
  img.src = dataUrl;
  try {
    await img.decode();
  } catch {
    return true;
  }
  const c = document.createElement("canvas");
  c.width = img.naturalWidth || 1;
  c.height = img.naturalHeight || 1;
  const ctx = c.getContext("2d");
  if (!ctx) return true;
  ctx.drawImage(img, 0, 0);
  const d = ctx.getImageData(0, 0, c.width, c.height).data;
  for (let i = 0; i < d.length; i += 4) {
    if (d[i + 3] < 16) continue;
    if (d[i] >= 240 && d[i + 1] >= 240 && d[i + 2] >= 240) continue;
    return false;
  }
  return true;
}

function SpecimenBlock({
  businessId,
  part,
  savedPng,
  savedNote,
  needsAttention,
  specimenEnabled,
  currentVersion,
  copySources,
  onSaved,
}: {
  businessId: string;
  part: Part;
  savedPng: string;
  savedNote?: string;
  needsAttention: boolean;
  specimenEnabled: boolean;
  currentVersion: number;
  copySources: CopySource[] | null;
  onSaved: () => Promise<void>;
}) {
  const label = part;
  const title = part === "signature" ? "Signature" : "Initials";
  const other = part === "signature" ? "initials were" : "signature was";
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const strokesRef = useRef<Stroke[]>([]);
  const activeRef = useRef<Stroke | null>(null);
  const pointerRef = useRef<number | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const saveRef = useRef<HTMLButtonElement>(null);
  const [strokeCount, setStrokeCount] = useState(0);
  const [uploadPng, setUploadPng] = useState("");
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  const redraw = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const dpr = Math.max(window.devicePixelRatio || 1, 2);
    const w = Math.round(rect.width * dpr);
    const h = Math.round(rect.height * dpr);
    if (canvas.width !== w || canvas.height !== h) {
      canvas.width = w;
      canvas.height = h;
    }
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, rect.width, rect.height);
    ctx.strokeStyle = "#112034";
    ctx.fillStyle = "#112034";
    ctx.lineWidth = part === "initials" ? 3.2 : 2.8;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    const list = activeRef.current ? [...strokesRef.current, activeRef.current] : strokesRef.current;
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
        const mx = (stroke[i].x + stroke[i + 1].x) / 2;
        const my = (stroke[i].y + stroke[i + 1].y) / 2;
        ctx.quadraticCurveTo(stroke[i].x, stroke[i].y, mx, my);
      }
      const last = stroke[stroke.length - 1];
      ctx.lineTo(last.x, last.y);
      ctx.stroke();
    }
  }, [part]);

  useEffect(() => {
    redraw();
    const canvas = canvasRef.current;
    if (!canvas || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => redraw());
    ro.observe(canvas);
    return () => ro.disconnect();
  }, [redraw, strokeCount, uploadPng]);

  function point(e: React.PointerEvent<HTMLCanvasElement>): Point {
    const rect = e.currentTarget.getBoundingClientRect();
    return { x: e.clientX - rect.left, y: e.clientY - rect.top };
  }

  function down(e: React.PointerEvent<HTMLCanvasElement>) {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    if (pointerRef.current !== null) return;
    e.preventDefault();
    setError("");
    setNotice("");
    pointerRef.current = e.pointerId;
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // capture is optional
    }
    activeRef.current = [point(e)];
    redraw();
  }

  function move(e: React.PointerEvent<HTMLCanvasElement>) {
    if (pointerRef.current !== e.pointerId || !activeRef.current) return;
    e.preventDefault();
    const p = point(e);
    const prev = activeRef.current[activeRef.current.length - 1];
    if (!prev || Math.hypot(p.x - prev.x, p.y - prev.y) >= 1) {
      activeRef.current.push(p);
      redraw();
    }
  }

  function up(e: React.PointerEvent<HTMLCanvasElement>) {
    if (pointerRef.current !== e.pointerId || !activeRef.current) return;
    strokesRef.current = [...strokesRef.current, activeRef.current];
    activeRef.current = null;
    pointerRef.current = null;
    try {
      if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId);
    } catch {
      // ignore
    }
    setStrokeCount(strokesRef.current.length);
    redraw();
  }

  function clearPad() {
    strokesRef.current = [];
    activeRef.current = null;
    setStrokeCount(0);
    setUploadPng("");
    setError("");
    setNotice("");
    window.requestAnimationFrame(() => {
      redraw();
      canvasRef.current?.focus();
    });
  }

  function undo() {
    strokesRef.current = strokesRef.current.slice(0, -1);
    setStrokeCount(strokesRef.current.length);
    redraw();
  }

  async function onFile(file: File) {
    setError("");
    setNotice("");
    if (!/^image\/(png|jpeg|jpg|webp)$/i.test(file.type)) {
      setError("Choose a PNG or JPG image of your " + label + ".");
      return;
    }
    if (file.size > 5 * 1024 * 1024) {
      setError("That image is larger than 5 MB. Please choose a smaller picture.");
      return;
    }
    const url = URL.createObjectURL(file);
    try {
      const img = new Image();
      img.src = url;
      await img.decode();
      const png = processUploadedImageToTransparentPng(img, part);
      if (!png || (await isBlankImage(png))) {
        setError("That image looks blank. Please upload a picture that shows your " + label + ".");
        return;
      }
      strokesRef.current = [];
      setStrokeCount(0);
      setUploadPng(png);
      setNotice("Image ready. Check it, then press Save " + label + ".");
      window.setTimeout(() => saveRef.current?.focus(), 0);
    } catch {
      setError("We could not read that image. Please try another picture.");
    } finally {
      URL.revokeObjectURL(url);
      if (fileRef.current) fileRef.current.value = "";
    }
  }

  async function save() {
    if (saving) return;
    setError("");
    setNotice("");
    let data = "";
    let method: "draw" | "upload" = "draw";
    if (uploadPng) {
      data = uploadPng;
      method = "upload";
    } else if (strokesRef.current.length > 0 && canvasRef.current) {
      data = canvasRef.current.toDataURL("image/png");
    }
    if (!data || (await isBlankImage(data))) {
      setError(
        "The " + label + " pad is empty. Draw your " + label + " on the white pad, or upload an image, then save.",
      );
      canvasRef.current?.focus();
      return;
    }
    setSaving(true);
    try {
      const body: Record<string, string> = { method, part };
      if (part === "signature") body.signaturePng = data;
      else body.initialsPng = data;
      await api(`/api/v1/businesses/${businessId}/specimen`, {
        method: "POST",
        body: JSON.stringify(body),
      });
      strokesRef.current = [];
      setStrokeCount(0);
      setUploadPng("");
      setNotice(
        specimenEnabled
          ? title + " saved. Your " + other + " not changed."
          : title +
              " saved. Your " +
              other +
              " not changed. It will not be used on documents until your Specimen is enabled.",
      );
      await onSaved();
      window.requestAnimationFrame(() => redraw());
    } catch (err) {
      // Keep the unsaved drawing or upload so nothing has to be redone.
      setError((err as Error).message || "Could not save your " + label + ". Please try again.");
    } finally {
      setSaving(false);
    }
  }

  const hasDraft = strokeCount > 0 || Boolean(uploadPng);
  const helpId = "specimen-help-" + part;

  return (
    <section
      className={"sp-block sp-block-" + part + (needsAttention ? " sp-block-attention" : "")}
      aria-labelledby={"specimen-title-" + part}
    >
      <div className="sp-block-head">
        <h3 id={"specimen-title-" + part} className="sp-block-title">
          {title}
        </h3>
        <span className={"sp-chip " + (savedPng && !needsAttention ? "sp-chip-ok" : "sp-chip-todo")}>
          {needsAttention ? "Needs real initials" : savedPng ? "Saved" : "Not saved yet"}
        </span>
      </div>
      <p className="sp-block-sub">
        {part === "signature"
          ? "Your full handwritten signature. It goes where the company signs."
          : "The first letters of your names"}
      </p>

      <div className="sp-current-slot">
        {savedPng && (
          <div className="sp-current">
            <span className="sp-current-label">
              <svg className="sp-lock" viewBox="0 0 16 16" width="13" height="13" aria-hidden="true" focusable="false">
                <path
                  fill="currentColor"
                  d="M8 1.5A3.25 3.25 0 0 0 4.75 4.75V6.5H4a1.5 1.5 0 0 0-1.5 1.5v5A1.5 1.5 0 0 0 4 14.5h8a1.5 1.5 0 0 0 1.5-1.5V8A1.5 1.5 0 0 0 12 6.5h-.75V4.75A3.25 3.25 0 0 0 8 1.5Zm1.75 5H6.25V4.75a1.75 1.75 0 1 1 3.5 0V6.5Z"
                />
              </svg>
              <span aria-hidden="true">Current</span>
              <span className="sr-only">Current {label}, saved and locked. It cannot be edited here.</span>
            </span>
            <span className="sp-current-pic">
              <EnlargeButton
                src={savedPng}
                label={title + (currentVersion ? ", v" + currentVersion : "")}
                imgClassName="sp-current-img"
              />
            </span>
          </div>
        )}
        {savedNote && (
          <p className="sp-attention-note" role="note">
            {savedNote}
          </p>
        )}
      </div>

      <p id={helpId} className="sp-help">
        {part === "initials" ? (
          "Draw or upload your initials"
        ) : savedPng ? (
          <>
            <strong className="sp-help-lead">Draw a new signature to replace the current one.</strong> Use the white pad
            below with a finger, pen or mouse, or upload an image. Then press Save {label}.
          </>
        ) : (
          <>
            Draw your {label} on the white pad with a finger, pen or mouse, or upload an image. Then press Save {label}.
          </>
        )}
      </p>

      <div className={"sp-pad-wrap sp-pad-" + part}>
        {uploadPng ? (
          <div className="sp-upload-preview" role="img" aria-label={"Uploaded " + label + " ready to save"}>
            <img src={uploadPng} alt="" />
          </div>
        ) : (
          <canvas
            ref={canvasRef}
            className="sp-pad"
            tabIndex={0}
            role="img"
            aria-label={title + " drawing pad"}
            aria-describedby={helpId}
            onPointerDown={down}
            onPointerMove={move}
            onPointerUp={up}
            onPointerCancel={up}
          />
        )}
        {!hasDraft && (
          <span className="sp-pad-hint" aria-hidden="true">
            Draw your {label} here
          </span>
        )}
      </div>

      <div className="sp-actions">
        <button
          ref={saveRef}
          className="sa-btn sa-btn-primary"
          type="button"
          disabled={saving}
          aria-busy={saving}
          onClick={save}
        >
          {part === "initials" ? (
            <>
              <span aria-hidden="true">{saving ? "Saving…" : "Save"}</span>
              <span className="sr-only">{saving ? "Saving initials…" : "Save initials"}</span>
            </>
          ) : saving ? (
            "Saving signature…"
          ) : (
            "Save signature"
          )}
        </button>
        <button
          className="sa-btn sa-btn-secondary"
          type="button"
          onClick={() => fileRef.current?.click()}
          disabled={saving}
        >
          {part === "initials" ? (
            <>
              <span aria-hidden="true">Upload image</span>
              <span className="sr-only">Upload initials image</span>
            </>
          ) : (
            "Upload signature image"
          )}
        </button>
        <input
          ref={fileRef}
          type="file"
          accept="image/png,image/jpeg,image/webp"
          className="sp-file"
          tabIndex={-1}
          aria-hidden="true"
          onChange={(e) => e.target.files?.[0] && onFile(e.target.files[0])}
        />
        {strokeCount > 0 && !uploadPng && (
          <button className="sa-btn sa-btn-ghost" type="button" onClick={undo} disabled={saving}>
            Undo last line
          </button>
        )}
        <button className="sa-btn sa-btn-ghost" type="button" onClick={clearPad} disabled={saving || !hasDraft}>
          {part === "initials" ? (
            <>
              <span aria-hidden="true">Clear</span>
              <span className="sr-only">Clear pad</span>
            </>
          ) : (
            "Clear pad"
          )}
        </button>
      </div>

      <CopyFromOtherBusiness
        businessId={businessId}
        part={part}
        sources={copySources}
        specimenEnabled={specimenEnabled}
        onCopied={onSaved}
      />

      <div className="sp-msgs">
      <div aria-live="polite">
        {notice && (
          <div className="sa-notice sa-notice-ok sp-msg" role="status">
            <span>{notice}</span>
          </div>
        )}
      </div>
      {error && (
        <div className="sa-notice sa-notice-error sp-msg" role="alert">
          <span>{error}</span>
        </div>
      )}
      </div>
    </section>
  );
}

/**
 * Notice shown while the member's own Specimen is not enabled. Anyone can save
 * their signature and initials now; they are only used on documents once the
 * Specimen is enabled.
 */
function NotEnabledNotice({
  now,
  businessId,
  onEnabled,
}: {
  now: SpecimenNow;
  businessId: string;
  onEnabled: () => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const isAdmin = now.role === "Admin";
  const has2FA = now.totpEnabled !== false;
  const savedSomething = Boolean(now.signaturePng || now.initialsPng);

  async function enableMine() {
    if (busy || !now.userId) return;
    setBusy(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/members/${now.userId}/specimen/enable`, {
        method: "POST",
        body: "{}",
      });
      await onEnabled();
      setDone(
        savedSomething
          ? "Your Specimen is enabled. Your saved signature and initials can now be used when the company signs."
          : "Your Specimen is enabled. Save your signature and initials below so they can be used when the company signs.",
      );
    } catch (e) {
      setError((e as Error).message || "Could not enable your Specimen. Please try again.");
    } finally {
      setBusy(false);
    }
  }

  if (done && now.specimenEnabled) {
    return (
      <div className="sa-notice sa-notice-ok sp-enabled-notice" role="status">
        <span>{done}</span>
      </div>
    );
  }
  if (now.specimenEnabled) return null;

  return (
    <div className="sa-notice sa-notice-warn sp-off-notice" role="status">
      <div className="sp-off-body">
        <strong className="sp-off-title">Your Specimen is not enabled for this business yet.</strong>
        {isAdmin ? (
          <>
            <p>
              You can save your signature and initials now. They will not be used on any document until your Specimen
              is enabled. As an Admin, you can enable it yourself.
            </p>
            {!has2FA && (
              <p>
                First, turn on 2FA for your account. That is the step before enabling your Specimen.{" "}
                <Link to="/app/security">Open Security</Link> or read{" "}
                <a href="/help/enable-2fa">how to enable 2FA</a>.
              </p>
            )}
            <div className="sp-off-actions">
              <button
                className="sa-btn sa-btn-primary"
                type="button"
                onClick={enableMine}
                disabled={busy || !has2FA || !now.userId}
                aria-busy={busy}
              >
                {busy ? "Enabling…" : "Enable my Specimen"}
              </button>
            </div>
          </>
        ) : (
          <>
            <p>
              You can save your signature and initials now. They will not be used on any document until an Admin
              enables your Specimen on the Team tab.
            </p>
          </>
        )}
        {error && (
          <div className="sa-notice sa-notice-error sp-msg" role="alert">
            <span>{error}</span>
          </div>
        )}
      </div>
    </div>
  );
}

export function SpecimenPanel({ businessId }: { businessId: string }) {
  const [now, setNow] = useState<SpecimenNow | null>(null);
  const [history, setHistory] = useState<VersionRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [swapping, setSwapping] = useState<number | null>(null);
  const [swapNotice, setSwapNotice] = useState("");
  const [swapError, setSwapError] = useState("");
  const [justEnabled, setJustEnabled] = useState(false);
  const [sourcesKey, setSourcesKey] = useState(0);
  const { sources: copySources } = useCopySources(businessId, sourcesKey);

  const reload = useCallback(async () => {
    const [cur, hist] = await Promise.all([
      api<SpecimenNow>(`/api/v1/businesses/${businessId}/specimen`),
      api<{ versions: VersionRow[] }>(`/api/v1/businesses/${businessId}/specimen/history`),
    ]);
    setNow(cur);
    setHistory([...(hist.versions || [])].reverse());
    setSourcesKey((k) => k + 1);
  }, [businessId]);

  useEffect(() => {
    setLoading(true);
    reload()
      .catch((e) => setLoadError((e as Error).message || "Could not load your Specimen."))
      .finally(() => setLoading(false));
  }, [reload]);

  // Another tab may have saved. Refresh the saved previews when this tab is shown again.
  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === "visible") reload().catch(() => undefined);
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, [reload]);

  async function swap(version: number, createdAt: string) {
    if (swapping !== null) return;
    setSwapping(version);
    setSwapError("");
    setSwapNotice("");
    try {
      await api(`/api/v1/businesses/${businessId}/specimen/swap`, {
        method: "POST",
        body: JSON.stringify({ version, createdAt }),
      });
      setSwapNotice(`Version v${version} is now in use. Both its signature and its initials are used from now on.`);
      await reload();
    } catch (e) {
      setSwapError((e as Error).message || "Could not swap back.");
    } finally {
      setSwapping(null);
    }
  }

  // The row in use is the newest row whose images are the ones in use now.
  // Matching by number alone is wrong for older history, where a swap back
  // kept the old number and a later save could reuse a number.
  const inUseIndex = (() => {
    if (!now || history.length === 0) return -1;
    const curSig = now.signaturePng || "";
    const curIni = now.initialsPng || "";
    let best = -1;
    history.forEach((v, i) => {
      if ((v.signaturePng || "") !== curSig || (v.initialsPng || "") !== curIni) return;
      if (best === -1 || new Date(v.createdAt).getTime() > new Date(history[best].createdAt).getTime()) best = i;
    });
    if (best !== -1) return best;
    return history.findIndex((v) => v.version === now.activeVersion);
  })();

  const copied = Boolean(now?.initialsCopiedFromSignature);
  const sigSaved = Boolean(now?.signaturePng);
  const iniSaved = Boolean(now?.initialsPng) && !copied;

  return (
    <EnlargeProvider>
      <section className="sa-card">
      <h2 className="sa-card-title">Company Specimen</h2>
      <p className="sa-card-sub">
        A Specimen is your own handwritten signature and initials, saved for this business. When the company signs a
        document, Signing.co.za places your signature where the company signs and your initials where the company
        initials. Save each one in its own block below. You can replace one later without redoing the other. Typed
        fonts are not used for a Specimen.
      </p>

      {loading ? (
        <p className="sa-card-sub" aria-live="polite">
          Loading your saved signature and initials…
        </p>
      ) : loadError ? (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{loadError}</span>
        </div>
      ) : (
        <>
          {now && (!now.specimenEnabled || justEnabled) && (
            <NotEnabledNotice
              now={now}
              businessId={businessId}
              onEnabled={async () => {
                await reload();
                setJustEnabled(true);
              }}
            />
          )}
          <ol className="sp-steps" aria-label="Steps">
            <li className={sigSaved ? "sp-step-done" : ""}>
              <span className="sp-step-num" aria-hidden="true">
                {sigSaved ? "✓" : "1"}
              </span>
              Save your signature{sigSaved ? " (done)" : ""}
            </li>
            <li className={iniSaved ? "sp-step-done" : ""}>
              <span className="sp-step-num" aria-hidden="true">
                {iniSaved ? "✓" : "2"}
              </span>
              Save your initials{iniSaved ? " (done)" : ""}
            </li>
          </ol>

          <div className="sp-grid">
            <SpecimenBlock
              businessId={businessId}
              part="signature"
              savedPng={now?.signaturePng || ""}
              needsAttention={false}
              specimenEnabled={Boolean(now?.specimenEnabled)}
              currentVersion={now?.activeVersion || 0}
              copySources={copySources.signature}
              onSaved={reload}
            />
            <SpecimenBlock
              businessId={businessId}
              part="initials"
              savedPng={now?.initialsPng || ""}
              needsAttention={copied}
              specimenEnabled={Boolean(now?.specimenEnabled)}
              currentVersion={now?.activeVersion || 0}
              copySources={copySources.initials}
              savedNote={
                copied
                  ? "The initials saved here are a copy of your signature, from when this page saved one drawing as both. Please draw or upload your real initials and press Save initials. Your signature stays as it is."
                  : undefined
              }
              onSaved={reload}
            />
          </div>
        </>
      )}

      <h3 className="sa-card-title" style={{ fontSize: 16, marginTop: 28 }}>
        Version history
      </h3>
      <p className="sa-card-sub">
        Every save adds a new version. Older versions are never changed or deleted. Swap back makes an earlier version
        the one in use again.
      </p>
      {swapNotice && (
        <div className="sa-notice sa-notice-ok" role="status">
          <span>{swapNotice}</span>
        </div>
      )}
      {swapError && (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{swapError}</span>
        </div>
      )}
      {history.some((v, i) => history.findIndex((x) => x.version === v.version) !== i) && (
        <p className="sa-card-sub sp-clash-note" role="note">
          Some older rows share a version number. This happened before a fix: swapping back used to keep the old
          number, and the next save could then use a number that was already taken. Nothing was lost. Each row shows
          when it was saved, and only the row that is really in use is marked In use.
        </p>
      )}
      {history.length === 0 ? (
        <p className="sa-card-sub">No Specimen versions saved yet.</p>
      ) : (
        <div className="sa-table-wrap">
          <table className="sa-table sp-history">
            <thead>
              <tr>
                <th>Version</th>
                <th>Signature</th>
                <th>Initials</th>
                <th>What changed</th>
                <th>Saved by</th>
                <th>When</th>
                <th style={{ textAlign: "right" }}>Use again</th>
              </tr>
            </thead>
            <tbody>
              {history.map((v, i) => {
                const inUse = i === inUseIndex;
                const shared = history.some((x, j) => j !== i && x.version === v.version);
                return (
                  <tr key={i}>
                    <td data-label="Version">
                      v{v.version}
                      {inUse && <span className="sp-chip sp-chip-ok sp-chip-inline">In use</span>}
                      {shared && <span className="sp-copied">Same number as another row</span>}
                    </td>
                    <td data-label="Signature">
                      {v.signaturePng ? (
                        <EnlargeButton
                          src={v.signaturePng}
                          label={`Signature, v${v.version}`}
                          imgClassName="sp-hist-img"
                        />
                      ) : (
                        <span className="sp-saved-empty">None</span>
                      )}
                    </td>
                    <td data-label="Initials">
                      {v.initialsPng ? (
                        <>
                          <EnlargeButton
                            src={v.initialsPng}
                            label={`Initials, v${v.version}`}
                            imgClassName="sp-hist-img"
                          />
                          {v.initialsCopiedFromSignature && <span className="sp-copied">Copy of signature</span>}
                        </>
                      ) : (
                        <span className="sp-saved-empty">None</span>
                      )}
                    </td>
                    <td>
                      {v.action === "swap" && v.restoredVersion
                        ? `Swapped back to v${v.restoredVersion}`
                        : actionLabel(v.action)}
                    </td>
                    <td>{v.actorName}</td>
                    <td>{formatWhen(v.createdAt)}</td>
                    <td style={{ textAlign: "right" }}>
                    <td data-label="What changed">{actionLabel(v.action)}</td>
                    <td data-label="Saved by">{v.actorName}</td>
                    <td data-label="When">{formatWhen(v.createdAt)}</td>
                    <td data-label="Use again" style={{ textAlign: "right" }}>
                      {v.action !== "swap" && !inUse ? (
                        <button
                          className="sa-btn sa-btn-ghost sa-btn-sm"
                          type="button"
                          disabled={swapping !== null}
                          aria-busy={swapping === v.version}
                          onClick={() => swap(v.version, v.createdAt)}
                        >
                          {swapping === v.version ? "Swapping…" : "Swap back"}
                        </button>
                      ) : null}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
    </EnlargeProvider>
  );
}
