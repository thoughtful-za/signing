import { businessOptionText, businessOptionTitle } from "../components/PublicHandleIcon";
import { FormEvent, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api, ApiError, resolveApiUrl } from "../api";
import { clearAfterAuth, rememberAfterAuth } from "../afterAuth";
import { BrandFooter } from "../components/BrandFooter";
import { BrandHeader } from "../components/BrandHeader";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import {
  findLibraryArticle,
  findLibraryCategory,
  LIBRARY_ARTICLES,
  LIBRARY_CATEGORIES,
  LIBRARY_UPDATED_DATE,
  LIBRARY_UPDATED_ISO,
  LibraryArticle,
} from "../library/libraryArticles";
import { Business, User } from "../types";
import { PublicDocPaper, PublicDocPayload } from "./PublicDocPage";
import "../components/AppShell.css";
import "./PublicDocPage.css";
import "./LibraryPages.css";

function setMeta(name: string, content: string) {
  let el = document.head.querySelector<HTMLMetaElement>('meta[name="' + name + '"]');
  if (!el) {
    el = document.createElement("meta");
    el.setAttribute("name", name);
    document.head.appendChild(el);
  }
  el.setAttribute("content", content);
}

function setCanonical(href: string) {
  let el = document.head.querySelector<HTMLLinkElement>('link[rel="canonical"]');
  if (!el) {
    el = document.createElement("link");
    el.setAttribute("rel", "canonical");
    document.head.appendChild(el);
  }
  el.setAttribute("href", href);
}

function setJsonLd(id: string, data: unknown | null) {
  let el = document.head.querySelector<HTMLScriptElement>('script[data-sg-ld="' + id + '"]');
  if (!data) {
    el?.remove();
    return;
  }
  if (!el) {
    el = document.createElement("script");
    el.type = "application/ld+json";
    el.setAttribute("data-sg-ld", id);
    document.head.appendChild(el);
  }
  el.textContent = JSON.stringify(data);
}

type AskSuggestion = {
  name: string;
  category: string;
  handle: string;
  articleUrl: string;
  docUrl: string;
  summary?: string;
};

