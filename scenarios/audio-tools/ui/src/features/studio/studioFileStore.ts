/** Local-only blob store for batch handoff and draft recordings.
 * Files never leave the browser; IndexedDB keeps them across route changes
 * and reloads. Falls back to an in-memory map when IndexedDB is unavailable. */

const DB_NAME = "audio-tools-studio";
const STORE = "files";
export const LAST_DICTATION = "dictate-last";
export type StudioRecording = { file: File; revision?: string; result?: { text: string; trace: string } };
const memory = new Map<string, StudioRecording>();
const writes = new WeakMap<StudioRecording, Promise<boolean>>();

// A restored in-memory file may still be waiting for its first commit.
export function recordingSaved(recording: StudioRecording): Promise<boolean> {
  return writes.get(recording) ?? Promise.resolve(true);
}

function openDb(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    if (typeof indexedDB === "undefined") {
      reject(new Error("IndexedDB unavailable"));
      return;
    }
    const request = indexedDB.open(DB_NAME, 1);
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains(STORE)) db.createObjectStore(STORE);
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(new Error("Could not open local file store"));
  });
}

export async function withStudioFiles<T>(mode: IDBTransactionMode, run: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await openDb();
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE, mode);
      const request = run(tx.objectStore(STORE));
      // A successful request can still be rolled back before commit.
      tx.oncomplete = () => resolve(request.result);
      tx.onabort = () => reject(tx.error ?? new Error("Local file transaction aborted"));
    });
  } finally {
    db.close();
  }
}

export function putStudioRecording(id: string, recording: StudioRecording): Promise<boolean> {
  memory.set(id, recording);
  const committed = withStudioFiles("readwrite", store => store.put(recording, id)).then(() => true, () => false);
  writes.set(recording, committed);
  return committed;
}

export function putStudioFile(id: string, file: File): Promise<boolean> {
  return putStudioRecording(id, { file });
}

// A removal applies only to the recording shown when it was confirmed.
// A newer take in another tab must survive even if the filenames match.
export function saveDictationAudio(file: File): StudioRecording {
  const take = { file, revision: newRevision() };
  void putStudioRecording(LAST_DICTATION, take).then(saved => {
    // A committed take can be restored from the shared store. Keeping it in
    // this tab's fallback would mask replacements or removals in another tab.
    if (saved && memory.get(LAST_DICTATION) === take) memory.delete(LAST_DICTATION);
  });
  return take;
}

function newRevision() {
  return crypto.getRandomValues(new Uint32Array(4)).join("-");
}

function removalChannel() {
  try { return new BroadcastChannel("audio-tools:dictation-removed"); }
  catch { return null; } // Reload still reads the committed state.
}

export function watchRemovedDictation(onRemoved: (revision: string) => void) {
  const channel = removalChannel();
  if (channel) channel.onmessage = ({ data }) => {
    if (typeof data === "string") onRemoved(data);
  };
  return () => channel?.close();
}

type Removal = "temporary" | "changed" | "removed" | "failed";
export async function removeDictationAudio(take: StudioRecording): Promise<Removal> {
  if (!await recordingSaved(take)) {
    if (memory.get(LAST_DICTATION) === take) memory.delete(LAST_DICTATION);
    return "temporary";
  }
  if (!take.revision) return "failed";
  try {
    const stored: unknown = await withStudioFiles("readwrite", store => {
      const request = store.get(LAST_DICTATION);
      request.onsuccess = () => {
        if (decodeRecording(LAST_DICTATION, request.result)?.revision === take.revision) store.delete(LAST_DICTATION);
      };
      return request;
    });
    if (stored && decodeRecording(LAST_DICTATION, stored)?.revision !== take.revision) return "changed";
  } catch {
    return "failed";
  }
  const channel = removalChannel();
  channel?.postMessage(take.revision);
  channel?.close();
  return "removed";
}

function decodeRecording(id: string, value: unknown): StudioRecording | null {
  if (value instanceof File) return { file: value };
  if (value instanceof Blob) return { file: new File([value], id, { type: value.type }) };
  if (!value || typeof value !== "object" || !("file" in value) || !(value.file instanceof File)) return null;
  const recording: StudioRecording = { file: value.file };
  if ("revision" in value && typeof value.revision === "string") recording.revision = value.revision;
  const result = "result" in value ? value.result : undefined;
  if (result && typeof result === "object" && "text" in result && typeof result.text === "string"
      && "trace" in result && typeof result.trace === "string") {
    recording.result = { text: result.text, trace: result.trace };
  }
  return recording;
}

async function readRecording(id: string): Promise<StudioRecording | null> {
  if (id === LAST_DICTATION) {
    let recording: StudioRecording | null = null;
    try {
      await withStudioFiles("readwrite", store => {
        const request = store.get(id);
        request.onsuccess = () => {
          recording = decodeRecording(id, request.result);
          // Give old files a stable identity atomically. Filename, size and
          // modification time cannot distinguish concurrent recordings.
          if (recording && !recording.revision) {
            recording.revision = newRevision();
            store.put(recording, id);
          }
        };
        return request;
      });
      return recording;
    } catch {
      // If the migration rolled back, preserve playback but never permit a
      // deletion based on an uncommitted revision.
    }
  }
  return decodeRecording(id, await withStudioFiles("readonly", store => store.get(id)));
}

export async function getStudioRecording(id: string): Promise<StudioRecording | null> {
  const cached = memory.get(id);
  if (cached) return cached;
  const found = await readRecording(id).catch(() => null);
  return memory.get(id) ?? found;
}

export async function getStudioFile(id: string): Promise<File | null> {
  return (await getStudioRecording(id))?.file ?? null;
}

export async function deleteStudioFile(id: string): Promise<void> {
  memory.delete(id);
  try {
    await withStudioFiles("readwrite", (store) => store.delete(id));
  } catch {
    /* ignore */
  }
}

export async function clearStudioFiles(): Promise<void> {
  memory.clear();
  try {
    await withStudioFiles("readwrite", (store) => store.clear());
  } catch {
    /* ignore */
  }
}
