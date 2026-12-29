import { create, fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { GetSessionRequestSchema, SaveSessionRequestSchema, SessionResponseSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { isRecord } from "./json";
import { fetchLive } from "./connectivity";

const snapshots = "nooch-read-snapshots-v1";
const getSessionProcedure = "cooking.CookingService/GetSession";
const saveSessionProcedure = "cooking.CookingService/SaveSession";
const syncTimersProcedure = "cooking.CookingService/SyncTimers";
const coverageProcedure = "nutrition.NutritionService/GetCoverage";
const retained = new Set([
  "workspace.WorkspaceService/ListWorkspaces",
  "recipe.RecipeService/GetRecipeRevision",
  "recipe.RecipeService/GetRecipe",
  "recipe.RecipeService/ListRecipes",
  getSessionProcedure,
  "cooking.CookingService/ListSessions",
  "planning.PlanningService/GetPlan",
  "planning.PlanningService/GetShoppingPreview",
  "planning.PlanningService/ListShoppingAcquisitions",
  "profile.ProfileService/GetProfile",
  coverageProcedure,
  "nutrition.NutritionService/GetRecipeCoverage",
  "inventory.InventoryService/ListEvents",
  "inventory.InventoryService/ListBatches",
]);

const cachedReadKeys = new Set<string>();
const cacheSubscribers = new Set<() => void>();
const sessionSnapshotWrites = new Map<string, Promise<void>>();
const observedHeader = "X-Nooch-Observed-At";
const restoredHeader = "X-Nooch-Restore-Boundary";
const time = () => performance.timeOrigin + performance.now();

export function subscribeCachedReads(listener: () => void) {
  cacheSubscribers.add(listener);
  return () => { cacheSubscribers.delete(listener); };
}

export function hasCachedReads() {
  return cachedReadKeys.size > 0;
}

function setCachedRead(key: string, usedSnapshot: boolean) {
  const wasUsingCache = hasCachedReads();
  if (usedSnapshot) cachedReadKeys.add(key);
  else cachedReadKeys.delete(key);
  if (wasUsingCache !== hasCachedReads()) cacheSubscribers.forEach((listener) => listener());
}

// The allowlist contains reads only. The full request, including workspace,
// revision and date range, determines which successful snapshot can be reused.
// The running clock is excluded from the retained daily coverage key.
export const fetchWithOfflineReads: typeof fetch = (input, init) => fetchRetainedRead(input, init, true);
export const fetchWithFreshReads: typeof fetch = (input, init) => fetchRetainedRead(input, init, false);

async function snapshotKey(url: URL, body: Uint8Array) {
  const digest = await crypto.subtle.digest("SHA-256", new Uint8Array(body));
  const key = new URL(url.href);
  key.searchParams.set("nooch-snapshot", Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join(""));
  return key.href;
}

function coverageSnapshotInput(bytes: Uint8Array) {
  // A cached day represents the last online assessment for that local date.
  // Clock ticks should not prevent access to that same offline snapshot.
  try {
    const payload: unknown = JSON.parse(new TextDecoder().decode(bytes));
    if (!isRecord(payload) || typeof payload.localTime !== "string" || !payload.localTime) return bytes;
    delete payload.localTime;
    return new TextEncoder().encode(JSON.stringify(payload));
  } catch {
    return bytes;
  }
}

async function writeSnapshot(cache: Cache, key: string, response: Response) {
  await cache.put(key, response);
  const keys = await cache.keys();
  await Promise.all(keys.slice(0, Math.max(0, keys.length - 96)).map((entry) => cache.delete(entry)));
}

function parseSession(json: string) {
  try { return fromJsonString(SessionResponseSchema, json, { ignoreUnknownFields: true }).session; }
  catch { return undefined; }
}

async function retainCookingSession(url: URL, procedure: string, body: Uint8Array, response: Response, startedAt: number) {
  const confirmedWrite = procedure === saveSessionProcedure;
  const requestJson = new TextDecoder().decode(body);
  const input = confirmedWrite ? fromJsonString(SaveSessionRequestSchema, requestJson) : fromJsonString(GetSessionRequestSchema, requestJson);
  const { workspaceId, sessionId } = input;
  const responseJson = await response.clone().text();
  const session = parseSession(responseJson);
  if (!workspaceId || !sessionId || session?.workspaceId !== workspaceId || session.id !== sessionId || session.version < 1n) return;
  if ("expectedVersion" in input && session.version <= input.expectedVersion) return;

  const readUrl = new URL(url.href);
  const readBody = confirmedWrite
    ? new TextEncoder().encode(toJsonString(GetSessionRequestSchema, create(GetSessionRequestSchema, { workspaceId, sessionId })))
    : body;
  if (procedure !== getSessionProcedure) readUrl.pathname = readUrl.pathname.replace(/\/(?:SaveSession|SyncTimers)$/, "/GetSession");
  const key = await snapshotKey(readUrl, readBody);
  setCachedRead(key, false);
  const observedAt = time();
  const write = async () => {
    const cache = await caches.open(snapshots);
    const previous = await cache.match(key);
    const prior = previous ? parseSession(await previous.text()) : undefined;
    const priorObservation = Number(previous?.headers.get(observedHeader) ?? 0);
    let restoreBoundary = Number(previous?.headers.get(restoredHeader) ?? 0);
    if (startedAt < restoreBoundary) return;
    if (prior && (session.startedAt !== prior.startedAt || session.version < prior.version)) {
      // A later live read may see an intentional workspace restore. Delayed
      // responses from before that read cannot restore the discarded timeline.
      if (confirmedWrite || startedAt <= priorObservation) return;
      restoreBoundary = startedAt;
    }
    await writeSnapshot(cache, key, new Response(responseJson, {
      status: response.status,
      headers: {
        "Content-Type": "application/json",
        [observedHeader]: String(Math.max(priorObservation, observedAt)),
        [restoredHeader]: String(restoreBoundary),
      },
    }));
  };
  // Order competing reads and write receipts across this page and supported
  // tabs before looking at the version already retained.
  const locks = "locks" in navigator ? navigator.locks : undefined;
  const pending = (sessionSnapshotWrites.get(key) ?? Promise.resolve()).catch(() => undefined)
    .then(async () => {
      if (locks) await locks.request(key, write);
      else await write();
    });
  sessionSnapshotWrites.set(key, pending);
  try { await pending; }
  finally { if (sessionSnapshotWrites.get(key) === pending) sessionSnapshotWrites.delete(key); }
}

async function fetchRetainedRead(input: RequestInfo | URL, init: RequestInit | undefined, allowSnapshot: boolean) {
  const body = init?.body;
  if (init?.method !== "POST" || typeof input !== "string" || !(typeof body === "string" || ArrayBuffer.isView(body)) ||
    typeof caches === "undefined" || typeof window === "undefined") {
    return fetchLive(input, init);
  }
  const url = new URL(input, window.location.href);
  const procedure = url.pathname.split("/vrooli.nutrition_planner.v1.").at(-1);
  const isRead = procedure !== undefined && retained.has(procedure);
  const retainsSession = procedure === getSessionProcedure || procedure === saveSessionProcedure || procedure === syncTimersProcedure;
  if ((!isRead && !retainsSession) || url.origin !== window.location.origin) {
    return fetchLive(input, init);
  }

  const bytes = typeof body === "string" ? new TextEncoder().encode(body) : new Uint8Array(body.buffer, body.byteOffset, body.byteLength);
  const keyBytes = procedure === coverageProcedure ? coverageSnapshotInput(bytes) : bytes;
  const startedAt = time();
  let response: Response;
  try {
    response = await fetchLive(input, init);
  } catch (error) {
    if (!isRead || !allowSnapshot || init.signal?.aborted) throw error;
    // Browsers can report an active network interface while this API is
    // unreachable. Reuse an exact snapshot only after a fetch failure.
    const cached = await snapshotKey(url, keyBytes).then(async (key) => {
      const cachedResponse = await (await caches.open(snapshots)).match(key);
      return cachedResponse ? { key, cachedResponse } : undefined;
    }).catch(() => undefined);
    if (cached && !init.signal?.aborted) {
      setCachedRead(cached.key, true);
      return cached.cachedResponse;
    }
    throw error;
  }

  if (response.ok && response.headers.get("Content-Type")?.includes("application/json")) {
    try {
      if (retainsSession) {
        await retainCookingSession(url, procedure, bytes, response, startedAt);
        return response;
      }
      const key = await snapshotKey(url, keyBytes);
      setCachedRead(key, false);
      // Connect releases its request signal after parsing the network body.
      // Detach the snapshot bytes before returning the original response.
      const snapshot = new Response(await response.clone().arrayBuffer(), {
        status: response.status,
        headers: { "Content-Type": "application/json" },
      });
      void caches.open(snapshots).then((cache) => writeSnapshot(cache, key, snapshot))
        .catch(() => { /* Storage availability never affects an online read. */ });
    } catch { /* Keep the original response available to Connect. */ }
  }
  return response;
}
