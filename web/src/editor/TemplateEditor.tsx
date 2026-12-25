import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { EditorModel, FieldInfo, chipifyNewTokens, loadSource, rootIsUnchanged, serializeRoot } from "./sourceHtml";
import { cleanPastedHtml, plainTextToHtml } from "./pasteClean";
import { missingBlockCodeWarnings } from "./blockCodes";
import "./TemplateEditor.css";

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
  onChange: (next: EditorValue) => void;
  onSave: () => void;
  saving: boolean;
  savedMsg: string;
  error: string;
};

type Mode = "normal" | "window" | "screen";

function fullscreenSupported(): boolean {
  if (typeof document === "undefined") return false;
  const d = document as Document & { webkitFullscreenEnabled?: boolean };
  const el = document.documentElement as HTMLElement & { webkitRequestFullscreen?: unknown };
  const enabled = d.fullscreenEnabled ?? d.webkitFullscreenEnabled ?? false;
  return Boolean(enabled && (el.requestFullscreen || el.webkitRequestFullscreen));
}

export default function TemplateEditor({ value, fields, docKey, onChange, onSave, saving, savedMsg, error }: Props) {
  const [view, setView] = useState<"doc" | "html">("doc");
  const [mode, setMode] = useState<Mode>("normal");
  const [canFull, setCanFull] = useState(false);
  const [active, setActive] = useState<Part>("bodyHtml");
  const [insertOpen, setInsertOpen] = useState(false);
  const [tableOpen, setTableOpen] = useState(false);
  const [note, setNote] = useState("");

  const rootRef = useRef<HTMLDivElement>(null);
  const partRefs = useRef<Record<Part, HTMLDivElement | null>>({ headerHtml: null, bodyHtml: null, footerHtml: null });
  const models = useRef<Record<Part, EditorModel | null>>({ headerHtml: null, bodyHtml: null, footerHtml: null });
  const edited = useRef<Record<Part, boolean>>({ headerHtml: false, bodyHtml: false, footerHtml: false });
  const lastEmitted = useRef<EditorValue>(value);
  const savedRange = useRef<Range | null>(null);
  const htmlRefs = useRef<Record<Part, HTMLTextAreaElement | null>>({ headerHtml: null, bodyHtml: null, footerHtml: null });
  const fieldsRef = useRef(fields);
  fieldsRef.current = fields;
  const valueRef = useRef(value);
  valueRef.current = value;
  const windowBtnRef = useRef<HTMLButtonElement>(null);
  const screenBtnRef = useRef<HTMLButtonElement>(null);
  const scrollKeep = useRef<{ win: number; inner: number }>({ win: 0, inner: 0 });

  useEffect(() => setCanFull(fullscreenSupported()), []);

  const renderPart = useCallback((part: Part, src: string) => {
    const el = partRefs.current[part];
    if (!el) return;
    const { fragment, model } = loadSource(document, src, fieldsRef.current);
    el.replaceChildren(fragment);
    models.current[part] = model;
    edited.current[part] = false;
  }, []);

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
  }, [docKey, value, renderPart, view]);

  // Update chip labels when the field list changes, without touching the HTML.
  const fieldsSig = JSON.stringify(fields.map((f) => [f.id, f.label, f.party, f.partyLabel, f.type]));
  useEffect(() => {
    for (const p of PARTS) {
      const el = partRefs.current[p.key];
      if (!el) continue;
      for (const chip of Array.from(el.querySelectorAll<HTMLElement>(".sg-chip"))) {
        const id = chip.getAttribute("data-sg-chip") || "";
        const f = fields.find((x) => x.id === id);
        const label = chip.querySelector(".sg-chip-label");
        if (label) label.textContent = f ? f.label || f.type || id : id;
        const partyEl = chip.querySelector(".sg-chip-party");
        if (partyEl && f) {
          const pLow = (f.party || "").trim().toLowerCase();
          chip.setAttribute("data-sg-party", pLow === "company" ? "company" : pLow.startsWith("client:") ? "c" + pLow.slice(7) : "c1");
          partyEl.textContent = f.partyLabel || (pLow === "company" ? "Company" : "Client");
        }
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fieldsSig, view]);

  const readPart = (part: Part): string => {
    const el = partRefs.current[part];
    const model = models.current[part];
    if (!el || !model) return valueRef.current[part];
    if (!edited.current[part] || rootIsUnchanged(el, model)) return model.source;
    return serializeRoot(el, model);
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

  const rememberSelection = () => {
    const sel = document.getSelection();
    if (!sel || sel.rangeCount === 0) return;
    const r = sel.getRangeAt(0);
    const el = partRefs.current[active];
    if (el && el.contains(r.commonAncestorContainer)) savedRange.current = r.cloneRange();
    for (const p of PARTS) {
      const pe = partRefs.current[p.key];
      if (pe && pe.contains(r.commonAncestorContainer) && p.key !== active) setActive(p.key);
    }
  };

  useEffect(() => {
    document.addEventListener("selectionchange", rememberSelection);
    return () => document.removeEventListener("selectionchange", rememberSelection);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active, view]);

  const markEdited = (part: Part) => {
    edited.current[part] = true;
    emitFromDoc();
  };

  const restoreSelection = () => {
    const el = partRefs.current[active];
    if (!el) return;
    el.focus({ preventScroll: true });
    const r = savedRange.current;
    if (r && el.contains(r.commonAncestorContainer)) {
      const sel = document.getSelection();
      sel?.removeAllRanges();
      sel?.addRange(r);
    }
  };

  const exec = (cmd: string, arg?: string) => {
    if (view !== "doc") return;
    restoreSelection();
    try {
      document.execCommand("styleWithCSS", false, "false");
    } catch {
      /* older browsers */
    }
    document.execCommand(cmd, false, arg);
    markEdited(active);
    rememberSelection();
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

  const insertField = (f: FieldInfo) => {
    setInsertOpen(false);
    if (view === "html") {
      const ta = htmlRefs.current[active];
      const token = "{{" + f.id + "}}";
      if (!ta) return;
      const a = ta.selectionStart ?? ta.value.length;
      const b = ta.selectionEnd ?? a;
      const next = ta.value.slice(0, a) + token + ta.value.slice(b);
      lastEmitted.current = { ...valueRef.current, [active]: next };
      onChange(lastEmitted.current);
      requestAnimationFrame(() => {
        ta.focus();
        ta.setSelectionRange(a + token.length, a + token.length);
      });
      return;
    }
    restoreSelection();
    // Insert the code as plain text at the caret (a non-editable chip would be
    // pushed outside its paragraph by the browser), then show it as a chip.
    document.execCommand("insertText", false, "{{" + f.id + "}}");
    const el = partRefs.current[active];
    const model = models.current[active];
    if (el && model) chipifyNewTokens(document, el, model, fieldsRef.current);
    edited.current[active] = true;
    emitFromDoc();
  };

  const insertTable = (rows: number, cols: number) => {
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
  };

  const onPaste = (part: Part) => (e: React.ClipboardEvent<HTMLDivElement>) => {
    e.preventDefault();
    const html = e.clipboardData.getData("text/html");
    const text = e.clipboardData.getData("text/plain");
    const clean = html ? cleanPastedHtml(html, document) : plainTextToHtml(text);
    document.execCommand("insertHTML", false, clean);
    markEdited(part);
  };

  const switchView = (next: "doc" | "html") => {
    if (next === view) return;
    if (view === "doc") {
      emitFromDoc();
    }
    setView(next);
    setInsertOpen(false);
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
    if (mode === "normal") return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && mode === "window") {
        e.stopPropagation();
        setMode("normal");
      }
    };
    document.addEventListener("keydown", onKey);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = prevOverflow;
    };
  }, [mode]);

  useEffect(() => {
    // The page shell isolates its layers, which would keep the answers bar above
    // the editor. Lift that while the editor fills the window or screen.
    document.body.classList.toggle("sg-editor-expanded", mode !== "normal");
    return () => document.body.classList.remove("sg-editor-expanded");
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

  const expanded = mode !== "normal";
  const codeWarnings = missingBlockCodeWarnings(value, fields.map((f) => f.id));

  return (
    <div
      ref={rootRef}
      className={"sg-editor" + (mode === "window" ? " sg-fill-window" : "") + (mode === "screen" ? " sg-full-screen" : "")}
      data-mode={mode}
    >
      <div className="sg-bar" role="toolbar" aria-label="Document tools">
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
        {toolBtn(<b>B</b>, "Bold", () => exec("bold"))}
        {toolBtn(<i>I</i>, "Italic", () => exec("italic"))}
        {toolBtn(<u>U</u>, "Underline", () => exec("underline"))}
        <label className="sg-heading">
          <span className="sg-sr">Text style</span>
          <select
            aria-label="Text style"
            defaultValue=""
            disabled={view !== "doc"}
            onMouseDown={() => rememberSelection()}
            onChange={(e) => {
              const v = e.target.value;
              if (v) exec("formatBlock", v);
              e.target.value = "";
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
        {toolBtn("• List", "Bullet list", () => exec("insertUnorderedList"))}
        {toolBtn("1. List", "Numbered list", () => exec("insertOrderedList"))}
        <span className="sg-sep" aria-hidden="true" />
        {toolBtn("Left", "Align left", () => exec("justifyLeft"))}
        {toolBtn("Centre", "Align centre", () => exec("justifyCenter"))}
        {toolBtn("Right", "Align right", () => exec("justifyRight"))}
        {toolBtn("Justify", "Justify", () => exec("justifyFull"))}
        <span className="sg-sep" aria-hidden="true" />
        <span className="sg-pop-wrap">
          <button type="button" className="sg-tool sg-tool-text" aria-expanded={tableOpen} disabled={view !== "doc"} onMouseDown={(e) => e.preventDefault()} onClick={() => { setTableOpen((v) => !v); setInsertOpen(false); }}>
            Table
          </button>
          {tableOpen && (
            <span className="sg-pop" role="group" aria-label="Insert a table">
              {[[2, 2], [3, 3], [4, 3], [5, 4]].map(([r, c]) => (
                <button key={r + "x" + c} type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => insertTable(r, c)}>
                  {r} rows, {c} columns
                </button>
              ))}
            </span>
          )}
        </span>
        <span className="sg-pop-wrap">
          <button type="button" className="sg-tool sg-tool-text sg-tool-insert" aria-expanded={insertOpen} onMouseDown={(e) => e.preventDefault()} onClick={() => { setInsertOpen((v) => !v); setTableOpen(false); }}>
            Insert block
          </button>
          {insertOpen && (
            <span className="sg-pop sg-pop-fields" role="group" aria-label="Insert an input, signature or initials block">
              {fields.length === 0 && <span className="sg-pop-empty">Add input blocks in Template settings first.</span>}
              {fields.map((f) => {
                const pLow = (f.party || "").trim().toLowerCase();
                const tone = pLow === "company" ? "company" : pLow.startsWith("client:") ? "c" + pLow.slice(7) : "c1";
                return (
                  <button key={f.id} type="button" className="sg-tool sg-tool-text" onMouseDown={(e) => e.preventDefault()} onClick={() => insertField(f)}>
                    <span className="sg-chip sg-chip-sample" data-sg-party={tone}>
                      <span className="sg-chip-label">{f.label || f.type}</span>
                      <span className="sg-chip-party">{f.partyLabel || (pLow === "company" ? "Company" : "Client")}</span>
                    </span>
                    <span className="sg-pop-id">{f.id}</span>
                  </button>
                );
              })}
            </span>
          )}
        </span>
        <span className="sg-grow" />
        {!expanded && (
          <button ref={windowBtnRef} type="button" className="sg-tool sg-tool-text" onClick={() => setExpanded("window")}>
            Fill the window
          </button>
        )}
        {!expanded && canFull && (
          <button ref={screenBtnRef} type="button" className="sg-tool sg-tool-text" onClick={enterScreen}>
            Full screen
          </button>
        )}
        {expanded && (
          <>
            <button type="button" className="sg-tool sg-tool-text sg-exit" onClick={exitExpanded}>
              {mode === "screen" ? "Exit full screen" : "Exit full window"}
            </button>
            <button type="button" className="sg-tool sg-tool-text sg-save" disabled={saving} aria-busy={saving} onClick={onSave}>
              {saving ? "Saving…" : "Save template"}
            </button>
          </>
        )}
      </div>
      {note && <p className="sg-note" role="status">{note}</p>}
      <p className="sg-hint">
        {view === "doc"
          ? "Click into the white page and type. Yellow blocks are inputs, signatures and initials. Choose HTML code to see the code."
          : "You are editing the HTML code. Choose Document to go back to the page view."}
        {expanded ? " Press Esc or the exit button to go back." : ""}
      </p>
      {codeWarnings.length > 0 && (
        <div className="sg-code-warning" role="status">
          {codeWarnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
        </div>
      )}

      <div className="sg-scroll" hidden={view !== "doc"}>
        <article className="sg-page" aria-label="A4 document template editor">
          {PARTS.map((p) => (
            <section key={p.key} className={"sg-part " + p.cls}>
              <div className="sg-part-tag" contentEditable={false} aria-hidden="true">
                {p.label}
              </div>
              <div
                ref={(el) => {
                  partRefs.current[p.key] = el;
                }}
                className="sg-editable sp-prose-like"
                contentEditable
                suppressContentEditableWarning
                role="textbox"
                aria-multiline="true"
                aria-label={p.label + " of the document"}
                data-placeholder={p.key === "bodyHtml" ? "Click here and start typing your document." : "Optional. Click here to type."}
                spellCheck
                onFocus={() => setActive(p.key)}
                onInput={() => markEdited(p.key)}
                onPaste={onPaste(p.key)}
                onDrop={(e) => {
                  // Dropped files or HTML could bring scripts. Keep drops as plain text.
                  e.preventDefault();
                  const text = e.dataTransfer.getData("text/plain");
                  if (text) {
                    document.execCommand("insertText", false, text);
                    markEdited(p.key);
                  }
                }}
                onKeyDown={(e) => {
                  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
                    e.preventDefault();
                    emitFromDoc();
                    onSave();
                  }
                }}
              />
            </section>
          ))}
        </article>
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
              rows={p.key === "bodyHtml" ? 18 : 3}
              value={value[p.key]}
              spellCheck={false}
              onFocus={() => setActive(p.key)}
              onChange={(e) => {
                const next = { ...valueRef.current, [p.key]: e.target.value };
                lastEmitted.current = next;
                onChange(next);
              }}
            />
          </div>
        ))}
      </div>

      {expanded && (savedMsg || error) && (
        <div className={"sg-status " + (error ? "is-error" : "is-ok")} role={error ? "alert" : "status"}>
          {error || savedMsg}
        </div>
      )}
    </div>
  );
}
