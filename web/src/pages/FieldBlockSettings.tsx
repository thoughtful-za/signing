import { useEffect, useId, useRef, useState } from "react";
import { Field } from "../types";
import { clientPartyValue, clientRoleLabel, partyBadgeText } from "../clientParty";
import { isMarkType, isSignerIdentityField } from "../markPlace";
import { fieldTypeLabel } from "../templateFields";
import Hint from "../components/Hint";


const TEXT_TYPES = ["short", "multiline", "fullname", "location", "email", "phone", "number", "idpassport", "date"];
const CHOICE_TYPES = ["dropdown", "radio"];

export function compatibleFieldTypes(type: string): string[] {
  if (TEXT_TYPES.includes(type)) return TEXT_TYPES;
  if (CHOICE_TYPES.includes(type)) return CHOICE_TYPES;
  return [];
}

export function changeFieldType(field: Field, nextType: string): Field {
  const allowed = compatibleFieldTypes(field.type);
  if (!allowed.includes(nextType) || nextType === field.type) return field;
  const next: Field = {
    ...field,
    type: nextType,
    label: field.label,
    party: field.party,
    maxLength: field.maxLength,
    safeForAutoSign: nextType !== "multiline",
  };
  if (nextType === "phone") next.phoneFormat = "international";
  else delete next.phoneFormat;
  if (nextType === "dropdown" || nextType === "radio") {
    if (!next.options || next.options.length === 0) next.options = ["Yes", "No"];
  } else {
    delete next.options;
  }
  if (nextType !== "date") delete next.autoFillSigningDate;
  return next;
}

