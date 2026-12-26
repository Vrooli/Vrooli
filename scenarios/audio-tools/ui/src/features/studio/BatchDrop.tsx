import { useEffect, useRef, useState, type DragEvent } from "react";
import { Link } from "react-router-dom";
import { FileAudio, FileText, Film, Upload, X } from "lucide-react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { deleteStudioFile, putStudioFile } from "./studioFileStore";
import {
  BATCH_KEY,
  formatBytes,
  itemFromFile,
  loadBatchHistory,
  saveBatchHistory,
  type BatchItem,
  type BatchKind,
} from "./studioState";

function KindIcon({ kind }: { kind: BatchKind }) {
  if (kind === "video") return <Film size={16} aria-hidden="true" />;
  if (kind === "audio") return <FileAudio size={16} aria-hidden="true" />;
  const FileIcon = kind === "other" ? Upload : FileText;
  return <FileIcon size={16} aria-hidden="true" />;
}

const KIND_LABEL_KEYS = {
  video: strings.studio.batch.kinds.video,
  audio: strings.studio.batch.kinds.audio,
  documents: strings.studio.batch.kinds.documents,
  other: strings.studio.batch.kinds.other,
} as const;

const ACTION_KEYS = {
  video: strings.studio.batch.actions.video,
  audio: strings.studio.batch.actions.audio,
  documents: strings.studio.batch.actions.documents,
  other: strings.studio.batch.actions.other,
} as const;

type BatchActionKey =
  | typeof strings.studio.batch.actions.openDocument
  | typeof strings.studio.batch.actions.openTranscribe;

function destinationFor(id: string, kind: BatchKind): { to: string; labelKey: BatchActionKey } | null {
  if (kind === "documents") {
    return { to: `/studio/document/${id}`, labelKey: strings.studio.batch.actions.openDocument };
  }
  if (kind === "video" || kind === "audio") {
    return { to: `/studio/transcribe?item=${id}`, labelKey: strings.studio.batch.actions.openTranscribe };
  }
  return null;
}

