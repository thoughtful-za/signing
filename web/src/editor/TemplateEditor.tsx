import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { EditorModel, FieldInfo, chipifyNewTokens, loadSource, rootIsUnchanged, serializeRoot, wrapPlacedMarks, liftBandMarks, restoreBandMarks } from "./sourceHtml";
import { chipFromTarget, fieldIdOfChip, markChipSelected, prepareChipForSelect } from "./chipSelect";
import { FieldBlockSettings, FieldTypeOptions } from "../pages/FieldBlockSettings";
import { cleanPastedHtml, plainTextToHtml } from "./pasteClean";
import { missingBlockCodeWarnings } from "./blockCodes";
import TemplateAiPanel from "./TemplateAiPanel";
import RemoveBlockDialog, { isBlockRemoveKey } from "./RemoveBlockDialog";
import {
  HelperFocus,
  HelperProposal,
  applyFindReplace,
  blockCounts,
  docStamp,
  isPhoneEditor,
  prefersReducedMotion,
  preservesBlocks,
  stripTags,
  waitMs,
} from "./templateAi";
import { safeColor, safeFontFamily, safeFontSize, safeLineHeight, TOOLBAR_COLORS, TOOLBAR_FONTS, TOOLBAR_HIGHLIGHTS, TOOLBAR_LINE_HEIGHTS, TOOLBAR_SIZES } from "./formatAllow";
import {
  HIGHLIGHT_FIRST,
  cloneHighlightRange,
  formatControlCopy,
  highlightStillActive,
  rangeFromTextOffsets,
  rangeInsideParts,
  restoreRange,
  savedHighlightIsUsable,
  selectionHasHighlight,
  textOffsetIn,
} from "./textSelection";
import { IMPORT_SIZE_MESSAGE, importTemplateFile, MAX_UPLOAD_BYTES, stripFormMarker } from "./importFile";
import { attachEditorPictureSrc, countPictures, MAX_TEMPLATE_PICTURES, pictureHtml, uploadTemplatePicture } from "./pictures";
import { LimitPrompt, limitKindFromError } from "../components/LimitPrompt";
import { clientPartyValue, partyBadgeText, partyClientIndex, partyTone } from "../clientParty";
import { INPUT_FIELD_TYPES, SIGNING_FIELD_TYPES, Field } from "../types";
import { editorPartyTypeTag, fieldCodeInDocument, fieldTypeLabel, makeTemplateField } from "../templateFields";
import { A4, deskHeightPx, footerPageLabel, isPageGap, mmToPx, pageBodyHeightPx } from "./pageLayout";
import { clearPageGaps, paginateBody } from "./paginateDom";
import { isMarkType, isSignerIdentityField, placedTokenHtml, signerIdentityPlaceholder } from "../markPlace";
import { beginMarkDrag, chipIsMark, clampPlacedMarksInView, moveMarkDrag, type DragSession } from "./markDrag";
import { EditorSplit, editorSplitStyle, useEditorSideSplit, useSideBySideSplit } from "./EditorSplit";
import { EDITOR_SIDE_DEFAULT } from "./editorSplit";
import "./TemplateEditor.css";
import Hint, { useHintState } from "../components/Hint";

export type EditorValue = { headerHtml: string; bodyHtml: string; footerHtml: string };
type Part = keyof EditorValue;

const PARTS: { key: Part; label: string; cls: string }[] = [
  { key: "headerHtml", label: "Header", cls: "sg-part-header" },
  { key: "bodyHtml", label: "Document", cls: "sg-part-body" },
  { key: "footerHtml", label: "Footer", cls: "sg-part-footer" },
];

type Props = {
  value: EditorValue;
  fields: FieldInfo[];
  /** Changes when a different template is opened, so the editor reloads. */
  docKey: string;
  businessId?: string;
  templateId?: string;
  /** False for roles that cannot edit templates (not a Manager or Admin). */
  canUseHelper?: boolean;
  clientCount?: number;
  clientRoles?: string[];
  onAddField?: (field: Field) => void;
  startEditing?: boolean;
  onRemoveField?: (id: string) => void;
  onChange: (next: EditorValue) => void;
  onSave: () => void;
  onPublish?: () => void;
  onUnpublish?: () => void;
  publishedLock?: boolean;
  saving: boolean;
  busyAction?: "" | "save" | "publish" | "unpublish";
  publishProblems?: string[];
  onDismissPublishProblems?: () => void;
  savedMsg: string;
  unsaved?: boolean;
  error: string;
  selectedFieldId?: string | null;
  onSelectField?: (id: string | null) => void;
  onPatchField?: (id: string, next: Field) => void;
  autoSignPreview?: { signerName?: string; signerTitle?: string; signaturePng?: string; initialsPng?: string };
  requireInitialsEveryPage?: boolean;
  onRequireInitialsEveryPage?: (on: boolean) => void;
};

type Mode = "normal" | "window" | "screen";

function fullscreenSupported(): boolean {
  if (typeof document === "undefined") return false;
  const d = document as Document & { webkitFullscreenEnabled?: boolean };
  const el = document.documentElement as HTMLElement & { webkitRequestFullscreen?: unknown };
  const enabled = d.fullscreenEnabled ?? d.webkitFullscreenEnabled ?? false;
  return Boolean(enabled && (el.requestFullscreen || el.webkitRequestFullscreen));
}

const FILL_TIP_KEY = "signing_fill_window_tip_dismissed";

