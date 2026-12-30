import { createWorkspaceOutbox } from "@vrooli/api-base";
import { Code, ConnectError } from "@connectrpc/connect";
import { useCallback, useEffect, useRef, useState } from "react";
import { addManualShoppingItem, type ManualShoppingInput } from "../../api/planning";
import { strings } from "../../consts/strings";
import { isOnline, normalizeQuantity } from "../offline/actualDrafts";

const copy = strings.manualGroceries;
const limit = 40;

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

const outbox = createWorkspaceOutbox<Entry>({
  namespace: "nooch.manual-shopping.v1",
  key: (entry) => entry.item.lineKey,
  accept: isEntry,
  compare: (a, b) => a.createdAt - b.createdAt || a.item.lineKey.localeCompare(b.item.lineKey),
});

function sameItem(a: ManualShoppingInput, b: ManualShoppingInput) {
  return a.lineKey === b.lineKey && a.label === b.label && a.amount === b.amount
    && a.unit === b.unit && a.aisle === b.aisle;
}

function sameEntry(a: Entry, b: Entry) {
  return a.createdAt === b.createdAt && a.status === b.status && sameItem(a.item, b.item);
}

// Only change a record that still holds the exact snapshot we acted on. A stale
// response must not resurrect a removed item or overwrite a newer pending value.
function transition(workspaceId: string, expected: Entry, allowed: Status[], status: Status) {
  const current = outbox.get(workspaceId, expected.item.lineKey);
  if (!current || current.createdAt !== expected.createdAt || !sameItem(current.item, expected.item) || !allowed.includes(current.status)) {
    return false;
  }
  outbox.put(workspaceId, { ...current, status });
  return true;
}

type ReconcileResult = { error: ErrorKey; aborted: boolean };

async function reconcileOutbox(workspaceId: string, refresh: () => Promise<unknown>, isActive: () => boolean): Promise<ReconcileResult> {
  let error: ErrorKey = "";
  while (isActive() && isOnline()) {
    const entry = outbox.list(workspaceId).find(({ status }) => status === "queued" || status === "sent");
    if (!entry) break;
    const { item } = entry;
    if (!transition(workspaceId, entry, ["queued", "sent"], "sent")) continue;
    try {
      await addManualShoppingItem(workspaceId, item);
    } catch (failure) {
      if (!isActive()) return { error: "", aborted: true };
      if (failure instanceof ConnectError && (failure.code === Code.InvalidArgument || failure.code === Code.Aborted)) {
        transition(workspaceId, entry, ["sent"], "rejected");
        continue;
      }
      error = copy.outboxRetryFailed;
      break;
    }
    if (!isActive()) return { error: "", aborted: true };
    transition(workspaceId, entry, ["sent"], "acknowledged");
  }
  if (!isActive()) return { error: "", aborted: true };
  const acknowledged = outbox.list(workspaceId).filter(({ status }) => status === "acknowledged");
  if (acknowledged.length && isOnline()) {
    try { await refresh(); }
    catch {
      return isActive() ? { error: copy.outboxRetryFailed, aborted: false } : { error: "", aborted: true };
    }
    if (!isActive()) return { error: "", aborted: true };
    for (const entry of acknowledged) {
      const current = outbox.get(workspaceId, entry.item.lineKey);
      if (current?.status === "acknowledged" && sameEntry(current, entry)) {
        outbox.remove(workspaceId, entry.item.lineKey);
      }
    }
  }
  return { error, aborted: false };
}

export function manualQuantity(amount: string) {
  const value = normalizeQuantity(amount.trim());
  return value !== "0" ? value : "";
}

type View = { workspace: string; entries: Entry[]; error: ErrorKey; syncing: boolean };
const emptyView = (workspace: string): View => ({ workspace, entries: [], error: "", syncing: false });

