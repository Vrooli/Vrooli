import { Code, ConnectError } from "@connectrpc/connect";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { getShoppingPreview, setShoppingChecked, setShoppingPickup, type ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { isOnline, useOnline } from "../offline/actualDrafts";
import {
  checkAlreadyApplied, checkEvidence, readShoppingChecks, shoppingCheckKey, storeShoppingCheck,
  type CheckScope, type PickupAmount, type QueuedShoppingCheck,
} from "./shoppingCheckQueue";

const copy = strings.groceries;
type Preview = Awaited<ReturnType<typeof getShoppingPreview>>;
type QueueError = "" | typeof copy.queueError | typeof copy.queueStorageError | typeof copy.pickupError;
type Conflict = { entry: QueuedShoppingCheck; current?: ShoppingLine; revision: bigint };

export function useShoppingChecks({ workspaceId, fromDate, toDate, linkedWeek, applyCheck, applyPreview }: CheckScope & {
  linkedWeek: boolean;
  applyCheck: (key: string, checked: boolean) => void;
  applyPreview: (preview: Preview) => void;
}) {
  const online = useOnline();
  const scope = useMemo(() => linkedWeek ? { workspaceId, fromDate, toDate } : { workspaceId }, [workspaceId, fromDate, toDate, linkedWeek]);
  const storageKey = shoppingCheckKey(scope);
  const activeScope = useRef(storageKey);
  activeScope.current = storageKey;
  const [queued, setQueued] = useState(() => new Map<string, QueuedShoppingCheck>());
  const [conflicts, setConflicts] = useState<Conflict[]>([]);
  const [saving, setSaving] = useState<ReadonlySet<string>>(() => new Set());
  const savingKeys = useRef(new Set<string>());
  const syncing = useRef(new Set<string>());
  const wasOffline = useRef(!online);
  const [error, setError] = useState<QueueError>("");

  const write = useCallback(async (key: string, save: () => Promise<boolean | undefined>) => {
    if (savingKeys.current.has(key)) return;
    savingKeys.current.add(key);
    setSaving(new Set(savingKeys.current));
    try {
      return await save();
    } finally {
      savingKeys.current.delete(key);
      setSaving(new Set(savingKeys.current));
    }
  }, []);

  const sync = useCallback(async (refreshEvenWithoutPending = false) => {
    if (!workspaceId || !isOnline() || syncing.current.has(storageKey)) return;
    const pending = readShoppingChecks(scope);
    if (!refreshEvenWithoutPending && pending.size === 0) return;
    syncing.current.add(storageKey);
    const blocked: Conflict[] = [];
    const isCurrent = () => activeScope.current === storageKey && isOnline();
    const refresh = async () => {
      const preview = await getShoppingPreview({ workspaceId, fromDate, toDate, expectedRevision: -1n }, { fresh: true });
      if (isCurrent()) applyPreview(preview);
      return preview;
    };
    const discard = (entry: QueuedShoppingCheck) => {
      if (readShoppingChecks(scope).get(entry.key)?.id === entry.id) {
        setQueued(storeShoppingCheck(scope, entry.key));
      }
    };
    try {
      let preview = await refresh();
      for (const entry of pending.values()) {
        if (!isCurrent()) return;
        if (readShoppingChecks(scope).get(entry.key)?.id !== entry.id) continue;
        const current = preview.lines.find((line) => line.key === entry.key);
        if (current && checkAlreadyApplied(entry, current) &&
            (entry.pickup || current.need === "unknown" || entry.evidence === checkEvidence(current))) {
          discard(entry);
          continue;
        }
        if (!current || entry.evidence !== checkEvidence(current)) {
          blocked.push({ entry, current, revision: preview.revision });
          continue;
        }
        try {
          const result = await write(entry.key, async () => {
            const expectedPlanRevision = preview.revision;
            if (entry.pickup) {
              await setShoppingPickup({ ...entry.pickup, workspaceId, lineKey: entry.key, pickupId: entry.id,
                expectedPickupId: current.pickup?.id ?? "", expectedPlanRevision });
              return entry.checked;
            }
            return setShoppingChecked({ workspaceId, lineKey: entry.key, checked: entry.checked, expectedPlanRevision });
          });
          if (!isCurrent()) return;
          if (result === undefined) continue;
          if (entry.pickup) preview = await refresh();
          else applyCheck(entry.key, result);
          if (!isCurrent()) return;
          discard(entry);
        } catch (failure: unknown) {
          if (!isCurrent()) return;
          if (!(failure instanceof ConnectError) || failure.code !== Code.Aborted && failure.code !== Code.NotFound) throw failure;
          preview = await refresh();
          if (!isCurrent()) return;
          const latest = preview.lines.find((line) => line.key === entry.key);
          if (latest && checkAlreadyApplied(entry, latest)) discard(entry);
          else blocked.push({ entry, current: latest, revision: preview.revision });
        }
      }
      if (isCurrent()) {
        setConflicts(blocked);
        setError("");
      }
    } catch {
      if (isCurrent()) {
        setConflicts(blocked);
        setError(copy.queueError);
      }
    } finally {
      syncing.current.delete(storageKey);
    }
  }, [applyCheck, applyPreview, fromDate, toDate, scope, storageKey, workspaceId, write]);

  useEffect(() => {
    setQueued(workspaceId ? readShoppingChecks(scope) : new Map());
    setConflicts([]);
    setError("");
    function onStorage(event: StorageEvent) {
      if (!workspaceId || !event.key?.startsWith(storageKey)) return;
      setQueued(readShoppingChecks(scope));
    }
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [scope, storageKey, workspaceId]);

  useEffect(() => {
    if (!online) {
      wasOffline.current = true;
      return;
    }
    if (!workspaceId) return;
    const reconnecting = wasOffline.current;
    wasOffline.current = false;
    void sync(reconnecting);
  }, [online, sync, workspaceId]);

  function queueCheck(line: ShoppingLine, checked: boolean, revision: bigint, pickup?: PickupAmount) {
    try {
      const entry: QueuedShoppingCheck = {
        id: crypto.randomUUID(), key: line.key, label: line.label, checked, baseRevision: revision.toString(),
        evidence: checkEvidence(line), ...(pickup && { pickup }),
      };
      setQueued(storeShoppingCheck(scope, line.key, entry));
      setConflicts((previous) => previous.filter((conflict) => conflict.entry.key !== line.key));
      if (isOnline()) void sync();
      return checked;
    } catch {
      setError(copy.queueStorageError);
    }
  }

  async function setChecked(line: ShoppingLine, checked: boolean, revision: bigint) {
    if (savingKeys.current.has(line.key)) return;
    setError("");
    if (!isOnline() || readShoppingChecks(scope).has(line.key)) return queueCheck(line, checked, revision);
    try {
      return await write(line.key, async () => {
        const saved = await setShoppingChecked({ workspaceId, lineKey: line.key, checked });
        if (activeScope.current === storageKey) applyCheck(line.key, saved);
        return saved;
      });
    } catch {
      if (!isOnline()) return queueCheck(line, checked, revision);
      setError(copy.pickupError);
    }
  }

  function resolve(conflict: Conflict, apply: boolean) {
    const { entry, current, revision } = conflict;
    if (apply && !current) return;
    if (readShoppingChecks(scope).get(entry.key)?.id !== entry.id) return;
    try {
      const updated = apply && current
        ? { ...entry, id: crypto.randomUUID(), label: current.label, baseRevision: revision.toString(), evidence: checkEvidence(current) }
        : undefined;
      setQueued(storeShoppingCheck(scope, entry.key, updated));
      setConflicts((previous) => previous.filter((item) => item.entry.key !== entry.key));
      if (updated) void sync();
    } catch {
      setError(copy.queueStorageError);
    }
  }

  return { online, queued, conflicts, saving, error, setChecked, queueCheck, resolve, sync };
}
