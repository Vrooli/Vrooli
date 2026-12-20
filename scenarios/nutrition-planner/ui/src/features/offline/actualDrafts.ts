import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useState, useSyncExternalStore } from "react";

import type { InventoryAmountMode } from "../../api/inventory";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

type StockDetails = {
  itemId: string;
  lotId: string;
  amount: string;
  amountMode: InventoryAmountMode;
  expression: string;
  storage: string;
  bestBeforeDate: string;
  useSoon: boolean;
  unit: string;
};

type LocalReceipt = { receiptUnconfirmed?: boolean };

export type StockDraft = StockDetails & {
  id: string;
  kind: "stock";
  workspaceId: string;
  baseEventId: string;
  matchingEventIds: string[];
} & LocalReceipt;

export type PortionState = { recipeId: string; recipeRevision: string; quantity: string; remainingQuantity: string };

export type PortionDraft = PortionState & {
  id: string;
  kind: "portion";
  workspaceId: string;
  date: string;
  slotName: string;
  recipeName: string;
  plannedQuantity: string;
  planRevision: string;
  previous: PortionState | null;
  undo: boolean;
  /** When the person logged it (device offset), so an offline log keeps its eaten time. */
  loggedAt?: string;
  /** A stated local minute after midnight the meal was eaten. */
  eatenMinute?: number;
} & LocalReceipt;

export type ActualDraft = StockDraft | PortionDraft;

const MAX_DRAFTS = 20;
const MAX_DRAFT_SIZE = 8192;
type DraftError = "" | typeof strings.actualDrafts["draftsUnavailable" | "capacity" | "invalidDraft" | "saveFailed" | "removeFailed"];
const prefix = (workspaceId: string, kind: ActualDraft["kind"]) =>
  `nooch.actual-drafts.v1:${encodeURIComponent(workspaceId)}:${kind}:`;
const draftKey = (draft: ActualDraft) => prefix(draft.workspaceId, draft.kind) + draft.id;

function hasTextFields(value: Record<string, unknown>, fields: string[]) {
  return fields.every((field) => typeof value[field] === "string");
}

function isObject(value: unknown): value is Record<string, unknown> {
  return Boolean(value && typeof value === "object" && !Array.isArray(value));
}

export function normalizeQuantity(value: string) {
  if (!/^\d+(\.\d+)?$/.test(value)) return "";
  const [whole = "", fraction = ""] = value.split(".");
  const integer = whole.replace(/^0+(?=\d)/, "");
  const decimal = fraction.replace(/0+$/, "");
  return decimal ? `${integer}.${decimal}` : integer;
}

function isPortionState(value: unknown): value is PortionState {
  return isObject(value) && typeof value.recipeId === "string" && Boolean(value.recipeId)
    && typeof value.recipeRevision === "string" && /^[1-9]\d*$/.test(value.recipeRevision)
    && typeof value.quantity === "string" && Boolean(normalizeQuantity(value.quantity)) && normalizeQuantity(value.quantity) !== "0"
    && typeof value.remainingQuantity === "string" && Boolean(normalizeQuantity(value.remainingQuantity));
}

function isInventoryAmountMode(value: unknown): value is InventoryAmountMode {
  return value === "exact" || value === "estimated" || value === "qualitative" || value === "out" || value === "unknown";
}

function isStockDraft(value: Record<string, unknown>): value is StockDraft {
  return value.kind === "stock" && hasTextFields(value, ["id", "workspaceId", "lotId", "baseEventId", "itemId", "amount", "expression", "bestBeforeDate", "unit", "storage"])
    && typeof value.useSoon === "boolean" && isInventoryAmountMode(value.amountMode)
    && Array.isArray(value.matchingEventIds) && value.matchingEventIds.every((id) => typeof id === "string")
    && (value.receiptUnconfirmed === undefined || typeof value.receiptUnconfirmed === "boolean");
}

function isPortionDraft(value: Record<string, unknown>): value is PortionDraft {
  return value.kind === "portion" && hasTextFields(value, ["id", "workspaceId", "date", "slotName", "recipeName", "plannedQuantity", "planRevision"])
    && /^\d{4}-\d{2}-\d{2}$/.test(String(value.date))
    && /^[1-9]\d*$/.test(String(value.planRevision))
    && typeof value.undo === "boolean"
    && (value.previous === null ? !value.undo : isPortionState(value.previous))
    && (value.receiptUnconfirmed === undefined || typeof value.receiptUnconfirmed === "boolean")
    && isPortionState(value);
}

