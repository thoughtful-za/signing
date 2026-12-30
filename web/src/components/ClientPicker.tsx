import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import { ClientRecord } from "../types";
import Hint from "./Hint";

export type ClientPickerValue = {
  clientId: string;
  clientName: string;
  clientEmail: string;
  clientPhone: string;
};

export function ClientPicker({
  businessId,
  value,
  onChange,
  hideInputs = false,
}: {
  businessId: string;
  value: ClientPickerValue;
  onChange: (next: ClientPickerValue) => void;
  hideInputs?: boolean;
}) {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<ClientRecord[]>([]);
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    if (!open) return;
    if (timerRef.current) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => {
      setLoading(true);
      const qs = new URLSearchParams({ limit: "8" });
      if (query.trim()) qs.set("q", query.trim());
      api<{ clients: ClientRecord[] }>(`/api/v1/businesses/${businessId}/clients?${qs.toString()}`)
        .then((r) => setResults(r.clients || []))
        .catch(() => setResults([]))
        .finally(() => setLoading(false));
    }, 180);
    return () => {
      if (timerRef.current) window.clearTimeout(timerRef.current);
    };
  }, [businessId, query, open]);

  function selectClient(c: ClientRecord) {
    onChange({
      clientId: c.id,
      clientName: c.displayName || "",
      clientEmail: c.email || "",
      clientPhone: c.phone || "",
    });
    setQuery("");
    setOpen(false);
  }

  function clearSelected() {
    onChange({
      clientId: "",
      clientName: "",
      clientEmail: "",
      clientPhone: "",
    });
  }

  return (
    <fieldset
      className="cli-picker"
      data-guide="client-picker"
      style={{
        border: "1px solid var(--signing-border)",
        borderRadius: 12,
        padding: 14,
        marginBottom: 16,
      }}
    >
      <legend style={{ padding: "0 8px", fontWeight: 700, fontSize: 13.5, color: "var(--signing-text-primary)" }}>
        Client details
      </legend>

      <div className="sa-field" style={{ marginBottom: 12 }}>
        <label className="sa-label" htmlFor="pkg-client-search">
          Pick an existing client (optional)
        </label>
        <Hint as="span" fixed="components-clientpicker-4b55e98" className="sa-hint">
          Search your saved clients by name, email or phone, or leave blank and type a new client below.
        </Hint>
        <div className="cli-picker-search-wrap">
          <input
            id="pkg-client-search"
            data-guide="client-picker-search"
            className="sa-input"
            type="search"
            placeholder="Search saved clients…"
            value={query}
            onFocus={() => setOpen(true)}
            onChange={(e) => {
              setQuery(e.target.value);
              setOpen(true);
            }}
            aria-expanded={open}
            aria-controls="pkg-client-search-list"
          />
          {open && (
            <div id="pkg-client-search-list" className="cli-picker-dropdown" role="listbox">
              {loading ? (
                <div className="cli-picker-empty">Searching…</div>
              ) : results.length === 0 ? (
                <div className="cli-picker-empty">
                  No saved clients match. Type their details below and they will be saved automatically.
                </div>
              ) : (
                results.map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    role="option"
                    aria-selected={value.clientId === c.id}
                    className="cli-picker-option"
                    onClick={() => selectClient(c)}
                  >
                    <span className="cli-picker-opt-name">
                      {c.displayName || "Needs a name"}
                      {c.kind === "company" ? " · Company" : ""}
                    </span>
                    <span className="cli-picker-opt-meta">
                      {[c.email, c.phone].filter(Boolean).join(" · ") || "No contact info yet"}
                    </span>
                  </button>
                ))
              )}
              <button
                type="button"
                className="cli-picker-close"
                onClick={() => setOpen(false)}
              >
                Close list
              </button>
            </div>
          )}
        </div>
      </div>

      {value.clientId && (
        <div className="sa-notice sa-notice-info" style={{ marginBottom: 12, alignItems: "center", justifyContent: "space-between" }}>
          <span>
            Linked to saved client <strong>{value.clientName || "(needs a name)"}</strong>.
          </span>
          <button type="button" className="sa-btn sa-btn-secondary sa-btn-sm" onClick={clearSelected}>
            Clear
          </button>
        </div>
      )}

      {!hideInputs && <div className="cli-picker-grid">
        <div className="sa-field" style={{ marginBottom: 0 }}>
          <label className="sa-label" htmlFor="pkg-client-name">
            Client name
          </label>
          <input
            id="pkg-client-name"
            data-guide="client-picker-name"
            className="sa-input"
            placeholder="e.g. Thabo Mokoena"
            value={value.clientName}
            onChange={(e) => onChange({ ...value, clientName: e.target.value })}
          />
        </div>
        <div className="sa-field" style={{ marginBottom: 0 }}>
          <label className="sa-label" htmlFor="pkg-client-email">
            Email (optional)
          </label>
          <input
            id="pkg-client-email"
            data-guide="client-picker-email"
            className="sa-input"
            type="email"
            placeholder="name@example.co.za"
            value={value.clientEmail}
            onChange={(e) => onChange({ ...value, clientEmail: e.target.value })}
          />
        </div>
        <div className="sa-field" style={{ marginBottom: 0 }}>
          <label className="sa-label" htmlFor="pkg-client-phone">
            Phone (optional)
          </label>
          <input
            id="pkg-client-phone"
            data-guide="client-picker-phone"
            className="sa-input"
            type="tel"
            placeholder="+27 82 123 4567"
            value={value.clientPhone}
            onChange={(e) => onChange({ ...value, clientPhone: e.target.value })}
          />
        </div>
      </div>}
    </fieldset>
  );
}
