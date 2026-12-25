import { CSSProperties, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { BrandHeader } from "../components/BrandHeader";
import { BrandFooter } from "../components/BrandFooter";
import { FlowGenesBand } from "../components/FlowGenesBand";
import "./HomePage.css";

type StageMeta = {
  id: number;
  num: string;
  shortLabel: string;
  kicker: string;
  title: string;
  desc: string;
  dogName: string;
  dogNote: string;
  dogImg: string;
  targetProgress: number;
};

const STAGES: StageMeta[] = [
  {
    id: 0,
    num: "01",
    shortLabel: "Digitalise",
    kicker: "01 / 06 · Digitalise & Edit",
    title: "Start with the agreement you already have on paper",
    desc: "The page opens zoomed in on an ordinary South African agreement. Signing.co.za turns the fixed clauses into fields you can edit, small labelled values such as names and dates, and blocks you can reuse in the next agreement.",
    dogName: "Helper",
    dogNote: "Turning fixed clauses into fields you can edit",
    dogImg: "/toolkit/brand/dogs/dog-concierge-512.png",
    targetProgress: 0.0,
  },
  {
    id: 1,
    num: "02",
    shortLabel: "Verify",
    kicker: "02 / 06 · Verify",
    title: "Every field and clause is checked before a link goes out",
    desc: "Before anything is sent, Security checks the required answers, the page initials, the dates, the signer's details and who may sign for the company. Each check that passes gets a Seal Green tick.",
    dogName: "Security",
    dogNote: "Required fields & signer details verified",
    dogImg: "/toolkit/brand/dogs/dog-watchdog-inspecting-512.png",
    targetProgress: 0.24,
  },
  {
    id: 2,
    num: "03",
    shortLabel: "Send",
    kicker: "03 / 06 · Send to Client",
    title: "Your client gets one short link and needs no account",
    desc: "Tracker sends a short signing.co.za/s/... link by WhatsApp or email. Your client opens it on a phone or a computer, fills in their details and reads the agreement.",
    dogName: "Tracker",
    dogNote: "Short link sent by WhatsApp or email",
    dogImg: "/toolkit/brand/dogs/dog-rescue-nudging-512.png",
    targetProgress: 0.44,
  },
  {
    id: 3,
    num: "04",
    shortLabel: "Sign",
    kicker: "04 / 06 · Sign",
    title: "Initials on every page and a clean final signature",
    desc: "Your client draws or types their initials and signs. The audit record keeps the time in SAST and the IP address used to sign.",
    dogName: "Helper",
    dogNote: "Signature, initials and SAST time recorded",
    dogImg: "/toolkit/brand/dogs/dog-concierge-celebrating-512.png",
    targetProgress: 0.64,
  },
  {
    id: 4,
    num: "05",
    shortLabel: "Seal",
    kicker: "05 / 06 · Seal",
    title: "A signing record and a SHA-256 fingerprint in the audit trail",
    desc: "Today, when everyone has signed, Signing.co.za makes a new PDF on its server. The first page names the document and shows the SHA-256 fingerprint of the PDF that was sent for signing, and the second page is a signing record that lists the audit events. The signed pages of the agreement are not copied into this PDF. No certificate is applied, and the PDF is not encrypted or locked, so the file itself does not show a later change. The SHA-256 fingerprint of this PDF is written in the audit trail. A certificate seal that shows any later change is planned.",
    dogName: "Protector",
    dogNote: "Signing record added, fingerprint recorded",
    dogImg: "/toolkit/brand/dogs/dog-guardian-verifying-512.png",
    targetProgress: 0.81,
  },
  {
    id: 5,
    num: "06",
    shortLabel: "Sealed",
    kicker: "06 / 06 · Done",
    title: "Your signed agreements, sealed and kept together",
    desc: "The view zooms out to show the agreements your business has signed and sealed. Your team can work from them, and other systems can reach them through the API or as AI agents.",
    dogName: "Protector",
    dogNote: "Every agreement sealed, audit record kept",
    dogImg: "/toolkit/brand/dogs/dog-guardian-512.png",
    targetProgress: 0.99,
  },
];

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v));
}

