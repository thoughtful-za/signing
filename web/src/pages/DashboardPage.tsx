import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { EmptyState, GuideBanner, StatusBadge } from "../components/AppUI";
import { Business, User } from "../types";

type BizSummary = {
  activeMembers?: number;
  templates?: number;
  documentsSigned?: number;
  sentPackages?: number;
  activeApiKeys?: number;
};

function isCount(n: number | undefined): n is number {
  return typeof n === "number" && Number.isFinite(n);
}

// The space glyph in the site font is very narrow (about 2px at this size), so
// the number and its label looked joined. Keep a real space for screen readers
// and copy/paste, and add a visible gap before the label.
function CountText({ n, label }: { n: number; label: string }) {
  return (
    <>
      <span className="sa-biz-count-num">{n}</span>{" "}
      <span className="sa-biz-count-label">{label}</span>
    </>
  );
}

function SummaryLine({ stats, loaded, bizId }: { stats: BizSummary | undefined; loaded: boolean; bizId: string }) {
  const [hint, setHint] = useState<"" | "members" | "keys">("");
  if (!loaded) return <p className="sa-card-sub" style={{ marginBottom: 0 }}>Loading workspace summary…</p>;
  if (!stats) return null;
  const items: { key: string; n: number; label: string; hint?: string; which?: "members" | "keys" }[] = [];
  if (isCount(stats.activeMembers)) {
    items.push({
      key: "members",
      n: stats.activeMembers,
      label: stats.activeMembers === 1 ? "active team member" : "active team members",
      hint: "Signed in during the past 30 days",
      which: "members",
    });
  }
  if (isCount(stats.templates)) {
    items.push({ key: "templates", n: stats.templates, label: stats.templates === 1 ? "template" : "templates" });
  }
  if (isCount(stats.documentsSigned)) {
    items.push({
      key: "signed",
      n: stats.documentsSigned,
      label: stats.documentsSigned === 1 ? "document signed" : "documents signed",
    });
  }
  if (isCount(stats.activeApiKeys)) {
    items.push({
      key: "keys",
      n: stats.activeApiKeys,
      label: stats.activeApiKeys === 1 ? "active API key" : "active API keys",
      hint: "Used in the past 7 days",
      which: "keys",
    });
  }
  const open = items.find((it) => it.which && it.which === hint);
  return (
    <>
      <ul className="sa-card-sub sa-biz-counts" style={{ marginBottom: 0 }}>
        {items.map((it) => (
          <li className="sa-biz-count" key={it.key}>
            {it.which ? (
              <button
                type="button"
                className="sa-count-hint-btn"
                aria-expanded={hint === it.which}
                aria-controls={`${bizId}-${it.which}-hint`}
                onClick={() => setHint(hint === it.which ? "" : it.which!)}
                onKeyDown={(e) => {
                  if (e.key === "Escape") setHint("");
                }}
              >
                <CountText n={it.n} label={it.label} />
              </button>
            ) : (
              <span>
                <CountText n={it.n} label={it.label} />
              </span>
            )}
          </li>
        ))}
      </ul>
      {open && (
        <p id={`${bizId}-${open.which}-hint`} className="sa-count-hint-text" role="note">
          <CountText n={open.n} label={open.label} />: {open.hint}
        </p>
      )}
    </>
  );
}

