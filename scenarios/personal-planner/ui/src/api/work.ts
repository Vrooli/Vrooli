import type { MessageInitShape } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { WorkItemListScope, WorkService, type GetTodayPlanResponse, type SessionPolicy, type SetWorkPrerequisitesRequestSchema, type SetWorkSessionPolicyRequestSchema, type WorkItem, type WorkPrerequisiteSchema, type WorkPrerequisitesView, type WorkSessionPolicyView } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";

import { API_BASE, plannerFetch, transport } from "./client";

export const workClient = createClient(WorkService, transport);
export const MAX_SCHEDULE_CANDIDATES = 200;
export const MAX_EXTENDED_SCHEDULE_CANDIDATES = 1000;

export async function fetchWorkItems(): Promise<WorkItem[]> {
  const response = await workClient.listWorkItems({ scope: WorkItemListScope.ACTIVE });
  return response.workItems;
}

export async function fetchScheduleCandidates(): Promise<WorkItem[]> {
  const response = await workClient.listWorkItems({ scope: WorkItemListScope.ACTIVE, limit: MAX_SCHEDULE_CANDIDATES });
  return response.workItems;
}

export async function fetchExtendedScheduleCandidates(): Promise<WorkItem[]> {
  const response = await workClient.listWorkItems({ scope: WorkItemListScope.ACTIVE, limit: MAX_EXTENDED_SCHEDULE_CANDIDATES });
  return response.workItems;
}

export async function fetchWorkItemsForLinking(): Promise<WorkItem[]> {
  const response = await workClient.listWorkItems({});
  return response.workItems;
}

export type WorkPrerequisiteInput = MessageInitShape<typeof WorkPrerequisiteSchema>;
export type SetWorkPrerequisitesInput = MessageInitShape<typeof SetWorkPrerequisitesRequestSchema>;
export type { WorkPrerequisitesView };

export function fetchWorkPrerequisites(workItemId: string, signal?: AbortSignal): Promise<WorkPrerequisitesView> {
  return workClient.getWorkPrerequisites({ workItemId }, { signal });
}

export function setWorkPrerequisites(input: SetWorkPrerequisitesInput): Promise<WorkPrerequisitesView> {
  return workClient.setWorkPrerequisites(input);
}

export type SetWorkSessionPolicyInput = MessageInitShape<typeof SetWorkSessionPolicyRequestSchema>;
export type { SessionPolicy, WorkSessionPolicyView };

export function fetchWorkSessionPolicy(workItemId: string, signal?: AbortSignal): Promise<WorkSessionPolicyView> {
  return workClient.getWorkSessionPolicy({ workItemId }, { signal });
}

export function workSessionPolicyQuery(workItemId: string) {
  return {
    queryKey: ["work-session-policy", workItemId] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) => fetchWorkSessionPolicy(workItemId, signal),
    refetchOnWindowFocus: false,
  };
}

export function setWorkSessionPolicy(input: SetWorkSessionPolicyInput): Promise<WorkSessionPolicyView> {
  return workClient.setWorkSessionPolicy(input);
}

export function newWorkItemIdempotencyKey(): string {
  // getRandomValues works for local HTTP deployments as well as secure origins.
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return `work:${Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("")}`;
}

export async function createWorkItem(input: { title: string; description?: string; remainingMinutes?: number; sourceLabel?: string; idempotencyKey?: string }): Promise<WorkItem> {
  const response = await workClient.createWorkItem({
    title: input.title,
    description: input.description ?? "",
    remainingMinutes: input.remainingMinutes ?? 0,
    sourceLabel: input.sourceLabel ?? "",
    ...(input.idempotencyKey ? { idempotencyKey: input.idempotencyKey } : {}),
  });
  if (!response.workItem) throw new Error("work item was not returned");
  return response.workItem;
}

export async function fetchTodayPlan(): Promise<GetTodayPlanResponse> {
  return workClient.getTodayPlan({});
}

export async function snoozeWorkItem(input: { id: string; until: string; reason?: string }): Promise<void> {
  const response = await plannerFetch(`${API_BASE}/api/v1/work/${encodeURIComponent(input.id)}/snooze`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ until: input.until, reason: input.reason ?? "not_now" }),
  });
  if (!response.ok) throw new Error("The work item could not be deferred");
}

export async function completeWorkItem(id: string): Promise<void> {
  const response = await plannerFetch(`${API_BASE}/api/v1/work/${encodeURIComponent(id)}/complete`, { method: "POST" });
  if (!response.ok) throw new Error("The work item could not be completed");
}

export async function updateWorkEstimate(input: { id: string; remainingMinutes: number; reason?: string }): Promise<void> {
  const response = await plannerFetch(`${API_BASE}/api/v1/work/${encodeURIComponent(input.id)}/estimate`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ remaining_minutes: input.remainingMinutes, reason: input.reason ?? "" }),
  });
  if (!response.ok) throw new Error("The work estimate could not be updated");
}

export type { WorkItem };
