import { createClient } from "@connectrpc/connect";
import { WorkspaceService, type Workspace } from "@vrooli/proto-types/nutrition-planner/v1/workspace/workspace_pb";
import { freshTransport, transport, type ReadOptions } from "./client";

const client = createClient(WorkspaceService, transport);
const freshClient = createClient(WorkspaceService, freshTransport);
const demoWorkspaceId = "nooch-demo";
const selectionKey = "nooch.activeWorkspace";

export async function listWorkspaces(options?: ReadOptions): Promise<Workspace[]> {
  return (await (options?.fresh ? freshClient : client).listWorkspaces({})).workspaces;
}

export function selectWorkspace(id: string) {
  window.localStorage.setItem(selectionKey, id);
}

export async function ensureWorkspace(options?: ReadOptions): Promise<Workspace> {
  const workspaces = await listWorkspaces(options);
  const requestedId = new URLSearchParams(window.location.search).get("workspace");
  if (requestedId !== null) {
    const requested = workspaces.find((workspace) => workspace.id === requestedId);
    if (!requested) throw new Error("The workspace in this link is unavailable.");
    selectWorkspace(requested.id);
    return requested;
  }
  const selectedId = window.localStorage.getItem(selectionKey);
  const existing = workspaces.find((workspace) => workspace.id === selectedId)
    ?? workspaces.find((workspace) => workspace.id !== demoWorkspaceId);
  if (existing) return existing;
  if (options?.fresh) throw new Error("The workspace is unavailable. Reopen it before reviewing this draft.");
  const created = await client.createWorkspace({ name: "My Nooch workspace", idempotencyKey: "nooch-initial-workspace" });
  if (!created.workspace) throw new Error("The API returned no workspace.");
  return created.workspace;
}
