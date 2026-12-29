import { useCallback, useState, type RefObject } from "react";

import type { ManagePage } from "./ManageAgents";

/** Manage agents opened from outside the launcher: by the archive, or by address. */
export type ManageRequest = {
  page: Exclude<ManagePage, null>;
  onPage: (page: ManagePage) => void;
  /** Names the place closing returns to, when that is not the launcher. */
  returnLabel?: string;
  trigger: RefObject<HTMLButtonElement | null>;
  /** A sign-in terminal was started, so whatever covers it must close. */
  onSignedIn?: () => void;
};

export type ArchiveRepair = {
  agentId: string;
  trigger: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
};

export function useArchiveRepair() {
  const [repair, setRepair] = useState<ArchiveRepair | null>(null);
  const resetRepair = useCallback(() => setRepair(null), []);
  function manageArchivedAgent(agentId: string, trigger: ArchiveRepair["trigger"], onReturn: () => void) {
    setRepair({ agentId, trigger, onClose() {
      resetRepair();
      onReturn();
    } });
  }
  return { manageArchivedAgent, resetRepair, repair };
}
