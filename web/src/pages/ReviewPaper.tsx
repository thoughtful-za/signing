import { useMemo, useRef } from "react";
import { useFitFloatingBlocks } from "../signing/fitFloatingBlocks";
import { prepareDocumentHtml, renderStaticDocumentHtml } from "../signing/sanitizeHtml";
import { SignAppliedMark, SignField, SignFieldValue } from "../signing/types";
import { fillSharedBodyCodes, sharedBlocksFor } from "../signing/sharedBlocks";
import "./PackageDetail.css";

export type ReviewDocumentData = {
  templateId: string;
  name: string;
  headerHtml: string;
  bodyHtml: string;
  footerHtml: string;
  fields: SignField[];
  requireInitialsEveryPage: boolean;
  initialsCorner: string;
  signingTitles: string[];
  companySignerId?: string;
};

export type ReviewMark = SignAppliedMark & { imagePng?: string };

function escapeHtml(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function isCompany(f: SignField): boolean {
  return (f.party || "").toLowerCase() === "company";
}

function isChecked(v: string): boolean {
  return ["true", "yes", "1", "checked", "on"].includes(v.trim().toLowerCase());
}

/** Static HTML for one field as the business reviewer sees it. */
export function reviewFieldHtml(
  field: SignField,
  value: SignFieldValue | undefined,
  mark: ReviewMark | undefined,
  display: "inline" | "block",
  company: { signed: boolean; signaturePng?: string; initialsPng?: string; signerName?: string },
): string {
  const label = escapeHtml(field.label || field.id);
  const cls = "cs-fld cs-fld-" + display + (isCompany(field) ? " cs-fld-company" : "");
  if (field.type === "signature" || field.type === "initials") {
    const kindWord = field.type === "initials" ? "Initials" : "Signature";
    const sizeCls = field.type === "signature" ? " cs-fld-signature" : " cs-fld-initials";
    if (isCompany(field)) {
      const img = field.type === "initials" ? company.initialsPng || company.signaturePng : company.signaturePng;
      if (company.signed && img) {
        return (
          '<span class="' + cls + sizeCls + ' cs-fld-mark is-done"><span class="cs-fld-label">' + label +
          ' (business)</span><img class="cs-mark-img" alt="Business ' + kindWord.toLowerCase() + '" src="' +
          escapeHtml(img) + '" />' +
          (company.signerName ? '<span class="cs-fld-by">' + escapeHtml(company.signerName) + "</span>" : "") +
          "</span>"
        );
      }
      return (
        '<span class="' + cls + sizeCls + ' cs-fld-mark is-company-open"><span class="cs-fld-label">' + label +
        ' (business)</span><span class="cs-fld-empty">Business ' + kindWord.toLowerCase() + " goes here</span></span>"
      );
    }
    if (mark && mark.imagePng) {
      return (
        '<span class="' + cls + sizeCls + ' cs-fld-mark is-done"><span class="cs-fld-label">' + label +
        '</span><img class="cs-mark-img" alt="Client ' + kindWord.toLowerCase() + '" src="' +
        escapeHtml(mark.imagePng) + '" /></span>'
      );
    }
    if (mark) {
      return (
        '<span class="' + cls + sizeCls + ' cs-fld-mark is-done"><span class="cs-fld-label">' + label +
        '</span><span class="cs-fld-empty">' + (field.type === "initials" ? "Initialled" : "Signed") + "</span></span>"
      );
    }
    return (
      '<span class="' + cls + sizeCls + ' cs-fld-mark is-missing"><span class="cs-fld-label">' + label +
      '</span><span class="cs-fld-empty">Not ' + (field.type === "initials" ? "initialled" : "signed") + " yet</span></span>"
    );
  }
  const raw = (value?.value || "").trim();
  let shown: string;
  if (field.type === "checkbox") {
    shown = isChecked(raw) ? "Yes (ticked)" : "No (not ticked)";
  } else {
    shown = raw ? escapeHtml(raw) : '<span class="cs-fld-empty">Left blank</span>';
  }
  return (
    '<span class="' + cls + ' cs-fld-value"><span class="cs-fld-label">' + label +
    '</span><span class="cs-fld-text">' + shown + "</span></span>"
  );
}

function fillSlots(
  html: string,
  fieldsById: Map<string, SignField>,
  values: Record<string, SignFieldValue>,
  marks: Map<string, ReviewMark>,
  company: { signed: boolean; signaturePng?: string; initialsPng?: string; signerName?: string },
): string {
  if (!html || typeof DOMParser === "undefined") return html;
  const doc = new DOMParser().parseFromString("<div>" + html + "</div>", "text/html");
  const root = doc.body.firstElementChild as HTMLElement;
  for (const el of Array.from(root.querySelectorAll<HTMLElement>("[data-sp-slot]"))) {
    const fid = el.getAttribute("data-sp-field") || "";
    const display = el.getAttribute("data-sp-display") === "block" ? "block" : "inline";
    const field = fieldsById.get(fid);
    if (!field) {
      el.remove();
      continue;
    }
    const tpl = doc.createElement("template");
    tpl.innerHTML = reviewFieldHtml(field, values[fid], marks.get(fid), display, company);
    if (el.getAttribute("data-placed") === "1" && (field.type === "signature" || field.type === "initials")) {
      const wrap = doc.createElement("span");
      wrap.className = "cs-placed-slot";
      wrap.setAttribute("data-placed", "1");
      wrap.style.left = (el.getAttribute("data-dx") || "0") + "mm";
      wrap.style.top = (el.getAttribute("data-dy") || "0") + "mm";
      wrap.appendChild(tpl.content);
      el.replaceWith(wrap);
    } else {
      el.replaceWith(tpl.content);
    }
  }
  return root.innerHTML;
}

export function ReviewPaper({
  doc,
  docNumber,
  totalDocs,
  hideDocTag = false,
  values,
  marks,
  company,
  packageDocs,
  packageBlockLookup = false,
}: {
  doc: ReviewDocumentData;
  docNumber: number;
  totalDocs: number;
  hideDocTag?: boolean;
  values: Record<string, SignFieldValue>;
  marks: ReviewMark[];
  company: { signed: boolean; signaturePng?: string; initialsPng?: string; signerName?: string };
  packageDocs?: { fields: SignField[] }[];
  packageBlockLookup?: boolean;
}) {
  const fields = doc.fields || [];
  const known = useMemo(() => new Set(fields.map((f) => f.id)), [fields]);
  const markFieldIds = useMemo(() => new Set(fields.filter((f) => f.type === "signature" || f.type === "initials").map((f) => f.id)), [fields]);
  const shared = useMemo(
    () => (packageBlockLookup && packageDocs ? sharedBlocksFor(fields, packageDocs) : null),
    [packageBlockLookup, packageDocs, fields],
  );
  const headerFooterIds = shared ? shared.headerFooterIds : known;
  const bodyHtml = shared ? fillSharedBodyCodes(doc.bodyHtml, shared.bodyText, values) : doc.bodyHtml;
  const byId = useMemo(() => {
    const m = new Map<string, SignField>();
    for (const f of fields) m.set(f.id, f);
    return m;
  }, [fields]);
  const marksByField = useMemo(() => {
    const m = new Map<string, ReviewMark>();
    for (const mk of marks) m.set(mk.fieldId, mk);
    return m;
  }, [marks]);

  const header = useMemo(
    () => renderStaticDocumentHtml(doc.headerHtml, headerFooterIds, values, marks),
    [doc.headerHtml, headerFooterIds, values, marks],
  );
  const preparedFooter = useMemo(() => prepareDocumentHtml(stripPagePlaceholder(doc.footerHtml), headerFooterIds, markFieldIds), [doc.footerHtml, headerFooterIds, markFieldIds]);
  const footer = useMemo(
    () => fillSlots(preparedFooter.html, byId, values, marksByField, company),
    [preparedFooter, byId, values, marksByField, company],
  );
  const prepared = useMemo(() => prepareDocumentHtml(bodyHtml, known, markFieldIds),
    [bodyHtml, known, markFieldIds],
  );
  const body = useMemo(
    () => fillSlots(prepared.html, byId, values, marksByField, company),
    [prepared, byId, values, marksByField, company],
  );
  const unplaced = fields.filter((f) => !prepared.placedFieldIds.has(f.id) && !preparedFooter.placedFieldIds.has(f.id));
  const pageInitials = marksByField.get("page-initials");
  const paperRef = useRef<HTMLElement | null>(null);
  useFitFloatingBlocks(paperRef, [body, footer, header]);

  return (
    <article ref={paperRef} className="sp-paper cs-paper" aria-label={doc.name}>
      {totalDocs > 1 && !hideDocTag && (
        <div className="sp-paper-doc-tag">
          Document {docNumber} of {totalDocs}: {doc.name}
        </div>
      )}
      {header && <header className="sp-paper-header sp-prose" dangerouslySetInnerHTML={{ __html: header }} />}
      {body ? (
        <div className="sp-paper-body sp-prose" dangerouslySetInnerHTML={{ __html: body }} />
      ) : (
        <div className="sp-paper-body sp-prose">
          <p>This document has no text of its own. Open the PDF to read it.</p>
        </div>
      )}
      {unplaced.length > 0 && (
        <section className="cs-unplaced" aria-label={"Other fields for " + doc.name}>
          <h3 className="cs-unplaced-title">Details and signing</h3>
          <div
            className="cs-unplaced-grid"
            dangerouslySetInnerHTML={{
              __html: unplaced
                .map((f) => reviewFieldHtml(f, values[f.id], marksByField.get(f.id), "block", company))
                .join(""),
            }}
          />
        </section>
      )}
      {doc.requireInitialsEveryPage && (
        <div className="cs-page-initials">
          <span className="cs-fld-label">Client initials on every page</span>
          {pageInitials?.imagePng ? (
            <img className="cs-mark-img" alt="Client page initials" src={pageInitials.imagePng} />
          ) : (
            <span className="cs-fld-empty">{pageInitials ? "Initialled" : "Not initialled yet"}</span>
          )}
        </div>
      )}
      {footer && <footer className="sp-paper-footer sp-prose" dangerouslySetInnerHTML={{ __html: footer }} />}
    </article>
  );
}

function stripPagePlaceholder(html: string): string {
  if (!html) return "";
  let out = html.replace(/\s*[|·•/-]\s*Page\s+X\s+of\s+Y\b/gi, "");
  out = out.replace(/\bPage\s+X\s+of\s+Y\s*[|·•/-]\s*/gi, "");
  out = out.replace(/\bPage\s+X\s+of\s+Y\b/gi, "");
  return out;
}
