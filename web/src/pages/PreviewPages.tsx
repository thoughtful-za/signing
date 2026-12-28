import { useLayoutEffect, useMemo, useRef, useState } from "react";

// Shared template preview pages.
//
// The backend reads the page layout back from the template PDF, so each page
// here holds exactly what the same page of the PDF holds, with the same page
// breaks and the same "Page X of Y" footer. On a wide screen each page is drawn
// as an A4 sheet with every piece in its PDF position. On a narrow screen the
// same pieces are laid out again in reading order at a readable text size, so
// pages keep the same content and numbers but become taller.

export type LayoutItem = {
  kind: "text" | "line" | "rect" | "image";
  x: number;
  y: number;
  w?: number;
  h?: number;
  x2?: number;
  y2?: number;
  text?: string;
  font?: string;
  size?: number;
  color?: string;
  fill?: string;
  stroke?: string;
  lineWidth?: number;
  /** True when this piece ends a line at a real break from the template. */
  brk?: boolean;
  /** Rune offsets inside text where a new paragraph starts in the same table cell. */
  paraAt?: number[];
  /** True when a new paragraph in the same table cell starts right after this piece. */
  paraAfter?: boolean;
  picId?: string;
};

export type PreviewLayout = {
  pageWidth: number;
  pageHeight: number;
  pages: { items: LayoutItem[] | null }[];
};

export type PreviewFieldInfo = { id: string; type: string; label: string; party: string };

const PT_TO_PX = 96 / 72;
// Below this scale the 10.5 pt body text would drop under about 13 px, so the
// narrow layout is used instead.
const MIN_A4_SCALE = 0.9;
const ASCENT = 0.905;

function fontCss(font?: string): React.CSSProperties {
  switch (font) {
    case "sans-bold":
      return { fontFamily: '"Signing Liberation Sans", Arial, sans-serif', fontWeight: 700 };
    case "sans-italic":
      return { fontFamily: '"Signing Liberation Sans", Arial, sans-serif', fontStyle: "italic" };
    case "sans-bold-italic":
      return { fontFamily: '"Signing Liberation Sans", Arial, sans-serif', fontWeight: 700, fontStyle: "italic" };
    case "mono":
      return { fontFamily: '"Signing Liberation Mono", ui-monospace, monospace' };
    case "serif":
      return { fontFamily: '"Liberation Serif", "Times New Roman", serif' };
    case "serif-bold":
      return { fontFamily: '"Liberation Serif", "Times New Roman", serif', fontWeight: 700 };
    case "serif-italic":
      return { fontFamily: '"Liberation Serif", "Times New Roman", serif', fontStyle: "italic" };
    case "serif-bold-italic":
      return { fontFamily: '"Liberation Serif", "Times New Roman", serif', fontWeight: 700, fontStyle: "italic" };
    default:
      return { fontFamily: '"Signing Liberation Sans", Arial, sans-serif' };
  }
}

type Mark = { field?: PreviewFieldInfo; kind: "placeholder" | "blank" | "box" };

function fieldFor(label: string, fields: PreviewFieldInfo[]): PreviewFieldInfo | undefined {
  const l = label.trim().toLowerCase();
  return fields.find((f) => (f.label || "").trim().toLowerCase() === l) || fields.find((f) => f.id.toLowerCase() === l);
}

import { isCompanyParty, partyBadgeText } from "../clientParty";

function partyWord(p: string | undefined, roles?: string[], count = 1) {
  return partyBadgeText(p, roles, count);
}

/** True for the "Awaiting ..." line of a signature or initials box outside a table. */
export function isStandaloneBoxAwaiting(text: string | undefined): boolean {
  return /^Awaiting [^:]+:\s*_{6,}\s*$/.test((text || "").trim());
}

