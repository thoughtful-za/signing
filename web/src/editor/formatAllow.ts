/** Allowlisted template fonts, sizes, colours and spacing. Keep in step with backend/internal/pdf/format.go. */

export const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;

export function bytesToBase64(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(bin);
}

const FONT_ALIAS: Record<string, string> = {
  "liberation sans": "Liberation Sans",
  arial: "Liberation Sans",
  helvetica: "Liberation Sans",
  calibri: "Liberation Sans",
  "sans-serif": "Liberation Sans",
  "liberation serif": "Liberation Serif",
  "times new roman": "Liberation Serif",
  times: "Liberation Serif",
  georgia: "Liberation Serif",
  cambria: "Liberation Serif",
  serif: "Liberation Serif",
  "liberation mono": "Liberation Mono",
  "courier new": "Liberation Mono",
  courier: "Liberation Mono",
  consolas: "Liberation Mono",
  monospace: "Liberation Mono",
};

const NAMED_COLORS: Record<string, string> = {
  black: "#000000",
  navy: "#112034",
  ink: "#112034",
  green: "#017d47",
  red: "#b91c1c",
  blue: "#1d4ed8",
  gray: "#475569",
  grey: "#475569",
  white: "#ffffff",
  maroon: "#7f1d1d",
  teal: "#0f766e",
  yellow: "#fef08a",
  lightgreen: "#bbf7d0",
  lightblue: "#bfdbfe",
  pink: "#fbcfe8",
  orange: "#fed7aa",
};

export const TOOLBAR_FONTS = [
  { value: "Liberation Sans", label: "Sans" },
  { value: "Liberation Serif", label: "Serif" },
  { value: "Liberation Mono", label: "Mono" },
];

export const TOOLBAR_SIZES = ["10pt", "11pt", "12pt", "14pt", "16pt", "18pt", "24pt"];

export const TOOLBAR_COLORS = [
  { value: "#112034", label: "Ink navy" },
  { value: "#017d47", label: "Seal green" },
  { value: "#b91c1c", label: "Red" },
  { value: "#1d4ed8", label: "Blue" },
  { value: "#475569", label: "Grey" },
  { value: "#000000", label: "Black" },
];

export const TOOLBAR_HIGHLIGHTS = [
  { value: "#fef08a", label: "Yellow" },
  { value: "#bbf7d0", label: "Green" },
  { value: "#bfdbfe", label: "Blue" },
  { value: "#fbcfe8", label: "Pink" },
  { value: "#fed7aa", label: "Orange" },
];

export const TOOLBAR_LINE_HEIGHTS = [
  { value: "1.15", label: "Compact (1.15)" },
  { value: "1.5", label: "Normal (1.5)" },
  { value: "2", label: "Relaxed (2.0)" },
];