export function DashboardPage({
  user,
  businesses,
  businessesLoading,
  businessesError,
  onReloadBusinesses,
}: {
  user: User;
  businesses: Business[];
  businessesLoading: boolean;
  businessesError: string;
  onReloadBusinesses: () => void;
}) {
  const [summaries, setSummaries] = useState<Record<string, BizSummary>>({});
  const [statsLoaded, setStatsLoaded] = useState(false);

  useEffect(() => {
    onReloadBusinesses();
    // Reload once when the dashboard opens, so a setting saved in a workspace is shown.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    let cancelled = false;
    if (businessesLoading) return;
    if (businesses.length === 0) {
      setSummaries({});
      setStatsLoaded(true);
      return;
    }
    setStatsLoaded(false);
    Promise.all(
      businesses.map(async (b) => {
        try {
          const summary = await api<BizSummary>(`/api/v1/businesses/${b.id}/summary`);
          return [b.id, summary] as const;
        } catch {
          return [b.id, {}] as const;
        }
      }),
    ).then((entries) => {
      if (cancelled) return;
      const map: Record<string, BizSummary> = {};
      for (const [id, summary] of entries) {
        map[id] = summary;
      }
      setSummaries(map);
      setStatsLoaded(true);
    });
    return () => {
      cancelled = true;
    };
  }, [businesses, businessesLoading]);

  const firstName = (user.fullName || "").trim().split(/\s+/)[0] || "there";
  const firstBiz = businesses[0] || null;
  const totalTemplates = Object.values(summaries).reduce((acc, s) => acc + (s.templates || 0), 0);
  const totalSent = Object.values(summaries).reduce((acc, s) => acc + (s.sentPackages || 0), 0);

  const contactDone = Boolean(user.emailVerified && user.phoneVerified);
  const totpDone = Boolean(user.totpEnabled);
  const bizDone = businesses.length > 0;
  const templateDone = statsLoaded && totalTemplates > 0;
  const sentDone = statsLoaded && totalSent > 0;

  const steps = [
    {
      id: "verify",
      done: contactDone,
      title: "Verify your email and WhatsApp",
      desc: "Confirm both contact channels so we can verify your identity and alert you.",
      actionLabel: "Verify now",
      to: "/verify",
    },
    {
      id: "2fa",
      done: totpDone,
      title: "Turn on 2-step sign-in (2FA)",
      desc: "Link a free authenticator app on your phone. Required before creating a business.",
      actionLabel: "Set up 2FA",
      to: "/app/security",
    },
    {
      id: "business",
      done: bizDone,
      title: "Create your first business",
      desc: "A Business holds your company templates, team members, and signed documents.",
      actionLabel: "Create a business",
      to: "/app/businesses/new",
    },
    {
      id: "template",
      done: templateDone,
      title: "Make a document template",
      desc: "Set up a reusable contract or form with fields for initials, dates, and signatures.",
      actionLabel: firstBiz ? "Open templates" : "Create a business first",
      to: firstBiz ? `/app/b/${firstBiz.id}?tab=templates` : "/app/businesses/new",
    },
    {
      id: "send",
      done: sentDone,
      title: "Send your first document",
      desc: "Bundle one or more templates into a signing package and share the short link.",
      actionLabel: firstBiz ? "Open packages" : "Create a business first",
      to: firstBiz ? `/app/b/${firstBiz.id}?tab=docs` : "/app/businesses/new",
    },
  ];

  const completedCount = steps.filter((s) => s.done).length;
  const nextStep = steps.find((s) => !s.done) || null;
  const pct = Math.round((completedCount / steps.length) * 100);

  return (
    <>
      <GuideBanner
        title={`Welcome, ${firstName}`}
        description={
          !businessesLoading && businesses.length === 0
            ? "Every document you have signed using your verified email or WhatsApp number stays under Signed documents forever. You do not need a business to view or download them."
            : "This is your home base on Signing.co.za. Pick a business workspace below, or follow the checklist to send your first signable document."
        }
        role={completedCount === steps.length ? "concierge-celebrating" : "concierge"}
        badge={
          businesses.length > 0 ? (
            <StatusBadge tone={totpDone ? "enabled" : "pending"}>
              {totpDone ? "2FA active" : "2FA not set up yet"}
            </StatusBadge>
          ) : undefined
        }
        actions={
          !businessesLoading && businesses.length === 0 ? (
            <Link className="sa-btn sa-btn-primary" to="/app/signed">
              Open signed documents
            </Link>
          ) : nextStep ? (
            <>
              <Link className="sa-btn sa-btn-primary" to={nextStep.to}>
                {nextStep.actionLabel}
              </Link>
              {firstBiz && (
                <Link className="sa-btn sa-btn-secondary" to={`/app/b/${firstBiz.id}`}>
                  Open {firstBiz.name}
                </Link>
              )}
            </>
          ) : (
            <Link className="sa-btn sa-btn-primary" to="/app/businesses/new">
              + Create another business
            </Link>
          )
        }
      />

      {businessesError && (
        <div className="sa-notice sa-notice-error" role="alert">
          <div>
            <strong>Could not load your businesses.</strong> {businessesError}. Try refreshing the
            list.
            <div style={{ marginTop: 10 }}>
              <button
                className="sa-btn sa-btn-secondary sa-btn-sm"
                type="button"
                onClick={onReloadBusinesses}
              >
                Try again
              </button>
            </div>
          </div>
        </div>
      )}

      {businesses.length > 0 && (
        <section className="sa-card">
          <div className="sa-between">
            <div>
              <h2 className="sa-card-title">Signed documents</h2>
              <p className="sa-card-sub" style={{ marginBottom: 0 }}>
                Documents you have signed stay here. You can open or download the finished PDF.
              </p>
            </div>
            <Link className="sa-btn sa-btn-secondary sa-btn-sm" to="/app/signed">
              Open signed documents
            </Link>
          </div>
        </section>
      )}

      <div className={!businessesLoading && businesses.length === 0 ? undefined : "sg-m3-supporting-pane"}>
        <section className="sa-card" aria-labelledby="dash-biz-heading">
          <div className="sa-between" style={{ marginBottom: 14 }}>
            <div>
              <h2 id="dash-biz-heading" className="sa-card-title">
                Your businesses
              </h2>
              <p className="sa-card-sub" style={{ marginBottom: 0 }}>
                Each business has its own templates, team roles, and document history.
              </p>
            </div>
            <Link className="sa-btn sa-btn-primary sa-btn-sm" data-sg-control="dash.new_business" to="/app/businesses/new">
              + Create business
            </Link>
          </div>

          {businessesLoading ? (
            <p className="sa-card-sub" aria-live="polite">
              Loading your businesses…
            </p>
          ) : businesses.length === 0 ? (
            <EmptyState
              role="rescue-resting"
              title="Here just for your signed documents?"
              description="You do not need a business to keep or download agreements you signed. If you later want to send agreements for a company, you can create a business anytime."
              action={
                <Link
                  className="sa-btn sa-btn-secondary"
                  to={totpDone ? "/app/businesses/new" : "/app/security?next=/app/businesses/new"}
                >
                  {totpDone ? "Create a business" : "Set up 2FA to create a business"}
                </Link>
              }
            />
          ) : (
            <div className="sg-m3-feed sg-m3-feed-2">
              {businesses.map((b) => {
                const stats = summaries[b.id];
                return (
                  <article className="sa-biz-card" key={b.id}>
                    <div>
                      <div className="sa-between" style={{ marginBottom: 8 }}>
                        <h3 className="sa-card-title" style={{ marginBottom: 0 }}>
                          {b.name}
                        </h3>
                        {b.require2faAll && <StatusBadge tone="signed">2FA for all</StatusBadge>}
                      </div>
                      <SummaryLine stats={stats} loaded={statsLoaded} bizId={b.id} />
                    </div>
                    <div className="sa-row">
                      <Link className="sa-btn sa-btn-primary sa-btn-sm" data-sg-control="dash.open_business" to={`/app/b/${b.id}`}>
                        Open workspace
                      </Link>
                      <Link
                        className="sa-btn sa-btn-ghost sa-btn-sm"
                        to={`/app/b/${b.id}?tab=templates`}
                      >
                        Templates
                      </Link>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>
        {(businessesLoading || businesses.length > 0) && (

        <aside className="sa-card sg-m3-pane-sticky" aria-labelledby="dash-checklist-heading">
          <div className="sa-between" style={{ marginBottom: 8 }}>
            <h2 id="dash-checklist-heading" className="sa-card-title" style={{ marginBottom: 0 }}>
              Getting started
            </h2>
            <StatusBadge tone={completedCount === steps.length ? "signed" : "draft"}>
              {completedCount} of {steps.length} done
            </StatusBadge>
          </div>
          <p className="sa-card-sub">
            Follow these steps in order. Each step ticks off automatically once completed.
          </p>
          <div
            className="sa-progress-track"
            role="progressbar"
            aria-valuenow={pct}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-label="Getting started progress"
          >
            <div className="sa-progress-fill" style={{ width: `${pct}%` }} />
          </div>

          <ol className="sa-checklist">
            {steps.map((step, index) => {
              const isNext = nextStep?.id === step.id;
              return (
                <li
                  key={step.id}
                  className={`sa-check-item ${step.done ? "is-done" : ""} ${isNext ? "is-next" : ""}`}
                >
                  <div className="sa-check-left">
                    <span className="sa-check-num" aria-hidden="true">
                      {step.done ? "✓" : index + 1}
                    </span>
                    <div>
                      <p className="sa-check-title">{step.title}</p>
                      <p className="sa-check-desc">{step.desc}</p>
                    </div>
                  </div>
                  {!step.done && (
                    <Link
                      className={`sa-btn sa-btn-sm ${isNext ? "sa-btn-primary" : "sa-btn-secondary"}`}
                      to={step.to}
                    >
                      {step.actionLabel}
                    </Link>
                  )}
                </li>
              );
            })}
          </ol>
        </aside>
        )}
      </div>

      <section className="sa-card" aria-labelledby="dash-terms-heading">
        <h2 id="dash-terms-heading" className="sa-card-title">
          How Signing.co.za works in 3 plain terms
        </h2>
        <p className="sa-card-sub">
          Everything in your workspace fits together in this simple order.
        </p>
        <div className="sa-grid-3">
          <div className="sa-card sa-card-elevated" style={{ marginBottom: 0 }}>
            <h3 className="sa-card-title" style={{ fontSize: 16 }}>
              1. Business
            </h3>
            <p className="sa-card-sub" style={{ marginBottom: 0 }}>
              Your company space. It holds your team members, job titles, templates, and signed
              records. One account can belong to several businesses.
            </p>
          </div>
          <div className="sa-card sa-card-elevated" style={{ marginBottom: 0 }}>
            <h3 className="sa-card-title" style={{ fontSize: 16 }}>
              2. Template
            </h3>
            <p className="sa-card-sub" style={{ marginBottom: 0 }}>
              A reusable document layout (like an employment contract or quote) with fillable boxes
              for names, dates, initials, and signatures.
            </p>
          </div>
          <div className="sa-card sa-card-elevated" style={{ marginBottom: 0 }}>
            <h3 className="sa-card-title" style={{ fontSize: 16 }}>
              3. Package
            </h3>
            <p className="sa-card-sub" style={{ marginBottom: 0 }}>
              One or more templates bundled together to send to a client or staff member via a short
              link. They open, read, sign, and finish without creating an account.
            </p>
          </div>
        </div>
      </section>
    </>
  );
}