export default function TemplateEditor({ value, fields, docKey, businessId, templateId = "", canUseHelper = true, onChange, onSave, onPublish, onUnpublish, publishedLock = false, saving, busyAction = "", publishProblems = [], onDismissPublishProblems, error, unsaved = true, selectedFieldId = null, onSelectField, onPatchField, clientCount = 1, clientRoles = [], onAddField, onRemoveField, startEditing = false, autoSignPreview, requireInitialsEveryPage = false, onRequireInitialsEveryPage }: Props) {
  const [view, setView] = useState<"doc" | "html">("doc");
  const viewRef = useRef<"doc" | "html">("doc");
  const pointTimer = useRef<number | null>(null);
  viewRef.current = view;
  const [mode, setMode] = useState<Mode>(startEditing ? "window" : "normal");
  const [canFull, setCanFull] = useState(false);
  const [active, setActive] = useState<Part>("bodyHtml");
  const [insertOpen, setInsertOpen] = useState(false);
  const [insertParty, setInsertParty] = useState("client");
  const [insertShowAll, setInsertShowAll] = useState(false);
  const insertDrag = useRef<(() => void) | null>(null);
  const pendingDrop = useRef<{ action: () => void; part: Part } | null>(null);
  const insertedSelect = useRef<{ id: string; before: Set<HTMLElement> } | null>(null);
  const [insertedSeq, setInsertedSeq] = useState(0);
  const [createOpen, setCreateOpen] = useState(false);
  const [newBlockType, setNewBlockType] = useState("short");
  const [newBlockParty, setNewBlockParty] = useState("client");
  const [newBlockName, setNewBlockName] = useState("");
  const [newBlockDraft, setNewBlockDraft] = useState<Field | null>(null);
  const [createError, setCreateError] = useState("");
  const [tableOpen, setTableOpen] = useState(false);
  const [tableRows, setTableRows] = useState(3);
  const [tableCols, setTableCols] = useState(3);
  const [tableHover, setTableHover] = useState({ rows: 3, cols: 3 });
  const tableGridRef = useRef<HTMLDivElement | null>(null);
  const [formatOpen, setFormatOpen] = useState(false);
  const [fileDropPart, setFileDropPart] = useState<Part | null>(null);
  const [selFmt, setSelFmt] = useState({ font: "", size: "", color: "", bgColor: "", align: "", lineHeight: "", strike: false });
  const [hasHighlight, setHasHighlight] = useState(false);
  const undoFallback = useRef<Array<{ part: Part; html: string }>>([]);
  const fileRef = useRef<HTMLInputElement>(null);
  const picRef = useRef<HTMLInputElement>(null);
  const [pickedPic, setPickedPic] = useState<HTMLImageElement | null>(null);
  const [picLimitMsg, setPicLimitMsg] = useState("");
  const [pendingInsert, setPendingInsert] = useState<string | null>(null);
  const [pendingConvert, setPendingConvert] = useState<{ html: string; name: string } | null>(null);
  const convertFallbackHtml = useRef<string | null>(null);
  useEffect(() => {
    let raw: string | null = null;
    try {
      raw = sessionStorage.getItem("signing-import-convert");
      if (raw) sessionStorage.removeItem("signing-import-convert");
    } catch {
      raw = null;
    }
    if (!raw) return;
    try {
      const got = JSON.parse(raw) as { html?: string; name?: string };
      if (!got.html) return;
      if (!businessId || !canUseHelper || isPhoneEditor()) {
        // No Helper on this screen, so keep the imported text.
        window.setTimeout(() => insertImportedHtml(stripFormMarker(got.html as string), "end"), 300);
        return;
      }
      convertFallbackHtml.current = got.html;
      setPendingConvert({ html: got.html, name: got.name || "the file" });
    } catch {
      // Ignore a broken hand-off.
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [docKey]);

  const [note, setNoteValue] = useHintState("");
  const [notePersistent, setNotePersistent] = useState(false);
  const setLastingNote = (msg: string) => {
    setNotePersistent(true);
    setNoteValue(msg);
  };
  function setNote(msg: string) {
    setNotePersistent(false);
    setNoteValue(msg);
  }
  const [insertCursorOk, setInsertCursorOk] = useState(false);
  const [fillTip, setFillTip] = useState(false);
  const [pagesOpen, setPagesOpen] = useState(true);
  const [pageCount, setPageCount] = useState(1);
  const [currentPage, setCurrentPage] = useState(1);
  const [pageTops, setPageTops] = useState<number[]>([0]);
  const [phoneUi, setPhoneUi] = useState(() => isPhoneEditor());
  const [aiPoint, setAiPoint] = useState(false);
  const [initialsAsk, setInitialsAsk] = useState<{ field: FieldInfo; created?: Field } | null>(null);
  const dragRef = useRef<DragSession | null>(null);
  const dragBefore = useRef<{ part: Part; html: string } | null>(null);
  const [pickedChip, setPickedChip] = useState<HTMLElement | null>(null);
  const pickedChipRef = useRef<HTMLElement | null>(null);
  pickedChipRef.current = pickedChip;
  const selectionSeq = useRef(0);
  const [removeAsk, setRemoveAsk] = useState<{ id: string; name: string; chip: HTMLElement | null } | null>(null);

  const rootRef = useRef<HTMLDivElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const partRefs = useRef<Record<Part, HTMLDivElement | null>>({ headerHtml: null, bodyHtml: null, footerHtml: null });
  const models = useRef<Record<Part, EditorModel | null>>({ headerHtml: null, bodyHtml: null, footerHtml: null });
  const edited = useRef<Record<Part, boolean>>({ headerHtml: false, bodyHtml: false, footerHtml: false });
  const lastEmitted = useRef<EditorValue>(value);
  const savedRange = useRef<Range | null>(null);
  const savedHighlight = useRef<Range | null>(null);
  const holdHighlight = useRef(false);
  const formatOpenRef = useRef(false);
  formatOpenRef.current = formatOpen;
  const htmlRefs = useRef<Record<Part, HTMLTextAreaElement | null>>({ headerHtml: null, bodyHtml: null, footerHtml: null });
  const fieldsRef = useRef(fields);
  fieldsRef.current = fields.map((f) => {
    if (isSignerIdentityField(f)) {
      const chosen = f.type === "signertitle" ? autoSignPreview?.signerTitle : autoSignPreview?.signerName;
      return { ...f, previewName: chosen || signerIdentityPlaceholder(f) };
    }
    const company = (f.party || "").toLowerCase() === "company";
    if (!company || !autoSignPreview) return f;
    if (f.type === "signature" && autoSignPreview.signaturePng) {
      return { ...f, previewImage: autoSignPreview.signaturePng, previewName: autoSignPreview.signerName || f.label };
    }
    if (f.type === "initials" && (autoSignPreview.initialsPng || autoSignPreview.signaturePng)) {
      return { ...f, previewImage: autoSignPreview.initialsPng || autoSignPreview.signaturePng, previewName: autoSignPreview.signerName || f.label };
    }
    return f;
  });
  const createdFields = useRef<Field[]>([]);
  const undoneCreated = useRef<Field[]>([]);
  const insertUndo = useRef<Array<{ part: Part; before: string; after: string; created?: Field; removedDefault?: Field; drag?: boolean; removedField?: Field }>>([]);
  const insertRedo = useRef<Array<{ part: Part; before: string; after: string; created?: Field; removedDefault?: Field; drag?: boolean; removedField?: Field }>>([]);
  const newBlockNameRef = useRef<HTMLInputElement>(null);
  const onAddFieldRef = useRef(onAddField);
  onAddFieldRef.current = onAddField;
  const onRemoveFieldRef = useRef(onRemoveField);
  onRemoveFieldRef.current = onRemoveField;
  const clientCountRef = useRef(clientCount);
  clientCountRef.current = clientCount;
  const clientRolesRef = useRef(clientRoles);
  clientRolesRef.current = clientRoles;
  const valueRef = useRef(value);
  valueRef.current = value;
  const windowBtnRef = useRef<HTMLButtonElement>(null);
  const screenBtnRef = useRef<HTMLButtonElement>(null);
  const scrollKeep = useRef<{ win: number; inner: number }>({ win: 0, inner: 0 });
  const scrollRef = useRef<HTMLDivElement>(null);
  const pageRef = useRef<HTMLElement>(null);
  const thumbRefs = useRef<(HTMLSpanElement | null)[]>([]);
  const sheetRefs = useRef<(HTMLElement | null)[]>([]);
  const [deskScale, setDeskScale] = useState(1);

  useEffect(() => setCanFull(fullscreenSupported()), []);

  useEffect(() => {
    const mq = window.matchMedia("(max-width: 599px)");
    const sync = () => setPhoneUi(mq.matches);
    sync();
    if (mq.addEventListener) mq.addEventListener("change", sync);
    else mq.addListener(sync);
    return () => {
      if (mq.removeEventListener) mq.removeEventListener("change", sync);
      else mq.removeListener(sync);
    };
  }, []);

  // On a phone the answers bar sits over the bottom of the screen and can
  // cover the toolbar when the editor opens. Scroll the toolbar into view.
  useEffect(() => {
    if (!window.matchMedia("(max-width: 599px)").matches) return;
    const t = window.setTimeout(() => {
      const bar = rootRef.current?.querySelector<HTMLElement>(".sg-bar");
      if (!bar) return;
      const r = bar.getBoundingClientRect();
      const limit = window.innerHeight - 64;
      if (r.bottom > limit) {
        window.scrollBy({ top: r.top - 72, behavior: "auto" });
      }
    }, 250);
    return () => window.clearTimeout(t);
  }, [docKey]);

  useEffect(() => {
    const restore = () => {
      if (mode === "normal" && !publishedLock && window.matchMedia("(min-width: 768px)").matches) setFillTip(true);
    };
    window.addEventListener("signing:restore-hints", restore);
    return () => window.removeEventListener("signing:restore-hints", restore);
  }, [mode, publishedLock]);

  // On computers and tablets, point out "Fill the window" once, until dismissed.
  useEffect(() => {
    if (mode !== "normal") return;
    const wide = window.matchMedia("(min-width: 768px)");
    if (!wide.matches) return;
    try {
      if (localStorage.getItem(FILL_TIP_KEY) === "1") return;
    } catch {
      // Storage blocked: still show the tip for this visit.
    }
    const t = window.setTimeout(() => setFillTip(true), 600);
    return () => window.clearTimeout(t);
  }, [mode]);

  useEffect(() => {
    if (!fillTip) return;
    const dismiss = () => {
      setFillTip(false);
      try {
        localStorage.setItem(FILL_TIP_KEY, "1");
      } catch {
        // Ignore blocked storage.
      }
    };
    const onDown = (e: Event) => {
      const t = e.target as Node | null;
      if (t && windowBtnRef.current && windowBtnRef.current.contains(t)) return;
      dismiss();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") dismiss();
    };
    const onResize = () => {
      if (!window.matchMedia("(min-width: 768px)").matches) setFillTip(false);
    };
    document.addEventListener("pointerdown", onDown, true);
    document.addEventListener("keydown", onKey);
    window.addEventListener("resize", onResize);
    return () => {
      document.removeEventListener("pointerdown", onDown, true);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("resize", onResize);
    };
  }, [fillTip]);

  const pageMetrics = () => {
    if (phoneUi) {
      const width = Math.max(280, (scrollRef.current?.clientWidth || 320) - 16);
      const height = Math.max(420, Math.round(width * 1.35));
      return {
        pageW: width,
        pageH: height,
        headerH: 72,
        footerH: 64,
        bodyH: Math.max(240, height - 72 - 64),
        gap: 20,
        marginX: 16,
      };
    }
    return {
      pageW: mmToPx(A4.widthMm),
      pageH: mmToPx(A4.heightMm),
      headerH: mmToPx(A4.bodyTopMm),
      footerH: mmToPx(A4.bodyBottomMm),
      bodyH: pageBodyHeightPx(),
      gap: A4.gapPx,
      marginX: mmToPx(A4.marginLeftMm),
    };
  };

  const bandPlain = (part: "headerHtml" | "footerHtml") => {
    const el = partRefs.current[part];
    return (el?.innerText || "").replace(/\s+/g, " ").trim();
  };

  const copyBand = (from: HTMLElement, to: HTMLElement) => {
    if (from === to) return;
    const desk = pageRef.current;
    if (desk) restoreBandMarks(desk);
    to.innerHTML = from.innerHTML;
    if (businessId) attachEditorPictureSrc(to, businessId);
  };

  const syncBandsFromMaster = () => {
    const desk = pageRef.current;
    if (!desk) return;
    for (const part of ["headerHtml", "footerHtml"] as const) {
      const master = partRefs.current[part];
      if (!master) continue;
      desk.querySelectorAll<HTMLElement>('[data-sg-part="' + part + '"]').forEach((el) => copyBand(master, el));
    }
  };

  const paginateNow = () => {
    if (viewRef.current !== "doc") return;
    const body = partRefs.current.bodyHtml;
    const desk = pageRef.current;
    if (!body || !desk) return;
    const m = pageMetrics();
    const { pageCount: next } = paginateBody(body, {
      headerPx: m.headerH,
      footerPx: m.footerH,
      bodyHeightPx: m.bodyH,
      phone: phoneUi,
    });
    desk.style.width = m.pageW + "px";
    desk.style.height = deskHeightPx(next, m.pageH, m.gap) + "px";
    setPageCount((c) => (c === next ? c : next));
    setPageTops((prev) => {
      const tops = Array.from({ length: next }, (_, i) => i * (m.pageH + m.gap));
      if (prev.length === tops.length && prev.every((v, i) => v === tops[i])) return prev;
      return tops;
    });
    wrapPlacedMarks(desk);
    clampPlacedMarksInView(desk);
    liftBandMarks(desk);
  };

  // Paginate the body into A4 pages after the document is shown or edited.
  useLayoutEffect(() => {
    if (view !== "doc") return;
    paginateNow();
    const scroller = scrollRef.current;
    const desk = pageRef.current;
    if (!scroller || !desk) return;
    const fit = () => {
      if (phoneUi) {
        setDeskScale(1);
        return;
      }
      const avail = scroller.clientWidth - 24;
      const pageW = mmToPx(A4.widthMm);
      setDeskScale(avail > 0 && avail < pageW ? Math.max(0.55, avail / pageW) : 1);
    };
    fit();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => fit()) : null;
    ro?.observe(scroller);
    const onScroll = () => {
      const sheets = sheetRefs.current.filter(Boolean) as HTMLElement[];
      if (!sheets.length) return;
      const mid = scroller.getBoundingClientRect().top + Math.min(scroller.clientHeight * 0.3, 160);
      let idx = 0;
      sheets.forEach((sheet, i) => {
        if (sheet.getBoundingClientRect().top <= mid) idx = i;
      });
      setCurrentPage(idx + 1);
    };
    scroller.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", fit);
    onScroll();
    return () => {
      ro?.disconnect();
      scroller.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", fit);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, view, docKey, phoneUi, value.bodyHtml, value.headerHtml, value.footerHtml]);

  useLayoutEffect(() => {
    if (view !== "doc") return;
    syncBandsFromMaster();
    paginateNow();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pageCount, view, docKey]);

  // Draw a small preview of each page inside its thumbnail in the Pages list.
  // Each thumbnail holds a scaled, read-only copy of the document, shifted so
  // that page's slice shows. Copies are refreshed a moment after typing stops,
  // so typing is not slowed down.
  useEffect(() => {
    if (mode === "normal" || view !== "doc" || !pagesOpen) return;
    const page = pageRef.current;
    if (!page) return;
    let timer = 0;
    const paint = () => {
      const firstSheet = page.querySelector<HTMLElement>(".sg-sheet");
      const width = firstSheet?.offsetWidth || page.offsetWidth;
      if (!width) return;
      const m = pageMetrics();
      const stride = m.pageH + m.gap;
      thumbRefs.current.slice(0, pageTops.length).forEach((sheet, i) => {
        if (!sheet) return;
        const w = sheet.clientWidth;
        const h = sheet.clientHeight;
        if (!w || !h) return;
        const scale = w / width;
        const copy = page.cloneNode(true) as HTMLElement;
        copy.removeAttribute("aria-label");
        copy.removeAttribute("id");
        copy.classList.add("sg-page-thumb-copy");
        copy.setAttribute("aria-hidden", "true");
        copy.setAttribute("inert", "");
        copy.querySelectorAll("[id]").forEach((n) => n.removeAttribute("id"));
        copy.querySelectorAll("[contenteditable]").forEach((n) => n.setAttribute("contenteditable", "false"));
        copy.querySelectorAll("a, button, input, select, textarea, [tabindex]").forEach((n) => n.setAttribute("tabindex", "-1"));
        copy.querySelectorAll("[aria-label], [role]").forEach((n) => {
          n.removeAttribute("aria-label");
          n.removeAttribute("role");
        });
        copy.querySelectorAll("[data-sg-part]").forEach((n) => n.removeAttribute("data-sg-part"));
        copy.style.width = width + "px";
        copy.style.maxWidth = "none";
        copy.style.minHeight = "0";
        copy.style.margin = "0";
        copy.style.border = "0";
        copy.style.borderRadius = "0";
        copy.style.boxShadow = "none";
        copy.style.position = "absolute";
        copy.style.top = "0";
        copy.style.left = "0";
        copy.style.transformOrigin = "0 0";
        copy.style.transform = "scale(" + scale + ") translateY(" + -i * stride + "px)";
        copy.style.pointerEvents = "none";
        sheet.replaceChildren(copy);
      });
    };
    const schedule = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(paint, 400);
    };
    // First draw straight away, then follow edits and size changes after a pause.
    const first = window.setTimeout(paint, 0);
    const mo = new MutationObserver(schedule);
    mo.observe(page, { subtree: true, childList: true, characterData: true, attributes: true });
    const ro = new ResizeObserver(schedule);
    ro.observe(page);
    window.addEventListener("resize", schedule);
    return () => {
      window.clearTimeout(timer);
      window.clearTimeout(first);
      mo.disconnect();
      ro.disconnect();
      window.removeEventListener("resize", schedule);
    };
  }, [mode, view, pagesOpen, pageTops, docKey]);

  const renderPart = useCallback((part: Part, src: string) => {
    const el = partRefs.current[part];
    if (!el) return;
    const { fragment, model } = loadSource(document, src, fieldsRef.current);
    el.replaceChildren(fragment);
    if (businessId) attachEditorPictureSrc(el, businessId);
    models.current[part] = model;
    edited.current[part] = false;
    if (part !== "bodyHtml") {
      pageRef.current?.querySelectorAll<HTMLElement>('[data-sg-part="' + part + '"]').forEach((clone) => {
        if (clone !== el) {
          clone.innerHTML = el.innerHTML;
          if (businessId) attachEditorPictureSrc(clone, businessId);
        }
      });
    }
  }, [businessId]);

  // Load when a different template is opened, or when the value changed outside the editor.
  const loadedKey = useRef<string | null>(null);
  useLayoutEffect(() => {
    const external =
      value.headerHtml !== lastEmitted.current.headerHtml ||
      value.bodyHtml !== lastEmitted.current.bodyHtml ||
      value.footerHtml !== lastEmitted.current.footerHtml;
    if (loadedKey.current === docKey && !external) return;
    loadedKey.current = docKey;
    lastEmitted.current = value;
    for (const p of PARTS) renderPart(p.key, value[p.key]);
    paginateNow();
    syncBandsFromMaster();
  }, [docKey, value, renderPart, view]);

  // Update chip labels when the field list changes, without touching the HTML.
  const fieldsSig = JSON.stringify(fields.map((f) => [f.id, f.label, f.party, f.partyLabel, f.type, f.autoFillSigningDate, f.safeForAutoSign]));
  useEffect(() => {
    const roots: HTMLElement[] = [];
    for (const p of PARTS) {
      const el = partRefs.current[p.key];
      if (el) roots.push(el);
    }
    pageRef.current?.querySelectorAll<HTMLElement>("[data-sg-part]").forEach((el) => {
      if (!roots.includes(el)) roots.push(el);
    });
    for (const el of roots) {
      for (const chip of Array.from(el.querySelectorAll<HTMLElement>(".sg-chip"))) {
        const id = chip.getAttribute("data-sg-chip") || "";
        const f = fields.find((x) => x.id === id);
        if (f) chip.setAttribute("data-sg-type", f.type || "");
        const label = chip.querySelector(".sg-chip-label");
        if (label) label.textContent = f ? f.label || f.type || id : id;
        const partyEl = chip.querySelector(".sg-chip-party");
        if (partyEl && f) {
          chip.setAttribute("data-sg-party", partyTone(f.party));
          partyEl.textContent = editorPartyTypeTag(f.partyLabel || partyBadgeText(f.party, clientRoles, clientCount), f.type, f.autoFillSigningDate);
          chip.setAttribute("data-sg-type", f.type || "");
        }
        prepareChipForSelect(chip);
        const autoSafe = Boolean(f?.safeForAutoSign) && f?.type !== "signature" && f?.type !== "initials";
        chip.classList.toggle("is-autosign", autoSafe);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fieldsSig, view]);

  const readPart = (part: Part): string => {
    const desk = pageRef.current;
    if (desk) restoreBandMarks(desk);
    const el = partRefs.current[part];
    const model = models.current[part];
    if (!el || !model) return valueRef.current[part];
    let html = model.source;
    if (edited.current[part] && !rootIsUnchanged(el, model)) html = serializeRoot(el, model);
    if (desk) liftBandMarks(desk);
    return html;
  };

  const emitFromDoc = () => {
    const next: EditorValue = {
      headerHtml: readPart("headerHtml"),
      bodyHtml: readPart("bodyHtml"),
      footerHtml: readPart("footerHtml"),
    };
    lastEmitted.current = next;
    onChange(next);
  };

  const partNodes = () => PARTS.map((p) => partRefs.current[p.key]);
  const partFromNode = (node: Node | null): { part: Part; el: HTMLElement } | null => {
    const el = !node ? null : node.nodeType === 1 ? (node as HTMLElement) : node.parentElement;
    const host = el?.closest("[data-sg-part]") as HTMLElement | null;
    const part = host?.getAttribute("data-sg-part") as Part | null;
    if (!host || !part) return null;
    return { part, el: host };
  };

  const rememberSelection = () => {
    const sel = document.getSelection();
    if (!sel || sel.rangeCount === 0) return;
    const r = sel.getRangeAt(0);
    const hit = partFromNode(r.commonAncestorContainer);
    if (hit) {
      savedRange.current = r.cloneRange();
      if (hit.part !== active) setActive(hit.part);
    }
  };

  const syncHighlight = () => {
    rememberSelection();
    const sel = document.getSelection();
    const parts = partNodes();
    const live = cloneHighlightRange(sel, parts);
    if (live) {
      savedHighlight.current = live;
      holdHighlight.current = false;
      setHasHighlight(true);
      return;
    }
    const savedUsable = savedHighlightIsUsable(savedHighlight.current, parts);
    const holding = holdHighlight.current || formatOpenRef.current;
    const activeNow = highlightStillActive({ liveHighlight: false, savedUsable, holdingMenus: holding });
    if (!activeNow) savedHighlight.current = null;
    setHasHighlight(activeNow);
  };

  useEffect(() => {
    document.addEventListener("selectionchange", syncHighlight);
    return () => document.removeEventListener("selectionchange", syncHighlight);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active, view, formatOpen]);

  const holdFormatSelection = () => {
    holdHighlight.current = true;
    rememberSelection();
    const live = cloneHighlightRange(document.getSelection(), partNodes());
    if (live) savedHighlight.current = live;
    if (savedHighlightIsUsable(savedHighlight.current, partNodes())) setHasHighlight(true);
  };

  const clearPickedChip = (notify = true) => {
    const root = rootRef.current;
    if (root) markChipSelected(root, null);
    setPickedChip(null);
    if (notify) onSelectField?.(null);
  };

  const findChip = (id: string): HTMLElement | null => {
    const root = rootRef.current;
    if (!root) return null;
    const matches = Array.from(root.querySelectorAll<HTMLElement>(".sg-chip[data-sg-chip]")).filter(
      (c) => fieldIdOfChip(c) === id && !c.classList.contains("sg-chip-sample") && !c.closest(".sg-page-thumb"),
    );
    return matches.find((c) => c.getClientRects().length > 0) || matches[0] || null;
  };

  const selectChip = (chip: HTMLElement, openSettings: boolean, focusLabel = false) => {
    const root = rootRef.current;
    setInsertOpen(false);
    setCreateOpen(false);
    if (root) markChipSelected(root, chip);
    setPickedChip(chip);
    setPickedPic(null);
    const id = fieldIdOfChip(chip);
    onSelectField?.(id || null);
    if (!id) return;
    const editable = !publishedLock && !(mode === "normal" && !phoneUi);
    if (!openSettings) return;
    const seq = ++selectionSeq.current;
    // Keep a clicked block itself selected, so Delete can remove it.
    // Enter on a block, or clicking the label, moves into its settings.
    if (editable && !phoneUi && !focusLabel) chip.focus({ preventScroll: true });
    requestAnimationFrame(() => {
      if (editable && !phoneUi && !focusLabel) {
        if (selectionSeq.current !== seq) return;
        const activeEl = document.activeElement;
        if (activeEl instanceof HTMLElement && activeEl.closest(".sg-block-settings")) return;
        const target = chip.isConnected ? chip : findChip(id);
        if (target && document.activeElement !== target) target.focus({ preventScroll: true });
        return;
      }
      const input = document.getElementById("sg-selected-block-label");
      (input as HTMLInputElement | null)?.focus({ preventScroll: true });
    });
  };

  useEffect(() => {
    const root = rootRef.current;
    if (!root || view !== "doc") return;
    const typeOf = (id: string) => fieldsRef.current.find((f) => f.id === id)?.type || "";
    const partOfChip = (chip: HTMLElement): Part => {
      let partEl = chip.closest("[data-sg-part]") as HTMLElement | null;
      const lift = chip.getAttribute("data-sg-lift");
      if (!partEl && lift) {
        const scope = chip.closest(".sg-sheet") || root;
        const anchor = scope.querySelector<HTMLElement>('.sg-placed-anchor[data-sg-lift="' + lift + '"]');
        partEl = (anchor?.closest("[data-sg-part]") as HTMLElement | null) || null;
      }
      return (partEl?.getAttribute("data-sg-part") || "bodyHtml") as Part;
    };
    const onDown = (e: PointerEvent) => {
      const chip = chipFromTarget(e.target);
      if (!chip || !chipIsMark(chip, typeOf)) return;
      const host = chip.closest("[data-sg-part]");
      if (host && host.getAttribute("contenteditable") === "false") return;
      dragRef.current = beginMarkDrag(chip, e.clientX, e.clientY);
      dragBefore.current = { part: partOfChip(chip), html: readPart(partOfChip(chip)) };
    };
    const onMove = (e: PointerEvent) => {
      const session = dragRef.current;
      if (!session) return;
      if (moveMarkDrag(session, e.clientX, e.clientY)) {
        e.preventDefault();
      }
    };
    const onUp = () => {
      const session = dragRef.current;
      dragRef.current = null;
      // A lifted header or footer block can be moved in the DOM between mousedown
      // and mouseup, so no click event reaches it. Select it here instead.
      if (session && !session.moved && session.chip.hasAttribute("data-sg-lift") && session.chip.isConnected) {
        selectChip(session.chip, true);
      }
      if (!session || !session.moved) return;
      if (session.chip.closest(".sg-editor") && !session.chip.closest(".sg-editor")!.classList.contains("is-readonly")) {
        const moved = session.chip;
        requestAnimationFrame(() => {
          const target = moved.isConnected ? moved : findChip(fieldIdOfChip(moved));
          target?.focus({ preventScroll: true });
        });
      }
      const part = partOfChip(session.chip);
      edited.current[part] = true;
      emitFromDoc();
      const before = dragBefore.current;
      dragBefore.current = null;
      if (before && before.part === part) {
        insertUndo.current.push({ part, before: before.html, after: readPart(part), drag: true });
        insertRedo.current = [];
      }
      const id = session.chip.getAttribute("data-sg-chip") || "";
      onPatchField?.(id, {
        ...(fieldsRef.current.find((f) => f.id === id) as Field),
        placed: true,
        placeDx: Number.parseFloat(session.chip.getAttribute("data-dx") || "0"),
        placeDy: Number.parseFloat(session.chip.getAttribute("data-dy") || "0"),
      });
    };
    root.addEventListener("pointerdown", onDown);
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    return () => {
      root.removeEventListener("pointerdown", onDown);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, docKey, pageCount]);

  useEffect(() => {
    clearPickedChip(false);
    onSelectField?.(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [docKey, view]);

  useEffect(() => {
    if (!selectedFieldId) {
      const root = rootRef.current;
      if (root) markChipSelected(root, null);
      setPickedChip(null);
      return;
    }
    const root = rootRef.current;
    if (!root) return;
    const current = pickedChipRef.current;
    if (current && root.contains(current) && fieldIdOfChip(current) === selectedFieldId) {
      markChipSelected(root, current);
      return;
    }
    const match = Array.from(root.querySelectorAll<HTMLElement>(".sg-editable .sg-chip, .sg-chip[data-sg-lift]")).find(
      (chip) => fieldIdOfChip(chip) === selectedFieldId,
    );
    if (match) {
      markChipSelected(root, match);
      setPickedChip(match);
    }
  }, [selectedFieldId, view, docKey]);

  const markEdited = (part: Part, source?: HTMLElement) => {
    edited.current[part] = true;
    if (part !== "bodyHtml") {
      const master = partRefs.current[part];
      if (master && source && source !== master) master.innerHTML = source.innerHTML;
      if (master) {
        pageRef.current?.querySelectorAll<HTMLElement>('[data-sg-part="' + part + '"]').forEach((clone) => {
          if (clone !== master && clone !== source) {
            clone.innerHTML = master.innerHTML;
            if (businessId) attachEditorPictureSrc(clone, businessId);
          }
        });
      }
    }
    emitFromDoc();
    window.requestAnimationFrame(() => paginateNow());
  };


  const [insertMark, setInsertMark] = useState<{ top: number; left: number; height: number; hidden?: boolean; flip?: boolean; below?: boolean } | null>(null);
  const insertMarkOn = useRef(false);
  const markDrag = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    dx: number;
    dy: number;
    moved: boolean;
    range: Range | null;
    cleanup: () => void;
  } | null>(null);
  const [markDragView, setMarkDragView] = useState<{
    x: number;
    y: number;
    moved: boolean;
    preview: { top: number; left: number; height: number } | null;
  } | null>(null);

  const rangeConnected = (r: Range | null) => {
    if (!r) return false;
    try {
      return r.startContainer.isConnected && !!partFromNode(r.startContainer);
    } catch {
      return false;
    }
  };

  const caretRect = (r: Range): DOMRect => {
    const rects = Array.from(r.getClientRects());
    const hit = rects.find((x) => x.height > 0 || x.width > 0);
    if (hit) return hit;
    const box = r.getBoundingClientRect();
    if (box.height > 0 || box.width > 0) return box;
    const node = r.startContainer;
    const el = node.nodeType === 1 ? (node as HTMLElement) : node.parentElement;
    return el ? el.getBoundingClientRect() : box;
  };

  const visibleInsertBox = () => {
    const sc = scrollRef.current;
    const bar = rootRef.current?.querySelector(".sg-bar")?.getBoundingClientRect();
    const topLimit = Math.max(8, bar ? bar.bottom + 4 : 8);
    if (sc) {
      const s = sc.getBoundingClientRect();
      return {
        top: Math.max(s.top + 4, topLimit),
        bottom: Math.min(s.bottom - 4, window.innerHeight - 8),
        left: s.left + 4,
        right: s.right - 4,
      };
    }
    return { top: topLimit, bottom: window.innerHeight - 8, left: 8, right: window.innerWidth - 8 };
  };

  const caretVisible = (rect: DOMRect) => {
    const box = visibleInsertBox();
    const mid = rect.top + Math.max(rect.height, 8) / 2;
    return mid >= box.top && mid <= box.bottom && rect.left >= box.left - 2 && rect.left <= box.right + 2;
  };



  const insertMarkPosition = (r: Range) => {
    const rect = caretRect(r);
    const height = Math.max(18, rect.height || 18);
    const box = visibleInsertBox();
    let leftLimit = box.left;
    let rightLimit = box.right;
    let topLimit = box.top;
    let bottomLimit = box.bottom;
    const hit = partFromNode(r.startContainer);
    const paper = hit?.el.closest<HTMLElement>(".sg-sheet, .sg-paper");
    if (paper) {
      const pr = paper.getBoundingClientRect();
      leftLimit = Math.max(leftLimit, pr.left + 4);
      rightLimit = Math.min(rightLimit, pr.right - 4);
    }
    const side = rootRef.current?.querySelector<HTMLElement>(".sg-side");
    if (side && !side.hidden) {
      const sr = side.getBoundingClientRect();
      if (sr.width > 0 && sr.height > 0) {
        if (sr.left > rect.left + 2 && sr.left >= (scrollRef.current?.getBoundingClientRect().left ?? 0)) {
          rightLimit = Math.min(rightLimit, sr.left - 8);
        } else if (sr.top > 0 && sr.left <= rect.left && sr.right >= rect.left && sr.top < rect.bottom + 40 && getComputedStyle(side).position === "fixed") {
          bottomLimit = Math.min(bottomLimit, sr.top - 8);
        }
      }
    }
    const labelWidth = 88;
    const flip = rect.left + 8 + labelWidth > rightLimit;
    const below = rect.top - 24 < topLimit;
    const hidden = !caretVisible(rect) || rect.left < leftLimit - 8 || rect.left > rightLimit + 8 || rect.top + height / 2 > bottomLimit;
    return { top: rect.top, left: rect.left, height, hidden, flip, below };
  };

  const showInsertMark = (r: Range) => {
    insertMarkOn.current = true;
    setInsertMark(insertMarkPosition(r));
  };

  const hideInsertMark = () => {
    insertMarkOn.current = false;
    setInsertMark(null);
  };


  useEffect(() => {
    const update = () => {
      if (view !== "doc") {
        setInsertCursorOk(true);
        return;
      }
      const range = rangeConnected(savedRange.current) ? savedRange.current : null;
      setInsertCursorOk(!!range && caretVisible(caretRect(range)));
    };
    update();
    const sc = scrollRef.current;
    document.addEventListener("selectionchange", update);
    window.addEventListener("scroll", update, true);
    sc?.addEventListener("scroll", update);
    window.addEventListener("resize", update);
    return () => {
      document.removeEventListener("selectionchange", update);
      window.removeEventListener("scroll", update, true);
      sc?.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, [view, insertOpen, tableOpen]);

  const INSERT_CURSOR_MSG = "Click in the document where you want to insert.";

  const cursorReadyToInsert = () => {
    rememberSelection();
    const range = rangeConnected(savedRange.current) ? savedRange.current : null;
    if (!range) return false;
    return caretVisible(caretRect(range));
  };

  const prepareInsertPoint = () => {
    if (view !== "doc") return false;
    if (!cursorReadyToInsert() || !savedRange.current) {
      hideInsertMark();
      setNote(INSERT_CURSOR_MSG);
      return false;
    }
    showInsertMark(savedRange.current);
    return true;
  };

  const keepInsertedInView = () => {
    hideInsertMark();
  };

  const guardInsertCursor = () => {
    if (view !== "doc") return true;
    if (cursorReadyToInsert()) return true;
    hideInsertMark();
    setNote(INSERT_CURSOR_MSG);
    return false;
  };

  const insertRangeAtPoint = (x: number, y: number): Range | null => {
    const root = rootRef.current;
    const body = partRefs.current.bodyHtml;
    const desk = pageRef.current;
    if (!root || !body || !desk) return null;
    const box = visibleInsertBox();
    if (x < box.left - 4 || x > box.right + 4 || y < box.top - 4 || y > box.bottom + 4) return null;

    const stack = document.elementsFromPoint(x, y).filter((el) => !el.closest(".sg-insert-mark, .sg-insert-preview"));
    const top = stack[0];
    if (!top || !desk.contains(top)) return null;
    if (top.closest(".sg-chip, .sg-band, .sg-placed-anchor, [data-sg-lift]")) return null;

    const sheet = Array.from(desk.querySelectorAll<HTMLElement>(".sg-sheet")).find((el) => {
      const r = el.getBoundingClientRect();
      return x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
    });
    if (!sheet) return null;
    const header = sheet.querySelector<HTMLElement>(".sg-band-header")?.getBoundingClientRect();
    const footer = sheet.querySelector<HTMLElement>(".sg-band-footer")?.getBoundingClientRect();
    if ((header && y <= header.bottom) || (footer && y >= footer.top)) return null;
    for (const chip of Array.from(root.querySelectorAll<HTMLElement>(".sg-chip"))) {
      if (!desk.contains(chip)) continue;
      const r = chip.getBoundingClientRect();
      if ((chip.classList.contains("sg-chip-placed") || chip.hasAttribute("data-sg-lift")) &&
          r.width > 0 && r.height > 0 && x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) return null;
    }

    const br = body.getBoundingClientRect();
    const cx = Math.min(Math.max(x, br.left + 1), br.right - 1);
    const cy = Math.min(Math.max(y, br.top + 1), br.bottom - 1);
    const d = document as Document & {
      caretPositionFromPoint?: (x: number, y: number) => { offsetNode: Node; offset: number } | null;
      caretRangeFromPoint?: (x: number, y: number) => Range | null;
    };
    let range: Range | null = null;
    if (d.caretPositionFromPoint) {
      const pos = d.caretPositionFromPoint(cx, cy);
      if (pos) {
        range = document.createRange();
        range.setStart(pos.offsetNode, pos.offset);
      }
    } else if (d.caretRangeFromPoint) {
      range = d.caretRangeFromPoint(cx, cy);
    }
    if (range) {
      range.collapse(true);
      const n = range.startContainer;
      const el = n.nodeType === Node.ELEMENT_NODE ? (n as Element) : n.parentElement;
      const chip = el?.closest(".sg-chip");
      if (chip && body.contains(chip)) {
        range = document.createRange();
        range.setStartAfter(chip);
        range.collapse(true);
      }
      const target = range.startContainer;
      const targetEl = target.nodeType === Node.ELEMENT_NODE ? (target as Element) : target.parentElement;
      if (body.contains(target) && !targetEl?.closest(".sg-chip, .sg-page-gap") && body.getAttribute("contenteditable") === "true") {
        return range;
      }
    }

    // Fall back to the nearest text boundary in the page body.
    let best: { distance: number; node: Node; offset: number } | null = null;
    const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
    const consider = (node: Node, offset: number, rx: number, ry: number) => {
      const distance = Math.abs(ry - y) * 4 + Math.abs(rx - x);
      if (!best || distance < best.distance) best = { distance, node, offset };
    };
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      if (n.parentElement?.closest(".sg-chip, .sg-page-gap")) continue;
      const len = n.textContent?.length || 0;
      for (let i = 0; i <= len; i++) {
        const r = document.createRange();
        r.setStart(n, i);
        r.collapse(true);
        const rect = Array.from(r.getClientRects())[0];
        if (rect) consider(n, i, rect.left, rect.top + rect.height / 2);
      }
    }
    const found = best as { distance: number; node: Node; offset: number } | null;
    if (!found) {
      if (body.getAttribute("contenteditable") !== "true") return null;
      const empty = document.createRange();
      empty.selectNodeContents(body);
      empty.collapse(false);
      return body.querySelector(".sg-chip") ? null : empty;
    }
    const nearest = document.createRange();
    nearest.setStart(found.node, found.offset);
    nearest.collapse(true);
    return nearest;
  };

  const startMarkDrag = (e: React.PointerEvent<HTMLSpanElement>) => {
    if (!e.isPrimary || (e.pointerType === "mouse" && e.button !== 0)) return;
    if (publishedLock || (mode === "normal" && !phoneUi) || !insertMark) return;
    e.preventDefault();
    e.stopPropagation();
    markDrag.current?.cleanup();
    const pointerId = e.pointerId;
    const label = e.currentTarget;
    try {
      label.setPointerCapture(pointerId);
    } catch {
      // Window listeners still receive the pointer.
    }

    const updateDrag = (x: number, y: number) => {
      const drag = markDrag.current;
      if (!drag) return;
      if (!drag.moved && Math.hypot(x - drag.startX, y - drag.startY) < 3) return;
      drag.moved = true;
      drag.range = insertRangeAtPoint(x, y);
      let preview: { top: number; left: number; height: number } | null = null;
      if (drag.range) {
        const pos = insertMarkPosition(drag.range);
        preview = { top: pos.top, left: pos.left, height: pos.height };
      }
      setMarkDragView({ x: x - drag.dx, y: y - drag.dy, moved: true, preview });
    };

    let lastX = e.clientX;
    let lastY = e.clientY;
    let scrollFrame = 0;
    const autoScroll = () => {
      scrollFrame = 0;
      if (!markDrag.current) return;
      const sc = scrollRef.current;
      if (markDrag.current.moved && sc) {
        const box = visibleInsertBox();
        let delta = 0;
        if (lastX >= box.left && lastX <= box.right) {
          if (lastY >= box.top && lastY < box.top + 24) delta = -8;
          else if (lastY <= box.bottom && lastY > box.bottom - 24) delta = 8;
        }
        if (delta) {
          const before = sc.scrollTop;
          sc.scrollTop += delta;
          if (sc.scrollTop !== before) updateDrag(lastX, lastY);
        }
      }
      scrollFrame = window.requestAnimationFrame(autoScroll);
    };

    const move = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return;
      ev.preventDefault();
      lastX = ev.clientX;
      lastY = ev.clientY;
      updateDrag(lastX, lastY);
    };
    const cleanup = () => {
      window.removeEventListener("pointermove", move, true);
      window.removeEventListener("pointerup", up, true);
      window.removeEventListener("pointercancel", cancel, true);
      window.removeEventListener("keydown", key, true);
      if (scrollFrame) window.cancelAnimationFrame(scrollFrame);
      try {
        if (label.hasPointerCapture(pointerId)) label.releasePointerCapture(pointerId);
      } catch {
        // The label may already be gone.
      }
    };
    const end = (commit: boolean, x = lastX, y = lastY) => {
      const drag = markDrag.current;
      if (!drag) return;
      cleanup();
      markDrag.current = null;
      setMarkDragView(null);
      if (commit && drag.moved && !publishedLock) {
        const range = insertRangeAtPoint(x, y);
        const body = partRefs.current.bodyHtml;
        if (range && body && body.contains(range.startContainer)) {
          if (pickedChipRef.current) clearPickedChip();
          savedRange.current = range.cloneRange();
          savedHighlight.current = null;
          holdHighlight.current = false;
          setHasHighlight(false);
          setActive("bodyHtml");
          body.focus({ preventScroll: true });
          const sel = document.getSelection();
          sel?.removeAllRanges();
          sel?.addRange(range);
          setInsertCursorOk(true);
        }
      }
      if (insertMarkOn.current && rangeConnected(savedRange.current) && savedRange.current) {
        setInsertMark(insertMarkPosition(savedRange.current));
      }
    };
    const up = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return;
      ev.preventDefault();
      ev.stopPropagation();
      end(true, ev.clientX, ev.clientY);
    };
    const cancel = (ev: PointerEvent) => {
      if (ev.pointerId === pointerId) end(false);
    };
    const key = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") {
        ev.preventDefault();
        ev.stopImmediatePropagation();
        end(false);
      }
    };
    markDrag.current = {
      pointerId,
      startX: e.clientX,
      startY: e.clientY,
      dx: e.clientX - insertMark.left,
      dy: e.clientY - insertMark.top,
      moved: false,
      range: null,
      cleanup: () => {
        cleanup();
        markDrag.current = null;
      },
    };
    window.addEventListener("pointermove", move, true);
    window.addEventListener("pointerup", up, true);
    window.addEventListener("pointercancel", cancel, true);
    window.addEventListener("keydown", key, true);
    scrollFrame = window.requestAnimationFrame(autoScroll);
  };

  useEffect(() => () => markDrag.current?.cleanup(), []);

  const insertMarkVisible = insertMark !== null;
  useEffect(() => {
    if (!insertMarkVisible) return;
    let frame = 0;
    const refresh = () => {
      if (markDrag.current?.moved) return;
      if (!insertMarkOn.current || !rangeConnected(savedRange.current) || !savedRange.current) return;
      const next = insertMarkPosition(savedRange.current);
      setInsertMark((prev) => prev && prev.top === next.top && prev.left === next.left && prev.height === next.height && prev.hidden === next.hidden && prev.flip === next.flip && prev.below === next.below ? prev : next);
    };
    const schedule = () => {
      if (frame) return;
      frame = window.requestAnimationFrame(() => {
        frame = 0;
        refresh();
      });
    };
    const sc = scrollRef.current;
    window.addEventListener("scroll", refresh, true);
    sc?.addEventListener("scroll", refresh);
    window.addEventListener("resize", refresh);
    window.addEventListener("sg-editor-side-width", schedule);
    document.addEventListener("pointermove", schedule, true);
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(schedule) : null;
    if (ro) {
      for (const el of [rootRef.current, sc, pageRef.current]) if (el) ro.observe(el);
    }
    const mo = typeof MutationObserver !== "undefined" ? new MutationObserver(schedule) : null;
    if (mo) {
      if (pageRef.current) mo.observe(pageRef.current, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["style", "class"] });
      const stage = rootRef.current?.querySelector(".sg-stage");
      if (stage) mo.observe(stage, { attributes: true, attributeFilter: ["style", "class"] });
    }
    refresh();
    return () => {
      if (frame) window.cancelAnimationFrame(frame);
      window.removeEventListener("scroll", refresh, true);
      sc?.removeEventListener("scroll", refresh);
      window.removeEventListener("resize", refresh);
      window.removeEventListener("sg-editor-side-width", schedule);
      document.removeEventListener("pointermove", schedule, true);
      ro?.disconnect();
      mo?.disconnect();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [insertMarkVisible]);

  useEffect(() => {
    if (!insertOpen) return;
    if (publishedLock || (mode === "normal" && !phoneUi)) {
      setInsertOpen(false);
      setCreateOpen(false);
      hideInsertMark();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, phoneUi, publishedLock]);

  const insertWasOpen = useRef(false);
  useEffect(() => {
    const wasOpen = insertWasOpen.current;
    insertWasOpen.current = insertOpen;
    if (wasOpen && !insertOpen && !tableOpen) hideInsertMark();
  }, [insertOpen, tableOpen]);

  const restoreSelection = () => {
    const r = savedRange.current;
    const hit = r ? partFromNode(r.commonAncestorContainer) : null;
    const el = hit?.el || partRefs.current[active];
    if (!el) return;
    el.focus({ preventScroll: true });
    if (r && el.contains(r.commonAncestorContainer)) {
      const sel = document.getSelection();
      sel?.removeAllRanges();
      sel?.addRange(r);
    }
  };

  const restoreHighlight = () => {
    const range = savedHighlight.current;
    const parts = partNodes();
    if (!savedHighlightIsUsable(range, parts) || !range) {
      restoreSelection();
      return false;
    }
    const hit = PARTS.find((p) => {
      const pe = partRefs.current[p.key];
      return Boolean(pe && pe.contains(range.commonAncestorContainer));
    });
    if (hit && hit.key !== active) setActive(hit.key);
    const el = hit ? partRefs.current[hit.key] : partRefs.current[active];
    el?.focus({ preventScroll: true });
    return restoreRange(range);
  };

  const withKeptHighlight = (run: () => void) => {
    restoreHighlight();
    const sel = document.getSelection();
    const parts = partNodes();
    if (!sel || sel.rangeCount === 0 || sel.isCollapsed || !rangeInsideParts(sel.getRangeAt(0), parts)) {
      run();
      syncHighlight();
      return;
    }
    const range = sel.getRangeAt(0);
    const partEl = PARTS.map((p) => partRefs.current[p.key]).find((el) => el && el.contains(range.commonAncestorContainer));
    if (!partEl) {
      run();
      syncHighlight();
      return;
    }
    const startOff = textOffsetIn(partEl, range.startContainer, range.startOffset);
    const endOff = textOffsetIn(partEl, range.endContainer, range.endOffset);
    try {
      run();
    } finally {
      try {
        partEl.focus({ preventScroll: true });
        const next = rangeFromTextOffsets(partEl, startOff, endOff);
        if (next && !next.collapsed) {
          restoreRange(next);
          savedHighlight.current = next.cloneRange();
          savedRange.current = next.cloneRange();
          setHasHighlight(true);
        }
      } catch {
        /* keep whatever selection the browser left */
      }
      const kept = savedHighlight.current;
      if (savedHighlightIsUsable(kept, partNodes())) restoreRange(kept);
      syncHighlight();
    }
  };

  const canFormatSelection = () =>
    selectionHasHighlight(document.getSelection(), partNodes()) || savedHighlightIsUsable(savedHighlight.current, partNodes());

  const readSelectionFormat = () => {
    const sel = document.getSelection();
    const node = sel && sel.rangeCount > 0 ? sel.getRangeAt(0).startContainer : null;
    const el = node ? (node.nodeType === 1 ? (node as HTMLElement) : node.parentElement) : null;
    if (!el || !rootRef.current?.contains(el)) {
      setSelFmt({ font: "", size: "", color: "", bgColor: "", align: "", lineHeight: "", strike: false });
      return;
    }
    const cs = window.getComputedStyle(el);
    const block = el.closest("p,h1,h2,h3,h4,h5,h6,li,blockquote,td,th,div") as HTMLElement | null;
    const bcs = block ? window.getComputedStyle(block) : cs;
    let bg = safeColor(el.style.backgroundColor || "");
    if (!bg && el.closest("mark")) bg = "#fef08a";
    let lh = safeLineHeight(block?.style.lineHeight || "");
    if (!lh && bcs.lineHeight && bcs.fontSize) {
      const ratio = parseFloat(bcs.lineHeight) / parseFloat(bcs.fontSize);
      if (Number.isFinite(ratio)) {
        if (Math.abs(ratio - 1.15) < 0.15) lh = "1.15";
        else if (Math.abs(ratio - 2.0) < 0.2) lh = "2";
        else if (Math.abs(ratio - 1.5) < 0.2) lh = "1.5";
      }
    }
    const alignRaw = (block?.style.textAlign || bcs.textAlign || "").toLowerCase();
    const align = alignRaw === "start" ? "left" : alignRaw === "end" ? "right" : alignRaw;
    setSelFmt({
      font: safeFontFamily(el.style.fontFamily || cs.fontFamily || ""),
      size: safeFontSize(el.style.fontSize || ""),
      color: safeColor(el.style.color || ""),
      bgColor: bg,
      align,
      lineHeight: lh,
      strike: Boolean(el.closest("s,del,strike")) || cs.textDecorationLine.includes("line-through"),
    });
  };

  const snapshotPart = (part: Part): string => {
    if (viewRef.current === "html") {
      return htmlRefs.current[part]?.value ?? valueRef.current[part];
    }
    return readPart(part);
  };

  const applyPartHtml = (part: Part, html: string) => {
    if (viewRef.current === "html") {
      const next = { ...valueRef.current, [part]: html };
      lastEmitted.current = next;
      onChange(next);
      return;
    }
    renderPart(part, html);
    edited.current[part] = true;
    emitFromDoc();
  };

  const tryUndoInsert = (): boolean => {
    const top = insertUndo.current[insertUndo.current.length - 1];
    if (!top) return false;
    if (snapshotPart(top.part) !== top.after) return false;
    insertUndo.current.pop();
    insertRedo.current.push(top);
    // Restore the field first so the document renders it as a block again.
    if (top.removedField) restoreCreatedField(top.removedField);
    applyPartHtml(top.part, top.before);
    if (top.created) dropCreatedField(top.created);
    if (top.removedDefault) restoreCreatedField(top.removedDefault);
    return true;
  };

  const tryRedoInsert = (): boolean => {
    const top = insertRedo.current[insertRedo.current.length - 1];
    if (!top) return false;
    if (snapshotPart(top.part) !== top.before) return false;
    insertRedo.current.pop();
    insertUndo.current.push(top);
    if (top.created) restoreCreatedField(top.created);
    if (top.removedDefault) dropCreatedField(top.removedDefault);
    if (top.removedField) dropCreatedField(top.removedField);
    applyPartHtml(top.part, top.after);
    return true;
  };

  useEffect(() => {
    // A header or footer block sits on the page sheet, outside the editable bands,
    // so Ctrl+Z there never reaches a band. Handle undo and redo for it here.
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || viewRef.current !== "doc") return;
      const t = e.target as HTMLElement | null;
      if (!t || !(t instanceof HTMLElement) || !t.closest(".sg-chip[data-sg-lift]")) return;
      const k = e.key.toLowerCase();
      if (k === "z" && !e.shiftKey) {
        if (tryUndoInsert()) e.preventDefault();
      } else if (k === "y" || (k === "z" && e.shiftKey)) {
        if (tryRedoInsert()) e.preventDefault();
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  const exec = (cmd: string, arg?: string) => {
    if (view !== "doc") return;
    if (cmd === "undo" && tryUndoInsert()) return;
    if (cmd === "redo" && tryRedoInsert()) return;
    if (cmd === "undo" && undoFallback.current.length > 0) {
      const snap = undoFallback.current.pop()!;
      renderPart(snap.part, snap.html);
      edited.current[snap.part] = true;
      emitFromDoc();
      syncCreatedFieldsAfterHistory();
      return;
    }
    if (cmd === "undo" || cmd === "redo") {
      restoreSelection();
      document.execCommand(cmd, false, arg);
      markEdited(active);
      rememberSelection();
      readSelectionFormat();
      syncHighlight();
      return;
    }
    if (!canFormatSelection()) return;
    withKeptHighlight(() => {
      try {
        document.execCommand("styleWithCSS", false, "false");
      } catch {
        /* older browsers */
      }
      document.execCommand(cmd, false, arg);
    });
    markEdited(active);
    readSelectionFormat();
    if (cmd === "undo" || cmd === "redo") syncCreatedFieldsAfterHistory();
  };

  const applyInlineStyle = (prop: string, value: string) => {
    if (view !== "doc") return;
    restoreHighlight();
    const sel = document.getSelection();
    if (!sel || sel.rangeCount === 0 || sel.isCollapsed) {
      setNote("Highlight some text first.");
      return;
    }
    const range = sel.getRangeAt(0);
    const holder = document.createElement("div");
    holder.appendChild(range.cloneContents());
    const inner = holder.innerHTML;
    if (!inner) return;
    const html = value
      ? '<span style="' + prop + ": " + value + '">' + inner + "</span>"
      : inner.replace(new RegExp(prop + "\\s*:[^;\"]+;?", "gi"), "");
    withKeptHighlight(() => {
      document.execCommand("insertHTML", false, html);
    });
    markEdited(active);
    readSelectionFormat();
  };

  const applyBlockLineHeight = (lh: string) => {
    if (view !== "doc") return;
    if (!canFormatSelection()) {
      setNote(HIGHLIGHT_FIRST + ".");
      return;
    }
    restoreHighlight();
    const sel = document.getSelection();
    const node = sel && sel.rangeCount > 0 ? sel.getRangeAt(0).startContainer : null;
    const el = node ? (node.nodeType === 1 ? (node as HTMLElement) : node.parentElement) : null;
    const partEl = partRefs.current[active];
    const block = el?.closest("p,h1,h2,h3,h4,h5,h6,li,blockquote,td,th") as HTMLElement | null;
    if (!block || !partEl || !partEl.contains(block)) {
      setNote("Highlight some text in a paragraph first to change line spacing.");
      return;
    }
    undoFallback.current.push({ part: active, html: readPart(active) });
    if (undoFallback.current.length > 20) undoFallback.current.shift();
    if (lh) block.style.lineHeight = lh;
    else block.style.removeProperty("line-height");
    markEdited(active);
    restoreHighlight();
    syncHighlight();
    readSelectionFormat();
  };

  const indentParagraph = (dir: 1 | -1) => {
    if (view !== "doc") return;
    let node: Node | null = null;
    const chip = pickedChipRef.current;
    if (chip && chip.isConnected) node = chip;
    else {
      const sel = document.getSelection();
      if (sel && sel.rangeCount > 0) node = sel.getRangeAt(0).startContainer;
      if (!node && savedRange.current) node = savedRange.current.startContainer;
    }
    const el = !node ? null : node.nodeType === 1 ? (node as HTMLElement) : node.parentElement;
    const host = el?.closest("[data-sg-part]") as HTMLElement | null;
    let block = el?.closest("p,h1,h2,h3,h4,h5,h6,li,blockquote,td,th") as HTMLElement | null;
    if (!block && el && host && host.contains(el) && el !== host) block = el;
    if (!block || !host || !host.contains(block)) {
      setNote("Click in the paragraph you want to indent, or select the block.");
      return;
    }
    const part = (host.getAttribute("data-sg-part") || active) as Part;
    const cur = parseFloat(block.style.marginLeft || "0") || 0;
    const next = Math.max(0, Math.min(120, cur + dir * 24));
    if (next === cur) return;
    undoFallback.current.push({ part, html: readPart(part) });
    if (undoFallback.current.length > 20) undoFallback.current.shift();
    if (next > 0) block.style.marginLeft = next + "px";
    else block.style.removeProperty("margin-left");
    markEdited(part);
  };

  const insertPageBreak = () => {
    if (!guardInsertCursor()) return;
    setFormatOpen(false);
    insertHtml('<hr style="page-break-before: always"><p><br></p>');
    markEdited(active);
    keepInsertedInView();
  };

  const clearSelectionFormatting = () => {
    if (view !== "doc") return;
    if (!canFormatSelection()) return;
    restoreHighlight();
    withKeptHighlight(() => {
      document.execCommand("removeFormat");
      const sel = document.getSelection();
      if (sel && sel.rangeCount > 0 && !sel.isCollapsed) {
        const range = sel.getRangeAt(0);
        const holder = document.createElement("div");
        holder.appendChild(range.cloneContents());
        holder.querySelectorAll("span[style], mark").forEach((n) => {
          if ((n as HTMLElement).classList.contains("sg-chip")) return;
          const parent = n.parentNode;
          while (n.firstChild) parent?.insertBefore(n.firstChild, n);
          parent?.removeChild(n);
        });
        document.execCommand("insertHTML", false, holder.innerHTML);
      }
    });
    setFormatOpen(false);
    markEdited(active);
    readSelectionFormat();
  };

  const importFileToEditor = async (file: File) => {
    if (!businessId) return;
    if (file.size > MAX_UPLOAD_BYTES) {
      setLastingNote(IMPORT_SIZE_MESSAGE);
      return;
    }
    setLastingNote("Reading the file. Please wait.");
    try {
      const res = await importTemplateFile(businessId, file, (msg) => setLastingNote(msg));
      if (showAi) {
        // Ask the Helper to convert the file into a signable template. Nothing
        // changes on the page until the person replies yes.
        convertFallbackHtml.current = res.html;
        setPendingConvert({ html: res.html, name: file.name });
        setLastingNote("");
      } else {
        insertImportedHtml(res.html, "end");
      }
      if (res.warnings?.length) setNote(res.warnings.join(" "));
    } catch (err) {
      setLastingNote((err as Error).message || "That file could not be added.");
    }
  };

  const insertImportedHtml = (rawHtml: string, where: "cursor" | "end") => {
    const html = stripFormMarker(rawHtml);
    if (view !== "doc") switchView("doc");
    if (where === "end") {
      const el = partRefs.current.bodyHtml;
      if (el) {
        el.focus({ preventScroll: true });
        const r = document.createRange();
        r.selectNodeContents(el);
        r.collapse(false);
        const sel = document.getSelection();
        sel?.removeAllRanges();
        sel?.addRange(r);
        setActive("bodyHtml");
      }
    } else {
      if (!guardInsertCursor()) return;
      restoreSelection();
    }
    document.execCommand("insertHTML", false, html);
    markEdited(where === "end" ? "bodyHtml" : active);
    keepInsertedInView();
    setPendingInsert(null);
  };

  const addPicture = async (file: File) => {
    if (!businessId) {
      setNote("Save is not needed first, but this business could not be found.");
      return;
    }
    const htmlNow = PARTS.map((p) => partRefs.current[p.key]?.innerHTML || "").join("");
    setPicLimitMsg("");
    if (countPictures(htmlNow) >= MAX_TEMPLATE_PICTURES) {
      setPicLimitMsg("This template already has 20 pictures. Please remove one before adding another.");
      setNote("");
      return;
    }
    try {
      const pic = await uploadTemplatePicture(businessId, file);
      if (!guardInsertCursor()) return;
      insertHtml(pictureHtml(pic.id, businessId));
      const part = partRefs.current[active];
      if (part && businessId) attachEditorPictureSrc(part, businessId);
      markEdited(active);
      keepInsertedInView();
    } catch (err) {
      const e = err as Error & { code?: string };
      const msg = e.message || "That picture could not be added.";
      if (limitKindFromError(msg, e.code) === "pictures") {
        setPicLimitMsg(msg);
        setNote("");
      } else {
        setLastingNote(msg);
      }
    }
  };

  const changePickedPic = (kind: "smaller" | "larger" | "left" | "center" | "right") => {
    const img = pickedPic;
    if (!img) return;
    let width = Number.parseInt(img.getAttribute("width") || "50", 10) || 50;
    let align = img.getAttribute("data-align") || "left";
    if (kind === "smaller") width = Math.max(10, width - 10);
    if (kind === "larger") width = Math.min(100, width + 10);
    if (kind === "left" || kind === "center" || kind === "right") align = kind;
    img.setAttribute("width", String(width));
    img.setAttribute("data-align", align);
    img.setAttribute("style", "width: " + width + "%");
    if (businessId) attachEditorPictureSrc(img.parentElement || img, businessId);
    markEdited(active);
  };

  const insertHtml = (html: string) => {
    restoreSelection();

    const ok = document.execCommand("insertHTML", false, html);
    if (!ok) {
      const sel = document.getSelection();
      if (sel && sel.rangeCount) {
        const r = sel.getRangeAt(0);
        r.deleteContents();
        const tpl = document.createElement("template");
        tpl.innerHTML = html;
        r.insertNode(tpl.content);
      }
    }
  };

  const insertFieldNow = (f: FieldInfo, created?: Field, requestedPart: Part = active) => {
    const part = view === "doc" && savedRange.current && partFromNode(savedRange.current.startContainer) ? partFromNode(savedRange.current.startContainer)!.part : requestedPart;
    setInsertOpen(false);
    setCreateOpen(false);
    setCreateError("");
    setInitialsAsk(null);
    setActive(part);
    const before = snapshotPart(part);
    const mark = isMarkType(f.type || created?.type);
    const insertedType = f.type || created?.type || "";
    const insertedParty = (f.party || created?.party || "").toLowerCase();
    const beforeChips = new Set(Array.from(rootRef.current?.querySelectorAll<HTMLElement>(".sg-editable .sg-chip") || []).filter(
      (chip) => fieldIdOfChip(chip) === f.id,
    ));
    let removedDefault: Field | undefined;
    if (mark) {
      let defaultId = "";
      if (insertedParty === "company" && insertedType === "signature") defaultId = "co_sig";
      else if (insertedParty === "client" || insertedParty === "") defaultId = insertedType === "initials" ? "ini" : "sig";
      if (defaultId && f.id !== defaultId) {
        const def = fieldsRef.current.find((item) => item.id === defaultId);
        // The default sig/ini/co_sig is not in the document, so it would show again in the
        // signing section and duplicate the block the user is inserting. A default
        // that is in the document (placed by the user) stays where it is.
        if (def && isMarkType(def.type) && def.type === insertedType && !documentHasField(defaultId)) {
          removedDefault = { ...def, maxLength: def.maxLength ?? 0, safeForAutoSign: def.safeForAutoSign ?? false };
          fieldsRef.current = fieldsRef.current.filter((item) => item.id !== defaultId);
          onRemoveFieldRef.current?.(defaultId);
        }
      }
    }
    const token = mark ? placedTokenHtml(f.id, { placed: true, dx: 0, dy: 0 }) : "{{" + f.id + "}}";
    if (mark) {
      f.placed = true;
      f.placeDx = 0;
      f.placeDy = 0;
      if (created) {
        created.placed = true;
        created.placeDx = 0;
        created.placeDy = 0;
      }
      if (!fieldsRef.current.some((item) => item.id === f.id)) {
        fieldsRef.current = [...fieldsRef.current, f];
      } else {
        fieldsRef.current = fieldsRef.current.map((item) => (item.id === f.id ? { ...item, placed: true, placeDx: 0, placeDy: 0 } : item));
      }
    }
    if (view === "html") {
      const ta = htmlRefs.current[part];
      if (!ta) return;
      const a = ta.selectionStart ?? ta.value.length;
      const b = ta.selectionEnd ?? a;
      const next = ta.value.slice(0, a) + token + ta.value.slice(b);
      lastEmitted.current = { ...valueRef.current, [part]: next };
      onChange(lastEmitted.current);
      insertUndo.current.push({ part, before, after: next, created, removedDefault });
      insertRedo.current = [];
      requestAnimationFrame(() => {
        ta.focus();
        ta.setSelectionRange(a + token.length, a + token.length);
      });
      return;
    }
    const el = partRefs.current[part];
    const model = models.current[part];
    if (part === "footerHtml" && el) {
      el.focus();
      const plain = document.createTextNode((el.textContent || "").trim() ? " {{" + f.id + "}}" : "{{" + f.id + "}}");
      el.appendChild(plain);
    } else {
      restoreSelection();
      // Insert the code as plain text at the caret (a non-editable chip would be
      // pushed outside its paragraph by the browser), then show it as a chip.
      document.execCommand("insertText", false, "{{" + f.id + "}}");
    }
    if (el && model) chipifyNewTokens(document, el, model, fieldsRef.current);
    if (mark && el) {
      const chip = el.querySelector<HTMLElement>('[data-sg-chip="' + f.id + '"]');
      if (chip) {
        chip.classList.add("sg-chip-placed");
        chip.setAttribute("data-placed", "1");
        chip.setAttribute("data-dx", "0.00");
        chip.setAttribute("data-dy", "0.00");
        chip.style.position = "relative";
        chip.style.left = "0mm";
        chip.style.top = "0mm";
        chip.style.zIndex = "4";
      }
    }
    edited.current[part] = true;
    emitFromDoc();
    insertUndo.current.push({ part, before, after: readPart(part), created, removedDefault });
    insertRedo.current = [];
    keepInsertedInView();
    insertedSelect.current = { id: f.id, before: beforeChips };
    setInsertedSeq((n) => n + 1);
  };

  const insertField = (f: FieldInfo, created?: Field) => {
    if (view !== "html" && !guardInsertCursor()) return;
    const type = f.type || created?.type || "";
    if (type === "initials" && !requireInitialsEveryPage) {
      setInsertOpen(false);
      setCreateOpen(false);
      setInitialsAsk({ field: f, created });
      return;
    }
    insertFieldNow(f, created);
  };

  const documentHasField = (id: string): boolean => {
    if (viewRef.current === "html") {
      return fieldCodeInDocument(
        {
          headerHtml: htmlRefs.current.headerHtml?.value ?? valueRef.current.headerHtml,
          bodyHtml: htmlRefs.current.bodyHtml?.value ?? valueRef.current.bodyHtml,
          footerHtml: htmlRefs.current.footerHtml?.value ?? valueRef.current.footerHtml,
        },
        id,
      );
    }
    return fieldCodeInDocument(
      { headerHtml: readPart("headerHtml"), bodyHtml: readPart("bodyHtml"), footerHtml: readPart("footerHtml") },
      id,
    );
  };

  const restoreCreatedField = (field: Field) => {
    onAddFieldRef.current?.(field);
    if (!fieldsRef.current.some((f) => f.id === field.id)) {
      fieldsRef.current = [
        ...fieldsRef.current,
        { ...field, partyLabel: partyBadgeText(field.party, clientRolesRef.current, clientCountRef.current) },
      ];
    }
    if (!createdFields.current.some((f) => f.id === field.id)) createdFields.current.push(field);
  };

  const dropCreatedField = (field: Field) => {
    onRemoveFieldRef.current?.(field.id);
    fieldsRef.current = fieldsRef.current.filter((f) => f.id !== field.id);
    createdFields.current = createdFields.current.filter((f) => f.id !== field.id);
  };

  const syncCreatedFieldsAfterHistory = () => {
    const stillThere: Field[] = [];
    for (const field of createdFields.current) {
      if (documentHasField(field.id)) stillThere.push(field);
      else {
        dropCreatedField(field);
        if (!undoneCreated.current.some((f) => f.id === field.id)) undoneCreated.current.push(field);
      }
    }
    createdFields.current = stillThere;
    const restored: Field[] = [];
    for (const field of undoneCreated.current) {
      if (documentHasField(field.id)) {
        restoreCreatedField(field);
      } else {
        restored.push(field);
      }
    }
    undoneCreated.current = restored;
  };

  /** Remove every copy of a block from the document, including lifted header and footer copies. */
  const removeBlockFromDocument = (id: string, field?: Field) => {
    const desk = pageRef.current;
    if (desk) restoreBandMarks(desk);
    const parts: Part[] = ["headerHtml", "bodyHtml", "footerHtml"];
    const serializeNow = (part: Part): string => {
      const el = partRefs.current[part];
      const model = models.current[part];
      if (!el || !model) return valueRef.current[part];
      return edited.current[part] && !rootIsUnchanged(el, model) ? serializeRoot(el, model) : model.source;
    };
    const before = parts.map((part) => ({ part, html: serializeNow(part) }));
    let changed = false;
    for (const part of parts) {
      const root = partRefs.current[part];
      if (!root) continue;
      const chips = Array.from(root.querySelectorAll<HTMLElement>('[data-sg-chip="' + CSS.escape(id) + '"]'));
      for (const node of chips) {
        const holder = node.parentElement;
        node.remove();
        if (holder && holder.classList.contains("sg-placed-anchor") && !holder.querySelector(".sg-chip")) holder.remove();
        changed = true;
        edited.current[part] = true;
      }
    }
    if (!changed) {
      if (desk) liftBandMarks(desk);
      return;
    }
    const afters = parts.map((part) => ({ part, html: serializeNow(part) }));
    syncBandsFromMaster();
    if (desk) liftBandMarks(desk);
    emitFromDoc();
    for (const b of before) {
      const after = (afters.find((a) => a.part === b.part) || b).html;
      if (after !== b.html) insertUndo.current.push({ part: b.part, before: b.html, after, removedField: field });
    }
    insertRedo.current = [];
  };

  const closeInsertMenu = () => {
    setInsertOpen(false);
    setCreateOpen(false);
    setCreateError("");
  };

  const openCreateBlock = () => {
    rememberSelection();
    const party = (partyClientIndex(insertParty) > Math.max(1, clientCount) ? "client" : insertParty);
    setNewBlockType("short");
    setNewBlockParty(party);
    setNewBlockName("");
    setNewBlockDraft({ id: "draft", type: "short", label: "", party, maxLength: 80, safeForAutoSign: true });
    setCreateError("");
    setCreateOpen(true);
  };

  const missingInitials = (() => {
    if (!onAddField) return [] as { party: string; label: string }[];
    const count = clientCount && clientCount > 1 ? clientCount : 1;
    const parties = ["company", ...Array.from({ length: count }, (_, i) => clientPartyValue(i + 1))];
    return parties
      .filter((party) => !fields.some((f) => f.type === "initials" && partyClientIndex(f.party) === partyClientIndex(party)))
      .map((party) => ({
        party,
        label: party === "company" ? "Business initials" : count > 1 ? "Client " + partyClientIndex(party) + " initials" : "Client initials",
      }));
  })();

  const createInitials = (party: string, label: string) => {
    if (!onAddFieldRef.current) return;
    if (view !== "html" && !guardInsertCursor()) return;
    const field = makeTemplateField({
      type: "initials",
      party,
      existingCount: fieldsRef.current.length,
      clientCount: clientCountRef.current,
      clientRoles: clientRolesRef.current,
      name: label,
    });
    while (fieldsRef.current.some((f) => f.id === field.id)) field.id += "-1";
    const info: FieldInfo = {
      ...field,
      partyLabel: partyBadgeText(field.party, clientRolesRef.current, clientCountRef.current),
    };
    onAddFieldRef.current(field);
    fieldsRef.current = [...fieldsRef.current, info];
    createdFields.current.push(field);
    undoneCreated.current = undoneCreated.current.filter((f) => f.id !== field.id);
    closeInsertMenu();
    insertField(info, field);
  };

  const insertCommonBlock = (type: "signature" | "initials" | "short" | "date") => {
    if (readOnlyForInsert()) return;
    if (view !== "doc" || !guardInsertCursor()) return;
    const party = (partyClientIndex(insertParty) > Math.max(1, clientCount) ? "client" : insertParty);
    const same = fieldsRef.current.filter((f) => f.type === type && partyClientIndex(f.party) === partyClientIndex(party));
    if (type === "signature" || type === "initials") {
      if (same[0]) {
        insertField(same[0]);
        return;
      }
    }
    if (!onAddFieldRef.current) return;
    const field = makeTemplateField({
      type,
      party,
      existingCount: fieldsRef.current.length,
      clientCount: clientCountRef.current,
      clientRoles: clientRolesRef.current,
    });
    while (fieldsRef.current.some((f) => f.id === field.id)) field.id += "-1";
    const info: FieldInfo = {
      ...field,
      partyLabel: partyBadgeText(field.party, clientRolesRef.current, clientCountRef.current),
    };
    onAddFieldRef.current(field);
    fieldsRef.current = [...fieldsRef.current, info];
    createdFields.current.push(field);
    undoneCreated.current = undoneCreated.current.filter((f) => f.id !== field.id);
    closeInsertMenu();
    insertField(info, field);
  };

  const readOnlyForInsert = () => publishedLock || (mode === "normal" && !phoneUi);

  const startInsertDrag = (e: React.DragEvent, action: () => void) => {
    insertDrag.current = action;
    e.dataTransfer.effectAllowed = "copy";
    e.dataTransfer.setData("application/x-signing-block", "block");
  };
  const endInsertDrag = () => {
    insertDrag.current = null;
  };

  useEffect(() => {
    if (!insertOpen) return;
    const root = rootRef.current;
    if (!root) return;
    const dropRange = (e: DragEvent): { range: Range; part: Part } | null => {
      const t = e.target as Node | null;
      const el = t && (t.nodeType === 1 ? (t as Element) : t.parentElement);
      const editable = el?.closest<HTMLElement>(".sg-editable");
      if (!editable || !root.contains(editable) || editable.getAttribute("contenteditable") !== "true") return null;
      if (el?.closest(".sg-chip")) return null;
      const d = document as Document & {
        caretPositionFromPoint?: (x: number, y: number) => { offsetNode: Node; offset: number } | null;
        caretRangeFromPoint?: (x: number, y: number) => Range | null;
      };
      let range: Range | null = null;
      if (d.caretRangeFromPoint) {
        range = d.caretRangeFromPoint(e.clientX, e.clientY);
      } else if (d.caretPositionFromPoint) {
        const pos = d.caretPositionFromPoint(e.clientX, e.clientY);
        if (pos) {
          range = document.createRange();
          range.setStart(pos.offsetNode, pos.offset);
          range.collapse(true);
        }
      }
      if (!range || !editable.contains(range.startContainer)) return null;
      const hit = partFromNode(range.startContainer);
      if (!hit) return null;
      range.collapse(true);
      return { range, part: hit.part };
    };
    const over = (e: DragEvent) => {
      if (!insertDrag.current) return;
      e.preventDefault();
      e.stopPropagation();
      const hit = dropRange(e);
      e.dataTransfer!.dropEffect = hit ? "copy" : "none";
      if (hit) {
        savedRange.current = hit.range;
        if (hit.part !== active) setActive(hit.part);
        showInsertMark(hit.range);
      }
    };
    const drop = (e: DragEvent) => {
      const action = insertDrag.current;
      if (!action) return;
      e.preventDefault();
      e.stopPropagation();
      insertDrag.current = null;
      const hit = dropRange(e);
      if (!hit || readOnlyForInsert()) return;
      savedRange.current = hit.range;
      const sel = document.getSelection();
      sel?.removeAllRanges();
      sel?.addRange(hit.range);
      showInsertMark(hit.range);
      if (hit.part !== active) {
        // Let the editor switch to this part before inserting.
        setActive(hit.part);
        pendingDrop.current = { action, part: hit.part };
        return;
      }
      action();
    };
    root.addEventListener("dragover", over, true);
    root.addEventListener("drop", drop, true);
    return () => {
      root.removeEventListener("dragover", over, true);
      root.removeEventListener("drop", drop, true);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  });

  useEffect(() => {
    const pending = pendingDrop.current;
    if (pending && pending.part === active) {
      pendingDrop.current = null;
      pending.action();
    }
  }, [active]);

  useEffect(() => {
    if (!insertOpen || !phoneUi) return;
    const id = window.requestAnimationFrame(() => {
      const r = savedRange.current;
      const sheet = rootRef.current?.querySelector<HTMLElement>(".sg-side.has-insert");
      if (!r || !sheet || !rangeConnected(r)) return;
      const rect = caretRect(r);
      const top = sheet.getBoundingClientRect().top;
      const bottom = sheet.getBoundingClientRect().bottom;
      if (rect.bottom > top - 12 && rect.top < bottom) {
        const delta = rect.bottom - (top - 24);
        const sc = scrollRef.current;
        const before = sc?.scrollTop ?? 0;
        if (sc) sc.scrollTop += delta;
        if (!sc || sc.scrollTop === before) window.scrollBy({ top: delta, behavior: "auto" });
      }
      showInsertMark(r);
    });
    return () => window.cancelAnimationFrame(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [insertOpen, phoneUi]);

  const confirmCreateBlock = () => {
    if (!onAddFieldRef.current) return;
    const name = newBlockName.trim();
    if (!name) {
      setCreateError("Give this block a name.");
      newBlockNameRef.current?.focus();
      return;
    }
    const field = makeTemplateField({
      type: newBlockType,
      party: newBlockParty,
      existingCount: fieldsRef.current.length,
      clientCount: clientCountRef.current,
      clientRoles: clientRolesRef.current,
      name,
    });
    const info: FieldInfo = {
      ...field,
      partyLabel: partyBadgeText(field.party, clientRolesRef.current, clientCountRef.current),
    };
    if (newBlockDraft && newBlockDraft.type === field.type) {
      field.maxLength = newBlockDraft.maxLength;
      field.safeForAutoSign = newBlockDraft.safeForAutoSign;
      if (field.type === "phone") field.phoneFormat = newBlockDraft.phoneFormat ?? "international";
      if ((field.type === "dropdown" || field.type === "radio") && newBlockDraft.options && newBlockDraft.options.length > 0) field.options = newBlockDraft.options;
      if (field.type === "date" && newBlockDraft.autoFillSigningDate) field.autoFillSigningDate = true;
    }
    if ((field.type === "dropdown" || field.type === "radio") && (!field.options || field.options.length === 0)) field.options = ["Yes", "No"];
    onAddFieldRef.current(field);
    fieldsRef.current = [...fieldsRef.current.filter((f) => f.id !== field.id), { ...info, ...field, partyLabel: info.partyLabel }];
    createdFields.current.push(field);
    undoneCreated.current = undoneCreated.current.filter((f) => f.id !== field.id);
    closeInsertMenu();
    insertField(info, field);
  };


  useEffect(() => {
    if (!tableOpen) return;
    setTableHover({ rows: 3, cols: 3 });
    const id = window.requestAnimationFrame(() => tableGridRef.current?.focus({ preventScroll: true }));
    return () => window.cancelAnimationFrame(id);
  }, [tableOpen]);

  const insertTable = (rows: number, cols: number) => {
    if (!guardInsertCursor()) return;
    setTableOpen(false);
    let html = "<table><tbody>";
    for (let r = 0; r < rows; r++) {
      html += "<tr>";
      for (let c = 0; c < cols; c++) html += r === 0 ? "<th><br></th>" : "<td><br></td>";
      html += "</tr>";
    }
    html += "</tbody></table><p><br></p>";
    insertHtml(html);
    markEdited(active);
    keepInsertedInView();
  };

  const onPaste = (part: Part) => (e: React.ClipboardEvent<HTMLDivElement>) => {
    e.preventDefault();
    const html = e.clipboardData.getData("text/html");
    const text = e.clipboardData.getData("text/plain");
    const clean = html ? cleanPastedHtml(html, document) : plainTextToHtml(text);
    document.execCommand("insertHTML", false, clean);
    markEdited(part, e.currentTarget);
  };

  const switchView = (next: "doc" | "html") => {
    if (next === view) return;
    if (view === "doc") {
      emitFromDoc();
    }
    setView(next);
    setInsertOpen(false);
    setCreateOpen(false);
    setTableOpen(false);
    requestAnimationFrame(() => {
      if (next === "doc") {
        // Reload from the current HTML so edits made in the code view show.
        const v = lastEmitted.current;
        for (const p of PARTS) renderPart(p.key, v[p.key]);
        partRefs.current[active]?.focus({ preventScroll: true });
      } else {
        htmlRefs.current[active]?.focus({ preventScroll: true });
      }
    });
  };

  // Expanded modes.
  const setExpanded = (next: Mode) => {
    scrollKeep.current = { win: window.scrollY, inner: rootRef.current?.querySelector(".sg-scroll")?.scrollTop ?? 0 };
    setMode(next);
  };

  const exitExpanded = useCallback(() => {
    const d = document as Document & { webkitExitFullscreen?: () => void; webkitFullscreenElement?: Element };
    if (document.fullscreenElement || d.webkitFullscreenElement) {
      if (document.exitFullscreen) document.exitFullscreen().catch(() => undefined);
      else d.webkitExitFullscreen?.();
    }
    setMode("normal");
  }, []);

  useEffect(() => {
    const onFs = () => {
      const d = document as Document & { webkitFullscreenElement?: Element };
      const fsEl = document.fullscreenElement || d.webkitFullscreenElement;
      if (!fsEl) setMode((m) => (m === "screen" ? "normal" : m));
    };
    document.addEventListener("fullscreenchange", onFs);
    document.addEventListener("webkitfullscreenchange", onFs);
    return () => {
      document.removeEventListener("fullscreenchange", onFs);
      document.removeEventListener("webkitfullscreenchange", onFs);
    };
  }, []);

  useEffect(() => {
    if (mode !== "normal") return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || !pickedChipRef.current) return;
      if (formatOpen || tableOpen || insertOpen) return;
      if (document.querySelector(".tpl-autosign-pop:popover-open")) return;
      clearPickedChip();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [mode, formatOpen, tableOpen, insertOpen]);

  useEffect(() => {
    if (mode === "normal") return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (document.querySelector(".tpl-autosign-pop:popover-open")) return;
        if (formatOpen || tableOpen || insertOpen) {
          e.stopPropagation();
          setFormatOpen(false);
          holdHighlight.current = false;
          setTableOpen(false);
          setInsertOpen(false);
          setCreateOpen(false);
          setCreateError("");
          return;
        }
        if (pickedChipRef.current) {
          e.stopPropagation();
          clearPickedChip();
          return;
        }
        if (mode === "window") {
          e.stopPropagation();
          setMode("normal");
        }
      }
    };
    document.addEventListener("keydown", onKey);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = prevOverflow;
    };
  }, [mode, formatOpen, tableOpen, insertOpen, createOpen]);

  useEffect(() => {
    if (!formatOpen && !tableOpen && !insertOpen) return;
    const close = (e: Event) => {
      const t = e.target as Node | null;
      if (t && rootRef.current?.querySelector(".sg-bar")?.contains(t)) return;
      // Resizing the columns keeps the open menu and moves its insertion marker.
      if (t instanceof Element && t.closest(".sg-split")) return;
      if (insertOpen && !formatOpen && !tableOpen) {
        // The insert list stays in the side panel until X, Esc or an insertion.
        // Choosing a block in the document switches to that block's settings.
        if (chipFromTarget(t)) {
          setInsertOpen(false);
          setCreateOpen(false);
          setCreateError("");
        }
        return;
      }
      setFormatOpen(false);
      holdHighlight.current = false;
      setTableOpen(false);
      setInsertOpen(false);
      setCreateOpen(false);
      setCreateError("");
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setFormatOpen(false);
        holdHighlight.current = false;
        setTableOpen(false);
        setInsertOpen(false);
        setCreateOpen(false);
        setCreateError("");
      }
    };
    document.addEventListener("pointerdown", close, true);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", close, true);
      document.removeEventListener("keydown", onKey);
    };
  }, [formatOpen, tableOpen, insertOpen]);

  useEffect(() => {
    // The page shell isolates its layers, which would keep the answers bar above
    // the editor. Lift that while the editor fills the window or screen.
    const expandedNow = mode !== "normal";
    document.body.classList.toggle("sg-editor-expanded", expandedNow);
    const html = document.documentElement;
    const prevHtmlOverflow = html.style.overflow;
    const prevBodyOverflow = document.body.style.overflow;
    if (expandedNow) {
      html.style.overflow = "hidden";
      document.body.style.overflow = "hidden";
    }
    return () => {
      document.body.classList.remove("sg-editor-expanded");
      html.style.overflow = prevHtmlOverflow;
      document.body.style.overflow = prevBodyOverflow;
    };
  }, [mode]);

  const prevMode = useRef<Mode>("normal");
  useEffect(() => {
    if (prevMode.current === mode) return;
    const was = prevMode.current;
    prevMode.current = mode;
    // Keep the cursor and scroll where they were.
    requestAnimationFrame(() => {
      const sc = rootRef.current?.querySelector<HTMLElement>(".sg-scroll");
      if (sc) sc.scrollTop = scrollKeep.current.inner;
      if (mode === "normal") window.scrollTo({ top: scrollKeep.current.win });
      if (mode === "normal") {
        const btn = was === "screen" ? screenBtnRef.current : windowBtnRef.current;
        if (view === "doc") restoreSelection();
        else btn?.focus({ preventScroll: true });
      }
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode]);

  const enterScreen = async () => {
    const el = rootRef.current as (HTMLDivElement & { webkitRequestFullscreen?: () => void }) | null;
    if (!el) return;
    scrollKeep.current = { win: window.scrollY, inner: rootRef.current?.querySelector(".sg-scroll")?.scrollTop ?? 0 };
    try {
      if (el.requestFullscreen) await el.requestFullscreen();
      else el.webkitRequestFullscreen?.();
      setMode("screen");
    } catch {
      setNote("Full screen is not available in this browser. Use Fill the window instead.");
    }
  };

  const toolBtn = (
    label: React.ReactNode,
    title: string,
    action: () => void,
    extra = "",
  ) => (
    <button
      type="button"
      className={"sg-tool " + extra}
      title={title}
      aria-label={title}
      onMouseDown={(e) => e.preventDefault()}
      onClick={action}
      disabled={view !== "doc" && !title.startsWith("Insert")}
    >
      {label}
    </button>
  );

  const waitForHighlight = view === "doc" && !hasHighlight;
  const formatCopy = (title: string) => formatControlCopy(title, !waitForHighlight && view === "doc");

  const formatToolBtn = (label: React.ReactNode, title: string, action: () => void, extra = "") => {
    const copy = formatCopy(title);
    return (
      <button
        type="button"
        className={"sg-tool " + extra}
        title={copy.title}
        aria-label={copy.ariaLabel}
        aria-disabled={waitForHighlight || undefined}
        disabled={view !== "doc"}
        onMouseDown={(e) => {
          e.preventDefault();
          if (!waitForHighlight) holdFormatSelection();
        }}
        onClick={() => {
          if (waitForHighlight) return;
          action();
        }}
      >
        {label}
      </button>
    );
  };

  useEffect(() => {
    const pending = insertedSelect.current;
    if (!pending) return;
    const root = rootRef.current;
    if (!root) return;
    const find = () => {
      const chips = Array.from(root.querySelectorAll<HTMLElement>(".sg-editable .sg-chip, .sg-chip[data-sg-lift]")).filter(
        (chip) => fieldIdOfChip(chip) === pending.id && !chip.classList.contains("sg-chip-sample"),
      );
      const fresh = chips.filter((chip) => !pending.before.has(chip));
      return fresh[fresh.length - 1] || chips[chips.length - 1];
    };
    const show = () => {
      const chip = find();
      if (chip) {
        markChipSelected(root, chip);
        setPickedChip(chip);
        setPickedPic(null);
        onSelectField?.(pending.id);
      }
      return !!chip;
    };
    show();
    const timer = window.setTimeout(() => {
      if (insertedSelect.current !== pending) return;
      show();
      insertedSelect.current = null;
    }, 150);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [insertedSeq]);

  useEffect(() => {
    if (!pickedChip || !phoneUi) return;
    const id = window.requestAnimationFrame(() => {
      const sheet = document.querySelector<HTMLElement>(".sg-side.has-block");
      if (!sheet || !pickedChip.isConnected) return;
      const chip = pickedChip.getBoundingClientRect();
      const top = sheet.getBoundingClientRect().top;
      if (chip.bottom > top - 8 || chip.top < 72) {
        const delta = chip.bottom - (top - 12);
        window.scrollBy({ top: delta, behavior: "auto" });
      }
    });
    return () => window.cancelAnimationFrame(id);
  }, [pickedChip, phoneUi]);

  const expanded = mode !== "normal";
  const readOnlyDoc = publishedLock || (mode === "normal" && !phoneUi);
  const [settingsHost, setSettingsHost] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    const update = () => {
      const host = document.getElementById("tpl-selected-block-slot");
      const panel = document.getElementById("template-settings-panel");
      const wide = window.matchMedia("(min-width: 840px)").matches;
      const visible = !!host && !!panel && !panel.hidden && wide && mode === "normal" && !phoneUi;
      setSettingsHost(visible ? host : null);
    };
    update();
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, [mode, phoneUi, pickedChip]);

  const codeWarnings = missingBlockCodeWarnings(value, fields.map((f) => f.id));
  const showAi = Boolean(businessId) && canUseHelper && !phoneUi && !readOnlyDoc;
  const splitWide = useSideBySideSplit(600);
  const sideShown = Boolean(
    (insertOpen && !readOnlyDoc) ||
    (pickedChip && onPatchField && !settingsHost) ||
    (showAi && businessId) ||
    (expanded && !phoneUi && !pickedChip),
  );
  const editorSplitOn = expanded && !phoneUi && splitWide && sideShown;
  const editorSplit = useEditorSideSplit(stageRef, editorSplitOn, EDITOR_SIDE_DEFAULT);
  useEffect(() => {
    if (readOnlyDoc) document.body.dataset.sgTemplateReadonly = "1";
    else delete document.body.dataset.sgTemplateReadonly;
    return () => { delete document.body.dataset.sgTemplateReadonly; };
  }, [readOnlyDoc]);

  useEffect(() => {
    if (docKey) clearAiHighlight();
    createdFields.current = [];
    undoneCreated.current = [];
    insertUndo.current = [];
    insertRedo.current = [];
    setInsertOpen(false);
    setCreateOpen(false);
    setCreateError("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [docKey]);

  useLayoutEffect(() => {
    if (!insertOpen || !createOpen) return;
    newBlockNameRef.current?.focus();
  }, [insertOpen, createOpen]);

  useEffect(() => () => clearAiHighlight(), []);

  const currentDoc = (): EditorValue => {
    // In the HTML code view the text areas hold the latest edits.
    if (viewRef.current === "html") return { ...valueRef.current };
    return {
      headerHtml: readPart("headerHtml"),
      bodyHtml: readPart("bodyHtml"),
      footerHtml: readPart("footerHtml"),
    };
  };

  const clearAiHighlight = () => {
    if (pointTimer.current) {
      window.clearTimeout(pointTimer.current);
      pointTimer.current = null;
    }
    const highlights = (CSS as unknown as { highlights?: { delete: (name: string) => void } }).highlights;
    highlights?.delete("sg-ai-edit");
    setAiPoint(false);
  };

  const highlightRange = (range: Range | null) => {
    const highlights = (CSS as unknown as { highlights?: { set: (name: string, h: unknown) => void } }).highlights;
    const HighlightCtor = (window as unknown as { Highlight?: new (r: Range) => unknown }).Highlight;
    if (range && highlights && HighlightCtor) {
      highlights.set("sg-ai-edit", new HighlightCtor(range));
    } else if (range) {
      const sel = document.getSelection();
      sel?.removeAllRanges();
      sel?.addRange(range);
    }
    setAiPoint(true);
  };

  const findQuoteRange = (part: Part, quote: string): Range | null => {
    const root = partRefs.current[part];
    const needle = stripTags(quote)
      .replace(/\{\{[^}]*\}\}|\[\[[^\]]*\]\]/g, " ")
      .replace(/\s+/g, " ")
      .trim();
    if (!root || !needle) return null;
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    const nodes: Text[] = [];
    let joined = "";
    const map: { node: Text; start: number }[] = [];
    while (walker.nextNode()) {
      const n = walker.currentNode as Text;
      map.push({ node: n, start: joined.length });
      joined += n.textContent || "";
      nodes.push(n);
    }
    // Collapse whitespace like the needle, and remember where each kept character came from.
    let hay = "";
    const rawAt: number[] = [];
    let prevSpace = false;
    for (let i = 0; i < joined.length; i++) {
      const ch = joined[i];
      if (/\s/.test(ch)) {
        if (prevSpace) continue;
        hay += " ";
        rawAt.push(i);
        prevSpace = true;
      } else {
        hay += ch;
        rawAt.push(i);
        prevSpace = false;
      }
    }
    let idx = hay.toLowerCase().indexOf(needle.toLowerCase());
    if (idx < 0) {
      const short = needle.slice(0, Math.min(48, needle.length));
      idx = hay.toLowerCase().indexOf(short.toLowerCase());
    }
    if (idx < 0) return null;
    const matchLen = hay.toLowerCase().indexOf(needle.toLowerCase()) === idx ? needle.length : Math.min(48, needle.length);
    const hayEnd = Math.min(idx + matchLen, hay.length);
    const rawStart = rawAt[idx] ?? 0;
    const rawEnd = hayEnd < rawAt.length ? rawAt[hayEnd] : joined.length;
    idx = rawStart;
    const end = rawEnd;
    const locate = (offset: number): { node: Text; offset: number } | null => {
      for (let i = map.length - 1; i >= 0; i--) {
        if (offset >= map[i].start) return { node: map[i].node, offset: Math.min(offset - map[i].start, (map[i].node.textContent || "").length) };
      }
      return map[0] ? { node: map[0].node, offset: 0 } : null;
    };
    const a = locate(idx);
    const b = locate(end);
    if (!a || !b) return null;
    const range = document.createRange();
    range.setStart(a.node, a.offset);
    range.setEnd(b.node, b.offset);
    return range;
  };

  const pointAt = (part: Part, quote: string) => {
    if (viewRef.current !== "doc") switchView("doc");
    const run = () => {
      const range = findQuoteRange(part, quote);
      const root = partRefs.current[part];
      const target = (range?.startContainer.parentElement || root) as HTMLElement | null;
      target?.scrollIntoView({ block: "center", behavior: prefersReducedMotion() ? "auto" : "smooth" });
      highlightRange(range);
      if (pointTimer.current) window.clearTimeout(pointTimer.current);
      pointTimer.current = window.setTimeout(() => clearAiHighlight(), 6000);
    };
    requestAnimationFrame(run);
  };

  const onHelperFocus = (focus: HelperFocus) => {
    pointAt(focus.part, focus.quote);
  };


  /**
   * Put nextSource into the part by changing only the blocks that differ, through
   * execCommand so Undo takes the Helper's change back. Chrome mangles blocks when
   * the selection spans whole blocks (it nests paragraphs in headings or pulls the
   * next heading into the paragraph), so each step selects the contents inside one
   * block, or selects one whole block only to delete it.
   */
  const replaceChangedBlocks = (el: HTMLElement, nextSource: string): boolean => {
    const { fragment } = loadSource(document, nextSource, fieldsRef.current);
    const holder = document.createElement("div");
    holder.appendChild(fragment);
    const sig = (n: Node) =>
      n.nodeType === 1
        ? (n as HTMLElement).outerHTML.replace(/ data-sg-n="\d+"/g, "")
        : (n.textContent || "").replace(/\s+/g, " ");
    const kidsOf = (root: Node) => Array.from(root.childNodes).filter((n) => !(n.nodeType === 3 && !(n.textContent || "").trim()));
    const oldKids = kidsOf(el);
    const newKids = kidsOf(holder);
    let pre = 0;
    while (pre < oldKids.length && pre < newKids.length && sig(oldKids[pre]) === sig(newKids[pre])) pre++;
    let suf = 0;
    while (
      suf < oldKids.length - pre &&
      suf < newKids.length - pre &&
      sig(oldKids[oldKids.length - 1 - suf]) === sig(newKids[newKids.length - 1 - suf])
    )
      suf++;
    const oldMid = oldKids.slice(pre, oldKids.length - suf);
    const newMid = newKids.slice(pre, newKids.length - suf);
    const htmlOf = (nodes: Node[]) =>
      nodes.map((n) => (n.nodeType === 1 ? (n as HTMLElement).outerHTML : (n.textContent || ""))).join("");
    const select = (r: Range) => {
      const s = document.getSelection();
      s?.removeAllRanges();
      s?.addRange(r);
    };
    const isEl = (n: Node | undefined): n is HTMLElement => !!n && n.nodeType === 1;
    const tagOf = (n: Node | undefined) => (isEl(n) ? n.tagName : "");
    /** Replace what is inside one block with new block HTML. */
    const fillBlock = (block: HTMLElement, html: string): boolean => {
      block.parentElement && el.focus({ preventScroll: true });
      const r = document.createRange();
      r.selectNodeContents(block);
      select(r);
      if (!html) return document.execCommand("delete");
      return document.execCommand("insertHTML", false, html);
    };
    const deleteBlock = (block: Node): boolean => {
      const r = document.createRange();
      r.selectNode(block);
      select(r);
      return document.execCommand("delete");
    };
    /** Can this block receive this new HTML through its contents without Chrome reshaping it? */
    const canHost = (block: Node, news: Node[]): boolean => {
      if (!isEl(block)) return false;
      const t = block.tagName;
      if (t === "P" || t === "DIV") return true;
      if (/^H[1-6]$/.test(t)) return news.length === 0 || news.every((n) => /^H[1-6]$/.test(tagOf(n)));
      return false;
    };
    el.focus({ preventScroll: true });
    if (oldMid.length === 0 && newMid.length === 0) return true;

    if (oldMid.length === 0) {
      // Pure insertion. Put it at the end of the block before, or before the first block.
      const prev = pre > 0 ? oldKids[pre - 1] : undefined;
      if (isEl(prev) && (prev.tagName === "P" || prev.tagName === "DIV" || newMid.every((n) => /^H[1-6]$/.test(tagOf(n))))) {
        const r = document.createRange();
        r.setStart(prev, prev.childNodes.length);
        r.collapse(true);
        select(r);
        return document.execCommand("insertHTML", false, htmlOf(newMid));
      }
      const next = oldKids[pre];
      if (isEl(next) && canHost(next, newMid)) {
        return fillBlock(next, htmlOf(newMid) + next.outerHTML);
      }
      return false;
    }

    if (oldMid.length === 1 && newMid.length === 1 && isEl(oldMid[0]) && isEl(newMid[0]) && oldMid[0].tagName === newMid[0].tagName) {
      const oldEl = oldMid[0] as HTMLElement;
      const newEl = newMid[0] as HTMLElement;
      const oldInner = oldEl.innerHTML.replace(/ data-sg-n="\d+"/g, "");
      const newInner = newEl.innerHTML.replace(/ data-sg-n="\d+"/g, "");
      if (oldInner !== newInner) {
        fillBlock(oldEl, newInner);
      }
      const wantStyle = newEl.getAttribute("style") || "";
      if ((oldEl.getAttribute("style") || "") !== wantStyle) {
        if (wantStyle) oldEl.setAttribute("style", wantStyle);
        else oldEl.removeAttribute("style");
      }
      return true;
    }
    if (oldMid.length === 1 && newMid.length > 0 && canHost(oldMid[0], newMid)) {
      return fillBlock(oldMid[0] as HTMLElement, htmlOf(newMid));
    }
    if (oldMid.length === 1 && newMid.length === 0) {
      return deleteBlock(oldMid[0]);
    }

    // Several old blocks. Keep one block that can host all the new HTML, delete the others,
    // then fill the kept block.
    let hostIdx = -1;
    for (let i = oldMid.length - 1; i >= 0; i--) {
      if (canHost(oldMid[i], newMid)) {
        hostIdx = i;
        break;
      }
    }
    if (hostIdx < 0) return false;
    const host = oldMid[hostIdx];
    for (let i = oldMid.length - 1; i >= 0; i--) {
      if (i !== hostIdx && !deleteBlock(oldMid[i])) return false;
    }
    if (!host.parentNode) return false;
    return fillBlock(host as HTMLElement, htmlOf(newMid));
  };

  const onHelperApply = async (proposal: HelperProposal, stamp: string): Promise<{ ok: boolean; reason?: string }> => {
    const before = currentDoc();
    if (docStamp(before.headerHtml, before.bodyHtml, before.footerHtml) !== stamp) {
      return { ok: false, reason: "The document changed after I suggested that edit, so I didn't apply it. Ask me again if you still want the change." };
    }
    const part = proposal.part;
    // Blocks the Helper adds (for example when turning an imported document
    // into a signable template) must exist before the new codes can show as chips.
    if (proposal.requireInitialsEveryPage && !requireInitialsEveryPage) {
      onRequireInitialsEveryPage?.(true);
    }
    const addedByHelper: Field[] = [];
    for (const nf of proposal.newFields || []) {
      const id = String(nf.id || "").trim();
      if (!id || fieldsRef.current.some((f) => f.id === id)) continue;
      const field = { ...nf, id, required: nf.required ?? true, maxLength: nf.maxLength ?? 0 } as Field;
      addedByHelper.push(field);
      onAddFieldRef.current?.(field);
      fieldsRef.current = [
        ...fieldsRef.current,
        { ...field, partyLabel: partyBadgeText(field.party, clientRolesRef.current, clientCountRef.current) },
      ];
    }
    if (addedByHelper.length) {
      const need = Math.max(...addedByHelper.map((f) => partyClientIndex(f.party)));
      if (need > clientCountRef.current) clientCountRef.current = need;
    }
    const nextPart = applyFindReplace(before[part], proposal.find, cleanPastedHtml(proposal.replace, document));
    if (nextPart == null) {
      return { ok: false, reason: "I couldn't find that exact place any more, so I didn't apply the edit. Ask me again if you still want the change." };
    }
    const after: EditorValue = { ...before, [part]: nextPart };
    if (!preservesBlocks(blockCounts(before.headerHtml, before.bodyHtml, before.footerHtml), blockCounts(after.headerHtml, after.bodyHtml, after.footerHtml))) {
      return { ok: false, reason: "That change would remove an input, signature or initials block, so I left the template as it is." };
    }
    if (viewRef.current !== "doc") {
      switchView("doc");
      // Let the document view reload from the latest HTML before editing it.
      await waitMs(60);
    }
    pointAt(part, stripTags(proposal.find) || proposal.find);
    if (!prefersReducedMotion()) await waitMs(800);
    const latest = currentDoc();
    if (docStamp(latest.headerHtml, latest.bodyHtml, latest.footerHtml) !== stamp) {
      clearAiHighlight();
      return { ok: false, reason: "The document changed after I suggested that edit, so I didn't apply it. Ask me again if you still want the change." };
    }
    const el = partRefs.current[part];
    if (!el) return { ok: false, reason: "The editor is not ready to apply that change." };
    if (part === "bodyHtml") clearPageGaps(el);
    el.focus({ preventScroll: true });
    const beforePartSource = before[part];
    let inserted = false;
    try {
      inserted = replaceChangedBlocks(el, nextPart);
    } catch {
      inserted = false;
    }
    const { fragment: checkFrag } = loadSource(document, nextPart, fieldsRef.current);
    const checkHolder = document.createElement("div");
    checkHolder.appendChild(checkFrag);
    const normSig = (root: HTMLElement) =>
      Array.from(root.childNodes)
        .filter((n) => !(n.nodeType === 3 && !(n.textContent || "").trim()) && !isPageGap(n))
        .map((n) => (n.nodeType === 1 ? (n as HTMLElement).outerHTML.replace(/ data-sg-n="\d+"/g, "") : (n.textContent || "").replace(/\s+/g, " ")))
        .join("");
    if (!inserted || el.querySelector("h1 p, h2 p, h3 p, p h2, p h1, p p") || normSig(el) !== normSig(checkHolder)) {
      // Fall back to exact renderPart so formatting-only and multi-heading edits never silently drop styles.
      renderPart(part, nextPart);
    }
    undoFallback.current.push({ part, html: beforePartSource });
    if (undoFallback.current.length > 20) undoFallback.current.shift();
    {
      const model = models.current[part];
      if (model) chipifyNewTokens(document, el, model, fieldsRef.current);
    }
    edited.current[part] = true;
    emitFromDoc();
    if (part !== "bodyHtml") syncBandsFromMaster();
    paginateNow();
    pointAt(part, stripTags(proposal.replace) || proposal.replace);
    if (!prefersReducedMotion()) await waitMs(900);
    clearAiHighlight();
    return { ok: true };
  };

  const canRemoveBlocks = Boolean(onRemoveField) && !readOnlyDoc;

  const askRemoveBlock = (id: string) => {
    if (!canRemoveBlocks) return;
    const f = fields.find((x) => x.id === id);
    if (!f) return;
    const chip = pickedChipRef.current && pickedChipRef.current.isConnected && fieldIdOfChip(pickedChipRef.current) === id
      ? pickedChipRef.current
      : findChip(id);
    selectionSeq.current++;
    setRemoveAsk({ id, name: f.label || fieldTypeLabel(f.type) || f.id, chip });
  };

  const cancelRemoveBlock = () => {
    const ask = removeAsk;
    setRemoveAsk(null);
    if (!ask) return;
    requestAnimationFrame(() => {
      const target = ask.chip && ask.chip.isConnected ? ask.chip : findChip(ask.id);
      target?.focus({ preventScroll: true });
    });
  };

  const confirmRemoveBlock = () => {
    const ask = removeAsk;
    if (!ask) return;
    setRemoveAsk(null);
    if (!canRemoveBlocks || !onRemoveField) return;
    const id = ask.id;
    const f = fields.find((x) => x.id === id);
    if (!f) return;
    const beforeTop = insertUndo.current[insertUndo.current.length - 1];
    removeBlockFromDocument(id, { ...f, maxLength: f.maxLength ?? 0, safeForAutoSign: f.safeForAutoSign ?? false });
    onRemoveField(id);
    clearPickedChip();
    const top = insertUndo.current[insertUndo.current.length - 1];
    const part: Part = top && top !== beforeTop ? top.part : "bodyHtml";
    // Leave focus in the document so Ctrl+Z or Cmd+Z can undo the removal.
    requestAnimationFrame(() => {
      const host = partRefs.current[part] || partRefs.current.bodyHtml;
      if (!host || phoneUi) return;
      host.focus({ preventScroll: true });
      const sel = document.getSelection();
      if (sel && !host.contains(sel.anchorNode)) {
        const range = document.createRange();
        range.selectNodeContents(host);
        range.collapse(false);
        sel.removeAllRanges();
        sel.addRange(range);
      }
    });
  };

  const removeKeyHandler = useRef<(e: KeyboardEvent) => void>(() => {});
  removeKeyHandler.current = (e: KeyboardEvent) => {
    if (removeAsk || !canRemoveBlocks || view !== "doc") return;
    if (!isBlockRemoveKey(e) || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || e.isComposing || e.defaultPrevented) return;
    const root = rootRef.current;
    const picked = pickedChipRef.current;
    if (!root || !picked || root.getClientRects().length === 0) return;
    const t = e.target;
    if (!(t instanceof Element)) return;
    if (t.closest("input, textarea, select, [role='combobox'], [role='listbox']")) return;
    const chip = chipFromTarget(t);
    if (!chip || !root.contains(chip) || chip.closest(".sg-page-thumb")) return;
    const id = fieldIdOfChip(chip);
    if (!id || id !== fieldIdOfChip(picked)) return;
    if (!fields.some((f) => f.id === id)) return;
    if (document.querySelector('[aria-modal="true"]')) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.repeat) return;
    askRemoveBlock(id);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => removeKeyHandler.current(e);
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  useEffect(() => {
    if (removeAsk && (readOnlyDoc || view !== "doc" || !fields.some((f) => f.id === removeAsk.id))) setRemoveAsk(null);
  }, [removeAsk, readOnlyDoc, view, fields]);

  useEffect(() => {
    setRemoveAsk(null);
  }, [docKey]);

  return (
    <div
      ref={rootRef}
      className={"sg-editor" + (readOnlyDoc ? " is-readonly" : "") + (publishedLock ? " is-published" : "") + (mode === "window" ? " sg-fill-window" : "") + (mode === "screen" ? " sg-full-screen" : "") + (phoneUi ? " is-phone" : "")}
      data-mode={mode}
    >
      {insertMark && (() => {
        const dragging = Boolean(markDragView?.moved);
        const markerView = (
          <>
            {dragging && markDragView?.preview && (
              <span
                className="sg-insert-preview"
                aria-hidden="true"
                style={{ top: markDragView.preview.top, left: markDragView.preview.left, height: markDragView.preview.height }}
              />
            )}
            <span
              className={"sg-insert-mark" + (insertMark.flip ? " is-flipped" : "") + (insertMark.below ? " is-below" : "") + (dragging ? " is-dragging" : "") + (dragging && !markDragView?.preview ? " is-invalid-drop" : "")}
              role="status"
              style={dragging && markDragView
                ? { top: markDragView.y, left: markDragView.x, height: insertMark.height }
                : { top: insertMark.top, left: insertMark.left, height: insertMark.height, visibility: insertMark.hidden ? "hidden" : undefined }}
            >
              <span className="sg-insert-mark-label" onPointerDown={startMarkDrag} onMouseDown={(e) => e.preventDefault()}>Inserts here</span>
            </span>
          </>
        );
        const host = document.fullscreenElement || rootRef.current;
        // Normal view: lift the marker out of the isolated page layers.
        const target = document.fullscreenElement ? host : document.body;
        return target ? createPortal(markerView, target) : markerView;
      })()}
      <div className="sg-bar" role="toolbar" aria-label="Document tools">
        {publishedLock && (
          <div className="sg-published-lock" role="status">
            <p className="sg-note">This template is published and cannot be edited. Unpublish it to make changes.</p>
            {onUnpublish && (
              <button type="button" className="sg-tool sg-tool-text sg-publish" disabled={saving} aria-busy={busyAction === "unpublish"} onClick={onUnpublish}>
                {busyAction === "unpublish" ? "Unpublishing…" : "Unpublish"}
              </button>
            )}
            {expanded && view === "doc" && <span className="sg-hint">Press Esc or the exit button to go back.</span>}
          </div>
        )}
        <div className="sg-views" role="group" aria-label="Editor view">
          <button type="button" className={"sg-view-btn" + (view === "doc" ? " is-on" : "")} aria-pressed={view === "doc"} onClick={() => switchView("doc")}>
            Document
          </button>
          <button type="button" className={"sg-view-btn" + (view === "html" ? " is-on" : "")} aria-pressed={view === "html"} onClick={() => switchView("html")}>
            HTML code
          </button>
        </div>
        <span className="sg-sep" aria-hidden="true" />
        {toolBtn(<span aria-hidden="true">↶</span>, "Undo", () => exec("undo"))}
        {toolBtn(<span aria-hidden="true">↷</span>, "Redo", () => exec("redo"))}
        <span className="sg-sep" aria-hidden="true" />
        {formatToolBtn(<b>B</b>, "Bold", () => exec("bold"))}
        {formatToolBtn(<i>I</i>, "Italic", () => exec("italic"))}
        {formatToolBtn(<u>U</u>, "Underline", () => exec("underline"))}
        <label
          className={"sg-heading" + (waitForHighlight ? " is-wait" : "")}
          title={waitForHighlight ? HIGHLIGHT_FIRST : "Text style"}
        >
          <span className="sg-sr">Text style</span>
          <select
            aria-label={waitForHighlight ? "Text style. " + HIGHLIGHT_FIRST : "Text style"}
            aria-disabled={waitForHighlight || undefined}
            defaultValue=""
            disabled={view !== "doc"}
            onMouseDown={(e) => {
              if (waitForHighlight) {
                e.preventDefault();
                return;
              }
              holdFormatSelection();
            }}
            onFocus={() => {
              if (!waitForHighlight) holdFormatSelection();
            }}
            onBlur={() => {
              holdHighlight.current = false;
              window.setTimeout(() => syncHighlight(), 0);
            }}
            onKeyDown={(e) => {
              if (waitForHighlight && (e.key === " " || e.key === "Enter" || e.key === "ArrowDown" || e.key === "ArrowUp")) {
                e.preventDefault();
              }
            }}
            onChange={(e) => {
              const v = e.target.value;
              if (v && !waitForHighlight) exec("formatBlock", v);
              e.target.value = "";
              holdHighlight.current = false;
            }}
          >
            <option value="" disabled>
              Style
            </option>
            <option value="<p>">Normal text</option>
            <option value="<h1>">Heading 1</option>
            <option value="<h2>">Heading 2</option>
            <option value="<h3>">Heading 3</option>
          </select>
        </label>
        <span className="sg-sep" aria-hidden="true" />
        {formatToolBtn("• List", "Bullet list", () => exec("insertUnorderedList"))}
        {formatToolBtn("1. List", "Numbered list", () => exec("insertOrderedList"))}
        <button type="button" className="sg-tool sg-tool-text" title="Decrease indent" aria-label="Decrease indent" disabled={view !== "doc"} onMouseDown={(e) => e.preventDefault()} onClick={() => indentParagraph(-1)}>Outdent</button>
        <button type="button" className="sg-tool sg-tool-text" title="Increase indent. Works for the paragraph of a selected block too, including Multiline." aria-label="Increase indent" disabled={view !== "doc"} onMouseDown={(e) => e.preventDefault()} onClick={() => indentParagraph(1)}>Indent</button>
        <span className="sg-sep" aria-hidden="true" />
        <span className="sg-pop-wrap">
          <button
            type="button"
            className="sg-tool sg-tool-text"
            aria-expanded={formatOpen}
            aria-label={waitForHighlight ? "Format. " + HIGHLIGHT_FIRST : "Format"}
            title={waitForHighlight ? HIGHLIGHT_FIRST : "Format"}
            aria-disabled={waitForHighlight || undefined}
            disabled={view !== "doc" || waitForHighlight}
            onMouseDown={(e) => {
              e.preventDefault();
              if (!waitForHighlight) holdFormatSelection();
            }}
            onClick={() => {
              if (waitForHighlight) return;
              holdFormatSelection();
              readSelectionFormat();
              setFormatOpen((v) => !v);
              setTableOpen(false);
              setInsertOpen(false);
              setCreateOpen(false);
            }}
          >
            Format
          </button>
          {formatOpen && (
            <span
              className="sg-pop sg-format-pop"
              role="group"
              aria-label="Text and paragraph formatting"
              onMouseDown={() => holdFormatSelection()}
            >
              <div className="sg-fmt-grid">
                <label title={waitForHighlight ? HIGHLIGHT_FIRST : "Font"}>
                  Font
                  <select
                    aria-label={waitForHighlight ? "Font. " + HIGHLIGHT_FIRST : "Font"}
                    aria-disabled={waitForHighlight || undefined}
                    disabled={waitForHighlight}
                    value={selFmt.font || "Liberation Sans"}
                    onMouseDown={() => holdFormatSelection()}
                    onFocus={() => holdFormatSelection()}
                    onChange={(e) => applyInlineStyle("font-family", e.target.value)}
                  >
                    {TOOLBAR_FONTS.map((f) => <option key={f.value} value={f.value}>{f.label}</option>)}
                  </select>
                </label>
                <label title={waitForHighlight ? HIGHLIGHT_FIRST : "Font size"}>
                  Size
                  <select
                    aria-label={waitForHighlight ? "Font size. " + HIGHLIGHT_FIRST : "Font size"}
                    aria-disabled={waitForHighlight || undefined}
                    disabled={waitForHighlight}
                    value={selFmt.size}
                    onMouseDown={() => holdFormatSelection()}
                    onFocus={() => holdFormatSelection()}
                    onChange={(e) => { if (e.target.value) applyInlineStyle("font-size", e.target.value); }}
                  >
                    <option value="">Default</option>
                    {TOOLBAR_SIZES.map((s) => <option key={s} value={s}>{s}</option>)}
                  </select>
                </label>
              </div>
              <div className="sg-fmt-group">
                <span className="sg-fmt-label">Text colour</span>
                <div className="sg-swatches" role="group" aria-label="Text colour">
                  {TOOLBAR_COLORS.map((c) => (
                    <button
                      key={c.value}
                      type="button"
                      className={"sg-swatch" + (selFmt.color === c.value ? " is-on" : "")}
                      style={{ background: c.value }}
                      title={waitForHighlight ? HIGHLIGHT_FIRST : c.label}
                      aria-label={waitForHighlight ? "Text colour " + c.label + ". " + HIGHLIGHT_FIRST : "Text colour " + c.label}
                      aria-pressed={selFmt.color === c.value}
                      aria-disabled={waitForHighlight || undefined}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => { if (!waitForHighlight) applyInlineStyle("color", c.value); }}
                    />
                  ))}
                </div>
              </div>
              <div className="sg-fmt-group">
                <span className="sg-fmt-label">Highlight</span>
                <div className="sg-swatches" role="group" aria-label="Text highlight">
                  <button
                    type="button"
                    className={"sg-swatch sg-swatch-none" + (!selFmt.bgColor ? " is-on" : "")}
                    title={waitForHighlight ? HIGHLIGHT_FIRST : "No highlight"}
                    aria-label={waitForHighlight ? "No highlight. " + HIGHLIGHT_FIRST : "No highlight"}
                    aria-pressed={!selFmt.bgColor}
                    aria-disabled={waitForHighlight || undefined}
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => { if (!waitForHighlight) applyInlineStyle("background-color", ""); }}
                  >
                    ×
                  </button>
                  {TOOLBAR_HIGHLIGHTS.map((c) => (
                    <button
                      key={c.value}
                      type="button"
                      className={"sg-swatch" + (selFmt.bgColor === c.value ? " is-on" : "")}
                      style={{ background: c.value }}
                      title={waitForHighlight ? HIGHLIGHT_FIRST : c.label}
                      aria-label={waitForHighlight ? "Highlight " + c.label + ". " + HIGHLIGHT_FIRST : "Highlight " + c.label}
                      aria-pressed={selFmt.bgColor === c.value}
                      aria-disabled={waitForHighlight || undefined}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => { if (!waitForHighlight) applyInlineStyle("background-color", c.value); }}
                    />
                  ))}
                </div>
              </div>
              <div className="sg-fmt-group">
                <span className="sg-fmt-label">Align and strike</span>
                <div className="sg-fmt-row">
                  <button type="button" className={"sg-tool" + (selFmt.strike ? " is-on" : "")} title={waitForHighlight ? HIGHLIGHT_FIRST : "Strikethrough"} aria-label={waitForHighlight ? "Strikethrough. " + HIGHLIGHT_FIRST : "Strikethrough"} aria-pressed={selFmt.strike} aria-disabled={waitForHighlight || undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { if (!waitForHighlight) exec("strikeThrough"); }}><s>S</s></button>
                  <button type="button" className={"sg-tool sg-tool-text" + (selFmt.align === "left" ? " is-on" : "")} title={waitForHighlight ? HIGHLIGHT_FIRST : "Align left"} aria-label={waitForHighlight ? "Align left. " + HIGHLIGHT_FIRST : "Align left"} aria-disabled={waitForHighlight || undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { if (!waitForHighlight) exec("justifyLeft"); }}>Left</button>
                  <button type="button" className={"sg-tool sg-tool-text" + (selFmt.align === "center" ? " is-on" : "")} title={waitForHighlight ? HIGHLIGHT_FIRST : "Align centre"} aria-label={waitForHighlight ? "Align centre. " + HIGHLIGHT_FIRST : "Align centre"} aria-disabled={waitForHighlight || undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { if (!waitForHighlight) exec("justifyCenter"); }}>Centre</button>
                  <button type="button" className={"sg-tool sg-tool-text" + (selFmt.align === "right" ? " is-on" : "")} title={waitForHighlight ? HIGHLIGHT_FIRST : "Align right"} aria-label={waitForHighlight ? "Align right. " + HIGHLIGHT_FIRST : "Align right"} aria-disabled={waitForHighlight || undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { if (!waitForHighlight) exec("justifyRight"); }}>Right</button>
                  <button type="button" className={"sg-tool sg-tool-text" + (selFmt.align === "justify" ? " is-on" : "")} title={waitForHighlight ? HIGHLIGHT_FIRST : "Justify"} aria-label={waitForHighlight ? "Justify. " + HIGHLIGHT_FIRST : "Justify"} aria-disabled={waitForHighlight || undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { if (!waitForHighlight) exec("justifyFull"); }}>Justify</button>
                </div>
              </div>
              <label title={waitForHighlight ? HIGHLIGHT_FIRST : "Line spacing"}>
                Line spacing
                <select
                  aria-label={waitForHighlight ? "Line spacing. " + HIGHLIGHT_FIRST : "Line spacing"}
                  aria-disabled={waitForHighlight || undefined}
                  disabled={waitForHighlight}
                  value={selFmt.lineHeight}
                  onMouseDown={() => holdFormatSelection()}
                  onFocus={() => holdFormatSelection()}
                  onChange={(e) => applyBlockLineHeight(e.target.value)}
                >
                  <option value="">Default</option>
                  {TOOLBAR_LINE_HEIGHTS.map((l) => <option key={l.value} value={l.value}>{l.label}</option>)}
                </select>
              </label>
              <div className="sg-fmt-actions">
                <button
                  type="button"
                  className="sg-tool sg-tool-text"
                  title={waitForHighlight ? HIGHLIGHT_FIRST : "Clear formatting"}
                  aria-label={waitForHighlight ? "Clear formatting. " + HIGHLIGHT_FIRST : "Clear formatting"}
                  aria-disabled={waitForHighlight || undefined}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => { if (!waitForHighlight) clearSelectionFormatting(); }}
                >
                  Clear formatting
                </button>
              </div>
            </span>
          )}
        </span>
        <button type="button" className={"sg-tool sg-tool-text" + (showAi && !insertCursorOk ? " is-insert-blocked" : "")} disabled={view !== "doc"} title={showAi && !insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { rememberSelection(); if (showAi) prepareInsertPoint(); fileRef.current?.click(); }}>
          Add file
        </button>
        <button type="button" className={"sg-tool sg-tool-text" + (!insertCursorOk ? " is-insert-blocked" : "")} disabled={view !== "doc" || !businessId} aria-disabled={!insertCursorOk || undefined} title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { if (!prepareInsertPoint()) return; picRef.current?.click(); }}>
          Add picture
        </button>
        <input ref={picRef} type="file" hidden accept="image/jpeg,image/png,image/gif" onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (file) void addPicture(file);
        }} />
        <input ref={fileRef} type="file" hidden accept=".docx,.pdf,.txt,.rtf,.odt,.html,.htm,.doc" onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (file) void importFileToEditor(file);
        }} />
        <span className="sg-sep" aria-hidden="true" />
        <span className="sg-pop-wrap">
          <button type="button" className={"sg-tool sg-tool-text" + (!insertCursorOk ? " is-insert-blocked" : "")} aria-expanded={tableOpen} disabled={view !== "doc"} aria-disabled={!insertCursorOk || undefined} title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { setTableOpen((v) => { const next = !v; if (next) { if (!prepareInsertPoint()) return false; } else hideInsertMark(); return next; }); setInsertOpen(false); setCreateOpen(false); }}>
            Table
          </button>
          {tableOpen && (
            <span className="sg-pop sg-table-pop" role="group" aria-label="Insert a table">
              <span className="sg-table-size" aria-live="polite">
                {(tableHover.cols || tableCols) + "x" + (tableHover.rows || tableRows) + " Table"}
              </span>
              <div
                ref={tableGridRef}
                className="sg-table-grid"
                role="grid"
                tabIndex={0}
                aria-label="Choose table size"
                onMouseDown={(e) => e.preventDefault()}
                onKeyDown={(e) => {
                  if (e.key === "ArrowRight") { e.preventDefault(); setTableHover((h) => ({ rows: h.rows || 1, cols: Math.min(8, (h.cols || 1) + 1) })); }
                  else if (e.key === "ArrowLeft") { e.preventDefault(); setTableHover((h) => ({ rows: h.rows || 1, cols: Math.max(1, (h.cols || 1) - 1) })); }
                  else if (e.key === "ArrowDown") { e.preventDefault(); setTableHover((h) => ({ rows: Math.min(8, (h.rows || 1) + 1), cols: h.cols || 1 })); }
                  else if (e.key === "ArrowUp") { e.preventDefault(); setTableHover((h) => ({ rows: Math.max(1, (h.rows || 1) - 1), cols: h.cols || 1 })); }
                  else if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    insertTable(tableHover.rows || 1, tableHover.cols || 1);
                  } else if (e.key === "Escape") {
                    e.preventDefault();
                    setTableOpen(false);
                    hideInsertMark();
                  }
                }}
              >
                {Array.from({ length: 8 }, (_, ri) => (
                  <div key={ri} className="sg-table-grid-row" role="row">
                    {Array.from({ length: 8 }, (_, ci) => {
                      const on = ri < (tableHover.rows || 0) && ci < (tableHover.cols || 0);
                      return (
                        <button
                          key={ci}
                          type="button"
                          role="gridcell"
                          tabIndex={-1}
                          className={"sg-table-cell" + (on ? " is-on" : "")}
                          aria-label={(ri + 1) + " rows, " + (ci + 1) + " columns"}
                          onMouseDown={(e) => e.preventDefault()}
                          onMouseEnter={() => setTableHover({ rows: ri + 1, cols: ci + 1 })}
                          onPointerEnter={() => setTableHover({ rows: ri + 1, cols: ci + 1 })}
                          onPointerDown={(e) => { e.preventDefault(); setTableHover({ rows: ri + 1, cols: ci + 1 }); }}
                          onPointerUp={(e) => { e.preventDefault(); insertTable(ri + 1, ci + 1); }}
                        />
                      );
                    })}
                  </div>
                ))}
              </div>
              <form
                className="sg-table-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  const rows = Math.min(20, Math.max(1, Math.round(tableRows) || 1));
                  const cols = Math.min(10, Math.max(1, Math.round(tableCols) || 1));
                  insertTable(rows, cols);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    e.preventDefault();
                    e.stopPropagation();
                    setTableOpen(false);
                    hideInsertMark();
                  }
                }}
              >
                <label>Rows
                  <input type="number" min={1} max={20} value={tableRows} onChange={(e) => setTableRows(Number(e.target.value))} />
                </label>
                <label>Columns
                  <input type="number" min={1} max={10} value={tableCols} onChange={(e) => setTableCols(Number(e.target.value))} />
                </label>
                <button type="submit" className="sg-tool sg-tool-text sg-save">Insert</button>
              </form>
            </span>
          )}
        </span>
        <span className="sg-pop-wrap">
          <button
            type="button"
            className={"sg-tool sg-tool-text sg-tool-insert" + (!insertCursorOk ? " is-insert-blocked" : "") + (insertOpen ? " is-on" : "")}
            aria-expanded={insertOpen}
            aria-controls="sg-insert-panel"
            aria-disabled={!insertCursorOk || undefined}
            title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : undefined}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              rememberSelection();
              setTableOpen(false);
              setFormatOpen(false);
              setInsertOpen((open) => {
                const next = !open;
                if (!next) {
                  setCreateOpen(false);
                  setCreateError("");
                  hideInsertMark();
                  return false;
                }
                if (!prepareInsertPoint()) return false;
                const chosen = pickedChipRef.current ? fieldsRef.current.find((f) => f.id === fieldIdOfChip(pickedChipRef.current!)) : undefined;
                setInsertParty(chosen ? (partyClientIndex(chosen.party) === 0 ? "company" : clientPartyValue(partyClientIndex(chosen.party))) : "client");
                setInsertShowAll(false);
                window.dispatchEvent(new Event("sg-editor-open-insert"));
                if (fields.length === 0 && onAddField) {
                  setNewBlockType("short");
                  setNewBlockParty("client");
                  setNewBlockName("");
                  setCreateError("");
                  setCreateOpen(true);
                } else {
                  setCreateOpen(false);
                }
                return true;
              });
            }}
          >
            Insert block
          </button>
        </span>
        <span className="sg-grow" />
        {!expanded && (
          <span className="sg-view-actions">
          <span className={"sg-publish-status " + (publishedLock ? "is-published-status" : "is-draft-status")}>
            {publishedLock ? "Published" : "Not published"}
          </span>
          <span className="sg-fill-wrap">
          <button
            ref={windowBtnRef}
            type="button"
            className={"sg-tool sg-tool-text sg-edit-entry" + (fillTip ? " sg-fill-highlight" : "")}
            aria-describedby={fillTip ? "sg-fill-tip" : undefined}
            onClick={() => {
              if (fillTip) {
                setFillTip(false);
                try {
                  localStorage.setItem(FILL_TIP_KEY, "1");
                } catch {
                  // Ignore blocked storage.
                }
              }
              setExpanded("window");
            }}
          >
            Fill the window
          </button>
          {fillTip && !readOnlyDoc && (
            <Hint as="span" fixed="editor-templateeditor-cc37a45" onDismiss={() => setFillTip(false)} className="sg-fill-tip" id="sg-fill-tip">
              <img src="/ask/helper-avatar.png" alt="" width={40} height={40} />
              <span>For easier editing, press Fill the window. The toolbar stays at the top and the pages are listed on the left.</span>
            </Hint>
          )}
          </span>
        {canFull && (
          <button ref={screenBtnRef} type="button" className="sg-tool sg-tool-text sg-edit-entry" onClick={enterScreen}>
            Full screen
          </button>
        )}
          </span>
        )}
        {expanded && (
          <span className="sg-bar-actions">
            <button type="button" className="sg-tool sg-tool-text sg-exit" onClick={exitExpanded}>
              {mode === "screen" ? "Exit full screen" : "Exit full window"}
            </button>
            {!publishedLock && (
              <button type="button" className={"sg-tool sg-tool-text sg-save" + (unsaved ? " is-unsaved" : " is-saved")} disabled={saving || !unsaved} aria-busy={busyAction === "save"} onClick={onSave}>
                {busyAction === "save" ? "Saving…" : "Save template"}
              </button>
            )}
            {!publishedLock && onPublish && (
              <button type="button" className="sg-tool sg-tool-text sg-publish" disabled={saving} aria-busy={busyAction === "publish"} onClick={onPublish}>
                {busyAction === "publish" ? "Publishing…" : "Publish"}
              </button>
            )}
          </span>
        )}
      </div>
      {note && <Hint as="p" persistent={notePersistent} className="sg-note">{note}</Hint>}
      {publishProblems.length > 0 && (
        <div className="sg-code-warning sg-publish-problems" role="alert" id="tpl-publish-problems">
          {onDismissPublishProblems && (
            <button type="button" className="sg-publish-problems-close" aria-label="Close" title="Close" onClick={onDismissPublishProblems}>
              <span aria-hidden="true">×</span>
            </button>
          )}
          <p><strong>This template is not ready to publish.</strong></p>
          {publishProblems.map((p) => (
            <p key={p}>{p}</p>
          ))}
        </div>
      )}
      <Hint as="p" fixed="editor-templateeditor-22a9132" className="sg-phone-note">
        Editing a template is easier on a computer or tablet. We suggest not using a phone for this. You can still edit here if you need to.
      </Hint>
      {readOnlyDoc && !publishedLock && (
        <Hint as="p" fixed="editor-templateeditor-8e3ba94" className="sg-start-edit">
          <img src="/ask/helper-avatar.png" alt="" width={36} height={36} />
          <span>To edit this template, use Fill the window or Full screen.</span>
        </Hint>
      )}
      {!(publishedLock && view === "doc") && (view !== "doc" || !readOnlyDoc || expanded) && <Hint as="p" fixed="editor-toolbar-help" className="sg-hint">
        {view === "doc"
          ? (readOnlyDoc ? "" : "Click a page and type. Highlight text before using formatting.")
          : "You are editing the HTML code. Choose Document to go back to the page view."}
        {expanded ? " Press Esc or the exit button to go back." : ""}
      </Hint>}
      {picLimitMsg && businessId && (
        <div style={{ marginBottom: 8 }}>
          <LimitPrompt businessId={businessId} limit="pictures" message={picLimitMsg} />
        </div>
      )}
      {pickedPic && (
        <div className="sg-pic-tools" role="group" aria-label="Picture size and alignment">
          <button type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => changePickedPic("smaller")}>Smaller</button>
          <button type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => changePickedPic("larger")}>Larger</button>
          <button type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => changePickedPic("left")}>Left</button>
          <button type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => changePickedPic("center")}>Centre</button>
          <button type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => changePickedPic("right")}>Right</button>
        </div>
      )}
      {codeWarnings.length > 0 && (
        <div className="sg-code-warning" role="status">
          {codeWarnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
        </div>
      )}

      <div
        ref={stageRef}
        className={"sg-stage" + (showAi ? " has-ai" : "") + (expanded ? " is-expanded" : "") + (editorSplitOn ? " has-split" : "")}
        style={editorSplitOn ? editorSplitStyle(editorSplit.width) : undefined}
      >
      <div className={"sg-work" + (expanded ? " is-expanded" : "")} hidden={view !== "doc"}>
      {expanded && (
        <nav className={"sg-pages" + (pagesOpen ? "" : " is-closed")} aria-label="Pages">
          <button
            type="button"
            className="sg-pages-toggle"
            aria-expanded={pagesOpen}
            onClick={() => setPagesOpen((v) => !v)}
          >
            {pagesOpen ? "Pages" : "Pages " + currentPage + "/" + pageCount}
          </button>
          {pagesOpen && (
            <ol className="sg-pages-list">
              {pageTops.map((_, i) => (
                <li key={i}>
                  <button
                    type="button"
                    className={"sg-page-thumb" + (currentPage === i + 1 ? " is-current" : "")}
                    aria-current={currentPage === i + 1 ? "page" : undefined}
                    aria-label={"Go to page " + (i + 1)}
                    onClick={() => {
                      const scroller = scrollRef.current;
                      const sheet = sheetRefs.current[i];
                      if (!scroller || !sheet) return;
                      const top = sheet.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop;
                      scroller.scrollTo({ top: Math.max(0, top - 8), behavior: "smooth" });
                      setCurrentPage(i + 1);
                    }}
                  >
                    <span
                      className="sg-page-thumb-sheet"
                      aria-hidden="true"
                      ref={(el) => {
                        thumbRefs.current[i] = el;
                      }}
                    />
                    <span className="sg-page-thumb-num">{i + 1}</span>
                  </button>
                </li>
              ))}
            </ol>
          )}
        </nav>
      )}
      {initialsAsk && (
        <div className="sg-footer-ask" role="dialog" aria-labelledby="sg-initials-ask-title">
          <p id="sg-initials-ask-title">Put initials on every page?</p>
          <div className="sg-row">
            <button
              type="button"
              className="sg-tool sg-tool-text"
              onClick={() => {
                onRequireInitialsEveryPage?.(true);
                if (initialsAsk.created) dropCreatedField(initialsAsk.created);
                setInitialsAsk(null);
              }}
            >
              Yes
            </button>
            <button type="button" className="sg-tool sg-tool-text" onClick={() => insertFieldNow(initialsAsk.field, initialsAsk.created)}>
              No
            </button>
          </div>
        </div>
      )}
      <div className="sg-scroll" ref={scrollRef}>
        <div className="sg-desk-scale" style={{ transform: deskScale === 1 ? undefined : "scale(" + deskScale + ")", height: deskScale === 1 ? undefined : deskHeightPx(pageCount, pageMetrics().pageH, pageMetrics().gap) * deskScale }}>
        <article
          className={"sg-page sg-desk sg-doc" + (aiPoint ? " is-ai-point" : "")}
          aria-label="A4 document template editor"
          ref={pageRef}
        >
          {Array.from({ length: pageCount }, (_, i) => (
            <section
              key={i}
              className="sg-sheet"
              ref={(el) => {
                sheetRefs.current[i] = el;
              }}
              style={{ top: i * (pageMetrics().pageH + pageMetrics().gap) }}
              aria-label={"Page " + (i + 1) + " of " + pageCount}
              onClick={(e) => {
                const chip = chipFromTarget(e.target);
                if (!chip || !chip.hasAttribute("data-sg-lift")) return;
                e.preventDefault();
                if (chip.getAttribute("data-sg-dragged") === "1") {
                  chip.removeAttribute("data-sg-dragged");
                  selectChip(chip, false);
                  return;
                }
                selectChip(chip, true);
              }}
            >
              <span className="sg-margin-mark sg-margin-tl" aria-hidden="true" />
              <span className="sg-margin-mark sg-margin-tr" aria-hidden="true" />
              <span className="sg-margin-mark sg-margin-bl" aria-hidden="true" />
              <span className="sg-margin-mark sg-margin-br" aria-hidden="true" />
              <div className="sg-band sg-band-header">
                <div className="sg-part-tag" contentEditable={false} aria-hidden="true">Header</div>
                <div
                  ref={i === 0 ? (el) => { partRefs.current.headerHtml = el; } : undefined}
                  className="sg-editable sp-prose-like"
                  contentEditable={!readOnlyDoc}
                  suppressContentEditableWarning
                  role="textbox"
                  aria-multiline="true"
                  aria-label={"Header of the document, page " + (i + 1)}
                  data-placeholder="Optional. Click here to type."
                  data-sg-part="headerHtml"
                  spellCheck
                  onFocus={(e) => {
                    holdHighlight.current = false;
                    setActive("headerHtml");
                    const chip = chipFromTarget(e.target);
                    if (chip) selectChip(chip, false);
                  }}
                  onMouseDown={(e) => {
                    if (chipFromTarget(e.target)) e.preventDefault();
                  }}
                  onMouseUp={() => {
                    holdHighlight.current = false;
                    syncHighlight();
                  }}
                  onKeyUp={() => syncHighlight()}
                  onClick={(e) => {
                    const chip = chipFromTarget(e.target);
                    if (chip) {
                      e.preventDefault();
                      if (chip.classList.contains("sg-chip-placed") && chip.getAttribute("data-sg-dragged") === "1") {
                        chip.removeAttribute("data-sg-dragged");
                        selectChip(chip, false);
                        return;
                      }
                      selectChip(chip, true);
                      return;
                    }
                    const t = e.target as HTMLElement;
                    setPickedPic(t && t.tagName === "IMG" ? (t as HTMLImageElement) : null);
                    if (pickedChipRef.current) clearPickedChip();
                  }}
                  onInput={(e) => markEdited("headerHtml", e.currentTarget)}
                  onPaste={onPaste("headerHtml")}
                  onKeyDown={(e) => {
                    const chip = chipFromTarget(e.target);
                    if (chip && (e.key === "Enter" || e.key === " ")) {
                      e.preventDefault();
                      selectChip(chip, true, true);
                      return;
                    }
                    if (chip && e.key === "Escape") {
                      e.preventDefault();
                      clearPickedChip();
                      return;
                    }
                    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
                      e.preventDefault();
                      emitFromDoc();
                      onSave();
                    }
                    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
                      if (tryUndoInsert()) {
                        e.preventDefault();
                        return;
                      }
                      requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                    }
                    if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === "y" || (e.key.toLowerCase() === "z" && e.shiftKey))) {
                      if (tryRedoInsert()) {
                        e.preventDefault();
                        return;
                      }
                      requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                    }
                  }}
                />
              </div>
              <div className="sg-band sg-band-footer">
                <div className="sg-part-tag" contentEditable={false} aria-hidden="true">Footer</div>
                <div
                  ref={i === 0 ? (el) => { partRefs.current.footerHtml = el; } : undefined}
                  className="sg-editable sp-prose-like"
                  contentEditable={!readOnlyDoc}
                  suppressContentEditableWarning
                  role="textbox"
                  aria-multiline="true"
                  aria-label={"Footer of the document, page " + (i + 1)}
                  data-placeholder="Optional. Click here to type."
                  data-sg-part="footerHtml"
                  spellCheck
                  onFocus={(e) => {
                    holdHighlight.current = false;
                    setActive("footerHtml");
                    const chip = chipFromTarget(e.target);
                    if (chip) selectChip(chip, false);
                  }}
                  onMouseDown={(e) => {
                    if (chipFromTarget(e.target)) e.preventDefault();
                  }}
                  onMouseUp={() => {
                    holdHighlight.current = false;
                    syncHighlight();
                  }}
                  onKeyUp={() => syncHighlight()}
                  onClick={(e) => {
                    const chip = chipFromTarget(e.target);
                    if (chip) {
                      e.preventDefault();
                      if (chip.getAttribute("data-sg-dragged") === "1") {
                        chip.removeAttribute("data-sg-dragged");
                        selectChip(chip, false);
                        return;
                      }
                      selectChip(chip, true);
                      return;
                    }
                    const t = e.target as HTMLElement;
                    setPickedPic(t && t.tagName === "IMG" ? (t as HTMLImageElement) : null);
                    if (pickedChipRef.current) clearPickedChip();
                  }}
                  onInput={(e) => markEdited("footerHtml", e.currentTarget)}
                  onPaste={onPaste("footerHtml")}
                  onKeyDown={(e) => {
                    const chip = chipFromTarget(e.target);
                    if (chip && (e.key === "Enter" || e.key === " ")) {
                      e.preventDefault();
                      selectChip(chip, true, true);
                      return;
                    }
                    if (chip && e.key === "Escape") {
                      e.preventDefault();
                      clearPickedChip();
                      return;
                    }
                    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
                      e.preventDefault();
                      emitFromDoc();
                      onSave();
                    }
                    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
                      if (tryUndoInsert()) {
                        e.preventDefault();
                        return;
                      }
                      requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                    }
                    if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === "y" || (e.key.toLowerCase() === "z" && e.shiftKey))) {
                      if (tryRedoInsert()) {
                        e.preventDefault();
                        return;
                      }
                      requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                    }
                  }}
                />
                <div className="sg-page-num" contentEditable={false} aria-hidden="true">
                  {bandPlain("footerHtml") ? "Page " + (i + 1) + " of " + pageCount : footerPageLabel("", i + 1, pageCount)}
                </div>
              </div>
            </section>
          ))}
          <section className="sg-part sg-part-body sg-body-layer">
            <div
              ref={(el) => {
                partRefs.current.bodyHtml = el;
              }}
              className="sg-editable sp-prose-like"
              contentEditable={!readOnlyDoc}
              suppressContentEditableWarning
              role="textbox"
              aria-multiline="true"
              aria-label="Document of the document"
              data-placeholder="Click here and start typing your document."
              data-sg-part="bodyHtml"
              spellCheck
              onFocus={(e) => {
                holdHighlight.current = false;
                setActive("bodyHtml");
                const chip = chipFromTarget(e.target);
                if (chip) selectChip(chip, false);
              }}
              onMouseDown={(e) => {
                if (chipFromTarget(e.target)) e.preventDefault();
              }}
              onMouseUp={() => {
                holdHighlight.current = false;
                syncHighlight();
              }}
              onKeyUp={() => syncHighlight()}
              onClick={(e) => {
                const chip = chipFromTarget(e.target);
                if (chip) {
                  e.preventDefault();
                  if (chip.getAttribute("data-sg-dragged") === "1") {
                    chip.removeAttribute("data-sg-dragged");
                    selectChip(chip, false);
                    return;
                  }
                  selectChip(chip, true);
                  return;
                }
                const t = e.target as HTMLElement;
                setPickedPic(t && t.tagName === "IMG" ? (t as HTMLImageElement) : null);
                if (pickedChipRef.current) clearPickedChip();
              }}
              onInput={() => markEdited("bodyHtml")}
              onPaste={onPaste("bodyHtml")}
              onDragOver={(e) => {
                if (e.dataTransfer.types.includes("Files")) {
                  e.preventDefault();
                  setFileDropPart("bodyHtml");
                }
              }}
              onDragLeave={() => {
                if (fileDropPart === "bodyHtml") setFileDropPart(null);
              }}
              onDrop={(e) => {
                e.preventDefault();
                setFileDropPart(null);
                if (readOnlyDoc) return;
                const droppedFile = e.dataTransfer.files?.[0];
                if (droppedFile && businessId) {
                  void importFileToEditor(droppedFile);
                  return;
                }
                const text = e.dataTransfer.getData("text/plain");
                if (text) {
                  document.execCommand("insertText", false, text);
                  markEdited("bodyHtml");
                }
              }}
              onKeyDown={(e) => {
                const chip = chipFromTarget(e.target);
                if (chip && (e.key === "Enter" || e.key === " ")) {
                  e.preventDefault();
                  selectChip(chip, true, true);
                  return;
                }
                if (chip && e.key === "Escape") {
                  e.preventDefault();
                  clearPickedChip();
                  return;
                }
                if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
                  e.preventDefault();
                  emitFromDoc();
                  onSave();
                }
                if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
                  if (tryUndoInsert()) {
                    e.preventDefault();
                    return;
                  }
                  requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                }
                if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === "y" || (e.key.toLowerCase() === "z" && e.shiftKey))) {
                  if (tryRedoInsert()) {
                    e.preventDefault();
                    return;
                  }
                  requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                }
              }}
            />
          </section>
        </article>
        </div>
      </div>
      </div>

      <div className="sg-scroll sg-html" hidden={view !== "html"}>
        {PARTS.map((p) => (
          <div key={p.key} className="sg-html-field">
            <label className="sg-html-label" htmlFor={"tpl-" + p.key}>
              {p.key === "headerHtml" ? "Header HTML (optional)" : p.key === "bodyHtml" ? "Document body HTML" : "Footer HTML"}
            </label>
            <textarea
              id={"tpl-" + p.key}
              ref={(el) => {
                htmlRefs.current[p.key] = el;
              }}
              className="sg-html-area"
              readOnly={readOnlyDoc}
              rows={p.key === "bodyHtml" ? 18 : 3}
              value={value[p.key]}
              spellCheck={false}
              onFocus={() => setActive(p.key)}
              onChange={(e) => {
                const next = { ...valueRef.current, [p.key]: e.target.value };
                lastEmitted.current = next;
                onChange(next);
              }}
              onKeyDown={(e) => {
                if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
                  if (tryUndoInsert()) {
                    e.preventDefault();
                    return;
                  }
                  requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                }
                if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === "y" || (e.key.toLowerCase() === "z" && e.shiftKey))) {
                  if (tryRedoInsert()) {
                    e.preventDefault();
                    return;
                  }
                  requestAnimationFrame(() => syncCreatedFieldsAfterHistory());
                }
              }}
            />
          </div>
        ))}
      </div>
      {settingsHost && pickedChip && onPatchField && (() => {
        const id = fieldIdOfChip(pickedChip);
        const f = fields.find((x) => x.id === id);
        if (!f) return null;
        const field: Field = {
          id: f.id,
          type: f.type,
          label: f.label,
          party: f.party,
          maxLength: f.maxLength ?? 80,
          safeForAutoSign: Boolean(f.safeForAutoSign),
          phoneFormat: f.phoneFormat,
          options: f.options,
          autoFillSigningDate: Boolean(f.autoFillSigningDate),
        };
        return createPortal(
          <div className="sg-block-settings" role="region" aria-label="Selected block settings">
            <div className="sg-block-settings-head">
              <p className="sg-block-settings-title">{f.label || fieldTypeLabel(f.type) || f.id}</p>
              <button type="button" className="sg-block-settings-close" aria-label="Close" title="Close" onClick={() => clearPickedChip()}>×</button>
            </div>
            <FieldBlockSettings
              plain
              readOnly={readOnlyDoc}
              publishedLock={publishedLock}
              field={field}
              clientCount={clientCount}
              clientRoles={clientRoles}
              idPrefix="sg-selected-block"
              onChange={(next) => onPatchField(id, next)}
              onRemove={onRemoveField && !readOnlyDoc ? () => askRemoveBlock(id) : undefined}
            />
          </div>,
          settingsHost,
        );
      })()}
      {editorSplitOn && (
        <EditorSplit
          width={editorSplit.width}
          min={editorSplit.min}
          max={editorSplit.max}
          onPointerDrag={editorSplit.setFromPointer}
          onNudge={editorSplit.nudge}
          onSet={editorSplit.setTo}
          onReset={editorSplit.reset}
        />
      )}
      <div className={"sg-side" + (insertOpen && !readOnlyDoc ? " has-insert" : "") + (pickedChip && onPatchField && !settingsHost ? " has-block" : "") + (showAi && businessId ? " has-ai" : "")} hidden={!(insertOpen && !readOnlyDoc) && !(pickedChip && onPatchField && !settingsHost) && !(showAi && businessId) && !(expanded && !phoneUi && !pickedChip)}>
      {insertOpen && !readOnlyDoc && (
        <div id="sg-insert-panel" className={"sg-insert-panel sg-pop-fields" + (createOpen ? " sg-pop-create" : "")} role="region" aria-label="Insert an input, signature or initials block">
          <div className="sg-block-settings-head">
            <p className="sg-block-settings-title">Insert block</p>
            <button type="button" className="sg-block-settings-close" aria-label="Close" title="Close"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                closeInsertMenu();
                hideInsertMark();
                rootRef.current?.querySelector<HTMLButtonElement>(".sg-tool-insert")?.focus({ preventScroll: true });
              }}>×</button>
          </div>
          <div className="sg-insert-body">
              {createOpen && onAddField ? (
                <form
                  className="sg-create-block"
                  aria-label="Create a new block"
                  onSubmit={(e) => {
                    e.preventDefault();
                    confirmCreateBlock();
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Escape") {
                      e.preventDefault();
                      e.stopPropagation();
                      closeInsertMenu();
                    }
                  }}
                >
                  <p className="sg-pop-empty">Pick the type and who fills it in, then give it a name. Enter adds it at the cursor. Escape cancels.</p>
                  <label className="sg-create-label">
                    Block type
                    <select
                      aria-label="Block type"
                      value={newBlockType}
                      onChange={(e) => {
                        const t = e.target.value;
                        setNewBlockType(t);
                        setNewBlockDraft({
                          id: "draft",
                          type: t,
                          label: "",
                          party: newBlockParty,
                          maxLength: 80,
                          safeForAutoSign: t !== "multiline",
                          ...(t === "phone" ? { phoneFormat: "international" as const } : {}),
                          ...(t === "dropdown" || t === "radio" ? { options: ["Yes", "No"] } : {}),
                        });
                      }}
                    >
                      <optgroup label="Signing">
                        {SIGNING_FIELD_TYPES.map(([id, label]) => (
                          <option key={id} value={id}>{label}</option>
                        ))}
                      </optgroup>
                      <optgroup label="Input blocks">
                        {INPUT_FIELD_TYPES.map(([id, label]) => (
                          <option key={id} value={id}>{label}</option>
                        ))}
                      </optgroup>
                    </select>
                  </label>
                  <label className="sg-create-label">
                    Who fills this in?
                    <select
                      aria-label="Who fills this in?"
                      value={newBlockParty}
                      onChange={(e) => setNewBlockParty(e.target.value)}
                    >
                      {Array.from({ length: Math.max(1, clientCount) }, (_, idx) => idx + 1).map((n) => (
                        <option key={n} value={clientPartyValue(n)}>
                          {partyBadgeText(clientPartyValue(n), clientRoles, clientCount)}
                        </option>
                      ))}
                      <option value="company">{partyBadgeText("company", clientRoles, clientCount)}</option>
                    </select>
                  </label>
                  <label className="sg-create-label">
                    Name
                    <input
                      ref={newBlockNameRef}
                      aria-label="Name"
                      value={newBlockName}
                      placeholder={fieldTypeLabel(newBlockType)}
                      autoComplete="off"
                      autoFocus
                      onChange={(e) => {
                        setNewBlockName(e.target.value);
                        if (createError) setCreateError("");
                      }}
                    />
                  </label>
                  {newBlockDraft && newBlockType !== "signature" && newBlockType !== "initials" && (
                    <div className="sg-create-options">
                      <FieldTypeOptions
                        field={newBlockDraft}
                        idPrefix="sg-new-block"
                        onChange={(next) => setNewBlockDraft(next)}
                      />
                      {newBlockType !== "dropdown" && newBlockType !== "radio" && (
                        <label className="sg-create-label">
                          Max length
                          <input
                            type="number"
                            min={0}
                            aria-label="Max length"
                            placeholder="No limit"
                            value={newBlockDraft.maxLength ? newBlockDraft.maxLength : ""}
                            onChange={(e) => setNewBlockDraft({ ...newBlockDraft, maxLength: e.target.value === "" ? 0 : Number(e.target.value) })}
                          />
                        </label>
                      )}
                      {newBlockType === "phone" && (
                        <label className="sg-create-label">
                          Phone format in the agreement
                          <select
                            aria-label="Phone format in the agreement"
                            value={newBlockDraft.phoneFormat || ""}
                            onChange={(e) => setNewBlockDraft({ ...newBlockDraft, phoneFormat: e.target.value as "" | "international" | "local" })}
                          >
                            <option value="">As entered</option>
                            <option value="international">International (+27 82 111 2222)</option>
                            <option value="local">Local (082 111 2222)</option>
                          </select>
                        </label>
                      )}
                      <label className="sg-create-check">
                        <input
                          type="checkbox"
                          checked={newBlockDraft.safeForAutoSign}
                          onChange={(e) => setNewBlockDraft({ ...newBlockDraft, safeForAutoSign: e.target.checked })}
                        />
                        Safe for Auto-Sign
                      </label>
                    </div>
                  )}
                  {createError && <p className="sg-create-error" role="alert">{createError}</p>}
                  <button type="submit" className="sg-tool sg-tool-text sg-create-submit">
                    Add block
                  </button>
                </form>
              ) : (
                <div className="sg-insert-list" data-sg-party={partyTone(insertParty)}>
                  <label className="sg-insert-party">
                    <span className="sg-insert-avatar" aria-hidden="true">{insertParty === "company" ? "B" : String(partyClientIndex(insertParty))}</span>
                    <span className="sg-insert-party-text">
                      <span className="sg-insert-party-name">{partyBadgeText(insertParty, clientRoles, clientCount)}</span>
                      <span className="sg-insert-party-sub">{insertParty === "company" ? "Filled in by the business" : "Filled in by the client"}</span>
                    </span>
                    <select aria-label="Who signs or fills in" value={insertParty} onChange={(e) => setInsertParty(e.target.value)}>
                      <option value="company">Business</option>
                      {Array.from({ length: Math.max(1, clientCount) }, (_, idx) => idx + 1).map((n) => (
                        <option key={n} value={clientPartyValue(n)}>{partyBadgeText(clientPartyValue(n), clientRoles, clientCount)}</option>
                      ))}
                    </select>
                  </label>
                  <Hint as="p" fixed="editor-templateeditor-9ffc142" className="sg-insert-hint">{insertCursorOk ? "Choose a block to add it at the orange marker." : "Click in the document where you want to insert. The cursor has to be visible."}</Hint>
<button type="button" className={"sg-insert-card" + (!insertCursorOk ? " is-insert-blocked" : "")}
  aria-disabled={!insertCursorOk || undefined}
  title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : "Click to insert at the cursor, or drag into the document."}
  draggable={insertCursorOk}
  onDragStart={(e) => startInsertDrag(e, () => insertCommonBlock("signature"))}
  onDragEnd={endInsertDrag}
  onClick={() => insertCommonBlock("signature")}>
  <svg className="sg-insert-card-icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M4 17c3-1 4-8 6-8s-1 8 1 8 2-3 3-3 1 2 2 2"/><path d="M3 20h18"/></svg>
  <span>Signature</span>
  <svg className="sg-insert-grip" width="12" height="18" viewBox="0 0 12 18" fill="currentColor" aria-hidden="true"><circle cx="4" cy="4" r="1.2"/><circle cx="8" cy="4" r="1.2"/><circle cx="4" cy="9" r="1.2"/><circle cx="8" cy="9" r="1.2"/><circle cx="4" cy="14" r="1.2"/><circle cx="8" cy="14" r="1.2"/></svg>
