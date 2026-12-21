import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { BrandHeader } from "../components/BrandHeader";
import "./HomePage.css";

type StageMeta = {
  id: number;
  num: string;
  label: string;
  kicker: string;
  title: string;
  desc: string;
  targetProgress: number;
};

const STAGES: StageMeta[] = [
  {
    id: 0,
    num: "01",
    label: "Draft",
    kicker: "Stage 01 · Draft",
    title: "Start with a clean South African agreement",
    desc: "Begin from a structured template with clear clauses, reference numbers, and page layout built for local businesses.",
    targetProgress: 0.02,
  },
  {
    id: 1,
    num: "02",
    label: "Fillable Blocks",
    kicker: "Stage 02 · Fillable Blocks",
    title: "Snap fillable fields onto exact slots",
    desc: "Place structured blocks for full names, SA ID numbers, dates, initials on every page, and the final signature.",
    targetProgress: 0.28,
  },
  {
    id: 2,
    num: "03",
    label: "Fill",
    kicker: "Stage 03 · Fill",
    title: "Populate and verify every required field",
    desc: "Pre-fill known details via API or let signers complete their own fields with clear checks before anything goes out.",
    targetProgress: 0.49,
  },
  {
    id: 3,
    num: "04",
    label: "Sign",
    kicker: "Stage 04 · Sign",
    title: "Initials and signature in crisp ink",
    desc: "Signers open a short signing.co.za/s/ link on phone or desktop, apply page initials, and sign in seconds.",
    targetProgress: 0.69,
  },
  {
    id: 4,
    num: "05",
    label: "Seal",
    kicker: "Stage 05 · Seal",
    title: "Lock with a tamper-evident seal & audit trail",
    desc: "Once every party signs, the document is cryptographically fingerprinted with an ECT Act-ready audit trail.",
    targetProgress: 0.94,
  },
];