export function BatchDrop() {
  const { t } = useTranslation();
  const [items, setItems] = useState<BatchItem[]>(() => loadBatchHistory());
  const [dragging, setDragging] = useState(false);
  const [announcement, setAnnouncement] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const dragDepth = useRef(0);

  useEffect(() => {
    const onStorage = (event: StorageEvent) => {
      if (event.key === BATCH_KEY) setItems(loadBatchHistory());
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);

  const updateItems = (mutator: (prev: BatchItem[]) => BatchItem[]) => {
    setItems((prev) => {
      const next = mutator(prev).slice(0, 12);
      saveBatchHistory(next);
      return next;
    });
  };

  const acceptFiles = (files: FileList | File[]) => {
    const list = Array.from(files);
    if (list.length === 0) return;
    const fresh = list.map(itemFromFile);
    updateItems((prev) => [...fresh, ...prev]);
    const counts = fresh.reduce<Record<string, number>>((acc, item) => {
      acc[item.kind] = (acc[item.kind] ?? 0) + 1;
      return acc;
    }, {});
    const summary = (["video", "audio", "documents", "other"] as BatchKind[])
      .filter((kind) => counts[kind])
      .map((kind) => `${counts[kind]} ${t(KIND_LABEL_KEYS[kind])}`)
      .join(", ");
    const filesWord = t(fresh.length === 1 ? strings.studio.batch.fileSingular : strings.studio.batch.filesPlural);
    setAnnouncement(t(strings.studio.batch.accepted, { count: fresh.length, files: filesWord, summary }));

    let pending = fresh.length;
    const done = () => {
      pending -= 1;
      if (pending > 0) return;
      setAnnouncement(t(strings.studio.batch.sortedCount, { count: fresh.length, files: filesWord, summary }));
    };

    list.forEach((file, index) => {
      const item = fresh[index];
      if (!item) return;
      if (item.kind === "other") {
        updateItems((prev) => prev.map((row) => (row.id === item.id ? { ...row, status: "unsupported" as const } : row)));
        done();
        return;
      }
      void putStudioFile(item.id, file).then(() => {
        updateItems((prev) => prev.map((row) => (row.id === item.id ? { ...row, status: "ready" as const } : row)));
        done();
      });
    });
  };

  const removeItem = (item: BatchItem) => {
    void deleteStudioFile(item.id);
    updateItems((prev) => prev.filter((row) => row.id !== item.id));
  };

  const clearList = () => {
    items.forEach((item) => { void deleteStudioFile(item.id); });
    updateItems(() => []);
    setAnnouncement(t(strings.studio.batch.cleared));
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    dragDepth.current = 0;
    setDragging(false);
    if (event.dataTransfer.files.length > 0) acceptFiles(event.dataTransfer.files);
  };

  return (
    <section className="st-stack" aria-labelledby="batch-drop-title" data-testid="batch-drop">
      {/* Drag/drop is a pointer enhancement; the adjacent Choose files button is the keyboard path. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <div
        className="st-drop"
        role="group"
        aria-label={t(strings.studio.batch.heading)}
        data-dragging={dragging}
        onDragEnter={(event) => {
          event.preventDefault();
          dragDepth.current += 1;
          setDragging(true);
        }}
        onDragOver={(event) => {
          event.preventDefault();
          event.dataTransfer.dropEffect = "copy";
        }}
        onDragLeave={(event) => {
          event.preventDefault();
          dragDepth.current = Math.max(0, dragDepth.current - 1);
          if (dragDepth.current === 0) setDragging(false);
        }}
        onDrop={onDrop}
      >
        <div className="st-drop-icon"><Upload size={22} aria-hidden="true" /></div>
        <div className="st-drop-copy">
          <h2 id="batch-drop-title">{t(strings.studio.batch.heading)}</h2>
          <p>{t(strings.studio.batch.subtitle)}</p>
        </div>
        <div className="st-drop-actions">
          <input
            ref={inputRef}
            id="batch-file-input"
            type="file"
            className="st-sr"
            multiple
            accept="audio/*,video/*,.pdf,.doc,.docx,.txt,.md,.rtf,application/pdf,text/*"
            onChange={(event) => {
              if (event.currentTarget.files?.length) acceptFiles(event.currentTarget.files);
              event.currentTarget.value = "";
            }}
            aria-label={t(strings.studio.batch.chooseAria)}
          />
          <button
            type="button"
            className="st-btn st-btn--secondary"
            onClick={() => inputRef.current?.click()}
          >
            <Upload size={16} aria-hidden="true" />
            {t(strings.studio.batch.choose)}
          </button>
        </div>
      </div>
      <p role="status" aria-live="polite" className="st-hint" data-testid="batch-announcement">
        {announcement}
      </p>
      {items.length > 0 ? (
        <div className="st-stack-sm">
          <div className="st-row" style={{ justifyContent: "space-between" }}>
            <span className="st-section-title">{t(strings.studio.batch.queueTitle)}</span>
            <button type="button" className="st-btn st-btn--ghost st-btn--sm" onClick={clearList}>
              {t(strings.studio.batch.clear)}
            </button>
          </div>
          <ul className="st-queue" aria-label={t(strings.studio.batch.recentAria)}>
            {items.map((item) => {
              const dest = destinationFor(item.id, item.kind);
              const statusLabel = item.status === "ready"
                ? t(strings.studio.batch.ready, { action: t(ACTION_KEYS[item.kind]) })
                : item.status === "unsupported"
                  ? t(ACTION_KEYS.other)
                  : t(strings.studio.batch.sorting);
              return (
                <li
                  key={item.id}
                  className="st-queue-item"
                  data-testid="batch-item"
                  data-kind={item.kind}
                  data-state={item.status}
                  data-name={item.name}
                >
                  <span className="st-queue-kind">
                    <KindIcon kind={item.kind} />
                    {t(KIND_LABEL_KEYS[item.kind])}
                  </span>
                  <span className="st-queue-name">{item.name}</span>
                  <span className="st-hint">{formatBytes(item.size)}</span>
                  <span className="st-queue-status" data-state={item.status}>
                    <span className="st-dot" aria-hidden="true" />
                    {statusLabel}
                  </span>
                  {item.status === "ready" && dest ? (
                    <Link to={dest.to} className="st-btn st-btn--secondary st-btn--sm">
                      {t(dest.labelKey)} →
                    </Link>
                  ) : null}
                  <button
                    type="button"
                    className="st-icon-btn"
                    aria-label={t(strings.studio.batch.removeAria, { name: item.name })}
                    onClick={() => removeItem(item)}
                  >
                    <X size={16} aria-hidden="true" />
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      ) : null}
    </section>
  );
}
