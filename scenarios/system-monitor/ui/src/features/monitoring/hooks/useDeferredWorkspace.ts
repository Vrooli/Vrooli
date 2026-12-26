import { useCallback, useEffect, useReducer, useRef } from 'react';
import { revealWorkspace } from '../../../shared/dom/revealWorkspace';
import {
  deferredWorkspaceReducer,
  isWorkspaceId,
  type DeferredWorkspaceState,
  type WorkspaceId,
} from '../model/deferredWorkspace';

const LOAD_TIMEOUT_MS = 15_000;
const initialState: DeferredWorkspaceState = { kind: 'closed' };

function announcement(state: DeferredWorkspaceState): string {
  if (state.kind === 'loading') return state.id === 'infrastructure-workspace'
    ? 'Opening infrastructure panel.'
    : 'Opening investigations panel.';
  if (state.kind === 'ready' && state.announce) return state.id === 'infrastructure-workspace'
    ? 'Infrastructure panel loaded. Data may still be loading.'
    : 'Investigations panel loaded. Data may still be loading.';
  return '';
}

/** Owns deferred Overview workspace loading, URL restoration, and reveal cleanup. */
export function useDeferredWorkspace(pathname: string, hash: string, subjectId: string) {
  const [state, dispatch] = useReducer(deferredWorkspaceReducer, initialState);
  const reveal = useRef<(() => void) | null>(null);
  const restoredLocation = useRef<string | null>(null);

  const open = useCallback((id: WorkspaceId, announce = false, focus = false) => {
    dispatch({ type: 'open', id, announce });
    reveal.current?.();
    reveal.current = revealWorkspace(() => document.getElementById(id), focus);
  }, []);

  const mounted = useCallback((id: string) => {
    if (isWorkspaceId(id)) dispatch({ type: 'mounted', id });
  }, []);
  const failed = useCallback((id: WorkspaceId) => { dispatch({ type: 'failed', id }); }, []);

  useEffect(() => () => { reveal.current?.(); }, []);

  useEffect(() => {
    if (state.kind !== 'loading' || pathname !== '/' || subjectId) return;
    const timeout = window.setTimeout(() => { dispatch({ type: 'failed', id: state.id }); }, LOAD_TIMEOUT_MS);
    return () => { window.clearTimeout(timeout); };
  }, [state, pathname, subjectId]);

  useEffect(() => {
    const locationKey = `${pathname}${hash}`;
    if (restoredLocation.current === locationKey) return;
    restoredLocation.current = locationKey;
    if (pathname !== '/' || subjectId) return;
    const id = hash.slice(1);
    if (isWorkspaceId(id) && (state.kind === 'closed' || state.id !== id)) open(id, true, true);
  }, [hash, pathname, subjectId, open, state]);

  useEffect(() => {
    if (pathname === '/' && !subjectId) return;
    dispatch({ type: 'dismiss-announcement' });
    reveal.current?.();
    reveal.current = null;
  }, [pathname, subjectId]);

  return { state, announcement: announcement(state), open, mounted, failed };
}
