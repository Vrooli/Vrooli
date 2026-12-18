import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";

import { decodeApiError, fetchBlob } from "./client";

interface ImportLinkResponse {
  input_ref: string;
  format: string;
  mime_type: string;
  width: number;
  height: number;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

function parseImportLinkResponse(value: unknown): ImportLinkResponse {
  if (!isRecord(value)) throw new Error("Image Tools returned an invalid import result");
  const record = value;
  const { input_ref, format, mime_type, width, height } = record;
  if (
    typeof input_ref !== "string" || !input_ref ||
    typeof format !== "string" || !format ||
    typeof mime_type !== "string" || !mime_type ||
    typeof width !== "number" || !Number.isFinite(width) ||
    typeof height !== "number" || !Number.isFinite(height)
  ) throw new Error("Image Tools returned an incomplete import result");
  return { input_ref, format, mime_type, width, height };
}

/** Import a public image URL through the server's SSRF-safe downloader. */
export async function importImageLink(url: string): Promise<File> {
  const response = await fetch(
    buildApiUrl("/import/link", { baseUrl: resolveApiBase({ appendSuffix: true }) }),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url }),
      cache: "no-store",
    },
  );
  if (!response.ok) {
    throw await decodeApiError(response);
  }
  const imported = parseImportLinkResponse(await response.json());
  const blob = await fetchBlob(imported.input_ref);
  return new File([blob], `imported.${imported.format}`, {
    type: imported.mime_type || blob.type || "application/octet-stream",
  });
}