function parseDraft(raw: string | null, key: string): ActualDraft | undefined {
  if (!raw || raw.length > MAX_DRAFT_SIZE) return;
  try {
    const value: unknown = JSON.parse(raw);
    if (!isObject(value) || typeof value.workspaceId !== "string" || !value.workspaceId || typeof value.id !== "string" || !value.id
      || (value.kind !== "stock" && value.kind !== "portion") || prefix(value.workspaceId, value.kind) + value.id !== key
      || value.receiptUnconfirmed !== undefined && typeof value.receiptUnconfirmed !== "boolean") return;
    if (value.kind === "stock") {
      if (isStockDraft(value)) return value;
    } else if (isPortionDraft(value)) {
      return value;
    }
  } catch { /* Ignore malformed drafts left by invalid or interrupted browser storage. */ }
}

function readDrafts(workspaceId: string, kind: ActualDraft["kind"]) {
  const keyPrefix = prefix(workspaceId, kind);
  const output: ActualDraft[] = [];
  for (let i = 0; i < localStorage.length; i += 1) {
    const key = localStorage.key(i);
    if (!key?.startsWith(keyPrefix)) continue;
    const entry = parseDraft(localStorage.getItem(key), key);
    if (entry) output.push(entry);
  }
  return output;
}

function subscribeOnline(notify: () => void) {
  window.addEventListener("online", notify);
  window.addEventListener("offline", notify);
  return () => {
    window.removeEventListener("online", notify);
    window.removeEventListener("offline", notify);
  };
}

export const isOnline = () => navigator.onLine;

export function useOnline() {
  return useSyncExternalStore(subscribeOnline, isOnline, () => true);
}

export function connectionFailed(error: unknown) {
  return !isOnline() || error instanceof TypeError || error instanceof ConnectError &&
    (error.code === Code.Unavailable || error.cause instanceof TypeError);
}

export function useActualDrafts<K extends ActualDraft["kind"]>(workspaceId: string, kind: K) {
  type Draft = Extract<ActualDraft, { kind: K }>;
  const { t } = useTranslation();
  const online = useOnline();
  const [drafts, setDrafts] = useState<ActualDraft[]>([]);
  const [error, setError] = useState<DraftError>("");

  useEffect(() => {
    const read = () => {
      try {
        setDrafts(workspaceId ? readDrafts(workspaceId, kind) : []);
      } catch {
        setError(strings.actualDrafts.draftsUnavailable);
      }
    };
    read();
    const onStorage = (event: StorageEvent) => {
      if (event.key === null || event.key.startsWith(prefix(workspaceId, kind))) read();
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [workspaceId, kind]);

  function save(draft: Draft) {
    try {
      const key = draftKey(draft);
      const current = readDrafts(workspaceId, kind);
      if (!localStorage.getItem(key) && current.length >= MAX_DRAFTS) {
        setError(strings.actualDrafts.capacity);
        return false;
      }
      const raw = JSON.stringify(draft);
      if (draft.workspaceId !== workspaceId || draft.kind !== kind || !parseDraft(raw, key)) {
        setError(strings.actualDrafts.invalidDraft);
        return false;
      }
      localStorage.setItem(key, raw);
      setDrafts(readDrafts(workspaceId, kind));
      setError("");
      return true;
    } catch {
      setError(strings.actualDrafts.saveFailed);
      return false;
    }
  }

  function remove(draft: ActualDraft) {
    try {
      localStorage.removeItem(draftKey(draft));
      setDrafts(readDrafts(workspaceId, kind));
      setError("");
    } catch {
      setError(strings.actualDrafts.removeFailed);
    }
  }

  return {
    drafts: drafts.filter((draft): draft is Draft => draft.workspaceId === workspaceId && draft.kind === kind),
    error: error ? t(error, { limit: MAX_DRAFTS }) : "",
    online,
    save,
    remove,
  };
}

export function isPending(draft: ActualDraft) {
  const key = draftKey(draft);
  return Boolean(parseDraft(localStorage.getItem(key), key));
}

export function withDraftLock(draft: ActualDraft, action: () => Promise<void>) {
  // Older browsers and insecure origins may omit Web Locks.
  const locks: unknown = Reflect.get(navigator, "locks");
  const request = isObject(locks) ? Reflect.get(locks, "request") : undefined;
  return typeof request === "function"
    ? Promise.resolve(Reflect.apply(request, locks, [draftKey(draft), action])).then(() => undefined)
    : action();
}
