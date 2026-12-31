import { businessOptionText, businessOptionTitle } from "../components/PublicHandleIcon";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { api, ApiError, resolveApiUrl } from "../api";
import { clearAfterAuth, rememberAfterAuth } from "../afterAuth";
import { BrandFooter } from "../components/BrandFooter";
import { BrandHeader } from "../components/BrandHeader";
import { SharedCommentsDrawer } from "../components/SharedCommentsDrawer";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { findLibraryArticleByHandle } from "../library/libraryArticles";
import { isCompanyParty } from "../signing/fieldValidation";
import { PreparedSlot, prepareDocumentHtml } from "../signing/sanitizeHtml";
import { Business, User } from "../types";
import { PreviewLayout, PreviewPages } from "./PreviewPages";
import {
  PREVIEW_TYPE_WORDS,
  previewCornerWords,
  previewFieldLabel,
  previewPartyWords,
} from "./templatePreviewLabels";
import "../components/AppShell.css";
import "./SignPage.css";
import "./TemplatePreviewPage.css";
import "./PublicDocPage.css";

export type PublicDocField = {
  id: string;
  type: string;
  label: string;
  party: string;
  options?: string[];
  required?: boolean;
};

export type PublicDocPayload = {
  businessName: string;
  templateName: string;
  hasLogo?: boolean;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  fields: PublicDocField[];
  clientCount?: number;
  clientRoles?: string[];
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  excludeFinalSignaturePage: boolean;
  allowComments?: boolean;
  versionNumber?: number;
  versionLabel?: string;
  layout?: PreviewLayout;
};

type PublicBusinessProfile = {
  kind: "business";
  business: { name: string; handle: string; hasLogo?: boolean; website?: string };
  templates: {
    handle: string;
    publicId: string;
    name: string;
    category?: string;
    summary?: string;
    sourceKind?: string;
    sourceName?: string;
    sourceUrl?: string;
    license?: string;
    url: string;
    updatedAt: string;
  }[];
};

type PublicTemplateResponse = {
  kind: "template";
  listed: boolean;
  canonicalPath: string;
  business: { name: string; handle: string; hasLogo?: boolean; website?: string };
  meta: {
    publicId: string;
    handle: string;
    name: string;
    category?: string;
    summary?: string;
    sourceKind?: string;
    sourceName?: string;
    sourceUrl?: string;
    license?: string;
    updatedAt: string;
  };
  doc: PublicDocPayload;
};

type PublicRedirectResponse = {
  kind: "redirect";
  status: number;
  redirectTo: string;
};

type ApiResponse = PublicBusinessProfile | PublicTemplateResponse | PublicRedirectResponse;

