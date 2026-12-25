import { FormEvent, useEffect, useRef, useState } from "react";
import { api } from "../api";
import { ConfirmDialog, EmptyState, StatusBadge } from "../components/AppUI";
import { focusSoon } from "../formFocus";
import { StructureGuideCard } from "./CreateBusinessPage";
import { Link } from "react-router-dom";
import { asList, normalizeMatcherView } from "../lists";
import { Business, Member, Pack, ROLE_DESCRIPTIONS, SpecimenVersion, Template } from "../types";

export function TeamPanel({ businessId }: { businessId: string }) {
  const [members, setMembers] = useState<Member[]>([]);
  const [loading, setLoading] = useState(true);
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [title, setTitle] = useState("");
  const [role, setRole] = useState("Clerk");
  const [inviting, setInviting] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [pauseTarget, setPauseTarget] = useState<Member | null>(null);
  const [busyMemberId, setBusyMemberId] = useState<string | null>(null);
  const emailRef = useRef<HTMLInputElement>(null);

  async function reload() {
    const r = await api<{ members: Member[] }>(`/api/v1/businesses/${businessId}/members`);
    setMembers(asList(r.members));
  }

  useEffect(() => {
    setLoading(true);
    reload()
      .catch((e) => setError((e as Error).message || "Could not load team members."))
      .finally(() => setLoading(false));
  }, [businessId]);

  async function invite(e: FormEvent) {
    e.preventDefault();
    if (inviting) return;
    setError("");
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
      setError((err as Error).message || "Could not send invitation.");
    } finally {
      setInviting(false);
    }
  }

  async function confirmPause() {
    if (!pauseTarget) return;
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
                id="inv-name"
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
                id="inv-email"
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
                id="inv-title"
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
                id="inv-role"
                className="sa-select"
                value={role}
                onChange={(e) => setRole(e.target.value)}
              >
                <option value="Admin">Admin</option>
                <option value="Manager">Manager</option>
                <option value="Filer">Filer</option>
                <option value="Clerk">Clerk</option>
              </select>
              <span className="sa-hint sa-hint-below">{ROLE_DESCRIPTIONS[role]}</span>
            </div>
          </div>

          <button
            className="sa-btn sa-btn-primary"
            type="submit"
            disabled={inviting}
            aria-busy={inviting}
          >
            {inviting ? "Sending invite…" : "Invite member"}
          </button>
        </form>

        {notice && (
          <div className="sa-notice sa-notice-ok" role="status" style={{ marginTop: 14 }}>
            <span>{notice}</span>
          </div>
        )}
        {error && (
          <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
            <span>{error}</span>
          </div>
        )}
      </section>

      <section className="sa-card">
        <h2 className="sa-card-title">Current team</h2>
        {loading ? (
          <p className="sa-card-sub">Loading team members…</p>
        ) : members.length === 0 ? (
          <EmptyState
            role="concierge-resting"
            title="Only you so far"
            description="Use the invitation form above to add colleagues to this business."
          />
        ) : (
          <div className="sa-table-wrap">
            <table className="sa-table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Job title</th>
                  <th>Role</th>
                  <th>Status</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {members.map((m) => (
                  <tr key={m.userId}>
                    <td>
                      <strong>{m.name}</strong>
                    </td>
                    <td>{m.title}</td>
                    <td>{m.role}</td>
                    <td>
                      <StatusBadge tone={m.status === "active" ? "active" : "paused"}>
                        {m.status}
                      </StatusBadge>
                    </td>
                    <td>
                      <div className="sa-row">
                        <button
                          className="sa-btn sa-btn-ghost sa-btn-sm"
                          type="button"
                          disabled={busyMemberId === m.userId}
                          onClick={() => setPauseTarget(m)}
                        >
                          Pause
                        </button>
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

export function SpecimenPanel({ businessId }: { businessId: string }) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [history, setHistory] = useState<SpecimenVersion[]>([]);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  async function reload() {
    const r = await api<{ versions: SpecimenVersion[] }>(
      `/api/v1/businesses/${businessId}/specimen/history`,
    );
    setHistory(asList(r.versions));
  }

  useEffect(() => {
    reload().catch((e) => setError((e as Error).message || "Could not load Specimen history."));
  }, [businessId]);

  function clearPad() {
    const c = canvasRef.current;
    if (!c) return;
    const ctx = c.getContext("2d");
    if (ctx) ctx.clearRect(0, 0, c.width, c.height);
  }

  function startDraw(e: React.PointerEvent<HTMLCanvasElement>) {
    const c = canvasRef.current;
    if (!c) return;
    const ctx = c.getContext("2d");
    if (!ctx) return;
    const rect = c.getBoundingClientRect();
    const scaleX = c.width / rect.width;
    const scaleY = c.height / rect.height;
    ctx.strokeStyle = "#112034";
    ctx.lineWidth = 2.4;
    ctx.lineCap = "round";
    ctx.beginPath();
    ctx.moveTo((e.clientX - rect.left) * scaleX, (e.clientY - rect.top) * scaleY);
    const move = (ev: PointerEvent) => {
      ctx.lineTo((ev.clientX - rect.left) * scaleX, (ev.clientY - rect.top) * scaleY);
      ctx.stroke();
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  async function save(method: "draw" | "upload", png?: string) {
    if (saving) return;
    const data = png || canvasRef.current?.toDataURL("image/png") || "";
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await api(`/api/v1/businesses/${businessId}/specimen`, {
        method: "POST",
        body: JSON.stringify({ method, signaturePng: data, initialsPng: data }),
      });
      setNotice("Specimen saved.");
      await reload();
    } catch (err) {
      setError((err as Error).message || "Could not save Specimen.");
    } finally {
      setSaving(false);
    }
  }

  async function onUpload(file: File) {
    const img = new Image();
    img.src = URL.createObjectURL(file);
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width;
    c.height = img.height;
    const ctx = c.getContext("2d")!;
    ctx.drawImage(img, 0, 0);
    const pixels = ctx.getImageData(0, 0, c.width, c.height);
    for (let i = 0; i < pixels.data.length; i += 4) {
      if (pixels.data[i] > 240 && pixels.data[i + 1] > 240 && pixels.data[i + 2] > 240) {
        pixels.data[i + 3] = 0;
      }
    }
    ctx.putImageData(pixels, 0, 0);
    await save("upload", c.toDataURL("image/png"));
  }

  return (
    <section className="sa-card">
      <h2 className="sa-card-title">Company Specimen</h2>
      <p className="sa-card-sub">
        A Specimen is your real handwritten signature saved for this business. When Company Auto-Sign
        is on, Signing.co.za places your Specimen on completed agreements. Draw below on the white
        pad or upload a clean signature image. Typed cursive fonts are not used for a Specimen.
      </p>

      <canvas
        ref={canvasRef}
        className="sa-canvas-pad"
        width={680}
        height={170}
        aria-label="Signature drawing pad"
        onPointerDown={startDraw}
      />

      <div className="sa-row" style={{ marginTop: 14 }}>
        <button
          className="sa-btn sa-btn-primary"
          type="button"
          disabled={saving}
          aria-busy={saving}
          onClick={() => save("draw")}
        >
          {saving ? "Saving…" : "Save drawn Specimen"}
        </button>
        <button className="sa-btn sa-btn-ghost" type="button" onClick={clearPad}>
          Clear pad
        </button>
        <label className="sa-btn sa-btn-secondary" style={{ cursor: "pointer" }}>
          Upload signature image
          <input
            type="file"
            accept="image/png,image/jpeg"
            hidden
            onChange={(e) => e.target.files?.[0] && onUpload(e.target.files[0])}
          />
        </label>
      </div>

      {notice && (
        <div className="sa-notice sa-notice-ok" role="status" style={{ marginTop: 14 }}>
          <span>{notice}</span>
        </div>
      )}
      {error && (
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
          <span>{error}</span>
        </div>
      )}

      <h3 className="sa-card-title" style={{ fontSize: 16, marginTop: 24 }}>
        Version history
      </h3>
      {history.length === 0 ? (
        <p className="sa-card-sub">No Specimen versions saved yet.</p>
      ) : (
        <div className="sa-table-wrap">
          <table className="sa-table">
            <thead>
              <tr>
                <th>Version</th>
                <th>Action</th>
                <th>Updated by</th>
                <th>When</th>
                <th style={{ textAlign: "right" }}>Restore</th>
              </tr>
            </thead>
            <tbody>
              {history.map((v, i) => (
                <tr key={i}>
                  <td>v{v.version}</td>
                  <td>{v.action}</td>
                  <td>{v.actorName}</td>
                  <td>{v.createdAt}</td>
                  <td style={{ textAlign: "right" }}>
                    <button
                      className="sa-btn sa-btn-ghost sa-btn-sm"
                      type="button"
                      onClick={() =>
                        api(`/api/v1/businesses/${businessId}/specimen/swap`, {
                          method: "POST",
                          body: JSON.stringify({ version: v.version }),
                        })
                          .then(() => {
                            setNotice(`Swapped back to version v${v.version}.`);
                            return reload();
                          })
                          .catch((e) => setError((e as Error).message))
                      }
                    >
                      Swap back
                    </button>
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

type MatcherView = {
  people: Member[];
  templates: Template[];
  alerts: { title: string; kind: string }[];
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
        if (!cancelled) setView(normalizeMatcherView<Member, { title: string; kind: string }>(r));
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
      <section className="sa-card">
        <h2 className="sa-card-title">Title Matcher</h2>
        <p className="sa-card-sub" style={{ marginBottom: 0 }}>
          Title Matcher compares the job titles of your team with the titles listed on each
          template. If a template needs a title that nobody on your team holds, it tells you here,
          so no document gets stuck waiting for a signature.
        </p>
      </section>

      {view.alerts.length > 0 && (
        <div className="sa-notice sa-notice-warn" role="alert">
          <span>
            <strong>Title mismatches need attention.</strong> One or more templates require a job
            title that no active team member holds. Update the template or assign the title to a
            member.
          </span>
        </div>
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

export function SettingsPanel({ business }: { business: Business }) {
  const [require2fa, setRequire2fa] = useState(business.require2faAll);
  const [expiry, setExpiry] = useState(business.defaultExpiryDays);
  const [retention, setRetention] = useState(business.retentionMonths);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState("");
  const [error, setError] = useState("");

  async function save(e: FormEvent) {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setMsg("");
    setError("");
    try {
      await api(`/api/v1/businesses/${business.id}`, {
        method: "PATCH",
        body: JSON.stringify({
          ...business,
          require2faAll: require2fa,
          defaultExpiryDays: expiry,
          retentionMonths: retention,
        }),
      });
      setMsg("Business settings saved.");
    } catch (err) {
      setError((err as Error).message || "Could not save settings.");
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="sa-grid-main-aside">
      <section className="sa-card">
        <h2 className="sa-card-title">Business settings</h2>
        <p className="sa-card-sub">
          Set security defaults and document retention rules for {business.name}.
        </p>

        <form onSubmit={save}>
          <label className="sa-checkbox-row">
            <input
              type="checkbox"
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
              Default signing-link expiry (days)
            </label>
            <span className="sa-hint">
              How long a signing link stays open before expiring (1 to 90 days, default 30).
            </span>
            <input
              id="biz-exp"
              className="sa-input"
              type="number"
              min={1}
              max={90}
              value={expiry}
              onChange={(e) => setExpiry(Number(e.target.value))}
            />
          </div>

          <div className="sa-field">
            <label className="sa-label" htmlFor="ret">
              Deleted-document retention (months)
            </label>
            <span className="sa-hint">
              How many months soft-deleted packages stay recoverable in Trash (default 12).
            </span>
            <input
              id="ret"
              className="sa-input"
              type="number"
              min={1}
              value={retention}
              onChange={(e) => setRetention(Number(e.target.value))}
            />
          </div>

          {msg && (
            <div className="sa-notice sa-notice-ok" role="status">
              <span>{msg}</span>
            </div>
          )}
          {error && (
            <div className="sa-notice sa-notice-error" role="alert">
              <span>{error}</span>
            </div>
          )}

          <button
            className="sa-btn sa-btn-primary"
            type="submit"
            disabled={saving}
            aria-busy={saving}
          >
            {saving ? "Saving…" : "Save settings"}
          </button>
        </form>
      </section>

      <StructureGuideCard />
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

  async function create(e: FormEvent) {
    e.preventDefault();
    if (creating) return;
    setCreating(true);
    setError("");
    try {
      const r = await api<{ secret: string }>(`/api/v1/businesses/${businessId}/apikeys`, {
        method: "POST",
        body: JSON.stringify({ name: name.trim() || "Integration", role }),
      });
      setSecret(r.secret);
    } catch (err) {
      setError((err as Error).message || "Could not create API key.");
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
              id="key-name"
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
            >
              <option value="Clerk">Clerk</option>
              <option value="Filer">Filer</option>
              <option value="Manager">Manager</option>
              <option value="Admin">Admin</option>
            </select>
          </div>
        </div>
        <button
          className="sa-btn sa-btn-primary"
          type="submit"
          disabled={creating}
          aria-busy={creating}
        >
          {creating ? "Creating key…" : "Create API key"}
        </button>
      </form>

      {error && (
        <div className="sa-notice sa-notice-error" role="alert" style={{ marginTop: 14 }}>
          <span>{error}</span>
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
    </section>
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
    <section className="sa-card">
      <h2 className="sa-card-title">Trash</h2>
      <p className="sa-card-sub">
        Soft-deleted packages stay here for your business retention window and can be restored at
        any time.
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
                    <button
                      className="sa-btn sa-btn-secondary sa-btn-sm"
                      type="button"
                      disabled={restoringId === p.id}
                      aria-busy={restoringId === p.id}
                      onClick={() => restore(p.id)}
                    >
                      {restoringId === p.id ? "Restoring…" : "Restore"}
                    </button>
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
