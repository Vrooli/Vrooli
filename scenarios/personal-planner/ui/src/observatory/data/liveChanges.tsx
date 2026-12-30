import { watchLiveChanges, type LiveChangesState, type WatchLiveChangesOptions } from "@vrooli/api-base";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";

import { activeWorkspace, hasActiveWrites } from "../../api/client";
import { requestLiveChanges } from "../../api/live";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { isLiveWorkspaceQuery } from "./queryKeys";

export type LiveState = LiveChangesState;

/** Drafts currently held by an editor; a live refresh must not replace them. */
const drafts = new Set<string>();

export function hasUnsavedDrafts(): boolean {
  return drafts.size > 0;
}

/** Keeps live refreshes behind an editor's unsaved local value. */
export function useDraftGuard(dirty: boolean): void {
  const id = useId();
  useEffect(() => {
    if (!dirty) return;
    drafts.add(id);
    return () => { drafts.delete(id); };
  }, [id, dirty]);
}

/** A live refresh waits for writes in flight and for any editor draft. */
export function isLiveBusy(client: QueryClient): boolean {
  return client.isMutating() > 0 || hasActiveWrites() || hasUnsavedDrafts();
}

/** Drops stale in-flight reads, then refetches active workspace queries. */
const aborted = (signal: AbortSignal) => signal.aborted;

export async function refreshLiveData(client: QueryClient, signal: AbortSignal): Promise<void> {
  if (aborted(signal) || isLiveBusy(client)) return;
  await client.cancelQueries({ predicate: isLiveWorkspaceQuery });
  if (aborted(signal) || isLiveBusy(client)) return;
  // A rejected refetch must reject so the watcher retries the same cursor
  // instead of recording the change and moving on to the next one.
  await client.invalidateQueries({ predicate: isLiveWorkspaceQuery }, { throwOnError: true });
}

/**
 * Watches the active workspace's change stream while Planner is open. Mounted
 * once inside the authenticated workspace's query client, so switching
 * workspaces stops the old watch and starts one scoped to the new cache.
 */
export function WorkspaceLiveChanges({ workspace, onDenied }: { workspace?: string; onDenied?: () => void }) {
  const client = useQueryClient();
  const { t } = useTranslation();
  const denied = useRef(onDenied);
  denied.current = onDenied;
  const [state, setState] = useState<LiveState>("connecting");

  useEffect(() => {
    let mounted = true;
    let generation = 0;
    let inFlight: AbortController | undefined;
    const stillActive = () => mounted && (workspace === undefined || activeWorkspace() === workspace);
    setState("connecting");
    const options: WatchLiveChangesOptions = {
      request: (after, signal) => {
        // A stopped watch or a workspace that has already moved on must not
        // send its old request under the new workspace's binding.
        if (!stillActive()) return Promise.reject(new DOMException("Live watch stopped", "AbortError"));
        return requestLiveChanges(after, signal);
      },
      refresh: async (signal) => {
        if (!stillActive()) return;
        const mine = ++generation;
        inFlight?.abort();
        const controller = new AbortController();
        inFlight = controller;
        const abort = () => controller.abort();
        if (signal.aborted) controller.abort();
        else signal.addEventListener("abort", abort, { once: true });
        try {
          await refreshLiveData(client, controller.signal);
          if (generation !== mine || !stillActive()) return;
        } finally {
          signal.removeEventListener("abort", abort);
          if (inFlight === controller) inFlight = undefined;
        }
      },
      onState: (next) => {
        if (!stillActive()) return;
        setState(next);
        // Only an explicit authorization denial locks the workspace. A
        // transient offline state keeps the local workspace usable.
        if (next === "denied") denied.current?.();
      },
      busy: () => isLiveBusy(client),
    };
    const stop = watchLiveChanges(options);
    return () => {
      mounted = false;
      generation += 1;
      inFlight?.abort();
      stop();
    };
  }, [client, workspace]);

  if (state !== "offline" && state !== "denied") return null;
  const message = state === "denied" ? strings.workspaceAccess.liveDenied : strings.workspaceAccess.liveOffline;
  return (
    <div className="live-status" role="status" aria-live="polite" data-live-state={state}>
      {t(message)}
    </div>
  );
}