function LibraryHelperBox({ page, initialPrompt }: { page: string; initialPrompt?: string }) {
  const [question, setQuestion] = useState(initialPrompt || "");
  const [busy, setBusy] = useState(false);
  const [answer, setAnswer] = useState("");
  const [suggestions, setSuggestions] = useState<AskSuggestion[]>([]);
  const [previousReq, setPreviousReq] = useState("");
  const [err, setErr] = useState("");

  useEffect(() => {
    if (initialPrompt && !question) setQuestion(initialPrompt);
  }, [initialPrompt, question]);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    const q = question.trim();
    if (!q || busy) return;
    setBusy(true);
    setErr("");
    try {
      const res = await fetch(resolveApiUrl("/api/v1/public/lib/ask"), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ question: q, page, previous: previousReq }),
      });
      const data = await res.json();
      if (!res.ok) {
        setErr(data.error || "Could not send your question right now.");
        return;
      }
      setAnswer(data.answer || "");
      setSuggestions(Array.isArray(data.suggestions) ? data.suggestions : []);
      if (data.recorded && data.needsEmail) {
        setPreviousReq(q);
      } else if (data.recorded) {
        setPreviousReq("");
      }
      setQuestion("");
    } catch {
      setErr("Could not reach Signing.co.za. Please try again.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="lib-ask-box" aria-label="Agreement Library AI Helper">
      <div className="lib-ask-head">
        <img
          src="/toolkit/brand/dogs/dog-concierge-512.png"
          alt="Signing.co.za Helper"
          className="lib-ask-dog"
          width={52}
          height={52}
        />
        <div>
          <h2>Get the answers now</h2>
          <p className="lib-ask-sub">
            or ask AI do it for you. Ask for a South African template you need, or paste a link to a free public template.
          </p>
        </div>
      </div>

      <form className="lib-ask-form" onSubmit={(e) => void onSubmit(e)}>
        <input
          type="text"
          className="lib-ask-input"
          value={question}
          onChange={(e) => setQuestion(e.target.value)}
          placeholder={
            previousReq
              ? "Optional: type your email address to be notified when we add it…"
              : 'e.g. "I need a domestic worker contract" or paste a free template link…'
          }
          aria-label="Ask for a template or paste a free template link"
          disabled={busy}
        />
        <button type="submit" className="pd-copy-btn" disabled={busy || !question.trim()}>
          {busy ? "Checking…" : "Send"}
        </button>
      </form>

      {err && (
        <div className="pd-error" role="alert" style={{ marginTop: 12, marginBottom: 0 }}>
          {err}
        </div>
      )}

      {answer && (
        <div className="lib-ask-reply" aria-live="polite">
          <p style={{ margin: 0 }}>{answer}</p>
          {suggestions.length > 0 && (
            <ul className="lib-ask-sugs">
              {suggestions.map((sg) => (
                <li key={sg.handle}>
                  <Link to={sg.articleUrl}>{sg.name}</Link>{" "}
                  (<Link to={sg.docUrl}>open template</Link>)
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </section>
  );
}

function sourcePill(a: LibraryArticle) {
  const draft = a.proofreadDraft ? <span className="lib-pill lib-pill-draft">Draft awaiting attorney proofreading</span> : null;
  let pill;
  if (a.sourceKind === "official") {
    pill = <span className="lib-pill lib-pill-official">Official SA template</span>;
  } else if (a.sourceKind === "open_license") {
    pill = <span className="lib-pill lib-pill-open">{a.license}</span>;
  } else if (a.sourceKind === "ai_written") {
    pill = <span className="lib-pill lib-pill-ai">Written by AI</span>;
  } else {
    pill = <span className="lib-pill">Sample document</span>;
  }
  return <>{pill}{draft}</>;
}

export function LibraryHomePage({ user }: { user: User | null }) {
  const { category } = useParams();
  const activeCat = category ? findLibraryCategory(category) : undefined;
  const [query, setQuery] = useState("");

  const counts = useMemo(() => {
    const m = new Map<string, number>();
    for (const a of LIBRARY_ARTICLES) {
      m.set(a.category, (m.get(a.category) || 0) + 1);
    }
    return m;
  }, []);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return LIBRARY_ARTICLES.filter((a) => {
      if (activeCat && a.category !== activeCat.slug) return false;
      if (!q) return true;
      return (
        a.name.toLowerCase().includes(q) ||
        a.summary.toLowerCase().includes(q) ||
        a.category.toLowerCase().includes(q) ||
        a.whenToUse.toLowerCase().includes(q)
      );
    });
  }, [activeCat, query]);

  useEffect(() => {
    const title = activeCat
      ? `${activeCat.name} Agreements | Free South African Library | Signing.co.za`
      : "Free South African Agreement Library | Signing.co.za";
    const desc = activeCat
      ? activeCat.description
      : "Browse free South African employment, NDA, lease, service, POPIA and loan templates. Preview read-only and copy into your Signing.co.za business in one click.";
    const url = activeCat ? `https://signing.co.za/lib/${activeCat.slug}` : "https://signing.co.za/lib";
    document.title = title;
    setMeta("description", desc);
    setMeta("robots", "index, follow");
    setCanonical(url);
    setJsonLd("lib-home", {
      "@context": "https://schema.org",
      "@type": "CollectionPage",
      name: title,
      description: desc,
      url,
      dateModified: "2026-12-31",
      publisher: { "@type": "Organization", name: "Thought (Pty) Ltd" },
    });
    return () => setJsonLd("lib-home", null);
  }, [activeCat]);

  return (
    <div className="lib-page">
      <BrandHeader user={user} />
      <main className="lib-main">
        <section className="lib-hero">
          <p className="lib-eyebrow">Free South African Agreement Library by Thought (Pty) Ltd</p>
          <h1>{activeCat ? activeCat.name : "Free South African Agreement Templates"}</h1>
          <p>
            {activeCat
              ? activeCat.description
              : "Every agreement below started as a plain South African government form, open-licence standard, or plain-English draft, or was written by our AI Helper, and was prepared as a ready-to-sign template. Try our AI on your own document. Pick one, read the guide, and copy it into your own business as an editable draft."}
          </p>
          <div className="lib-steps">
            <div className="lib-step">
              <strong>1. Pick a template</strong>
              Browse by category or search below. Official SA government forms are marked in green.
            </div>
            <div className="lib-step">
              <strong>2. Preview and copy</strong>
              Open any guide or template view and copy it into your Signing.co.za business in one click.
            </div>
            <div className="lib-step">
              <strong>3. Edit and send</strong>
              Adjust the wording for your situation, remove the top notice block, publish, and send to sign.
            </div>
          </div>
        </section>

        <div className="lib-controls">
          <input
            type="search"
            className="lib-search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search agreements (e.g. NDA, lease, POPIA, employment, loan)…"
            aria-label="Search agreement library"
          />
          <nav className="lib-cats" aria-label="Agreement categories">
            <Link to="/lib" className={"lib-cat" + (!activeCat ? " lib-cat-active" : "")}>
              All <span className="lib-cat-count">{LIBRARY_ARTICLES.length}</span>
            </Link>
            {LIBRARY_CATEGORIES.map((c) => (
              <Link
                key={c.slug}
                to={"/lib/" + c.slug}
                className={"lib-cat" + (activeCat?.slug === c.slug ? " lib-cat-active" : "")}
              >
                {c.name} <span className="lib-cat-count">{counts.get(c.slug) || 0}</span>
              </Link>
            ))}
          </nav>
        </div>

        {filtered.length === 0 ? (
          <section className="pd-card-empty">
            <h2 className="pd-title" style={{ fontSize: 20 }}>No matching templates for "{query.trim()}"</h2>
            <p className="pd-sub">
              Ask our AI Helper below and we will suggest the closest match or log it as a template request for our team.
            </p>
          </section>
        ) : (
          <div className="lib-list">
            {filtered.map((a) => (
              <article key={a.handle} className="lib-row">
                <div className="lib-row-main">
                  <h2 className="lib-row-title">
                    <Link to={`/lib/${a.category}/${a.handle}`}>{a.name}</Link>
                  </h2>
                  <p className="lib-row-summary">{a.summary}</p>
                  <div className="lib-row-meta">
                    {sourcePill(a)}
                    <span>{a.partyCount} parties</span>
                    <span>{a.fieldCount} blocks</span>
                  </div>
                </div>
                <div className="lib-row-side">
                  <Link className="lib-row-link" to={`/doc/thought/${a.handle}`}>
                    Open template
                  </Link>
                </div>
              </article>
            ))}
          </div>
        )}

        <LibraryHelperBox
          page={activeCat ? `/lib/${activeCat.slug}` : "/lib"}
          initialPrompt={filtered.length === 0 ? query.trim() : ""}
        />
      </main>
      <BrandFooter />
    </div>
  );
}

export function LibraryArticlePage({ user, businesses }: { user: User | null; businesses: Business[] }) {
  const { category, handle } = useParams();
  const nav = useNavigate();
  const article = category && handle ? findLibraryArticle(category, handle) : undefined;
  const catObj = category ? findLibraryCategory(category) : undefined;

  const [doc, setDoc] = useState<PublicDocPayload | null>(null);
  const [targetBizId, setTargetBizId] = useState("");
  const [copying, setCopying] = useState(false);
  const [copyError, setCopyError] = useState("");
  const [limitErr, setLimitErr] = useState<{ limit: Exclude<ReturnType<typeof limitKindFromError>, "">; message: string } | null>(null);

  useEffect(() => {
    if (!targetBizId && businesses.length > 0) setTargetBizId(businesses[0].id);
  }, [businesses, targetBizId]);

  useEffect(() => {
    if (!article) return;
    let cancelled = false;
    fetch(resolveApiUrl(`/api/v1/public/doc/thought/${encodeURIComponent(article.handle)}`))
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (!cancelled && data && data.kind === "template" && data.doc) {
          setDoc(data.doc as PublicDocPayload);
        }
      })
      .catch(() => {
        /* preview optional if backend not seeded locally yet */
      });
    return () => {
      cancelled = true;
    };
  }, [article]);

  useEffect(() => {
    if (!article) return;
    const url = `https://signing.co.za/lib/${article.category}/${article.handle}`;
    document.title = `${article.name} (South Africa) | Free Agreement Library | Signing.co.za`;
    setMeta("description", article.summary);
    setMeta("robots", "index, follow");
    setCanonical(url);
    setJsonLd("lib-article", [
      {
        "@context": "https://schema.org",
        "@type": "Article",
        headline: article.name,
        description: article.summary,
        datePublished: article.updatedIso || LIBRARY_UPDATED_ISO,
        dateModified: article.updatedIso || LIBRARY_UPDATED_ISO,
        author: { "@type": "Organization", name: "Thought (Pty) Ltd" },
        publisher: { "@type": "Organization", name: "Signing.co.za" },
        mainEntityOfPage: url,
      },
      {
        "@context": "https://schema.org",
        "@type": "HowTo",
        name: "How to use the " + article.name + " template",
        step: [
          { "@type": "HowToStep", name: "Review the sample", text: "Read the South African legal context and preview the signable template." },
          { "@type": "HowToStep", name: "Copy into your business", text: "Select Copy this template to save an editable draft in your Signing.co.za business." },
          { "@type": "HowToStep", name: "Customise, publish and send", text: "Adjust the clauses for your situation, remove the top library notice block, publish, and send for e-signing." },
        ],
      },
    ]);
    return () => setJsonLd("lib-article", null);
  }, [article]);

  async function handleCopy() {
    if (!article) return;
    if (!user) {
      const nextUrl = `/doc/thought/${article.handle}?copy=1`;
      rememberAfterAuth(nextUrl);
      nav("/login?next=" + encodeURIComponent(nextUrl));
      return;
    }
    if (businesses.length === 0) {
      nav("/app/businesses/new");
      return;
    }
    setCopying(true);
    setCopyError("");
    setLimitErr(null);
    try {
      const res = await api<{ template: { id: string }; businessId: string }>("/api/v1/public/doc/copy", {
        method: "POST",
        body: JSON.stringify({
          businessId: targetBizId || businesses[0].id,
          sourceBusinessHandle: "thought",
          sourceTemplateHandle: article.handle,
        }),
      });
      clearAfterAuth();
      nav(`/app/b/${encodeURIComponent(res.businessId)}?tab=templates&template=${encodeURIComponent(res.template.id)}`);
    } catch (err) {
      const kind = err instanceof ApiError ? limitKindFromError(err.message) : null;
      if (kind) {
        setLimitErr({ limit: kind, message: (err as Error).message });
      } else {
        setCopyError((err as Error).message || "Could not copy this template.");
      }
    } finally {
      setCopying(false);
    }
  }

  if (!article) {
    return (
      <div className="lib-page">
        <BrandHeader user={user} />
        <main className="lib-main">
          <section className="pd-card-empty">
            <h1 className="pd-title">Guide not found</h1>
            <p className="pd-sub">Browse all free South African agreements in the library.</p>
            <p style={{ marginTop: 18 }}>
              <Link className="pd-copy-btn" to="/lib">
                Back to Agreement Library
              </Link>
            </p>
          </section>
        </main>
        <BrandFooter />
      </div>
    );
  }

  const templateUrl = `/doc/thought/${article.handle}`;

  return (
    <div className="lib-page">
      <BrandHeader user={user} />
      <main className="lib-main">
        <p className="lib-crumb">
          <Link to="/lib">Agreement Library</Link> /{" "}
          <Link to={"/lib/" + article.category}>{catObj?.name || article.category}</Link> / {article.name}
        </p>

        <section className="pd-topbar">
          <div>
            <div style={{ marginBottom: 8 }}>{sourcePill(article)}</div>
            <h1 className="pd-title">{article.name}</h1>
            <p className="pd-sub">{article.summary}</p>
            <p className="pd-sub" style={{ marginTop: 6, fontSize: 13 }}>
              {article.sourceKind === "official" ? (
                <>
                  Official template from{" "}
                  <a href={article.sourceUrl} target="_blank" rel="noopener noreferrer" style={{ color: "#93c5fd" }}>
                    {article.sourceName}
                  </a>
                  .
                </>
              ) : article.sourceKind === "open_license" ? (
                <>
                  Adapted into South African English from{" "}
                  <a href={article.sourceUrl} target="_blank" rel="noopener noreferrer" style={{ color: "#93c5fd" }}>
                    {article.sourceName}
                  </a>{" "}
                  under {article.license}. Last updated {article.updatedDate || LIBRARY_UPDATED_DATE}.
                </>
              ) : article.sourceKind === "ai_written" ? (
                <>Sample document written by the Signing.co.za AI Helper. Not checked or approved by a lawyer. Last updated {article.updatedDate || LIBRARY_UPDATED_DATE}.</>
              ) : (
                <>Sample document by Thought (Pty) Ltd. Last updated {article.updatedDate || LIBRARY_UPDATED_DATE}.</>
              )}
            </p>
            <Link className="pd-guide-link" to={templateUrl}>
              Open clean template permalink ({templateUrl})
            </Link>
          </div>

          <div className="pd-actions">
            {user && businesses.length > 1 && (
              <select
                className="pd-biz-select"
                aria-label="Choose business to copy into"
                value={targetBizId}
                onChange={(e) => setTargetBizId(e.target.value)}
              >
                {businesses.map((b) => (
                  <option title={businessOptionTitle(b)} key={b.id} value={b.id}>
                    {businessOptionText(b)}
                  </option>
                ))}
              </select>
            )}
            <button type="button" className="pd-copy-btn" disabled={copying} onClick={() => void handleCopy()}>
              {copying ? "Copying…" : user ? "Copy this template" : "Sign in to copy this template"}
            </button>
          </div>
        </section>

        {copyError && (
          <div className="pd-error" role="alert">
            {copyError}
          </div>
        )}
        {limitErr && <LimitPrompt limit={limitErr.limit} message={limitErr.message} businessId={targetBizId || businesses[0]?.id} />}

        <section className="lib-section">
          <h2>What this agreement is for and when to use it</h2>
          <p>{article.whenToUse}</p>
        </section>

        <section className="lib-section">
          <h2>South African legal context and common pitfalls</h2>
          <p>{article.background}</p>
          <ul>
            {article.pitfalls.map((p, i) => (
              <li key={i}>{p}</li>
            ))}
          </ul>
        </section>

        <section className="lib-section">
          <h2>Original vs signable template</h2>
          <p>{article.aiNote}</p>

          <details className="lib-before">
            <summary>{article.sourceKind === "ai_written" ? "Before: the draft written by the Signing.co.za AI Helper" : "Before: original plain-text source (" + article.sourceName + ", " + article.license + ")"}</summary>
            <pre>{article.sourcePlainText}</pre>
          </details>

          <h3 style={{ margin: "16px 0 10px", fontSize: 15, color: "#f8fafc" }}>
            After: signable template with highlighted fill-in and signature blocks
          </h3>
          {doc ? (
            <PublicDocPaper doc={doc} />
          ) : (
            <p className="pd-sub">
              <Link to={templateUrl} style={{ color: "#93c5fd" }}>
                Open the read-only template preview at {templateUrl}
              </Link>
            </p>
          )}

          <div className="lib-cta">
            <div>
              <h3>Have your own Word or PDF contract?</h3>
              <p>Upload any existing agreement into Signing.co.za and let our AI convert it into a signable template in seconds.</p>
            </div>
            <Link className="pd-copy-btn" to={user ? "/app" : "/signup"}>
              {user ? "Convert your own document" : "Create a free account to try AI import"}
            </Link>
          </div>
        </section>
      </main>
      <BrandFooter />
    </div>
  );
}
