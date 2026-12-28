import { useId, useRef } from "react";
import { Field } from "../types";
import { clientPartyValue, clientRoleLabel, partyBadgeText } from "../clientParty";

export function FieldBlockSettings({
  field,
  clientCount,
  clientRoles,
  idPrefix,
  onChange,
  onRemove,
  selected = false,
}: {
  field: Field;
  clientCount: number;
  clientRoles: string[];
  idPrefix: string;
  onChange: (next: Field) => void;
  onRemove?: () => void;
  selected?: boolean;
}) {
  const labelId = idPrefix + "-label";
  return (
    <div
      className={"sa-card sa-card-elevated tpl-field-card" + (selected ? " is-selected" : "")}
      id={idPrefix}
      style={{ padding: 14, marginBottom: 10 }}
    >
      <div className="sa-between" style={{ marginBottom: 8, gap: 8 }}>
        <strong style={{ fontSize: 13.5 }}>{field.label || field.type}</strong>
        <div className="sa-row" style={{ gap: 6 }}>
          <span className="sa-pill" style={{ fontSize: 11.5 }}>
            {partyBadgeText(field.party, clientRoles, clientCount)}
          </span>
          {onRemove && (
            <button
              type="button"
              className="sa-btn sa-btn-ghost sa-btn-sm"
              aria-label={`Remove block ${field.label || field.id}`}
              onClick={onRemove}
            >
              Remove
            </button>
          )}
        </div>
      </div>
      <div className="sa-field" style={{ marginBottom: 8 }}>
        <label className="sa-label" htmlFor={labelId} style={{ fontSize: 12.5 }}>
          Label
          <input
            id={labelId}
            className="sa-input"
            value={field.label}
            onChange={(e) => onChange({ ...field, label: e.target.value })}
          />
        </label>
      </div>
      <div className="sa-field" style={{ marginBottom: 8 }}>
        <label className="sa-label" style={{ fontSize: 12.5 }}>
          Who fills this in?
          <select
            className="sa-input"
            value={field.party || "client"}
            onChange={(e) => onChange({ ...field, party: e.target.value })}
          >
            {Array.from({ length: clientCount }, (_, idx) => idx + 1).map((n) => (
              <option key={n} value={clientPartyValue(n)}>
                {clientRoleLabel(n, clientRoles, clientCount)}
              </option>
            ))}
            <option value="company">Business</option>
          </select>
        </label>
      </div>
      {field.type !== "signature" && field.type !== "initials" && (
        <>
          <div className="sa-field" style={{ marginBottom: 8 }}>
            <label className="sa-label" style={{ fontSize: 12.5 }}>
              Max length
              <input
                className="sa-input"
                type="number"
                min={0}
                placeholder="No limit"
                value={field.maxLength ? field.maxLength : ""}
                onChange={(e) => onChange({ ...field, maxLength: e.target.value === "" ? 0 : Number(e.target.value) })}
              />
            </label>
            <p className="sa-card-sub" style={{ marginTop: 4, marginBottom: 0 }}>Leave empty or 0 for no limit.</p>
          </div>
          {field.type === "phone" && (
            <div className="sa-field" style={{ marginBottom: 8 }}>
              <label className="sa-label" style={{ fontSize: 12.5 }}>
                Phone format in the agreement
                <select
                  className="sa-input"
                  value={field.phoneFormat || ""}
                  onChange={(e) => onChange({ ...field, phoneFormat: e.target.value as "" | "international" | "local" })}
                >
                  <option value="">As entered</option>
                  <option value="international">International (+27 82 111 2222)</option>
                  <option value="local">Local (082 111 2222)</option>
                </select>
              </label>
              <p className="sa-card-sub" style={{ marginTop: 4, marginBottom: 0 }}>
                As entered keeps what was typed or copied. Numbers from other countries always show in international format.
              </p>
            </div>
          )}
          <div className="sa-checkbox-row tpl-autosign-row" style={{ marginBottom: 0 }}>
            <label className="sa-checkbox-row" style={{ marginBottom: 0 }}>
              <input
                type="checkbox"
                checked={field.safeForAutoSign}
                onChange={(e) => onChange({ ...field, safeForAutoSign: e.target.checked })}
              />
              <span className="sa-checkbox-text">Safe for Auto-Sign</span>
            </label>
            <AutoSignHelp />
          </div>
        </>
      )}
    </div>
  );
}

function AutoSignHelp() {
  const id = useId().replace(/:/g, "");
  const popId = "autosign-help-" + id;
  const btnRef = useRef<HTMLButtonElement | null>(null);
  const scrollBefore = useRef({ x: 0, y: 0 });
  const place = () => {
    const btn = btnRef.current;
    const pop = document.getElementById(popId);
    if (!btn || !pop) return;
    const r = btn.getBoundingClientRect();
    const w = Math.min(280, window.innerWidth - 24);
    pop.style.width = w + "px";
    const h = pop.offsetHeight || 120;
    let left = r.left;
    if (left + w > window.innerWidth - 12) left = window.innerWidth - 12 - w;
    if (left < 12) left = 12;
    let top = r.bottom + 6;
    if (top + h > window.innerHeight - 12) top = Math.max(12, r.top - h - 6);
    pop.style.left = left + "px";
    pop.style.top = top + "px";
  };
  return (
    <span className="tpl-autosign-help">
      <button
        ref={btnRef}
        type="button"
        className="tpl-autosign-q"
        aria-label="What Safe for Auto-Sign means"
        popoverTarget={popId}
        onMouseDown={(e) => {
          e.preventDefault();
        }}
        onPointerDown={() => {
          scrollBefore.current = { x: window.scrollX, y: window.scrollY };
        }}
        onClick={(e) => {
          e.stopPropagation();
          const { x, y } = scrollBefore.current;
          requestAnimationFrame(() => window.scrollTo(x, y));
          window.setTimeout(() => window.scrollTo(x, y), 0);
        }}
      >
        ?
      </button>
      <div id={popId} popover="auto" className="tpl-autosign-pop" onToggle={() => {
        const { x, y } = scrollBefore.current;
        requestAnimationFrame(() => {
          place();
          window.scrollTo(x, y);
        });
        window.setTimeout(() => window.scrollTo(x, y), 0);
      }} role="dialog" aria-label="Safe for Auto-Sign">
        Tick this if the business is happy to sign automatically, whatever the client types here. Leave it unticked if the client could type something that changes the meaning of the document. If this block is not ticked, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically.
      </div>
    </span>
  );
}
