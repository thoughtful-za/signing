import { useMemo, useState } from "react";
import { api } from "../api";
import { SignField, SignFieldValue } from "../signing/types";
import { isCompanyParty } from "../clientParty";
import Hint from "../components/Hint";

type Doc = { name: string; fields: SignField[] };

function turnsAutoSignOff(field: SignField, value: SignFieldValue | undefined): boolean {
  if (field.type === "signature" || field.type === "initials") return false;
  if (isCompanyParty(field.party)) {
    if (field.type === "fullname" || field.type === "signername" || field.type === "signertitle") return false;
    return Boolean(field.required) && !(value?.value || "").trim() && !(field.type === "date" && field.autoFillSigningDate);
  }
  if (field.safeForAutoSign) return false;
  return !value?.locked;
}

function FieldInput({
  field,
  value,
  disabled,
  onChange,
}: {
  field: SignField;
  value: string;
  disabled: boolean;
  onChange: (v: string) => void;
}) {
  const max = field.maxLength && field.maxLength > 0 ? field.maxLength : undefined;
  if (field.type === "multiline") {
    return <textarea className="sa-textarea" rows={3} maxLength={max} disabled={disabled} value={value} onChange={(e) => onChange(e.target.value)} />;
  }
  if (field.type === "dropdown") {
    return (
      <select className="sa-input" disabled={disabled} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Choose</option>
        {(field.options || []).map((o) => (
          <option key={o} value={o}>{o}</option>
        ))}
      </select>
    );
  }
  if (field.type === "radio") {
    return (
      <div>
        {(field.options || []).map((o) => (
          <label key={o} className="sa-checkbox-row">
            <input type="radio" name={"draft-" + field.id} disabled={disabled} checked={value === o} onChange={() => onChange(o)} />
            <span className="sa-checkbox-text">{o}</span>
          </label>
        ))}
      </div>
    );
  }
  if (field.type === "checkbox") {
    const on = ["true", "yes", "1", "checked", "on"].includes(value.trim().toLowerCase());
    return (
      <label className="sa-checkbox-row">
        <input type="checkbox" disabled={disabled} checked={on} onChange={(e) => onChange(e.target.checked ? "true" : "")} />
        <span className="sa-checkbox-text">Yes</span>
      </label>
    );
  }
  const inputType = field.type === "date" ? "date" : field.type === "email" ? "email" : field.type === "number" ? "number" : field.type === "phone" ? "tel" : "text";
  return <input className="sa-input" type={inputType} maxLength={max} disabled={disabled} value={value} onChange={(e) => onChange(e.target.value)} />;
}

export function DraftFieldsPanel({
  businessId,
  packageId,
  documents,
  values,
  autoSign,
  warning,
  onSaved,
}: {
  businessId: string;
  packageId: string;
  documents: Doc[];
  values: Record<string, SignFieldValue>;
  autoSign?: boolean;
  warning?: string;
  onSaved: () => void;
}) {
  const fields = useMemo(() => {
    const out: Array<SignField & { agreement: string }> = [];
    for (const d of documents) {
      for (const f of d.fields || []) {
        if (f.type === "signature" || f.type === "initials" || f.type === "signername" || f.type === "signertitle" || (f.type === "fullname" && isCompanyParty(f.party))) continue;
        out.push({ ...f, agreement: d.name });
      }
    }
    return out;
  }, [documents]);
  const [draft, setDraft] = useState<Record<string, { value: string; locked: boolean }>>(() => {
    const init: Record<string, { value: string; locked: boolean }> = {};
    for (const f of fields) {
      init[f.id] = { value: values[f.id]?.value || "", locked: Boolean(values[f.id]?.locked) };
    }
    return init;
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [liveAuto, setLiveAuto] = useState(Boolean(autoSign));
  const [liveWarn, setLiveWarn] = useState(warning || "");

  if (fields.length === 0) return null;

  const save = async () => {
    setBusy(true);
    setErr("");
    try {
      const payload: Record<string, { value: string; locked: boolean }> = {};
      for (const f of fields) {
        const cur = draft[f.id] || { value: "", locked: false };
        let locked = cur.locked;
        if (!isCompanyParty(f.party) && !f.safeForAutoSign && cur.value.trim() && !locked) {
          locked = true;
        }
        payload[f.id] = { value: cur.value, locked };
      }
      const res = await api<{ autoSign: { enabled?: boolean; warning?: string } }>(
        `/api/v1/businesses/${businessId}/packages/${packageId}/fields`,
        { method: "PATCH", body: JSON.stringify({ fields: payload }) },
      );
      setLiveAuto(Boolean(res.autoSign?.enabled));
      setLiveWarn(res.autoSign?.warning || "");
      onSaved();
    } catch (e) {
      setErr((e as Error).message || "Could not save these blocks.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="sa-card" aria-labelledby="draft-fields-heading">
      <h2 id="draft-fields-heading" className="sa-card-title">Fill in blocks before sending</h2>
      <Hint as="p" fixed="pages-draftfieldspanel-7f9c90b" className="sa-card-sub">
        If a client block is not marked Safe for Auto-Sign, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically. Empty required Business blocks also turn Auto-Sign off.
      </Hint>
      <p className="sa-hint" role="status">
        {liveAuto ? "Business Auto-Sign will be on for this package." : liveWarn || "Automatic signing is off until your own staff fill in and lock the highlighted blocks before sending."}
      </p>
      {fields.map((f) => {
        const cur = draft[f.id] || { value: "", locked: false };
        const hot = turnsAutoSignOff(f, { value: cur.value, locked: cur.locked });
        const companyName = isCompanyParty(f.party) && f.type === "fullname";
        return (
          <div key={f.id} className={"sa-field" + (hot ? " sa-notice sa-notice-warn" : "")} style={{ marginBottom: 12, padding: hot ? 10 : 0 }}>
            <label className="sa-label" htmlFor={"draft-f-" + f.id}>
              {f.label || f.id}
              {documents.length > 1 ? <span className="sa-hint"> · {f.agreement}</span> : null}
              {hot ? <span className="sa-hint"> · fill in and lock before sending so automatic signing still happens</span> : null}
            </label>
            <FieldInput
              field={f}
              value={cur.value}
              disabled={companyName}
              onChange={(v) => {
                const nextLocked = !isCompanyParty(f.party) && !f.safeForAutoSign && v.trim() ? true : cur.locked;
                setDraft({ ...draft, [f.id]: { value: v, locked: nextLocked } });
              }}
            />
            {!companyName && (
              <label className="sa-checkbox-row" style={{ marginTop: 6 }}>
                <input
                  type="checkbox"
                  checked={cur.locked}
                  onChange={(e) => setDraft({ ...draft, [f.id]: { ...cur, locked: e.target.checked } })}
                />
                <span className="sa-checkbox-text">Lock so the client cannot change this</span>
              </label>
            )}
          </div>
        );
      })}
      {err && <p className="cs-inline-error" role="alert">{err}</p>}
      <button type="button" className="sa-btn sa-btn-secondary" disabled={busy} onClick={() => void save()}>
        {busy ? "Saving…" : "Save blocks"}
      </button>
    </section>
  );
}
