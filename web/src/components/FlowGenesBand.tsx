import { useState } from "react";
import "./FlowGenesBand.css";

type PhaseKey = "signing" | "sealing" | "paying";

type FlowStep = {
  id: number;
  num: string;
  label: string;
  phase: PhaseKey;
  phaseLabel: string;
  dogName: string;
  dogImg: string;
  headline: string;
  detail: string;
  artifact: string;
};

type PhaseMeta = {
  key: PhaseKey;
  label: string;
  subtitle: string;
  dogName: string;
  dogRole: string;
  dogImg: string;
  stepIds: number[];
};

const PHASES: PhaseMeta[] = [
  {
    key: "signing",
    label: "Signing",
    subtitle: "Draft, structure, send & capture legally binding signatures",
    dogName: "Signing Concierge",
    dogRole: "Guides every clause & signature",
    dogImg: "/toolkit/brand/dogs/dog-concierge-512.png",
    stepIds: [0, 1, 2, 3],
  },
  {
    key: "sealing",
    label: "Sealing",
    subtitle: "Cryptographic AATL proof & tamper-evident ledger",
    dogName: "Seal Guardian",
    dogRole: "Locks SHA-256 & ECT Act proof",
    dogImg: "/toolkit/brand/dogs/dog-guardian-512.png",
    stepIds: [4],
  },
  {
    key: "paying",
    label: "Paying",
    subtitle: "Automated invoicing, EFT/PayShap collection & reporting",
    dogName: "Rescue Dog",
    dogRole: "Tracks invoices & reconciles cash",
    dogImg: "/toolkit/brand/dogs/dog-rescue-512.png",
    stepIds: [5, 6, 7],
  },
];

const STEPS: FlowStep[] = [
  {
    id: 0,
    num: "01",
    label: "Agreement",
    phase: "signing",
    phaseLabel: "Signing",
    dogName: "Signing Concierge",
    dogImg: "/toolkit/brand/dogs/dog-concierge-512.png",
    headline: "Start from any commercial or staff agreement",
    detail:
      "Import an existing contract or draft one cleanly inside Signing.co.za with South African legal clauses, party details, and commercial terms ready for structure.",
    artifact: "master-service-agreement.docx -> structured clauses",
  },
  {
    id: 1,
    num: "02",
    label: "Templatize",
    phase: "signing",
    phaseLabel: "Signing",
    dogName: "Signing Concierge",
    dogImg: "/toolkit/brand/dogs/dog-concierge-512.png",
    headline: "Turn static text into reusable fillable blocks",
    detail:
      "AI genes map repeating fields—names, SA ID numbers, dates, amounts, and page initials—into validated templates your team or API can trigger in milliseconds.",
    artifact: "tpl_za_msa_v4 · 14 validated field slots",
  },
  {
    id: 2,
    num: "03",
    label: "Finalize",
    phase: "signing",
    phaseLabel: "Signing",
    dogName: "Signing Concierge",
    dogImg: "/toolkit/brand/dogs/dog-concierge-512.png",
    headline: "Lock approved terms and pre-fill known values",
    detail:
      "Verify required fields, lock commercial schedules, and apply company-side auto-sign where authorised before generating the client's short signing link.",
    artifact: "signing.co.za/s/k8m2p · terms locked",
  },
  {
    id: 3,
    num: "04",
    label: "Client Sign",
    phase: "signing",
    phaseLabel: "Signing",
    dogName: "Signing Concierge",
    dogImg: "/toolkit/brand/dogs/dog-concierge-512.png",
    headline: "Frictionless mobile or desktop signing",
    detail:
      "Your client opens the link on any device, reviews highlighted clauses, initials each page, and signs with full SAST timestamp and session verification.",
    artifact: "Signed · 2026-12-22 14:18 SAST · IP verified",
  },
  {
    id: 4,
    num: "05",
    label: "Tamperproof Seal",
    phase: "sealing",
    phaseLabel: "Sealing",
    dogName: "Seal Guardian",
    dogImg: "/toolkit/brand/dogs/dog-guardian-512.png",
    headline: "Cryptographic AATL seal & audit certificate",
    detail:
      "Seal Guardian embeds an AATL-trusted digital certificate and SHA-256 hash into the PDF. Any single-byte edit immediately breaks verification.",
    artifact: "SHA-256 9f86d081...e4b7c21a · ECT Act compliant",
  },
  {
    id: 5,
    num: "06",
    label: "Invoice Client",
    phase: "paying",
    phaseLabel: "Paying",
    dogName: "Rescue Dog",
    dogImg: "/toolkit/brand/dogs/dog-rescue-512.png",
    headline: "Signed terms flow straight into a ZAR invoice",
    detail:
      "Commercial amounts, VAT lines, and payment references extracted from the sealed agreement generate an accurate tax invoice with zero manual re-keying.",
    artifact: "INV-2026-1048 · R 48,300.00 incl. VAT",
  },
  {
    id: 6,
    num: "07",
    label: "Payment Collection",
    phase: "paying",
    phaseLabel: "Paying",
    dogName: "Rescue Dog",
    dogImg: "/toolkit/brand/dogs/dog-rescue-512.png",
    headline: "Collect EFT & PayShap with live bank matching",
    detail:
      "Rescue Dog monitors incoming bank references and nudges overdue balances gently, automatically marking agreements paid the moment funds clear.",
    artifact: "PayShap / EFT matched · Ref SIGN-1048 · Cleared",
  },
  {
    id: 7,
    num: "08",
    label: "Report",
    phase: "paying",
    phaseLabel: "Paying",
    dogName: "Rescue Dog",
    dogImg: "/toolkit/brand/dogs/dog-rescue-512.png",
    headline: "Audit-ready revenue, renewal & compliance view",
    detail:
      "Export sealed PDFs, payment proofs, and contract expiry dates into one live ledger—keeping finance, legal, and operations in lockstep.",
    artifact: "100% sealed & settled · renewal alert set",
  },
];

