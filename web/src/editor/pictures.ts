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

export async function uploadTemplatePicture(businessId: string, file: File): Promise<{ id: string; width: number; height: number }> {
  const body = new FormData();
  body.append("file", file);
  const res = await fetch(resolveApiUrl("/v1/businesses/" + encodeURIComponent(businessId) + "/pictures"), {
    method: "POST",
    credentials: "include",
    headers: { "X-CSRF-Token": await ensureCSRF() },
    body,
  });
  const data = (await res.json()) as { error?: string; picture?: { id: string; width: number; height: number } };
  if (!res.ok || !data.picture) throw new Error(data.error || "That picture could not be added.");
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