/** Finds the yellow input blocks: [Label] placeholders, blank lines and signature boxes. */
function markItems(items: LayoutItem[], fields: PreviewFieldInfo[]) {
  const marks = new Map<number, Mark>();
  const boxRects = new Set<number>();
  items.forEach((it, i) => {
    if (it.kind === "rect" && !it.fill && it.stroke && (it.w || 0) > 100 && (it.h || 0) >= 28) {
      const inside = items.filter(
        (t) =>
          t.kind === "text" &&
          t.x >= it.x - 1 &&
          t.x <= it.x + (it.w || 0) &&
          t.y >= it.y &&
          t.y <= it.y + (it.h || 0) + 2,
      );
      // A signature or initials box outside a table says "Awaiting signature:"
      // followed by a blank line. Inside a table cell the mark is drawn as
      // "Awaiting initials" with no blank line, so a table cell that holds a
      // mark is not mistaken for a signature box.
      if (inside.some((t) => isStandaloneBoxAwaiting(t.text))) {
        boxRects.add(i);
        const label = inside.find((t) => !/^Awaiting /.test(t.text || ""));
        marks.set(i, { kind: "box", field: label ? fieldFor(label.text || "", fields) : undefined });
      }
    }
    if (it.kind === "text") {
      const t = (it.text || "").trim();
      const m = /^\[(.+)\]$/.exec(t);
      if (m && (it.font || "").includes("bold")) {
        marks.set(i, { kind: "placeholder", field: fieldFor(m[1], fields) });
      } else if (/^_{6,}$/.test(t)) {
        // A blank line for a detail. The label is the text just before it, or the
        // cell to its left in the "Completed details" table.
        let field: PreviewFieldInfo | undefined;
        for (let j = i - 1; j >= 0 && j >= i - 6; j--) {
          const p = items[j];
          if (p.kind !== "text") continue;
          const pt = (p.text || "").trim().replace(/:$/, "");
          field = fieldFor(pt, fields);
          if (field) break;
        }
        marks.set(i, { kind: "blank", field });
      }
    }
  });
  return { marks, boxRects };
}

function markLabel(m: Mark): string {
  const name = m.field ? m.field.label || m.field.type : "";
  const who = m.field ? ", filled in by the " + partyWord(m.field.party).toLowerCase() : "";
  if (m.kind === "box") return (name || "Signature") + who;
  return (name || "Detail") + who;
}

