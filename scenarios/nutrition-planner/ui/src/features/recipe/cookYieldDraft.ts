import type { CookingSession } from "../../api/cooking";
import { normalizeQuantity } from "../offline/actualDrafts";

export type CookYieldDraft = {
  amount: string;
  unit: string;
  recipeId: string;
  recipeRevision: string;
  methodId: string;
  startedAt: string;
  baseVersion: string;
  eventId: string;
  awaitingReceipt: boolean;
};

const maxDrafts = 20;
const prefix = (workspaceId: string) => `nooch.cook-yield.v1:${encodeURIComponent(workspaceId)}:`;
const keyFor = (workspaceId: string, sessionId: string) => prefix(workspaceId) + encodeURIComponent(sessionId);

export function readCookYieldDraft(workspaceId: string, sessionId: string): CookYieldDraft | undefined {
  try {
    const raw = localStorage.getItem(keyFor(workspaceId, sessionId));
    if (!raw || raw.length > 2048) return;
    const draft: unknown = JSON.parse(raw);
    if (typeof draft !== "object" || draft === null) return;
    if ("amount" in draft && typeof draft.amount === "string" && Boolean(draft.amount.trim()) && draft.amount.length <= 64
      && "unit" in draft && typeof draft.unit === "string" && Boolean(draft.unit)
      && "recipeId" in draft && typeof draft.recipeId === "string" && Boolean(draft.recipeId)
      && "recipeRevision" in draft && typeof draft.recipeRevision === "string" && /^[1-9]\d*$/.test(draft.recipeRevision)
      && "methodId" in draft && typeof draft.methodId === "string"
      && "startedAt" in draft && typeof draft.startedAt === "string"
      && "baseVersion" in draft && typeof draft.baseVersion === "string" && /^[1-9]\d*$/.test(draft.baseVersion)
      && "eventId" in draft && typeof draft.eventId === "string" && Boolean(draft.eventId)
      && "awaitingReceipt" in draft && typeof draft.awaitingReceipt === "boolean") return draft as CookYieldDraft;
  } catch { /* Ignore invalid or unavailable local storage. */ }
}

export function saveCookYieldDraft(workspaceId: string, sessionId: string, draft?: CookYieldDraft) {
  const key = keyFor(workspaceId, sessionId);
  try {
    if (!draft) localStorage.removeItem(key);
    else {
      const raw = JSON.stringify(draft);
      if (raw.length > 2048 || draft.amount.length > 64) return false;
      if (!localStorage.getItem(key)) {
        const keys = Array.from({ length: localStorage.length }, (_, index) => localStorage.key(index));
        if (keys.filter((entry) => entry?.startsWith(prefix(workspaceId))).length >= maxDrafts) return false;
      }
      localStorage.setItem(key, raw);
    }
    return true;
  } catch { return false; }
}

export function matchesCookSession(draft: CookYieldDraft, session: CookingSession) {
  return draft.recipeId === session.recipeId && draft.recipeRevision === session.recipeRevision.toString()
    && draft.methodId === session.methodId && draft.startedAt === session.startedAt;
}

export function matchesYieldReceipt(draft: CookYieldDraft, session: CookingSession) {
  const amount = normalizeQuantity(draft.amount.trim());
  return Boolean(amount) && session.status === "finished" && matchesCookSession(draft, session)
    && normalizeQuantity(session.actualYield) === amount && session.yieldUnit === draft.unit;
}
