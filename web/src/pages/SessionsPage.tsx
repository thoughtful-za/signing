import { Link } from "react-router-dom";
import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, resetCSRF } from "../api";
import { ConfirmDialog, EmptyState, GuideBanner } from "../components/AppUI";
import { SessionInfo } from "../types";

function formatDateTime(iso: string): string {
  if (!iso) return "Unknown";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  try {
    return new Intl.DateTimeFormat("en-ZA", {
      dateStyle: "medium",
      timeStyle: "short",
    }).format(d);
  } catch {
    return iso;
  }
}

export function SessionsPage({ onLoggedOut }: { onLoggedOut?: () => void }) {
  const nav = useNavigate();
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);
  const [confirmAllOpen, setConfirmAllOpen] = useState(false);
  const [loggingOutAll, setLoggingOutAll] = useState(false);

  async function reload() {
    setError("");
    setLoading(true);
    try {
      const r = await api<{ sessions: SessionInfo[] }>("/api/v1/auth/sessions");
      setSessions(r.sessions || []);
    } catch (err) {
      setError((err as Error).message || "Could not load your active sessions.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    reload();
  }, []);

  async function revokeSession(id: string) {
    if (busyId) return;
    setBusyId(id);
    setError("");
    try {
      await api(`/api/v1/auth/sessions/${id}`, { method: "DELETE" });
      setSessions((prev) => prev.filter((s) => s.id !== id));
    } catch (err) {
      setError((err as Error).message || "Could not log out that device. Try again.");
    } finally {
      setBusyId(null);
    }
  }

  async function logoutAll() {
    if (loggingOutAll) return;
    setLoggingOutAll(true);
    setError("");
    try {
      await api("/api/v1/auth/logout-all", { method: "POST", body: "{}" });
      resetCSRF();
      onLoggedOut?.();
      nav("/login");
    } catch (err) {
      setConfirmAllOpen(false);
      setError((err as Error).message || "Could not log out all devices. Try again.");
    } finally {
      setLoggingOutAll(false);
    }
  }

  return (
    <>
      <GuideBanner
        title="Active sessions"
        description="See every browser and device currently signed in to your Signing.co.za account. If you see a device you do not recognise, log it out right away."
        role="watchdog-sitting"
        actions={
          sessions.length > 0 ? (
            <button
              className="sa-btn sa-btn-danger"
              type="button"
              data-sg-control="sess.revoke_all" data-sg-serious="true" onClick={() => setConfirmAllOpen(true)}
            >
              Log out all devices
            </button>
          ) : undefined
        }
      />

      {error && (
        <div className="sa-notice sa-notice-error" role="alert">
          <span>{error}</span>
        </div>
      )}

      <div className="sg-m3-supporting-pane">
      <section className="sa-card" data-sg-control="sess.list">
        <div className="sa-between" style={{ marginBottom: 14 }}>
          <div>
            <h2 className="sa-card-title" style={{ marginBottom: 4 }}>
              Signed-in devices
            </h2>
            <p className="sa-card-sub" style={{ marginBottom: 0 }}>
              Logging out a single device ends only that session. Logging out all devices will also
              sign you out here.
            </p>
          </div>
          <button
            className="sa-btn sa-btn-secondary sa-btn-sm"
            type="button"
            disabled={loading}
            onClick={reload}
          >
            {loading ? "Refreshing…" : "Refresh"}
          </button>
        </div>

        {loading ? (
          <p className="sa-card-sub" aria-live="polite">
            Loading active sessions…
          </p>
        ) : sessions.length === 0 ? (
          <EmptyState
            role="watchdog-sitting"
            title="No active sessions found"
            description="Refresh this page if you expected to see your current browser listed here."
            action={
              <button className="sa-btn sa-btn-secondary" type="button" onClick={reload}>
                Refresh list
              </button>
            }
          />
        ) : (
          <div className="sa-table-wrap">
            <table className="sa-table">
              <thead>
                <tr>
                  <th>Device</th>
                  <th>Last active</th>
                  <th style={{ textAlign: "right" }}>Action</th>
                </tr>
              </thead>
              <tbody>
                {sessions.map((s) => (
                  <tr key={s.id}>
                    <td>
                      <strong>{s.deviceLabel || "Web browser"}</strong>
                    </td>
                    <td>{formatDateTime(s.lastActive)}</td>
                    <td style={{ textAlign: "right" }}>
                      <button
                        className="sa-btn sa-btn-ghost sa-btn-sm"
                        type="button"
                        disabled={busyId === s.id}
                        aria-busy={busyId === s.id}
                        onClick={() => revokeSession(s.id)}
                      >
                        {busyId === s.id ? "Logging out…" : "Log out this device"}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <aside className="sa-card sg-m3-pane-sticky" aria-label="Session security tips">
        <h2 className="sa-card-title">Keep your account safe</h2>
        <p className="sa-card-sub">
          If you signed in on a shared computer or see a browser you do not recognise, log it out right away and change your password.
        </p>
        <div className="sa-row">
          <Link className="sa-btn sa-btn-secondary sa-btn-sm" to="/app/security">Security and 2FA</Link>
          <Link className="sa-btn sa-btn-ghost sa-btn-sm" to="/app/profile">Profile</Link>
        </div>
      </aside>
      </div>

      <ConfirmDialog
        open={confirmAllOpen}
        title="Log out all devices?"
        description="Every phone, tablet, and computer signed in to your account will be signed out immediately, including this browser. You will need to sign in again."
        confirmLabel="Log out everywhere"
        busy={loggingOutAll}
        onConfirm={logoutAll}
        onCancel={() => setConfirmAllOpen(false)}
      />
    </>
  );
}