function A4Page({
  items,
  width,
  height,
  fields,
  pageNo,
  total,
  pictureSrc,
}: {
  items: LayoutItem[];
  width: number;
  height: number;
  fields: PreviewFieldInfo[];
  pageNo: number;
  total: number;
  pictureSrc?: (id: string) => string;
}) {
  const { marks, boxRects } = useMemo(() => markItems(items, fields), [items, fields]);
  const pct = (v: number, of: number) => (v / of) * 100 + "%";
  const pageRef = useRef<HTMLDivElement | null>(null);
  // Browsers draw the embedded font slightly wider than the PDF does, so a
  // styled piece can run over the space before the next piece. Draw each piece
  // at the width the PDF measured for it, by narrowing or widening it a little.
  // The text itself is not changed, so it stays selectable and reads normally.
  useLayoutEffect(() => {
    const page = pageRef.current;
    if (!page) return;
    const fit = () => {
      const pageW = page.clientWidth;
      if (!pageW) return;
      const spans = page.querySelectorAll<HTMLElement>("span.tp-pg-text[data-pdf-w]");
      spans.forEach((sp) => {
        sp.style.transform = "";
      });
      const plans: { sp: HTMLElement; scale: number }[] = [];
      spans.forEach((sp) => {
        const target = Number(sp.dataset.pdfW) * (pageW / width);
        const natural = sp.getBoundingClientRect().width;
        if (!(target > 0) || !(natural > 0)) return;
        const scale = target / natural;
        if (scale > 0.8 && scale < 1.2 && Math.abs(scale - 1) > 0.0005) plans.push({ sp, scale });
      });
      for (const { sp, scale } of plans) {
        sp.style.transformOrigin = "left top";
        sp.style.transform = "scaleX(" + scale.toFixed(5) + ")";
      }
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(page);
    let alive = true;
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(() => {
        if (alive) fit();
      });
    }
    return () => {
      alive = false;
      ro.disconnect();
    };
  }, [items, width]);
  return (
    <div
      ref={pageRef}
      className="tp-page tp-page-a4"
      role="group"
      aria-roledescription="page"
      aria-label={"Page " + pageNo + " of " + total}
      style={{ aspectRatio: width + " / " + height }}
    >
      {items.map((it, i) => {
        if (it.kind === "image" && it.picId && pictureSrc) {
          return (
            <img
              key={i}
              className="tp-pg-pic"
              alt=""
              src={pictureSrc(it.picId)}
              style={{
                position: "absolute",
                left: pct(it.x, width),
                top: pct(it.y, height),
                width: pct(it.w || 0, width),
                height: pct(it.h || 0, height),
                objectFit: "contain",
              }}
            />
          );
        }
        if (it.kind === "rect") {
          const box = boxRects.has(i);
          return (
            <div
              key={i}
              aria-hidden="true"
              className={"tp-pg-rect" + (box ? " tp-pg-box" : "") + (box && isCompanyParty(marks.get(i)?.field?.party) ? " is-business" : "")}
              style={{
                left: pct(it.x, width),
                top: pct(it.y, height),
                width: pct(it.w || 0, width),
                height: pct(it.h || 0, height),
                background: box ? undefined : it.fill || "transparent",
                borderColor: it.stroke || "transparent",
                borderWidth: it.stroke ? Math.max(0.5, (it.lineWidth || 0.5) * PT_TO_PX) : 0,
              }}
            />
          );
        }
        if (it.kind === "line") {
          const x2 = it.x2 ?? it.x;
          const y2 = it.y2 ?? it.y;
          const lw = Math.max(0.5, (it.lineWidth || 0.5) * PT_TO_PX);
          if (Math.abs(y2 - it.y) < 0.5) {
            return (
              <div
                key={i}
                aria-hidden="true"
                className="tp-pg-line"
                style={{
                  left: pct(Math.min(it.x, x2), width),
                  top: pct(it.y, height),
                  width: pct(Math.abs(x2 - it.x), width),
                  borderTopWidth: lw,
                  borderTopColor: it.stroke,
                }}
              />
            );
          }
          return (
            <div
              key={i}
              aria-hidden="true"
              className="tp-pg-line"
              style={{
                left: pct(it.x, width),
                top: pct(Math.min(it.y, y2), height),
                height: pct(Math.abs(y2 - it.y), height),
                borderLeftWidth: lw,
                borderLeftColor: it.stroke,
              }}
            />
          );
        }
        const size = it.size || 10.5;
        const mark = marks.get(i);
        return (
          <span
            key={i}
            className={"tp-pg-text" + (mark ? " tp-pg-mark tp-pg-mark-" + mark.kind : "") + (mark && isCompanyParty(mark.field?.party) ? " is-business" : "")}
            data-pdf-w={it.w && it.w > 0 ? String(it.w) : undefined}
            role={mark ? "note" : undefined}
            aria-label={mark ? markLabel(mark) + ": " + (it.text || "").trim() : undefined}
            style={{
              left: pct(it.x, width),
              top: pct(it.y - ASCENT * size, height),
              fontSize: (size / width) * 100 + "cqw",
              color: it.color,
              ...fontCss(it.font),
            }}
          >
            {it.text}
          </span>
        );
      })}
    </div>
  );
}

// ---- narrow screens: same page content, laid out again in reading order ----

type Line = { y: number; texts: LayoutItem[]; idx: number[] };

function groupLines(items: LayoutItem[]) {
  const lines: Line[] = [];
  items.forEach((it, i) => {
    if (it.kind !== "text") return;
    let line = lines.find((l) => Math.abs(l.y - it.y) < 2.5);
    if (!line) {
      line = { y: it.y, texts: [], idx: [] };
      lines.push(line);
    }
    line.texts.push(it);
    line.idx.push(i);
  });
  for (const l of lines) {
    const order = l.texts.map((_t, k) => k).sort((a, b) => l.texts[a].x - l.texts[b].x);
    l.texts = order.map((k) => l.texts[k]);
    l.idx = order.map((k) => l.idx[k]);
  }
  lines.sort((a, b) => a.y - b.y);
  return lines;
}


