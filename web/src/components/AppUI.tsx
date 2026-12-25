import { ReactNode, useEffect, useRef } from "react";
import { encode } from "uqr";

// Flipped to true only after verifying https://signing.co.za/help/enable-2fa serves the live guide.
export const SHOW_2FA_HELP_LINK = false;

export type DogImage =
  | "concierge"
  | "concierge-celebrating"
  | "concierge-resting"
  | "guardian"
  | "guardian-verifying"
  | "guardian-lying"
  | "watchdog"
  | "watchdog-inspecting"
  | "watchdog-sitting"
  | "rescue"
  | "rescue-nudging"
  | "rescue-resting";

const DOG_ALT: Record<DogImage, string> = {
  concierge: "Helper standing beside a document",
  "concierge-celebrating": "Helper celebrating a completed step",
  "concierge-resting": "Helper resting calmly",
  guardian: "Protector standing guard",
  "guardian-verifying": "Protector verifying a security seal",
  "guardian-lying": "Protector resting on watch",
  watchdog: "Security holding a magnifying glass",
  "watchdog-inspecting": "Security inspecting document details",
  "watchdog-sitting": "Security sitting attentively",
  rescue: "Tracker ready to deliver a link",
  "rescue-nudging": "Tracker nudging a signing package forward",
  "rescue-resting": "Tracker waiting for the next document",
};

export function RoleIllustration({
  role,
  size = 128,
}: {
  role: DogImage;
  size?: number;
}) {
  return (
    <img
      src={`/toolkit/brand/dogs/dog-${role}-512.png`}
      alt={DOG_ALT[role]}
      width={size}
      height={size}
      loading="lazy"
    />
  );
}

export function GuideBanner({
  title,
  description,
  role,
  badge,
  actions,
}: {
  title: string;
  description: string;
  role: DogImage;
  badge?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <section className="sa-banner" aria-label={title}>
      <div className="sa-banner-body">
        {badge && <div style={{ marginBottom: 10 }}>{badge}</div>}
        <h1 className="sa-banner-title">{title}</h1>
        <p className="sa-banner-desc">{description}</p>
        {actions && <div className="sa-banner-actions">{actions}</div>}
      </div>
      <div className="sa-banner-art" aria-hidden="true">
        <RoleIllustration role={role} size={136} />
      </div>
    </section>
  );
}

export function StatusBadge({
  tone,
  children,
}: {
  tone: "signed" | "pending" | "expired" | "draft" | "active" | "paused" | "enabled" | "required" | "info";
  children: ReactNode;
}) {
  return <span className={`sa-badge sa-badge-${tone}`}>{children}</span>;
}

export function EmptyState({
  role,
  title,
  description,
  action,
}: {
  role: DogImage;
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="sa-empty">
      <RoleIllustration role={role} size={128} />
      <h3>{title}</h3>
      <p>{description}</p>
      {action}
    </div>
  );
}

export function TwoFAHelpLink({ forceShow = false }: { forceShow?: boolean }) {
  if (!SHOW_2FA_HELP_LINK && !forceShow) return null;
  return (
    <a
      className="sa-help-link"
      href="/help/enable-2fa"
      target="_blank"
      rel="noopener noreferrer"
    >
      New to 2FA? See the full guide
      <span aria-hidden="true"> ↗</span>
      <span className="sr-only"> (opens in a new tab)</span>
    </a>
  );
}

/**
 * Generates a crisp QR code SVG 100% locally in the browser using uqr.
 * Never sends the TOTP secret to any external service.
 */
export function LocalQRCode({ value, label }: { value: string; label: string }) {
  const qr = encode(value, { ecc: "M", border: 2 });
  const size = qr.size;
  const rects: string[] = [];
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      if (qr.data[y][x]) {
        rects.push(`M${x},${y}h1v1h-1z`);
      }
    }
  }
  return (
    <div className="sa-qr-frame">
      <svg
        role="img"
        aria-label={label}
        viewBox={`0 0 ${size} ${size}`}
        shapeRendering="crispEdges"
      >
        <rect width={size} height={size} fill="#FFFFFF" />
        <path d={rects.join("")} fill="#112034" />
      </svg>
    </div>
  );
}

export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel,
  danger = true,
  busy = false,
  onConfirm,
  onCancel,
}: {
  open: boolean;
  title: string;
  description: string;
  confirmLabel: string;
  danger?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const cancelRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    cancelRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, busy, onCancel]);

  if (!open) return null;

  return (
    <div
      className="sa-dialog-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="sa-confirm-title"
      aria-describedby="sa-confirm-desc"
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) onCancel();
      }}
    >
      <div className="sa-dialog">
        <h2 id="sa-confirm-title">{title}</h2>
        <p id="sa-confirm-desc">{description}</p>
        <div className="sa-dialog-actions">
          <button
            ref={cancelRef}
            className="sa-btn sa-btn-secondary"
            type="button"
            disabled={busy}
            onClick={onCancel}
          >
            Cancel
          </button>
          <button
            className={`sa-btn ${danger ? "sa-btn-danger" : "sa-btn-primary"}`}
            type="button"
            disabled={busy}
            aria-busy={busy}
            onClick={onConfirm}
          >
            {busy ? "Working…" : confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
