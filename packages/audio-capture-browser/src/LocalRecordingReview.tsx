import { useEffect, useRef, useState } from "react";
import { availableReviews, needsDownload, subscribeTemporaryReview, reviewKeys, REVIEW_CHANGED, updateReviewKey } from "./recordingReview";
import { readRetiredRecordingWav } from "./retiredRecording";
import { IndexedDBTurnJournalStore, type RetiredTurn } from "./turnJournal";

interface Labels {
  title: string;
  notice: string;
  temporary?: string;
  unsaved?: string;
  download: string;
  remove: string;
  close: string;
  unavailable: string;
}

function Recording({ store, turn, labels }: {store: IndexedDBTurnJournalStore; turn: RetiredTurn; labels: Labels}) {
  const [url, setUrl] = useState("");
  const [failed, setFailed] = useState(false);
  const [expanded, setExpanded] = useState(false);
  useEffect(() => {
    if (!expanded) return;
    const controller = new AbortController();
    let objectUrl: string | undefined;
    setFailed(false);
    void readRetiredRecordingWav(store, turn, controller.signal).then(blob => {
      if (controller.signal.aborted) return;
      if (!blob || Date.now() >= turn.expiresAt) return setFailed(true);
      objectUrl = URL.createObjectURL(blob);
      setUrl(objectUrl);
    }).catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    });
    return () => {
      controller.abort();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
      setUrl("");
    };
  }, [expanded, store, turn.key, turn.expiresAt]);

  const remove = async () => {
    try {
      await store.remove(turn.key);
      updateReviewKey(turn.key, false);
    } catch { setFailed(true); }
  };
  const date = new Date(turn.expiresAt - IndexedDBTurnJournalStore.RETENTION_MS);
  return (
    <details onToggle={event => setExpanded(event.currentTarget.open)}>
      <summary className="cursor-pointer py-2">{date.toLocaleString()}</summary>
      {failed && <p role="alert">{labels.unavailable}</p>}
      {url && <audio controls src={url} aria-label={date.toLocaleString()} />}
      <div className="flex gap-4 py-2">
        {url && <a className="underline" href={url} download="dictation.wav">{labels.download}</a>}
        <button type="button" className="underline" onClick={() => void remove()}>{labels.remove}</button>
      </div>
    </details>
  );
}

/** Local playback only. This control has no transcript, insertion or network callback. */
export function LocalRecordingReview({ labels }: {labels: Labels}) {
  const [store] = useState(() => new IndexedDBTurnJournalStore());
  const [turns, setTurns] = useState<RetiredTurn[]>([]);
  const [opened, setOpened] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    let revision = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      const generation = ++revision;
      clearTimeout(timer);
      if (!reviewKeys().length) {
        setTurns([]);
        setOpened(false);
        return;
      }
      void availableReviews(store).then(rows => {
        if (generation !== revision) return;
        const valid = rows.filter(turn => turn.expiresAt > Date.now());
        setTurns(valid);
        if (!valid.length) setOpened(false);
        else timer = setTimeout(refresh, Math.max(0, Math.min(...valid.map(t => t.expiresAt)) - Date.now()));
      }).catch(() => {
        if (generation === revision) { setTurns([]); setOpened(false); }
      });
    };
    refresh();
    window.addEventListener(REVIEW_CHANGED, refresh);
    window.addEventListener("focus", refresh);
    return () => {
      revision++;
      clearTimeout(timer);
      window.removeEventListener(REVIEW_CHANGED, refresh);
      window.removeEventListener("focus", refresh);
    };
  }, [store]);
  const [temporary, setTemporary] = useState<{ key: string; blob: Blob }>();
  const [download, setDownload] = useState<string>();
  useEffect(() => subscribeTemporaryReview((key, blob) => {
    if (blob) setTemporary({ key, blob });
    else setTemporary(current => current?.key === key ? undefined : current);
  }), []);
  useEffect(() => {
    if (!temporary) return;
    const url = URL.createObjectURL(temporary.blob);
    setDownload(url);
    const clear = () => setTemporary(undefined);
    const timer = setTimeout(clear, 15 * 60_000);
    window.addEventListener("pagehide", clear);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("pagehide", clear);
      URL.revokeObjectURL(url);
      setDownload(undefined);
    };
  }, [temporary]);
  if (!turns.length && !temporary) return null;
  return (
    <>
      {temporary && <span className="flex gap-2">
        <a className="underline" download="dictation.wav" href={download}>{labels.download}</a>
        <button type="button" onClick={() => setTemporary(undefined)}>{labels.remove}</button>
      </span>}
      {turns.length > 0 && <button type="button" className="px-2 py-1 text-sm underline" onClick={() => {
        setOpened(true);
        dialog.current?.showModal();
      }}>{labels.title} ({turns.length})</button>}
      {temporary && <span role="alert">{labels.unsaved ?? "Download now. Only the latest unsaved recording is available for 15 minutes or until you leave."}</span>}
      {turns.some(turn => needsDownload(turn.key)) && (
        <span role="alert">{labels.temporary ?? "Download your recording before reloading or leaving this page."}</span>
      )}
      <dialog ref={dialog} aria-label={labels.title} onClose={() => setOpened(false)}
        className="m-auto max-h-[85vh] max-w-[95vw] overflow-auto rounded-lg p-5 backdrop:bg-black/50">
        <div className="flex items-center justify-between gap-4">
          <strong>{labels.title}</strong>
          <button type="button" className="underline" onClick={() => dialog.current?.close()}>{labels.close}</button>
        </div>
        <p className="my-2 max-w-sm text-sm">{labels.notice}</p>
        {opened && turns.map(turn => <Recording key={turn.key} store={store} turn={turn} labels={labels} />)}
      </dialog>
    </>
  );
}