type Part = { t: LayoutItem; i: number };

/** Splits pieces of one cell or paragraph into the lines the PDF drew. */
function splitLines(parts: Part[]): Part[][] {
  const lines: Part[][] = [];
  for (const p of parts) {
    const last = lines[lines.length - 1];
    if (last && Math.abs(last[0].t.y - p.t.y) < 2.5) last.push(p);
    else lines.push([p]);
  }
  for (const l of lines) l.sort((a, b) => a.t.x - b.t.x);
  return lines;
}

/** True when the PDF line ended at a real break from the template. */
function endsAtRealBreak(line: Part[]): boolean {
  return !!line[line.length - 1].t.brk;
}

function endsWithSpace(line: Part[]): boolean {
  return /\s$/.test(line[line.length - 1].t.text || "");
}

function startsWithSpace(line: Part[]): boolean {
  return /^\s/.test(line[0].t.text || "");
}


/**
 * Text of one table cell on a narrow screen. Lines that only wrapped because the
 * PDF column was full are joined with one space, so the text can wrap to the
 * screen. Lines that ended at a real break in the template (a <br>, or the end
 * of a paragraph in the cell) stay on separate lines.
 */
function cellContent(
  parts: Part[],
  span: (t: LayoutItem, i: number, key: string) => React.ReactNode,
): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  const lines = splitLines(parts);
  // Pieces in reading order, with a flag for the ones that start a PDF line.
  const flat: { p: Part; lineStart: boolean; li: number }[] = [];
  lines.forEach((line, li) => line.forEach((p, pi) => flat.push({ p, lineStart: pi === 0, li })));
  // A bullet or number drawn just before a list item inside a table cell.
  const isListMarker = (t: LayoutItem) => {
    const s = (t.text || "").trim();
    return s === "•" || /^\d+\.$/.test(s);
  };
  flat.forEach((f, fi) => {
    const { p, li } = f;
    const prevFlat = fi > 0 ? flat[fi - 1] : undefined;
    if (prevFlat && prevFlat.li === li && isListMarker(prevFlat.p.t) && !/\s$/.test(prevFlat.p.t.text || "")) {
      // Keep a space between the marker and the item text, or the next marker.
      out.push(<span key={"lm" + fi} className="tp-np-text" style={fontCss(prevFlat.p.t.font)}>{" "}</span>);
    }
    if (fi > 0 && f.lineStart) {
      const prev = lines[li - 1];
      const line = lines[li];
      if (endsAtRealBreak(prev)) out.push(<br key={"br" + li} />);
      else if (!endsWithSpace(prev) && !startsWithSpace(line)) out.push(<span key={"sp" + li} className="tp-np-text" style={fontCss(prev[prev.length - 1].t.font)}>{" "}</span>);
    }
    const prevPart = fi > 0 ? flat[fi - 1].p : undefined;
    const afterPara = !!prevPart && !!prevPart.t.paraAfter && !f.lineStart;
    if (afterPara) out.push(<br key={"pa" + fi} />);
    const cuts = (p.t.paraAt || []).filter((c) => c > 0);
    const text = p.t.text || "";
    if (cuts.length === 0) {
      const t = afterPara || (prevPart && prevPart.t.paraAfter) ? { ...p.t, text: text.replace(/^\s+/, "") } : p.t;
      out.push(span(t, p.i, "c" + fi));
    } else {
      // Two paragraphs drawn run together on one PDF line: show them apart.
      const runes = Array.from(text);
      const points = [0, ...cuts.filter((c) => c < runes.length), runes.length];
      for (let k = 0; k + 1 < points.length; k++) {
        let piece = runes.slice(points[k], points[k + 1]).join("");
        if (k > 0) {
          piece = piece.replace(/^\s+/, "");
          out.push(<br key={"pc" + fi + "-" + k} />);
        } else if (afterPara || (prevPart && prevPart.t.paraAfter)) {
          piece = piece.replace(/^\s+/, "");
        }
        if (k + 2 < points.length) piece = piece.replace(/\s+$/, "");
        out.push(span({ ...p.t, text: piece }, p.i, "c" + fi + "-" + k));
      }
    }
    // A paragraph that ends right before a line break is already handled by brk.
  });
  return out;
}

