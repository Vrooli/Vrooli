import { Code, ConnectError } from "@connectrpc/connect";
import type { Workspace } from "@vrooli/proto-types/nutrition-planner/v1/workspace/workspace_pb";
import { getProfile } from "../../api/profile";

// A workspace can be new, have an unfinished draft, or predate the presence
// flag. Only the legacy lookup needs to discover absence through NotFound.
export async function readSetupProfile(workspace: Workspace) {
  if (workspace.hasProfile === false) return undefined;
  try {
    return await getProfile(workspace.id);
  } catch (error) {
    if (workspace.hasProfile === undefined && error instanceof ConnectError && error.code === Code.NotFound) return undefined;
    throw error;
  }
}
