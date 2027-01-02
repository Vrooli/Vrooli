import { useEffect, useRef, useState } from "react";
import { REVIEW_CHANGED, IndexedDBTurnJournalStore, readRetiredRecordingWav, type RetiredTurn } from "@vrooli/audio-capture-browser";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";

interface Props {
  current: { blob: Blob; key?: string } | null;
  onDownload: (blob: Blob, filename: string) => void;
}

export function InterruptedRecordingRecovery({ current, onDownload }: Props) {
  const { t, i18n } = useTranslation();
  const [store] = useState(() => new IndexedDBTurnJournalStore());
  const [turns, setTurns] = useState<RetiredTurn[]>([]);
  const [revision, refresh] = useState(0);
  const [pending, setPending] = useState<string | null>(null);
  const [downloadError, setDownloadError] = useState(false);
  const reading = useRef<AbortController>();

  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const update = () => refresh((value) => value + 1);
    const visible = () => { if (!document.hidden) update(); };
    window.addEventListener(REVIEW_CHANGED, update);
    window.addEventListener("focus", update);
    document.addEventListener("visibilitychange", visible);
    void store.listRetired().then((available) => {
      if (cancelled) return;
      setTurns(available);
      const next = available.at(-1);
      if (next) timer = setTimeout(update, Math.max(0, next.expiresAt - Date.now()));
    }).catch(() => {
      if (!cancelled) setTurns([]);
    });
    return () => {
      cancelled = true;
      clearTimeout(timer);
      window.removeEventListener(REVIEW_CHANGED, update);
      window.removeEventListener("focus", update);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [current, revision, store]);

  useEffect(() => () => reading.current?.abort(), []);

  const save = (wav: Blob) => onDownload(wav, "interrupted-dictation.wav");
  const exportTurn = async (turn: RetiredTurn) => {
    reading.current?.abort();
    const controller = new AbortController();
    reading.current = controller;
    setPending(turn.key);
    setDownloadError(false);
    try {
      const wav = await readRetiredRecordingWav(store, turn, controller.signal);
      if (controller.signal.aborted) return;
      if (wav && turn.expiresAt > Date.now()) {
        save(wav);
      } else {
        setTurns((available) => available.filter((candidate) => candidate.key !== turn.key));
      }
    } catch {
      if (!controller.signal.aborted) setDownloadError(true);
    } finally {
      if (!controller.signal.aborted) setPending(null);
    }
  };

  const available = turns.filter((turn) => turn.key !== current?.key && turn.expiresAt > Date.now());
  if (!current && available.length === 0 && !downloadError) return null;
  const format = new Intl.DateTimeFormat(i18n.language, { dateStyle: "medium", timeStyle: "medium" });
  const label = t(strings.dictationStudio.downloadInterruptedAudio);
  return (
    <div className="flex flex-col items-start gap-2">
      {current ? (
        <Button type="button" variant="secondary" onClick={() => save(current.blob)}>{label}</Button>
      ) : null}
      {available.map((turn, index) => (
        <Button key={turn.key} type="button" variant="secondary" disabled={pending === turn.key}
          onClick={() => void exportTurn(turn)}>
          {label}
          {current || available.length > 1 ? (
            <span> ({available.length > 1 && `${index + 1}/${available.length} · `}
              {format.format(turn.expiresAt - IndexedDBTurnJournalStore.RETENTION_MS)})</span>
          ) : null}
        </Button>
      ))}
      {downloadError ? (
        <p role="alert" className="text-sm text-app-danger">{t(strings.dictationStudio.interruptedDownloadFailed)}</p>
      ) : null}
    </div>
  );
}
