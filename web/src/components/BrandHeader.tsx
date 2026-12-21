import { Link } from "react-router-dom";

export function BrandHeader({
  user,
  isHome = false,
}: {
  user?: { id: string; fullName?: string } | null;
  isHome?: boolean;
}) {
  return (
    <header className="sh-header">
      <div className="sh-header-inner">
        <Link className="sh-brand" to="/">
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
