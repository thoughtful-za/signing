import { BusinessPublicIcon } from "./PublicHandleIcon";
import { ReactNode, useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { BrandFooter } from "./BrandFooter";
import { restoreHints } from "./Hint";
import { TwoFARequiredBanner } from "./TwoFARequiredBanner";
import { PageErrorBoundary } from "./PageErrorBoundary";
import { api, resetCSRF } from "../api";
import { Business, User } from "../types";
import "./AppShell.css";

function initialsOf(name?: string): string {
  if (!name) return "U";
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return "U";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}

export function AppShell({
  user,
  businesses,
  onLoggedOut,
  narrow = false,
  account = false,
  children,
}: {
  user: User | null;
  businesses: Business[];
  onLoggedOut?: () => void;
  narrow?: boolean;
  /** Security and Sessions: keep text and form fields at a comfortable width inside the shared container. */
  account?: boolean;
  children: ReactNode;
}) {
  const nav = useNavigate();
  const location = useLocation();
  const [bizOpen, setBizOpen] = useState(false);
  const [acctOpen, setAcctOpen] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const bizRef = useRef<HTMLDivElement>(null);
  const acctRef = useRef<HTMLDivElement>(null);

  const activeBizMatch = location.pathname.match(/^\/app\/b\/([^/]+)/);
  const activeBizId = activeBizMatch ? activeBizMatch[1] : null;
  const activeBiz = businesses.find((b) => b.id === activeBizId) || null;

  useEffect(() => {
    setBizOpen(false);
    setAcctOpen(false);
    setMobileOpen(false);
  }, [location.pathname]);

  useEffect(() => {
    function onDocClick(e: MouseEvent) {
      const target = e.target as Node;
      if (bizRef.current && !bizRef.current.contains(target)) setBizOpen(false);
      if (acctRef.current && !acctRef.current.contains(target)) setAcctOpen(false);
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") {
        setBizOpen(false);
        setAcctOpen(false);
        setMobileOpen(false);
      }
    }
    document.addEventListener("mousedown", onDocClick);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDocClick);
      document.removeEventListener("keydown", onKey);
    };
  }, []);

  async function logout() {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await api("/api/v1/auth/logout", { method: "POST", body: "{}" });
    } catch {
      // Clear local session state even if the server already expired it.
    } finally {
      resetCSRF();
      onLoggedOut?.();
      setLoggingOut(false);
      nav("/login");
    }
  }

  return (
    <div className="sa-shell" data-sg-auth={user ? "signed_in" : "signed_out"}>
      <div className="sa-backdrop" aria-hidden="true">
        <div className="sa-backdrop-studio" />
        <div className="sa-backdrop-linen" />
        <div className="sa-backdrop-guilloche" />
        <div className="sa-backdrop-vignette" />
      </div>

      <header className="sh-header">
        <div className="sh-header-inner">
          <Link className="sh-brand" data-sg-control="nav.dashboard" to={user ? "/app" : "/"}>
            <img
              className="sh-brand-icon sh-logo-light"
              src="/toolkit/brand/signing-icon-navy.svg"
              alt=""
              width={52}
              height={52}
            />
            <img
              className="sh-brand-icon sh-logo-dark"
              src="/toolkit/brand/signing-icon-white.svg"
              alt=""
              width={52}
              height={52}
            />
            <span>
              Signing<span className="sh-brand-tld">.co.za</span>
            </span>
          </Link>

          {user ? (
            <>
              <nav className="sh-nav sa-desktop-nav" aria-label="Workspace navigation">
                <Link
                  className={`sa-nav-link ${location.pathname === "/app" ? "is-active" : ""}`}
                  to="/app"
                >
                  Dashboard
                </Link>
                <Link
                  className={`sa-nav-link ${location.pathname.startsWith("/app/signed") ? "is-active" : ""}`}
                  to="/app/signed"
                >
                  Signed documents
                </Link>

                <div className="sa-dropdown-wrap" ref={bizRef}>
                  <button
                    className="sa-menu-btn"
                    type="button"
                    aria-expanded={bizOpen}
                    aria-haspopup="menu"
                    onClick={() => {
                      setBizOpen((v) => !v);
                      setAcctOpen(false);
                    }}
                  >
                    <span className="sa-menu-btn-label">
                      {activeBiz ? activeBiz.name : "Businesses"}
                    </span>
                    <BusinessPublicIcon business={activeBiz} />
                    <span aria-hidden="true">▾</span>
                  </button>
                  {bizOpen && (
                    <div className="sa-dropdown sa-dropdown-left" role="menu">
                      {businesses.length > 0 ? (
                        businesses.map((b) => (
                          <Link
                            key={b.id}
                            role="menuitem"
                            className="sa-dropdown-item"
                            to={`/app/b/${b.id}`}
                          >
                            <span>{b.name}<BusinessPublicIcon business={b} /></span>
                            {b.id === activeBizId && <span aria-hidden="true">✓</span>}
                          </Link>
                        ))
                      ) : (
                        <div className="sa-dropdown-head">
                          <p className="sa-dropdown-email">No businesses yet</p>
                        </div>
                      )}
                      <div className="sa-dropdown-sep" />
                      <Link role="menuitem" className="sa-dropdown-item" data-sg-control="nav.new_business" to="/app/businesses/new">
                        <span>+ Create a business</span>
                      </Link>
                    </div>
                  )}
                </div>

                <Link
                  className={`sa-nav-link ${location.pathname === "/app/security" ? "is-active" : ""}`}
                  to="/app/security"
                >
                  Security
                </Link>
                <Link
                  className={`sa-nav-link ${location.pathname === "/app/sessions" ? "is-active" : ""}`}
                  to="/app/sessions"
                >
                  Sessions
                </Link>
              </nav>

              <div className="sh-header-actions sa-desktop-actions">
                <div className="sa-dropdown-wrap" ref={acctRef}>
                  <button
                    className="sa-menu-btn"
                    type="button"
                    aria-expanded={acctOpen}
                    aria-haspopup="menu"
                    onClick={() => {
                      setAcctOpen((v) => !v);
                      setBizOpen(false);
                    }}
                  >
                    <span className="sa-avatar" aria-hidden="true">
                      {initialsOf(user.fullName)}
                    </span>
                    <span className="sa-menu-btn-label">{user.fullName || user.email}</span>
                    <span aria-hidden="true">▾</span>
                  </button>
                  {acctOpen && (
                    <div className="sa-dropdown" role="menu">
                      <div className="sa-dropdown-head">
                        <p className="sa-dropdown-name">{user.fullName || "Account"}</p>
                        <p className="sa-dropdown-email">{user.email}</p>
                      </div>
                      <Link role="menuitem" className="sa-dropdown-item" data-sg-control="nav.profile" to="/app/profile">
                        <span>Profile</span>
                      </Link>
                      <Link role="menuitem" className="sa-dropdown-item" data-sg-control="nav.security" to="/app/security">
                        <span>Security &amp; 2FA</span>
                        <span>{user.totpEnabled ? "On" : "Off"}</span>
                      </Link>
                      <Link role="menuitem" className="sa-dropdown-item" data-sg-control="nav.sessions" to="/app/sessions">
                        <span>Active sessions</span>
                      </Link>
                      <button
                        role="menuitem"
                        className="sa-dropdown-item"
                        type="button"
                        onClick={() => {
                          setAcctOpen(false);
                          restoreHints();
                        }}
                      >
                        <span>Show hints again</span>
                      </button>
                      <div className="sa-dropdown-sep" />
                      <button
                        role="menuitem"
                        className="sa-dropdown-item is-danger"
                        type="button"
                        disabled={loggingOut}
                        onClick={logout}
                      >
                        <span>{loggingOut ? "Logging out…" : "Log out"}</span>
                      </button>
                    </div>
                  )}
                </div>
              </div>

              <button
                className="sa-mobile-toggle"
                type="button"
                aria-label={mobileOpen ? "Close menu" : "Open menu"}
                aria-expanded={mobileOpen}
                onClick={() => setMobileOpen((v) => !v)}
              >
                {mobileOpen ? "✕" : "☰"}
              </button>
            </>
          ) : (
            <div className="sh-header-actions">
              <Link className="sh-btn sh-btn-outline" data-sg-control="nav.login" to="/login">
                Sign in
              </Link>
              <Link className="sh-btn sh-btn-primary" data-sg-control="nav.signup" to="/signup">
                Get started
              </Link>
            </div>
          )}
        </div>

        {user && (
          <div className={`sa-mobile-drawer ${mobileOpen ? "is-open" : ""}`}>
            <nav className="sa-mobile-nav" aria-label="Mobile workspace navigation">
              <Link
                className={`sa-nav-link ${location.pathname === "/app" ? "is-active" : ""}`}
                to="/app"
              >
                Dashboard
              </Link>
              <Link
                className={`sa-nav-link ${location.pathname.startsWith("/app/signed") ? "is-active" : ""}`}
                to="/app/signed"
              >
                Signed documents
              </Link>
              <Link
                className={`sa-nav-link ${location.pathname === "/app/profile" ? "is-active" : ""}`}
                to="/app/profile"
              >
                Profile
              </Link>
              <Link
                className={`sa-nav-link ${location.pathname === "/app/security" ? "is-active" : ""}`}
                to="/app/security"
              >
                Security &amp; 2FA ({user.totpEnabled ? "On" : "Off"})
              </Link>
              <Link
                className={`sa-nav-link ${location.pathname === "/app/sessions" ? "is-active" : ""}`}
                to="/app/sessions"
              >
                Sessions
              </Link>

              <p className="sa-mobile-section-label">Businesses</p>
              {businesses.map((b) => (
                <Link
                  key={b.id}
                  className={`sa-nav-link ${b.id === activeBizId ? "is-active" : ""}`}
                  to={`/app/b/${b.id}`}
                >
                  <span>{b.name}<BusinessPublicIcon business={b} /></span>
                </Link>
              ))}
              <Link className="sa-nav-link" to="/app/businesses/new">
                + Create a business
              </Link>

              <div className="sa-dropdown-sep" />
              <button
                className="sa-dropdown-item is-danger"
                type="button"
                disabled={loggingOut}
                onClick={logout}
              >
                {loggingOut ? "Logging out…" : "Log out"}
              </button>
            </nav>
          </div>
        )}
      </header>

      <main id="content" className={`sa-main ${narrow ? "sa-main-narrow" : ""}${account ? " sa-main-account" : ""}`} tabIndex={-1}>
        {user && <TwoFARequiredBanner />}
        <PageErrorBoundary resetKey={location.pathname + location.search}>{children}</PageErrorBoundary>
      </main>

      <BrandFooter />
    </div>
  );
}
