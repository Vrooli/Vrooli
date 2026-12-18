const DATABASE = "vrooli-frame-local-media";
const STORE = "photos";
const VERSION = 1;

function openDatabase() {
  if (!globalThis.indexedDB) return Promise.reject(new Error("local_storage_unavailable"));
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DATABASE, VERSION);
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains(STORE)) db.createObjectStore(STORE, { keyPath: "id" });
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error ?? new Error("local_storage_open_failed"));
    request.onblocked = () => reject(new Error("local_storage_upgrade_blocked"));
  });
}

function transaction(mode, operation) {
  return openDatabase().then((db) => new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, mode);
    const request = operation(tx.objectStore(STORE));
    let result;
    request.onsuccess = () => { result = request.result; };
    request.onerror = () => { db.close(); reject(request.error ?? new Error("local_storage_operation_failed")); };
    tx.oncomplete = () => { db.close(); resolve(result); };
    tx.onerror = () => { db.close(); reject(tx.error ?? new Error("local_storage_transaction_failed")); };
    tx.onabort = () => { db.close(); reject(tx.error ?? new Error("local_storage_transaction_aborted")); };
  }));
}

export const frameStore = Object.freeze({
  list: () => transaction("readonly", (store) => store.getAll()).then((items) => items.sort((a, b) => a.addedAt - b.addedAt)),
  put: (photo) => transaction("readwrite", (store) => store.put(photo)),
  putMany: (photos) => {
    if (!Array.isArray(photos) || photos.length === 0) return Promise.resolve();
    return openDatabase().then((db) => new Promise((resolve, reject) => {
      let tx;
      try {
        tx = db.transaction(STORE, "readwrite");
        const store = tx.objectStore(STORE);
        for (const photo of photos) store.put(photo);
      } catch (error) {
        try { tx?.abort(); } catch { /* It may already be inactive. */ }
        db.close();
        reject(error instanceof Error ? error : new Error("local_storage_operation_failed"));
        return;
      }
      tx.oncomplete = () => { db.close(); resolve(); };
      tx.onerror = () => { db.close(); reject(tx.error ?? new Error("local_storage_transaction_failed")); };
      tx.onabort = () => { db.close(); reject(tx.error ?? new Error("local_storage_transaction_aborted")); };
    }));
  },
  remove: (id) => transaction("readwrite", (store) => store.delete(id)),
});