function smoothstep(edge0: number, edge1: number, x: number): number {
  const t = clamp((x - edge0) / (edge1 - edge0), 0, 1);
  return t * t * (3 - 2 * t);
}

export function HomePage({ user }: { user: { id: string; fullName?: string } | null }) {
  const trackRef = useRef<HTMLDivElement | null>(null);
  const [reducedMotion, setReducedMotion] = useState(false);
  const [progress, setProgress] = useState(0);
  const [reducedStage, setReducedStage] = useState(0);

  useEffect(() => {
    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => setReducedMotion(mq.matches);
    sync();
    mq.addEventListener("change", sync);
    return () => mq.removeEventListener("change", sync);
  }, []);

  useEffect(() => {
    if (reducedMotion) return;
    let rafId = 0;

    const update = () => {
      rafId = 0;
      const track = trackRef.current;
      if (!track) return;
      const rect = track.getBoundingClientRect();
      const scrollable = Math.max(1, track.offsetHeight - window.innerHeight);
      const scrolled = clamp(-rect.top, 0, scrollable);
      setProgress(scrolled / scrollable);
    };

    const onScroll = () => {
      if (!rafId) rafId = window.requestAnimationFrame(update);
    };

    update();
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll, { passive: true });
    return () => {
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
      if (rafId) window.cancelAnimationFrame(rafId);
    };
  }, [reducedMotion]);

  const effectiveP = reducedMotion ? STAGES[reducedStage].targetProgress : progress;

  const activeStage =
    effectiveP < 0.16
      ? 0
      : effectiveP < 0.36
        ? 1
        : effectiveP < 0.56
          ? 2
          : effectiveP < 0.74
            ? 3
            : effectiveP < 0.9
              ? 4
              : 5;

  function jumpToStage(index: number) {
    if (reducedMotion) {
      setReducedStage(index);
      return;
    }
    const track = trackRef.current;
    if (!track) return;
    const trackTop = track.getBoundingClientRect().top + window.scrollY;
    const scrollable = Math.max(1, track.offsetHeight - window.innerHeight);
    const targetY = trackTop + STAGES[index].targetProgress * scrollable;
    window.scrollTo({ top: targetY, behavior: "smooth" });
  }

  // Flip progress [0..1] for each of the 5 right-to-left turning leaves
  const flips = [
    smoothstep(0.06, 0.22, effectiveP),
    smoothstep(0.26, 0.42, effectiveP),
    smoothstep(0.46, 0.62, effectiveP),
    smoothstep(0.66, 0.79, effectiveP),
    smoothstep(0.82, 0.93, effectiveP),
  ];

  // Zoom-out finale curve (Stage 6)
  const zoomOut = smoothstep(0.85, 0.99, effectiveP);
  // Digital studio atmosphere transition (0 = warm paper studio, 1 = luminous Navy/Seal Green digital trust)
  const digitalTone = smoothstep(0.08, 0.94, effectiveP);
  // Signature draw progress on Leaf 4
  const sigDraw = smoothstep(0.54, 0.68, effectiveP);

  // Book camera transform: opens zoomed-in, shifts right slightly when pages flip left, zooms out for finale
  const anyFlipped = smoothstep(0.06, 0.28, effectiveP);
  const bookScale = reducedMotion ? (activeStage === 5 ? 0.88 : 1.0) : 1.08 - zoomOut * 0.2;
  // Dark-only: turned sheets are white paper, so shift the open spread further right to keep the light left-column copy readable
  const bookShiftX = anyFlipped * 215;
  const bookRotX = 7 + zoomOut * 8;
  const bookRotY = -6 - zoomOut * 7;

  const stageStyle = {
    "--s3-digital": digitalTone.toFixed(3),
    "--s3-zoom": zoomOut.toFixed(3),
  } as CSSProperties;

  const bookStyle = {
    transform:
      "translate3d(" +
      bookShiftX.toFixed(1) +
      "px, " +
      (zoomOut * 8).toFixed(1) +
      "px, 0) scale(" +
      bookScale.toFixed(3) +
      ") rotateX(" +
      bookRotX.toFixed(2) +
      "deg) rotateY(" +
      bookRotY.toFixed(2) +
      "deg)",
  } as CSSProperties;

  function leafStyle(idx: number, maxAngle: number): CSSProperties {
    const f = flips[idx];
    const angle = -f * maxAngle;
    const zIndex = f < 0.5 ? 10 - idx : 1 + idx;
    const liftZ = Math.sin(f * Math.PI) * 18 + (5 - idx) * 1.4;
    return {
      transform: "translateZ(" + liftZ.toFixed(1) + "px) rotateY(" + angle.toFixed(2) + "deg)",
      zIndex,
    };
  }

  const stage = STAGES[activeStage];

  return (
    <div className="sh-surface s3-page">
      <BrandHeader user={user} isHome />

      <main>
        <section
          id="assembly"
          className="s3-track"
          ref={trackRef}
          aria-label="How a paper contract becomes a signed and sealed digital agreement on Signing.co.za"
        >
          <div className="s3-sticky" style={stageStyle}>
            {/* Rich multi-layer studio backdrop */}
            <div className="s3-bg-paper-studio" aria-hidden="true" />
            <div className="s3-bg-digital-studio" aria-hidden="true" />
            <div className="s3-bg-linen" aria-hidden="true" />
            <div className="s3-bg-guilloche" aria-hidden="true" />
            <svg
              className="s3-bg-rosette"
              viewBox="0 0 600 600"
              aria-hidden="true"
            >
              <g fill="none" stroke="currentColor" strokeWidth="0.9" opacity="0.22">
                <circle cx="300" cy="300" r="245" strokeDasharray="4 6" />
                <circle cx="300" cy="300" r="210" />
                <circle cx="300" cy="300" r="175" strokeDasharray="2 5" />
                <circle cx="300" cy="300" r="135" />
                <ellipse cx="300" cy="300" rx="230" ry="92" transform="rotate(0 300 300)" />
                <ellipse cx="300" cy="300" rx="230" ry="92" transform="rotate(30 300 300)" />
                <ellipse cx="300" cy="300" rx="230" ry="92" transform="rotate(60 300 300)" />
                <ellipse cx="300" cy="300" rx="230" ry="92" transform="rotate(90 300 300)" />
                <ellipse cx="300" cy="300" rx="230" ry="92" transform="rotate(120 300 300)" />
                <ellipse cx="300" cy="300" rx="230" ry="92" transform="rotate(150 300 300)" />
              </g>
            </svg>
            <div className="s3-bg-crosshairs" aria-hidden="true">
              <span className="s3-mark s3-mark-tl" />
              <span className="s3-mark s3-mark-tr" />
              <span className="s3-mark s3-mark-bl" />
              <span className="s3-mark s3-mark-br" />
            </div>
            <div className="s3-bg-vignette" aria-hidden="true" />

            {/* Luminous AI Spirit Ribbon sweeping behind the 3D book */}
            <svg
              className="s3-spirit-ribbon"
              viewBox="0 0 1200 600"
              preserveAspectRatio="none"
              aria-hidden="true"
            >
              <defs>
                <linearGradient id="s3-ribbon-grad" x1="0%" y1="0%" x2="100%" y2="0%">
                  <stop offset="0%" stopColor="#10B981" stopOpacity="0" />
                  <stop offset="28%" stopColor="#10B981" stopOpacity="0.45" />
                  <stop offset="65%" stopColor="#017D47" stopOpacity="0.65" />
                  <stop offset="88%" stopColor="#38BDF8" stopOpacity="0.5" />
                  <stop offset="100%" stopColor="#38BDF8" stopOpacity="0" />
                </linearGradient>
              </defs>
              <path
                className="s3-ribbon-path"
                d="M -40,420 C 210,270 390,480 620,310 C 830,155 980,290 1240,180"
                fill="none"
                stroke="url(#s3-ribbon-grad)"
                strokeWidth="3"
              />
              <path
                className="s3-ribbon-path s3-ribbon-path-b"
                d="M -40,455 C 240,340 430,520 660,350 C 860,205 1010,335 1240,225"
                fill="none"
                stroke="url(#s3-ribbon-grad)"
                strokeWidth="2"
              />
            </svg>

            <div className="s3-grid">
              {/* Left Editorial Panel */}
              <div className="s3-copy">
                <div className="s3-kicker">
                  <span className="s3-kicker-dot" aria-hidden="true" />
                  <span>{stage.kicker}</span>
                </div>

                <h1 className="s3-title">{stage.title}</h1>
                <p className="s3-desc">{stage.desc}</p>

                {/* Active role-dog companion badge */}
                <div className="s3-dog-card">
                  <div className="s3-dog-avatar-wrap">
                    <img
                      className="s3-dog-avatar"
                      src={stage.dogImg}
                      alt={stage.dogName}
                      width={56}
                      height={56}
                    />
                  </div>
                  <div className="s3-dog-info">
                    <span className="s3-dog-name">{stage.dogName}</span>
                    <span className="s3-dog-note">{stage.dogNote}</span>
                  </div>
                </div>

                {/* Primary CTAs */}
                <div className="s3-actions">
                  <Link
                    className="sh-btn sh-btn-seal s3-cta-primary"
                    to={user ? "/app" : "/signup"}
                  >
                    {user ? "Open Workspace" : "Get started"}
                  </Link>
                  <a className="sh-btn sh-btn-outline s3-cta-secondary" href="/docs">
                    Read API docs
                  </a>
                </div>

                {/* Clickable 6-step scrubber rail */}
                <nav className="s3-rail" aria-label="Steps from paper agreement to sealed PDF">
                  {STAGES.map((item) => {
                    const isActive = item.id === activeStage;
                    const isDone = item.id < activeStage;
                    const cls = [
                      "s3-rail-btn",
                      isActive ? "is-active" : "",
                      isDone ? "is-done" : "",
                    ]
                      .filter(Boolean)
                      .join(" ");
                    return (
                      <button
                        key={item.id}
                        type="button"
                        className={cls}
                        aria-current={isActive ? "step" : undefined}
                        onClick={() => jumpToStage(item.id)}
                      >
                        <span className="s3-rail-num">{item.num}</span>
                        <span className="s3-rail-label">{item.shortLabel}</span>
                      </button>
                    );
                  })}
                </nav>

                {!reducedMotion && activeStage === 0 && (
                  <p className="s3-scroll-hint">Scroll to turn the pages right-to-left ↓</p>
                )}
              </div>

              {/* Right 3D Flipping Page-Stack Stage */}
              <div className="s3-stage-wrap">
                <div className="s3-perspective">
                  <div className="s3-book" style={bookStyle}>
                    {/* Visible tactile paper-edge thickness under the stack */}
                    <div className="s3-stack-edge s3-stack-edge-1" aria-hidden="true" />
                    <div className="s3-stack-edge s3-stack-edge-2" aria-hidden="true" />
                    <div className="s3-stack-edge s3-stack-edge-3" aria-hidden="true" />
                    <div className="s3-book-spine" aria-hidden="true" />

                    {/* BASE FOLIO — Stage 06 Finale (Zoomed-out Luminous Sealed Stack) */}
                    <article className="s3-folio s3-folio-base" aria-label="Stage 06 Complete Sealed Stack">
                      <div className="s3-folio-glow" aria-hidden="true" />
                      <div className="s3-folio-head">
                        <span className="s3-folio-brand">Signing.co.za</span>
                        <span className="s3-folio-badge s3-badge-seal">Sealed Archive</span>
                      </div>

                      <div className="s3-finale-hero">
                        <div className="s3-finale-dog-wrap">
                          <img
                            className="s3-finale-dog"
                            src="/toolkit/brand/dogs/dog-guardian-512.png"
                            alt="Protector"
                            width={84}
                            height={84}
                          />
                        </div>
                        <h2 className="s3-finale-title">Signed, with a Signing Record</h2>
                        <p className="s3-finale-sub">
                          Every page is initialled and timestamped in SAST. A certificate seal that shows any later change is planned.
                        </p>
                      </div>

                      <div className="s3-finale-stack-list">
                        <div className="s3-finale-doc">
                          <span className="s3-doc-check" aria-hidden="true">✓</span>
                          <div>
                            <strong>Master Service Agreement</strong>
                            <span>SHA-256 9f86d081...e4b7 · 6 pages</span>
                          </div>
                          <span className="s3-doc-pill">Sealed</span>
                        </div>
                        <div className="s3-finale-doc">
                          <span className="s3-doc-check" aria-hidden="true">✓</span>
                          <div>
                            <strong>Staff Employment Renewal</strong>
                            <span>Auto-signed + Employee verified · 4 pages</span>
                          </div>
                          <span className="s3-doc-pill">Sealed</span>
                        </div>
                        <div className="s3-finale-doc">
                          <span className="s3-doc-check" aria-hidden="true">✓</span>
                          <div>
                            <strong>Signing Record &amp; Event Log</strong>
                            <span>Signing record · SAST 2026-12-22</span>
                          </div>
                          <span className="s3-doc-pill">Recorded</span>
                        </div>
                      </div>
                    </article>

                    {/* LEAF 5 — Stage 05 Seal (Protector) */}
                    <div className="s3-leaf" style={leafStyle(4, 166)}>
                      <div className="s3-face s3-face-front s3-face-digital">
                        <div className="s3-folio-head">
                          <span className="s3-doc-ref">REF · ZA-2026-0842</span>
                          <span className="s3-folio-badge s3-badge-seal">05 · Seal</span>
                        </div>
                        <h3 className="s3-page-h3">Tamperproof Seal</h3>
                        <div className="s3-seal-medallion">
                          <div className="s3-seal-ring">
                            <img
                              className="s3-page-dog"
                              src="/toolkit/brand/dogs/dog-guardian-verifying-512.png"
                              alt="Protector verifying seal"
                              width={72}
                              height={72}
                            />
                          </div>
                          <div className="s3-seal-meta">
                            <span className="s3-seal-status">NO CERTIFICATE YET</span>
                            <strong>Signing Record Added</strong>
                            <code className="s3-hash">sha256: 9f86d081884c7d65...e4b7c21a</code>
                          </div>
                        </div>
                        <div className="s3-meta-grid">
                          <div className="s3-meta-box">
                            <span>Compliance</span>
                            <strong>SA ECT Act s13</strong>
                          </div>
                          <div className="s3-meta-box">
                            <span>Timestamp</span>
                            <strong>22 Dec 2026 · 14:18 SAST</strong>
                          </div>
                          <div className="s3-meta-box">
                            <span>Certificate</span>
                            <strong>Not applied yet</strong>
                          </div>
                          <div className="s3-meta-box">
                            <span>Audit trail</span>
                            <strong>Fingerprint recorded</strong>
                          </div>
                        </div>
                      </div>
                      <div className="s3-face s3-face-back">
                        <div className="s3-back-pattern" />
                        <span className="s3-back-stamp">05 · SEALED</span>
                      </div>
                    </div>

                    {/* LEAF 4 — Stage 04 Sign (Helper) */}
                    <div className="s3-leaf" style={leafStyle(3, 168)}>
                      <div className="s3-face s3-face-front s3-face-digital">
                        <div className="s3-folio-head">
                          <span className="s3-doc-ref">EXECUTION PAGE · P.04</span>
                          <span className="s3-folio-badge s3-badge-navy">04 · Sign</span>
                        </div>
                        <h3 className="s3-page-h3">Signature &amp; Initials</h3>
                        <p className="s3-clause-text">
                          The authorised person signs electronically and initials each page. The time, IP address and browser are recorded with the signature.
                        </p>
                        <div className="s3-sig-panel">
                          <div className="s3-sig-row">
                            <span className="s3-sig-label">Client Signature</span>
                            <span className="s3-initials-chip">Initials: TM</span>
                          </div>
                          <svg className="s3-sig-svg" viewBox="0 0 300 72" aria-hidden="true">
                            <path
                              d="M 16,52 C 34,14 54,14 52,48 C 50,62 72,18 92,38 C 106,52 124,22 146,34 C 166,44 190,26 218,36 C 242,45 266,28 284,32"
                              fill="none"
                              stroke="#017D47"
                              strokeWidth="3.2"
                              strokeLinecap="round"
                              strokeLinejoin="round"
                              strokeDasharray="380"
                              strokeDashoffset={Math.round(380 * (1 - Math.max(0.25, sigDraw)))}
                            />
                          </svg>
                          <div className="s3-sig-foot">
                            <span>Thabo Mokoena · 2026-12-22 14:18 SAST</span>
                            <span>IP 102.182.xx.14</span>
                          </div>
                        </div>
                        <div className="s3-page-dog-strip">
                          <img
                            className="s3-page-dog-sm"
                            src="/toolkit/brand/dogs/dog-concierge-celebrating-512.png"
                            alt="Helper celebrating"
                            width={48}
                            height={48}
                          />
                          <span>Helper collected the signature and initials on all 4 pages</span>
                        </div>
                      </div>
                      <div className="s3-face s3-face-back">
                        <div className="s3-back-pattern" />
                        <span className="s3-back-stamp">04 · SIGNED</span>
                      </div>
                    </div>

                    {/* LEAF 3 — Stage 03 Send to Client (Tracker) */}
                    <div className="s3-leaf" style={leafStyle(2, 170)}>
                      <div className="s3-face s3-face-front s3-face-hybrid">
                        <div className="s3-folio-head">
                          <span className="s3-doc-ref">CLIENT DISPATCH · LIVE</span>
                          <span className="s3-folio-badge s3-badge-blue">03 · Send</span>
                        </div>
                        <h3 className="s3-page-h3">Short Link &amp; Client Fields</h3>
                        <div className="s3-link-pill">
                          <span className="s3-link-dot" aria-hidden="true" />
                          <code>https://signing.co.za/s/k8m2p</code>
                          <span className="s3-link-tag">WhatsApp · Email</span>
                        </div>
                        <div className="s3-live-inputs">
                          <div className="s3-input-row">
                            <label>Full Name</label>
                            <div className="s3-input-val">Thabo Mokoena</div>
                          </div>
                          <div className="s3-input-row">
                            <label>Company</label>
                            <div className="s3-input-val">Highveld Industrial (Pty) Ltd</div>
                          </div>
                          <div className="s3-input-row">
                            <label>Signing City</label>
                            <div className="s3-input-val is-typing">Johannesburg, ZA</div>
                          </div>
                        </div>
                        <div className="s3-page-dog-strip">
                          <img
                            className="s3-page-dog-sm"
                            src="/toolkit/brand/dogs/dog-rescue-nudging-512.png"
                            alt="Tracker sending link"
                            width={48}
                            height={48}
                          />
                          <span>Tracker sent the short link · no login needed</span>
                        </div>
                      </div>
                      <div className="s3-face s3-face-back">
                        <div className="s3-back-pattern" />
                        <span className="s3-back-stamp">03 · SENT</span>
                      </div>
                    </div>

                    {/* LEAF 2 — Stage 02 Verify (Security) */}
                    <div className="s3-leaf" style={leafStyle(1, 172)}>
                      <div className="s3-face s3-face-front s3-face-hybrid">
                        <div className="s3-folio-head">
                          <span className="s3-doc-ref">SCHEMA CHECK · ZA</span>
                          <span className="s3-folio-badge s3-badge-seal">02 · Verify</span>
                        </div>
                        <h3 className="s3-page-h3">Field &amp; Clause Check</h3>
                        <div className="s3-verify-list">
                          <div className="s3-verify-item">
                            <span className="s3-v-tick">✓</span>
                            <div>
                              <strong>Signer Details &amp; Dates</strong>
                              <span>Full name, email &amp; effective date complete</span>
                            </div>
                          </div>
                          <div className="s3-verify-item">
                            <span className="s3-v-tick">✓</span>
                            <div>
                              <strong>Required Initials &amp; Clauses</strong>
                              <span>All 4 pages bound to signer role</span>
                            </div>
                          </div>
                          <div className="s3-verify-item">
                            <span className="s3-v-tick">✓</span>
                            <div>
                              <strong>Company Auto-Sign Authority</strong>
                              <span>Director specimen verified &amp; armed</span>
                            </div>
                          </div>
                        </div>
                        <div className="s3-page-dog-strip">
                          <img
                            className="s3-page-dog-sm"
                            src="/toolkit/brand/dogs/dog-watchdog-inspecting-512.png"
                            alt="Security inspecting fields"
                            width={48}
                            height={48}
                          />
                          <span>Security checked all 14 fields and found no problems</span>
                        </div>
                      </div>
                      <div className="s3-face s3-face-back">
                        <div className="s3-back-pattern" />
                        <span className="s3-back-stamp">02 · VERIFIED</span>
                      </div>
                    </div>

                    {/* LEAF 1 — Stage 01 Digitalise & Edit (Traditional Paper Waking Up) */}
                    <div className="s3-leaf" style={leafStyle(0, 174)}>
                      <div className="s3-face s3-face-front s3-face-paper">
                        <div className="s3-folio-head">
                          <span className="s3-doc-ref">COMMERCIAL AGREEMENT · P.01</span>
                          <span className="s3-folio-badge s3-badge-paper">01 · Digitalise</span>
                        </div>
                        <h3 className="s3-paper-title">MASTER SERVICE AGREEMENT</h3>
                        <p className="s3-paper-clause">
                          This Agreement is entered into between{" "}
                          <span className="s3-smart-chip">Party A · Company</span> and{" "}
                          <span className="s3-smart-chip is-accent">Party B · Full Name</span>{" "}
                          for a contract term starting on{" "}
                          <span className="s3-smart-chip">Effective Date</span>.
                        </p>
                        <div className="s3-paper-lines" aria-hidden="true">
                          <div className="s3-paper-line w-92" />
                          <div className="s3-paper-line w-84" />
                        </div>
                        <div className="s3-chip-tray">
                          <span className="s3-chip-pill">+ Editable Clause</span>
                          <span className="s3-chip-pill">+ ZAR Schedule</span>
                          <span className="s3-chip-pill">+ Page Initials</span>
                        </div>
                        <div className="s3-page-dog-strip s3-strip-paper">
                          <img
                            className="s3-page-dog-sm"
                            src="/toolkit/brand/dogs/dog-concierge-512.png"
                            alt="Helper"
                            width={48}
                            height={48}
                          />
                          <span>Helper turning the paper agreement into fields you can fill in</span>
                        </div>
                      </div>
                      <div className="s3-face s3-face-back">
                        <div className="s3-back-pattern" />
                        <span className="s3-back-stamp">01 · DIGITALISED</span>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </section>

        {/* Interactive Signing -> Sealing -> Paying Dog & AI Genes Band directly above BrandFooter */}
        <FlowGenesBand />
      </main>

      <BrandFooter />
    </div>
  );
}
