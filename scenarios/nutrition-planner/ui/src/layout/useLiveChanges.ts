import { useCallback, useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { watchLiveChanges, type LiveChangesState, type WatchLiveChangesOptions } from "@vrooli/api-base";

import { isLiveBusy, refreshLiveData, requestLiveChanges } from "../api/live";
import { queryKeys } from "../api/queryKeys";
import { ensureWorkspace } from "../api/workspace";

export type WorkspaceAccess = {
  state: LiveChangesState;
  accessLost: boolean;
  retrying: boolean;
  retryError: unknown;
  retry: () => Promise<void>;
};

type Denial = { scope: string | null };

function isAccessDenied(error: unknown): boolean {
  return error instanceof ConnectError &&
    (error.code === Code.Unauthenticated || error.code === Code.PermissionDenied);
}

function isWorkspaceKey(queryKey: readonly unknown[]): boolean {
  return queryKey.length === queryKeys.workspace.length &&
    queryKey.every((part, index) => part === queryKeys.workspace[index]);
}

/**
 * Own the workspace scope, live cursor and terminal access-loss state.
 *
 * A Connect Unauthenticated/PermissionDenied from the workspace read or the
 * live watch ends this generation. Private in-memory reads are dropped while
 * the scope key is retained so an explicit retry can reverify the same
 * workspace through the fresh transport before live updates restart.
 */
export function useWorkspaceAccess(enabled = true): WorkspaceAccess {
  const cache = useQueryClient();
  const [state, setState] = useState<LiveChangesState>("connecting");
  const [denial, setDenial] = useState<Denial | null>(null);
  const [retrying, setRetrying] = useState(false);
  const [retryError, setRetryError] = useState<unknown>(null);
  const retryingRef = useRef(false);
  const { data: workspaceId, error: workspaceError } = useQuery({
    queryKey: queryKeys.workspace,
    queryFn: async () => (await ensureWorkspace()).id,
    enabled: enabled && !denial,
    staleTime: Infinity,
    retry: false,
  });
  const activeScope = useRef(workspaceId);
  activeScope.current = workspaceId;

  const deny = useCallback((scope: string | null) => {
    setDenial((current) => current ?? { scope });
    setState("denied");
  }, []);

  useEffect(() => {
    if (!enabled || denial || !isAccessDenied(workspaceError)) return;
    deny(workspaceId ?? null);
  }, [denial, deny, enabled, workspaceError, workspaceId]);

  // A different workspace starts a new generation. The real app can only
  // reach this after a fresh read; a stale generation is already stopped.
  useEffect(() => {
    if (!denial || !workspaceId) return;
    if (denial.scope === null || denial.scope === workspaceId) return;
    setDenial(null);
    setRetryError(null);
    setState("connecting");
  }, [denial, workspaceId]);

  useEffect(() => {
    if (!denial) return;
    void cache.cancelQueries();
    cache.removeQueries({ predicate: (query) => !isWorkspaceKey(query.queryKey) });
  }, [cache, denial]);

  useEffect(() => {
    if (!enabled || !workspaceId || denial) return;
    const scope = workspaceId;
    const lifecycle = { stopped: false };
    let generation = 0;
    let inFlight: AbortController | undefined;
    setState("connecting");

    const refresh = async (signal: AbortSignal) => {
      if (lifecycle.stopped || activeScope.current !== scope) return;
      const mine = ++generation;
      inFlight?.abort();
      const controller = new AbortController();
      inFlight = controller;
      const abort = () => controller.abort();
      if (signal.aborted) controller.abort();
      else signal.addEventListener("abort", abort, { once: true });
      try {
        // Cancel older query fetches before invalidating them so a late
        // response from the previous scope cannot overwrite the new view.
        await cache.cancelQueries();
        if (generation !== mine) return;
        await refreshLiveData(controller.signal);
        if (generation !== mine) return;
        await cache.invalidateQueries();
      } finally {
        signal.removeEventListener("abort", abort);
        if (inFlight === controller) inFlight = undefined;
      }
    };

    const options: WatchLiveChangesOptions = {
      request: requestLiveChanges,
      refresh,
      onState: (next) => {
        if (lifecycle.stopped || activeScope.current !== scope) return;
        if (next === "denied") {
          deny(scope);
          return;
        }
        setState(next);
      },
      busy: isLiveBusy,
    };
    const stop = watchLiveChanges(options);
    return () => {
      lifecycle.stopped = true;
      generation += 1;
      inFlight?.abort();
      stop();
    };
  }, [cache, denial, deny, enabled, workspaceId]);

  const retry = useCallback(async () => {
    if (!denial || retryingRef.current) return;
    const scope = denial.scope;
    retryingRef.current = true;
    setRetrying(true);
    setRetryError(null);
    try {
      // Reauthorize before restoring any view; the fresh transport never
      // falls back to a retained snapshot.
      const workspace = await ensureWorkspace({ fresh: true });
      if (!workspace.id) {
        setRetryError(new ConnectError("The workspace was not returned.", Code.Unavailable));
        return;
      }
      if (scope !== null && workspace.id !== scope) {
        setRetryError(new ConnectError("The workspace could not be reverified.", Code.PermissionDenied));
        return;
      }
      cache.setQueryData(queryKeys.workspace, workspace.id);
      setDenial(null);
      setState("connecting");
    } catch (error) {
      setRetryError(error);
    } finally {
      retryingRef.current = false;
      setRetrying(false);
    }
  }, [cache, denial]);

  const accessLost = denial !== null || isAccessDenied(workspaceError);
  return {
    state: accessLost ? "denied" : state,
    accessLost,
    retrying,
    retryError,
    retry,
  };
}
