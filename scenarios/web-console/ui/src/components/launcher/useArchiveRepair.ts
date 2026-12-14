import { useCallback, useState, type RefObject } from "react";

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
