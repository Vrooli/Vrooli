import { createClient } from "@connectrpc/connect";
import { CookingService, type CookingSession, type Timer } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { freshTransport, transport, type ReadOptions } from "./client";

const client = createClient(CookingService, transport);
const freshClient = createClient(CookingService, freshTransport);
export type { CookingSession, Timer };

export async function syncCookingTimers(workspaceId: string, sessionId: string): Promise<{ session: CookingSession; serverNow: string }> {
  const response = await freshClient.syncTimers({ workspaceId, sessionId });
  if (!response.session || !response.serverNow) throw new Error("The API returned no timer clock sample.");
  return { session: response.session, serverNow: response.serverNow };
}

export async function startCookingSession(input: { workspaceId: string; sessionId: string; recipeId: string; recipeRevision: bigint; methodId: string; scale: string }): Promise<CookingSession> {
  const response = await client.startSession(input);
  if (!response.session) throw new Error("The API returned no cooking session.");
  return response.session;
}

export async function getCookingSession(workspaceId: string, sessionId: string, options?: ReadOptions): Promise<CookingSession> {
  const response = await (options?.fresh ? freshClient : client).getSession({ workspaceId, sessionId });
  if (!response.session) throw new Error("The API returned no cooking session.");
  return response.session;
}

export async function listCookingSessions(workspaceId: string): Promise<CookingSession[]> {
  const response = await client.listSessions({ workspaceId });
  return response.sessions;
}

export async function saveCookingSession(input: { workspaceId: string; sessionId: string; eventId: string; expectedVersion: bigint; currentStepIndex: number; completedSteps: string[]; timers: Timer[]; finish?: boolean; actualYield?: string; yieldUnit?: string; status?: string }): Promise<CookingSession> {
  const response = await client.saveSession({ ...input, finish: input.finish ?? false, actualYield: input.actualYield ?? "", yieldUnit: input.yieldUnit ?? "", status: input.status ?? "" });
  if (!response.session) throw new Error("The API returned no updated cooking session.");
  return response.session;
}
