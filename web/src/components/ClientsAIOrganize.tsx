import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { ClientsAIConsent } from "../types";
import Hint, { useHintState } from "./Hint";

export const CLIENTS_AI_CONFIRM =
  "Turning this on means you confirm you have permission from your clients for Signing.co.za to compare their records, fill missing details from this business's own records, and show a simple summary. This applies only to this business. You can change this later in Settings. ID, passport, tax and bank numbers are never sent to AI.";

export function ClientsAIConsentDialog({
  open,
  busy,
  error,
  onConfirm,
  onDecline,
}: {
  open: boolean;
  busy: boolean;
  error: string;
  onConfirm: () => void;
  onDecline: () => void;
}) {
  const declineRef = useRef<HTMLButtonElement>(null);
  const decline = useRef(onDecline);
  decline.current = onDecline;

  useEffect(() => {
    if (!open) return;
    declineRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        decline.current();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  if (!open) return null;

  return (
    <div className="sa-dialog-backdrop" data-guide="clients-ai-prompt">
      <div
        className="sa-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="clients-ai-prompt-title"
        aria-describedby="clients-ai-prompt-desc"
      >
        <h2 id="clients-ai-prompt-title">Organize this business's client data?</h2>
        <p id="clients-ai-prompt-desc">{CLIENTS_AI_CONFIRM}</p>
        {error && (
          <div className="sa-notice sa-notice-error" role="alert" style={{ marginBottom: 14 }}>
            <span>{error}</span>
          </div>
        )}
        <div className="sa-dialog-actions">
          <button
            ref={declineRef}
            className="sa-btn sa-btn-secondary"
            type="button"
            disabled={busy}
            onClick={onDecline}
          >
            Not now
          </button>
          <button
            className="sa-btn sa-btn-primary"
            type="button"
            disabled={busy}
            aria-busy={busy}
            onClick={onConfirm}
          >
            {busy ? "Saving…" : "Yes, I have permission"}
          </button>
        </div>
      </div>
    </div>
  );
}

export function ClientsAIOrganizeSetting({
  businessId,
  actorRole,
  showClientsLink = false,
  compact = false,
  onChanged,
}: {
  businessId: string;
  actorRole: string;
  showClientsLink?: boolean;
  compact?: boolean;
  onChanged?: (view: ClientsAIConsent) => void;
}) {
  const isAdmin = actorRole === "Admin";
  const [consent, setConsent] = useState<ClientsAIConsent | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [msg, setMsg] = useHintState("");
  const [confirmOn, setConfirmOn] = useState(false);

  async function reload() {
    const view = await api<ClientsAIConsent>(
      `/api/v1/businesses/${businessId}/clients/ai-organize`,
    );
    setConsent(view);
  }

  useEffect(() => {
    reload().catch((e) => setError((e as Error).message || "Could not load this setting."));
  }, [businessId]);

  async function save(enabled: boolean, confirmedPermission: boolean) {
    if (busy) return;
    setBusy(true);
    setError("");
    setMsg("");
    try {
      const view = await api<ClientsAIConsent>(
        `/api/v1/businesses/${businessId}/clients/ai-organize`,
        {
          method: "PATCH",
          body: JSON.stringify({ enabled, confirmedPermission }),
        },
      );
      setConsent(view);
      onChanged?.(view);
      setConfirmOn(false);
      setMsg(
        enabled
          ? "AI organizing is on for this business."
          : "AI organizing is off for this business.",
      );
    } catch (err) {
      setError((err as Error).message || "Could not save this setting.");
    } finally {
      setBusy(false);
    }
  }

  function onToggle(next: boolean) {
    if (!isAdmin) return;
    if (next) {
      setConfirmOn(true);
      return;
    }
    void save(false, false);
  }

  const enabled = Boolean(consent?.enabled);
  const reason = !isAdmin
    ? "Only an Admin can change this."
    : "";

  return (
    <section
      className={compact ? "cli-ai-setting-compact" : "sa-card"}
      id="clients-ai"
      data-guide="clients-ai-setting"
    >
      <h2 className={compact ? "cli-field-label" : "sa-card-title"}>AI organizing of client data</h2>
      <Hint as="p" fixed="components-clientsaiorganize-f5c9a12" className={compact ? "sa-card-sub" : "sa-card-sub"}>
        This setting is for this business only. While it is off, Signing.co.za does not use AI on
        this business's client records. Manual client work, ordinary search, and collecting clients
        from packages keep working.
      </Hint>
      <label className={`sa-checkbox-row${isAdmin ? "" : " cli-ai-disabled"}`}>
        <input
          type="checkbox"
          data-sg-control="settings.clients_ai"
          checked={enabled}
          disabled={!isAdmin || busy || !consent}
          onChange={(e) => onToggle(e.target.checked)}
        />
        <span className="sa-checkbox-text">
          Let Signing.co.za organize this business's client data
          <span className="sa-checkbox-sub">
            Compare records, fill missing details from this business's own clients, and show a
            simple summary. You can turn this off at any time.
          </span>
        </span>
      </label>
      {reason && (
        <p className="sa-card-sub" style={{ marginTop: 8, marginBottom: 0 }}>
          {reason}
        </p>
      )}
      {consent?.changedByName && consent.changedAt && (
        <p className="sa-card-sub" style={{ marginTop: 8, marginBottom: 0 }}>
          Last changed by {consent.changedByName}.
        </p>
      )}
      {showClientsLink && (
        <p className="sa-card-sub" style={{ marginTop: 10, marginBottom: 0 }}>
          You can also open this from the <Link to={`?tab=clients`}>Clients</Link> tab.
        </p>
      )}
      {msg && (
        <Hint as="div" className="sa-notice sa-notice-ok" style={{ marginTop: 12 }}>
          <span>{msg}</span>
        </Hint>
      )}
      {error && (
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 12 }}>
          <span>{error}</span>
        </div>
      )}
      <ClientsAIConsentDialog
        open={confirmOn}
        busy={busy}
        error={error}
        onConfirm={() => void save(true, true)}
        onDecline={() => setConfirmOn(false)}
      />
    </section>
  );
}

export function useClientsAIConsent(businessId: string) {
  const [consent, setConsent] = useState<ClientsAIConsent | null>(null);

  const reload = async () => {
    const view = await api<ClientsAIConsent>(
      `/api/v1/businesses/${businessId}/clients/ai-organize`,
    );
    setConsent(view);
    return view;
  };

  useEffect(() => {
    reload().catch(() => setConsent({ enabled: false, decided: false, canChange: false }));
  }, [businessId]);

  return { consent, setConsent, reload };
}

export async function saveClientsAIConsent(
  businessId: string,
  enabled: boolean,
  confirmedPermission: boolean,
) {
  return api<ClientsAIConsent>(`/api/v1/businesses/${businessId}/clients/ai-organize`, {
    method: "PATCH",
    body: JSON.stringify({ enabled, confirmedPermission }),
  });
}
