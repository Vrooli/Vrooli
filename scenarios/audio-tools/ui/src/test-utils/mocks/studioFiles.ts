import { vi } from "vitest";

// jsdom has no IndexedDB. This models only the Studio transaction callbacks,
// including rollback after a successful request. The browser script separately
// checks persistence, compound keys, stale revisions and downloads in Chrome.
export function installStudioFiles() {
  const files = new Map<string, unknown>();
  const key = (id: unknown) => JSON.stringify(id);
  const faults = { open: false, rollback: false };
  let ready = false;
  const close = vi.fn();
  function transaction() {
    const changes = new Map(files);
    const reads: { onsuccess?: () => void }[] = [];
    let aborted = false;
    const tx = {
      abort() { aborted = true; },
      onabort: undefined as undefined | (() => void),
      oncomplete: undefined as undefined | (() => void),
      objectStore: () => ({
        transaction: tx,
        add(value: unknown, id: unknown) {
          if (changes.has(key(id))) tx.abort();
          changes.set(key(id), value);
          return { result: id };
        },
        put(value: unknown, id: unknown) {
          changes.set(key(id), value);
          return { result: id };
        },
        get(id: unknown) {
          const req = { result: changes.get(key(id)), onsuccess: undefined };
          reads.push(req);
          return req;
        },
        getAll({ prefix }: { prefix: string }) {
          return { result: [...changes].filter(([id]) => id.startsWith(prefix)).map(([, value]) => value) };
        },
        delete(id: unknown) { changes.delete(key(id)); return {}; },
        clear() { changes.clear(); return {}; },
      }),
    };
    queueMicrotask(() => {
      for (const req of reads) req.onsuccess?.();
      if (aborted || faults.rollback) {
        faults.rollback = false;
        tx.onabort?.();
        return;
      }
      files.clear();
      for (const [id, file] of changes) files.set(id, file);
      tx.oncomplete?.();
    });
    return tx;
  }
  const db = {
    objectStoreNames: { contains: () => ready },
    createObjectStore() { ready = true; },
    transaction, close,
  };
  vi.stubGlobal("IDBKeyRange", { bound: ([scope]: string[]) => ({ prefix: "[" + key(scope) + "," }) });
  vi.stubGlobal("indexedDB", {
    open() {
      const req: {
        result: typeof db; onupgradeneeded?: () => void; onsuccess?: () => void; onerror?: () => void;
      } = { result: db };
      queueMicrotask(() => {
        if (faults.open) return req.onerror?.();
        if (!ready) req.onupgradeneeded?.();
        req.onsuccess?.();
      });
      return req;
    },
  });
  return {
    close, faults,
    write(id: unknown, value: unknown) { files.set(key(id), value); },
    read: (id: unknown) => files.get(key(id)),
  };
}
