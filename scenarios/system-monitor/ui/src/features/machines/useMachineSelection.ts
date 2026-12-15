import { useCallback, useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import type { Machine } from '../../types';
import { fetchMachines } from './api';
import { requestWithDeadline } from '../../shared/asyncRequest';

type DiscoveryState = 'loading' | 'ready' | 'error';

/** URL-backed machine scope and the cancellable inventory that validates it. */
export function useMachineSelection() {
  const location = useLocation();
  const navigate = useNavigate();
  const selectedMachineID = new URLSearchParams(location.search).get('machine') ?? '';
  const [machines, setMachines] = useState<Machine[]>([]);
  const [discovery, setDiscovery] = useState<DiscoveryState>('loading');
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let current = true;
    const controller = new AbortController();
    setDiscovery('loading');
    void requestWithDeadline(controller, fetchMachines).then(result => {
      if (!current || result.kind === 'aborted') return;
      if (result.kind === 'timeout') {
        setDiscovery('error');
        return;
      }
      setMachines(result.value);
      setDiscovery('ready');
    }).catch(() => {
      if (current) setDiscovery('error');
    });
    return () => { current = false; controller.abort(); };
  }, [attempt]);

  const selectMachine = useCallback((machineID: string) => {
    const next = new URLSearchParams(location.search);
    if (machineID) next.set('machine', machineID);
    else next.delete('machine');
    const search = next.toString();
    void navigate({
      pathname: location.pathname,
      search: search ? `?${search}` : '',
      hash: location.hash,
    });
  }, [location.hash, location.pathname, location.search, navigate]);
  const retryDiscovery = useCallback(() => {
    setDiscovery('loading');
    setAttempt(value => value + 1);
  }, []);

  return {
    selectedMachineID,
    selectedMachine: machines.find(machine => machine.id === selectedMachineID),
    machines,
    discovery,
    retryDiscovery,
    selectMachine,
  };
}
