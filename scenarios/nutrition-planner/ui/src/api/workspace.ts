import { createClient } from "@connectrpc/connect";
import { WorkspaceService, type Workspace } from "@vrooli/proto-types/nutrition-planner/v1/workspace/workspace_pb";
import { freshTransport, transport, type ReadOptions } from "./client";

const client = createClient(WorkspaceService, transport);
const freshClient = createClient(WorkspaceService, freshTransport);

async function listWorkspaces(options?: ReadOptions): Promise<Workspace[]> {
  return (await (options?.fresh ? freshClient : client).listWorkspaces({})).workspaces;
}

// The shell and the active route mount together. Share only concurrent reads,
// so a restore or workspace change is always visible on the next navigation.
let pending: Promise<Workspace> | undefined;
export function ensureWorkspace(options?: ReadOptions): Promise<Workspace> {
  if (options?.fresh) return resolveWorkspace(options);
  pending ??= resolveWorkspace().finally(() => { pending = undefined; });
  return pending;
}

async function resolveWorkspace(options?: ReadOptions): Promise<Workspace> {
  const workspaces = await listWorkspaces(options);
  // The local API exposes only the personal dataset in ordinary use. Test
  // fixtures may expose a seeded example dataset, which remains isolated to
  // the Test Genie database. The server decides what is visible; links and
  // browser storage never choose a dataset.
  const existing = workspaces[0];
  if (existing) return existing;
  if (options?.fresh) throw new Error("The workspace is unavailable. Reopen it before reviewing this draft.");
  const created = await client.createWorkspace({ name: "My Nooch workspace", idempotencyKey: "nooch-initial-workspace" });
  if (!created.workspace) throw new Error("The API returned no workspace.");
  return created.workspace;
}
