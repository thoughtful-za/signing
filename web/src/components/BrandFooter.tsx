import "./BrandFooter.css";

/**
 * Shared signing.co.za site footer (3-column grid + fine-print bar),
 * modeled on the chingching.club/whitepaper footer. Keep wording in sync
 * with /docs, /toolkit/ui and /whitepaper.
 */
export function BrandFooter() {
  return (
    <footer className="sf-footer">
      <div className="sf-footer-inner">
        <div className="sf-footer-grid">
          <div className="sf-footer-brand">
            <a className="sf-footer-logo" href="/">signing.co.za</a>
            <p>
              Free, open-source digital signing and tamper-evident PDF sealing for South African
              businesses.
            </p>
            <p>
              signing.co.za is built for complete transparency, simplicity, and trust — every line of
              code is open source under the MIT License, with zero lock-in.
            </p>
            <p>
              <a className="sf-footer-mail" href="mailto:sterling@thoughtful.co.za">
                sterling@thoughtful.co.za
              </a>
            </p>
          </div>
          <nav className="sf-footer-col" aria-label="Platform">
            <h2>Platform</h2>
            <ul>
              <li><a href="/">Home</a></li>
              <li><a href="/login">Sign in</a></li>
              <li><a href="/signup">Create account</a></li>
              <li><a href="/docs">API Docs</a></li>
              <li><a href="/toolkit/ui">UI Toolkit</a></li>
            </ul>
          </nav>
          <nav className="sf-footer-col" aria-label="Resources">
            <h2>Resources</h2>
            <ul>
              <li><a href="/whitepaper">Whitepaper</a></li>
              <li><a href="/docs.md">Markdown Docs</a></li>
              <li><a href="/llms.txt">Agent Entry (llms.txt)</a></li>
              <li><a href="/openapi.json">OpenAPI Spec</a></li>
              <li>
                <a href="https://github.com/thoughtful-za/signing" target="_blank" rel="noopener">
                  Open Source on GitHub
                </a>
              </li>
            </ul>
          </nav>
          <div className="sf-footer-mark">
            <a href="/" aria-label="signing.co.za home">
              <img
                className="sf-logo-light"
                src="/toolkit/brand/signing-icon-navy.svg"
                alt="signing.co.za"
                width={120}
                height={120}
                loading="lazy"
              />
              <img
                className="sf-logo-dark"
                src="/toolkit/brand/signing-icon-white.svg"
                alt="signing.co.za"
                width={120}
                height={120}
                loading="lazy"
              />
            </a>
          </div>
        </div>
        <div className="sf-fine">
          <p>
            signing.co.za is a thoughtful digital signing project by{" "}
            <a href="https://thoughtful.co.za/signing" target="_blank" rel="noopener noreferrer">
              Thought (Pty) Ltd
            </a>
            .
          </p>
          <p>
            © 2026{" "}
            <a href="https://thoughtful.co.za/" target="_blank" rel="noopener">
              Thought (Pty) Ltd
            </a>{" "}
            (Reg: 2011/113295/07). All Rights Reserved. Source code licensed under the MIT License.
          </p>
          <p>Designed for South African electronic agreements under the ECT Act (Act 25 of 2002).</p>
        </div>
      </div>
    </footer>
  );
}
