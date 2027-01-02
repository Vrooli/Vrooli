import { createContext, useContext } from "react";

import type { WorkspaceSession } from "../../api/access";

export const SessionContext = createContext<WorkspaceSession | null>(null);

export function useWorkspaceSession(): WorkspaceSession | null {
  return useContext(SessionContext);
}
