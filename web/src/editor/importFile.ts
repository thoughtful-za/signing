import { api, ApiError, ensureCSRF, resolveApiUrl } from "../api";
import { bytesToBase64, MAX_UPLOAD_BYTES } from "./formatAllow";

export { MAX_UPLOAD_BYTES };
/** Largest file sent on the original single import request. */
export const DIRECT_UPLOAD_BYTES = 4 * 1024 * 1024;
export const IMPORT_SIZE_MESSAGE = "That file is too large. Please use a file of 20 MB or smaller.";

export type ImportFileResult = {
  html: string;
  name: string;
  warnings?: string[];
  format?: string;
  uploadId?: string;
};

type StartUpload = {
  uploadId: string;
  chunkBytes: number;
  chunkCount: number;
};

async function putChunk(path: string, chunk: Blob): Promise<void> {
  const res = await fetch(resolveApiUrl(path), {
    method: "PUT",
    credentials: "include",
    headers: {
      "X-CSRF-Token": await ensureCSRF(),
      "Content-Type": "application/octet-stream",
    },
    body: chunk,
  });
  const text = await res.text();
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text) as Record<string, unknown>;
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const message = typeof data.error === "string" && data.error ? data.error : "That file could not be uploaded.";
    throw new ApiError(message, res.status);
  }
}

async function chunkedImport(
  businessId: string,
  file: File,
  keep: boolean,
  onProgress?: (message: string) => void,
): Promise<ImportFileResult> {
  onProgress?.("Uploading the file. Please wait.");
  const started = await api<StartUpload>(`/v1/businesses/${businessId}/templates/import/uploads`, {
    method: "POST",
    body: JSON.stringify({ fileName: file.name, size: file.size }),
  });
  try {
    const chunkBytes = started.chunkBytes || 2 * 1024 * 1024;
    for (let i = 0, off = 0; off < file.size; i++, off += chunkBytes) {
      const end = Math.min(off + chunkBytes, file.size);
      await putChunk(
        `/v1/businesses/${businessId}/templates/import/uploads/${started.uploadId}/chunks/${i}`,
        file.slice(off, end),
      );
    }
    onProgress?.("Reading the file. Please wait.");
    const result = await api<ImportFileResult>(
      `/v1/businesses/${businessId}/templates/import/uploads/${started.uploadId}/complete`,
      {
        method: "POST",
        body: JSON.stringify({ keep }),
      },
    );
    if (keep) result.uploadId = started.uploadId;
    return result;
  } catch (err) {
    try {
      await api(`/v1/businesses/${businessId}/templates/import/uploads/${started.uploadId}`, { method: "DELETE" });
    } catch {
      /* abandoned uploads also expire on the server */
    }
    throw err;
  }
}

export async function importTemplateFile(
  businessId: string,
  file: File,
  onProgress?: (message: string) => void,
): Promise<ImportFileResult> {
  if (file.size > MAX_UPLOAD_BYTES) {
    throw new Error(IMPORT_SIZE_MESSAGE);
  }
  if (file.size > DIRECT_UPLOAD_BYTES) {
    return chunkedImport(businessId, file, false, onProgress);
  }
  onProgress?.("Reading the file. Please wait.");
  const buf = await file.arrayBuffer();
  return api<ImportFileResult>(`/v1/businesses/${businessId}/templates/import`, {
    method: "POST",
    body: JSON.stringify({ fileName: file.name, fileBase64: bytesToBase64(new Uint8Array(buf)) }),
  });
}

export async function attachTemplateFile(
  businessId: string,
  file: File,
  onProgress?: (message: string) => void,
): Promise<{ name: string; base64?: string; uploadId?: string }> {
  if (file.size > MAX_UPLOAD_BYTES) {
    throw new Error(IMPORT_SIZE_MESSAGE);
  }
  if (file.size > DIRECT_UPLOAD_BYTES) {
    const result = await chunkedImport(businessId, file, true, onProgress);
    return { name: file.name, uploadId: result.uploadId };
  }
  onProgress?.("Reading the file. Please wait.");
  const buf = await file.arrayBuffer();
  return { name: file.name, base64: bytesToBase64(new Uint8Array(buf)) };
}

/** Removes the hidden form-field details that a fillable PDF import carries for the Helper. */
export function stripFormMarker(html: string): string {
  const start = "[[sgform:";
  let out = html;
  for (;;) {
    const i = out.indexOf(start);
    if (i < 0) return out;
    const j = out.indexOf("]]", i);
    if (j < 0) return out.slice(0, i);
    let a = i;
    let b = j + 2;
    const pOpen = out.lastIndexOf("<p>", i);
    if (pOpen >= 0 && out.slice(pOpen + 3, i).trim() === "") {
      const pClose = out.indexOf("</p>", j);
      if (pClose >= 0 && out.slice(j + 2, pClose).trim() === "") {
        a = pOpen;
        b = pClose + 4;
      }
    }
    out = out.slice(0, a) + out.slice(b);
  }
}
