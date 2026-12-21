import { useEffect, useState } from "react";
import { Link } from "react-router-dom";

export type SigningTheme = "light" | "dark";

export function useSigningTheme(): [SigningTheme, () => void] {
  const [theme, setTheme] = useState<SigningTheme>(() => {
    if (typeof document !== "undefined") {
      const attr = document.documentElement.getAttribute("data-theme");
      if (attr === "dark" || attr === "light") return attr;
    }
    return "light";
  });

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    try {
      localStorage.setItem("signing-toolkit-theme", theme);
    } catch {
      // ignore storage errors
    }
  }, [theme]);

  function toggle() {
    setTheme((prev) => (prev === "dark" ? "light" : "dark"));
  }

  return [theme, toggle];
}

export function BrandHeader({
  user,
  isHome = false,
}: {
  user?: { id: string; fullName?: string } | null;
  isHome?: boolean;
}) {
  const [theme, toggleTheme] = useSigningTheme();

  return (
    <header className="sh-header">
      <div className="sh-header-inner">
        <Link className="sh-brand" to="/">
          <img
            className="sh-brand-icon sh-logo-light"
            src="/toolkit/brand/signing-icon-navy.svg"
            alt=""
            width={34}
            height={34}
          />
          <img
            className="sh-brand-icon sh-logo-dark"
            src="/toolkit/brand/signing-icon-white.svg"
            alt=""
            width={34}
            height={34}
          />
          <span>
            signing<span className="sh-brand-tld">.co.za</span>
          </span>
        </Link>

        <nav className="sh-nav" aria-label="Primary">
          {isHome ? (
            <a href="#assembly">How it works</a>
          ) : (
            <Link to="/">Home</Link>
          )}
          <a href="/docs">API Docs</a>
          <a href="/whitepaper">Whitepaper</a>
          <a href="/toolkit/ui">UI Toolkit</a>
        </nav>

        <div className="sh-header-actions">
          <button
            type="button"
            className="sh-theme-btn"
            onClick={toggleTheme}
            aria-label={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
            title={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
          >
            <span aria-hidden="true">{theme === "dark" ? "☀" : "☾"}</span>
            <span className="sh-theme-label">{theme === "dark" ? "Light" : "Dark"}</span>
          </button>

          {user ? (
            <Link className="sh-btn sh-btn-seal" to="/app">
              Open Workspace
            </Link>
          ) : (
            <>
              <Link className="sh-btn sh-btn-outline" to="/login">
                Sign in
              </Link>
              <Link className="sh-btn sh-btn-primary" to="/signup">
                Get started
              </Link>
            </>
          )}
        </div>
      </div>
    </header>
  );
}