</button>
<button type="button" className={"sg-insert-card" + (!insertCursorOk ? " is-insert-blocked" : "")}
  aria-disabled={!insertCursorOk || undefined}
  title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : "Click to insert at the cursor, or drag into the document."}
  draggable={insertCursorOk}
  onDragStart={(e) => startInsertDrag(e, () => insertCommonBlock("initials"))}
  onDragEnd={endInsertDrag}
  onClick={() => insertCommonBlock("initials")}>
  <svg className="sg-insert-card-icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M5 6v12M5 6h2M5 18h2M11 18l4-12 4 12M12.5 14h5"/></svg>
  <span>Initials</span>
  <svg className="sg-insert-grip" width="12" height="18" viewBox="0 0 12 18" fill="currentColor" aria-hidden="true"><circle cx="4" cy="4" r="1.2"/><circle cx="8" cy="4" r="1.2"/><circle cx="4" cy="9" r="1.2"/><circle cx="8" cy="9" r="1.2"/><circle cx="4" cy="14" r="1.2"/><circle cx="8" cy="14" r="1.2"/></svg>
</button>
<button type="button" className={"sg-insert-card" + (!insertCursorOk ? " is-insert-blocked" : "")}
  aria-disabled={!insertCursorOk || undefined}
  title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : "Click to insert at the cursor, or drag into the document."}
  draggable={insertCursorOk}
  onDragStart={(e) => startInsertDrag(e, () => insertCommonBlock("short"))}
  onDragEnd={endInsertDrag}
  onClick={() => insertCommonBlock("short")}>
  <svg className="sg-insert-card-icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M7 9h6M10 9v6M15 15h2"/></svg>
  <span>Text field</span>
  <svg className="sg-insert-grip" width="12" height="18" viewBox="0 0 12 18" fill="currentColor" aria-hidden="true"><circle cx="4" cy="4" r="1.2"/><circle cx="8" cy="4" r="1.2"/><circle cx="4" cy="9" r="1.2"/><circle cx="8" cy="9" r="1.2"/><circle cx="4" cy="14" r="1.2"/><circle cx="8" cy="14" r="1.2"/></svg>
