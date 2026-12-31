import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useParams } from "react-router-dom";
import { resolveApiUrl } from "../api";
import { BrandFooter } from "../components/BrandFooter";
import { BrandHeader } from "../components/BrandHeader";
import { SharedCommentsDrawer } from "../components/SharedCommentsDrawer";
import { isCompanyParty } from "../signing/fieldValidation";
import {
  PREVIEW_TYPE_WORDS,
  previewCornerWords,
  previewFieldLabel,
  previewPartyWords,
} from "./templatePreviewLabels";
import { PreparedSlot, prepareDocumentHtml } from "../signing/sanitizeHtml";
import { PreviewLayout, PreviewPages } from "./PreviewPages";
import "../components/AppShell.css";
import "./SignPage.css";
import "./TemplatePreviewPage.css";

type PreviewField = {
  id: string;
  type: string;
  label: string;
  party: string;
  options?: string[];
  required?: boolean;
};

type PreviewDoc = {
  businessName: string;
  templateName: string;
  hasLogo?: boolean;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  fields: PreviewField[];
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

type LoadState =
  | { kind: "loading" }
  | { kind: "ready"; doc: PreviewDoc }
  | { kind: "unavailable" }
  | { kind: "busy" }
  | { kind: "error" };

const TYPE_WORDS = PREVIEW_TYPE_WORDS;
const fieldLabel = previewFieldLabel;
const partyWords = previewPartyWords;
const cornerWords = previewCornerWords;

function setMeta(name: string, content: string) {
  let el = document.head.querySelector<HTMLMetaElement>('meta[name="' + name + '"]');
  if (!el) {
    el = document.createElement("meta");
    el.setAttribute("name", name);
    document.head.appendChild(el);
  }
  el.setAttribute("content", content);
}

function PreviewBlock({ field, display }: { field: PreviewField; display: "inline" | "block" }) {
  const company = isCompanyParty(field.party);
  const mark = field.type === "signature" || field.type === "initials";
  const typeWord = TYPE_WORDS[field.type] || "";
  const showType = typeWord && typeWord.toLowerCase() !== fieldLabel(field).toLowerCase();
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
      aria-label={fieldLabel(field) + ", filled in by the " + partyWords(field.party).toLowerCase()}
    >
      <span className="tp-block-label">{fieldLabel(field)}</span>
      <span className="tp-block-party">{partyWords(field.party)}</span>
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
  fieldsById: Map<string, PreviewField>;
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
    // prepared.html is sanitised by prepareDocumentHtml, the same code the client signing page uses.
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

function PreviewPaper({ doc }: { doc: PreviewDoc }) {
  const fields = doc.fields || [];
  const fieldsById = useMemo(() => {
    const m = new Map<string, PreviewField>();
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

  return (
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
      {doc.bodyHtml ? (
        <PreviewSection
          html={doc.bodyHtml}
          knownFieldIds={knownFieldIds}
          fieldsById={fieldsById}
          className="sp-paper-body sp-prose"
          as="div"
        />
      ) : (
        <div className="sp-paper-body sp-prose">
          <p className="tp-empty">This template has no document text yet.</p>
        </div>
      )}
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
          When this document is signed, the signer adds their initials in the {cornerWords(doc.initialsCorner)} corner of
          every page{doc.excludeFinalSignaturePage ? ", except the final signature page" : ""}.
        </p>
      )}
    </article>
  );
}

export function TemplatePreviewPage() {
  const { token } = useParams();
  const [state, setState] = useState<LoadState>({ kind: "loading" });

  useEffect(() => {
    setMeta("robots", "noindex, nofollow");
    const previousTitle = document.title;
    document.title = "Template preview on Signing.co.za";
    return () => {
      document.title = previousTitle;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    setState({ kind: "loading" });
    fetch(resolveApiUrl("/api/v1/template-previews/" + encodeURIComponent(token || "")), {
      cache: "no-store",
      credentials: "omit",
      headers: { Accept: "application/json" },
    })
      .then(async (res) => {
        if (cancelled) return;
        if (res.status === 429) {
          setState({ kind: "busy" });
          return;
        }
        if (!res.ok) {
          setState({ kind: "unavailable" });
          return;
        }
        const data = (await res.json()) as { available?: boolean; preview?: PreviewDoc };
        if (cancelled) return;
        if (!data.available || !data.preview) {
          setState({ kind: "unavailable" });
          return;
        }
        setState({ kind: "ready", doc: { ...data.preview, fields: data.preview.fields || [] } });
      })
      .catch(() => {
        if (!cancelled) setState({ kind: "error" });
      });
    return () => {
      cancelled = true;
    };
  }, [token]);

  const shell = (children: React.ReactNode) => (
    <div className="sa-shell sp-shell tp-shell">
      <div className="sa-backdrop" aria-hidden="true">
        <div className="sa-backdrop-studio" />
        <div className="sa-backdrop-linen" />
        <div className="sa-backdrop-guilloche" />
        <div className="sa-backdrop-vignette" />
      </div>
      <BrandHeader />
      <main id="content" className="sp-main">
        {children}
      </main>
      <BrandFooter />
    </div>
  );

  if (state.kind === "loading") {
    return shell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card" aria-live="polite">
          <h1 className="sp-state-title">Opening the preview...</h1>
          <p className="sp-state-desc">Loading the document now.</p>
        </section>
      </div>,
    );
  }

  if (state.kind !== "ready") {
    const title =
      state.kind === "busy"
        ? "Too many previews opened just now"
        : state.kind === "error"
          ? "Could not open the preview"
          : "This preview is no longer available";
    const detail =
      state.kind === "busy"
        ? "Please wait a minute, then reload this page."
        : state.kind === "error"
          ? "Check your internet connection, then reload this page."
          : "The link may have been turned off, or the template may have been removed. Ask the person who sent you the link if you need a new one.";
    return shell(
      <div className="sp-state-wrap">
        <section className="sa-card sp-state-card" role={state.kind === "unavailable" ? undefined : "alert"}>
          <h1 className="sp-state-title">
            {title}
          </h1>
          <p className="sp-state-desc">{detail}</p>
          <p className="tp-state-home">
            <a href="/">Go to the Signing.co.za home page</a>
          </p>
        </section>
      </div>,
    );
  }

  const doc = state.doc;
  const hasBlocks = doc.fields.length > 0;
  return shell(
    <div className="sp-container tp-container tp-m3-layout">
      <aside className="sa-card tp-intro tp-m3-info" aria-labelledby="tp-title">
        <div className="tp-badges">
          <span className="tp-badge">Preview only</span>
          <span className="tp-badge tp-badge-muted">Cannot be filled in or signed</span>
        </div>
        <h1 id="tp-title" className="sp-doc-title">
          {doc.templateName}
        </h1>
        {doc.hasLogo && token && (
          <p className="tp-biz-logo">
            <img src={resolveApiUrl("/api/v1/template-previews/" + encodeURIComponent(token) + "/logo")} alt={doc.businessName + " logo"} />
          </p>
        )}
        <p className="tp-from">
          Shared by <strong>{doc.businessName}</strong>. This is a preview of the template, so you can read it but you
          cannot fill it in or sign it here.
        </p>
        {hasBlocks && (
          <p className="tp-key">
            <span className="tp-key-swatch" aria-hidden="true" />
            <span>
              {doc.layout && doc.layout.pages && doc.layout.pages.length > 0 ? (
                <>
                  Coloured blocks are filled in later, either by the person who receives the document to sign, or by{" "}
                  {doc.businessName}.
                </>
              ) : (
                <>
                  Coloured blocks are filled in later: blocks marked <strong>Client</strong> by the person who receives the
                  document to sign, and blocks marked <strong>Business</strong> by {doc.businessName}.
                </>
              )}
            </span>
          </p>
        )}
      </aside>
      <div className="tp-m3-paper">
      <div className="sp-docs-stack">
        {doc.layout && doc.layout.pages && doc.layout.pages.length > 0 ? (
          <PreviewPages
            layout={doc.layout}
            fields={doc.fields}
            pictureSrc={(id) => resolveApiUrl("/api/v1/template-previews/" + encodeURIComponent(token || "") + "/pictures/" + encodeURIComponent(id))}
          />
        ) : (
          <PreviewPaper doc={doc} />
        )}
      </div>
      {token && (
        <SharedCommentsDrawer
          apiBase={"/api/v1/template-previews/" + encodeURIComponent(token)}
          allowComments={doc.allowComments}
          paperSelector=".tp-m3-paper"
        />
      )}
      {doc.layout && doc.layout.pages && doc.layout.pages.length > 0 && doc.requireInitialsEveryPage && (
        <p className="tp-initials-note tp-initials-note-pages">
          When this document is signed, the signer adds their initials in the {cornerWords(doc.initialsCorner)} corner of
          every page{doc.excludeFinalSignaturePage ? ", except the final signature page" : ""}.
        </p>
      )}
      </div>
    </div>,
  );
}
