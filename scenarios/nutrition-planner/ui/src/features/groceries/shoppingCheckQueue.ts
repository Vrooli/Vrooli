import type { ShoppingLine } from "../../api/planning";

export type PickupAmount = { amount: string; unit: string };

export type QueuedShoppingCheck = {
  id: string;
  key: string;
  label: string;
  checked: boolean;
  baseRevision: string;
  evidence: string;
  pickup?: PickupAmount;
};

export type CheckScope = { workspaceId: string; fromDate?: string; toDate?: string };

const maxEntries = 100;
const maxStoredLength = 160_000;
const maxEntryLength = 1_600;
const legacyKey = (workspaceId: string) => `nutrition-planner.groceries.checks:${workspaceId}`;

export function shoppingCheckKey({ workspaceId, fromDate, toDate }: CheckScope) {
  return `nooch.groceries.checks.v2:${JSON.stringify([workspaceId, fromDate, toDate])}:`;
}

export function checkEvidence(line: ShoppingLine) {
  return JSON.stringify([line.need, line.missing, line.pickupAmount, line.pickupUnit, line.haveThis, line.pickup?.id]);
}

export function checkAlreadyApplied(entry: QueuedShoppingCheck, line: ShoppingLine) {
  if (!entry.pickup) return !line.pickup && line.checked === entry.checked;
  if (!entry.checked) return !line.pickup;
  return line.pickup?.id === entry.id || line.pickup?.amount === entry.pickup.amount && line.pickup.unit === entry.pickup.unit;
}

function parseRecords(key: string): unknown[] {
  try {
    const text = localStorage.getItem(key);
    if (!text || text.length > maxStoredLength) return [];
    const value: unknown = JSON.parse(text);
    return Array.isArray(value) ? value : [];
  } catch {
    return [];
  }
}

function isPickup(value: unknown): value is PickupAmount {
  return Boolean(value && typeof value === "object" &&
    "amount" in value && typeof value.amount === "string" && /^\d+(?:\.\d+)?$/.test(value.amount) &&
    "unit" in value && typeof value.unit === "string" && value.unit.length <= 24);
}

function isEntry(value: unknown): value is QueuedShoppingCheck {
  return Boolean(value && typeof value === "object" &&
    "id" in value && typeof value.id === "string" &&
    "key" in value && typeof value.key === "string" &&
    "label" in value && typeof value.label === "string" &&
    "checked" in value && typeof value.checked === "boolean" &&
    "baseRevision" in value && typeof value.baseRevision === "string" &&
    "evidence" in value && typeof value.evidence === "string" &&
    (!("pickup" in value) || isPickup(value.pickup)));
}

function readLegacy(scope: CheckScope) {
  return parseRecords(legacyKey(scope.workspaceId)).filter((entry): entry is [string, boolean] =>
    Array.isArray(entry) && typeof entry[0] === "string" && typeof entry[1] === "boolean");
}

export function readShoppingChecks(scope: CheckScope) {
  const pending = new Map<string, QueuedShoppingCheck>();
  for (const [key, checked] of readLegacy(scope).slice(0, maxEntries)) {
    pending.set(key, { id: `legacy:${key}`, key, label: key, checked, evidence: "", baseRevision: "" });
  }
  const prefix = shoppingCheckKey(scope);
  try {
    for (let index = 0; index < localStorage.length; index++) {
      const key = localStorage.key(index);
      if (!key?.startsWith(prefix)) continue;
      const raw = localStorage.getItem(key);
      if (!raw || raw.length > maxEntryLength) continue;
      try {
        const entry: unknown = JSON.parse(raw);
        if (isEntry(entry) && key === prefix + entry.key) pending.set(entry.key, entry);
      } catch { /* Malformed rows do not prevent the other drafts from opening. */ }
    }
  } catch {
    return pending;
  }
  return pending;
}

export function storeShoppingCheck(scope: CheckScope, key: string, entry?: QueuedShoppingCheck) {
  const storageKey = shoppingCheckKey(scope) + key;
  if (entry) {
    const records = readShoppingChecks(scope);
    if (!records.has(key) && records.size >= maxEntries) throw new Error("Shopping checklist queue is full");
    const serialized = JSON.stringify(entry);
    if (serialized.length > maxEntryLength) throw new Error("Shopping checklist queue entry is too large");
    localStorage.setItem(storageKey, serialized);
  } else {
    localStorage.removeItem(storageKey);
  }
  const legacy = readLegacy(scope);
  if (legacy.some(([lineKey]) => lineKey === key)) {
    const remaining = legacy.filter(([lineKey]) => lineKey !== key);
    if (remaining.length > 0) localStorage.setItem(legacyKey(scope.workspaceId), JSON.stringify(remaining));
    else localStorage.removeItem(legacyKey(scope.workspaceId));
  }
  return readShoppingChecks(scope);
}