function NarrowPage({
  items,
  fields,
  pageNo,
  total,
  pictureSrc,
}: {
  items: LayoutItem[];
  fields: PreviewFieldInfo[];
  pageNo: number;
  total: number;
  pictureSrc?: (id: string) => string;
}) {
  const { marks, boxRects } = useMemo(() => markItems(items, fields), [items, fields]);
  const lines = useMemo(() => groupLines(items), [items]);
  const knowsBreaks = useMemo(() => items.some((it) => it.kind === "text" && it.brk), [items]);
  const rects = items.map((it, i) => ({ it, i })).filter((r) => r.it.kind === "rect" && (r.it.h || 0) > 5);

  // Underlines: thin filled rects just under a text baseline.
  const underlined = new Set<number>();
  items.forEach((r) => {
    if (r.kind !== "rect" || (r.h || 0) > 2) return;
    items.forEach((t, j) => {
      if (t.kind === "text" && Math.abs(t.x - r.x) < 1.5 && r.y >= t.y - 1 && r.y <= t.y + 3) underlined.add(j);
    });
  });

  const cellOf = (t: LayoutItem) =>
    rects.find(
      (r) =>
        !boxRects.has(r.i) &&
        t.x >= r.it.x - 0.5 &&
        t.x <= r.it.x + (r.it.w || 0) + 0.5 &&
        t.y >= r.it.y &&
        t.y <= r.it.y + (r.it.h || 0) + 1,
    );
  const boxOf = (t: LayoutItem) =>
    rects.find(
      (r) =>
        boxRects.has(r.i) &&
        t.x >= r.it.x - 0.5 &&
        t.x <= r.it.x + (r.it.w || 0) &&
        t.y >= r.it.y &&
        t.y <= r.it.y + (r.it.h || 0) + 2,
    );

  const nodes: React.ReactNode[] = [];
  const usedLines = new Set<number>();
  const renderedBoxes = new Set<number>();

  const span = (t: LayoutItem, i: number, key: string) => {
    const mark = marks.get(i);
    const size = t.size || 10.5;
    return (
      <span
        key={key}
        className={"tp-np-text" + (mark ? " tp-pg-mark tp-pg-mark-" + mark.kind : "") + (mark && isCompanyParty(mark.field?.party) ? " is-business" : "") + (underlined.has(i) ? " tp-np-u" : "")}
        role={mark ? "note" : undefined}
        aria-label={mark ? markLabel(mark) : undefined}
        style={{ fontSize: Math.max(13, size * PT_TO_PX * 0.98) + "px", color: mark ? undefined : t.color, ...fontCss(t.font) }}
      >
        {t.text}
      </span>
    );
  };

  lines.forEach((line, li) => {
    if (usedLines.has(li)) return;
    // Footer and header bands are drawn as they are on the page.
    const first = line.texts[0];
    const inBox = line.texts.map(boxOf).find(Boolean);
    if (inBox) {
      if (renderedBoxes.has(inBox.i)) return;
      renderedBoxes.add(inBox.i);
      const inside: { t: LayoutItem; i: number }[] = [];
      lines.forEach((l2, lj) => {
        l2.texts.forEach((t, k) => {
          const b = boxOf(t);
          if (b && b.i === inBox.i) {
            inside.push({ t, i: l2.idx[k] });
            usedLines.add(lj);
          }
        });
      });
      const m = marks.get(inBox.i);
      nodes.push(
        <div key={"b" + li} className={"tp-np-box" + (m && isCompanyParty(m.field?.party) ? " is-business" : "")} role="note" aria-label={m ? markLabel(m) : undefined}>
          {inside.map((x, k) => (
            <div key={k}>{span(x.t, x.i, "s" + k)}</div>
          ))}
        </div>,
      );
      return;
    }
    const cells = line.texts.map(cellOf);
    if (cells.some(Boolean)) {
      // Table: gather rows until lines leave the table.
      const rows: { cells: { x: number; w: number; head: boolean; parts: { t: LayoutItem; i: number }[] }[] }[] = [];
      let lj = li;
      for (; lj < lines.length; lj++) {
        const l2 = lines[lj];
        const cs = l2.texts.map(cellOf);
        if (!cs.some(Boolean)) break;
        usedLines.add(lj);
        const rowCells: { x: number; w: number; head: boolean; parts: { t: LayoutItem; i: number }[] }[] = [];
        l2.texts.forEach((t, k) => {
          const c = cs[k];
          const cx = c ? c.it.x : t.x;
          let rc = rowCells.find((r) => Math.abs(r.x - cx) < 1);
          if (!rc) {
            rc = { x: cx, w: c ? c.it.w || 0 : 0, head: !!(c && c.it.fill), parts: [] };
            rowCells.push(rc);
          }
          rc.parts.push({ t, i: l2.idx[k] });
        });
        // A wrapped cell continues the row above when its text sits inside the same rect.
        const prev = rows[rows.length - 1];
        const rectTop = (t: LayoutItem) => cellOf(t)?.it.y;
        const sameRow =
          prev &&
          l2.texts.every((t) => {
            const c = cellOf(t);
            return c && prev.cells.some((pc) => Math.abs(pc.x - c.it.x) < 1) ;
          }) &&
          lj > 0 &&
          lines[lj - 1].texts.some((t) => rectTop(t) !== undefined && rectTop(t) === rectTop(l2.texts[0]));
        if (sameRow && prev) {
          for (const rc of rowCells) {
            const pc = prev.cells.find((p) => Math.abs(p.x - rc.x) < 1);
            if (pc) pc.parts.push(...rc.parts);
          }
        } else {
          rows.push({ cells: rowCells.sort((a, b) => a.x - b.x) });
        }
      }
      nodes.push(
        <table key={"t" + li} className="tp-np-table">
          <tbody>
            {rows.map((r, ri) => (
              <tr key={ri}>
                {r.cells.map((c, ci) => (
                  <td
                    key={ci}
                    className={
                      (c.head ? "tp-np-th " : "") +
                      (c.parts.map((p) => (p.t.text || "").trim()).join(" ").length <= 14 ? "tp-np-nowrap" : "")
                    }
                  >
                    {cellContent(c.parts, span)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>,
      );
      return;
    }
    usedLines.add(li);
    // Join the lines of one paragraph, so the text can wrap to the screen width.
    const group: Line[] = [line];
    // hardBefore[gi] is true when the line starts after a real break in the template.
    const hardBefore: boolean[] = [false];
    const sameStyle = (a: LayoutItem, b: LayoutItem) => a.font === b.font && Math.abs((a.size || 10.5) - (b.size || 10.5)) < 0.1;
    const isBulletStart = (l: Line) => {
      const t = (l.texts[0]?.text || "").trim();
      return l.texts.length > 1 && (t === "•" || t === '"' || /^\d+\.$/.test(t));
    };
    let lj = li + 1;
    while (lj < lines.length) {
      const prev = group[group.length - 1];
      const next = lines[lj];
      const size = prev.texts[0].size || 10.5;
      const gap = next.y - prev.y;
      const blocked =
        usedLines.has(lj) ||
        next.texts.some((t) => cellOf(t) || boxOf(t)) ||
        next.y > 770 ||
        prev.y < 60 !== next.y < 60 ||
        gap > size * 1.9;
      // When the layout says where the real breaks are, join the next line only
      // if the previous line ended because the column was full.
      const stop = knowsBreaks
        ? blocked || !!prev.texts[prev.texts.length - 1].brk
        : blocked ||
          gap > size * 1.45 ||
          !sameStyle(prev.texts[0], next.texts[0]) ||
          isBulletStart(next) ||
          Math.abs(next.texts[0].x - group[0].texts[0].x) > 3;
      if (stop) {
        // A real break inside the same paragraph or list item (a <br>) keeps the
        // lines close together, so show it as a line break inside one block.
        const nextBullet = ["•", '"'].includes((next.texts[0]?.text || "").trim()) || /^\d+\.$/.test((next.texts[0]?.text || "").trim());
        if (
          knowsBreaks &&
          !blocked &&
          !!prev.texts[prev.texts.length - 1].brk &&
          gap <= size * 1.45 &&
          !nextBullet &&
          !(prev.y > 770 || next.y > 770 || prev.y < 60 || next.y < 60)
        ) {
          group.push(next);
          hardBefore.push(true);
          usedLines.add(lj);
          lj++;
          continue;
        }
        break;
      }
      group.push(next);
      hardBefore.push(false);
      usedLines.add(lj);
      lj++;
    }
    const isFooter = first.y > 770;
    const isHeader = first.y < 60;
    const maxSize = Math.max(...line.texts.map((t) => t.size || 10.5));
    const bullet = ["•", '"'].includes((first.text || "").trim()) || /^\d+\.$/.test((first.text || "").trim());
    nodes.push(
      <p
        key={"l" + li}
        className={
          "tp-np-line" +
          (isFooter ? " tp-np-footer" : "") +
          (isHeader ? " tp-np-header" : "") +
          (maxSize >= 14 ? " tp-np-title" : maxSize >= 12 ? " tp-np-heading" : "") +
          (bullet && line.texts.length > 1 ? " tp-np-bullet" : "")
        }
      >
        {group.map((g, gi) => (
          <span key={"g" + gi}>
            {gi > 0 && hardBefore[gi] ? (
              <br />
            ) : gi > 0 && !/\s$/.test(group[gi - 1].texts[group[gi - 1].texts.length - 1].text || "") && !/^\s/.test(g.texts[0].text || "") ? (
              <span className="tp-np-text" style={fontCss(g.texts[0].font)}>{" "}</span>
            ) : null}
            {g.texts.map((t, k) => span(t, g.idx[k], "s" + k))}
          </span>
        ))}
      </p>,
    );
  });

  // Horizontal rules that are not header or footer rules.
  const rules = items.filter((it) => it.kind === "line" && Math.abs((it.y2 ?? it.y) - it.y) < 0.5 && it.y > 60 && it.y < 770);

  return (
    <div className="tp-page tp-page-narrow" role="group" aria-roledescription="page" aria-label={"Page " + pageNo + " of " + total}>
      {pictureSrc &&
        items
          .filter((it) => it.kind === "image" && it.picId)
          .map((it, i) => <img key={"pic" + i} className="tp-np-pic" alt="" src={pictureSrc(it.picId || "")} />)}
      {nodes}
      {rules.length > 0 && <hr className="tp-np-rule" />}
      {!items.some((it) => it.kind === "text" && it.y > 770 && /Page \d+ of \d+/.test(it.text || "")) && (
        <p className="tp-np-pageno">{"Page " + pageNo + " of " + total}</p>
      )}
    </div>
  );
}

export function PreviewPages({ layout, fields, pictureSrc }: { layout: PreviewLayout; fields: PreviewFieldInfo[]; pictureSrc?: (id: string) => string }) {
  const ref = useRef<HTMLDivElement | null>(null);
  const [narrow, setNarrow] = useState(false);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => {
      const w = el.clientWidth;
      const a4 = layout.pageWidth * PT_TO_PX;
      setNarrow(Math.min(w, a4) / a4 < MIN_A4_SCALE);
    };
    check();
    const ro = new ResizeObserver(check);
    ro.observe(el);
    return () => ro.disconnect();
  }, [layout.pageWidth]);
  const total = layout.pages.length;
  return (
    <div ref={ref} className="tp-pages" data-layout={narrow ? "narrow" : "a4"}>
      {layout.pages.map((p, i) =>
        narrow ? (
          <NarrowPage key={i} items={p.items || []} fields={fields} pageNo={i + 1} total={total} pictureSrc={pictureSrc} />
        ) : (
          <A4Page key={i} items={p.items || []} width={layout.pageWidth} height={layout.pageHeight} fields={fields} pageNo={i + 1} total={total} pictureSrc={pictureSrc} />
        ),
      )}
    </div>
  );
}
