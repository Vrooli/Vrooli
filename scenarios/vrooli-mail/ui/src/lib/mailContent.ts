import type { MimePart } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";

// Provider content is untrusted. Extract bounded UTF-8 plain text only; callers
// must render the returned string as text and never inject it as HTML.
export function plainText(part?: MimePart): string | undefined {
  if (!part) return undefined;
  if (part.headers.some((header) => header.name.toLowerCase() === "content-disposition" && header.value.split(";")[0]?.trim().toLowerCase() === "attachment")) return undefined;
  if (part.mimeType.toLowerCase().split(";")[0]?.trim() === "text/plain" && !part.filename && part.bodyBase64url && part.bodyBase64url.length <= 90000) {
    try {
      const bytes = Uint8Array.from(atob(part.bodyBase64url.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
      return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch { /* Another MIME part may contain readable plain text. */ }
  }
  for (const child of part.parts) { const text = plainText(child); if (text !== undefined) return text; }
  return undefined;
}
