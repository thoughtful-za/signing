import { Link } from "react-router-dom";
import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, resetCSRF } from "../api";
import { ConfirmDialog, EmptyState, GuideBanner } from "../components/AppUI";
import { SessionInfo } from "../types";
import "./SessionsPage.css";
import Hint from "../components/Hint";

type DeviceKind = "computer" | "mobile" | "tablet" | "app" | "unknown";

type GroupSignIn = {
  id: string;
  createdAt: string;
  lastActive: string;
  current: boolean;
};

type SessionGroup = {
  key: string;
  deviceName: string;
  deviceKind: DeviceKind;
  deviceKindLabel: string;
  current: boolean;
  lastActive: string;
  signInCount: number;
  matchedBy: "device" | "browser" | "single";
  signIns: GroupSignIn[];
};

type SessionsResponse = {
  sessions: SessionInfo[];
  groups?: SessionGroup[];
};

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

function kindLabel(kind: DeviceKind): string {
  switch (kind) {
    case "computer":
      return "Computer browser";
    case "mobile":
      return "Mobile browser";
    case "tablet":
      return "Tablet browser";
    case "app":
      return "App";
    default:
      return "Browser";
  }
}

function DeviceIcon({ kind }: { kind: DeviceKind }) {
  const common = {
    width: 22,
    height: 22,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.8,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true,
    focusable: false,
  };
  if (kind === "mobile") {
    return (
      <svg {...common}>
        <rect x="7" y="2.5" width="10" height="19" rx="2" />
        <path d="M11 18.5h2" />
      </svg>
    );
  }
  if (kind === "tablet") {
    return (
      <svg {...common}>
        <rect x="4.5" y="2.5" width="15" height="19" rx="2" />
        <path d="M11 18.5h2" />
      </svg>
    );
  }
  if (kind === "app") {
    return (
      <svg {...common}>
        <rect x="4" y="4" width="7" height="7" rx="1.5" />
        <rect x="13" y="4" width="7" height="7" rx="1.5" />
        <rect x="4" y="13" width="7" height="7" rx="1.5" />
        <rect x="13" y="13" width="7" height="7" rx="1.5" />
      </svg>
    );
  }
  return (
    <svg {...common}>
      <rect x="3" y="4" width="18" height="12" rx="1.5" />
      <path d="M8 20h8M12 16v4" />
    </svg>
  );
}

// Older servers do not send groups. Show each session as its own row then.
function fallbackGroups(sessions: SessionInfo[]): SessionGroup[] {
  return sessions.map((s) => ({
    key: s.id,
    deviceName: s.deviceName || s.deviceLabel || "Web browser",
    deviceKind: s.deviceKind || "unknown",
    deviceKindLabel: kindLabel(s.deviceKind || "unknown"),
    current: !!s.current,
    lastActive: s.lastActive,
    signInCount: 1,
    matchedBy: "single",
    signIns: [{ id: s.id, createdAt: "", lastActive: s.lastActive, current: !!s.current }],
  }));
}

