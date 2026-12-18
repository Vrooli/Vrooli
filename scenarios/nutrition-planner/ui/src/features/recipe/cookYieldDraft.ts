import type { CookingSession } from "../../api/cooking";
import { normalizeQuantity } from "../offline/actualDrafts";

type CookSessionIdentity = {
  recipeId: string;
  recipeRevision: string;
  methodId: string;
  startedAt: string;
};

export type CookYieldDraft = CookSessionIdentity & {
  amount: string;
  unit: string;
  baseVersion: string;
  eventId: string;
  awaitingReceipt: boolean;
};

export type CookRawUseDraft = CookSessionIdentity & {
  amounts: string[];
  awaitingReceipt: boolean;
  reviewToken?: string;
};

const maxDrafts = 20;
const prefix = (workspaceId: string) => `nooch.cook-yield.v1:${encodeURIComponent(workspaceId)}:`;
const keyFor = (workspaceId: string, sessionId: string) => prefix(workspaceId) + encodeURIComponent(sessionId);

export function readCookYieldDraft(workspaceId: string, sessionId: string): CookYieldDraft | undefined {
  try {
    const raw = localStorage.getItem(keyFor(workspaceId, sessionId));
    if (!raw || raw.length > 2048) return;
    const draft: unknown = JSON.parse(raw);
    if (!isRecord(draft)) return;
    if ("amount" in draft && typeof draft.amount === "string" && Boolean(draft.amount.trim()) && draft.amount.length <= 64
      && "unit" in draft && typeof draft.unit === "string" && Boolean(draft.unit)
      && "recipeId" in draft && typeof draft.recipeId === "string" && Boolean(draft.recipeId)
      && "recipeRevision" in draft && typeof draft.recipeRevision === "string" && /^[1-9]\d*$/.test(draft.recipeRevision)
      && "methodId" in draft && typeof draft.methodId === "string"
      && "startedAt" in draft && typeof draft.startedAt === "string"
      && "baseVersion" in draft && typeof draft.baseVersion === "string" && /^[1-9]\d*$/.test(draft.baseVersion)
      && "eventId" in draft && typeof draft.eventId === "string" && Boolean(draft.eventId)
      && "awaitingReceipt" in draft && typeof draft.awaitingReceipt === "boolean") {
      return {
        amount: draft.amount,
        unit: draft.unit,
        recipeId: draft.recipeId,
        recipeRevision: draft.recipeRevision,
        methodId: draft.methodId,
        startedAt: draft.startedAt,
        baseVersion: draft.baseVersion,
        eventId: draft.eventId,
        awaitingReceipt: draft.awaitingReceipt,
      };
    }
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

export function cookSessionIdentity(session: CookingSession): CookSessionIdentity {
  return {
    recipeId: session.recipeId, recipeRevision: session.recipeRevision.toString(),
    methodId: session.methodId, startedAt: session.startedAt,
  };
}

export function matchesCookSession(draft: CookSessionIdentity, session: CookingSession) {
  return draft.recipeId === session.recipeId && draft.recipeRevision === session.recipeRevision.toString()
    && draft.methodId === session.methodId && draft.startedAt === session.startedAt;
}

const rawUseKey = (workspaceId: string, sessionId: string) => "nooch.cook-raw.v1:" + encodeURIComponent(workspaceId) + ":" + encodeURIComponent(sessionId);
const rawUseSizeLimit = 32_768;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function readCookRawUseDraft(workspaceId: string, session: CookingSession): CookRawUseDraft | undefined {
  try {
    const raw = localStorage.getItem(rawUseKey(workspaceId, session.id));
    if (!raw || raw.length > rawUseSizeLimit) return;
    const draft: unknown = JSON.parse(raw);
    if (!isRecord(draft) || !Array.isArray(draft.amounts) || typeof draft.awaitingReceipt !== "boolean") return;
    const amounts = draft.amounts.filter((amount): amount is string => typeof amount === "string" && amount.length <= 64);
    if (amounts.length !== draft.amounts.length) return;
    const identity = cookSessionIdentity(session);
    if (draft.recipeId !== identity.recipeId || draft.recipeRevision !== identity.recipeRevision || draft.methodId !== identity.methodId
      || draft.startedAt !== identity.startedAt) return;
    const reviewToken = typeof draft.reviewToken === "string" && draft.reviewToken.length <= 256 ? draft.reviewToken : undefined;
    return { ...identity, amounts, awaitingReceipt: draft.awaitingReceipt, reviewToken };
  } catch { /* Ignore malformed data or unavailable local storage. */ }
}

export function saveCookRawUseDraft(workspaceId: string, sessionId: string, draft?: CookRawUseDraft) {
  const key = rawUseKey(workspaceId, sessionId);
  try {
    if (!draft) localStorage.removeItem(key);
    else {
      const raw = JSON.stringify(draft);
      if (raw.length > rawUseSizeLimit) return false;
      localStorage.setItem(key, raw);
    }
    return true;
  } catch { return false; }
}

export function matchesYieldReceipt(draft: CookYieldDraft, session: CookingSession) {
  const amount = normalizeQuantity(draft.amount.trim());
  return Boolean(amount) && session.status === "finished" && matchesCookSession(draft, session)
    && normalizeQuantity(session.actualYield) === amount && session.yieldUnit === draft.unit;
}
