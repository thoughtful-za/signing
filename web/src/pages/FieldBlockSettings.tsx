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
                value={field.maxLength}
                onChange={(e) => onChange({ ...field, maxLength: Number(e.target.value) })}
              />
            </label>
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
          <label className="sa-checkbox-row" style={{ marginBottom: 0 }}>
            <input
              type="checkbox"
              checked={field.safeForAutoSign}
              onChange={(e) => onChange({ ...field, safeForAutoSign: e.target.checked })}
            />
            <span className="sa-checkbox-text">Safe for Auto-Sign</span>
          </label>
        </>
      )}
    </div>
  );
}