export function useManualShoppingOutbox(workspaceId: string, online: boolean, enabled: boolean, refresh: () => Promise<unknown>) {
  const [view, setView] = useState<View>(() => emptyView(workspaceId));
  const mounted = useRef(false);
  const workspaceRef = useRef(workspaceId);
  const enabledRef = useRef(enabled);
  const refreshRef = useRef(refresh);
  const runToken = useRef(0);
  const activeRun = useRef<{ token: number; workspace: string; rerun: boolean } | null>(null);
  workspaceRef.current = workspaceId;
  enabledRef.current = enabled;
  refreshRef.current = refresh;

  const patch = useCallback((workspace: string, changes: (current: View) => Partial<View>) => {
    setView((previous) => {
      const base = previous.workspace === workspace ? previous : emptyView(workspace);
      return { ...base, ...changes(base), workspace };
    });
  }, []);

  const cancelRun = useCallback(() => {
    runToken.current += 1;
    activeRun.current = null;
  }, []);

  const sync = useCallback(async () => {
    const workspace = workspaceId;
    if (!workspace || !enabled || !isOnline() || !mounted.current) return;
    const current = activeRun.current;
    if (current && current.token === runToken.current && current.workspace === workspace) {
      current.rerun = true;
      return;
    }
    const token = ++runToken.current;
    const run = { token, workspace, rerun: false };
    activeRun.current = run;
    const isActive = () => mounted.current && enabledRef.current && workspaceRef.current === workspace && runToken.current === token;
    patch(workspace, () => ({ syncing: true, error: "" }));
    try {
      let failure: ErrorKey = "";
      let aborted = false;
      do {
        run.rerun = false;
        const result = await reconcileOutbox(workspace, refreshRef.current, isActive);
        failure = result.error;
        aborted = result.aborted;
      } while (!aborted && !failure && isOnline() && isActive() && run.rerun);
      if (!isActive()) return;
      const entries = outbox.list(workspace);
      patch(workspace, () => ({ error: failure, entries }));
    } catch {
      if (isActive()) patch(workspace, () => ({ error: copy.outboxStorage }));
    } finally {
      if (activeRun.current === run) {
        activeRun.current = null;
        if (isActive()) patch(workspace, () => ({ syncing: false }));
      }
    }
  }, [workspaceId, enabled, patch]);

  useEffect(() => {
    mounted.current = true;
    if (!workspaceId) return () => { mounted.current = false; cancelRun(); };
    let active = true;
    function loadEntries() {
      if (!active) return;
      try {
        const entries = outbox.list(workspaceId);
        if (active) patch(workspaceId, () => ({ entries }));
      } catch {
        if (active) patch(workspaceId, () => ({ error: copy.outboxStorage }));
      }
    }
    loadEntries();
    let unsubscribe: (() => void) | undefined;
    try {
      unsubscribe = outbox.subscribe(workspaceId, loadEntries);
    } catch {
      if (active) patch(workspaceId, () => ({ error: copy.outboxStorage }));
    }
    return () => {
      active = false;
      unsubscribe?.();
      cancelRun();
      mounted.current = false;
    };
  }, [workspaceId, patch, cancelRun]);

  useEffect(() => {
    if (enabled || !workspaceId) return;
    cancelRun();
    patch(workspaceId, () => ({ syncing: false }));
  }, [enabled, workspaceId, patch, cancelRun]);

  useEffect(() => { if (online) void sync(); }, [online, sync]);

  function add(item: ManualShoppingInput, replacement?: string) {
    if (!workspaceId) return false;
    try {
      const stored = outbox.list(workspaceId);
      if (stored.some((entry) => entry.item.lineKey === item.lineKey)) return true;
      if (stored.length >= limit && !replacement) {
        patch(workspaceId, () => ({ error: copy.outboxFull }));
        return false;
      }
      const prior = replacement ? outbox.get(workspaceId, replacement) : undefined;
      if (replacement && prior?.status !== "rejected") return false;
      outbox.put(workspaceId, { item, status: "queued", createdAt: prior?.createdAt ?? Date.now() });
      if (replacement) outbox.remove(workspaceId, replacement);
      const entries = outbox.list(workspaceId);
      patch(workspaceId, () => ({ entries, error: "" }));
      if (isOnline()) void sync();
      return true;
    } catch {
      patch(workspaceId, () => ({ error: copy.outboxStorage }));
      return false;
    }
  }

  function discard(lineKey: string) {
    if (!workspaceId) return;
    try {
      const entry = outbox.get(workspaceId, lineKey);
      if (entry?.status !== "queued" && entry?.status !== "rejected") return;
      outbox.remove(workspaceId, lineKey);
      const entries = outbox.list(workspaceId);
      patch(workspaceId, () => ({ entries }));
    } catch { patch(workspaceId, () => ({ error: copy.outboxStorage })); }
  }

  const current = view.workspace === workspaceId ? view : emptyView(workspaceId);
  return { entries: current.entries, error: current.error, syncing: current.syncing, add, discard, sync };
}
