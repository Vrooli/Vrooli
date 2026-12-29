import { useLocalSnapshot } from "../../hooks/useLocalSnapshot";
import { useCallback, useEffect, useState } from "react";
import { strings } from "../../consts/strings";

export type UseCase = "everyday" | "meetings" | "creating" | "everything";

export interface StudioConfig {
  completed: boolean;
  useCase: UseCase;
  micChecked: boolean;
  completedAt: string | null;
  durationMs: number | null;
}

export const CONFIG_KEY = "audio-tools.studio.config.v1";
export const BATCH_KEY = "audio-tools.studio.batch.v1";
export const DICTATE_NOTES_KEY = "audio-tools.studio.dictate.notes.v2";
export const SPEAK_TEXT_KEY = "audio-tools.studio.speak.text.v1";
export const DIRECT_SCRIPT_KEY = "audio-tools.studio.direct.script.v1";
export const TRANSCRIBE_LAST_KEY = "audio-tools.studio.transcribe.last.v1";
const CONFIG_EVENT = "audio-tools:studio-config";

export const DEFAULT_CONFIG: StudioConfig = {
  completed: false,
  useCase: "everyday",
  micChecked: false,
  completedAt: null,
  durationMs: null,
};

export const USE_CASE_LABEL_KEYS = {
  everyday: strings.studio.setup.usecases.everyday.title,
  meetings: strings.studio.setup.usecases.meetings.title,
  creating: strings.studio.setup.usecases.creating.title,
  everything: strings.studio.setup.usecases.everything.title,
} as const;

export function readConfig(): StudioConfig {
  try {
    const raw = window.localStorage.getItem(CONFIG_KEY);
    if (!raw) return { ...DEFAULT_CONFIG };
    const parsed = JSON.parse(raw) as Partial<StudioConfig>;
    return {
      completed: parsed.completed === true,
      useCase: isUseCase(parsed.useCase) ? parsed.useCase : DEFAULT_CONFIG.useCase,
      micChecked: parsed.micChecked === true,
      completedAt: typeof parsed.completedAt === "string" ? parsed.completedAt : null,
      durationMs: typeof parsed.durationMs === "number" ? parsed.durationMs : null,
    };
  } catch {
    return { ...DEFAULT_CONFIG };
  }
}

function isUseCase(value: unknown): value is UseCase {
  return value === "everyday" || value === "meetings" || value === "creating" || value === "everything";
}

export function writeConfig(next: StudioConfig): void {
  try {
    window.localStorage.setItem(CONFIG_KEY, JSON.stringify(next));
  } catch {
    /* storage may be unavailable in sandboxed frames; state still updates this visit */
  }
  window.dispatchEvent(new CustomEvent(CONFIG_EVENT));
}

export function useStudioConfig() {
  const [config, setConfig] = useState<StudioConfig>(() => readConfig());
  useEffect(() => {
    const refresh = () => setConfig(readConfig());
    window.addEventListener(CONFIG_EVENT, refresh);
    window.addEventListener("storage", refresh);
    return () => {
      window.removeEventListener(CONFIG_EVENT, refresh);
      window.removeEventListener("storage", refresh);
    };
  }, []);
  const update = useCallback((patch: Partial<StudioConfig>) => {
    const next = { ...readConfig(), ...patch };
    writeConfig(next);
    setConfig(next);
  }, []);
  const reset = useCallback(() => {
    writeConfig({ ...DEFAULT_CONFIG });
    setConfig({ ...DEFAULT_CONFIG });
  }, []);
  return { config, update, reset };
}

