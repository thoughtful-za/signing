import { FormEvent, KeyboardEvent, useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError } from "../api";
import { EmptyState, StatusBadge } from "../components/AppUI";
import { asList } from "../lists";
import { cleanKeyName, KEY_NAME_MAX, validateKeyName } from "../keyName";
import { RoleHelp } from "../components/RoleHelp";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import Hint, { useHintState } from "../components/Hint";

type ApiKeyRow = {
  id: string;
  name: string;
  prefix: string;
  role: string;
  revoked: boolean;
  createdAt: string;
  status?: string;
  canReactivate?: boolean;
};

function formatCreated(iso: string): string {
  const d = new Date(iso);
  if (!iso || Number.isNaN(d.getTime())) return "Unknown";
  try {
    return new Intl.DateTimeFormat("en-ZA", {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: "Africa/Johannesburg",
    }).format(d);
  } catch {
    return iso;
  }
}

function keyLabel(k: ApiKeyRow): string {
  return k.name && k.name.trim() ? k.name : "Unnamed key";
}

function isActive(k: ApiKeyRow): boolean {
  return k.status ? k.status === "active" : !k.revoked;
}

/**
 * Pop-up to rename one saved API key, built like the Edit job title pop-up.
 * Only the name changes. The key itself, its role and its status stay the same.
 */
function EditKeyNameDialog({
  businessId,
  target,
  onCancel,
  onSaved,
}: {
  businessId: string;
  target: ApiKeyRow | null;
  onCancel: () => void;
  onSaved: (saved: ApiKeyRow, changed: boolean) => void;
}) {
  const [value, setValue] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const savingRef = useRef(false);
  const open = Boolean(target);

  useEffect(() => {
    if (!target) return;
    setValue(target.name || "");
    setError("");
    setSaving(false);
    savingRef.current = false;
    const t = window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    }, 30);
    return () => window.clearTimeout(t);
  }, [target]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape" && !savingRef.current) onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onCancel]);

  if (!target) return null;
  const key = target;

  async function save(e: FormEvent) {
    e.preventDefault();
    if (savingRef.current) return;
    const problem = validateKeyName(value);
    if (problem) {
      setError(problem);
      inputRef.current?.focus();
      return;
    }
    const next = cleanKeyName(value);
    if (next === (key.name || "").trim()) {
      onSaved(key, false);
      return;
    }
    savingRef.current = true;
    setSaving(true);
    setError("");
    try {
      const r = await api<{ key?: ApiKeyRow }>(
        `/api/v1/businesses/${businessId}/apikeys/${key.id}`,
        { method: "PATCH", body: JSON.stringify({ name: next }) },
      );
      onSaved(r.key ? { ...key, ...r.key } : { ...key, name: next }, true);
    } catch (err) {
      // Keep what was typed so it can be fixed or tried again.
      setError((err as Error).message || "Could not save the name. Please try again.");
      savingRef.current = false;
      setSaving(false);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    }
  }

  return (
    <div
      className="sa-dialog-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="sa-edit-key-name-heading"
      onClick={(e) => {
        if (e.target === e.currentTarget && !savingRef.current) onCancel();
      }}
    >
      <form className="sa-dialog" onSubmit={save} noValidate>
        <h2 id="sa-edit-key-name-heading">Edit key name</h2>
        <p>
          Change the name of <strong>{keyLabel(key)}</strong> (starts with{" "}
          <code className="sa-mono">sk_{key.prefix}…</code>). The key itself stays the same, so
          anything using it keeps working.
        </p>
        <div className="sa-field" style={{ marginBottom: 14 }}>
          <label className="sa-label" htmlFor="sa-edit-key-name-input">
            Key name
          </label>
          <input
            ref={inputRef}
            id="sa-edit-key-name-input"
            className="sa-input"
            value={value}
            maxLength={KEY_NAME_MAX}
            autoComplete="off"
            enterKeyHint="done"
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? "sa-edit-key-name-error sa-edit-key-name-help" : "sa-edit-key-name-help"}
            readOnly={saving}
            onChange={(e) => {
              setValue(e.target.value);
              if (error) setError("");
            }}
            onKeyDown={(e) => {
              // An Enter that confirms an input method's text must not save yet.
              if (e.key === "Enter" && (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229)) {
                e.preventDefault();
              }
            }}
          />
          <Hint as="span" fixed="pages-keyspanel-617cad0" id="sa-edit-key-name-help" className="sa-hint sa-hint-below" style={{ display: "block" }}>
            Use up to 80 characters. Press Enter to save, or Esc to cancel.
          </Hint>
        </div>
        {error && (
          <div id="sa-edit-key-name-error" className="sa-notice sa-notice-error" role="alert" style={{ marginBottom: 14 }}>
            <span>{error}</span>
          </div>
        )}
        <div className="sa-dialog-actions">
          <button className="sa-btn sa-btn-secondary" type="button" disabled={saving} onClick={onCancel}>
            Cancel
          </button>
          <button className="sa-btn sa-btn-primary" type="submit" disabled={saving} aria-busy={saving}>
            {saving ? "Saving…" : "Save name"}
          </button>
        </div>
      </form>
    </div>
  );
}

