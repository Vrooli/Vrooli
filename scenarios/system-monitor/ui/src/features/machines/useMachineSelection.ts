import { distinguishMachines } from './presence';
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
  const { machines, discovery: state, retryDiscovery } = useMachineInventory(
    selectedMachineID, Boolean(selectedMachineID) || location.pathname === '/plan' || location.pathname === '/fleet',
  );
  const selectMachine = useCallback((machineID: string) => {
    if (machineID === selectedMachineID) return;
    // Only presentation choices travel between hosts. A disk scan or log
    // query from a deep link must never be replayed on a different machine.
    const next = new URLSearchParams(location.search);
    for (const key of Array.from(next.keys())) {
      if (!['machine', 'range', 'motion', 'period', 'packets'].includes(key)) next.delete(key);
    }
    if (machineID) next.set('machine', machineID);
    else next.delete('machine');
    const search = next.toString();
    void navigate({
      pathname: location.pathname,
      search: search ? `?${search}` : '',
      hash: location.hash,
    });
  }, [location.hash, location.pathname, location.search, navigate, selectedMachineID]);
  return {
    selectedMachineID,
    selectedMachine: state === 'ready' ? machines.find(machine => machine.id === selectedMachineID) : undefined,
    machines,
    discovery: state,
    retryDiscovery,
    selectMachine,
  };
}

function useMachineInventory(selectedMachineID: string, watchInventory: boolean) {
  const [machines, setMachines] = useState<Machine[]>([]);
  const [discovery, setDiscovery] = useState<DiscoveryState>('loading');
  const scope = selectedMachineID;
  const [verifiedScope, setVerifiedScope] = useState(scope);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let current = true;
    const controller = new AbortController();
    void requestWithDeadline(controller, signal => fetchMachines(signal)).then(result => {
      if (!current || result.kind === 'aborted') return;
      setVerifiedScope(scope);
      if (result.kind === 'timeout') {
        setDiscovery('error');
        return;
      }
      const localOnly = result.value.find(machine => !machine.id && machine.remote_unavailable);
      setMachines(localOnly ? [localOnly] : distinguishMachines(result.value));
      setDiscovery(localOnly ? 'error' : 'ready');
    }).catch(() => {
      if (current) { setVerifiedScope(scope); setDiscovery('error'); }
    });
    return () => { current = false; controller.abort(); };
  }, [attempt, scope]);

  // Revalidate the shared inventory, never poll each machine. Background
  // reads preserve the current selection until discovery settles.
  useEffect(() => {
    if (!watchInventory) return;
    const recheck = () => {
      if (document.visibilityState === 'visible') setAttempt(value => value + 1);
    };
    const timer = window.setInterval(recheck, 60_000);
    document.addEventListener('visibilitychange', recheck);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', recheck);
    };
  }, [watchInventory]);

  const retryDiscovery = useCallback(() => {
    setDiscovery('loading');
    setAttempt(value => value + 1);
  }, []);

  const state = verifiedScope === scope ? discovery : 'loading';
  return { machines, discovery: state, retryDiscovery };
}
