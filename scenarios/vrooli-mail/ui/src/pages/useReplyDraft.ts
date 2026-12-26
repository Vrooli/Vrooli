import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { draftsClient } from "../api/drafts";

// Retain the same ID when a response is lost; preparing a draft never sends it.
export function useReplyDraft(kind: "reply" | "forward" = "reply") {
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false); const [error, setError] = useState(false);
  const inFlight = useRef(false); const ids = useRef(new Map<string, string>()); const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  const prepare = async (accountId: string, messageId: string, isCurrent: () => boolean) => {
    if (!accountId || !messageId || inFlight.current) return;
    const key = `vrooli-mail.${kind}:${JSON.stringify([accountId, messageId])}`;
    let id = ids.current.get(key) ?? "";
    try { id ||= sessionStorage.getItem(key) ?? ""; } catch { /* In-memory retry remains available. */ }
    if (!id) id = crypto.randomUUID();
    ids.current.set(key, id); try { sessionStorage.setItem(key, id); } catch { /* Storage is optional. */ }
    inFlight.current = true; setBusy(true); setError(false);
    try {
      const result = kind === "reply" ? await draftsClient.createReplyDraft({ accountId, messageId, id }) : await draftsClient.createForwardDraft({ accountId, messageId, id });
      if (!result.draft || result.draft.id !== id || result.draft.accountId !== accountId) throw new Error("invalid reply draft receipt");
      ids.current.delete(key); try { sessionStorage.removeItem(key); } catch { /* Storage is optional. */ }
      if (mounted.current && isCurrent()) navigate("/drafts", { state: { replyDraft: { accountId, draftId: id } } });
    } catch { if (mounted.current && isCurrent()) setError(true); }
    finally { inFlight.current = false; if (mounted.current) setBusy(false); }
  };
  return { busy, error, clearError: () => setError(false), prepare };
}
