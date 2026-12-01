import type { ShoppingLine, ShoppingPurchaseReview } from "../../api/planning";
import { normalizeQuantity } from "../offline/actualDrafts";
import type { PurchaseEdit } from "./ShoppingList";

export type DraftPurchaseRow = PurchaseEdit & { key: string; label: string };
export type PurchaseDraft = { reviewId: string; baseRevision: string; rows: DraftPurchaseRow[] };

const maxDraftBytes = 32_768;
const maxDraftRows = 100;
const maxDraftScopes = 10;
const draftsPrefix = (workspaceId: string) => `nutrition-planner.groceries.purchase-draft:v1:${encodeURIComponent(workspaceId)}:`;
const purchaseDraftKey = (workspaceId: string, fromDate?: string, toDate?: string) =>
  `${draftsPrefix(workspaceId)}${encodeURIComponent(fromDate ?? "")}:${encodeURIComponent(toDate ?? "")}`;

export function readPurchaseDraft(workspaceId: string, fromDate?: string, toDate?: string): PurchaseDraft | undefined {
  try {
    const raw = localStorage.getItem(purchaseDraftKey(workspaceId, fromDate, toDate));
    if (!raw || raw.length > maxDraftBytes) return;
    const value: unknown = JSON.parse(raw);
    if (!value || typeof value !== "object" || !("reviewId" in value) || typeof value.reviewId !== "string" || !value.reviewId
      || !("baseRevision" in value) || typeof value.baseRevision !== "string" || !/^-?\d+$/.test(value.baseRevision)
      || !("rows" in value) || !Array.isArray(value.rows) || !value.rows.length || value.rows.length > maxDraftRows) return;
    const rows = (value.rows as unknown[]).filter((row): row is DraftPurchaseRow =>
      typeof row === "object" && row !== null
      && "key" in row && typeof row.key === "string" && Boolean(row.key)
      && "label" in row && typeof row.label === "string"
      && "amount" in row && typeof row.amount === "string"
      && "unit" in row && typeof row.unit === "string"
      && "price" in row && typeof row.price === "string"
      && "omitted" in row && typeof row.omitted === "boolean"
    );
    if (rows.length === value.rows.length && new Set(rows.map(({ key }) => key)).size === rows.length) return { reviewId: value.reviewId, baseRevision: value.baseRevision, rows };
  } catch { /* A malformed draft cannot be used for a purchase. */ }
}

export function storePurchaseDraft(workspaceId: string, fromDate: string | undefined, toDate: string | undefined, draft?: PurchaseDraft) {
  const key = purchaseDraftKey(workspaceId, fromDate, toDate);
  try {
    if (!draft?.rows.length) localStorage.removeItem(key);
    else {
      const raw = JSON.stringify(draft);
      if (draft.rows.length > maxDraftRows || raw.length > maxDraftBytes) return false;
      if (!localStorage.getItem(key)) {
        const scopes = Array.from({ length: localStorage.length }, (_, index) => localStorage.key(index));
        if (scopes.filter((scope) => scope?.startsWith(draftsPrefix(workspaceId))).length >= maxDraftScopes) return false;
      }
      localStorage.setItem(key, raw);
    }
    return true;
  } catch { return false; }
}

export function purchaseContext(revision: bigint, lines: ShoppingLine[], draft: PurchaseDraft) {
  const relevant = draft.rows.filter(({ amount, omitted }) => amount.trim() || omitted);
  const current = new Map(lines.map((line) => [line.key, line]));
  const context = {
    revision: revision.toString(),
    items: relevant.map(({ key }) => {
      const line = current.get(key);
      return line && [line.key, line.label, line.need, line.stock, line.missing, line.manualFulfilled, line.actualQuantity, line.actualUnit, line.purchaseOmitted];
    }),
  };
  return JSON.stringify(context);
}

type PurchaseLineRequest = Readonly<{ lineKey: string; itemId: string; amount: string; unit: string; price: string; omitted: boolean }>;
export type PendingPurchase = Readonly<{ workspaceId: string; reviewId: string; lines: readonly PurchaseLineRequest[] }>;

function pendingPurchaseKey(workspaceId: string) { return `nutrition-planner.groceries.pending-purchase:${workspaceId}`; }

export function immutablePurchase(workspaceId: string, reviewId: string, lines: readonly PurchaseLineRequest[]): PendingPurchase {
  return Object.freeze({ workspaceId, reviewId, lines: Object.freeze(lines.map((line) => Object.freeze({ ...line }))) });
}

export function readPendingPurchase(workspaceId: string): PendingPurchase | undefined {
  try {
    const key = pendingPurchaseKey(workspaceId);
    const raw = localStorage.getItem(key) ?? sessionStorage.getItem(key);
    if (!raw) return undefined;
    const value = JSON.parse(raw) as Partial<PendingPurchase>;
    if (value.workspaceId !== workspaceId || typeof value.reviewId !== "string" || !value.reviewId || !Array.isArray(value.lines) || value.lines.length === 0) return undefined;
    const validLines = (value.lines as unknown[]).filter((line): line is PurchaseLineRequest =>
      typeof line === "object" && line !== null
      && "lineKey" in line && typeof line.lineKey === "string"
      && "itemId" in line && typeof line.itemId === "string"
      && "amount" in line && typeof line.amount === "string"
      && "unit" in line && typeof line.unit === "string"
      && "price" in line && typeof line.price === "string"
      && "omitted" in line && typeof line.omitted === "boolean"
    );
    return validLines.length === value.lines.length ? immutablePurchase(workspaceId, value.reviewId, validLines) : undefined;
  } catch { return undefined; }
}

export function storePendingPurchase(request: PendingPurchase) {
  const key = pendingPurchaseKey(request.workspaceId);
  const raw = JSON.stringify(request);
  try { localStorage.setItem(key, raw); }
  catch {
    try { sessionStorage.setItem(key, raw); }
    catch { return false; }
  }
  return true;
}

export function clearPendingPurchase(request: PendingPurchase) {
  const key = pendingPurchaseKey(request.workspaceId);
  function clearMatching(storage: Storage) {
    const current = JSON.parse(storage.getItem(key) ?? "null") as Partial<PendingPurchase> | null;
    if (current?.reviewId === request.reviewId) storage.removeItem(key);
  }
  try { clearMatching(localStorage); } catch { /* In-memory state remains available. */ }
  try { clearMatching(sessionStorage); } catch { /* Older browser sessions may lack storage. */ }
}

export function hasPurchaseReceipt(pending: PendingPurchase | undefined, receipt: ShoppingPurchaseReview | undefined) {
  if (!pending || receipt?.reviewId !== pending.reviewId || receipt.lines.length !== pending.lines.length) return false;
  const recorded = new Map(receipt.lines.map((line) => [line.lineKey, line]));
  return pending.lines.every((draft) => {
    const line = recorded.get(draft.lineKey);
    return line && line.itemId === draft.itemId && line.unit === draft.unit && line.price === draft.price && line.omitted === draft.omitted
      && normalizeQuantity(line.amount) === normalizeQuantity(draft.amount);
  });
}