export function SessionsPage({ onLoggedOut }: { onLoggedOut?: () => void }) {
  const nav = useNavigate();
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [serverGroups, setServerGroups] = useState<SessionGroup[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [confirmAllOpen, setConfirmAllOpen] = useState(false);
  const [loggingOutAll, setLoggingOutAll] = useState(false);
  const [status, setStatus] = useState("");

  const groups = useMemo(() => {
    const list = serverGroups ?? fallbackGroups(sessions);
    return [...list].sort((a, b) => new Date(b.lastActive).getTime() - new Date(a.lastActive).getTime());
  }, [serverGroups, sessions]);

  async function reload() {
    setError("");
    setLoading(true);
    try {
      const r = await api<SessionsResponse>("/api/v1/auth/sessions");
      setSessions(r.sessions || []);
      setServerGroups(Array.isArray(r.groups) ? r.groups : null);
    } catch (err) {
      setError((err as Error).message || "Could not load your signed-in devices.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    reload();
  }, []);

  async function logoutGroup(g: SessionGroup) {
    if (busyKey) return;
    setBusyKey(g.key);
    setError("");
    setStatus("");
    try {
      // End the other sign-ins first, and this browser last, so the request that
      // ends this browser does not cut off the rest.
      const ids = [...g.signIns].sort((a, b) => Number(a.current) - Number(b.current)).map((s) => s.id);
      for (const id of ids) {
        await api(`/api/v1/auth/sessions/${id}`, { method: "DELETE" });
      }
      if (g.current) {
        resetCSRF();
        onLoggedOut?.();
        nav("/login");
        return;
      }
      const gone = new Set(ids);
      setSessions((prev) => prev.filter((s) => !gone.has(s.id)));
      setServerGroups((prev) => (prev ? prev.filter((x) => x.key !== g.key) : prev));
      setStatus(`Logged out ${g.deviceName}.`);
    } catch (err) {
      setError((err as Error).message || "Could not log out that device. Try again.");
      await reload();
    } finally {
      setBusyKey(null);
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

  const anyGrouped = groups.some((g) => g.signInCount > 1);

  return (
    <>
      <GuideBanner
        title="Active sessions"
        description="See every browser and device currently signed in to your Signing.co.za account. If you see a device you do not recognise, log it out right away."
        role="watchdog-sitting"
        actions={
          groups.length > 0 ? (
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
            <Hint as="p" fixed="pages-sessionspage-e12b267" className="sa-card-sub" style={{ marginBottom: 0 }}>
              Sign-ins from the same browser are shown together as one device. Logging out a device
              ends every sign-in on it. Logging out all devices will also sign you out here.
            </Hint>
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

        <p className="sr-only" role="status" aria-live="polite">{status}</p>

        {loading ? (
          <p className="sa-card-sub" aria-live="polite">
            Loading signed-in devices…
          </p>
        ) : groups.length === 0 ? (
          <EmptyState
            role="watchdog-sitting"
            title="No signed-in devices found"
            description="Refresh this page if you expected to see your current browser listed here."
            action={
              <button className="sa-btn sa-btn-secondary" type="button" onClick={reload}>
                Refresh list
              </button>
            }
          />
        ) : (
          <ul className="sess-groups">
            {groups.map((g) => {
              const label = g.deviceKindLabel || kindLabel(g.deviceKind);
              const busy = busyKey === g.key;
              return (
                <li key={g.key} className={"sess-group" + (g.current ? " is-current" : "")}>
                  <span className="sess-icon" title={label}>
                    <DeviceIcon kind={g.deviceKind} />
                  </span>
                  <div className="sess-main">
                    <div className="sess-name">
                      <strong>{g.deviceName}</strong>
                      {g.current && <span className="sess-badge">This device</span>}
                    </div>
                    <div className="sess-meta">
                      <span>{label}</span>
                      <span aria-hidden="true"> · </span>
                      <span>Last active {formatDateTime(g.lastActive)}</span>
                    </div>
                    {g.signInCount > 1 && (
                      <details className="sess-details">
                        <summary>
                          {g.signInCount} sign-ins
                          {g.matchedBy === "browser" ? ", likely the same device" : ""}
                        </summary>
                        <ul>
                          {g.signIns.map((s) => (
                            <li key={s.id}>
                              Signed in {formatDateTime(s.createdAt)}, last active {formatDateTime(s.lastActive)}
                              {s.current ? " (this browser)" : ""}
                            </li>
                          ))}
                        </ul>
                      </details>
                    )}
                  </div>
                  <button
                    className="sa-btn sa-btn-ghost sa-btn-sm sess-logout"
                    type="button"
                    disabled={busy || busyKey !== null}
                    aria-busy={busy}
                    aria-label={`Log out ${g.deviceName}${g.current ? " (this device)" : ""}`}
                    onClick={() => logoutGroup(g)}
                  >
                    {busy ? "Logging out…" : "Log out"}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        {anyGrouped && (
          <Hint as="p" fixed="pages-sessionspage-d18d157" className="sa-card-sub sess-foot">
            Older sign-ins do not say which browser they came from, so sign-ins with the same system
            and network are grouped as likely the same device. Open the sign-in count to see each one.
          </Hint>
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