function setMetaTag(name: string, content: string) {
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

function PreviewBlock({ field, display }: { field: PublicDocField; display: "inline" | "block" }) {
  const company = isCompanyParty(field.party);
  const mark = field.type === "signature" || field.type === "initials";
  const typeWord = PREVIEW_TYPE_WORDS[field.type] || "";
  const showType = typeWord && typeWord.toLowerCase() !== previewFieldLabel(field).toLowerCase();
  return (
    <span
      className={
        "tp-block" +
        (display === "inline" ? " tp-block-inline" : " tp-block-block") +
        (mark ? " tp-block-mark" : "") +
        (field.type === "signature" ? " tp-block-signature" : "") +
        (company ? " tp-block-company" : "")
      }
      role="note"
      aria-label={previewFieldLabel(field) + ", filled in by the " + previewPartyWords(field.party).toLowerCase()}
    >
      <span className="tp-block-label">{previewFieldLabel(field)}</span>
      <span className="tp-block-party">{previewPartyWords(field.party)}</span>
      {showType && display === "block" && <span className="tp-block-type">{typeWord}</span>}
      {display === "block" && field.options && field.options.length > 0 && (
        <span className="tp-block-options">Choices: {field.options.join(", ")}</span>
      )}
    </span>
  );
}

type MountedSlot = PreparedSlot & { el: HTMLElement };

function PreviewSection({
  html,
  knownFieldIds,
  fieldsById,
  className,
  as,
}: {
  html: string;
  knownFieldIds: Set<string>;
  fieldsById: Map<string, PublicDocField>;
  className: string;
  as: "header" | "div" | "footer";
}) {
  const markFieldIds = useMemo(() => {
    const ids = new Set<string>();
    for (const f of fieldsById.values()) {
      if (f.type === "signature" || f.type === "initials") ids.add(f.id);
    }
    return ids;
  }, [fieldsById]);
  const prepared = useMemo(() => prepareDocumentHtml(html, knownFieldIds, markFieldIds), [html, knownFieldIds, markFieldIds]);
  const ref = useRef<HTMLDivElement | null>(null);
  const [slots, setSlots] = useState<MountedSlot[]>([]);

  useLayoutEffect(() => {
    const container = ref.current;
    if (!container) return;
    container.innerHTML = prepared.html;
    const byId = new Map<string, PreparedSlot>();
    for (const s of prepared.slots) byId.set(s.slotId, s);
    const mounted: MountedSlot[] = [];
    for (const el of Array.from(container.querySelectorAll<HTMLElement>("[data-sp-slot]"))) {
      const meta = byId.get(el.getAttribute("data-sp-slot") || "");
      if (meta) mounted.push({ ...meta, el });
    }
    setSlots(mounted);
  }, [prepared]);

  const Tag = as;
  return (
    <>
      <Tag ref={ref as never} className={className} />
      {slots.map((slot) => {
        const field = fieldsById.get(slot.fieldId);
        if (!field) return null;
        return createPortal(<PreviewBlock key={slot.slotId} field={field} display={slot.display} />, slot.el);
      })}
    </>
  );
}

export function PublicDocPaper({ doc }: { doc: PublicDocPayload }) {
  const fields = doc.fields || [];
  const fieldsById = useMemo(() => {
    const m = new Map<string, PublicDocField>();
    for (const f of fields) m.set(f.id, f);
    return m;
  }, [fields]);
  const knownFieldIds = useMemo(() => new Set(fields.map((f) => f.id)), [fields]);
  const placed = useMemo(() => {
    const ids = new Set<string>();
    for (const part of [doc.headerHtml, doc.bodyHtml, doc.footerHtml]) {
      for (const id of prepareDocumentHtml(part || "", knownFieldIds).placedFieldIds) ids.add(id);
    }
    return ids;
  }, [doc.headerHtml, doc.bodyHtml, doc.footerHtml, knownFieldIds]);
  const unplaced = fields.filter((f) => !placed.has(f.id));

  if (doc.layout && doc.layout.pages && doc.layout.pages.length > 0) {
    return (
      <div className="pd-paper-wrap">
        <PreviewPages layout={doc.layout} fields={fields} />
      </div>
    );
  }

  return (
    <div className="pd-paper-wrap">
      <article className="sp-paper tp-paper" aria-label={"Preview of " + doc.templateName}>
        {doc.headerHtml && (
          <PreviewSection
            html={doc.headerHtml}
            knownFieldIds={knownFieldIds}
            fieldsById={fieldsById}
            className="sp-paper-header sp-prose"
            as="header"
          />
        )}
        <PreviewSection
          html={doc.bodyHtml || "<p>This template has no document text yet.</p>"}
          knownFieldIds={knownFieldIds}
          fieldsById={fieldsById}
          className="sp-paper-body sp-prose"
          as="div"
        />
        {unplaced.length > 0 && (
          <section className="sp-paper-fields-block" aria-label="Details and signing section">
            <h2 className="sp-paper-fields-heading">Details and signing section</h2>
            <div className="tp-fields-grid">
              {unplaced.map((f) => (
                <PreviewBlock key={f.id} field={f} display="block" />
              ))}
            </div>
          </section>
        )}
        {doc.footerHtml && (
          <PreviewSection
            html={doc.footerHtml}
            knownFieldIds={knownFieldIds}
            fieldsById={fieldsById}
            className="sp-paper-footer sp-prose"
            as="footer"
          />
        )}
        {doc.requireInitialsEveryPage && (
          <p className="tp-initials-note">
            When this document is signed, the signer adds their initials in the {previewCornerWords(doc.initialsCorner)}{" "}
            corner of every page{doc.excludeFinalSignaturePage ? ", except the final signature page" : ""}.
          </p>
        )}
      </article>
    </div>
  );
}

export function PublicDocPage({ user, businesses }: { user: User | null; businesses: Business[] }) {
  const { segment, business: bizParam, template: tplParam } = useParams();
  const [searchParams] = useSearchParams();
  const location = useLocation();
  const nav = useNavigate();

  const [state, setState] = useState<
    | { kind: "loading" }
    | { kind: "business"; data: PublicBusinessProfile }
    | { kind: "template"; data: PublicTemplateResponse }
    | { kind: "notfound" }
    | { kind: "error" }
  >({ kind: "loading" });

  const [targetBizId, setTargetBizId] = useState<string>("");
  const [copying, setCopying] = useState(false);
  const [copyError, setCopyError] = useState("");
  const [limitErr, setLimitErr] = useState<{ limit: Exclude<ReturnType<typeof limitKindFromError>, "">; message: string } | null>(null);
  const [search, setSearch] = useState("");
  const autoCopiedRef = useRef(false);

  useEffect(() => {
    if (!targetBizId && businesses.length > 0) {
      setTargetBizId(businesses[0].id);
    }
  }, [businesses, targetBizId]);

  useEffect(() => {
    let cancelled = false;
    setState({ kind: "loading" });
    const apiPath =
      bizParam && tplParam
        ? `/api/v1/public/doc/${encodeURIComponent(bizParam)}/${encodeURIComponent(tplParam)}`
        : `/api/v1/public/doc/${encodeURIComponent(segment || "")}`;

    fetch(resolveApiUrl(apiPath), { credentials: "same-origin" })
      .then(async (res) => {
        if (cancelled) return;
        if (res.status === 404) {
          setState({ kind: "notfound" });
          return;
        }
        if (!res.ok) {
          setState({ kind: "error" });
          return;
        }
        const data = (await res.json()) as ApiResponse;
        if (data.kind === "redirect" && data.redirectTo) {
          const suffix = searchParams.get("copy") === "1" ? "?copy=1" : "";
          nav(data.redirectTo + suffix, { replace: true });
          return;
        }
        if (data.kind === "business") {
          setState({ kind: "business", data });
        } else if (data.kind === "template") {
          setState({ kind: "template", data });
        } else {
          setState({ kind: "notfound" });
        }
      })
      .catch(() => {
        if (!cancelled) setState({ kind: "error" });
      });

    return () => {
      cancelled = true;
    };
  }, [segment, bizParam, tplParam, nav, searchParams]);

  // SEO meta tags, canonical, noindex for unlisted, and JSON-LD
  useEffect(() => {
    if (state.kind === "template") {
      const { data } = state;
      document.title = `${data.meta.name} | ${data.business.name} | Signing.co.za`;
      setMetaTag(
        "description",
        data.meta.summary || `Read-only template preview of ${data.meta.name} by ${data.business.name} on Signing.co.za.`
      );
      setCanonical("https://signing.co.za" + data.canonicalPath);
      setMetaTag("robots", data.listed ? "index, follow" : "noindex, nofollow");
      setJsonLd(
        "public-doc",
        data.listed
          ? {
              "@context": "https://schema.org",
              "@type": "DigitalDocument",
              name: data.meta.name,
              description: data.meta.summary || "",
              url: "https://signing.co.za" + data.canonicalPath,
              publisher: { "@type": "Organization", name: data.business.name },
              dateModified: data.meta.updatedAt,
            }
          : null
      );
    } else if (state.kind === "business") {
      const { data } = state;
      document.title = `${data.business.name} Templates | Signing.co.za`;
      setMetaTag("description", `Public agreement templates published by ${data.business.name} on Signing.co.za.`);
      setCanonical("https://signing.co.za/doc/" + data.business.handle);
      setMetaTag("robots", "index, follow");
      setJsonLd("public-doc", {
        "@context": "https://schema.org",
        "@type": "CollectionPage",
        name: data.business.name + " Agreement Templates",
        url: "https://signing.co.za/doc/" + data.business.handle,
      });
    }
    return () => {
      setJsonLd("public-doc", null);
    };
  }, [state]);

  async function doCopy(data: PublicTemplateResponse) {
    if (!user) {
      const nextUrl = data.canonicalPath + "?copy=1";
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
      const body: Record<string, string> = {
        businessId: targetBizId || businesses[0].id,
      };
      if (data.business.handle && data.meta.handle) {
        body.sourceBusinessHandle = data.business.handle;
        body.sourceTemplateHandle = data.meta.handle;
      } else {
        body.sourcePublicId = data.meta.publicId;
      }
      const res = await api<{ template: { id: string }; businessId: string }>("/api/v1/public/doc/copy", {
        method: "POST",
        body: JSON.stringify(body),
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

  // Complete copy automatically after returning from sign-in/sign-up with ?copy=1
  useEffect(() => {
    if (
      state.kind === "template" &&
      user &&
      businesses.length > 0 &&
      searchParams.get("copy") === "1" &&
      !autoCopiedRef.current
    ) {
      autoCopiedRef.current = true;
      void doCopy(state.data);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state, user, businesses, searchParams, location.pathname]);

  const filteredBizTemplates = useMemo(() => {
    if (state.kind !== "business") return [];
    const q = search.trim().toLowerCase();
    if (!q) return state.data.templates;
    return state.data.templates.filter(
      (t) =>
        t.name.toLowerCase().includes(q) ||
        (t.summary || "").toLowerCase().includes(q) ||
        (t.category || "").toLowerCase().includes(q)
    );
  }, [state, search]);

  return (
    <div className="pd-page">
      <BrandHeader user={user} />
      <main className="pd-main">
        {state.kind === "loading" && <p className="pd-sub">Loading template…</p>}

        {state.kind === "notfound" && (
          <section className="pd-card-empty">
            <h1 className="pd-title">Template not found</h1>
            <p className="pd-sub">
              This link may be unpublished, archived, or mistyped. Browse free South African agreements in our library.
            </p>
            <p style={{ marginTop: 18 }}>
              <Link className="pd-copy-btn" to="/lib">
                Browse the Agreement Library
              </Link>
            </p>
          </section>
        )}

        {state.kind === "error" && (
          <section className="pd-card-empty">
            <h1 className="pd-title">Could not load this page</h1>
            <p className="pd-sub">Please try again in a moment.</p>
          </section>
        )}

        {state.kind === "business" && (
          <>
            <section className="pd-topbar">
              <div>
                <p className="pd-eyebrow">Public templates</p>
                <h1 className="pd-title">{state.data.business.name}</h1>
                <p className="pd-sub">
                  Open any published template below to view it read-only and copy it into your own Signing.co.za business.
                </p>
                {state.data.business.handle === "thought" && (
                  <Link className="pd-guide-link" to="/lib">
                    Open the Agreement Library with categories and legal background
                  </Link>
                )}
              </div>
            </section>

            {state.data.templates.length > 5 && (
              <div style={{ marginBottom: 14 }}>
                <input
                  type="search"
                  className="sa-input"
                  placeholder="Filter templates by name or topic…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  aria-label="Filter templates"
                />
              </div>
            )}

            {filteredBizTemplates.length === 0 ? (
              <section className="pd-card-empty">
                <p className="pd-sub">No public templates match your filter.</p>
              </section>
            ) : (
              <div className="pd-profile-list">
                {filteredBizTemplates.map((t) => (
                  <Link key={t.handle} to={t.url} className="pd-profile-row">
                    <div>
                      <h2>{t.name}</h2>
                      {t.summary && <p>{t.summary}</p>}
                    </div>
                    <span className={"pd-badge" + (t.sourceKind === "official" ? " pd-badge-official" : "")}>
                      {t.sourceKind === "official" ? "Official SA template" : t.category || "Template"}
                    </span>
                  </Link>
                ))}
              </div>
            )}
          </>
        )}

        {state.kind === "template" && (() => {
          const { data } = state;
          const libArticle = data.business.handle === "thought" ? findLibraryArticleByHandle(data.meta.handle) : undefined;
          return (
            <>
              <section className="pd-topbar">
                <div>
                  <p className="pd-eyebrow">
                    {data.business.handle ? (
                      <Link to={"/doc/" + data.business.handle}>{data.business.name}</Link>
                    ) : (
                      data.business.name
                    )}{" "}
                    / Read-only template
                  </p>
                  <h1 className="pd-title">{data.meta.name}</h1>
                  {data.meta.sourceKind === "official" && data.meta.sourceName ? (
                    <p className="pd-sub">
                      Official template from{" "}
                      {data.meta.sourceUrl ? (
                        <a href={data.meta.sourceUrl} target="_blank" rel="noopener noreferrer" style={{ color: "#93c5fd" }}>
                          {data.meta.sourceName}
                        </a>
                      ) : (
                        data.meta.sourceName
                      )}
                      .
                    </p>
                  ) : data.meta.summary ? (
                    <p className="pd-sub">{data.meta.summary}</p>
                  ) : null}
                  {libArticle && (
                    <Link className="pd-guide-link" to={`/lib/${libArticle.category}/${libArticle.handle}`}>
                      Read the South African guide and original vs signable comparison
                    </Link>
                  )}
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
                  <button
                    type="button"
                    className="pd-copy-btn"
                    disabled={copying}
                    onClick={() => void doCopy(data)}
                  >
                    {copying
                      ? "Copying…"
                      : user
                        ? "Copy this template"
                        : "Sign in to copy this template"}
                  </button>
                </div>
              </section>

              {copyError && (
                <div className="pd-error" role="alert">
                  {copyError}
                </div>
              )}
              {limitErr && <LimitPrompt limit={limitErr.limit} message={limitErr.message} businessId={targetBizId || businesses[0]?.id} />}

              <PublicDocPaper doc={data.doc} />
              <SharedCommentsDrawer
                apiBase={
                  bizParam && tplParam
                    ? `/api/v1/public/doc/${encodeURIComponent(bizParam)}/${encodeURIComponent(tplParam)}`
                    : `/api/v1/public/doc/${encodeURIComponent(segment || "")}`
                }
                allowComments={data.doc.allowComments}
                paperSelector=".pd-paper-wrap"
              />
            </>
          );
        })()}
      </main>
      <BrandFooter />
    </div>
  );
}