/** Only explicit edits write storage. A stale render must never write back on mount. */
export function usePersistentText(key: string, normalize?: (raw: string | null) => string | null, onStored?: () => void) {
  const { raw, read, write } = useLocalSnapshot(key, normalize);
  const [local, setLocal] = useState<{ text: string; base: typeof raw } | null>(null);
  const [saveFailed, setSaveFailed] = useState(false);
  // An unreadable snapshot is not a deletion. Keep the last readable version
  // as the edit base, including null when the writer really cleared the key.
  const [last, setLast] = useState({ key, raw });
  if (last.key !== key || (raw !== undefined && raw !== last.raw)) setLast({ key, raw });
  const base = raw === undefined && last.key === key ? last.raw : raw;
  const value = local?.text ?? base ?? "";
  const current = () => local !== null || read() === base;
  const persist = useCallback((change: Parameters<typeof write>[0]) => {
    write(change, base);
    setLocal(null);
    setSaveFailed(false);
    onStored?.();
  }, [write, base, onStored]);

  // Only retry an actual edit with a known base. A failed transfer was
  // never accepted into local state and must remain an explicit action.
  useEffect(() => {
    if (!local || base === undefined || local.base !== base) return;
    let delay = 1000;
    let timer: number;
    const retry = () => {
      window.clearTimeout(timer);
      try {
        persist(local.text || null);
      } catch {
        const latest = read();
        if (latest !== undefined && latest !== local.base) return;
        delay = Math.min(delay * 4, 60_000);
        timer = window.setTimeout(retry, delay);
      }
    };
    timer = window.setTimeout(retry, delay);
    window.addEventListener("pagehide", retry);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pagehide", retry);
    };
  }, [local, base, read, persist]);

  function save(change: string | ((previous: string) => string), requireStored = false): boolean {
    const update = (previous: string) => typeof change === "function" ? change(previous) : change;
    // Retry a temporary draft only against the version it started from.
    // A peer may have saved a different draft while storage was full.
    if (local === null || local.base === base) {
      try {
        // Only a fully persisted draft can rebase an append on the latest
        // stored text. A temporary draft includes unsaved changes, so apply
        // the append locally and let write check the snapshot before replacing.
        if (!local && typeof change === "function") {
          persist(previous => change(previous ?? "") || null);
        } else {
          persist(update(value) || null);
        }
        return true;
      } catch {
        if (!local && typeof change !== "function") {
          const latest = read();
          if (latest !== undefined && latest !== base) return false;
        }
      }
    }
    if (requireStored) {
      setSaveFailed(true);
      return false;
    }
    setLocal(previous => ({
      text: update(previous?.text ?? value),
      base: previous ? previous.base : base,
    }));
    return true;
  }
  return [value, save, current, {
    temporary: saveFailed || local !== null || raw === undefined,
    // A temporary correction can still have a saved original underneath it.
    saved: local ? local.base : base,
    conflict: local !== null && local.base !== base,
  }] as const;
}

export type BatchKind = "video" | "audio" | "documents" | "other";
export const BATCH_LIMIT = 12;

export interface BatchItem {
  id: string;
  name: string;
  kind: BatchKind;
  size: number;
  status: "sorting" | "ready" | "temporary" | "unsupported";
}

const VIDEO_EXT = /\.(mp4|mov|webm|mkv|avi|m4v)$/i;
const AUDIO_EXT = /\.(wav|mp3|m4a|ogg|flac|aac|opus|aiff?)$/i;
const DOC_EXT = /\.(pdf|docx?|txt|md|rtf|odt|pages|json|csv)$/i;

export function classifyFile(file: Pick<File, "name" | "type">): BatchKind {
  const name = file.name || "";
  const mime = (file.type || "").toLowerCase();
  if (mime.startsWith("video/") || VIDEO_EXT.test(name)) return "video";
  if (mime.startsWith("audio/") || AUDIO_EXT.test(name)) return "audio";
  if (
    mime === "application/pdf" ||
    mime.startsWith("text/") ||
    mime === "application/json" ||
    mime === "text/csv" ||
    mime.includes("word") ||
    mime.includes("document") ||
    DOC_EXT.test(name)
  ) {
    return "documents";
  }
  return "other";
}

export function itemFromFile(file: File): BatchItem {
  const kind = classifyFile(file);
  return {
    id: `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 9)}`,
    name: file.name || `Untitled ${kind}`,
    kind,
    size: file.size,
    status: kind === "other" ? "unsupported" : "sorting",
  };
}

export function loadBatchHistory(): BatchItem[] {
  try {
    const raw = window.localStorage.getItem(BATCH_KEY);
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((value: unknown): value is BatchItem => {
      if (!value || typeof value !== "object") return false;
      const item = value as Partial<BatchItem>;
      return typeof item.id === "string" && /^[a-z0-9]+-[a-z0-9]+$/.test(item.id) &&
        item.id !== "dictate-last" && item.id !== "transcribe-last" &&
        typeof item.name === "string" && typeof item.size === "number" && Number.isFinite(item.size) && item.size >= 0 &&
        typeof item.kind === "string" && ["audio", "video", "documents", "other"].includes(item.kind) &&
        (item.status === "ready" || item.status === "unsupported");
    }).slice(0, BATCH_LIMIT);
  } catch {
    return [];
  }
}

export function saveBatchHistory(items: BatchItem[]): void {
  try {
    const durable = items.filter(item => item.status === "ready" || item.status === "unsupported");
    window.localStorage.setItem(BATCH_KEY, JSON.stringify(durable.slice(0, BATCH_LIMIT)));
  } catch {
    /* ignore */
  }
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