const NODE_X = [78, 224, 370, 516, 668, 822, 970, 1118];

export function FlowGenesBand() {
  const [activeId, setActiveId] = useState<number>(4);
  const activeStep = STEPS[activeId];
  const progressPct = Math.round(((activeId + 1) / STEPS.length) * 100);
  const activeClipWidth = Math.round(NODE_X[activeId] + 22);

  function goPrev() {
    setActiveId((prev) => (prev === 0 ? STEPS.length - 1 : prev - 1));
  }

  function goNext() {
    setActiveId((prev) => (prev === STEPS.length - 1 ? 0 : prev + 1));
  }

  return (
    <section className="fg-band" aria-labelledby="fg-band-heading">
      <div className="fg-bg-pattern" aria-hidden="true" />
      <div className="fg-bg-glow" aria-hidden="true" />

      <div className="fg-inner">
        <header className="fg-header">
          <div className="fg-eyebrow">
            <span className="fg-eyebrow-dot" aria-hidden="true" />
            <span>AI-Native Agreement DNA</span>
          </div>
          <h2 id="fg-band-heading" className="fg-title">
            From first clause to cleared payment, woven by one intelligent strand
          </h2>
          <p className="fg-subtitle">
            Signing.co.za pairs dedicated role dogs with continuous AI genes across{" "}
            <strong>Signing</strong>, <strong>Sealing</strong>, and{" "}
            <strong>Paying</strong>. Click any step below to trace how data flows untouched from agreement to report.
          </p>
        </header>

        <div className="fg-stage-scroll">
          <div className="fg-stage">
            <svg
              className="fg-genes-svg"
              viewBox="0 0 1200 180"
              preserveAspectRatio="none"
              aria-hidden="true"
            >
              <defs>
                <linearGradient id="fg-strand-base" x1="0%" y1="0%" x2="100%" y2="0%">
                  <stop offset="0%" stopColor="#112034" stopOpacity="0.22" />
                  <stop offset="50%" stopColor="#017D47" stopOpacity="0.34" />
                  <stop offset="100%" stopColor="#38BDF8" stopOpacity="0.28" />
                </linearGradient>
                <linearGradient id="fg-strand-active" x1="0%" y1="0%" x2="100%" y2="0%">
                  <stop offset="0%" stopColor="#10B981" />
                  <stop offset="52%" stopColor="#017D47" />
                  <stop offset="78%" stopColor="#14B8A6" />
                  <stop offset="100%" stopColor="#38BDF8" />
                </linearGradient>
                <filter id="fg-glow" x="-10%" y="-40%" width="120%" height="180%">
                  <feGaussianBlur stdDeviation="4" result="blur" />
                  <feMerge>
                    <feMergeNode in="blur" />
                    <feMergeNode in="SourceGraphic" />
                  </feMerge>
                </filter>
                <clipPath id="fg-progress-clip">
                  <rect x="0" y="0" width={activeClipWidth} height="180" />
                </clipPath>
              </defs>

              <path
                className="fg-helix-bg"
                d="M 0,90 C 90,26 170,26 260,90 C 350,154 430,154 520,90 C 610,26 690,26 780,90 C 870,154 950,154 1040,90 C 1100,48 1150,48 1200,90"
                fill="none"
                stroke="url(#fg-strand-base)"
                strokeWidth="3"
              />
              <path
                className="fg-helix-bg"
                d="M 0,90 C 90,154 170,154 260,90 C 350,26 430,26 520,90 C 610,154 690,154 780,90 C 870,26 950,26 1040,90 C 1100,132 1150,132 1200,90"
                fill="none"
                stroke="url(#fg-strand-base)"
                strokeWidth="3"
              />

              {NODE_X.map((x, idx) => {
                const lit = idx <= activeId;
                return (
                  <g key={x}>
                    <line
                      x1={x}
                      y1="44"
                      x2={x}
                      y2="136"
                      className={lit ? "fg-rung is-lit" : "fg-rung"}
                    />
                    <circle
                      cx={x}
                      cy="90"
                      r={idx === activeId ? 7.5 : 4.5}
                      className={
                        idx === activeId
                          ? "fg-node is-current"
                          : lit
                            ? "fg-node is-lit"
                            : "fg-node"
                      }
                    />
                  </g>
                );
              })}

              <g clipPath="url(#fg-progress-clip)" filter="url(#fg-glow)">
                <path
                  className="fg-helix-lit fg-helix-a"
                  d="M 0,90 C 90,26 170,26 260,90 C 350,154 430,154 520,90 C 610,26 690,26 780,90 C 870,154 950,154 1040,90 C 1100,48 1150,48 1200,90"
                  fill="none"
                  stroke="url(#fg-strand-active)"
                  strokeWidth="3.5"
                />
                <path
                  className="fg-helix-lit fg-helix-b"
                  d="M 0,90 C 90,154 170,154 260,90 C 350,26 430,26 520,90 C 610,154 690,154 780,90 C 870,26 950,26 1040,90 C 1100,132 1150,132 1200,90"
                  fill="none"
                  stroke="url(#fg-strand-active)"
                  strokeWidth="3.5"
                />
              </g>
            </svg>

            <div className="fg-phases" role="group" aria-label="Signing, Sealing, and Paying workflow">
              {PHASES.map((phase) => {
                const phaseActive = activeStep.phase === phase.key;
                const phaseSteps = phase.stepIds.map((id) => STEPS[id]);
                const cardClass = [
                  "fg-phase-card",
                  "fg-phase-" + phase.key,
                  phaseActive ? "is-active" : "",
                ]
                  .filter(Boolean)
                  .join(" ");

                return (
                  <div key={phase.key} className={cardClass}>
                    <div className="fg-phase-head">
                      <div className="fg-phase-dog-wrap">
                        <img
                          className="fg-phase-dog"
                          src={phase.dogImg}
                          alt={phase.dogName}
                          width={60}
                          height={60}
                          loading="lazy"
                        />
                      </div>
                      <div className="fg-phase-meta">
                        <div className="fg-phase-badge-row">
                          <span className="fg-phase-pill">{phase.label}</span>
                          <span className="fg-phase-dog-label">{phase.dogName}</span>
                        </div>
                        <p className="fg-phase-sub">{phase.subtitle}</p>
                      </div>
                    </div>

                    <div className="fg-steps-row">
                      {phaseSteps.map((step, i) => {
                        const isSelected = step.id === activeId;
                        const isPassed = step.id < activeId;
                        const btnClass = [
                          "fg-step-btn",
                          isSelected ? "is-selected" : "",
                          isPassed ? "is-passed" : "",
                        ]
                          .filter(Boolean)
                          .join(" ");

                        return (
                          <div key={step.id} className="fg-step-slot">
                            <button
                              type="button"
                              className={btnClass}
                              aria-pressed={isSelected}
                              onClick={() => setActiveId(step.id)}
                            >
                              <span className="fg-step-num">{step.num}</span>
                              <span className="fg-step-label">{step.label}</span>
                            </button>
                            {i < phaseSteps.length - 1 && (
                              <span className="fg-step-arrow" aria-hidden="true">
                                →
                              </span>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        <div className="fg-detail" aria-live="polite">
          <div className="fg-detail-left">
            <div className="fg-detail-dog-ring">
              <img
                className="fg-detail-dog"
                src={activeStep.dogImg}
                alt={activeStep.dogName}
                width={56}
                height={56}
                loading="lazy"
              />
            </div>
            <div className="fg-detail-copy">
              <div className="fg-detail-tags">
                <span className="fg-detail-step-num">Step {activeStep.num} / 08</span>
                <span className={"fg-detail-phase fg-phase-tag-" + activeStep.phase}>
                  {activeStep.phaseLabel}
                </span>
                <span className="fg-detail-companion">with {activeStep.dogName}</span>
              </div>
              <h3 className="fg-detail-headline">{activeStep.headline}</h3>
              <p className="fg-detail-text">{activeStep.detail}</p>
            </div>
          </div>

          <div className="fg-detail-right">
            <div className="fg-detail-artifact">
              <span className="fg-artifact-dot" aria-hidden="true" />
              <code>{activeStep.artifact}</code>
            </div>
            <div className="fg-detail-progress" aria-hidden="true">
              <div
                className="fg-detail-progress-fill"
                style={{ width: progressPct + "%" }}
              />
            </div>
            <div className="fg-detail-nav">
              <button
                type="button"
                className="fg-nav-btn"
                onClick={goPrev}
                aria-label="Previous step"
              >
                ← Previous
              </button>
              <button
                type="button"
                className="fg-nav-btn fg-nav-btn-primary"
                onClick={goNext}
                aria-label="Next step"
              >
                Next →
              </button>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
