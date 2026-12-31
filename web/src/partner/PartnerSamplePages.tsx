import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import {
  PARTNER_JOBS,
  TIER_LABELS,
  TIER_RATES,
  formatRand,
  formatWords,
  jobAmount,
  jobWords,
  type PartnerJob,
} from "./partnerSampleData";
import "./PartnerSample.css";

// ---------------------------------------------------------------------------
// In-memory sample state. Nothing is sent to the server; a reload starts over.
// ---------------------------------------------------------------------------

type PartOutcome = { kind: "confirmed" } | { kind: "changed"; text: string; note: string };
type JobOutcome =
  | { kind: "submitted"; parts: Record<string, PartOutcome> }
  | { kind: "rejected"; advice: string };

let outcomes: Record<string, JobOutcome> = {};
const listeners = new Set<() => void>();

function setOutcome(jobId: string, outcome: JobOutcome) {
  outcomes = { ...outcomes, [jobId]: outcome };
  listeners.forEach((l) => l());
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
}

function useOutcomes() {
  return useSyncExternalStore(subscribe, () => outcomes, () => outcomes);
}

// Example history for the dashboard. Every figure here is made up for the sample.
const EXAMPLE_HISTORY = {
  jobsDoneThisMonth: 18,
  wordsReviewedThisMonth: 12480,
  incomeThisMonth: 9864.5,
  incomeLastMonth: 8215,
  avgTurnaroundHours: 19,
  months: [
    { label: "Jul", amount: 4120 },
    { label: "Aug", amount: 5380 },
    { label: "Sep", amount: 6240 },
    { label: "Oct", amount: 7010 },
    { label: "Nov", amount: 8215 },
    { label: "Dec", amount: 9864.5 },
  ],
};

// ---------------------------------------------------------------------------
// Shared bits
// ---------------------------------------------------------------------------

