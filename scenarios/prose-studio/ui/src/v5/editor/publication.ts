import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/client";

export type PublicationFormat =
  | "txt"
  | "plain"
  | "md"
  | "pdf"
  | "docx"
  | "epub";

const types = {
  txt: "text/plain",
  plain: "text/plain",
  md: "text/markdown",
  pdf: "application/pdf",
  docx: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  epub: "application/epub+zip",
};

// Explicit projection prevents accidentally attaching notes or source metadata
// when the receipt evolves. Project order has already been checked by handback.
export async function publication(
  format: PublicationFormat,
  title: string,
  receipts: readonly { title: string; text: string }[],
  whole: boolean,
  language: string,
  failure: string,
  signal?: AbortSignal,
) {
  const response = await fetch(
    buildApiUrl("/api/v1/formats/export", { baseUrl: API_BASE }),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      cache: "no-store",
      ...(signal ? { signal } : {}),
      body: JSON.stringify({
        format,
        title,
        language,
        chapters: receipts.map((r) => ({
          title: whole ? r.title : "",
          text: r.text,
        })),
      }),
    },
  );
  if (!response.ok) {
    const detail = response.headers
      .get("content-type")
      ?.startsWith("text/plain")
      ? await response.text()
      : "";
    throw new Error(detail.trim() || failure);
  }
  const blob = await response.blob();
  if (!blob.size || blob.type.split(";")[0] !== types[format])
    throw new Error(failure);
  return blob;
}
