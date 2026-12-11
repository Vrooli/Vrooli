import { useEffect, useRef, useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { connectionFailed, isOnline, isPending, withDraftLock, type ActualDraft } from "./actualDrafts";

export type DraftReview = { state: "ready" | "conflict" | "recorded"; message: string };

type Props<D extends ActualDraft> = {
  title: string;
  drafts: D[];
  online: boolean;
  error: string;
  summarize: (draft: D) => string;
  validate: (draft: D) => Promise<DraftReview>;
  confirm: (draft: D) => Promise<void>;
  save: (draft: D) => boolean;
  remove: (draft: D) => void;
  onAlreadyRecorded?: (draft: D) => void;
};

export function ActualDraftReview<D extends ActualDraft>({ title, drafts, online, error, summarize, validate, confirm, save, remove, onAlreadyRecorded }: Props<D>) {
  const { t } = useTranslation();
  const checking = useRef(false);
  const [busy, setBusy] = useState("");
  const [review, setReview] = useState<{ id: string; result: DraftReview }>();
  const [notice, setNotice] = useState("");
  const [failure, setFailure] = useState("");

  useEffect(() => {
    const reset = () => setReview(undefined);
    window.addEventListener("offline", reset);
    return () => window.removeEventListener("offline", reset);
  }, []);

  async function reviewDraft(draft: D, approved?: DraftReview) {
    if (!isOnline() || checking.current) return;
    checking.current = true;
    setBusy(draft.id);
    setFailure("");
    setNotice("");
    setReview(undefined);
    try {
      await withDraftLock(draft, async () => {
        if (!isOnline() || !isPending(draft)) return;
        const result = await validate(draft);
        if (!isOnline() || !isPending(draft)) return;
        if (result.state === "recorded") {
          remove(draft);
          onAlreadyRecorded?.(draft);
          setNotice(result.message);
        } else if (result.state !== "ready" || !approved || approved.message !== result.message) {
          setReview({ id: draft.id, result });
        } else {
          try {
            await confirm(draft);
          } catch (reason) {
            if (connectionFailed(reason)) save({ ...draft, receiptUnconfirmed: true });
            throw reason;
          }
          remove(draft);
          setNotice(t(strings.actualDrafts.recorded));
        }
      });
    } catch (reason) {
      setFailure(reason instanceof Error ? reason.message : t(strings.actualDrafts.workspaceUnavailable));
    } finally {
      checking.current = false;
      setBusy("");
    }
  }

  if (!drafts.length && !error && !notice && !failure) return null;
  return <section className="rounded-lg border border-app-border bg-app-surface p-4 text-sm text-app-foreground" aria-label={title}>
    <h2 className="font-semibold">{title}</h2>
    {error && <p role="alert">{error}</p>}
    {failure && <p role="alert">{failure}</p>}
    {notice && <p role="status">{notice}</p>}
    {drafts.length > 0 && <p role="status">{t(drafts.some((draft) => draft.receiptUnconfirmed) ? strings.actualDrafts.receiptUnconfirmed : strings.actualDrafts.savedOnDevice)}{!online && ` ${t(strings.actualDrafts.reconnect)}`}</p>}
    <ul className="mt-2 space-y-3">
      {drafts.map((draft) => {
        const current = online && review?.id === draft.id ? review.result : undefined;
        return <li className="space-y-2" key={draft.id}>
          <p>{summarize(draft)}</p>
          {current && <p role={current.state === "conflict" ? "alert" : "status"}>{current.message}</p>}
          <div className="flex flex-wrap gap-2">
            <button type="button" className="rounded border border-app-border px-3 py-2" disabled={!online || Boolean(busy)} onClick={() => void reviewDraft(draft, current?.state === "ready" ? current : undefined)}>
              {t(busy === draft.id ? strings.actualDrafts.checking : current?.state === "ready" ? strings.actualDrafts.confirm : current ? strings.actualDrafts.checkAgain : strings.actualDrafts.review)}
            </button>
            <button type="button" className="rounded border border-app-border px-3 py-2" disabled={Boolean(busy)} onClick={() => {
              remove(draft);
              setReview(undefined);
              setFailure("");
              setNotice("");
            }}>{t(strings.actualDrafts.discard)}</button>
          </div>
        </li>;
      })}
    </ul>
  </section>;
}
