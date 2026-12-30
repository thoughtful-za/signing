import { FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { ApiError, api } from "../api";
import { focusSoon } from "../formFocus";
import "../components/AppShell.css";
import "./DuplicatePage.css";
import Hint from "../components/Hint";

type ClientSlot = { index: number; role?: string; pinRequired: boolean };
type Agreement = { templateId: string; name: string; status: string; changes?: string[] };
type Wording = {
  sent: boolean;
  choiceNeeded: boolean;
  originalAllowed: boolean;
  latestAllowed: boolean;
  agreements: Agreement[];
  notes: string[];
};
type Preview = {
  packageId: string;
  packageName: string;
  clients: ClientSlot[];
  wording: Wording;
  teamValueCount: number;
  canDuplicate: boolean;
  blockedReason?: string;
  inTrash?: boolean;
  latestClients?: ClientSlot[];
};
type TeamValue = {
  fieldId: string;
  label: string;
  agreement?: string;
  value: string;
  locked: boolean;
  filledFromNewClient?: boolean;
  mentionsOldClient?: boolean;
};
type Dropped = { fieldId: string; label: string; agreement?: string; value: string; reason: string };
type DupPackage = {
  id: string;
  name: string;
  status: string;
  shortCode?: string;
  clients?: { index: number; role?: string; name: string; shortCode?: string }[];
  duplicateNeedsCheck?: boolean;
  duplicatePinNeeded?: boolean;
  duplicatedFrom?: string;
  pinProtected?: boolean;
};
type Check = {
  packageId: string;
  needsCheck: boolean;
  pinNeeded: boolean;
  wordingUsed?: string;
  teamValues: TeamValue[];
  name: string;
  message: string;
  nameMentionsOldClient?: boolean;
  messageMentionsOldClient?: boolean;
  clients: { index: number; role?: string; name: string; email: string; phone: string; pinNeeded?: boolean }[];
  expiryDays: number;
};
type DupResult = {
  package: DupPackage;
  wordingUsed: string;
  teamValues: TeamValue[];
  droppedValues: Dropped[];
  needsCheck: boolean;
  pinNeeded: boolean;
};

type ClientForm = { name: string; email: string; phone: string; pin: string; keepSame: boolean };

function newKey(): string {
  try {
    return crypto.randomUUID();
  } catch {
    return String(Date.now()) + Math.random().toString(36).slice(2);
  }
}

function clientLabel(c: { index: number; role?: string }, total: number): string {
  if (total > 1) return c.role ? "Client " + c.index + " (" + c.role + ")" : "Client " + c.index;
  return c.role || "New client";
}

function missingNameLabel(c: { index: number; role?: string }, total: number): string {
  if (total <= 1) return "the new client's name";
  return (c.role || "Client " + c.index) + "'s name";
}

export function DuplicatePage() {
  const { id = "", pid = "" } = useParams();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [preview, setPreview] = useState<Preview | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [clients, setClients] = useState<ClientForm[]>([]);
  const [wording, setWording] = useState<"" | "original" | "latest">("");
  const [pkgName, setPkgName] = useState("");
  const [error, setError] = useState("");
  const [creating, setCreating] = useState(false);
  const idemKey = useRef(newKey());
  const firstRef = useRef<HTMLInputElement>(null);
  const errorRef = useRef<HTMLDivElement>(null);

  // Check step state
  const [dup, setDup] = useState<DupPackage | null>(null);
  const [check, setCheck] = useState<Check | null>(null);
  const [dropped, setDropped] = useState<Dropped[]>([]);
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [lockEdits, setLockEdits] = useState<Record<string, boolean>>({});
  const [editName, setEditName] = useState("");
  const [editMessage, setEditMessage] = useState("");
  const [newPin, setNewPin] = useState("");
  const [clientPins, setClientPins] = useState<Record<number, string>>({});
  const [clientNames, setClientNames] = useState<Record<number, string>>({});
  const [checked, setChecked] = useState(false);
  const [saving, setSaving] = useState(false);
  const [sending, setSending] = useState(false);
  const [link, setLink] = useState("");
  const [links, setLinks] = useState<{ index: number; role?: string; name: string; link: string }[]>([]);
  const [copied, setCopied] = useState(false);
  const [copiedLink, setCopiedLink] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const checkHeadRef = useRef<HTMLHeadingElement>(null);

  const base = "/api/v1/businesses/" + encodeURIComponent(id) + "/packages/";

  const loadPreview = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const p = await api<Preview>(base + encodeURIComponent(pid) + "/duplicate");
      setPreview(p);
      setClients((p.clients || []).map(() => ({ name: "", email: "", phone: "", pin: "", keepSame: false })));
      setWording("");
    } catch (e) {
      setLoadError((e as Error).message || "Could not open this package.");
    } finally {
      setLoading(false);
    }
  }, [base, pid]);

  const resumeId = params.get("resume") || "";

  const loadResume = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const c = await api<Check>(base + encodeURIComponent(resumeId) + "/duplicate-check");
      const pk = await api<{ package: DupPackage }>(base + encodeURIComponent(resumeId));
      setCheck(c);
      setDup(pk.package);
      setConfirmed(!c.needsCheck);
      setEditName(c.name);
      setEditMessage(c.message || "");
      const e: Record<string, string> = {};
      for (const v of c.teamValues || []) e[v.fieldId] = v.value;
      setEdits(e);
      const p = await api<Preview>(base + encodeURIComponent(pid) + "/duplicate");
      setPreview(p);
    } catch (e) {
      setLoadError((e as Error).message || "Could not open this duplicate.");
    } finally {
      setLoading(false);
    }
  }, [base, pid, resumeId]);

  useEffect(() => {
    if (resumeId) void loadResume();
    else void loadPreview();
  }, [resumeId, loadResume, loadPreview]);

  useEffect(() => {
    if (!loading && preview && !dup) focusSoon(() => firstRef.current);
  }, [loading, preview, dup]);

  useEffect(() => {
    if (!dup || !check) return;
    const blank = !confirmed ? check.clients.find((c) => !(c.name || "").trim()) : undefined;
    if (blank) focusSoon(() => document.getElementById("dup-client-name-" + blank.index) as HTMLInputElement | null);
    else focusSoon(() => checkHeadRef.current);
    // Only when a duplicate is opened or made.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dup?.id]);

  const backTo = "/app/b/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid);

  function showError(msg: string) {
    setError(msg);
    focusSoon(() => errorRef.current);
  }

  async function create(e: FormEvent) {
    e.preventDefault();
    if (creating || !preview) return;
    setError("");
    const slots = preview.clients || [];
    for (let i = 0; i < slots.length; i++) {
      const c = clients[i];
      if (slots.length <= 1 && !c.keepSame && !c.name.trim()) {
        showError(slots.length > 1 ? "Enter the name of " + clientLabel(slots[i], slots.length) + "." : "Enter the new client's name.");
        focusSoon(() => document.getElementById("dup-name-" + i) as HTMLInputElement | null);
        return;
      }
      if (slots[i].pinRequired && !c.keepSame && c.pin.trim().length < 4) {
        showError("The original package used a PIN. Choose a new PIN of at least 4 characters for " + (slots.length > 1 ? clientLabel(slots[i], slots.length) : "the new client") + ".");
        focusSoon(() => document.getElementById("dup-pin-" + i) as HTMLInputElement | null);
        return;
      }
    }
    if (preview.wording.choiceNeeded && !wording) {
      showError("Choose which wording to use: the wording that was sent, or the latest template.");
      focusSoon(() => document.getElementById("dup-wording-original") as HTMLInputElement | null);
      return;
    }
    setCreating(true);
    try {
      const body: Record<string, unknown> = {
        clients: slots.map((_, i) => {
          const c = clients[i];
          const out: Record<string, unknown> = { index: i + 1 };
          if (c.keepSame) out.keepSame = true;
          else {
            out.name = c.name.trim();
            out.email = c.email.trim();
            out.phone = c.phone.trim();
          }
          if (c.pin.trim()) out.pin = c.pin.trim();
          return out;
        }),
      };
      if (wording) body.wording = wording;
      if (pkgName.trim()) body.name = pkgName.trim();
      const res = await api<DupResult>(base + encodeURIComponent(pid) + "/duplicate", {
        method: "POST",
        headers: { "Idempotency-Key": idemKey.current },
        body: JSON.stringify(body),
      });
      const c = await api<Check>(base + encodeURIComponent(res.package.id) + "/duplicate-check");
      setDup(res.package);
      setDropped(res.droppedValues || []);
      setCheck(c);
      setEditName(c.name);
      setEditMessage(c.message || "");
      const ed: Record<string, string> = {};
      for (const v of c.teamValues || []) ed[v.fieldId] = v.value;
      setEdits(ed);
      setChecked(false);
      setConfirmed(false);
    } catch (err) {
      const ae = err as ApiError;
      if (ae.code === "wording_choice_needed") {
        await loadPreview();
      }
      showError(ae.message || "Could not make the duplicate.");
    } finally {
      setCreating(false);
    }
  }

  async function saveCheck(confirm: boolean) {
    if (!dup || !check || saving) return;
    setError("");
    const missing = check.clients.filter((c) => !(clientNames[c.index] ?? c.name ?? "").trim());
    if (confirm && missing.length > 0) {
      const which = missing.map((c) => missingNameLabel(c, check.clients.length)).join(", ");
      showError("Missing " + which + ". Enter it before confirming.");
      focusSoon(() => document.getElementById("dup-client-name-" + missing[0].index) as HTMLInputElement | null);
      return;
    }
    if (confirm && !checked) {
      showError("Tick the box to confirm you checked the copied details.");
      focusSoon(() => document.getElementById("dup-confirm") as HTMLInputElement | null);
      return;
    }
    const pinClients = check.clients.filter((c) => c.pinNeeded);
    if (confirm && check.pinNeeded && check.clients.length > 1) {
      const need = pinClients.find((c) => (clientPins[c.index] || "").trim().length < 4);
      if (need) {
        showError("Choose a new PIN of at least 4 characters for " + clientLabel(need, check.clients.length) + ".");
        focusSoon(() => document.getElementById("dup-new-pin-" + need.index) as HTMLInputElement | null);
        return;
      }
    } else if (confirm && check.pinNeeded && newPin.trim().length < 4) {
      showError("Choose a new PIN of at least 4 characters for this client.");
      focusSoon(() => document.getElementById("dup-new-pin") as HTMLInputElement | null);
      return;
    }
    setSaving(true);
    try {
      const fields: Record<string, { value: string; locked: boolean }> = {};
      for (const v of check.teamValues) {
        const value = edits[v.fieldId] ?? v.value;
        const locked = lockEdits[v.fieldId] ?? v.locked;
        if (value !== v.value || locked !== v.locked) fields[v.fieldId] = { value, locked };
      }
      const body: Record<string, unknown> = { confirm, fields };
      if (editName.trim() && editName.trim() !== check.name) body.name = editName.trim();
      if (editMessage !== (check.message || "")) body.message = editMessage;
      if (check.clients.length <= 1 && newPin.trim()) body.pin = newPin.trim();
      const names = check.clients.map((c) => {
        const out: Record<string, unknown> = { index: c.index, name: (clientNames[c.index] ?? c.name ?? "").trim() };
        if (check.clients.length > 1 && (clientPins[c.index] || "").trim()) out.pin = clientPins[c.index].trim();
        return out;
      });
      const pinTyped = check.clients.length > 1 && check.clients.some((c) => (clientPins[c.index] || "").trim());
      if (pinTyped || names.some((n, i) => n.name !== (check.clients[i].name || "").trim())) body.clients = names;
      const res = await api<{ check: Check; package: DupPackage }>(base + encodeURIComponent(dup.id) + "/duplicate-check", {
        method: "POST",
        body: JSON.stringify(body),
      });
      setCheck(res.check);
      setDup(res.package);
      setNewPin("");
      setClientPins({});
      const ed: Record<string, string> = {};
      for (const v of res.check.teamValues || []) ed[v.fieldId] = v.value;
      setEdits(ed);
      setEditName(res.check.name);
      setEditMessage(res.check.message || "");
      if (confirm) setConfirmed(true);
    } catch (err) {
      showError((err as Error).message || "Could not save the check.");
    } finally {
      setSaving(false);
    }
  }

  async function sendNow() {
    if (!dup || sending) return;
    setSending(true);
    setError("");
    try {
      const res = await api<{ link: string; links?: { index: number; role?: string; name: string; link: string }[]; package: DupPackage }>(
        base + encodeURIComponent(dup.id) + "/send",
        { method: "POST", body: "{}" },
      );
      setLink(res.link);
      setLinks(res.links && res.links.length > 0 ? res.links : [{ index: 1, name: "", link: res.link }]);
      setDup(res.package);
    } catch (err) {
      showError((err as Error).message || "Could not create the signing link.");
    } finally {
      setSending(false);
    }
  }

  async function copyLink(which?: string) {
    const text = which || link;
    try {
      await navigator.clipboard.writeText(text);
      if (which && links.length > 1) {
        setCopiedLink(which);
        window.setTimeout(() => setCopiedLink(""), 2500);
      } else {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 2500);
      }
    } catch {
      setError("Could not copy automatically. Highlight the link and copy it manually.");
    }
  }

  function another() {
    idemKey.current = newKey();
    setDup(null);
    setCheck(null);
    setDropped([]);
    setLink("");
    setLinks([]);
    setClientPins({});
    setChecked(false);
    setConfirmed(false);
    setPkgName("");
    setError("");
    navigate("/app/b/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(pid) + "/duplicate", { replace: true });
    void loadPreview();
  }

  const backLink = (
    <Link className="cs-back" to={backTo}>
      &larr; Back to the original package
    </Link>
  );

  if (loading) {
    return (
      <section className="sa-card">
        <p className="sa-card-sub" style={{ marginBottom: 0 }} aria-live="polite">
          Loading…
        </p>
      </section>
    );
  }
  if (loadError || !preview) {
    return (
      <section className="sa-card">
        <Link className="cs-back" to={"/app/b/" + encodeURIComponent(id)}>
          &larr; Back to Packages
        </Link>
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
          <span>{loadError || "Could not open this package."}</span>
        </div>
      </section>
    );
  }

  const w = preview.wording;
  const useLatest = wording === "latest" || (wording === "" && !w.choiceNeeded && w.latestAllowed);
  const slots = (useLatest && preview.latestClients && preview.latestClients.length > 0 ? preview.latestClients : preview.clients) || [];
  const origIndexes = new Set((preview.clients || []).map((c) => c.index));
  const countChanged = !!preview.latestClients && preview.latestClients.length !== (preview.clients || []).length;

  return (
    <div className="cs-page dup-page">
      {!dup && (
        <section className="sa-card">
          {backLink}
          <h1 className="sa-card-title dup-title">Duplicate for a different client</h1>
          <Hint as="p" fixed="pages-duplicatepage-3659e8c" className="sa-card-sub">
            This makes a new copy of <strong>{preview.packageName}</strong> with the same agreements and settings.
            The original package is not changed. Anything the first client filled in or signed is left out.
          </Hint>
          {preview.inTrash && (
            <Hint as="div" fixed="pages-duplicatepage-401d099" className="sa-notice sa-notice-info">
              <span>The original is in the Trash. The new copy is made outside the Trash, and the original stays where it is.</span>
            </Hint>
          )}
          {!preview.canDuplicate ? (
            <div className="sa-notice sa-notice-warn" role="status">
              <span>{preview.blockedReason}</span>
            </div>
          ) : (
            <form onSubmit={create} noValidate autoComplete="off">
              <ol className="dup-steps" aria-label="Steps">
                <li aria-current="step">1. New client details</li>
                <li>2. Check copied details</li>
                <li>3. Create the signing link</li>
              </ol>

              {slots.map((s, i) => {
                const c = clients[i] || { name: "", email: "", phone: "", pin: "", keepSame: false };
                const label = clientLabel(s, slots.length);
                const set = (patch: Partial<ClientForm>) =>
                  setClients(clients.map((x, j) => (j === i ? { ...x, ...patch } : x)));
                return (
                  <fieldset className="dup-client" key={s.index}>
                    <legend>{slots.length > 1 ? label : "Who is the new client?"}</legend>
                    {slots.length > 1 && origIndexes.has(s.index) && (
                      <label className="sa-checkbox-row">
                        <input type="checkbox" checked={c.keepSame} onChange={(e) => set({ keepSame: e.target.checked })} />
                        <span className="sa-checkbox-text">Keep the same person as in the original</span>
                      </label>
                    )}
                    {!c.keepSame && (
                      <>
                        <div className="sa-field">
                          <label className="sa-label" htmlFor={"dup-name-" + i}>
                            Full name
                          </label>
                          <input
                            ref={i === 0 ? firstRef : undefined}
                            id={"dup-name-" + i}
                            className="sa-input"
                            autoComplete="off"
                            value={c.name}
                            onChange={(e) => set({ name: e.target.value })}
                          />
                        </div>
                        <div className="dup-grid">
                          <div className="sa-field">
                            <label className="sa-label" htmlFor={"dup-email-" + i}>
                              Email <span className="sa-hint">(optional)</span>
                            </label>
                            <input
                              id={"dup-email-" + i}
                              className="sa-input"
                              type="email"
                              inputMode="email"
                              autoComplete="off"
                              value={c.email}
                              onChange={(e) => set({ email: e.target.value })}
                            />
                          </div>
                          <div className="sa-field">
                            <label className="sa-label" htmlFor={"dup-phone-" + i}>
                              Phone <span className="sa-hint">(optional)</span>
                            </label>
                            <input
                              id={"dup-phone-" + i}
                              className="sa-input"
                              type="tel"
                              inputMode="tel"
                              autoComplete="off"
                              placeholder="+27"
                              value={c.phone}
                              onChange={(e) => set({ phone: e.target.value })}
                            />
                          </div>
                        </div>
                      </>
                    )}
                    {s.pinRequired && (
                      <div className="sa-field dup-pin">
                        <label className="sa-label" htmlFor={"dup-pin-" + i}>
                          New PIN
                        </label>
                        <span className="sa-hint" id={"dup-pin-help-" + i}>
                          The original package used a PIN. The old PIN is never copied, so choose a new one of 4 or more characters and share it with this client separately.
                        </span>
                        <input
                          id={"dup-pin-" + i}
                          className="sa-input"
                          autoComplete="new-password"
                          aria-describedby={"dup-pin-help-" + i}
                          value={c.pin}
                          onChange={(e) => set({ pin: e.target.value })}
                        />
                      </div>
                    )}
                  </fieldset>
                );
              })}

              <div className="sa-field">
                <label className="sa-label" htmlFor="dup-pkg-name">
                  Package name <span className="sa-hint">(optional)</span>
                </label>
                <Hint as="span" fixed="pages-duplicatepage-df78098" className="sa-hint" id="dup-pkg-name-help">
                  Leave this empty to keep the original name. If the name contains the first client's name, it is swapped for the new client's name.
                </Hint>
                <input
                  id="dup-pkg-name"
                  className="sa-input"
                  autoComplete="off"
                  aria-describedby="dup-pkg-name-help"
                  value={pkgName}
                  onChange={(e) => setPkgName(e.target.value)}
                />
              </div>

              <fieldset className="dup-wording">
                <legend>Wording</legend>
                {w.notes.map((n) => (
                  <p className="sa-hint" key={n}>
                    {n}
                  </p>
                ))}
                <ul className="dup-agreements">
                  {w.agreements.map((a, i) => (
                    <li key={a.templateId + i}>
                      <strong>
                        {w.agreements.length > 1 ? "Agreement " + (i + 1) + ": " : ""}
                        {a.name}
                      </strong>
                      {a.status === "same" && <span className="dup-tag">Same as when it was sent</span>}
                      {a.status === "changed" && <span className="dup-tag dup-tag-warn">Changed since it was sent</span>}
                      {a.status === "unavailable" && <span className="dup-tag dup-tag-warn">Template not available</span>}
                      {a.changes && a.changes.length > 0 && (
                        <ul className="dup-changes">
                          {a.changes.map((c) => (
                            <li key={c}>{c}</li>
                          ))}
                        </ul>
                      )}
                    </li>
                  ))}
                </ul>
                {countChanged && (
                  <p className="sa-hint dup-count-note">
                    The original package has {(preview.clients || []).length} clients. The latest template has {preview.latestClients!.length} clients.
                    {w.choiceNeeded ? " Choose the wording below, then fill in each client shown." : " The duplicate uses the latest template, so fill in each client shown."}
                  </p>
                )}
                {w.choiceNeeded && (
                  <div className="dup-choice" role="radiogroup" aria-label="Which wording should the duplicate use?">
                    <Hint as="p" fixed="pages-duplicatepage-00ef601" className="sa-hint">Choose which wording the new client will see.</Hint>
                    <label className="sa-checkbox-row">
                      <input
                        id="dup-wording-original"
                        type="radio"
                        name="dup-wording"
                        checked={wording === "original"}
                        onChange={() => setWording("original")}
                      />
                      <span className="sa-checkbox-text">
                        The wording that was sent
                        <span className="sa-checkbox-sub">The new client sees exactly the agreements the first client received.</span>
                      </span>
                    </label>
                    <label className="sa-checkbox-row">
                      <input
                        type="radio"
                        name="dup-wording"
                        checked={wording === "latest"}
                        onChange={() => setWording("latest")}
                      />
                      <span className="sa-checkbox-text">
                        The latest template
                        <span className="sa-checkbox-sub">The new client sees the template as it is now, with any changes made since.</span>
                      </span>
                    </label>
                  </div>
                )}
                {!w.choiceNeeded && w.sent && !w.latestAllowed && (
                  <Hint as="p" fixed="pages-duplicatepage-92b6b7b" className="sa-hint">The duplicate will use the wording saved when this package was sent.</Hint>
                )}
                {!w.choiceNeeded && w.latestAllowed && w.sent && (
                  <Hint as="p" fixed="pages-duplicatepage-e37f288" className="sa-hint">Nothing changed, so the duplicate uses the same wording.</Hint>
                )}
              </fieldset>

              {error && (
                <div className="sa-notice sa-notice-error" role="alert" tabIndex={-1} ref={errorRef}>
                  <span>{error}</span>
                </div>
              )}
              <div className="dup-actions">
                <button className="sa-btn sa-btn-primary" type="submit" disabled={creating} aria-busy={creating}>
                  {creating ? "Making the copy…" : "Make the copy"}
                </button>
                <Link className="sa-btn sa-btn-ghost" to={backTo}>
                  Cancel
                </Link>
              </div>
              <Hint as="p" fixed="pages-duplicatepage-42b1de9" className="sa-hint dup-after">Next you will check the details copied from the original. No signing link is made until you confirm.</Hint>
            </form>
          )}
        </section>
      )}

      {dup && check && (
        <section className="sa-card">
          {backLink}
          <ol className="dup-steps" aria-label="Steps">
            <li>1. New client details</li>
            <li aria-current={confirmed ? undefined : "step"}>2. Check copied details</li>
            <li aria-current={confirmed ? "step" : undefined}>3. Create the signing link</li>
          </ol>
          <h1 className="sa-card-title dup-title" tabIndex={-1} ref={checkHeadRef}>
            {confirmed ? "Checked. Ready for a signing link." : "Check the copied details"}
          </h1>
          <p className="sa-card-sub">
            {confirmed
              ? "The duplicate is saved as a draft. Create the signing link when you are ready, then send it to the new client yourself."
              : "These details were copied from the original package. Some may belong to the first client, such as a price or a start date. Change anything that should be different for the new client."}
          </p>

          <dl className="dup-summary">
            <dt>New client</dt>
            <dd>
              {check.clients.map((c) => (
                <div key={c.index}>
                  {(!(c.name || "").trim() || check.clients.length > 1) && !confirmed ? (
                    <div className="sa-field" style={{ marginBottom: 6 }}>
                      <label className="sa-label" htmlFor={"dup-client-name-" + c.index}>
                        {check.clients.length > 1 ? clientLabel(c, check.clients.length) + "'s name" : "New client's name"}
                      </label>
                      {!(clientNames[c.index] ?? c.name ?? "").trim() && (
                        <span className="dup-flag">Missing {missingNameLabel(c, check.clients.length)}. Enter it before confirming.</span>
                      )}
                      <input
                        id={"dup-client-name-" + c.index}
                        className="sa-input"
                        autoComplete="off"
                        value={clientNames[c.index] ?? c.name ?? ""}
                        onChange={(e) => setClientNames({ ...clientNames, [c.index]: e.target.value })}
                      />
                    </div>
                  ) : (
                    <>
                      {check.clients.length > 1 ? clientLabel(c, check.clients.length) + ": " : ""}
                      {c.name || "(no name)"}
                    </>
                  )}
                  {c.email ? " · " + c.email : ""}
                  {c.phone ? " · " + c.phone : ""}
                </div>
              ))}
            </dd>
            <dt>Wording</dt>
            <dd>{check.wordingUsed === "original" ? "The wording that was sent to the first client" : "The latest template"}</dd>
            <dt>Signing link expires after</dt>
            <dd>
              {check.expiryDays} {check.expiryDays === 1 ? "day" : "days"}, counted from when the link is created
            </dd>
          </dl>

          <div className="sa-field">
            <label className="sa-label" htmlFor="dup-edit-name">
              Package name
            </label>
            {check.nameMentionsOldClient && (
              <span className="dup-flag" id="dup-name-flag">
                This name still contains the first client's details. Change it before sending.
              </span>
            )}
            <input
              id="dup-edit-name"
              className="sa-input"
              value={editName}
              disabled={confirmed}
              aria-describedby={check.nameMentionsOldClient ? "dup-name-flag" : undefined}
              onChange={(e) => setEditName(e.target.value)}
            />
          </div>

          <h2 className="dup-h2">Values your team filled in</h2>
          <Hint as="p" fixed="pages-duplicatepage-e53efae" className="sa-hint">If a client block is not marked Safe for Auto-Sign, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically.</Hint>
          {check.teamValues.length === 0 ? (
            <p className="sa-hint">Your team did not fill in any values in the original, so there is nothing to check here.</p>
          ) : (
            <div className="dup-values">
              {check.teamValues.map((v) => (
                <div className={"dup-value" + (v.mentionsOldClient ? " dup-value-flag" : "")} key={v.fieldId}>
                  <label className="sa-label" htmlFor={"dup-v-" + v.fieldId}>
                    {v.label}
                    {v.agreement && check.teamValues.some((x) => x.agreement !== v.agreement) ? (
                      <span className="sa-hint"> · {v.agreement}</span>
                    ) : null}
                    {v.locked ? <span className="sa-hint"> · locked for the client</span> : null}
                  </label>
                  {v.filledFromNewClient && <Hint as="span" fixed="pages-duplicatepage-d66d9fb" className="sa-hint">Filled in from the new client's details.</Hint>}
                  {v.mentionsOldClient && (
                    <span className="dup-flag" id={"dup-flag-" + v.fieldId}>
                      This contains the first client's name, email or phone. Check it is right for the new client.
                    </span>
                  )}
                  <input
                    id={"dup-v-" + v.fieldId}
                    className="sa-input"
                    value={edits[v.fieldId] ?? v.value}
                    disabled={confirmed}
                    aria-describedby={v.mentionsOldClient ? "dup-flag-" + v.fieldId : undefined}
                    onChange={(e) => setEdits({ ...edits, [v.fieldId]: e.target.value })}
                  />
                  <label className="sa-checkbox-row" style={{ marginTop: 6 }}>
                    <input
                      type="checkbox"
                      checked={lockEdits[v.fieldId] ?? v.locked}
                      disabled={confirmed}
                      onChange={(e) => setLockEdits({ ...lockEdits, [v.fieldId]: e.target.checked })}
                    />
                    <span className="sa-checkbox-text">Lock so the client cannot change this</span>
                  </label>
                </div>
              ))}
            </div>
          )}

          {(check.message || check.messageMentionsOldClient) && (
            <div className="sa-field">
              <label className="sa-label" htmlFor="dup-edit-message">
                Message for the client
              </label>
              {check.messageMentionsOldClient && (
                <span className="dup-flag">This message still contains the first client's details. Change it before sending.</span>
              )}
              <textarea
                id="dup-edit-message"
                className="sa-textarea"
                rows={3}
                value={editMessage}
                disabled={confirmed}
                onChange={(e) => setEditMessage(e.target.value)}
              />
            </div>
          )}

          {dropped.length > 0 && (
            <Hint as="div" className="sa-notice sa-notice-warn">
              <div>
                <strong>Some copied values were not carried over</strong>, because the latest wording no longer has those boxes:
                <ul>
                  {dropped.map((d) => (
                    <li key={d.fieldId}>
                      {d.label}: {d.value} ({d.reason})
                    </li>
                  ))}
                </ul>
              </div>
            </Hint>
          )}

          {!confirmed && check.pinNeeded && check.clients.length > 1 &&
            check.clients
              .filter((c) => c.pinNeeded)
              .map((c) => (
                <div className="sa-field dup-pin" key={"pin" + c.index}>
                  <label className="sa-label" htmlFor={"dup-new-pin-" + c.index}>
                    New PIN for {clientLabel(c, check.clients.length)}
                  </label>
                  <span className="sa-hint">This client of the original used a PIN. Choose a new one of 4 or more characters.</span>
                  <input
                    id={"dup-new-pin-" + c.index}
                    className="sa-input"
                    autoComplete="new-password"
                    value={clientPins[c.index] ?? ""}
                    onChange={(e) => setClientPins({ ...clientPins, [c.index]: e.target.value })}
                  />
                </div>
              ))}

          {!confirmed && check.pinNeeded && check.clients.length <= 1 && (
            <div className="sa-field dup-pin">
              <label className="sa-label" htmlFor="dup-new-pin">
                New PIN
              </label>
              <span className="sa-hint">The original used a PIN. Choose a new one of 4 or more characters for this client.</span>
              <input id="dup-new-pin" className="sa-input" autoComplete="new-password" value={newPin} onChange={(e) => setNewPin(e.target.value)} />
            </div>
          )}

          {error && (
            <div className="sa-notice sa-notice-error" role="alert" tabIndex={-1} ref={errorRef}>
              <span>{error}</span>
            </div>
          )}

          {!confirmed && (
            <>
              <label className="sa-checkbox-row dup-confirm">
                <input id="dup-confirm" type="checkbox" checked={checked} onChange={(e) => setChecked(e.target.checked)} />
                <span className="sa-checkbox-text">I checked these details and they are right for the new client.</span>
              </label>
              <div className="dup-actions">
                <button className="sa-btn sa-btn-primary" type="button" disabled={saving} aria-busy={saving} onClick={() => void saveCheck(true)}>
                  {saving ? "Saving…" : "Confirm and continue"}
                </button>
                <button className="sa-btn sa-btn-secondary" type="button" disabled={saving} onClick={() => void saveCheck(false)}>
                  Save changes
                </button>
                <Link className="sa-btn sa-btn-ghost" to={"/app/b/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(dup.id)}>
                  Finish later
                </Link>
              </div>
            </>
          )}

          {confirmed && (
            <>
              {!link && dup.status === "draft" && (
                <div className="dup-actions">
                  <button className="sa-btn sa-btn-primary" type="button" disabled={sending} aria-busy={sending} onClick={() => void sendNow()}>
                    {sending ? (check.clients.length > 1 ? "Creating links…" : "Creating link…") : check.clients.length > 1 ? "Create signing links" : "Create signing link"}
                  </button>
                  <Link className="sa-btn sa-btn-secondary" to={"/app/b/" + encodeURIComponent(id) + "/packages/" + encodeURIComponent(dup.id)}>
                    Open the new package
                  </Link>
                </div>
              )}
              {link && links.length <= 1 && (
                <div className="sa-notice sa-notice-ok" role="status">
                  <div style={{ flex: 1 }}>
                    <strong>Signing link ready.</strong> Send this link to the new client over WhatsApp or email:
                    <div className="sa-secret-box">
                      <code className="sa-mono">{link}</code>
                      <button className="sa-btn sa-btn-secondary sa-btn-sm" type="button" onClick={() => void copyLink()}>
                        {copied ? "Copied" : "Copy link"}
                      </button>
                    </div>
                  </div>
                </div>
              )}
              {link && links.length > 1 && (
                <div className="sa-notice sa-notice-ok" role="status">
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <strong>Signing links ready.</strong> Each client has their own link. Send each client their own link over WhatsApp or email:
                    <div className="dup-links">
                      {links.map((l) => (
                        <div className="dup-link" key={l.index}>
                          <div className="dup-link-who">
                            <strong>{clientLabel(l, links.length)}</strong>
                            {l.name ? <span className="sa-hint"> {l.name}</span> : null}
                          </div>
                          <div className="sa-secret-box">
                            <code className="sa-mono">{l.link}</code>
                            <button className="sa-btn sa-btn-secondary sa-btn-sm" type="button" onClick={() => void copyLink(l.link)}>
                              {copiedLink === l.link ? "Copied link" : "Copy link"}
                            </button>
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                </div>
              )}
              <div className="dup-actions dup-another">
                <button className="sa-btn sa-btn-secondary" type="button" onClick={another}>
                  Duplicate for another client
                </button>
                <Link className="sa-btn sa-btn-ghost" to={"/app/b/" + encodeURIComponent(id)}>
                  Back to Packages
                </Link>
              </div>
            </>
          )}
        </section>
      )}
    </div>
  );
}
