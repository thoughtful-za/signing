import { MarkKind } from "./types";

export type CursiveStyle = {
  id: string;
  label: string;
  fontFamily: string;
  italic: boolean;
  weight: number;
};

export const CURSIVE_STYLES: CursiveStyle[] = [
  {
    id: "flowing",
    label: "Flowing script",
    fontFamily: '"Dancing Script", "Brush Script MT", "Segoe Script", "Apple Chancery", cursive',
    italic: true,
    weight: 400,
  },
  {
    id: "classic",
    label: "Classic pen",
    fontFamily: 'Georgia, "Times New Roman", "Palatino Linotype", serif',
    italic: true,
    weight: 600,
  },
  {
    id: "neat",
    label: "Handwritten",
    fontFamily: '"Caveat", "Segoe Print", "Bradley Hand", cursive',
    italic: true,
    weight: 600,
  },
];

export const INK_COLOR = "#112034";

/**
 * Derives initials from a full name (e.g. "Thabo Mokoena" -> "T.M.").
 */
export function deriveInitials(fullName?: string): string {
  const words = (fullName || "")
    .trim()
    .split(/\s+/)
    .filter((w) => /[A-Za-z]/.test(w));
  if (words.length === 0) return "";
  return words
    .slice(0, 4)
    .map((w) => w[0].toUpperCase() + ".")
    .join("");
}

/**
 * Renders a typed signature or initials onto a transparent high-DPI PNG data URL.
 */
export function renderTypedMarkPng(
  text: string,
  styleIndex: number,
  kind: MarkKind,
): string {
  const trimmed = text.trim();
  if (!trimmed || typeof document === "undefined") return "";

  const style = CURSIVE_STYLES[styleIndex] || CURSIVE_STYLES[0];
  const width = kind === "initials" ? 360 : 640;
  const height = kind === "initials" ? 180 : 200;

  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return "";

  ctx.clearRect(0, 0, width, height);
  ctx.fillStyle = INK_COLOR;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";

  let fontSize = kind === "initials" ? 88 : 76;
  const maxTextWidth = width - 48;
  while (fontSize > 24) {
    ctx.font = (style.italic ? "italic " : "") + style.weight + " " + fontSize + "px " + style.fontFamily;
    if (ctx.measureText(trimmed).width <= maxTextWidth) break;
    fontSize -= 4;
  }

  ctx.fillText(trimmed, width / 2, height / 2);
  return canvas.toDataURL("image/png");
}

/**
 * Converts an uploaded signature/initials image into a clean transparent PNG
 * with dark ink so it looks sharp on white A4 paper.
 */
export function processUploadedImageToTransparentPng(
  img: HTMLImageElement,
  kind: MarkKind,
): string {
  if (typeof document === "undefined") return "";
  const maxW = kind === "initials" ? 360 : 640;
  const maxH = kind === "initials" ? 180 : 200;

  const srcW = img.naturalWidth || img.width;
  const srcH = img.naturalHeight || img.height;
  if (!srcW || !srcH) return "";

  const scale = Math.min(maxW / srcW, maxH / srcH, 1);
  const dstW = Math.max(1, Math.round(srcW * scale));
  const dstH = Math.max(1, Math.round(srcH * scale));

  const canvas = document.createElement("canvas");
  canvas.width = dstW;
  canvas.height = dstH;
  const ctx = canvas.getContext("2d");
  if (!ctx) return "";

  ctx.clearRect(0, 0, dstW, dstH);
  ctx.drawImage(img, 0, 0, dstW, dstH);

  const imageData = ctx.getImageData(0, 0, dstW, dstH);
  const d = imageData.data;

  let transparentCount = 0;
  const totalPixels = dstW * dstH;
  for (let i = 3; i < d.length; i += 4) {
    if (d[i] < 240) transparentCount++;
  }
  const hasTransparency = transparentCount / totalPixels > 0.12;

  if (!hasTransparency) {
    for (let i = 0; i < d.length; i += 4) {
      const r = d[i];
      const g = d[i + 1];
      const b = d[i + 2];
      const lum = 0.299 * r + 0.587 * g + 0.114 * b;
      if (lum > 230) {
        d[i + 3] = 0;
      } else if (lum > 185) {
        const alpha = Math.round(((230 - lum) / 45) * 255);
        d[i] = 17;
        d[i + 1] = 32;
        d[i + 2] = 52;
        d[i + 3] = Math.min(d[i + 3], alpha);
      } else {
        d[i] = Math.min(r, 24);
        d[i + 1] = Math.min(g, 42);
        d[i + 2] = Math.min(b, 68);
      }
    }
    ctx.putImageData(imageData, 0, 0);
  }

  return canvas.toDataURL("image/png");
}
