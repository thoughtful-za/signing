import { HANDLE_HELP, SHORT_HANDLE_MESSAGE, handleProblem, normalizeHandle } from "../handleRules";
import { FormEvent, useEffect, useRef, useState } from "react";
import { api, ApiError } from "../api";
import { ConfirmDialog, EmptyState, StatusBadge } from "../components/AppUI";
import { focusSoon } from "../formFocus";
import { StructureGuideCard } from "./CreateBusinessPage";
import { Link } from "react-router-dom";
import { asList, normalizeMatcherView } from "../lists";
import { Business, Member, Pack, Template } from "../types";
import { RoleHelp } from "../components/RoleHelp";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { ClientsAIOrganizeSetting } from "../components/ClientsAIOrganize";
import { SecuritySettings } from "../components/SecuritySettings";
import { collapseSpace, validateTitle } from "../validate";
import { normalizeTemplates } from "../lists";
import { alertCase, alertHolders, joinNames, templateTitles, TitleAlertInfo } from "../titleAlerts";
import { SPECIMEN_COLUMN_TEXT, SPECIMEN_READY_TEXT, specimenColumnState } from "../teamSpecimen";
import Hint, { useHintState } from "../components/Hint";

export { SpecimenPanel } from "./SpecimenPanel";

export { KeysPanel } from "./KeysPanel";

