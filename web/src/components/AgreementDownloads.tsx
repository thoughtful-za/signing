import { useState } from "react";
import { resolveApiUrl } from "../api";
import "./AgreementDownloads.css";

export type AgreementDownloadItem = {
  index: number; // 1-based agreement index
  name: string;
  filename?: string;
};

type AgreementDownloadsProps = {
  agreements: AgreementDownloadItem[];
  packageName: string;
  mode: "signed" | "waiting" | "sent";
  /** Build the API path for agreement N (1-based). */
  documentPdfPath: (index: number, originalAsSent?: boolean) => string;
  /** Build the API path for the ZIP of all agreements. */
  zipPath: (originalAsSent?: boolean) => string;
  /** Optional extra headers (e.g. X-Signing-Pin on public links). */
  headers?: Record<string, string>;
  /** When true, also show a secondary "Download all as sent (.zip)" link (used on team waiting view). */
  showOriginalOption?: boolean;
  /** Compact layout for inline intro cards. */
  compact?: boolean;
};

function filenameFromHeader(cd: string | null, fallback: string): string {
  if (cd) {
    const m = cd.match(/filename="([^"]+)"/i) || cd.match(/filename=([^;\s]+)/i);
    if (m && m[1]) return m[1].trim();
  }
  return fallback;
}

function safeFallbackName(name: string, index: number, suffix: string): string {
  const clean = (name || "agreement-" + index).replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^-+|-+$/g, "");
  return (clean || "agreement-" + index).slice(0, 72) + suffix;
}

export function AgreementDownloads({
  agreements,
  packageName,
  mode,
  documentPdfPath,
  zipPath,
  headers,
  showOriginalOption = false,
  compact = false,
}: AgreementDownloadsProps) {
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [error, setError] = useState("");

  if (agreements.length === 0) return null;

  const duplicateNames = new Set<string>();
  const seen = new Set<string>();
  for (const ag of agreements) {
    const key = ag.name.trim().toLowerCase();
    if (seen.has(key)) duplicateNames.add(key);
    seen.add(key);
  }

  async function triggerDownload(urlPath: string, key: string, fallbackName: string) {
    if (busyKey) return;
    setBusyKey(key);
    setError("");
    try {
      const res = await fetch(resolveApiUrl(urlPath), {
        method: "GET",
        headers,
        credentials: "include",
      });
      if (!res.ok) {
        let msg = "Could not download this file right now. Please try again.";
        try {
          const data = (await res.json()) as { error?: string };
          if (data.error) msg = data.error;
        } catch {
          // ignore non-JSON error body
        }
        throw new Error(msg);
      }
      const blob = await res.blob();
      const filename = filenameFromHeader(res.headers.get("Content-Disposition"), fallbackName);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not download the file.");
    } finally {
      setBusyKey(null);
    }
  }

  const heading =
    mode === "signed"
      ? "Signed agreements (" + agreements.length + ")"
      : mode === "waiting"
        ? "Agreement copies with client details (" + agreements.length + ")"
        : "Agreements in this package (" + agreements.length + ")";

  const singleBtnLabel =
    mode === "signed"
      ? "Download signed PDF"
      : mode === "waiting"
        ? "Download copy"
        : "Download PDF";

  const zipLabel =
    mode === "signed"
      ? "Download all signed (.zip)"
      : mode === "waiting"
        ? "Download all copies (.zip)"
        : "Download all (.zip)";

  return (
    <div className={"agd-wrap" + (compact ? " agd-compact" : "")}>
      <div className="agd-head">
        <p className="agd-heading">{heading}</p>
        <div className="agd-btn-row">
          <button
            type="button"
            className={"sa-btn " + (mode === "signed" ? "sa-btn-primary" : "sa-btn-secondary") + " sa-btn-sm"}
            disabled={busyKey !== null}
            aria-busy={busyKey === "zip"}
            onClick={() =>
              void triggerDownload(
                zipPath(false),
                "zip",
                safeFallbackName(packageName || "agreements", 1, "-agreements.zip"),
              )
            }
          >
            {busyKey === "zip" ? "Preparing ZIP..." : zipLabel}
          </button>
          {showOriginalOption && mode === "waiting" && (
            <button
              type="button"
              className="sa-btn sa-btn-ghost sa-btn-sm"
              disabled={busyKey !== null}
              aria-busy={busyKey === "zip-orig"}
              onClick={() =>
                void triggerDownload(
                  zipPath(true),
                  "zip-orig",
                  safeFallbackName(packageName || "agreements", 1, "-as-sent.zip"),
                )
              }
            >
              {busyKey === "zip-orig" ? "Preparing ZIP..." : "Download all as sent (.zip)"}
            </button>
          )}
        </div>
      </div>

      <ul className="agd-list">
        {agreements.map((ag) => {
          const isDup = duplicateNames.has(ag.name.trim().toLowerCase());
          const key = "doc-" + ag.index;
          const isBusy = busyKey === key;
          const suffix = mode === "signed" ? "-signed.pdf" : mode === "waiting" ? "-not-final.pdf" : ".pdf";
          return (
            <li key={ag.index} className="agd-row">
              <div className="agd-info">
                <span className="agd-name">{ag.name}</span>
                {isDup && <span className="agd-meta">Agreement {ag.index} of {agreements.length}</span>}
              </div>
              <div className="agd-btn-row">
                <button
                  type="button"
                  className="sa-btn sa-btn-ghost sa-btn-sm"
                  disabled={busyKey !== null}
                  aria-busy={isBusy}
                  onClick={() =>
                    void triggerDownload(
                      documentPdfPath(ag.index, false),
                      key,
                      ag.filename || safeFallbackName(ag.name, ag.index, suffix),
                    )
                  }
                >
                  {isBusy ? "Preparing PDF..." : singleBtnLabel}
                </button>
              </div>
            </li>
          );
        })}
      </ul>

      {error && (
        <p className="agd-error" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}