export function KeysPanel({ businessId }: { businessId: string }) {
  const [name, setName] = useState("Integration");
  const [role, setRole] = useState("Clerk");
  const [secret, setSecret] = useState("");
  const [creating, setCreating] = useState(false);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState("");
  const [limitHit, setLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");

  const [keys, setKeys] = useState<ApiKeyRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);
  const [rowError, setRowError] = useState("");
  const [notice, setNotice] = useHintState("");
  const [deleteTarget, setDeleteTarget] = useState<ApiKeyRow | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState("");
  const [renameTarget, setRenameTarget] = useState<ApiKeyRow | null>(null);
  const renameButtons = useRef<Record<string, HTMLButtonElement | null>>({});
  const renameOpener = useRef<string | null>(null);

  const dialogRef = useRef<HTMLDialogElement>(null);
  const cancelRef = useRef<HTMLButtonElement>(null);
  const openerRef = useRef<HTMLElement | null>(null);
  const listHeadingRef = useRef<HTMLHeadingElement>(null);
  const rowButtons = useRef<Record<string, HTMLButtonElement | null>>({});
  const focusAfter = useRef<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const r = await api<{ keys: ApiKeyRow[] | null }>(`/api/v1/businesses/${businessId}/apikeys`);
      // The backend sends null when there are no keys yet.
      const list = asList(r.keys);
      setKeys(list);
    } catch (err) {
      setLoadError((err as Error).message || "Could not load your API keys.");
    } finally {
      setLoading(false);
    }
  }, [businessId]);

  useEffect(() => {
    void load();
  }, [load]);

  // Move focus somewhere sensible after a row changes or disappears.
  useEffect(() => {
    const target = focusAfter.current;
    if (!target || busyId || deleting) return;
    focusAfter.current = null;
    if (target === "list") listHeadingRef.current?.focus();
    else rowButtons.current[target]?.focus();
  }, [keys, busyId, deleting]);

  useEffect(() => {
    const dlg = dialogRef.current;
    if (!dlg) return;
    if (deleteTarget && !dlg.open) {
      dlg.showModal();
      cancelRef.current?.focus();
    } else if (!deleteTarget && dlg.open) {
      dlg.close();
    }
  }, [deleteTarget]);

  // Keep Tab inside the delete dialog, even in browsers that move focus to the
  // page body after the last button.
  function trapTab(e: KeyboardEvent<HTMLDialogElement>) {
    if (e.key !== "Tab") return;
    const dlg = dialogRef.current;
    if (!dlg) return;
    const items = Array.from(dlg.querySelectorAll<HTMLElement>("button:not(:disabled)"));
    if (items.length === 0) return;
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement as HTMLElement | null;
    const inside = active ? dlg.contains(active) : false;
    if (e.shiftKey && (!inside || active === first)) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && (!inside || active === last)) {
      e.preventDefault();
      first.focus();
    }
  }

  function closeDialog() {
    if (deleting) return;
    setDeleteTarget(null);
    setDeleteError("");
    window.setTimeout(() => openerRef.current?.focus(), 0);
  }

  async function create(e: FormEvent) {
    e.preventDefault();
    if (creating) return;
    setCreating(true);
    setError("");
    setLimitHit("");
    try {
      const r = await api<{ secret: string; key?: ApiKeyRow }>(`/api/v1/businesses/${businessId}/apikeys`, {
        method: "POST",
        body: JSON.stringify({ name: name.trim() || "Integration", role }),
      });
      setSecret(r.secret);
      setCopied(false);
      if (r.key) {
        const created = r.key;
        setKeys((prev) => [created, ...prev.filter((k) => k.id !== created.id)]);
      } else {
        void load();
      }
    } catch (err) {
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not create API key.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
    } finally {
      setCreating(false);
    }
  }

  async function copyKey() {
    try {
      await navigator.clipboard.writeText(secret);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2500);
    } catch {
      setError("Could not copy automatically. Select the key and copy it manually.");
    }
  }

  function returnFocusToRename() {
    const id = renameOpener.current;
    window.setTimeout(() => {
      if (id) renameButtons.current[id]?.focus();
    }, 0);
  }

  function closeRename() {
    setRenameTarget(null);
    returnFocusToRename();
  }

  function replaceKey(next: ApiKeyRow) {
    setKeys((prev) => prev.map((k) => (k.id === next.id ? { ...k, ...next } : k)));
  }

  async function setActive(k: ApiKeyRow, active: boolean) {
    if (busyId) return;
    setBusyId(k.id);
    setRowError("");
    setNotice("");
    try {
      const r = await api<{ key?: ApiKeyRow }>(
        `/api/v1/businesses/${businessId}/apikeys/${k.id}/${active ? "reactivate" : "revoke"}`,
        { method: "POST", body: JSON.stringify({}) },
      );
      if (r.key) replaceKey(r.key);
      else await load();
      setNotice(
        active
          ? `${keyLabel(k)} is turned on again. Anything using it can connect now.`
          : `${keyLabel(k)} is deactivated. Anything using it stopped working straight away. You can turn it on again later.`,
      );
      focusAfter.current = k.id;
    } catch (err) {
      const apiErr = err as ApiError;
      setRowError(apiErr.message || "Could not change this API key.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
      void load();
    } finally {
      setBusyId(null);
    }
  }

  function askDelete(k: ApiKeyRow, opener: HTMLElement) {
    openerRef.current = opener;
    setDeleteError("");
    setDeleteTarget(k);
  }

  async function confirmDelete() {
    const k = deleteTarget;
    if (!k || deleting) return;
    setDeleting(true);
    setDeleteError("");
    try {
      await api(`/api/v1/businesses/${businessId}/apikeys/${k.id}`, { method: "DELETE" });
      setKeys((prev) => prev.filter((x) => x.id !== k.id));
      setDeleteTarget(null);
      setNotice(`${keyLabel(k)} is deleted. It can never be used again.`);
      setRowError("");
      window.setTimeout(() => listHeadingRef.current?.focus(), 60);
    } catch (err) {
      setDeleteError((err as Error).message || "Could not delete this API key. Please try again.");
    } finally {
      setDeleting(false);
    }
  }

  return (
    <section className="sa-card">
      <h2 className="sa-card-title">REST API keys</h2>
      <p className="sa-card-sub">
        Connect your own software to Signing.co.za at <code>s.thought.bz</code>. Keys are shown once
        when created and stored only as hashes.
      </p>

      <form onSubmit={create}>
        <div className="sa-grid-2">
          <div className="sa-field">
            <label className="sa-label" htmlFor="key-name">
              Key label
            </label>
            <input
              id="key-name" data-sg-control="keys.name"
              className="sa-input"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="sa-field">
            <label className="sa-label" htmlFor="key-role">
              Permission role
            </label>
            <select
              id="key-role"
              className="sa-select"
              value={role}
              onChange={(e) => setRole(e.target.value)}
              aria-describedby="key-role-help"
            >
              <option value="Clerk">Clerk</option>
              <option value="Filer">Filer</option>
              <option value="Manager">Manager</option>
              <option value="Admin">Admin</option>
            </select>
            <RoleHelp role={role} id="key-role-help" />
          </div>
        </div>
        <button
          className="sa-btn sa-btn-primary"
          type="submit"
          data-sg-control="keys.create_submit"
          data-sg-serious="true"
          disabled={creating}
          aria-busy={creating}
        >
          {creating ? "Creating key…" : "Create API key"}
        </button>
      </form>

      {error && !limitHit && (
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
          <span>{error}</span>
        </div>
      )}
      {error && limitHit && (
        <div style={{ marginTop: 14 }}>
          <LimitPrompt businessId={businessId} limit={limitHit} message={error} />
        </div>
      )}

      {secret && (
        <div className="sa-notice sa-notice-ok" role="status" style={{ marginTop: 16 }}>
          <div style={{ flex: 1 }}>
            <strong>Copy this key now.</strong> For your security, we cannot show it again after you
            leave this screen.
            <div className="sa-secret-box">
              <code className="sa-mono">{secret}</code>
              <button className="sa-btn sa-btn-secondary sa-btn-sm" type="button" onClick={copyKey}>
                {copied ? "Copied" : "Copy key"}
              </button>
            </div>
          </div>
        </div>
      )}

      <div className="sa-keys-list">
        <h3 className="sa-keys-heading" tabIndex={-1} data-sg-control="keys.list" ref={listHeadingRef}>
          Your API keys
        </h3>
        <p className="sa-card-sub">
          Every key made for this business is listed here, newest first. Deactivate a key to stop it
          for now, or delete it to remove it for good.
        </p>

        {notice && (
          <Hint as="div" className="sa-notice sa-notice-ok">
            <span>{notice}</span>
          </Hint>
        )}
        {rowError && !limitHit && (
          <div className="sa-notice sa-notice-error" role="alert">
            <span>{rowError}</span>
          </div>
        )}
        {rowError && limitHit && <LimitPrompt businessId={businessId} limit={limitHit} message={rowError} />}

        {loading ? (
          <p className="sa-card-sub" aria-live="polite">
            Loading your API keys…
          </p>
        ) : loadError ? (
          <div className="sa-notice sa-notice-error" role="alert">
            <div>
              <strong>Could not load your API keys.</strong> {loadError}
              <div style={{ marginTop: 10 }}>
                <button className="sa-btn sa-btn-secondary sa-btn-sm" type="button" onClick={() => void load()}>
                  Try again
                </button>
              </div>
            </div>
          </div>
        ) : keys.length === 0 ? (
          <EmptyState
            role="watchdog-sitting"
            title="No API keys yet"
            description="When you create an API key above, it will appear here so you can deactivate or delete it later."
          />
        ) : (
          <ul className="sa-keys" aria-label="API keys">
            {keys.map((k) => {
              const active = isActive(k);
              const busy = busyId === k.id;
              const canTurnOn = k.canReactivate !== false;
              return (
                <li className="sa-key-row" key={k.id}>
                  <div className="sa-key-main">
                    <div className="sa-key-name">
                      <strong>{keyLabel(k)}</strong>
                      <button
                        ref={(el) => {
                          renameButtons.current[k.id] = el;
                        }}
                        className="sa-btn sa-btn-ghost sa-btn-sm sa-inline-edit"
                        type="button"
                        aria-label={`Edit name: ${keyLabel(k)}`}
                        disabled={Boolean(busyId)}
                        onClick={() => {
                          setNotice("");
                          setRowError("");
                          renameOpener.current = k.id;
                          setRenameTarget(k);
                        }}
                      >
                        Edit
                      </button>
                      <StatusBadge tone={active ? "active" : "paused"}>
                        {active ? "Active" : "Deactivated"}
                      </StatusBadge>
                    </div>
                    <dl className="sa-key-meta">
                      <div>
                        <dt>Key starts with</dt>
                        <dd>
                          <code className="sa-mono">sk_{k.prefix}…</code>
                        </dd>
                      </div>
                      <div>
                        <dt>Role</dt>
                        <dd>{k.role}</dd>
                      </div>
                      <div>
                        <dt>Created</dt>
                        <dd>{formatCreated(k.createdAt)}</dd>
                      </div>
                    </dl>
                    {!active && !canTurnOn && (
                      <p className="sa-key-note">
                        This key stays off and cannot be turned back on, because it was stopped when
                        its owner's account was disabled or may have been. Create a new key if you
                        need one.
                      </p>
                    )}
                  </div>
                  <div className="sa-key-actions">
                    {active ? (
                      <button
                        ref={(el) => {
                          rowButtons.current[k.id] = el;
                        }}
                        className="sa-btn sa-btn-secondary sa-btn-sm"
                        type="button"
                        disabled={busy || Boolean(busyId)}
                        aria-busy={busy}
                        onClick={() => void setActive(k, false)}
                      >
                        {busy ? "Deactivating…" : "Deactivate"}
                        <span className="sr-only"> {keyLabel(k)}</span>
                      </button>
                    ) : canTurnOn ? (
                      <button
                        ref={(el) => {
                          rowButtons.current[k.id] = el;
                        }}
                        className="sa-btn sa-btn-secondary sa-btn-sm"
                        type="button"
                        disabled={busy || Boolean(busyId)}
                        aria-busy={busy}
                        onClick={() => void setActive(k, true)}
                      >
                        {busy ? "Turning on…" : "Turn on again"}
                        <span className="sr-only"> {keyLabel(k)}</span>
                      </button>
                    ) : null}
                    <button
                      className="sa-btn sa-btn-danger sa-btn-sm"
                      type="button"
                      disabled={Boolean(busyId)}
                      onClick={(e) => askDelete(k, e.currentTarget)}
                    >
                      Delete
                      <span className="sr-only"> {keyLabel(k)}</span>
                    </button>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      <EditKeyNameDialog
        businessId={businessId}
        target={renameTarget}
        onCancel={closeRename}
        onSaved={(saved, changed) => {
          replaceKey(saved);
          setRenameTarget(null);
          if (changed) setNotice("Name saved");
          returnFocusToRename();
        }}
      />

      <dialog
        ref={dialogRef}
        className="sa-key-dialog"
        aria-labelledby="sa-key-delete-title"
        aria-describedby="sa-key-delete-desc"
        onCancel={(e) => {
          e.preventDefault();
          closeDialog();
        }}
        onKeyDown={trapTab}
        onClose={() => {
          if (deleteTarget && !deleting) closeDialog();
        }}
      >
        {deleteTarget && (
          <div className="sa-key-dialog-body">
            <h2 id="sa-key-delete-title">Delete {keyLabel(deleteTarget)}?</h2>
            <p id="sa-key-delete-desc">
              This removes the key <strong>{keyLabel(deleteTarget)}</strong> (starts with{" "}
              <code className="sa-mono">sk_{deleteTarget.prefix}…</code>) for good. Anything using
              this key will stop working, and the key can never be used again. If you only want to
              pause it, choose Cancel and use Deactivate instead.
            </p>
            {deleteError && (
              <div className="sa-notice sa-notice-error" role="alert">
                <span>{deleteError}</span>
              </div>
            )}
            <div className="sa-dialog-actions">
              <button
                ref={cancelRef}
                className="sa-btn sa-btn-secondary"
                type="button"
                disabled={deleting}
                onClick={closeDialog}
              >
                Cancel
              </button>
              <button
                className="sa-btn sa-btn-danger"
                type="button"
                disabled={deleting}
                aria-busy={deleting}
                onClick={() => void confirmDelete()}
              >
                {deleting ? "Deleting…" : "Delete key"}
              </button>
            </div>
          </div>
        )}
      </dialog>
    </section>
  );
}
