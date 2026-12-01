import { Code, ConnectError } from "@connectrpc/connect";
import { useCallback, useEffect, useRef, useState } from "react";
import { addManualShoppingItem, type ManualShoppingInput } from "../../api/planning";
import { strings } from "../../consts/strings";
import { isOnline, normalizeQuantity } from "../offline/actualDrafts";

const copy = strings.manualGroceries;
const limit = 40;
const prefix = (workspaceId: string) => `nooch.manual-shopping.v1:${encodeURIComponent(workspaceId)}:`;

type Status = "queued" | "sent" | "acknowledged" | "rejected";
type Entry = { item: ManualShoppingInput; status: Status; createdAt: number };
type ErrorKey = "" | typeof copy.outboxStorage | typeof copy.outboxFull | typeof copy.outboxRetryFailed;

function isEntry(value: unknown): value is Entry {
  if (!value || typeof value !== "object" || !("item" in value) || !("status" in value) || !("createdAt" in value)) return false;
  const item = value.item;
  if (!item || typeof item !== "object" || Array.isArray(item)) return false;
  return (value.status === "queued" || value.status === "sent" || value.status === "acknowledged" || value.status === "rejected")
    && typeof value.createdAt === "number" && Number.isFinite(value.createdAt)
    && "lineKey" in item && typeof item.lineKey === "string" && /^manual:[\w-]+$/.test(item.lineKey)
    && "label" in item && typeof item.label === "string"
    && "amount" in item && typeof item.amount === "string"
    && "unit" in item && typeof item.unit === "string"
    && "aisle" in item && typeof item.aisle === "string";
}

function readEntry(workspaceId: string, lineKey: string) {
  const raw = localStorage.getItem(prefix(workspaceId) + lineKey);
  if (!raw) return;
  try {
    const value: unknown = JSON.parse(raw);
    if (isEntry(value) && value.item.lineKey === lineKey) return value;
  } catch { /* Ignore an unreadable record without dropping other pending items. */ }
}

function readOutbox(workspaceId: string) {
  const start = prefix(workspaceId);
  const entries: Entry[] = [];
  for (let index = 0; index < localStorage.length; index += 1) {
    const key = localStorage.key(index);
    if (!key?.startsWith(start)) continue;
    const entry = readEntry(workspaceId, key.slice(start.length));
    if (entry) entries.push(entry);
  }
  return entries.sort((a, b) => a.createdAt - b.createdAt || a.item.lineKey.localeCompare(b.item.lineKey));
}

function writeEntry(workspaceId: string, entry: Entry) {
  localStorage.setItem(prefix(workspaceId) + entry.item.lineKey, JSON.stringify(entry));
}

async function reconcileOutbox(workspaceId: string, refresh: () => Promise<unknown>) {
  let error: ErrorKey = "";
  let entry: Entry | undefined;
  while (isOnline() && (entry = readOutbox(workspaceId).find(({ status }) => status === "queued" || status === "sent"))) {
    const { item } = entry;
    writeEntry(workspaceId, { ...entry, status: "sent" });
    try {
      await addManualShoppingItem(workspaceId, item);
    } catch (failure) {
      if (failure instanceof ConnectError && (failure.code === Code.InvalidArgument || failure.code === Code.Aborted)) {
        writeEntry(workspaceId, { ...entry, status: "rejected" });
        continue;
      }
      error = copy.outboxRetryFailed;
      break;
    }
    writeEntry(workspaceId, { ...entry, status: "acknowledged" });
  }
  const acknowledged = readOutbox(workspaceId).filter(({ status }) => status === "acknowledged");
  if (acknowledged.length && isOnline()) {
    try { await refresh(); }
    catch { return copy.outboxRetryFailed; }
    for (const { item } of acknowledged) {
      if (readEntry(workspaceId, item.lineKey)?.status === "acknowledged") {
        localStorage.removeItem(prefix(workspaceId) + item.lineKey);
      }
    }
  }
  return error;
}

export function manualQuantity(amount: string) {
  const value = normalizeQuantity(amount.trim());
  return value !== "0" ? value : "";
}

export function useManualShoppingOutbox(workspaceId: string, online: boolean, enabled: boolean, refresh: () => Promise<unknown>) {
  const [entries, setEntries] = useState<Entry[]>([]);
  const [error, setError] = useState<ErrorKey>("");
  const [syncing, setSyncing] = useState(false);
  const busy = useRef(false);
  const syncVersion = useRef(0);

  const sync = useCallback(async () => {
    if (!workspaceId || !enabled || !isOnline()) return;
    if (busy.current) { syncVersion.current += 1; return; }
    busy.current = true;
    setSyncing(true);
    setError("");
    try {
      let failure: ErrorKey;
      let pass: number;
      do {
        pass = syncVersion.current;
        failure = await reconcileOutbox(workspaceId, refresh);
      } while (!failure && isOnline() && pass !== syncVersion.current);
      setError(failure);
      setEntries(readOutbox(workspaceId));
    } catch {
      setError(copy.outboxStorage);
    } finally {
      busy.current = false;
      setSyncing(false);
    }
  }, [workspaceId, enabled, refresh]);

  useEffect(() => {
    if (!workspaceId) return;
    function loadEntries() {
      try { setEntries(readOutbox(workspaceId)); }
      catch { setError(copy.outboxStorage); }
    }
    loadEntries();
    function stored(event: StorageEvent) {
      if (event.key === null || event.key.startsWith(prefix(workspaceId))) loadEntries();
    }
    window.addEventListener("storage", stored);
    return () => window.removeEventListener("storage", stored);
  }, [workspaceId]);

  useEffect(() => { if (online) void sync(); }, [online, sync]);

  function add(item: ManualShoppingInput, replacement?: string) {
    if (!workspaceId) return false;
    try {
      const stored = readOutbox(workspaceId);
      if (stored.some((entry) => entry.item.lineKey === item.lineKey)) return true;
      if (stored.length >= limit && !replacement) {
        setError(copy.outboxFull);
        return false;
      }
      const prior = replacement ? readEntry(workspaceId, replacement) : undefined;
      if (replacement && prior?.status !== "rejected") return false;
      writeEntry(workspaceId, { item, status: "queued", createdAt: prior?.createdAt ?? Date.now() });
      if (replacement) localStorage.removeItem(prefix(workspaceId) + replacement);
      setEntries(readOutbox(workspaceId));
      setError("");
      if (isOnline()) void sync();
      return true;
    } catch {
      setError(copy.outboxStorage);
      return false;
    }
  }

  function discard(lineKey: string) {
    try {
      const entry = readEntry(workspaceId, lineKey);
      if (entry?.status !== "queued" && entry?.status !== "rejected") return;
      localStorage.removeItem(prefix(workspaceId) + lineKey);
      setEntries(readOutbox(workspaceId));
    } catch { setError(copy.outboxStorage); }
  }

  return { entries, error, syncing, add, discard, sync };
}