</button>
<button type="button" className={"sg-insert-card" + (!insertCursorOk ? " is-insert-blocked" : "")}
  aria-disabled={!insertCursorOk || undefined}
  title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : "Click to insert at the cursor, or drag into the document."}
  draggable={insertCursorOk}
  onDragStart={(e) => startInsertDrag(e, () => insertCommonBlock("date"))}
  onDragEnd={endInsertDrag}
  onClick={() => insertCommonBlock("date")}>
  <svg className="sg-insert-card-icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><rect x="3" y="5" width="18" height="16" rx="2"/><path d="M16 3v4M8 3v4M3 10h18"/></svg>
  <span>Date</span>
  <svg className="sg-insert-grip" width="12" height="18" viewBox="0 0 12 18" fill="currentColor" aria-hidden="true"><circle cx="4" cy="4" r="1.2"/><circle cx="8" cy="4" r="1.2"/><circle cx="4" cy="9" r="1.2"/><circle cx="8" cy="9" r="1.2"/><circle cx="4" cy="14" r="1.2"/><circle cx="8" cy="14" r="1.2"/></svg>
</button>
                  <button type="button" className="sg-insert-show-all" aria-expanded={insertShowAll} aria-controls="sg-insert-all"
                    onMouseDown={(e) => e.preventDefault()} onClick={() => setInsertShowAll((v) => !v)}>
                    <span aria-hidden="true">{insertShowAll ? "⌃" : "⌄"}</span>
                    {insertShowAll ? "Show less" : "Show all"}
                  </button>
                  {insertShowAll && (
                    <div id="sg-insert-all" className="sg-insert-all">
                  {onAddField && (
                    <button type="button" className="sg-tool sg-tool-text sg-create-start" onClick={openCreateBlock}>
                      Create a new block
                    </button>
                  )}
                  <button type="button" className={"sg-tool sg-tool-text" + (!insertCursorOk ? " is-insert-blocked" : "")} title={!insertCursorOk ? "Click in the document where you want to insert. The cursor has to be visible." : "Page break"} aria-label="Page break" aria-disabled={!insertCursorOk || undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => { setInsertOpen(false); insertPageBreak(); }}>
                    Page break
                  </button>
                  {fields.length === 0 && <span className="sg-pop-empty">This template has no blocks yet. Create one here.</span>}
                  {(missingInitials.length > 0 || fields.some((f) => isMarkType(f.type) || f.type === "signername" || f.type === "signertitle")) && <span className="sg-pop-group">Signing</span>}
                  {fields.filter((f) => isMarkType(f.type) || f.type === "signername" || f.type === "signertitle").map((f) => (
                    <button key={f.id} type="button" className="sg-tool sg-tool-text sg-pop-field" title={(f.label || f.type) + " (" + f.id + ")"} draggable={insertCursorOk} onDragStart={(e) => startInsertDrag(e, () => insertField(f))} onDragEnd={endInsertDrag} onClick={() => insertField(f)}>
                      <span className={"sg-chip sg-chip-sample sg-chip-mark" + (f.type === "initials" ? " sg-chip-initials" : " sg-chip-signature")} data-sg-party={partyTone(f.party)} data-sg-type={f.type}>
                        <span className="sg-chip-label">{f.label || f.type}</span>
                        <span className="sg-chip-party">{f.partyLabel || partyBadgeText(f.party, clientRoles, clientCount)}</span>
                      </span>
                      <span className="sg-pop-id" title={f.id}>{f.id}</span>
                    </button>
                  ))}
                  {missingInitials.map((item) => (
                    <button key={"new-initials-" + item.party} type="button" className="sg-tool sg-tool-text sg-pop-field" onMouseDown={(e) => e.preventDefault()} onClick={() => createInitials(item.party, item.label)}>
                      <span className="sg-chip sg-chip-sample sg-chip-mark sg-chip-initials" data-sg-party={partyTone(item.party)} data-sg-type="initials">
                        <span className="sg-chip-label">{item.label}</span>
                        <span className="sg-chip-party">{editorPartyTypeTag(partyBadgeText(item.party, clientRoles, clientCount), "initials")}</span>
                      </span>
                      <span className="sg-pop-id">New</span>
                    </button>
                  ))}
                  {fields.some((f) => !isMarkType(f.type) && f.type !== "signername" && f.type !== "signertitle") && <span className="sg-pop-group">Input blocks</span>}
                  {fields.filter((f) => !isMarkType(f.type) && f.type !== "signername" && f.type !== "signertitle").map((f) => (
                    <button key={f.id} type="button" className="sg-tool sg-tool-text sg-pop-field" title={(f.label || f.type) + " (" + f.id + ")"} draggable={insertCursorOk} onDragStart={(e) => startInsertDrag(e, () => insertField(f))} onDragEnd={endInsertDrag} onClick={() => insertField(f)}>
                      <span className="sg-chip sg-chip-sample" data-sg-party={partyTone(f.party)} data-sg-type={f.type}>
                        <span className="sg-chip-label">{f.label || f.type}</span>
                        <span className="sg-chip-party">{editorPartyTypeTag(f.partyLabel || partyBadgeText(f.party, clientRoles, clientCount), f.type, f.autoFillSigningDate)}</span>
                      </span>
                      <span className="sg-pop-id" title={f.id}>{f.id}</span>
                    </button>
                  ))}

                    </div>
                  )}
                </div>
              )}

          </div>
        </div>
      )}
      {expanded && !phoneUi && !pickedChip && !insertOpen && <div id="sg-template-options-slot" className="sg-template-options" />}
      {!settingsHost && pickedChip && onPatchField && !(insertOpen && !readOnlyDoc) && (() => {
        const id = fieldIdOfChip(pickedChip);
        const f = fields.find((x) => x.id === id);
        if (!f) return null;
        const field: Field = {
          id: f.id,
          type: f.type,
          label: f.label,
          party: f.party,
          maxLength: f.maxLength ?? 80,
          safeForAutoSign: Boolean(f.safeForAutoSign),
          phoneFormat: f.phoneFormat,
          options: f.options,
          autoFillSigningDate: Boolean(f.autoFillSigningDate),
        };
        return (
          <div className="sg-block-settings" role="region" aria-label="Selected block settings">
            <div className="sg-block-settings-head">
              <p className="sg-block-settings-title">{f.label || fieldTypeLabel(f.type) || f.id}</p>
              <button type="button" className="sg-block-settings-close" aria-label="Close" title="Close" onClick={() => clearPickedChip()}>×</button>
            </div>
            <FieldBlockSettings
              plain
              readOnly={readOnlyDoc}
              publishedLock={publishedLock}
              field={field}
              clientCount={clientCount}
              clientRoles={clientRoles}
              idPrefix="sg-selected-block"
              onChange={(next) => onPatchField(id, next)}
              onRemove={onRemoveField && !readOnlyDoc ? () => askRemoveBlock(id) : undefined}
            />
          </div>
        );
      })()}
      {showAi && businessId && (
        <TemplateAiPanel
          businessId={businessId}
          templateId={templateId}
          fields={fields}
          getDocument={currentDoc}
          onFocus={onHelperFocus}
          onApply={onHelperApply}
          pendingInsert={pendingInsert}
          pendingConvert={pendingConvert}
          onConvertDone={() => setPendingConvert(null)}
          onConvertFallback={() => {
            const html = convertFallbackHtml.current;
            convertFallbackHtml.current = null;
            if (html) setPendingInsert(html);
          }}
          onInsertChoice={(where) => {
            if (pendingInsert) insertImportedHtml(pendingInsert, where);
          }}
        />
      )}
      </div>
      </div>

      {expanded && error && (
        <div className={"sg-status " + (error ? "is-error" : "is-ok")} role={error ? "alert" : "status"}>
          {error}
        </div>
      )}
      {removeAsk && canRemoveBlocks && (
        <RemoveBlockDialog name={removeAsk.name} onConfirm={confirmRemoveBlock} onCancel={cancelRemoveBlock} />
      )}
    </div>
  );
}