export function safeFontFamily(raw: string): string {
  let s = raw.trim().replace(/^["']|["']$/g, "");
  const comma = s.indexOf(",");
  if (comma >= 0) s = s.slice(0, comma).trim().replace(/^["']|["']$/g, "");
  return FONT_ALIAS[s.toLowerCase()] || "";
}

export function safeFontSize(raw: string): string {
  const m = /^(\d+(?:\.\d+)?)(px|pt|em|rem)?$/i.exec(raw.trim());
  if (!m) return "";
  const n = Number(m[1]);
  const unit = (m[2] || "pt").toLowerCase();
  let pt = n;
  if (unit === "px") pt = (n * 72) / 96;
  if (unit === "em" || unit === "rem") pt = n * 12;
  if (pt < 7.95 || pt > 36.05) return "";
  return (Math.round(pt * 10) / 10 === Math.round(pt) ? String(Math.round(pt)) : pt.toFixed(1)) + "pt";
}

export function safeColor(raw: string): string {
  const s = raw.trim().toLowerCase();
  if (!s || s === "transparent" || s === "none" || s.includes("url(") || s.includes("expression")) return "";
  if (NAMED_COLORS[s]) return NAMED_COLORS[s];
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(s);
  if (hex) {
    const h = hex[1];
    if (h.length === 3) return "#" + h[0] + h[0] + h[1] + h[1] + h[2] + h[2];
    return "#" + h.toLowerCase();
  }
  const rgb = /^rgba?\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})(?:\s*,\s*[\d.]+)?\s*\)$/i.exec(s);
  if (rgb) {
    const r = Number(rgb[1]);
    const g = Number(rgb[2]);
    const b = Number(rgb[3]);
    if (r > 255 || g > 255 || b > 255) return "";
    const hx = (n: number) => n.toString(16).padStart(2, "0");
    return "#" + hx(r) + hx(g) + hx(b);
  }
  return "";
}

export function safeLineHeight(raw: string): string {
  const s = raw.trim();
  if (!/^\d+(?:\.\d+)?$/.test(s)) return "";
  const n = Number(s);
  if (!Number.isFinite(n) || n < 1.0 || n > 2.5) return "";
  return Math.round(n * 100) / 100 === Math.round(n) ? String(Math.round(n)) : String(Number(n.toFixed(2)));
}

export function safePageBreak(raw: string): string {
  const s = raw.trim().toLowerCase();
  return s === "always" || s === "page" ? "always" : "";
}

export type SafeStyle = {
  align: string;
  font: string;
  size: string;
  color: string;
  bgColor: string;
  lineHeight: string;
  pageBreak: string;
  indent: string;
};

export function parseSafeStyle(styleVal: string, alignable: boolean): SafeStyle {
  const out: SafeStyle = { align: "", font: "", size: "", color: "", bgColor: "", lineHeight: "", pageBreak: "", indent: "" };
  for (const decl of styleVal.split(";")) {
    const i = decl.indexOf(":");
    if (i < 0) continue;
    const prop = decl.slice(0, i).trim().toLowerCase();
    const val = decl.slice(i + 1).trim();
    if (prop === "text-align" && alignable && /^(left|center|right|justify)$/i.test(val)) out.align = val.toLowerCase();
    if (prop === "font-family") out.font = safeFontFamily(val);
    if (prop === "font-size") out.size = safeFontSize(val);
    if (prop === "color") out.color = safeColor(val);
    if (prop === "background-color") out.bgColor = safeColor(val);
    if (prop === "line-height" && alignable) out.lineHeight = safeLineHeight(val);
    if (prop === "page-break-before" || prop === "break-before") out.pageBreak = safePageBreak(val);
    if (prop === "margin-left" && alignable) out.indent = safeIndent(val);
  }
  return out;
}

export function safeStyleCss(st: SafeStyle): string {
  const parts: string[] = [];
  if (st.align) parts.push("text-align: " + st.align);
  if (st.font) parts.push("font-family: " + st.font);
  if (st.size) parts.push("font-size: " + st.size);
  if (st.color) parts.push("color: " + st.color);
  if (st.bgColor) parts.push("background-color: " + st.bgColor);
  if (st.lineHeight) parts.push("line-height: " + st.lineHeight);
  if (st.pageBreak) parts.push("page-break-before: " + st.pageBreak);
  if (st.indent) parts.push("margin-left: " + st.indent);
  return parts.join("; ");
}

export function cssFontStack(canonical: string): string {
  if (canonical === "Liberation Serif") return '"Liberation Serif", "Times New Roman", Times, serif';
  if (canonical === "Liberation Mono") return '"Liberation Mono", "Courier New", Courier, monospace';
  return '"Liberation Sans", Arial, Helvetica, sans-serif';
}

export function safeIndent(val: string): string {
  const m = /^(\d+(?:\.\d+)?)px$/i.exec(val.trim());
  if (!m) return "";
  const n = Math.round(Number(m[1]));
  if (!Number.isFinite(n) || n <= 0) return "";
  return Math.min(120, n) + "px";
}
