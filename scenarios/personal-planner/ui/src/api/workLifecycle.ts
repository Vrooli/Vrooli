import { API_BASE, decodeApiError, plannerFetch } from "./client";
import { isArrayOf, isCount, isDigest, isRecord, readResponseJson } from "./privateResponse";

const root = `${API_BASE}/api/v1/work`;

export type ArchiveTask = {
  id: string;
  title: string;
  archived_at?: string;
  archive_revision?: string;
};

export type WorkDeletionPreview = {
  task: ArchiveTask;
  allocations: number;
  actuals: number;
  focus_sessions: number;
  milestone_links: number;
  digest: string;
};

function isArchiveTask(value: unknown): value is ArchiveTask {
  return isRecord(value) && typeof value.id === "string" && typeof value.title === "string"
    && (value.archived_at === undefined || typeof value.archived_at === "string")
    && (value.archive_revision === undefined || typeof value.archive_revision === "string");
}

function isArchiveTaskList(value: unknown): value is ArchiveTask[] {
  return isArrayOf(value, isArchiveTask);
}

function isWorkDeletionPreview(value: unknown): value is WorkDeletionPreview {
  return isRecord(value) && isArchiveTask(value.task) && isCount(value.allocations) && isCount(value.actuals)
    && isCount(value.focus_sessions) && isCount(value.milestone_links) && isDigest(value.digest);
}

async function request(path: string, init?: RequestInit): Promise<Response> {
  const response = await plannerFetch(`${root}/${path}`, init);
  if (!response.ok) throw await decodeApiError(response);
  return response;
}

export async function findLifecycleTasks(archived: boolean, search: string): Promise<ArchiveTask[]> {
  const query = new URLSearchParams({ scope: archived ? "archived" : "active", search });
  return readResponseJson(await request(`lifecycle?${query}`), isArchiveTaskList);
}

export async function archiveTask(id: string): Promise<ArchiveTask> {
  return readResponseJson(await request(`${encodeURIComponent(id)}/archive`, { method: "POST" }), isArchiveTask);
}

export async function undoTaskArchive(task: ArchiveTask): Promise<void> {
  await request(`${encodeURIComponent(task.id)}/archive/undo`, {
    method: "POST", headers: { "X-Planner-Archive-Revision": task.archive_revision ?? "" },
  });
}

export async function previewTaskDeletion(id: string): Promise<WorkDeletionPreview> {
  return readResponseJson(await request(`${encodeURIComponent(id)}/deletion-preview`), isWorkDeletionPreview);
}

export async function permanentlyDeleteTask(preview: WorkDeletionPreview): Promise<void> {
  await request(`${encodeURIComponent(preview.task.id)}/permanent`, {
    method: "DELETE", headers: { "X-Planner-Deletion-Digest": preview.digest },
  });
}
