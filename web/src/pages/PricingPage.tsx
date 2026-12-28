import { BrandHeader } from "../components/BrandHeader";
import { BrandFooter } from "../components/BrandFooter";
import "./PricingPage.css";

/**
 * /pricing in the web app. The live https://signing.co.za/pricing is the static
 * site/pricing file (same content and layout); keep the two in sync.
 */
export function PricingPage({ user }: { user?: { id: string; fullName?: string } | null }) {
  const signedIn = Boolean(user);
  const cta = signedIn ? "/app" : "/signup";
  const ctaLabel = signedIn ? "Go to Dashboard" : "Get started";
  return (
    <div className="pr-page sh-surface">
      <BrandHeader user={user} />
      <main id="content">
        <section className="pr-hero" aria-labelledby="pr-title">
          <div className="pr-wrap pr-hero-grid">
            <div>
              <p className="pr-eyebrow"><span className="pr-dot" aria-hidden="true" />Signing.co.za Pricing</p>
              <h1 id="pr-title">Everyone has a pricing page, so we made one too. Our price is <span className="pr-accent">R0</span>.</h1>
              <p className="pr-lead">Signing on Signing.co.za is free for your business, your team and your clients. No monthly plan, no charge per document, no charge per signer.</p>
              <div className="pr-cta-row">
                <a className="sh-btn sh-btn-seal" href={cta}>{ctaLabel}</a>
              </div>
            </div>
            <aside className="pr-price" aria-label="Signing.co.za price">
              <div className="pr-price-top"><span className="pr-price-label">Everything included</span><span className="pr-badge pr-badge-live">Live</span></div>
              <p className="pr-amount"><strong>R0</strong><span>for signing</span></p>
              <ul className="pr-units">
                <li><b>R0</b><span>per month</span></li>
                <li><b>R0</b><span>per document</span></li>
                <li><b>R0</b><span>per signer</span></li>
              </ul>
              <p className="pr-includes"><strong>Included:</strong> businesses, templates, multi-client packages (1 to 10 clients), Business Auto-Sign, team roles, the Clients directory, API keys and signed PDFs. Free usage limits: 10 businesses per person, 100 active templates and 100 members per business, 10 active API keys, 200 API calls a minute, 100 AI requests a day, and 10 agreements per package. There is no limit on clients or packages sent. Signed files are kept.</p>
              <p className="pr-invite">While we roll out, sign-up needs an invitation code.</p>
            </aside>
          </div>
        </section>

        <section className="pr-section" id="why-free" aria-labelledby="why-title">
          <div className="pr-wrap">
            <header className="pr-sec-head">
              <p className="pr-kicker">Why R0</p>
              <h2 id="why-title">Why is it free?</h2>
              <p className="pr-sec-desc">Free does not mean a trial or a catch. It comes down to how Signing.co.za is built and run.</p>
            </header>
            <div className="pr-why-grid">
              <article className="pr-card">
                <span className="pr-num">01</span>
                <h3>Our running cost is very low</h3>
                <p>Signing.co.za runs on serverless cloud infrastructure. It only uses computing power when someone opens or signs a document, so there are no idle servers sitting around burning money.</p>
              </article>
              <article className="pr-card">
                <span className="pr-num">02</span>
                <h3>Run with AI, no sales team</h3>
                <p>Signing.co.za is built and maintained with AI help. There is no commission-heavy sales department and no per-envelope billing to pay for, so there is no cost to pass on to you.</p>
              </article>
              <article className="pr-card">
                <span className="pr-num">03</span>
                <h3>Built for our own businesses first</h3>
                <p>Thought (Pty) Ltd built Signing.co.za to run real South African company agreements every day. Letting other businesses use the same platform costs us almost nothing extra.</p>
              </article>
              <article className="pr-card">
                <span className="pr-num">04</span>
                <h3>Open source under the MIT License</h3>
                <p>Every line of code is open for anyone to read on <a href="https://github.com/thoughtful-za/signing" target="_blank" rel="noopener noreferrer">GitHub</a>, and our <a href="/whitepaper">whitepaper</a> explains how Signing.co.za is built and run.</p>
              </article>
            </div>
          </div>
        </section>

        <section className="pr-section pr-section-alt" id="paying" aria-labelledby="pay-title">
          <div className="pr-wrap">
            <header className="pr-sec-head">
              <p className="pr-kicker">Get paid <span className="pr-badge pr-badge-soon">To be released</span></p>
              <h2 id="pay-title">Future payment collection</h2>
              <p className="pr-sec-desc">Signing stays R0. Payment collection is a planned extra, and it is not live yet.</p>
            </header>
            <div className="pr-card pr-pay">
              <div>
                <span className="pr-badge pr-badge-soon">Planned, to be released</span>
                <h3>We plan to help you collect payment too</h3>
                <p>In the future, we plan to help you collect payments right after signing.</p>
                <p>When you use our online card payment method, our fee will be <strong>2.9% (VAT included)</strong> of what we collect. Signing itself stays R0.</p>
              </div>
              <div className="pr-fee" aria-label="Planned fee for online card payment collection">
                <b>2.9%<small className="pr-fee-vat">VAT included</small></b>
                <span>of what we collect with our online card payment method, once payment collection is released</span>
              </div>
            </div>
          </div>
        </section>
      </main>
      <BrandFooter />
    </div>
  );
}
