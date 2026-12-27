import { ensureCSRF, resolveApiUrl } from "../api";

export const MAX_TEMPLATE_PICTURES = 20;
export const MAX_TEMPLATE_PAGES = 50;

export function pictureUrl(businessId: string, id: string): string {
  return resolveApiUrl("/v1/businesses/" + encodeURIComponent(businessId) + "/pictures/" + encodeURIComponent(id));
}

export function attachEditorPictureSrc(root: ParentNode, businessId: string) {
  if (!businessId) return;
  root.querySelectorAll("img[data-pic]").forEach((node) => {
    const img = node as HTMLImageElement;
    const id = img.getAttribute("data-pic") || "";
    if (!id) return;
    img.src = pictureUrl(businessId, id);
    img.alt = img.getAttribute("alt") || "Picture";
    const width = img.getAttribute("width") || "50";
    img.style.width = width + "%";
    img.style.height = "auto";
    const align = img.getAttribute("data-align") || "left";
    img.style.display = "block";
    img.style.marginLeft = align === "right" || align === "center" ? "auto" : "0";
    img.style.marginRight = align === "left" || align === "center" ? "auto" : "0";
  });
}

export const MAX_PICTURE_UPLOAD_BYTES = 4 * 1024 * 1024;

async function shrinkForUpload(file: File): Promise<File> {
  if (file.size <= 3.5 * 1024 * 1024 || typeof document === "undefined" || typeof createImageBitmap !== "function") {
    return file;
  }
  try {
    const bmp = await createImageBitmap(file);
    const maxSide = 1600;
    const scale = Math.min(1, maxSide / Math.max(bmp.width, bmp.height));
    const w = Math.max(1, Math.round(bmp.width * scale));
    const h = Math.max(1, Math.round(bmp.height * scale));
    const canvas = document.createElement("canvas");
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext("2d");
    if (!ctx) {
      bmp.close();
      return file;
    }
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, w, h);
    ctx.drawImage(bmp, 0, 0, w, h);
    bmp.close();
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.85));
    if (blob && blob.size < file.size) {
      return new File([blob], (file.name || "picture").replace(/\.[^.]+$/, "") + ".jpg", { type: "image/jpeg" });
    }
  } catch {
    // Fall back to original file and let the size check or server respond.
  }
  return file;
}

export async function uploadTemplatePicture(businessId: string, file: File): Promise<{ id: string; width: number; height: number }> {
  const ready = await shrinkForUpload(file);
  if (ready.size > MAX_PICTURE_UPLOAD_BYTES) {
    throw new Error("That picture is too large. Please use a file under 4 MB.");
  }
  const body = new FormData();
  body.append("file", ready);
  const res = await fetch(resolveApiUrl("/v1/businesses/" + encodeURIComponent(businessId) + "/pictures"), {
    method: "POST",
    credentials: "include",
    headers: { "X-CSRF-Token": await ensureCSRF() },
    body,
  });
  const data = (await res.json()) as { error?: string; code?: string; picture?: { id: string; width: number; height: number } };
  if (!res.ok || !data.picture) {
    const err = new Error(data.error || "That picture could not be added.") as Error & { code?: string };
    err.code = data.code;
    throw err;
  }
  return data.picture;
}

export function pictureHtml(id: string, businessId: string, width = 50, align = "left"): string {
  const src = businessId ? pictureUrl(businessId, id) : "";
  return (
    '<img data-pic="' +
    id +
    '" alt="Picture" width="' +
    width +
    '" data-align="' +
    align +
    '" style="width: ' +
    width +
    '%"' +
    (src ? ' src="' + src + '"' : "") +
    " />"
  );
}

export function countPictures(html: string): number {
  return (html.match(/data-pic="/g) || []).length;
}
