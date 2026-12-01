import { strings } from "../../consts/strings";
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { setShoppingChecked } from "../../api/planning";

const storageKey = (workspaceId: string) => `nutrition-planner.groceries.checks:${workspaceId}`;

function readChecks(workspaceId: string): Map<string, boolean> {
  try {
    const entries: unknown = JSON.parse(localStorage.getItem(storageKey(workspaceId)) ?? "[]");
    if (Array.isArray(entries)) {
      return new Map(entries.filter((entry): entry is [string, boolean] =>
        Array.isArray(entry) && typeof entry[0] === "string" && typeof entry[1] === "boolean"));
    }
  } catch { /* A failed read does not prevent online checklist edits. */ }
  return new Map();
}

function changeCheck(workspaceId: string, key: string, checked: boolean | undefined) {
  const queued = readChecks(workspaceId);
  if (checked === undefined) queued.delete(key);
  else queued.set(key, checked);
  if (queued.size > 0) localStorage.setItem(storageKey(workspaceId), JSON.stringify([...queued]));
  else localStorage.removeItem(storageKey(workspaceId));
  return queued;
}

function subscribeOnline(notify: () => void) {
  window.addEventListener("online", notify);
  window.addEventListener("offline", notify);
  return () => {
    window.removeEventListener("online", notify);
    window.removeEventListener("offline", notify);
  };
}

export function useShoppingChecks(workspaceId: string, applyCheck: (key: string, checked: boolean) => void) {
  const connectionAvailable = () => navigator.onLine;
  const online = useSyncExternalStore(subscribeOnline, connectionAvailable, () => true);
  const [queued, setQueued] = useState(() => new Map<string, boolean>());
  const [saving, setSaving] = useState<ReadonlySet<string>>(() => new Set());
  const savingKeys = useRef(new Set<string>());
  const syncing = useRef(false);
  const [error, setError] = useState<"" | typeof strings.groceries.queueError | typeof strings.groceries.queueStorageError | typeof strings.groceries.pickupError>("");

  useEffect(() => {
    if (workspaceId) setQueued(readChecks(workspaceId));
  }, [workspaceId]);

  const save = useCallback(async (key: string, checked: boolean) => {
    if (savingKeys.current.has(key)) return;
    savingKeys.current.add(key);
    setSaving(new Set(savingKeys.current));
    try {
      const saved = await setShoppingChecked({ workspaceId, lineKey: key, checked });
      applyCheck(key, saved);
      return saved;
    } finally {
      savingKeys.current.delete(key);
      setSaving(new Set(savingKeys.current));
    }
  }, [applyCheck, workspaceId]);

  const sync = useCallback(async () => {
    if (!workspaceId || !connectionAvailable() || syncing.current) return;
    syncing.current = true;
    try {
      for (const [key, desired] of readChecks(workspaceId)) {
        if (!connectionAvailable()) break;
        if (readChecks(workspaceId).get(key) !== desired) continue;
        const saved = await save(key, desired);
        if (saved === undefined) continue;
        if (readChecks(workspaceId).get(key) === desired) setQueued(changeCheck(workspaceId, key, undefined));
      }
      setError("");
    } catch {
      setError(strings.groceries.queueError);
    } finally {
      syncing.current = false;
    }
  }, [save, workspaceId]);

  useEffect(() => {
    if (online) void sync();
  }, [online, sync]);

  async function setChecked(key: string, checked: boolean) {
    if (savingKeys.current.has(key)) return;
    setError("");
    try {
      if (connectionAvailable() && !readChecks(workspaceId).has(key)) return await save(key, checked);
      setQueued(changeCheck(workspaceId, key, checked));
      if (connectionAvailable()) void sync();
      return checked;
    } catch {
      if (!connectionAvailable()) {
        try {
          setQueued(changeCheck(workspaceId, key, checked));
          return checked;
        } catch {
          setError(strings.groceries.queueStorageError);
          return;
        }
      }
      setError(strings.groceries.pickupError);
    }
  }

  return { online, queued, saving, error, setChecked, sync };
}
