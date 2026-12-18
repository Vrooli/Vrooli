const databaseName = "image-tools-photo-directories";
const objectStoreName = "handles";

declare global {
  interface Window {
    showDirectoryPicker?: (options: { mode: "read" | "readwrite" }) => Promise<FileSystemDirectoryHandle>;
  }
}

type ReadPermissionHandle = FileSystemDirectoryHandle & {
  queryPermission?: (descriptor: { mode: "read" }) => Promise<PermissionState>;
  requestPermission?: (descriptor: { mode: "read" }) => Promise<PermissionState>;
};

type IterableDirectoryHandle = FileSystemDirectoryHandle & {
  entries: () => AsyncIterableIterator<[string, FileSystemHandle]>;
};

type StoredDirectory = {
  key: string;
  handle: FileSystemDirectoryHandle;
};

function recordKey(libraryId: string, folderId: string): string {
  return `${libraryId}:${folderId}`;
}

function openDirectoryDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(databaseName, 1);
    request.onupgradeneeded = () => {
      const database = request.result;
      if (!database.objectStoreNames.contains(objectStoreName)) {
        database.createObjectStore(objectStoreName, { keyPath: "key" });
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error ?? new Error("Could not open local photo folder storage."));
  });
}

async function withStore(mode: IDBTransactionMode, action: (store: IDBObjectStore) => IDBRequest): Promise<unknown> {
  const database = await openDirectoryDB();
  try {
    return await new Promise<unknown>((resolve, reject) => {
      const transaction = database.transaction(objectStoreName, mode);
      const request = action(transaction.objectStore(objectStoreName));
      let result: { value: unknown } | undefined;
      request.onsuccess = () => { result = { value: request.result }; };
      request.onerror = () => reject(request.error ?? new Error("Could not access local photo folder storage."));
      transaction.onabort = () => reject(transaction.error ?? new Error("Local photo folder storage was interrupted."));
      transaction.oncomplete = () => {
        if (result) resolve(result.value);
        else reject(new Error("Local photo folder storage returned no result."));
      };
    });
  } finally {
    database.close();
  }
}

export function directoryPickerAvailable(): boolean {
  return typeof window !== "undefined"
    && typeof window.showDirectoryPicker === "function"
    && typeof indexedDB !== "undefined";
}

export async function choosePhotoDirectory(): Promise<FileSystemDirectoryHandle | null> {
  if (!directoryPickerAvailable()) return null;
  const picker = window.showDirectoryPicker;
  if (!picker) return null;
  return picker({ mode: "read" });
}

export async function choosePhotoExportDirectory(): Promise<FileSystemDirectoryHandle | null> {
  if (typeof window === "undefined" || typeof window.showDirectoryPicker !== "function") return null;
  return window.showDirectoryPicker({ mode: "readwrite" });
}

export async function rememberPhotoDirectory(libraryId: string, folderId: string, handle: FileSystemDirectoryHandle): Promise<void> {
  await withStore("readwrite", (store) => store.put({ key: recordKey(libraryId, folderId), handle } satisfies StoredDirectory));
}

export async function forgetPhotoDirectory(libraryId: string, folderId: string): Promise<void> {
  await withStore("readwrite", (store) => store.delete(recordKey(libraryId, folderId)));
}

export async function hasRememberedPhotoDirectory(libraryId: string, folderId: string): Promise<boolean> {
  const item = await withStore("readonly", (store) => store.get(recordKey(libraryId, folderId)));
  return isStoredDirectory(item);
}

async function readPermission(handle: FileSystemDirectoryHandle, request: boolean): Promise<"granted" | "denied" | "unavailable"> {
  if (!hasReadPermissionMethods(handle)) return "unavailable";
  const permissionHandle = handle;
  const descriptor: { mode: "read" } = { mode: "read" };
  const current = await permissionHandle.queryPermission?.(descriptor);
  if (current === "granted") return "granted";
  if (!request) return "denied";
  const next = await permissionHandle.requestPermission?.(descriptor);
  return next === "granted" ? "granted" : "denied";
}

export async function loadRememberedPhotoDirectory(libraryId: string, folderId: string): Promise<FileSystemDirectoryHandle | null> {
  const item = await withStore("readonly", (store) => store.get(recordKey(libraryId, folderId)));
  return isStoredDirectory(item) ? item.handle : null;
}

export async function requestPhotoDirectoryPermission(handle: FileSystemDirectoryHandle): Promise<"granted" | "denied" | "unavailable"> {
  return readPermission(handle, true);
}

function iterableDirectory(handle: FileSystemDirectoryHandle): handle is IterableDirectoryHandle {
  return "entries" in handle && typeof handle.entries === "function";
}

function hasReadPermissionMethods(handle: FileSystemDirectoryHandle): handle is ReadPermissionHandle {
  return "queryPermission" in handle && typeof handle.queryPermission === "function"
    && "requestPermission" in handle && typeof handle.requestPermission === "function";
}

function isDirectoryHandle(handle: FileSystemHandle): handle is FileSystemDirectoryHandle {
  return handle.kind === "directory" && "getDirectoryHandle" in handle && typeof handle.getDirectoryHandle === "function";
}

function isStoredDirectory(value: unknown): value is StoredDirectory {
  if (!value || typeof value !== "object" || !("key" in value) || typeof value.key !== "string" || !("handle" in value)) return false;
  const { handle } = value;
  return typeof handle === "object" && handle !== null
    && "kind" in handle && handle.kind === "directory"
    && "getDirectoryHandle" in handle && typeof handle.getDirectoryHandle === "function";
}

function isFileHandle(handle: FileSystemHandle): handle is FileSystemFileHandle {
  return handle.kind === "file" && "getFile" in handle && typeof handle.getFile === "function";
}

export async function readPhotoDirectoryFiles(handle: FileSystemDirectoryHandle, recursive: boolean, maxDepth: number): Promise<File[]> {
  if (!iterableDirectory(handle)) throw new Error("This browser cannot enumerate the remembered photo folder.");
  const files: File[] = [];
  const visit = async (directory: IterableDirectoryHandle, segments: string[]): Promise<void> => {
    for await (const [name, entry] of directory.entries()) {
      if (isDirectoryHandle(entry)) {
        if (!recursive || (maxDepth > 0 && segments.length + 1 >= maxDepth)) continue;
        if (iterableDirectory(entry)) {
          await visit(entry, [...segments, name]);
        }
        continue;
      }
      if (!isFileHandle(entry)) continue;
      const fileHandle = entry;
      const sourceFile = await fileHandle.getFile();
      const file = new File([sourceFile], sourceFile.name, { type: sourceFile.type, lastModified: sourceFile.lastModified });
      Object.defineProperty(file, "webkitRelativePath", { configurable: true, value: [handle.name, ...segments, name].join("/") });
      files.push(file);
    }
  };
  await visit(handle, []);
  return files;
}