function useDesktopOnly() {
  const query = "(min-width: 1024px)";
  const [ok, setOk] = useState(() => (typeof window === "undefined" ? true : window.matchMedia(query).matches));
  useEffect(() => {
    const mq = window.matchMedia(query);
    const onChange = () => setOk(mq.matches);
    onChange();
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);
  return ok;
}

function useSampleHead(title: string) {
  useEffect(() => {
    const prevTitle = document.title;
    document.title = title;
    let meta = document.querySelector<HTMLMetaElement>('meta[name="robots"]');
    const created = !meta;
    const prev = meta?.getAttribute("content") ?? null;
    if (!meta) {
      meta = document.createElement("meta");
      meta.setAttribute("name", "robots");
      document.head.appendChild(meta);
    }
    meta.setAttribute("content", "noindex, nofollow");
    return () => {
      document.title = prevTitle;
      if (created) meta?.remove();
      else if (prev !== null) meta?.setAttribute("content", prev);
    };
  }, [title]);
}

function PartnerHeader() {
  return (
    <header className="lp-header">
      <Link className="lp-brand" to="/partner/sample" aria-label="Signing.co.za legal partner sample dashboard">
        <img src="/toolkit/brand/signing-icon-white.svg" alt="" width={40} height={40} />
        <span>
          Signing<span className="lp-brand-tld">.co.za</span>
        </span>
      </Link>
      <span className="lp-sample-pill">Sample with example data</span>
      <div className="lp-partner-logo" aria-label="Legal partner logo placeholder">
        Legal partner logo
      </div>
    </header>
  );
}

function DesktopOnlyNotice() {
  return (
    <div className="lp-root">
      <PartnerHeader />
      <main className="lp-desktop-only" role="status">
        <h1>Open this on a computer</h1>
        <p>The legal partner review sample is made for a desktop screen. Open this page on a computer to try it.</p>
      </main>
    </div>
  );
}

function TierPill({ tier }: { tier: PartnerJob["tier"] }) {
  return <span className={"lp-tier lp-tier-" + tier}>{TIER_LABELS[tier]}</span>;
}

function pendingJobs(state: Record<string, JobOutcome>) {
  return PARTNER_JOBS.filter((j) => !state[j.id]);
}

// ---------------------------------------------------------------------------
// Dashboard
// ---------------------------------------------------------------------------

export function PartnerSampleDashboard() {
  useSampleHead("Legal partner review sample | Signing.co.za");
  const desktop = useDesktopOnly();
  const state = useOutcomes();
  if (!desktop) return <DesktopOnlyNotice />;

  const pending = pendingJobs(state);
  const doneNow = PARTNER_JOBS.filter((j) => state[j.id]);
  const wordsWaiting = pending.reduce((n, j) => n + jobWords(j), 0);
  const amountWaiting = pending.reduce((n, j) => n + jobAmount(j), 0);
  const doneWords = doneNow.reduce((n, j) => n + jobWords(j), 0);
  const doneAmount = doneNow.reduce((n, j) => n + jobAmount(j), 0);
  const first = pending[0];
  const maxMonth = Math.max(...EXAMPLE_HISTORY.months.map((m) => m.amount));

  return (
    <div className="lp-root">
      <PartnerHeader />
      <main className="lp-main">
        <div className="lp-dash-head">
          <div>
            <p className="lp-eyebrow">Legal partner</p>
            <h1 className="lp-h1">Review queue</h1>
            <p className="lp-sub">
              Agreements written with the Signing.co.za AI Helper wait here for a legal partner to proofread. Open a job,
              check the highlighted parts, then confirm, suggest a change, or reject the whole document with advice.
            </p>
          </div>
          {first ? (
            <Link className="lp-btn lp-btn-primary lp-btn-lg" to={"/partner/sample/review/" + first.id}>
              Start reviewing
            </Link>
          ) : (
            <span className="lp-all-done" role="status">All sample jobs are done</span>
          )}
        </div>

        <section className="lp-stats" aria-label="Example review statistics">
          <div className="lp-stat">
            <span className="lp-stat-label">Jobs waiting</span>
            <strong className="lp-stat-value">{pending.length}</strong>
            <span className="lp-stat-note">of {PARTNER_JOBS.length} sample jobs</span>
          </div>
          <div className="lp-stat">
            <span className="lp-stat-label">Words waiting</span>
            <strong className="lp-stat-value">{formatWords(wordsWaiting)}</strong>
            <span className="lp-stat-note">in parts to proofread</span>
          </div>
          <div className="lp-stat lp-stat-money">
            <span className="lp-stat-label">Amount waiting</span>
            <strong className="lp-stat-value">{formatRand(amountWaiting)}</strong>
            <span className="lp-stat-note">excl. VAT</span>
          </div>
          <div className="lp-stat">
            <span className="lp-stat-label">Jobs done this month</span>
            <strong className="lp-stat-value">{EXAMPLE_HISTORY.jobsDoneThisMonth + doneNow.length}</strong>
            <span className="lp-stat-note">{doneNow.length ? doneNow.length + " finished in this sample" : "December 2026"}</span>
          </div>
          <div className="lp-stat">
            <span className="lp-stat-label">Words reviewed</span>
            <strong className="lp-stat-value">{formatWords(EXAMPLE_HISTORY.wordsReviewedThisMonth + doneWords)}</strong>
            <span className="lp-stat-note">this month</span>
          </div>
          <div className="lp-stat lp-stat-money">
            <span className="lp-stat-label">Income this month</span>
            <strong className="lp-stat-value">{formatRand(EXAMPLE_HISTORY.incomeThisMonth + doneAmount)}</strong>
            <span className="lp-stat-note">December 2026, excl. VAT</span>
          </div>
          <div className="lp-stat lp-stat-money">
            <span className="lp-stat-label">Income last month</span>
            <strong className="lp-stat-value">{formatRand(EXAMPLE_HISTORY.incomeLastMonth)}</strong>
            <span className="lp-stat-note">November 2026, excl. VAT</span>
          </div>
          <div className="lp-stat">
            <span className="lp-stat-label">Average turnaround</span>
            <strong className="lp-stat-value">{EXAMPLE_HISTORY.avgTurnaroundHours} h</strong>
            <span className="lp-stat-note">from job sent to review submitted</span>
          </div>
        </section>

        <div className="lp-dash-grid">
          <section className="lp-card lp-queue" aria-labelledby="lp-queue-title">
            <div className="lp-card-head">
              <h2 id="lp-queue-title">Job queue</h2>
              <span className="lp-muted">{pending.length} waiting</span>
            </div>
            <table className="lp-table">
              <thead>
                <tr>
                  <th scope="col">Client business</th>
                  <th scope="col">Agreement</th>
                  <th scope="col">Tier</th>
                  <th scope="col" className="lp-num">Selected words</th>
                  <th scope="col" className="lp-num">Amount</th>
                  <th scope="col">Due</th>
                  <th scope="col">Status</th>
                </tr>
              </thead>
              <tbody>
                {PARTNER_JOBS.map((j) => {
                  const o = state[j.id];
                  return (
                    <tr key={j.id} className={o ? "is-done" : ""}>
                      <td>{j.client}</td>
                      <td>
                        <Link className="lp-job-link" to={"/partner/sample/review/" + j.id}>
                          {j.title}
                        </Link>
                      </td>
                      <td><TierPill tier={j.tier} /></td>
                      <td className="lp-num">{formatWords(jobWords(j))}</td>
                      <td className="lp-num">{formatRand(jobAmount(j))}</td>
                      <td>{j.due}</td>
                      <td>
                        {!o ? (
                          <span className="lp-status lp-status-waiting">Waiting</span>
                        ) : o.kind === "rejected" ? (
                          <span className="lp-status lp-status-rejected">Rejected</span>
                        ) : (
                          <span className="lp-status lp-status-done">Reviewed</span>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            <p className="lp-rates-line">
              Rates excl. VAT: Term {formatRand(TIER_RATES.term)} a word, Section {formatRand(TIER_RATES.section)} a word,
              Whole {formatRand(TIER_RATES.whole)} a word. No minimum.
            </p>
          </section>

          <section className="lp-card lp-chart-card" aria-labelledby="lp-chart-title">
            <div className="lp-card-head">
              <h2 id="lp-chart-title">Monthly income</h2>
              <span className="lp-muted">Example</span>
            </div>
            <div className="lp-chart" role="img" aria-label="Example monthly income from July to December 2026">
              {EXAMPLE_HISTORY.months.map((m, i) => (
                <div className="lp-bar-col" key={m.label}>
                  <span className="lp-bar-value">{formatRand(m.amount).replace(".00", "").replace(".50", "")}</span>
                  <div
                    className={"lp-bar" + (i === EXAMPLE_HISTORY.months.length - 1 ? " is-current" : "")}
                    style={{ height: Math.round((m.amount / maxMonth) * 150) + "px" }}
                  />
                  <span className="lp-bar-label">{m.label}</span>
                </div>
              ))}
            </div>
            <p className="lp-muted lp-chart-note">July to December 2026, excl. VAT.</p>
          </section>
        </div>
      </main>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Review page
// ---------------------------------------------------------------------------

type Draft = { text: string; note: string };

function renderInline(text: string) {
  const out: ReactNode[] = [];
  let rest = text;
  let key = 0;
  while (rest) {
    const open = rest.indexOf("[[");
    const close = open >= 0 ? rest.indexOf("]]", open + 2) : -1;
    if (open < 0 || close < 0) {
      out.push(<span key={key++}>{rest}</span>);
      break;
    }
    if (open > 0) out.push(<span key={key++}>{rest.slice(0, open)}</span>);
    const name = rest.slice(open + 2, close).trim();
    out.push(
      <span key={key++} className="lp-ph">
        {name ? name.replace(/_/g, " ") : "to fill in"}
      </span>,
    );
    rest = rest.slice(close + 2);
  }
  return out;
}

function diffWords(before: string, after: string) {
  const a = before.split(/(\s+)/).filter((s) => s !== "");
  const b = after.split(/(\s+)/).filter((s) => s !== "");
  // Longest common subsequence on tokens.
  const dp: number[][] = Array.from({ length: a.length + 1 }, () => new Array(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
    }
  }
  const outBefore: { t: string; del: boolean }[] = [];
  const outAfter: { t: string; add: boolean }[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      outBefore.push({ t: a[i], del: false });
      outAfter.push({ t: b[j], add: false });
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      outBefore.push({ t: a[i], del: true });
      i++;
    } else {
      outAfter.push({ t: b[j], add: true });
      j++;
    }
  }
  while (i < a.length) outBefore.push({ t: a[i++], del: true });
  while (j < b.length) outAfter.push({ t: b[j++], add: true });
  return { before: outBefore, after: outAfter };
}

function partText(job: PartnerJob, partId: string) {
  return job.blocks.filter((b) => b.part === partId).map((b) => b.text).join("\n");
}

export function PartnerSampleReview() {
  useSampleHead("Review job | Legal partner sample | Signing.co.za");
  const desktop = useDesktopOnly();
  const { job: jobId = "" } = useParams();
  const nav = useNavigate();
  const state = useOutcomes();
  const job = PARTNER_JOBS.find((j) => j.id === jobId);

  const [results, setResults] = useState<Record<string, PartOutcome>>({});
  const [editing, setEditing] = useState<string | null>(null);
  const [draft, setDraft] = useState<Draft>({ text: "", note: "" });
  const [rejectOpen, setRejectOpen] = useState(false);
  const [advice, setAdvice] = useState("");
  const [adviceTried, setAdviceTried] = useState(false);
  const [flash, setFlash] = useState<string | null>(null);
  const editRef = useRef<HTMLTextAreaElement | null>(null);
  const adviceRef = useRef<HTMLTextAreaElement | null>(null);
  const timer = useRef<number | null>(null);

  useEffect(() => {
    setResults({});
    setEditing(null);
    setRejectOpen(false);
    setAdvice("");
    setAdviceTried(false);
    setFlash(null);
    window.scrollTo(0, 0);
  }, [jobId]);

  useEffect(() => () => {
    if (timer.current) window.clearTimeout(timer.current);
  }, []);

  useEffect(() => {
    if (editing) editRef.current?.focus();
  }, [editing]);

  useEffect(() => {
    if (rejectOpen) adviceRef.current?.focus();
  }, [rejectOpen]);

  useEffect(() => {
    if (!rejectOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setRejectOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rejectOpen]);

  const groups = useMemo(() => {
    if (!job) return [];
    const out: { part: string | null; blocks: { text: string; kind: string; idx: number }[] }[] = [];
    job.blocks.forEach((b, idx) => {
      const last = out[out.length - 1];
      if (last && last.part === b.part) {
        last.blocks.push({ ...b, idx });
      } else {
        out.push({ part: b.part, blocks: [{ ...b, idx }] });
      }
    });
    return out;
  }, [job]);

  if (!desktop) return <DesktopOnlyNotice />;

  if (!job) {
    return (
      <div className="lp-root">
        <PartnerHeader />
        <main className="lp-main">
          <h1 className="lp-h1">This sample job was not found</h1>
          <p className="lp-sub">Go back to the review queue to pick a job.</p>
          <Link className="lp-btn lp-btn-primary" to="/partner/sample">Back to queue</Link>
        </main>
      </div>
    );
  }

  const jobIndex = PARTNER_JOBS.findIndex((j) => j.id === job.id);
  const existing = state[job.id];
  const pending = pendingJobs(state);
  const queueWords = pending.reduce((n, j) => n + jobWords(j), 0);
  const queueAmount = pending.reduce((n, j) => n + jobAmount(j), 0);
  const doneParts = job.parts.filter((p) => results[p.id]).length;
  const allDone = doneParts === job.parts.length;
  const nextJob = PARTNER_JOBS.slice(jobIndex + 1).concat(PARTNER_JOBS.slice(0, jobIndex)).find((j) => !state[j.id] && j.id !== job.id);

  const finish = (outcome: JobOutcome) => {
    setOutcome(job.id, outcome);
    const after = { ...state, [job.id]: outcome };
    const next = PARTNER_JOBS.slice(jobIndex + 1).concat(PARTNER_JOBS.slice(0, jobIndex)).find((j) => !after[j.id]);
    setFlash(
      (outcome.kind === "rejected" ? "Document rejected with your advice." : "Review submitted.") +
        (next ? " Opening the next job: " + next.title + "." : " That was the last job in the queue."),
    );
    timer.current = window.setTimeout(() => {
      nav(next ? "/partner/sample/review/" + next.id : "/partner/sample");
    }, 1800);
  };

  const startEdit = (partId: string) => {
    const r = results[partId];
    setEditing(partId);
    setDraft({ text: r && r.kind === "changed" ? r.text : partText(job, partId), note: r && r.kind === "changed" ? r.note : "" });
  };

  const saveEdit = (partId: string) => {
    const text = draft.text.trim();
    if (!text) return;
    setResults((r) => ({ ...r, [partId]: { kind: "changed", text, note: draft.note.trim() } }));
    setEditing(null);
  };

  const partNumber = (partId: string) => job.parts.findIndex((p) => p.id === partId) + 1;

  return (
    <div className="lp-root lp-review-root">
      <PartnerHeader />
      <div className="lp-topbar">
        <div className="lp-topbar-left">
          <Link className="lp-back" to="/partner/sample">Back to queue</Link>
          <span className="lp-topbar-title">
            Job {jobIndex + 1} of {PARTNER_JOBS.length}: <strong>{job.title}</strong>
          </span>
          <TierPill tier={job.tier} />
        </div>
        <div className="lp-topbar-right" aria-label="Queue totals">
          <span className="lp-topbar-label">Still in queue</span>
          <span><strong>{pending.length}</strong> {pending.length === 1 ? "job" : "jobs"}</span>
          <span><strong>{formatWords(queueWords)}</strong> words</span>
          <span><strong>{formatRand(queueAmount)}</strong></span>
        </div>
        <div className="lp-progress" aria-hidden="true">
          <div className="lp-progress-fill" style={{ width: ((PARTNER_JOBS.length - pending.length) / PARTNER_JOBS.length) * 100 + "%" }} />
        </div>
      </div>

      {flash && (
        <div className="lp-flash" role="status" aria-live="polite">
          {flash}
        </div>
      )}

      <main className="lp-review">
        <section className="lp-doc-col" aria-label="Agreement">
          <div className="lp-doc-legend">
            <span><i className="lp-key lp-key-hl" /> Highlighted: needs proofreading</span>
            <span><i className="lp-key lp-key-faded" /> Faded: not part of this review</span>
            <span className="lp-muted">Scroll to read the whole agreement.</span>
          </div>
          <article className={"lp-paper" + (job.tier === "whole" ? " is-whole" : "")}>
            <p className="lp-paper-meta">
              {job.client} · {formatWords(job.docWords)} words in the document · received {job.received}
            </p>
            {groups.map((g, gi) => {
              const body = g.blocks.map((b) => {
                const Tag = b.kind === "title" ? "h2" : b.kind === "h" ? "h3" : "p";
                return (
                  <Tag key={b.idx} className={"lp-blk lp-blk-" + b.kind}>
                    {renderInline(b.text)}
                  </Tag>
                );
              });
              if (!g.part) {
                return (
                  <div key={gi} className="lp-faded">
                    {body}
                  </div>
                );
              }
              const partId = g.part;
              const part = job.parts.find((p) => p.id === partId)!;
              const r = results[partId];
              const isEditing = editing === partId;
              const locked = Boolean(existing) || Boolean(flash);
              return (
                <section
                  key={gi}
                  className={"lp-hl" + (r ? " is-handled" : "") + (r?.kind === "changed" ? " is-changed" : "")}
                  aria-label={(job.tier === "whole" ? "Whole document" : "Part " + partNumber(partId)) + " to proofread"}
                >
                  <div className="lp-hl-head">
                    <span className="lp-hl-tag">
                      {job.tier === "whole" ? "Whole document" : TIER_LABELS[job.tier] + " " + partNumber(partId) + " of " + job.parts.length}
                    </span>
                    <span className="lp-hl-words">{formatWords(part.words)} words</span>
                    {r && (
                      <span className={"lp-hl-state " + (r.kind === "changed" ? "is-changed" : "is-ok")}>
                        {r.kind === "changed" ? "Change suggested" : "Confirmed correct"}
                      </span>
                    )}
                  </div>
                  <div className="lp-hl-body">{body}</div>

                  {r?.kind === "changed" && !isEditing && (
                    <DiffView before={partText(job, partId)} after={r.text} note={r.note} />
                  )}

                  {isEditing && (
                    <div className="lp-edit">
                      <label className="lp-label" htmlFor={"lp-edit-" + partId}>
                        Your corrected wording
                      </label>
                      <textarea
                        id={"lp-edit-" + partId}
                        ref={editRef}
                        className="lp-textarea"
                        rows={Math.min(14, Math.max(3, draft.text.split("\n").length + 1))}
                        value={draft.text}
                        onChange={(e) => setDraft((d) => ({ ...d, text: e.target.value }))}
                      />
                      {draft.text.trim() !== partText(job, partId).trim() && (
                        <DiffView before={partText(job, partId)} after={draft.text} />
                      )}
                      <label className="lp-label" htmlFor={"lp-note-" + partId}>
                        Note for the client (optional)
                      </label>
                      <input
                        id={"lp-note-" + partId}
                        className="lp-input"
                        value={draft.note}
                        placeholder="Why this wording is better"
                        onChange={(e) => setDraft((d) => ({ ...d, note: e.target.value }))}
                      />
                      <div className="lp-actions">
                        <button
                          type="button"
                          className="lp-btn lp-btn-primary lp-btn-sm"
                          disabled={!draft.text.trim() || draft.text.trim() === partText(job, partId).trim()}
                          onClick={() => saveEdit(partId)}
                        >
                          Save change
                        </button>
                        <button type="button" className="lp-btn lp-btn-ghost lp-btn-sm" onClick={() => setEditing(null)}>
                          Cancel
                        </button>
                      </div>
                    </div>
                  )}

                  {!isEditing && !locked && (
                    <div className="lp-actions">
                      <button
                        type="button"
                        className={"lp-btn lp-btn-sm " + (r?.kind === "confirmed" ? "lp-btn-ok is-on" : "lp-btn-ok")}
                        aria-pressed={r?.kind === "confirmed"}
                        onClick={() => setResults((prev) => ({ ...prev, [partId]: { kind: "confirmed" } }))}
                      >
                        {r?.kind === "confirmed" ? "Confirmed correct" : "Confirm correct"}
                      </button>
                      <button type="button" className="lp-btn lp-btn-ghost lp-btn-sm" onClick={() => startEdit(partId)}>
                        {r?.kind === "changed" ? "Edit change" : "Suggest change"}
                      </button>
                    </div>
                  )}
                </section>
              );
            })}
          </article>
        </section>

        <aside className="lp-side" aria-label="Job summary">
          <div className="lp-side-card">
            <p className="lp-eyebrow">This job</p>
            <h2 className="lp-side-title">{job.title}</h2>
            <p className="lp-muted">{job.client}</p>
            <dl className="lp-side-dl">
              <div><dt>Tier</dt><dd><TierPill tier={job.tier} /></dd></div>
              <div><dt>Selected words</dt><dd>{formatWords(jobWords(job))}</dd></div>
              <div><dt>Rate per word</dt><dd>{formatRand(TIER_RATES[job.tier])}</dd></div>
              <div className="lp-side-amount"><dt>Amount excl. VAT</dt><dd>{formatRand(jobAmount(job))}</dd></div>
              <div><dt>Due</dt><dd>{job.due}</dd></div>
            </dl>
            <p className="lp-side-calc lp-muted">
              {formatWords(jobWords(job))} words x {formatRand(TIER_RATES[job.tier])} = {formatRand(jobAmount(job))}. No minimum.
            </p>

            <div className="lp-parts-progress">
              <div className="lp-parts-row">
                <span>Parts done</span>
                <strong>{existing ? job.parts.length : doneParts} of {job.parts.length}</strong>
              </div>
              <div className="lp-progress lp-progress-side" aria-hidden="true">
                <div
                  className="lp-progress-fill"
                  style={{ width: ((existing ? job.parts.length : doneParts) / job.parts.length) * 100 + "%" }}
                />
              </div>
            </div>

            {existing ? (
              <p className="lp-existing" role="status">
                {existing.kind === "rejected" ? "You rejected this document." : "You already submitted this review."}
              </p>
            ) : (
              <>
                <button
                  type="button"
                  className="lp-btn lp-btn-primary lp-btn-block"
                  disabled={!allDone || Boolean(flash)}
                  onClick={() => finish({ kind: "submitted", parts: results })}
                >
                  Submit review
                </button>
                {!allDone && (
                  <p className="lp-muted lp-submit-hint">
                    Handle every highlighted part to submit. {job.parts.length - doneParts} left.
                  </p>
                )}
                <button
                  type="button"
                  className="lp-btn lp-btn-danger lp-btn-block"
                  disabled={Boolean(flash)}
                  onClick={() => {
                    setAdviceTried(false);
                    setRejectOpen(true);
                  }}
                >
                  Reject whole document
                </button>
              </>
            )}
            {existing && nextJob && (
              <Link className="lp-btn lp-btn-secondary lp-btn-block" to={"/partner/sample/review/" + nextJob.id}>
                Open next job
              </Link>
            )}
          </div>

          <div className="lp-side-card lp-side-queue">
            <p className="lp-eyebrow">Queue total</p>
            <dl className="lp-side-dl">
              <div><dt>Jobs remaining</dt><dd>{pending.length}</dd></div>
              <div><dt>Words remaining</dt><dd>{formatWords(queueWords)}</dd></div>
              <div><dt>Amount remaining</dt><dd>{formatRand(queueAmount)}</dd></div>
            </dl>
          </div>
        </aside>
      </main>

      {rejectOpen && (
        <div
          className="lp-backdrop"
          role="presentation"
          onClick={(e) => {
            if (e.target === e.currentTarget) setRejectOpen(false);
          }}
        >
          <div className="lp-dialog" role="dialog" aria-modal="true" aria-labelledby="lp-reject-title">
            <h2 id="lp-reject-title">Reject whole document</h2>
            <p className="lp-dialog-text">
              Use this when {job.title} needs to be rebuilt rather than corrected part by part. Your advice goes back with
              the document so it can be rewritten.
            </p>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (!advice.trim()) {
                  setAdviceTried(true);
                  adviceRef.current?.focus();
                  return;
                }
                setRejectOpen(false);
                finish({ kind: "rejected", advice: advice.trim() });
              }}
            >
              <label className="lp-label" htmlFor="lp-reject-advice">
                Advice on what needs to change (required)
              </label>
              <textarea
                id="lp-reject-advice"
                ref={adviceRef}
                className="lp-textarea"
                rows={5}
                value={advice}
                aria-invalid={adviceTried && !advice.trim()}
                aria-describedby={adviceTried && !advice.trim() ? "lp-reject-err" : undefined}
                placeholder="For example: the parties, payment terms and cancellation clause are missing, so rebuild the agreement around those."
                onChange={(e) => setAdvice(e.target.value)}
              />
              {adviceTried && !advice.trim() && (
                <p id="lp-reject-err" className="lp-err" role="alert">
                  Write your advice before rejecting the document.
                </p>
              )}
              <div className="lp-dialog-actions">
                <button type="button" className="lp-btn lp-btn-ghost" onClick={() => setRejectOpen(false)}>
                  Cancel
                </button>
                <button type="submit" className="lp-btn lp-btn-danger-solid">
                  Reject document
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}

function DiffView({ before, after, note }: { before: string; after: string; note?: string }) {
  const d = diffWords(before, after);
  return (
    <div className="lp-diff" aria-label="Before and after">
      <div className="lp-diff-col">
        <span className="lp-diff-label">Before</span>
        <p>
          {d.before.map((t, i) =>
            t.del && t.t.trim() ? <del key={i}>{t.t}</del> : <span key={i}>{t.t}</span>,
          )}
        </p>
      </div>
      <div className="lp-diff-col">
        <span className="lp-diff-label">After</span>
        <p>
          {d.after.map((t, i) =>
            t.add && t.t.trim() ? <ins key={i}>{t.t}</ins> : <span key={i}>{t.t}</span>,
          )}
        </p>
      </div>
      {note && <p className="lp-diff-note">Note: {note}</p>}
    </div>
  );
}