function clamp(v: number, min = 0, max = 1): number {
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
  const [reducedStage, setReducedStage] = useState(4);
  const [pointer, setPointer] = useState({ x: 0, y: 0 });
  const targetPointerRef = useRef({ x: 0, y: 0 });
  const currentPointerRef = useRef({ x: 0, y: 0 });

  useEffect(() => {
    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    const update = () => setReducedMotion(mq.matches);
    update();
    mq.addEventListener("change", update);
    return () => mq.removeEventListener("change", update);
  }, []);

  useEffect(() => {
    if (reducedMotion) return;
    let rafId = 0;

    const computeScroll = () => {
      rafId = 0;
      const track = trackRef.current;
      if (!track) return;
      const rect = track.getBoundingClientRect();
      const totalScrollable = Math.max(1, track.offsetHeight - window.innerHeight);
      const p = clamp(-rect.top / totalScrollable, 0, 1);
      setProgress(p);
    };

    const onScroll = () => {
      if (!rafId) rafId = window.requestAnimationFrame(computeScroll);
    };

    computeScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll, { passive: true });
    return () => {
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
      if (rafId) window.cancelAnimationFrame(rafId);
    };
  }, [reducedMotion]);

  useEffect(() => {
    if (reducedMotion) return;
    let rafId = 0;
    let active = false;

    const tick = () => {
      const cur = currentPointerRef.current;
      const tgt = targetPointerRef.current;
      cur.x += (tgt.x - cur.x) * 0.09;
      cur.y += (tgt.y - cur.y) * 0.09;
      setPointer({ x: cur.x, y: cur.y });
      if (Math.abs(tgt.x - cur.x) > 0.002 || Math.abs(tgt.y - cur.y) > 0.002) {
        rafId = window.requestAnimationFrame(tick);
      } else {
        active = false;
      }
    };

    const startTick = () => {
      if (!active) {
        active = true;
        rafId = window.requestAnimationFrame(tick);
      }
    };

    const onMove = (e: PointerEvent) => {
      if (window.innerWidth <= 900 || e.pointerType !== "mouse") return;
      const nx = clamp((e.clientX / window.innerWidth) * 2 - 1, -1, 1);
      const ny = clamp((e.clientY / window.innerHeight) * 2 - 1, -1, 1);
      targetPointerRef.current = { x: nx, y: ny };
      startTick();
    };

    const onLeave = () => {
      targetPointerRef.current = { x: 0, y: 0 };
      startTick();
    };

    window.addEventListener("pointermove", onMove, { passive: true });
    window.addEventListener("pointerleave", onLeave, { passive: true });
    return () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerleave", onLeave);
      if (rafId) window.cancelAnimationFrame(rafId);
    };
  }, [reducedMotion]);

  const effectiveP = reducedMotion ? STAGES[reducedStage].targetProgress : progress;

  const activeStage =
    effectiveP < 0.18 ? 0 :
    effectiveP < 0.38 ? 1 :
    effectiveP < 0.58 ? 2 :
    effectiveP < 0.78 ? 3 : 4;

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

  const px = reducedMotion ? 0 : pointer.x;
  const py = reducedMotion ? 0 : pointer.y;

  const bgTx = -px * 10;
  const bgTy = -py * 8 - effectiveP * 24;

  const draftIn = smoothstep(0.0, 0.16, effectiveP);
  const paperRx = reducedMotion ? 0 : (1 - draftIn) * 6 - py * 1.8;
  const paperRy = reducedMotion ? 0 : px * 2.2;
  const paperTy = reducedMotion ? 0 : (1 - draftIn) * 18 + py * 4;
  const paperTx = px * 5;
  const paperScale = reducedMotion ? 1 : 0.965 + draftIn * 0.035;

  const blocksIn = smoothstep(0.15, 0.33, effectiveP);
  const blocksLocked = effectiveP >= 0.44;
  const blocksTy = reducedMotion ? 0 : (1 - blocksIn) * -52 + py * 7;
  const blocksTx = px * 9;
  const blocksScale = reducedMotion ? 1 : 1.15 - blocksIn * 0.15;

  const fillIn = smoothstep(0.36, 0.53, effectiveP);
  const fillTy = reducedMotion ? 0 : (1 - fillIn) * -22 + py * 8;
  const fillTx = px * 10;
  const fillScale = reducedMotion ? 1 : 1.05 - fillIn * 0.05;

  const signIn = smoothstep(0.56, 0.66, effectiveP);
  const initialsDraw = smoothstep(0.57, 0.69, effectiveP);
  const fullSigDraw = smoothstep(0.62, 0.78, effectiveP);
  const signTx = px * 11;
  const signTy = py * 9;

  const sealIn = smoothstep(0.77, 0.90, effectiveP);
  const sealScale = reducedMotion ? 1 : 1.42 - sealIn * 0.42;
  const sealRot = reducedMotion ? -2 : -8 + sealIn * 6;
  const sealTy = reducedMotion ? 0 : (1 - sealIn) * -42 + py * 12;
  const sealTx = px * 14;

  const watchdogOp =
    reducedMotion
      ? (reducedStage === 2 ? 1 : 0)
      : smoothstep(0.37, 0.45, effectiveP) * (1 - smoothstep(0.56, 0.62, effectiveP));
  const conciergeOp =
    reducedMotion
      ? (reducedStage === 3 ? 1 : 0)
      : smoothstep(0.58, 0.65, effectiveP) * (1 - smoothstep(0.76, 0.81, effectiveP));
  const guardianOp =
    reducedMotion
      ? (reducedStage === 4 ? 1 : 0)
      : smoothstep(0.80, 0.88, effectiveP);

  const statusMeta =
    activeStage === 0 ? { cls: "", text: "DRAFT" } :
    activeStage === 1 ? { cls: "st-blocks", text: "FIELDS READY" } :
    activeStage === 2 ? { cls: "st-fill", text: "FILLED" } :
    activeStage === 3 ? { cls: "st-sign", text: "SIGNED" } :
    { cls: "st-seal", text: "SEALED" };

  return (
    <div className="sh-surface sh-home">
      <BrandHeader user={user} isHome />

      <main id="content" tabIndex={-1}>
        <section id="assembly" className="sh-track" ref={trackRef} aria-label="How a document is assembled from draft to seal">
          <div className="sh-stage">
            <div
              className="sh-layer-bg"
              style={{ transform: "translate3d(" + bgTx.toFixed(1) + "px, " + bgTy.toFixed(1) + "px, 0)" }}
              aria-hidden="true"
            />

            <div className="sh-stage-inner">
              <div className="sh-narrative">
                <span className="sh-eyebrow">
                  <span className="sh-eyebrow-dot" aria-hidden="true" />
                  South African electronic signing
                </span>

                <h1 className="sh-h1">
                  From draft to <span className="sh-h1-accent">sealed</span> document.
                </h1>

                <div className="sh-rail-wrap">
                  <div className="sh-rail-bar" aria-hidden="true">
                    <div
                      className="sh-rail-fill"
                      style={{ transform: "scaleX(" + Math.max(0.06, effectiveP).toFixed(3) + ")" }}
                    />
                  </div>
                  <div className="sh-rail" role="tablist" aria-label="Document assembly stages">
                    {STAGES.map((st, idx) => (
                      <button
                        key={st.id}
                        type="button"
                        role="tab"
                        aria-selected={activeStage === idx}
                        className={"sh-rail-btn " + (activeStage === idx ? "is-active" : idx < activeStage ? "is-done" : "")}
                        onClick={() => jumpToStage(idx)}
                      >
                        <span className="sh-rail-num">{st.num}</span>
                        <span>{st.label}</span>
                      </button>
                    ))}
                  </div>
                </div>

                <div className="sh-stage-card" aria-live="polite">
                  <p className="sh-stage-kicker">{STAGES[activeStage].kicker}</p>
                  <h2 className="sh-stage-title">{STAGES[activeStage].title}</h2>
                  <p className="sh-stage-desc">{STAGES[activeStage].desc}</p>
                </div>

                <div className="sh-hero-cta">
                  <Link className="sh-btn sh-btn-seal" to={user ? "/app" : "/signup"}>
                    {user ? "Open Workspace" : "Get started"}
                  </Link>
                  <a className="sh-btn sh-btn-outline" href="/docs">
                    Read API Docs
                  </a>
                </div>

                <div className="sh-scroll-cue" style={{ opacity: effectiveP < 0.14 ? 1 : 0 }}>
                  <span aria-hidden="true">↓</span>
                  <span>Scroll to assemble the agreement</span>
                </div>
              </div>

              <div className="sh-doc-viewport">
                <div className="sh-doc-stack">
                  <div
                    className="sh-paper-shadow"
                    style={{
                      opacity: (0.45 + effectiveP * 0.45).toFixed(2),
                      transform:
                        "translate3d(" +
                        (paperTx * 0.6).toFixed(1) +
                        "px, " +
                        (12 + effectiveP * 10).toFixed(1) +
                        "px, 0) scale(" +
                        (0.96 + effectiveP * 0.04).toFixed(3) +
                        ")",
                    }}
                    aria-hidden="true"
                  />

                  <article
                    className="sh-layer sh-layer-draft sh-doc-frame sh-paper"
                    style={{
                      transform:
                        "translate3d(" +
                        paperTx.toFixed(1) +
                        "px, " +
                        paperTy.toFixed(1) +
                        "px, 0) rotateX(" +
                        paperRx.toFixed(2) +
                        "deg) rotateY(" +
                        paperRy.toFixed(2) +
                        "deg) scale(" +
                        paperScale.toFixed(4) +
                        ")",
                    }}
                    aria-label="Sample South African Employment Contract Renewal assembling across five stages"
                  >
                    <div className="sh-doc-head">
                      <div className="sh-doc-head-left">
                        <img
                          className="sh-doc-mark"
                          src="/toolkit/brand/signing-icon-navy.svg"
                          alt=""
                          width={26}
                          height={26}
                        />
                        <div>
                          <div className="sh-doc-org">Thought (Pty) Ltd</div>
                          <div className="sh-doc-ref">DOC-2026-001284</div>
                        </div>
                      </div>
                      <span className={"sh-doc-status " + statusMeta.cls}>{statusMeta.text}</span>
                    </div>

                    <div className="sh-doc-title-block">
                      <h2>Employment Contract Renewal</h2>
                      <p className="sh-doc-subtitle">Fixed-term renewal agreement · Republic of South Africa</p>
                    </div>

                    <div className="sh-doc-clauses">
                      <p>
                        <strong>1. Renewal Period.</strong> The Employer renews the Employee’s appointment for twelve (12) months commencing on the Start Date recorded below.
                      </p>
                      <p>
                        <strong>2. Role &amp; Location.</strong> Operations Specialist, Johannesburg, Gauteng, reporting to Operations Management.
                      </p>
                      <p>
                        <strong>3. Notice &amp; Terms.</strong> Governed by South African labour law and mutual written notice as specified below.
                      </p>
                    </div>

                    <div className="sh-slot-grid">
                      <div className="sh-slot-draft">
                        <span className="sh-slot-draft-lbl">Employee Name</span>
                        <span className="sh-slot-draft-line" />
                      </div>
                      <div className="sh-slot-draft">
                        <span className="sh-slot-draft-lbl">SA ID Number</span>
                        <span className="sh-slot-draft-line" />
                      </div>
                      <div className="sh-slot-draft">
                        <span className="sh-slot-draft-lbl">Start Date</span>
                        <span className="sh-slot-draft-line" />
                      </div>
                      <div className="sh-slot-draft">
                        <span className="sh-slot-draft-lbl">Notice Period</span>
                        <span className="sh-slot-draft-line" />
                      </div>
                    </div>

                    <div className="sh-sig-row">
                      <div className="sh-sig-draft">
                        <span className="sh-slot-draft-lbl">Initials · P1</span>
                        <span className="sh-slot-draft-line" />
                      </div>
                      <div className="sh-sig-draft">
                        <span className="sh-slot-draft-lbl">Employee Signature</span>
                        <span className="sh-slot-draft-line" />
                      </div>
                    </div>

                    <div className="sh-doc-foot">
                      <span>Page 1 of 1</span>
                      <span>signing.co.za · ZA</span>
                    </div>
                  </article>

                  <div
                    className="sh-layer sh-layer-overlay sh-layer-blocks sh-doc-frame"
                    style={{
                      opacity: blocksIn.toFixed(3),
                      transform:
                        "translate3d(" +
                        blocksTx.toFixed(1) +
                        "px, " +
                        blocksTy.toFixed(1) +
                        "px, 0) scale(" +
                        blocksScale.toFixed(4) +
                        ")",
                    }}
                    aria-hidden="true"
                  >
                    <div className="sh-doc-head sh-ghost">
                      <div className="sh-doc-head-left">
                        <div style={{ width: 26, height: 26 }} />
                        <div>
                          <div className="sh-doc-org">Thought (Pty) Ltd</div>
                          <div className="sh-doc-ref">DOC-2026-001284</div>
                        </div>
                      </div>
                      <span className="sh-doc-status">DRAFT</span>
                    </div>
                    <div className="sh-doc-title-block sh-ghost">
                      <h2>Employment Contract Renewal</h2>
                      <p className="sh-doc-subtitle">Fixed-term renewal agreement · Republic of South Africa</p>
                    </div>
                    <div className="sh-doc-clauses sh-ghost">
                      <p><strong>1. Renewal Period.</strong> The Employer renews the Employee’s appointment for twelve (12) months commencing on the Start Date recorded below.</p>
                      <p><strong>2. Role &amp; Location.</strong> Operations Specialist, Johannesburg, Gauteng, reporting to Operations Management.</p>
                      <p><strong>3. Notice &amp; Terms.</strong> Governed by South African labour law and mutual written notice as specified below.</p>
                    </div>

                    <div className="sh-slot-grid">
                      <div className={"sh-block-slot " + (blocksLocked ? "is-locked" : "")}>
                        <span className="sh-block-tag">
                          <span>Employee Name</span>
                          <span className="sh-block-pill">TEXT</span>
                        </span>
                      </div>
                      <div className={"sh-block-slot " + (blocksLocked ? "is-locked" : "")}>
                        <span className="sh-block-tag">
                          <span>SA ID Number</span>
                          <span className="sh-block-pill">ID</span>
                        </span>
                      </div>
                      <div className={"sh-block-slot " + (blocksLocked ? "is-locked" : "")}>
                        <span className="sh-block-tag">
                          <span>Start Date</span>
                          <span className="sh-block-pill">DATE</span>
                        </span>
                      </div>
                      <div className={"sh-block-slot " + (blocksLocked ? "is-locked" : "")}>
                        <span className="sh-block-tag">
                          <span>Notice Period</span>
                          <span className="sh-block-pill">TEXT</span>
                        </span>
                      </div>
                    </div>

                    <div className="sh-sig-row">
                      <div className={"sh-block-sig " + (blocksLocked ? "is-locked" : "")}>
                        <span className="sh-block-tag">
                          <span>Initials · P1</span>
                          <span className="sh-block-pill">INIT</span>
                        </span>
                      </div>
                      <div className={"sh-block-sig " + (blocksLocked ? "is-locked" : "")}>
                        <span className="sh-block-tag">
                          <span>Full Signature</span>
                          <span className="sh-block-pill">SIGN</span>
                        </span>
                      </div>
                    </div>

                    <div className="sh-doc-foot sh-ghost">
                      <span>Page 1 of 1</span>
                      <span>signing.co.za · ZA</span>
                    </div>
                  </div>

                  <div
                    className="sh-layer sh-layer-overlay sh-layer-fill sh-doc-frame"
                    style={{
                      opacity: fillIn.toFixed(3),
                      transform:
                        "translate3d(" +
                        fillTx.toFixed(1) +
                        "px, " +
                        fillTy.toFixed(1) +
                        "px, 0) scale(" +
                        fillScale.toFixed(4) +
                        ")",
                    }}
                    aria-hidden="true"
                  >
                    <div className="sh-doc-head sh-ghost">
                      <div className="sh-doc-head-left">
                        <div style={{ width: 26, height: 26 }} />
                        <div>
                          <div className="sh-doc-org">Thought (Pty) Ltd</div>
                          <div className="sh-doc-ref">DOC-2026-001284</div>
                        </div>
                      </div>
                      <span className="sh-doc-status">DRAFT</span>
                    </div>
                    <div className="sh-doc-title-block sh-ghost">
                      <h2>Employment Contract Renewal</h2>
                      <p className="sh-doc-subtitle">Fixed-term renewal agreement · Republic of South Africa</p>
                    </div>
                    <div className="sh-doc-clauses sh-ghost">
                      <p><strong>1. Renewal Period.</strong> The Employer renews the Employee’s appointment for twelve (12) months commencing on the Start Date recorded below.</p>
                      <p><strong>2. Role &amp; Location.</strong> Operations Specialist, Johannesburg, Gauteng, reporting to Operations Management.</p>
                      <p><strong>3. Notice &amp; Terms.</strong> Governed by South African labour law and mutual written notice as specified below.</p>
                    </div>

                    <div className="sh-slot-grid">
                      <div className="sh-fill-slot">Sipho Dlamini</div>
                      <div className="sh-fill-slot sh-fill-mono">900418 5123 08 4</div>
                      <div className="sh-fill-slot">01 January 2027</div>
                      <div className="sh-fill-slot">30 calendar days</div>
                    </div>

                    <div className="sh-sig-row sh-ghost">
                      <div className="sh-sig-draft" />
                      <div className="sh-sig-draft" />
                    </div>
                    <div className="sh-doc-foot sh-ghost">
                      <span>Page 1 of 1</span>
                      <span>signing.co.za · ZA</span>
                    </div>
                  </div>

                  <div
                    className="sh-layer sh-layer-overlay sh-layer-sign sh-doc-frame"
                    style={{
                      opacity: signIn.toFixed(3),
                      transform: "translate3d(" + signTx.toFixed(1) + "px, " + signTy.toFixed(1) + "px, 0)",
                    }}
                    aria-hidden="true"
                  >
                    <div className="sh-doc-head sh-ghost">
                      <div className="sh-doc-head-left">
                        <div style={{ width: 26, height: 26 }} />
                        <div>
                          <div className="sh-doc-org">Thought (Pty) Ltd</div>
                          <div className="sh-doc-ref">DOC-2026-001284</div>
                        </div>
                      </div>
                      <span className="sh-doc-status">DRAFT</span>
                    </div>
                    <div className="sh-doc-title-block sh-ghost">
                      <h2>Employment Contract Renewal</h2>
                      <p className="sh-doc-subtitle">Fixed-term renewal agreement · Republic of South Africa</p>
                    </div>
                    <div className="sh-doc-clauses sh-ghost">
                      <p><strong>1. Renewal Period.</strong> The Employer renews the Employee’s appointment for twelve (12) months commencing on the Start Date recorded below.</p>
                      <p><strong>2. Role &amp; Location.</strong> Operations Specialist, Johannesburg, Gauteng, reporting to Operations Management.</p>
                      <p><strong>3. Notice &amp; Terms.</strong> Governed by South African labour law and mutual written notice as specified below.</p>
                    </div>
                    <div className="sh-slot-grid sh-ghost">
                      <div className="sh-slot-draft" />
                      <div className="sh-slot-draft" />
                      <div className="sh-slot-draft" />
                      <div className="sh-slot-draft" />
                    </div>

                    <div className="sh-sig-row">
                      <div className="sh-sign-box">
                        <svg className="sh-sig-svg" viewBox="0 0 110 44" fill="none">
                          <path
                            d="M28 13 C14 11, 10 22, 22 25 C34 28, 30 38, 14 36 M48 11 L43 36 M48 12 C64 10, 74 18, 68 29 C63 36, 52 37, 43 36"
                            stroke="#112034"
                            strokeWidth="2.8"
                            strokeLinecap="round"
                            strokeLinejoin="round"
                            strokeDasharray="220"
                            strokeDashoffset={(220 * (1 - initialsDraw)).toFixed(1)}
                          />
                        </svg>
                      </div>
                      <div className="sh-sign-box">
                        <svg className="sh-sig-svg" viewBox="0 0 280 44" fill="none">
                          <path
                            d="M24 12 C10 10, 8 21, 20 24 C32 27, 27 37, 11 35 C22 33, 33 27, 39 22 C41 26, 39 33, 44 33 C49 33, 55 23, 58 19 C57 26, 55 37, 53 41 C58 29, 64 21, 70 21 C74 21, 73 30, 79 30 C84 30, 89 14, 92 9 C90 19, 87 30, 91 31 C96 32, 102 22, 107 23 C112 24, 111 31, 118 30 M134 11 L128 34 M134 12 C152 9, 161 18, 154 28 C148 35, 136 35, 128 34 C143 33, 159 24, 166 13 C162 24, 161 32, 168 32 C175 32, 181 23, 186 24 C190 25, 188 32, 195 31 C201 30, 206 23, 211 25 C215 27, 216 31, 224 29 C232 27, 241 24, 254 26"
                            stroke="#112034"
                            strokeWidth="2.4"
                            strokeLinecap="round"
                            strokeLinejoin="round"
                            strokeDasharray="620"
                            strokeDashoffset={(620 * (1 - fullSigDraw)).toFixed(1)}
                          />
                        </svg>
                        <span className="sh-sig-meta" style={{ opacity: fullSigDraw > 0.7 ? 1 : 0 }}>
                          Signed · 21 Dec 2026
                        </span>
                      </div>
                    </div>

                    <div className="sh-doc-foot sh-ghost">
                      <span>Page 1 of 1</span>
                      <span>signing.co.za · ZA</span>
                    </div>
                  </div>

                  <div
                    className="sh-layer sh-layer-overlay sh-layer-seal"
                    style={{
                      opacity: sealIn.toFixed(3),
                      transform: "translate3d(" + sealTx.toFixed(1) + "px, " + sealTy.toFixed(1) + "px, 0)",
                    }}
                    aria-hidden="true"
                  >
                    <div
                      className="sh-seal-badge"
                      style={{
                        transform: "scale(" + sealScale.toFixed(4) + ") rotate(" + sealRot.toFixed(2) + "deg)",
                      }}
                    >
                      <div className="sh-seal-icon">
                        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round">
                          <rect x="4" y="11" width="16" height="10" rx="2" />
                          <path d="M8 11V7a4 4 0 0 1 8 0v4" />
                        </svg>
                      </div>
                      <div>
                        <div className="sh-seal-title">Sealed · Verified</div>
                        <div className="sh-seal-hash">SHA-256 e3b0c442…9a8f1b2c</div>
                      </div>
                    </div>

                    <div className="sh-audit-strip">
                      <span className="sh-audit-ok">✓ ECT Act Audit Locked</span>
                      <span>Sealed · 21 Dec 2026 · SAST</span>
                    </div>
                  </div>

                  <div
                    className="sh-dog-float"
                    style={{
                      opacity: watchdogOp.toFixed(3),
                      transform: "translate3d(" + (px * 16).toFixed(1) + "px, " + ((1 - watchdogOp) * 20 + py * 12).toFixed(1) + "px, 0)",
                    }}
                    aria-hidden={watchdogOp < 0.2}
                  >
                    <img
                      className="sh-dog-float-img"
                      src="/toolkit/brand/dogs/dog-watchdog-inspecting-512.png"
                      alt="Watchdog inspecting document fields"
                      width={104}
                      height={104}
                    />
                    <div className="sh-dog-bubble">
                      <div className="sh-dog-name">Watchdog</div>
                      <p className="sh-dog-quote">“All required fields checked — nothing missing before you send.”</p>
                    </div>
                  </div>

                  <div
                    className="sh-dog-float"
                    style={{
                      opacity: conciergeOp.toFixed(3),
                      transform: "translate3d(" + (px * 16).toFixed(1) + "px, " + ((1 - conciergeOp) * 20 + py * 12).toFixed(1) + "px, 0)",
                    }}
                    aria-hidden={conciergeOp < 0.2}
                  >
                    <img
                      className="sh-dog-float-img"
                      src="/toolkit/brand/dogs/dog-concierge-512.png"
                      alt="Signing Concierge guiding the signer"
                      width={104}
                      height={104}
                    />
                    <div className="sh-dog-bubble">
                      <div className="sh-dog-name">Signing Concierge</div>
                      <p className="sh-dog-quote">“Initials on page 1, full signature at the bottom — done in seconds.”</p>
                    </div>
                  </div>

                  <div
                    className="sh-dog-float"
                    style={{
                      opacity: guardianOp.toFixed(3),
                      transform: "translate3d(" + (px * 16).toFixed(1) + "px, " + ((1 - guardianOp) * 20 + py * 12).toFixed(1) + "px, 0)",
                    }}
                    aria-hidden={guardianOp < 0.2}
                  >
                    <img
                      className="sh-dog-float-img"
                      src="/toolkit/brand/dogs/dog-guardian-verifying-512.png"
                      alt="Seal Guardian confirming tamper-evident seal"
                      width={104}
                      height={104}
                    />
                    <div className="sh-dog-bubble">
                      <div className="sh-dog-name">Seal Guardian</div>
                      <p className="sh-dog-quote">“Tamper-evident seal locked — any edit breaks the fingerprint.”</p>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section id="helpers" className="sh-section">
          <div className="sh-section-head">
            <p className="sh-section-kicker">Four quiet helpers</p>
            <h2 className="sh-section-title">Clear guidance at every moment of the agreement</h2>
            <p className="sh-section-sub">
              Friendly companions keep senders and signers informed in plain language—from checking fields before dispatch to confirming the final seal.
            </p>
          </div>

          <div className="sh-dogs-grid">
            <article className="sh-dog-card">
              <div className="sh-dog-stage">
                <img
                  className="sh-dog-card-img"
                  src="/toolkit/brand/dogs/dog-watchdog-inspecting-512.png"
                  alt="Watchdog — Rhodesian Ridgeback"
                  width={148}
                  height={148}
                  loading="lazy"
                />
              </div>
              <h3 className="sh-dog-role">Watchdog</h3>
              <p className="sh-dog-breed">Rhodesian Ridgeback</p>
              <p className="sh-dog-line">
                Spots missing clauses, blank required slots, and expiry dates before a signing link leaves your desk.
              </p>
            </article>

            <article className="sh-dog-card">
              <div className="sh-dog-stage">
                <img
                  className="sh-dog-card-img"
                  src="/toolkit/brand/dogs/dog-rescue-nudging-512.png"
                  alt="Rescue Dog — St. Bernard"
                  width={148}
                  height={148}
                  loading="lazy"
                />
              </div>
              <h3 className="sh-dog-role">Rescue Dog</h3>
              <p className="sh-dog-breed">St. Bernard</p>
              <p className="sh-dog-line">
                Sends a calm, timely reminder when a signing link sits unopened so renewals never quietly expire.
              </p>
            </article>

            <article className="sh-dog-card">
              <div className="sh-dog-stage">
                <img
                  className="sh-dog-card-img"
                  src="/toolkit/brand/dogs/dog-concierge-512.png"
                  alt="Signing Concierge — Golden Retriever"
                  width={148}
                  height={148}
                  loading="lazy"
                />
              </div>
              <h3 className="sh-dog-role">Signing Concierge</h3>
              <p className="sh-dog-breed">Golden Retriever</p>
              <p className="sh-dog-line">
                Welcomes signers and guides them cleanly through initials, signatures, and completion on phone or desktop.
              </p>
            </article>

            <article className="sh-dog-card">
              <div className="sh-dog-stage">
                <img
                  className="sh-dog-card-img"
                  src="/toolkit/brand/dogs/dog-guardian-verifying-512.png"
                  alt="Seal Guardian — German Shepherd"
                  width={148}
                  height={148}
                  loading="lazy"
                />
              </div>
              <h3 className="sh-dog-role">Seal Guardian</h3>
              <p className="sh-dog-breed">German Shepherd</p>
              <p className="sh-dog-line">
                Confirms the cryptographic fingerprint and ECT Act audit record once every party has signed.
              </p>
            </article>
          </div>
        </section>

        <section id="trust" className="sh-trust-band">
          <div className="sh-section">
            <div className="sh-section-head">
              <p className="sh-section-kicker">Built for South African trust</p>
              <h2 className="sh-section-title">Practical signing infrastructure, open by default</h2>
              <p className="sh-section-sub">
                Designed around South African workflows, hosted in Cape Town (<span className="sh-mono">af-south-1</span>), and open-sourced under MIT.
              </p>
            </div>

            <div className="sh-trust-grid">
              <article className="sh-trust-card">
                <span className="sh-trust-num">01 · SIGNING LINKS</span>
                <h3>Send a link, get it signed</h3>
                <p>
                  Share compact <span className="sh-mono">signing.co.za/s/…</span> links with separate Initials and Full Signature blocks that feel effortless on any phone or PC.
                </p>
              </article>

              <article className="sh-trust-card">
                <span className="sh-trust-num">02 · TRANSPARENCY</span>
                <h3>Open-source MIT transparency</h3>
                <p>
                  Built by Thought (Pty) Ltd with an ECT Act-ready append-only audit trail and inspectable source code.
                </p>
                <div className="sh-trust-links">
                  <a
                    className="sh-chip-link"
                    href="https://github.com/thoughtful-za/signing"
                    target="_blank"
                    rel="noreferrer"
                  >
                    github.com/thoughtful-za/signing
                  </a>
                  <a className="sh-chip-link" href="/whitepaper">
                    /whitepaper
                  </a>
                </div>
              </article>

              <article className="sh-trust-card">
                <span className="sh-trust-num">03 · DEVELOPERS</span>
                <h3>API &amp; Embed-first</h3>
                <p>
                  Automate templates, packages, and embedded signing via <span className="sh-mono">https://s.thought.bz</span> and drop-in <span className="sh-mono">embed.js</span>.
                </p>
                <div className="sh-trust-links">
                  <a className="sh-chip-link" href="/docs">/docs</a>
                  <a className="sh-chip-link" href="/docs.md">/docs.md</a>
                  <a className="sh-chip-link" href="/llms.txt">/llms.txt</a>
                  <a className="sh-chip-link" href="/openapi.json">/openapi.json</a>
                </div>
              </article>
            </div>
          </div>
        </section>

        <section className="sh-section">
          <div className="sh-cta-box">
            <div>
              <h2>Ready to send your first agreement?</h2>
              <p>
                Create an account to prepare templates, send short signing links, and receive sealed PDFs with a clear audit trail.
              </p>
            </div>
            <div className="sh-cta-actions">
              <Link className="sh-btn sh-btn-seal" to={user ? "/app" : "/signup"}>
                {user ? "Open Workspace" : "Get started"}
              </Link>
              <a className="sh-btn sh-btn-on-dark" href="/docs">
                Explore API Docs
              </a>
              <a className="sh-btn sh-btn-on-dark" href="/toolkit/ui">
                UI Toolkit
              </a>
            </div>
          </div>
        </section>
      </main>

      <footer className="sh-footer">
        <div className="sh-footer-inner">
          <div className="sh-footer-meta">
            Thought (Pty) Ltd · MIT Open Source ·{" "}
            <a href="https://github.com/thoughtful-za/signing" target="_blank" rel="noreferrer">
              github.com/thoughtful-za/signing
            </a>
          </div>
          <nav className="sh-footer-links" aria-label="Footer">
            <a href="/docs">API Docs</a>
            <a href="/docs.md">Markdown</a>
            <a href="/llms.txt">llms.txt</a>
            <a href="/openapi.json">OpenAPI</a>
            <a href="/whitepaper">Whitepaper</a>
            <a href="/toolkit/ui">UI Toolkit</a>
          </nav>
        </div>
      </footer>
    </div>
  );
}
