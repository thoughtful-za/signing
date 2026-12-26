import { Link } from "react-router-dom";

export function BrandHeader({
  user,
  signedInHint = false,
  isHome = false,
}: {
  user?: { id: string; fullName?: string } | null;
  /** True when this browser was signed in at the last check, so "Dashboard" shows before the check answers. */
  signedInHint?: boolean;
  isHome?: boolean;
}) {
  const signedIn = Boolean(user) || signedInHint;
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
          <a href="/features">Features</a>
          <a href="/pricing">Pricing</a>
          <a href="/docs">API Reference</a>
          <a href="/whitepaper">Whitepaper</a>
          <a href="/toolkit/ui">UI Toolkit</a>
        </nav>

        <div className="sh-header-actions">
          {signedIn ? (
            <Link className="sh-btn sh-btn-seal" to="/app">
              Dashboard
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
