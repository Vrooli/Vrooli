import { useEffect, useState } from "react";
import type { UploadAttachmentResponse } from "@vrooli/proto-types/vrooli-mail/v1/drafts/drafts_pb";
import { draftsClient } from "../api/drafts";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function useAttachmentPreview(account: string, refs: readonly string[]) {
  const key = JSON.stringify([account, refs]);
  const [state, setState] = useState<{ key: string; items?: UploadAttachmentResponse[]; error?: boolean }>({ key: "" });
  useEffect(() => {
    let active = true;
    const [, requested] = JSON.parse(key) as [string, string[]];
    if (requested.length === 0) { setState({ key, items: [] }); return () => { active = false; }; }
    setState({ key });
    draftsClient.describeAttachments({ accountId: account, refs: requested }).then((result) => {
      if (!active) return;
      if (result.attachments.length !== requested.length || result.attachments.some((item, i) => item.ref !== requested[i])) { setState({ key, error: true }); return; }
      setState({ key, items: result.attachments });
    }).catch(() => { if (active) setState({ key, error: true }); });
    return () => { active = false; };
  }, [account, key]);
  return { items: refs.length === 0 ? [] : state.key === key ? state.items : undefined, error: state.key === key && !!state.error };
}

export function AttachmentPreview({ items, contentIDs = [] }: { items: readonly UploadAttachmentResponse[]; contentIDs?: readonly string[] }) {
  const { t } = useTranslation();
  if (!items.length) return <span>{t(strings.outgoingFiles.none)}</span>;
  return <ul>{items.map((item, i) => <li key={`${item.ref}-${i}`}><strong>{item.filename}</strong> · {item.mediaType} · {item.sizeBytes.toString()} {t(strings.outgoingFiles.bytes)}{contentIDs[i] && <> · {t(strings.draftForward.inlineContentID)} <code>{contentIDs[i]}</code></>}<br /><code>{item.sha256}</code></li>)}</ul>;
}
