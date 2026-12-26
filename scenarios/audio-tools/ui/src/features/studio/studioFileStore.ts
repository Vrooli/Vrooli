/** Local-only blob store for batch handoff and draft recordings.
 * Files never leave the browser; IndexedDB keeps them across route changes
 * and reloads. Falls back to an in-memory map when IndexedDB is unavailable. */

const DB_NAME = "audio-tools-studio";
const STORE = "files";
const memory = new Map<string, File>();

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

function withStore<T>(mode: IDBTransactionMode, run: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return openDb().then((db) => new Promise<T>((resolve, reject) => {
    const tx = db.transaction(STORE, mode);
    const request = run(tx.objectStore(STORE));
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(new Error("Local file store request failed"));
    tx.oncomplete = () => db.close();
    tx.onerror = () => db.close();
  }));
}

export async function putStudioFile(id: string, file: File): Promise<void> {
  memory.set(id, file);
  try {
    await withStore("readwrite", (store) => store.put(file, id));
  } catch {
    /* memory copy still serves handoff in this visit */
  }
}

export async function getStudioFile(id: string): Promise<File | null> {
  const cached = memory.get(id);
  if (cached) return cached;
  try {
    const value = await withStore<Blob | File | undefined>("readonly", (store) => store.get(id) as IDBRequest<Blob | File | undefined>);
    if (value instanceof File) {
      memory.set(id, value);
      return value;
    }
    if (value instanceof Blob) {
      const file = new File([value], id, { type: value.type });
      memory.set(id, file);
      return file;
    }
    return null;
  } catch {
    return null;
  }
}

export async function deleteStudioFile(id: string): Promise<void> {
  memory.delete(id);
  try {
    await withStore("readwrite", (store) => store.delete(id));
  } catch {
    /* ignore */
  }
}

export async function clearStudioFiles(): Promise<void> {
  memory.clear();
  try {
    await withStore("readwrite", (store) => store.clear());
  } catch {
    /* ignore */
  }
}