export function TeamPanel({
  businessId,
  actorRole,
  actorUserId,
  require2faAll = false,
  onSelfRoleChanged,
}: {
  businessId: string;
  actorRole?: string;
  /** The signed-in person, so changing your own role can warn you first. */
  actorUserId?: string;
  /** True when the business requires 2FA for every member, including Clerks. */
  require2faAll?: boolean;
  /** Called after the signed-in Admin changes their own role, so the page can reload their permissions. */
  onSelfRoleChanged?: () => void;
}) {
  const isAdmin = actorRole === "Admin";
  const [members, setMembers] = useState<Member[]>([]);
  const [loading, setLoading] = useState(true);
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [title, setTitle] = useState("");
  const [role, setRole] = useState("Clerk");
  const [inviting, setInviting] = useState(false);
  const [notice, setNotice] = useHintState("");
  const [error, setError] = useState("");
  const [limitHit, setLimitHit] = useState<ReturnType<typeof limitKindFromError>>("");
  const [pauseTarget, setPauseTarget] = useState<Member | null>(null);
  const [busyMemberId, setBusyMemberId] = useState<string | null>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const [editTarget, setEditTarget] = useState<Member | null>(null);
  const [knownTitles, setKnownTitles] = useState<string[]>([]);
  const editButtonRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const [roleTarget, setRoleTarget] = useState<Member | null>(null);
  const roleButtonRefs = useRef<Record<string, HTMLButtonElement | null>>({});

  async function reload() {
    const r = await api<{ members: Member[] }>(`/api/v1/businesses/${businessId}/members`);
    setMembers(asList(r.members));
  }

  async function loadKnownTitles() {
    try {
      const r = await api<{ templates: Template[] | null }>(`/api/v1/businesses/${businessId}/templates`);
      setKnownTitles(templateTitles(normalizeTemplates(r.templates)));
    } catch {
      setKnownTitles([]);
    }
  }

  function closeRoleEdit() {
    const id = roleTarget?.userId;
    setRoleTarget(null);
    if (id) focusSoon(() => roleButtonRefs.current[id]);
  }

  function closeEdit() {
    const id = editTarget?.userId;
    setEditTarget(null);
    if (id) focusSoon(() => editButtonRefs.current[id]);
  }

  useEffect(() => {
    setLoading(true);
    reload()
      .catch((e) => setError((e as Error).message || "Could not load team members."))
      .finally(() => setLoading(false));
  }, [businessId]);

  useEffect(() => {
    if (isAdmin) loadKnownTitles();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [businessId, isAdmin]);

  async function invite(e: FormEvent) {
    e.preventDefault();
    if (inviting) return;
    setError("");
    setLimitHit("");
    setNotice("");
    if (!email.trim()) {
      setError("Enter the person's email address to send an invitation.");
      focusSoon(() => emailRef.current);
      return;
    }
    setInviting(true);
    try {
      await api(`/api/v1/businesses/${businessId}/invites`, {
        method: "POST",
        body: JSON.stringify({ email: email.trim(), name: name.trim(), title: title.trim(), role }),
      });
      setNotice(`Invitation sent to ${email.trim()}.`);
      setEmail("");
      setName("");
      setTitle("");
      await reload();
    } catch (err) {
      const apiErr = err as ApiError;
      setError(apiErr.message || "Could not send invitation.");
      setLimitHit(limitKindFromError(apiErr.message || "", apiErr.code));
    } finally {
      setInviting(false);
    }
  }

  async function confirmPause() {
    if (!pauseTarget) return;
    if (pauseTarget.userId === actorUserId) {
      setPauseTarget(null);
      setError("You cannot pause yourself. Ask another Admin if your access needs to be paused.");
      return;
    }
    setBusyMemberId(pauseTarget.userId);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/members/${pauseTarget.userId}/pause`, {
        method: "POST",
        body: "{}",
      });
      setPauseTarget(null);
      await reload();
    } catch (err) {
      setPauseTarget(null);
      setError((err as Error).message || "Could not pause this member.");
    } finally {
      setBusyMemberId(null);
    }
  }

  async function toggleSpecimen(m: Member) {
    if (busyMemberId) return;
    setBusyMemberId(m.userId);
    setError("");
    try {
      await api(
        `/api/v1/businesses/${businessId}/members/${m.userId}/specimen/${m.specimenEnabled ? "disable" : "enable"}`,
        { method: "POST", body: "{}" },
      );
      await reload();
    } catch (err) {
      setError((err as Error).message || "Could not update Specimen permission.");
    } finally {
      setBusyMemberId(null);
    }
  }

  return (
    <>
      <section className="sa-card">
        <h2 className="sa-card-title">Invite a team member</h2>
        <p className="sa-card-sub">
          Invite colleagues by email. Their role sets what they can manage, and their job title sets
          which templates they can view or sign.
        </p>

        <form onSubmit={invite} noValidate>
          <div className="sa-grid-2">
            <div className="sa-field">
              <label className="sa-label" htmlFor="inv-name">
                Full name
              </label>
              <input
                id="inv-name" data-sg-control="team.inv_name"
                className="sa-input"
                placeholder="e.g. Naledi Sithole"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </div>
            <div className="sa-field">
              <label className="sa-label" htmlFor="inv-email">
                Work email
              </label>
              <input
                ref={emailRef}
                id="inv-email" data-sg-control="team.inv_email"
                className="sa-input"
                type="email"
                placeholder="naledi@company.co.za"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                required
              />
            </div>
            <div className="sa-field">
              <label className="sa-label" htmlFor="inv-title">
                Job title
              </label>
              <input
                id="inv-title" data-sg-control="team.inv_title"
                className="sa-input"
                placeholder="e.g. HR Manager"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
              />
            </div>
            <div className="sa-field">
              <label className="sa-label" htmlFor="inv-role">
                Role
              </label>
              <select
                id="inv-role" data-sg-control="team.inv_role"
                className="sa-select"
                value={role}
                onChange={(e) => setRole(e.target.value)}
                aria-describedby="inv-role-help"
              >
                <option value="Admin">Admin</option>
                <option value="Manager">Manager</option>
                <option value="Filer">Filer</option>
                <option value="Clerk">Clerk</option>
              </select>
              <RoleHelp role={role} id="inv-role-help" />
            </div>
          </div>

          <button
            className="sa-btn sa-btn-primary"
            type="submit" data-sg-control="team.inv_submit" data-sg-serious="true"
            disabled={inviting}
            aria-busy={inviting}
          >
            {inviting ? "Sending invite…" : "Invite member"}
          </button>
        </form>

        {notice && !notice.startsWith("Job title saved") && !notice.startsWith("Role saved") && (
          <Hint as="div" className="sa-notice sa-notice-ok" style={{ marginTop: 14 }}>
            <span>{notice}</span>
          </Hint>
        )}
        {error && !editTarget && !limitHit && (
          <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
            <span>{error}</span>
          </div>
        )}
        {error && !editTarget && limitHit && (
          <div style={{ marginTop: 14 }}>
            <LimitPrompt businessId={businessId} limit={limitHit} message={error} />
          </div>
        )}
      </section>

      <section className="sa-card" data-sg-control="team.list">
        <h2 className="sa-card-title">Current team</h2>
        {(notice.startsWith("Job title saved") || notice.startsWith("Role saved")) && (
          <Hint as="div" className="sa-notice sa-notice-ok" style={{ marginBottom: 14 }}>
            <span>{notice}</span>
          </Hint>
        )}
        {loading ? (
          <p className="sa-card-sub">Loading team members…</p>
        ) : members.length === 0 ? (
          <EmptyState
            role="concierge-resting"
            title="Only you so far"
            description="Use the invitation form above to add colleagues to this business."
          />
        ) : (
          <div className="sa-table-wrap sa-team-wrap">
            <table className="sa-table sa-team-table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Job title</th>
                  <th>Role</th>
                  <th>Status</th>
                  <th>Specimen</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {members.map((m) => (
                  <tr key={m.userId}>
                    <td data-label="Name">
                      <strong>{m.name}</strong>
                    </td>
                    <td data-label="Job title">
                      <div className="sa-row" style={{ gap: 8 }}>
                        <span>{m.title || <span style={{ color: "var(--signing-text-muted)" }}>No job title</span>}</span>
                        {isAdmin && m.status !== "removed" && (
                          <button
                            ref={(el) => {
                              editButtonRefs.current[m.userId] = el;
                            }}
                            className="sa-btn sa-btn-ghost sa-btn-sm sa-inline-edit"
                            type="button"
                            aria-label={`Edit job title for ${m.name}`}
                            onClick={() => {
                              setNotice("");
                              setError("");
                              setEditTarget(m);
                            }}
                          >
                            Edit
                          </button>
                        )}
                      </div>
                    </td>
                    <td data-label="Role">
                      <div className="sa-row" style={{ gap: 8 }}>
                        <span>{m.role}</span>
                        {isAdmin && m.status !== "removed" && (
                          <button
                            ref={(el) => {
                              roleButtonRefs.current[m.userId] = el;
                            }}
                            className="sa-btn sa-btn-ghost sa-btn-sm sa-inline-edit"
                            type="button"
                            aria-label={`Edit role for ${m.name}`}
                            onClick={() => {
                              setNotice("");
                              setError("");
                              setRoleTarget(m);
                            }}
                          >
                            Edit
                          </button>
                        )}
                      </div>
                    </td>
                    <td data-label="Status">
                      <StatusBadge tone={m.status === "active" ? "active" : "paused"}>
                        {m.status}
                      </StatusBadge>
                    </td>
                    <td data-label="Specimen">
                      <SpecimenCell member={m} />
                    </td>
                    <td data-label="Actions">
                      <div className="sa-row">
                        {m.userId !== actorUserId && (
                        <button
                          className="sa-btn sa-btn-ghost sa-btn-sm"
                          type="button"
                          disabled={busyMemberId === m.userId}
                          onClick={() => setPauseTarget(m)}
                        >
                          Pause
                        </button>
                        )}
                        <button
                          className="sa-btn sa-btn-secondary sa-btn-sm"
                          type="button"
                          disabled={busyMemberId === m.userId}
                          onClick={() => toggleSpecimen(m)}
                        >
                          {m.specimenEnabled ? "Disable Specimen" : "Enable Specimen"}
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <EditTitleDialog
        businessId={businessId}
        member={editTarget}
        suggestions={knownTitles}
        onCancel={closeEdit}
        onSaved={async (saved) => {
          const id = saved.userId;
          setEditTarget(null);
          setError("");
          try {
            await reload();
            setNotice(`Job title saved. ${saved.name} is now ${saved.title}.`);
          } catch (e) {
            setError((e as Error).message || "Job title saved, but the team list could not be refreshed.");
          }
          focusSoon(() => editButtonRefs.current[id]);
        }}
      />

      <EditRoleDialog
        businessId={businessId}
        member={roleTarget}
        members={members}
        actorUserId={actorUserId}
        require2faAll={require2faAll}
        onCancel={closeRoleEdit}
        onSaved={async (saved) => {
          const id = saved.userId;
          setRoleTarget(null);
          setError("");
          if (saved.self) {
            onSelfRoleChanged?.();
            return;
          }
          try {
            await reload();
            setNotice(`Role saved. ${saved.name} is now ${saved.role}.`);
          } catch (e) {
            setError((e as Error).message || "Role saved, but the team list could not be refreshed.");
          }
          focusSoon(() => roleButtonRefs.current[id]);
        }}
      />

      <ConfirmDialog
        open={Boolean(pauseTarget)}
        title={`Pause ${pauseTarget?.name || "this member"}?`}
        description="A paused member cannot sign documents or access this business until reactivated."
        confirmLabel="Pause member"
        busy={Boolean(busyMemberId)}
        onConfirm={confirmPause}
        onCancel={() => setPauseTarget(null)}
      />
    </>
  );
}

function SpecimenCell({ member }: { member: Member }) {
  const state = specimenColumnState(member);
  if (state === "ready") {
    return (
      <span className="sa-specimen-tick" title={SPECIMEN_READY_TEXT} role="img" aria-label={SPECIMEN_READY_TEXT}>
        <svg viewBox="0 0 20 20" width="20" height="20" aria-hidden="true" focusable="false">
          <circle cx="10" cy="10" r="9" fill="currentColor" opacity="0.16" />
          <path
            d="M5.8 10.4l2.7 2.7 5.7-5.9"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.2"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </span>
    );
  }
  return <span className="sa-specimen-muted">{SPECIMEN_COLUMN_TEXT[state]}</span>;
}

type MatcherView = {
  people: Member[];
  templates: Template[];
  alerts: TitleAlertInfo[];
};

export function MatcherPanel({
  businessId,
  onGoTemplates,
}: {
  businessId: string;
  onGoTemplates?: () => void;
}) {
  const [view, setView] = useState<MatcherView | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    setView(null);
    setError("");
    api<Partial<MatcherView> | null>(`/api/v1/businesses/${businessId}/title-matcher`)
      .then((r) => {
        if (!cancelled) setView(normalizeMatcherView<Member, TitleAlertInfo>(r));
      })
      .catch((e) => {
        if (!cancelled) setError((e as Error).message || "Could not load Title Matcher.");
      });
    return () => {
      cancelled = true;
    };
  }, [businessId]);

  if (error) {
    return (
      <div className="sa-notice sa-notice-error" role="alert">
        <span>{error}</span>
      </div>
    );
  }
  if (!view) {
    return (
      <p className="sa-card-sub" aria-live="polite">
        Checking titles across your team and templates…
      </p>
    );
  }

  const templatesLink = `/app/b/${businessId}?tab=templates`;

  return (
    <>
      <section className="sa-card" data-sg-control="matcher.overview">
        <h2 className="sa-card-title">Title Matcher</h2>
        <p className="sa-card-sub" style={{ marginBottom: 0 }}>
          Title Matcher compares the job titles of your team with the titles listed on each
          template. If a template needs a title that nobody on your team holds, it tells you here,
          so no document gets stuck waiting for a signature.
        </p>
      </section>

      {view.alerts.length > 0 && (
        <MatcherAlerts businessId={businessId} alerts={view.alerts} people={view.people} templates={view.templates} />
      )}

      {view.templates.length === 0 ? (
        <section className="sa-card">
          <EmptyState
            role="watchdog-inspecting"
            title="No templates to check yet"
            description="Once you create a template, Title Matcher lists the job titles it uses and checks that someone on your team holds each one. Start by creating your first template."
            action={
              onGoTemplates ? (
                <button className="sa-btn sa-btn-primary" type="button" onClick={onGoTemplates}>
                  Create a template
                </button>
              ) : (
                <Link className="sa-btn sa-btn-primary" to={templatesLink}>
                  Create a template
                </Link>
              )
            }
          />
          {view.people.length > 0 && (
            <>
              <h3 className="sa-card-title" style={{ fontSize: 16, marginTop: 8 }}>
                People and titles
              </h3>
              <ul style={{ margin: 0, paddingLeft: 20, lineHeight: 1.8, color: "var(--signing-text-secondary)" }}>
                {view.people.map((p) => (
                  <li key={p.userId}>
                    <strong style={{ color: "var(--signing-text-primary)" }}>{p.name}</strong>: {p.title}
                  </li>
                ))}
              </ul>
            </>
          )}
        </section>
      ) : (
        <div className="sa-grid-2">
          <section className="sa-card">
            <h3 className="sa-card-title">People and titles</h3>
            {view.people.length === 0 ? (
              <p className="sa-card-sub">No team members to show yet.</p>
            ) : (
              <ul style={{ margin: 0, paddingLeft: 20, lineHeight: 1.8, color: "var(--signing-text-secondary)" }}>
                {view.people.map((p) => (
                  <li key={p.userId}>
                    <strong style={{ color: "var(--signing-text-primary)" }}>{p.name}</strong>: {p.title}
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="sa-card">
            <h3 className="sa-card-title">Templates and required titles</h3>
            <ul style={{ margin: 0, paddingLeft: 20, lineHeight: 1.8, color: "var(--signing-text-secondary)" }}>
              {view.templates.map((t) => (
                <li key={t.id}>
                  <strong style={{ color: "var(--signing-text-primary)" }}>{t.name}</strong>:
                  signing {t.signingTitles.join(", ") || "none"} · viewable{" "}
                  {t.viewableByTitles.join(", ") || "none"}
                </li>
              ))}
            </ul>
          </section>
        </div>
      )}
    </>
  );
}

export function SettingsPanel({
  business,
  actorRole = "",
  onSaved,
}: {
  business: Business;
  actorRole?: string;
  onSaved?: (saved: Business) => void;
}) {
  const [require2fa, setRequire2fa] = useState(business.require2faAll);
  const [expiry, setExpiry] = useState(business.defaultExpiryDays);
  const [retention, setRetention] = useState(business.retentionMonths);
  const [handle, setHandle] = useState(business.handle || "");
  const [handleCheck, setHandleCheck] = useState<{ status: "idle" | "checking" | "ok" | "taken"; reason?: string }>({ status: "idle" });

  useEffect(() => {
    const trimmed = handle.trim().toLowerCase();
    if (!trimmed || trimmed === (business.handle || "")) {
      setHandleCheck({ status: "idle" });
      return;
    }
    const localProblem = handleProblem(trimmed, business.name, "business");
    if (localProblem && localProblem !== SHORT_HANDLE_MESSAGE) {
      setHandleCheck({ status: "idle" });
      return;
    }
    let cancelled = false;
    setHandleCheck({ status: "checking" });
    const t = window.setTimeout(() => {
      api<{ available: boolean; reason?: string }>(
        `/api/v1/businesses/${encodeURIComponent(business.id)}/handle-check?handle=${encodeURIComponent(trimmed)}`
      )
        .then((r) => {
          if (!cancelled) {
            setHandleCheck(r.available ? { status: "ok" } : { status: "taken", reason: r.reason || "Handle is not available." });
          }
        })
        .catch(() => {
          if (!cancelled) setHandleCheck({ status: "idle" });
        });
    }, 250);
    return () => {
      cancelled = true;
      window.clearTimeout(t);
    };
  }, [handle, business.id, business.handle, business.name]);
  const [handleSaveError, setHandleSaveError] = useState("");
  const bizHandleLocal = normalizeHandle(handle) !== (business.handle || "") ? handleProblem(handle, business.name, "business") : "";
  const bizHandleError = handleSaveError || (handleCheck.status === "taken"
    ? handleCheck.reason || "That handle is already taken. Choose a different one."
    : handleCheck.status === "ok" ? "" : bizHandleLocal);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useHintState("");
  const [error, setError] = useState("");
  const [logoBusy, setLogoBusy] = useState(false);
  const [hasLogo, setHasLogo] = useState(Boolean(business.logoKey));
  const [logoVersion, setLogoVersion] = useState(0);

  async function save(e: FormEvent) {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setMsg("");
    setError("");
    setHandleSaveError("");
    try {
      const nextHandle = normalizeHandle(handle);
      const granted = handleCheck.status === "ok";
      const problem = nextHandle !== (business.handle || "") && !granted ? handleProblem(nextHandle, business.name, "business") : "";
      if (problem) {
        setHandleSaveError(problem);
        document.getElementById("biz-handle")?.focus();
        return;
      }
      const days = Number(expiry);
      if (!Number.isInteger(days) || days < 1 || days > 90) {
        setError("Signing links expire after must be a whole number of days from 1 to 90.");
        setSaving(false);
        return;
      }
      const res = await api<{ business: Business }>(`/api/v1/businesses/${business.id}`, {
        method: "PATCH",
        body: JSON.stringify({
          ...business,
          require2faAll: require2fa,
          defaultExpiryDays: days,
          retentionMonths: retention,
          handle: handle.trim().toLowerCase(),
        }),
      });
      const saved = res.business;
      setExpiry(saved.defaultExpiryDays);
      setRequire2fa(saved.require2faAll);
      setRetention(saved.retentionMonths);
      setHandle(saved.handle || "");
      onSaved?.(saved);
      setMsg(`Saved. New signing links expire after ${saved.defaultExpiryDays} ${saved.defaultExpiryDays === 1 ? "day" : "days"}.`);
    } catch (err) {
      const message = (err as Error).message || "Could not save settings.";
      if (/handle/i.test(message)) {
        setHandleSaveError(message);
        document.getElementById("biz-handle")?.focus();
      } else {
        setError(message);
      }
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="sg-m3-supporting-pane">
      <section className="sa-card">
        <h2 className="sa-card-title">Business settings</h2>
        <p className="sa-card-sub">
          Set security defaults and document retention rules for {business.name}.
        </p>

        <div className="sa-field">
          <span className="sa-label">Business logo</span>
          <Hint as="span" fixed="pages-workspacepanelsb-1f49892" className="sa-hint">
            Clients see this logo on the signing page. It is not added to the PDF. You can still put the same logo in a template with Add picture.
          </Hint>
          {hasLogo && (
            <p>
              <img
                src={"/api/v1/businesses/" + encodeURIComponent(business.id) + "/logo?v=" + logoVersion}
                alt={business.name + " logo"}
                className="sa-biz-logo"
              />
            </p>
          )}
          <div className="sa-row" style={{ gap: 8, flexWrap: "wrap" }}>
            <label className="sa-btn sa-btn-secondary sa-btn-sm">
              {hasLogo ? "Replace logo" : "Upload logo"}
              <input
                type="file"
                hidden
                accept="image/jpeg,image/png,image/gif"
                disabled={logoBusy}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (!file) return;
                  void (async () => {
                    setLogoBusy(true);
                    setError("");
                    try {
                      const body = new FormData();
                      body.append("file", file);
                      const { ensureCSRF } = await import("../api");
                      const res = await fetch("/api/v1/businesses/" + encodeURIComponent(business.id) + "/logo", {
                        method: "POST",
                        credentials: "include",
                        headers: { "X-CSRF-Token": await ensureCSRF() },
                        body,
                      });
                      const data = (await res.json()) as { error?: string; business?: Business };
                      if (!res.ok) throw new Error(data.error || "Could not save the logo.");
                      setHasLogo(true);
                      setLogoVersion(Date.now());
                      if (data.business) onSaved?.(data.business);
                      setMsg("Logo saved. Clients will see it on the signing page.");
                    } catch (err) {
                      setError((err as Error).message || "Could not save the logo.");
                    } finally {
                      setLogoBusy(false);
                    }
                  })();
                }}
              />
            </label>
            {hasLogo && (
              <button
                className="sa-btn sa-btn-ghost sa-btn-sm"
                type="button"
                disabled={logoBusy}
                onClick={() => {
                  void (async () => {
                    setLogoBusy(true);
                    setError("");
                    try {
                      const saved = await api<{ business: Business }>(`/api/v1/businesses/${business.id}/logo`, { method: "DELETE" });
                      setHasLogo(false);
                      onSaved?.(saved.business);
                      setMsg("Logo removed.");
                    } catch (err) {
                      setError((err as Error).message || "Could not remove the logo.");
                    } finally {
                      setLogoBusy(false);
                    }
                  })();
                }}
              >
                Remove logo
              </button>
            )}
          </div>
        </div>

        <form onSubmit={save}>
          <div className="sa-field">
            <label className="sa-label" htmlFor="biz-handle">
              Business handle (public profile URL)
            </label>
            <span className="sa-hint" id="biz-handle-help">
              Optional, and unique across Signing.co.za. {HANDLE_HELP} Your public templates appear at https://signing.co.za/doc/{handle.trim() || "your-business"}. Changing a handle automatically redirects the old handle.
            </span>
            <input
              id="biz-handle"
              className="sa-input"
              type="text"
              placeholder="e.g. acme-trading"
              aria-describedby={bizHandleError ? "biz-handle-help biz-handle-error" : "biz-handle-help"}
              aria-invalid={Boolean(bizHandleError)}
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              value={handle}
              onChange={(e) => { setHandle(e.target.value.toLowerCase()); setHandleSaveError(""); }}
            />
            {handleCheck.status === "checking" && !bizHandleError && <span className="sa-hint" aria-live="polite">Checking availability…</span>}
            {handleCheck.status === "ok" && !bizHandleError && <span className="sa-hint" style={{ color: "#86efac" }} aria-live="polite">Available: signing.co.za/doc/{handle.trim()}</span>}
            {bizHandleError && <span id="biz-handle-error" className="sa-hint" style={{ color: "#fca5a5" }} role="alert">{bizHandleError}</span>}
          </div>
          <label className="sa-checkbox-row">
            <input
              type="checkbox" data-sg-control="settings.require_2fa" data-sg-serious="true"
              checked={require2fa}
              onChange={(e) => setRequire2fa(e.target.checked)}
            />
            <span className="sa-checkbox-text">
              Require 2FA for all members
              <span className="sa-checkbox-sub">
                Even Clerk accounts will need an authenticator app to access this business.
              </span>
            </span>
          </label>

          <div className="sa-field">
            <label className="sa-label" htmlFor="biz-exp">
              Signing links expire after
            </label>
            <Hint as="span" fixed="pages-workspacepanelsb-06fec5e" className="sa-hint" id="biz-exp-help">
              This applies to new signing links only. The business itself does not expire. Choose 1 to 90 days. The default is 30.
            </Hint>
            <div className="sa-row" style={{ alignItems: "center", gap: 8 }}>
              <input
                id="biz-exp" data-sg-control="settings.expiry"
                className="sa-input"
                type="number"
                inputMode="numeric"
                min={1}
                max={90}
                step={1}
                aria-describedby="biz-exp-help"
                value={expiry || ""}
                onChange={(e) => setExpiry(e.target.value === "" ? 0 : Number(e.target.value))}
                style={{ width: 96 }}
              />
              <span>days</span>
            </div>
          </div>

          <div className="sa-field">
            <label className="sa-label" htmlFor="ret">
              Deleted-document retention (months)
            </label>
            <Hint as="span" fixed="pages-workspacepanelsb-d79e5af" className="sa-hint">
              How many months unsigned packages in Trash stay recoverable (default 12). Once at least one person has finished signing, the package is kept forever and cannot be moved to Trash.
            </Hint>
            <input
              id="ret" data-sg-control="settings.retention"
              className="sa-input"
              type="number"
              min={1}
              value={retention}
              onChange={(e) => setRetention(Number(e.target.value))}
            />
          </div>

          {msg && (
            <Hint as="div" className="sa-notice sa-notice-ok">
              <span>{msg}</span>
            </Hint>
          )}
          {error && (
            <div className="sa-notice sa-notice-error" role="alert">
              <span>{error}</span>
            </div>
          )}

          <button
            className="sa-btn sa-btn-primary"
            type="submit" data-sg-control="settings.save" data-sg-serious="true"
            disabled={saving}
            aria-busy={saving}
          >
            {saving ? "Saving…" : "Save settings"}
          </button>
        </form>
      </section>

      <ClientsAIOrganizeSetting
        businessId={business.id}
        actorRole={actorRole}
        showClientsLink
      />

      <SecuritySettings businessId={business.id} actorRole={actorRole} />

      <StructureGuideCard />
    </div>
  );
}

export function TrashPanel({ businessId }: { businessId: string }) {
  const [packages, setPackages] = useState<Pack[]>([]);
  const [loading, setLoading] = useState(true);
  const [restoringId, setRestoringId] = useState<string | null>(null);
  const [error, setError] = useState("");

  async function reload() {
    const r = await api<{ packages: Pack[] }>(`/api/v1/businesses/${businessId}/trash`);
    setPackages(asList(r.packages));
  }

  useEffect(() => {
    setLoading(true);
    reload()
      .catch((e) => setError((e as Error).message || "Could not load Trash."))
      .finally(() => setLoading(false));
  }, [businessId]);

  async function restore(id: string) {
    if (restoringId) return;
    setRestoringId(id);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/packages/${id}/restore`, {
        method: "POST",
        body: "{}",
      });
      await reload();
    } catch (err) {
      setError((err as Error).message || "Could not restore package.");
    } finally {
      setRestoringId(null);
    }
  }

  return (
    <section className="sa-card" data-sg-control="trash.list">
      <h2 className="sa-card-title">Trash</h2>
      <p className="sa-card-sub">
        Unsigned packages moved to Trash stay here and can be restored. Once at least one person has finished signing, the package is kept forever and cannot be moved to Trash.
      </p>

      {error && (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{error}</span>
        </div>
      )}

      {loading ? (
        <p className="sa-card-sub">Loading deleted packages…</p>
      ) : packages.length === 0 ? (
        <EmptyState
          role="watchdog-sitting"
          title="Trash is empty"
          description="Deleted packages will appear here so you can recover them if needed."
        />
      ) : (
        <div className="sa-table-wrap">
          <table className="sa-table">
            <thead>
              <tr>
                <th>Package name</th>
                <th style={{ textAlign: "right" }}>Action</th>
              </tr>
            </thead>
            <tbody>
              {packages.map((p) => (
                <tr key={p.id}>
                  <td>
                    <strong>{p.name}</strong>
                  </td>
                  <td style={{ textAlign: "right" }}>
                    <div className="sa-row dup-trash-actions" style={{ justifyContent: "flex-end", gap: 8, flexWrap: "wrap" }}>
                    <button
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      type="button"
                      disabled={restoringId === p.id}
                      aria-busy={restoringId === p.id}
                      onClick={() => restore(p.id)}
                    >
                      {restoringId === p.id ? "Restoring…" : "Restore"}
                    </button>
                    <Link
                      className="sa-btn sa-btn-ghost sa-btn-sm dup-list-btn"
                                            to={"/app/b/" + encodeURIComponent(businessId) + "/packages/" + encodeURIComponent(p.id) + "/duplicate"}
                      aria-label={"Duplicate " + p.name + " for a different client"}
                    >
                      Duplicate
                    </Link>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

export function EditTitleDialog({
  businessId,
  member,
  suggestions,
  onCancel,
  onSaved,
}: {
  businessId: string;
  member: Member | null;
  suggestions: string[];
  onCancel: () => void;
  onSaved: (saved: { userId: string; name: string; title: string }) => void;
}) {
  const [value, setValue] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const open = Boolean(member);

  useEffect(() => {
    if (!member) return;
    setValue(member.title || "");
    setError("");
    setSaving(false);
    const t = window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    }, 30);
    return () => window.clearTimeout(t);
  }, [member]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, saving, onCancel]);

  if (!member) return null;

  async function save(e: FormEvent) {
    e.preventDefault();
    if (!member || saving) return;
    const problem = validateTitle(value);
    if (problem) {
      setError(problem);
      inputRef.current?.focus();
      return;
    }
    const next = collapseSpace(value);
    if (next === member.title) {
      onCancel();
      return;
    }
    setSaving(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/members/${member.userId}`, {
        method: "PATCH",
        body: JSON.stringify({ title: next }),
      });
      onSaved({ userId: member.userId, name: member.name, title: next });
    } catch (err) {
      setError((err as Error).message || "Could not save the job title. Try again.");
      setSaving(false);
      inputRef.current?.focus();
    }
  }

  const listId = `edit-title-suggestions-${member.userId}`;

  return (
    <div
      className="sa-dialog-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="sa-edit-title-heading"
      onClick={(e) => {
        if (e.target === e.currentTarget && !saving) onCancel();
      }}
    >
      <form className="sa-dialog" onSubmit={save} noValidate>
        <h2 id="sa-edit-title-heading">Edit job title</h2>
        <p>
          Change the job title of <strong>{member.name}</strong> in this business.
        </p>
        <div className="sa-field" style={{ marginBottom: 14 }}>
          <label className="sa-label" htmlFor="sa-edit-title-input">
            Job title
          </label>
          <input
            ref={inputRef}
            id="sa-edit-title-input"
            className="sa-input"
            value={value}
            list={suggestions.length > 0 ? listId : undefined}
            maxLength={120}
            autoComplete="off"
            placeholder="e.g. Managing Director"
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? "sa-edit-title-error sa-edit-title-help" : "sa-edit-title-help"}
            disabled={saving}
            onChange={(e) => {
              setValue(e.target.value);
              if (error) setError("");
            }}
          />
          {suggestions.length > 0 && (
            <datalist id={listId}>
              {suggestions.map((t) => (
                <option key={t} value={t} />
              ))}
            </datalist>
          )}
          <Hint as="span" fixed="pages-workspacepanelsb-1dbca54" id="sa-edit-title-help" className="sa-hint sa-hint-below" style={{ display: "block" }}>
            Use 2 to 60 characters: letters, spaces and punctuation such as - / &amp; . , ( ).
            {suggestions.length > 0 ? " Start typing to pick a title your templates already use." : ""}
          </Hint>
        </div>
        <p id="sa-edit-title-help2" className="sa-card-sub" style={{ fontSize: 13.5, marginBottom: 14 }}>
          A job title decides which templates this person can view and which agreements they can sign
          for the business. Changing it can add or remove that access.
        </p>
        {error && (
          <div id="sa-edit-title-error" className="sa-notice sa-notice-error" role="alert" style={{ marginBottom: 14 }}>
            <span>{error}</span>
          </div>
        )}
        <div className="sa-dialog-actions">
          <button className="sa-btn sa-btn-secondary" type="button" disabled={saving} onClick={onCancel}>
            Cancel
          </button>
          <button className="sa-btn sa-btn-primary" type="submit" disabled={saving} aria-busy={saving}>
            {saving ? "Saving…" : "Save job title"}
          </button>
        </div>
      </form>
    </div>
  );
}

const TEAM_ROLES = ["Admin", "Manager", "Filer", "Clerk"];

/** True when this role needs the person to have 2FA in this business. */
export function roleNeeds2FA(role: string, specimenEnabled: boolean, require2faAll: boolean): boolean {
  if (require2faAll || specimenEnabled) return true;
  return role === "Admin" || role === "Manager" || role === "Filer";
}

/** Turns the API's role-change errors into plain sentences for the pop-up. */
export function roleChangeError(message: string, name: string, role: string): string {
  const m = (message || "").toLowerCase();
  if (m.includes("this member must enable 2fa")) {
    return `${name} has not turned on 2FA yet. ${role} needs 2FA, so the role was not changed. Ask ${name} to turn on 2FA, then try again.`;
  }
  if (m.includes("at least one active admin")) {
    return `${name} is the only active Admin. Make someone else an Admin first, then change this role.`;
  }
  if (m.includes("only an admin can change roles")) {
    return "Only an Admin can change roles.";
  }
  return message || "Could not save the role. Try again.";
}

export function EditRoleDialog({
  businessId,
  member,
  members,
  actorUserId,
  require2faAll,
  onCancel,
  onSaved,
}: {
  businessId: string;
  member: Member | null;
  members: Member[];
  actorUserId?: string;
  require2faAll: boolean;
  onCancel: () => void;
  onSaved: (saved: { userId: string; name: string; role: string; self: boolean }) => void;
}) {
  const [value, setValue] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [confirmSelf, setConfirmSelf] = useState(false);
  const selectRef = useRef<HTMLSelectElement>(null);
  const confirmRef = useRef<HTMLButtonElement>(null);
  const open = Boolean(member);

  useEffect(() => {
    if (!member) return;
    setValue(member.role);
    setError("");
    setSaving(false);
    setConfirmSelf(false);
    const t = window.setTimeout(() => { selectRef.current?.focus(); }, 30);
    return () => window.clearTimeout(t);
  }, [member]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, saving, onCancel]);

  useEffect(() => {
    if (confirmSelf) confirmRef.current?.focus();
  }, [confirmSelf]);

  if (!member) return null;

  const isSelf = Boolean(actorUserId) && member.userId === actorUserId;
  const changed = value !== member.role;
  const selfLowering = isSelf && member.role === "Admin" && changed;
  const otherActiveAdmins = members.filter(
    (m) => m.role === "Admin" && m.status === "active" && m.userId !== member.userId,
  ).length;
  const lastAdmin =
    member.role === "Admin" && member.status === "active" && otherActiveAdmins === 0 && changed;
  const needs2FA =
    changed && member.twoFactorEnabled === false && roleNeeds2FA(value, member.specimenEnabled, require2faAll);

  async function save(e: FormEvent) {
    e.preventDefault();
    if (!member || saving) return;
    if (!changed) {
      onCancel();
      return;
    }
    if (selfLowering && !confirmSelf) {
      setConfirmSelf(true);
      return;
    }
    setSaving(true);
    setError("");
    try {
      await api(`/api/v1/businesses/${businessId}/members/${member.userId}`, {
        method: "PATCH",
        body: JSON.stringify({ role: value }),
      });
      onSaved({ userId: member.userId, name: member.name, role: value, self: isSelf });
    } catch (err) {
      setError(roleChangeError((err as Error).message, member.name, value));
      setSaving(false);
      setConfirmSelf(false);
      focusSoon(() => selectRef.current);
    }
  }

  return (
    <div
      className="sa-dialog-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="sa-edit-role-heading"
      onClick={(e) => {
        if (e.target === e.currentTarget && !saving) onCancel();
      }}
    >
      <form
        className="sa-dialog sa-edit-role-dialog"
        onSubmit={save}
        noValidate
        onKeyDown={(e) => {
          // Enter on the closed role list saves, like Enter in the Edit job title field.
          if (e.key === "Enter" && (e.target as HTMLElement).id === "sa-edit-role-select") {
            e.preventDefault();
            if (!saving) e.currentTarget.requestSubmit();
          }
        }}
      >
        <h2 id="sa-edit-role-heading">Edit role</h2>
        <p>
          Change the role of <strong>{member.name}</strong> in this business.
          {isSelf ? " This is your own role." : ""}
        </p>
        <div className="sa-field" style={{ marginBottom: 14 }}>
          <label className="sa-label" htmlFor="sa-edit-role-select">
            Role
          </label>
          <select
            ref={selectRef}
            id="sa-edit-role-select"
            className="sa-select"
            value={value}
            disabled={saving}
            aria-describedby="sa-edit-role-help"
            aria-invalid={error ? true : undefined}
            onChange={(e) => {
              setValue(e.target.value);
              setError("");
              setConfirmSelf(false);
            }}
          >
            {TEAM_ROLES.map((r) => (
              <option key={r} value={r}>
                {r}
                {r === member.role ? " (current)" : ""}
              </option>
            ))}
          </select>
          <RoleHelp role={value} id="sa-edit-role-help" />
        </div>

        {needs2FA && !error && (
          <div className="sa-notice sa-notice-warn" role="status" style={{ marginBottom: 14 }}>
            <span>
              {member.name} has not turned on 2FA yet, and {value} needs 2FA, so this change will be
              refused. Ask {member.name} to turn on 2FA first.{" "}
              <a href="/help/enable-2fa" target="_blank" rel="noopener noreferrer">
                How to turn on 2FA
                <span className="sr-only"> (opens in a new tab)</span>
              </a>
            </span>
          </div>
        )}

        {lastAdmin && !error && (
          <div className="sa-notice sa-notice-warn" role="status" style={{ marginBottom: 14 }}>
            <span>
              {isSelf ? "You are" : `${member.name} is`} the only active Admin. A business must always
              have at least one active Admin, so make someone else an Admin first.
            </span>
          </div>
        )}

        {selfLowering && !lastAdmin && !error && (
          <div
            className={`sa-notice ${confirmSelf ? "sa-notice-warn" : "sa-notice-info"}`}
            role={confirmSelf ? "alert" : "status"}
            style={{ marginBottom: 14 }}
          >
            <span>
              You are changing your own role from Admin to {value}. You will no longer be able to
              manage the team, roles, job titles, settings or API keys in this business.
            </span>
          </div>
        )}

        {error && (
          <div id="sa-edit-role-error" className="sa-notice sa-notice-error" role="alert" style={{ marginBottom: 14 }}>
            <span>{error}</span>
          </div>
        )}
        <div className="sa-dialog-actions">
          <button className="sa-btn sa-btn-secondary" type="button" disabled={saving} onClick={onCancel}>
            Cancel
          </button>
          <button
            ref={confirmRef}
            className="sa-btn sa-btn-primary"
            type="submit"
            disabled={saving}
            aria-busy={saving}
          >
            {saving ? "Saving…" : confirmSelf ? "Yes, change my role" : "Save role"}
          </button>
        </div>
      </form>
    </div>
  );
}

function MatcherAlerts({
  businessId,
  alerts,
  people,
  templates,
}: {
  businessId: string;
  alerts: TitleAlertInfo[];
  people: Member[];
  templates: Template[];
}) {
  const teamLink = `/app/b/${businessId}?tab=team`;
  const templatesLink = `/app/b/${businessId}?tab=templates`;
  const specimenLink = `/app/b/${businessId}?tab=specimen`;
  const nameOf = (a: TitleAlertInfo) =>
    a.templateName || templates.find((t) => t.id === a.templateId)?.name || "A template";
  const cases = alerts.map((a) => alertCase(a, people));
  const anySpecimenOff = cases.includes("specimen_off");
  const anyMissing = cases.some((c) => c !== "specimen_off");

  let heading = "Some templates need attention.";
  if (anySpecimenOff && !anyMissing) heading = "A Specimen needs to be turned on.";
  if (!anySpecimenOff && anyMissing) heading = "Some job titles need attention.";

  return (
    <section className="sa-card" aria-labelledby="sa-matcher-alerts-heading">
      <h3 id="sa-matcher-alerts-heading" className="sa-card-title">
        {heading}
      </h3>
      <p className="sa-card-sub">
        Clients can still sign. Only the business signature waits until these are fixed.
      </p>
      <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 12 }}>
        {alerts.map((a, i) => {
          const c = cases[i];
          const holders = alertHolders(a, people);
          const names = joinNames(holders.length > 0 ? holders.map((h) => h.name) : (a.holders || []).map((h) => h.name));
          const tmpl = nameOf(a);
          return (
            <li
              key={`${a.kind}-${a.templateId || ""}-${a.title}-${i}`}
              style={{
                border: "1px solid var(--signing-border)",
                borderRadius: 12,
                padding: "14px 16px",
                lineHeight: 1.6,
                color: "var(--signing-text-secondary)",
              }}
            >
              {c === "specimen_off" && (
                <>
                  <strong style={{ color: "var(--signing-text-primary)" }}>Specimen off.</strong>{" "}
                  {names} {holders.length > 1 ? "hold" : "holds"} the job title <strong>{a.title}</strong>, which
                  the template <strong>{tmpl}</strong> uses as its signing title, but{" "}
                  {holders.length > 1 ? "none of their Specimens are" : "their Specimen is"} off. An Admin can
                  open the{" "}
                  <Link className="sa-help-link" to={teamLink}>
                    Team tab
                  </Link>{" "}
                  and click <strong>Enable Specimen</strong> on {holders.length > 1 ? "one of their rows" : "their row"}.
                  If their 2FA is off, they turn it on first. Then they save their signature and initials in the{" "}
                  <Link className="sa-help-link" to={specimenLink}>
                    Specimen tab
                  </Link>
                  .
                </>
              )}
              {c === "no_holder" && (
                <>
                  <strong style={{ color: "var(--signing-text-primary)" }}>No one holds this title.</strong> The
                  template <strong>{tmpl}</strong> needs the signing title <strong>{a.title}</strong>, but no
                  active team member holds it. Open the{" "}
                  <Link className="sa-help-link" to={teamLink}>
                    Team tab
                  </Link>{" "}
                  and click <strong>Edit</strong> next to the right person's job title to give them this title, or change{" "}
                  <strong>Signing job title(s)</strong> on the template in the{" "}
                  <Link className="sa-help-link" to={templatesLink}>
                    Templates tab
                  </Link>
                  .
                </>
              )}
              {c === "viewer" && (
                <>
                  <strong style={{ color: "var(--signing-text-primary)" }}>No one can view by this title.</strong>{" "}
                  The template <strong>{tmpl}</strong> lets people with the job title <strong>{a.title}</strong>{" "}
                  view it, but no active team member holds that title. Change the job title of a member on the{" "}
                  <Link className="sa-help-link" to={teamLink}>
                    Team tab
                  </Link>{" "}
                  or change <strong>Viewable by job title(s)</strong> on the template in the{" "}
                  <Link className="sa-help-link" to={templatesLink}>
                    Templates tab
                  </Link>
                  .
                </>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