export function FieldBlockSettings({
  field,
  clientCount,
  clientRoles,
  idPrefix,
  onChange,
  onRemove,
  selected = false,
  plain = false,
  readOnly = false,
  publishedLock = false,
}: {
  field: Field;
  clientCount: number;
  clientRoles: string[];
  idPrefix: string;
  onChange: (next: Field) => void;
  onRemove?: () => void;
  selected?: boolean;
  plain?: boolean;
  readOnly?: boolean;
  publishedLock?: boolean;
}) {
  const labelId = idPrefix + "-label";
  if (readOnly) {
    const partyText = partyBadgeText(field.party, clientRoles, clientCount);
    const rows: [string, string][] = [
      ["Type", fieldTypeLabel(field.type)],
      ["Label", field.label || ""],
      ["Who fills this in?", partyText],
    ];
    if (field.type === "dropdown" || field.type === "radio") rows.push(["Choices", (field.options && field.options.length ? field.options : ["Yes", "No"]).join(", ")]);
    if (field.type === "date") rows.push(["Signing day", field.autoFillSigningDate ? "Yes" : "No"]);
    if (field.type !== "signature" && field.type !== "initials") {
      rows.push(["Max length", field.maxLength ? String(field.maxLength) : "No limit"]);
      if (field.type === "phone") rows.push(["Phone format", field.phoneFormat === "local" ? "Local" : field.phoneFormat === "international" ? "International" : "As entered"]);
      rows.push(["Safe for Auto-Sign", field.safeForAutoSign ? "Yes" : "No"]);
    }
    return (
      <div className="tpl-field-card tpl-field-card-plain tpl-field-readonly" id={idPrefix}>
        <p className="tpl-readonly-note">{publishedLock ? "This template is published. Unpublish it to change this block." : "Read only here. Use Fill the window or Full screen to change this block."}</p>
        <dl className="tpl-readonly-list">
          {rows.map(([k, v]) => (
            <div key={k} className="tpl-readonly-row">
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      </div>
    );
  }
  const signing = isMarkType(field.type);
  const automatic = isSignerIdentityField(field);
  const patch = (next: Field) => {
    if (signing || automatic || isMarkType(next.type) || next.type === "signername" || next.type === "signertitle") {
      onChange({ ...next, id: field.id, type: field.type, party: automatic ? "company" : next.party });
      return;
    }
    onChange({ ...next, id: field.id });
  };
  return (
    <div
      className={(plain ? "tpl-field-card tpl-field-card-plain" : "sa-card sa-card-elevated tpl-field-card") + (selected ? " is-selected" : "") + (signing ? " tpl-field-signing" : "")}
      id={idPrefix}
      style={{ padding: 14, marginBottom: 10 }}
    >
      <fieldset disabled={readOnly} className="tpl-field-fieldset" style={{ border: 0, margin: 0, padding: 0, minWidth: 0 }}>
      <div className="sa-between" style={{ marginBottom: 8, gap: 8 }}>
        {!plain && <strong style={{ fontSize: 13.5 }}>{field.label || field.type}</strong>}
        <div className="sa-row" style={{ gap: 6 }}>
          {!plain && (
          <>{signing && (
            <span className="sa-pill" style={{ fontSize: 11.5 }}>
              Signing box
            </span>
          )}
          <span className="sa-pill" style={{ fontSize: 11.5 }}>
            {partyBadgeText(field.party, clientRoles, clientCount)}
          </span></>
          )}
          {onRemove && (
            <button
              type="button"
              className="sa-btn sa-btn-sm sg-btn-remove"
              aria-label={`Remove block ${field.label || field.id}`}
              onClick={onRemove}
            >
              Remove
            </button>
          )}
        </div>
      </div>
      <div className="sa-field" style={{ marginBottom: 8 }}>
        <label className="sa-label" htmlFor={idPrefix + "-type"} style={{ fontSize: 12.5 }}>
          Type
          {compatibleFieldTypes(field.type).length > 1 && !automatic ? (
            <select
              id={idPrefix + "-type"}
              className="sa-input"
              value={field.type}
              onChange={(e) => onChange(changeFieldType(field, e.target.value))}
            >
              {compatibleFieldTypes(field.type).map((id) => (
                <option key={id} value={id}>{fieldTypeLabel(id)}</option>
              ))}
            </select>
          ) : (
            <input id={idPrefix + "-type"} className="sa-input" value={fieldTypeLabel(field.type)} readOnly />
          )}
        </label>
      </div>
      <div className="sa-field" style={{ marginBottom: 8 }}>
        <label className="sa-label" htmlFor={labelId} style={{ fontSize: 12.5 }}>
          Label
          <input
            id={labelId}
            className="sa-input"
            value={field.label}
            onChange={(e) => patch({ ...field, label: e.target.value })}
          />
        </label>
      </div>
      <div className="sa-field" style={{ marginBottom: 8 }}>
        <label className="sa-label" style={{ fontSize: 12.5 }}>
          Who fills this in?
          <select
            className="sa-input"
            value={automatic ? "company" : field.party || "client"}
            disabled={automatic}
            onChange={(e) => patch({ ...field, party: e.target.value })}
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
      <FieldTypeOptions field={field} idPrefix={idPrefix} onChange={onChange} />
      {signing || automatic ? (
        <Hint as="p" fixed="pages-fieldblocksettings-5c6e8a2" className="sa-card-sub" style={{ marginTop: 0, marginBottom: 8 }}>
          {automatic && !signing
            ? "This is filled in automatically from the person who signs for the Business. Nobody types it, and it stays in the line of text."
            : "This is a signing box. Drag it on the page to place it. It stays a " + (field.type === "initials" ? "initials" : "signature") + " block."}
        </Hint>
      ) : (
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
                onChange={(e) => patch({ ...field, maxLength: e.target.value === "" ? 0 : Number(e.target.value) })}
              />
            </label>
            <Hint as="p" fixed="pages-fieldblocksettings-f6fe981" className="sa-card-sub" style={{ marginTop: 4, marginBottom: 0 }}>Leave empty or 0 for no limit.</Hint>
          </div>
          {field.type === "phone" && (
            <div className="sa-field" style={{ marginBottom: 8 }}>
              <label className="sa-label" style={{ fontSize: 12.5 }}>
                Phone format in the agreement
                <select
                  className="sa-input"
                  value={field.phoneFormat || ""}
                  onChange={(e) => patch({ ...field, phoneFormat: e.target.value as "" | "international" | "local" })}
                >
                  <option value="">As entered</option>
                  <option value="international">International (+27 82 111 2222)</option>
                  <option value="local">Local (082 111 2222)</option>
                </select>
              </label>
              <Hint as="p" fixed="pages-fieldblocksettings-121a5b1" className="sa-card-sub" style={{ marginTop: 4, marginBottom: 0 }}>
                As entered keeps what was typed or copied. Numbers from other countries always show in international format.
              </Hint>
            </div>
          )}
          <div className="sa-checkbox-row tpl-autosign-row" style={{ marginBottom: 0 }}>
            <label className="sa-checkbox-row" style={{ marginBottom: 0 }}>
              <input
                type="checkbox"
                checked={field.safeForAutoSign}
                onChange={(e) => patch({ ...field, safeForAutoSign: e.target.checked })}
              />
              <span className="sa-checkbox-text">Safe for Auto-Sign</span>
            </label>
            <AutoSignHelp />
          </div>
        </>
      )}
    </fieldset>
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
        Tick this if the business is happy to sign automatically, whatever the client types here. Leave it unticked if the client could type something that changes the meaning of the document. If this block is not ticked, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically. In the template editor, a ticked input block has a solid green outline. That outline is only in the editor.
      </div>
    </span>
  );
}

export function parseOptionLines(text: string): string[] {
  const out: string[] = [];
  for (const line of text.split(/\r?\n/)) {
    const v = line.trim();
    if (v && !out.includes(v)) out.push(v);
  }
  return out.slice(0, 50);
}

/** Options that belong to the chosen block type. Shared by settings and the create form. */
export function FieldTypeOptions({
  field,
  idPrefix,
  onChange,
}: {
  field: Field;
  idPrefix: string;
  onChange: (next: Field) => void;
}) {
  const choice = field.type === "dropdown" || field.type === "radio";
  const joined = (field.options || []).join("\n");
  const [text, setText] = useState(joined);
  const lastJoined = useRef(joined);
  useEffect(() => {
    if (joined !== lastJoined.current) {
      lastJoined.current = joined;
      setText(joined);
    }
  }, [joined]);
  if (choice) {
    return (
      <div className="sa-field" style={{ marginBottom: 8 }}>
        <label className="sa-label" htmlFor={idPrefix + "-options"} style={{ fontSize: 12.5 }}>
          Choices, one per line
          <textarea
            id={idPrefix + "-options"}
            className="sa-input"
            rows={4}
            value={text}
            placeholder={"Yes\nNo"}
            onChange={(e) => {
              setText(e.target.value);
              const opts = parseOptionLines(e.target.value);
              lastJoined.current = opts.join("\n");
              onChange({ ...field, options: opts });
            }}
          />
        </label>
        <Hint as="p" fixed="pages-fieldblocksettings-ab39702" className="sa-card-sub" style={{ marginTop: 4, marginBottom: 0 }}>
          The signer picks one of these. Leave it empty to offer Yes and No.
        </Hint>
      </div>
    );
  }
  if (field.type === "date") {
    return (
      <div className="sa-checkbox-row" style={{ marginBottom: 8 }}>
        <label className="sa-checkbox-row" style={{ marginBottom: 0 }}>
          <input
            type="checkbox"
            checked={Boolean(field.autoFillSigningDate)}
            onChange={(e) => onChange({ ...field, autoFillSigningDate: e.target.checked })}
          />
          <span className="sa-checkbox-text">Signing day</span>
        </label>
        <Hint as="p" fixed="pages-fieldblocksettings-0c04c9d" className="sa-card-sub" style={{ marginTop: 4, marginBottom: 0, width: "100%" }}>
          Fills in the day this block's own party signs, in South African time. The signer does not type it.
        </Hint>
      </div>
    );
  }
  return null;
}
