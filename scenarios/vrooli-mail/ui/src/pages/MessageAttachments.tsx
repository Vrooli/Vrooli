import { useEffect, useRef, useState } from "react";
import type { MimePart } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { messagesClient } from "../api/messages";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

function partsOf(part?: MimePart): MimePart[] {
  if (!part) return [];
  const isAttachment = !!part.filename || part.headers.some((header) => header.name.toLowerCase() === "content-disposition" && header.value.split(";")[0]?.trim().toLowerCase() === "attachment");
  return [...(part.attachmentId || isAttachment ? [part] : []), ...part.parts.flatMap(partsOf)];
}

// The suggested filename is untrusted and never determines a server path.
function safeFilename(name: string): string {
  return Array.from(name, (char) => {
    const code = char.codePointAt(0) ?? 0;
    return code < 32 || (code >= 127 && code <= 159) || (code >= 0x202a && code <= 0x202e) || (code >= 0x2066 && code <= 0x2069) || char === "/" || char === "\\" ? "_" : char;
  }).join("").replace(/^\.+/, "").slice(0, 180) || "attachment";
}

export function MessageAttachments({ account, message, payload }: { account: string; message: string; payload?: MimePart }) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(""); const [error, setError] = useState(false);
  const pending = useRef<AbortController>();
  useEffect(() => {
    setBusy(""); setError(false);
    return () => { pending.current?.abort(); pending.current = undefined; };
  }, [account, message]);
  const parts = partsOf(payload);
  if (!parts.length) return null;
  const download = async (part: MimePart) => {
    if (pending.current) return;
    const attachmentId = part.attachmentId || `inline:${part.partId}`;
    const controller = new AbortController(); pending.current = controller; setBusy(attachmentId); setError(false);
    try {
      const result = await messagesClient.getAttachment({ accountId: account, messageId: message, attachmentId }, { signal: controller.signal });
      if (controller.signal.aborted) return;
      const url = URL.createObjectURL(new Blob([new Uint8Array(result.content)], { type: "application/octet-stream" }));
      const link = document.createElement("a"); link.href = url; link.download = safeFilename(result.filename || part.filename); link.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch { if (!controller.signal.aborted) setError(true); }
    finally { if (!controller.signal.aborted) { pending.current = undefined; setBusy(""); } }
  };
  return <section aria-label={t(strings.messageAttachments.title)}><h3>{t(strings.messageAttachments.title)}</h3>
    <p>{t(strings.messageAttachments.warning)}</p>
    {parts.map((part, index) => <RclButton type="button" key={`${part.attachmentId}:${index}`} disabled={!!busy} onClick={() => void download(part)}>{t(strings.messageAttachments.download)}: {part.filename || t(strings.messageAttachments.unnamed)}</RclButton>)}
    {error && <p role="alert">{t(strings.messageAttachments.error)}</p>}
  </section>;
}
