import { PublicHandleIcon } from "../components/PublicHandleIcon";
import { FormEvent, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { GuideBanner, StatusBadge } from "../components/AppUI";
import { focusSoon } from "../formFocus";
import { asList, normalizeTemplates } from "../lists";
import { templateTitles } from "../titleAlerts";
import { Business, Member, Template, User } from "../types";
import { collapseSpace, validateFullName } from "../validate";
import { EditTitleDialog } from "./WorkspacePanelsB";
import "./ProfilePage.css";
import Hint, { useHintState } from "../components/Hint";

type MembershipRow = {
  member: Member;
  businessName: string;
};

function statusLabel(status: string): string {
  if (status === "paused") return "Paused";
  if (status === "active") return "Active";
  return status;
}

export function ProfilePage({
  user,
  businesses,
  onUserUpdated,
}: {
  user: User;
  businesses: Business[];
  onUserUpdated: () => Promise<void> | void;
}) {
  const [rows, setRows] = useState<MembershipRow[]>([]);
  const [rowsLoading, setRowsLoading] = useState(true);
  const [rowsError, setRowsError] = useState("");

  const [editingName, setEditingName] = useState(false);
  const [nameValue, setNameValue] = useState(user.fullName);
  const [nameSaving, setNameSaving] = useState(false);
  const [nameError, setNameError] = useState("");
  const [nameSaved, setNameSaved] = useHintState("");
  const nameInputRef = useRef<HTMLInputElement>(null);
  const editNameButtonRef = useRef<HTMLButtonElement>(null);

  const [editRow, setEditRow] = useState<MembershipRow | null>(null);
  const [suggestions, setSuggestions] = useState<string[]>([]);
  const [titleSaved, setTitleSaved] = useHintState("");
  const titleButtonRefs = useRef<Record<string, HTMLButtonElement | null>>({});

  async function loadRows() {
    const me = await api<{ memberships: Member[] | null }>("/api/v1/auth/me");
    const memberships = asList(me.memberships).filter((m) => m.status !== "removed");
    const names = new Map(businesses.map((b) => [b.id, b.name]));
    const next: MembershipRow[] = [];
    for (const m of memberships) {
      let businessName = names.get(m.businessId) || "";
      if (!businessName) {
        try {
          const r = await api<{ business: Business }>(`/api/v1/businesses/${m.businessId}`);
          businessName = r.business?.name || "";
        } catch {
          businessName = "";
        }
      }
      next.push({ member: m, businessName: businessName || "A business you belong to" });
    }
    next.sort((a, b) => a.businessName.localeCompare(b.businessName));
    setRows(next);
  }

  useEffect(() => {
    setRowsLoading(true);
    loadRows()
      .catch((e) => setRowsError((e as Error).message || "Could not load your businesses. Refresh the page to try again."))
      .finally(() => setRowsLoading(false));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [businesses]);

  function startNameEdit() {
    setNameValue(user.fullName);
    setNameError("");
    setNameSaved("");
    setEditingName(true);
    focusSoon(() => nameInputRef.current, true);
  }

  function cancelNameEdit() {
    if (nameSaving) return;
    setEditingName(false);
    setNameError("");
    setNameValue(user.fullName);
    focusSoon(() => editNameButtonRef.current);
  }

  async function saveName(e: FormEvent) {
    e.preventDefault();
    if (nameSaving) return;
    const problem = validateFullName(nameValue);
    if (problem) {
      setNameError(problem);
      nameInputRef.current?.focus();
      return;
    }
    const next = collapseSpace(nameValue);
    if (next === user.fullName) {
      setEditingName(false);
      setNameSaved("Your name is unchanged.");
      focusSoon(() => editNameButtonRef.current);
      return;
    }
    setNameSaving(true);
    setNameError("");
    try {
      const r = await api<{ user: User }>("/api/v1/auth/profile", {
        method: "PATCH",
        body: JSON.stringify({ fullName: next }),
      });
      await onUserUpdated();
      setEditingName(false);
      setNameSaved(`Saved. Your name is now ${r.user?.fullName || next}.`);
      try {
        await loadRows();
      } catch {
        // The name is saved. The list refreshes on the next visit.
      }
      focusSoon(() => editNameButtonRef.current);
    } catch (err) {
      setNameError((err as Error).message || "Could not save your name. Try again.");
      focusSoon(() => nameInputRef.current);
    } finally {
      setNameSaving(false);
    }
  }

  async function openTitleEdit(row: MembershipRow) {
    setTitleSaved("");
    setSuggestions([]);
    setEditRow(row);
    try {
      const r = await api<{ templates: Template[] | null }>(`/api/v1/businesses/${row.member.businessId}/templates`);
      setSuggestions(templateTitles(normalizeTemplates(r.templates)));
    } catch {
      setSuggestions([]);
    }
  }

  function closeTitleEdit() {
    const id = editRow?.member.businessId;
    setEditRow(null);
    if (id) focusSoon(() => titleButtonRefs.current[id]);
  }

  return (
    <>
      <GuideBanner
        title="Your profile"
        description="Check your name, email and phone number, and see your job title in each business. Change your name here whenever you need to."
        role="concierge-resting"
      />

      <div className="sg-m3-supporting-pane">
      <div className="sg-m3-pane-primary">
      <section className="sa-card" aria-labelledby="profile-name-heading">
        <h2 id="profile-name-heading" className="sa-card-title">
          Your name
        </h2>
        <p className="sa-card-sub">
          This is the name shown in the top corner, on your Team lists, and on business signatures made from now on.
        </p>

        {!editingName ? (
          <div className="profile-row">
            <div className="profile-row-main">
              <span className="profile-label">Full name</span>
              <span className="profile-value">
                <span data-testid="profile-full-name">{user.fullName}</span>{" "}
                <button
                  ref={editNameButtonRef}
                  className="sa-btn sa-btn-ghost sa-btn-sm sa-inline-edit profile-inline-edit"
                  type="button"
                  aria-label="Edit name"
                  title="Edit name"
                  data-sg-control="profile.name_edit" onClick={startNameEdit}
                >
                  Edit
                </button>
              </span>
            </div>
          </div>
        ) : (
          <form onSubmit={saveName} noValidate className="profile-edit">
            <div className="sa-field">
              <label className="sa-label" htmlFor="profile-name-input">
                Full name
              </label>
              <input
                ref={nameInputRef}
                id="profile-name-input" data-sg-control="profile.name_input"
                name="fullName"
                className="sa-input"
                value={nameValue}
                autoComplete="name"
                maxLength={120}
                enterKeyHint="done"
                disabled={nameSaving}
                aria-invalid={nameError ? true : undefined}
                aria-describedby={nameError ? "profile-name-error profile-name-help" : "profile-name-help"}
                onChange={(e) => {
                  setNameValue(e.target.value);
                  if (nameError) setNameError("");
                }}
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    e.preventDefault();
                    cancelNameEdit();
                  }
                }}
              />
              <Hint as="span" fixed="pages-profilepage-bdc3209" id="profile-name-help" className="sa-hint sa-hint-below" style={{ display: "block" }}>
                Use your first name and surname, for example Thandi Mokoena. Press Enter to save, or Esc to cancel.
              </Hint>
            </div>
            {nameError && (
              <div id="profile-name-error" className="sa-notice sa-notice-error" role="alert">
                <span>{nameError}</span>
              </div>
            )}
            <div className="profile-actions">
              <button className="sa-btn sa-btn-primary" type="submit" data-sg-control="profile.name_save" disabled={nameSaving} aria-busy={nameSaving}>
                {nameSaving ? "Saving…" : "Save name"}
              </button>
              <button className="sa-btn sa-btn-secondary" type="button" disabled={nameSaving} onClick={cancelNameEdit}>
                Cancel
              </button>
            </div>
          </form>
        )}

        <div aria-live="polite">
          {nameSaved && !editingName && (
            <Hint as="div" className="sa-notice sa-notice-ok profile-saved">
              <span>{nameSaved}</span>
            </Hint>
          )}
        </div>

        <Hint as="p" fixed="pages-profilepage-30e9a5f" className="profile-note">
          A new name shows on documents from then on. Documents already signed keep the name they were signed with.
        </Hint>
      </section>

      <section className="sa-card" aria-labelledby="profile-contact-heading">
        <h2 id="profile-contact-heading" className="sa-card-title">
          Email and phone
        </h2>
        <dl className="profile-details">
          <div className="profile-detail">
            <dt className="profile-label">Email</dt>
            <dd className="profile-value">{user.email}</dd>
          </div>
          <div className="profile-detail">
            <dt className="profile-label">Phone (WhatsApp)</dt>
            <dd className="profile-value">{user.phone || "Not added"}</dd>
          </div>
        </dl>
        <p className="profile-note">Your email and phone number are shown for your records. They cannot be changed here.</p>
      </section>

      <section className="sa-card" aria-labelledby="profile-titles-heading">
        <h2 id="profile-titles-heading" className="sa-card-title">
          Your job titles
        </h2>
        <Hint as="p" fixed="pages-profilepage-368bae2" className="sa-card-sub">
          Each business you belong to keeps its own job title for you. A job title decides which templates you can see
          and which agreements you can sign for that business.
        </Hint>

        <div aria-live="polite">
          {titleSaved && (
            <Hint as="div" className="sa-notice sa-notice-ok profile-saved">
              <span>{titleSaved}</span>
            </Hint>
          )}
        </div>

        {rowsLoading ? (
          <p className="sa-card-sub">Loading your businesses…</p>
        ) : rowsError ? (
          <div className="sa-notice sa-notice-error" role="alert">
            <span>{rowsError}</span>
          </div>
        ) : rows.length === 0 ? (
          <p className="sa-card-sub" style={{ marginBottom: 0 }}>
            You do not belong to a business yet. <Link to="/app/businesses/new">Create a business</Link> to get started.
          </p>
        ) : (
          <ul className="profile-biz-list">
            {rows.map((row) => {
              const m = row.member;
              const canEdit = m.role === "Admin" && m.status === "active";
              return (
                <li key={m.businessId} className="profile-biz">
                  <div className="profile-biz-head">
                    <Link className="profile-biz-name" to={`/app/b/${m.businessId}`}>
                      {row.businessName}<PublicHandleIcon path={businesses.find((b) => b.id === m.businessId)?.handle} />
                    </Link>
                    {m.status !== "active" && <StatusBadge tone="paused">{statusLabel(m.status)}</StatusBadge>}
                  </div>
                  <dl className="profile-details profile-details-inline">
                    <div className="profile-detail">
                      <dt className="profile-label">Your role</dt>
                      <dd className="profile-value">{m.role}</dd>
                    </div>
                    <div className="profile-detail">
                      <dt className="profile-label">Your job title</dt>
                      <dd className="profile-value">
                        {m.title || <span className="profile-muted">No job title yet</span>}
                        {canEdit && (
                          <>
                            {" "}
                            <button
                              ref={(el) => {
                                titleButtonRefs.current[m.businessId] = el;
                              }}
                              className="sa-btn sa-btn-ghost sa-btn-sm sa-inline-edit profile-inline-edit"
                              type="button"
                              aria-label={"Edit job title in " + row.businessName}
                              title="Edit job title"
                              onClick={() => openTitleEdit(row)}
                            >
                              Edit
                            </button>
                          </>
                        )}
                      </dd>
                    </div>
                  </dl>
                  {canEdit ? null : m.status !== "active" ? (
                    <p className="profile-note profile-note-tight">
                      Your membership in this business is paused, so the job title cannot be changed here.
                    </p>
                  ) : (
                    <p className="profile-note profile-note-tight">An Admin of this business can change your job title.</p>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </section>

      </div>
      <aside className="sa-card sg-m3-pane-sticky" aria-label="Account links">
        <h2 className="sa-card-title">Account and security</h2>
        <p className="sa-card-sub">
          Keep your sign-in method and active devices up to date. Your name and job titles appear on agreements you sign for a business.
        </p>
        <div className="sa-row">
          <Link className="sa-btn sa-btn-secondary sa-btn-sm" to="/app/security">Security and 2FA</Link>
          <Link className="sa-btn sa-btn-ghost sa-btn-sm" to="/app/sessions">Active sessions</Link>
        </div>
      </aside>
      </div>

      <EditTitleDialog
        businessId={editRow?.member.businessId || ""}
        member={editRow ? editRow.member : null}
        suggestions={suggestions}
        onCancel={closeTitleEdit}
        onSaved={async (saved) => {
          const id = editRow?.member.businessId;
          setEditRow(null);
          setTitleSaved(`Job title saved. Your job title is now ${saved.title}.`);
          try {
            await loadRows();
          } catch {
            // Saved already. The list refreshes on the next visit.
          }
          if (id) focusSoon(() => titleButtonRefs.current[id]);
        }}
      />
    </>
  );
}
