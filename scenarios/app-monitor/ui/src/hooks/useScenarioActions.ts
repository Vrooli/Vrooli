import { useCallback, useState } from 'react';
import { appService } from '@/services/api';

export const useScenarioActions = () => {
  const [pendingAction, setPendingAction] = useState<'restart' | 'stop' | null>(null);
  const restartAll = useCallback(async () => {
    setPendingAction('restart');
  }, []);

  const stopAll = useCallback(async () => {
    setPendingAction('stop');
  }, []);

  const confirmAction = useCallback(async () => {
    const action = pendingAction;
    setPendingAction(null);
    if (action) await appService.controlAllApps(action);
  }, [pendingAction]);

  return {
    restartAll,
    stopAll,
    pendingAction,
    confirmAction,
    cancelAction: () => setPendingAction(null),
  };
};
