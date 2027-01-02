import { useCallback, useMemo, useRef, useState } from "react";
import { replaceEqualDeep, useQuery, useQueryClient } from "@tanstack/react-query";
import { checkDesk, errorMessage, getArea, getDesk, getHandoff, isConflict, type DeskRef, type ReleaseDesk } from "./api";
import { isDeskActive } from "./model";

export const deskKey = (ref: DeskRef) => ["release-desk", ref.repositoryId, ref.deskId] as const;

export interface DeskController {
  ref: DeskRef;
  desk: ReleaseDesk | undefined;
  loading: boolean;
  loadError: string | null;
  /** Label of the action in flight, if any. */
  busy: string | null;
  actionError: string | null;
  clearError: () => void;
  /** Runs one desk action with the revision last read; a conflict reloads the desk. */
  run: (label: string, action: (revision: bigint) => Promise<ReleaseDesk>) => Promise<ReleaseDesk | undefined>;
  reload: () => void;
}

export function useReleaseDesk(ref: DeskRef): DeskController {
  const client = useQueryClient();
  const key = useMemo(() => deskKey(ref), [ref]);
  const query = useQuery({
    queryKey: key,
    queryFn: () => getDesk(ref),
    // Polls and mutations can finish out of order for the same desk.
    structuralSharing: (previous, incoming) => {
      const known = previous as ReleaseDesk | undefined;
      const next = incoming as ReleaseDesk;
      return known && known.revision > next.revision ? known : replaceEqualDeep(known, next);
    },
    refetchInterval: (q) => (isDeskActive(q.state.data) ? 2000 : 30000),
  });
  // Detects a branch that moved locally. The server reads local refs only and
  // never fetches; a move is stored on the desk and shown as a banner.
  useQuery({
    queryKey: [...key, "movement"],
    queryFn: async () => {
      const movement = await checkDesk(ref);
      const known = client.getQueryData<ReleaseDesk>(key)?.movement;
      if (movement.moved !== Boolean(known?.moved) || movement.detail !== (known?.detail ?? "") ||
          ((movement.moved || known?.moved) && (movement.currentHead !== known?.currentHead || movement.currentBase !== known?.currentBase))) {
        void client.invalidateQueries({ queryKey: key, exact: true });
      }
      return movement;
    },
    refetchInterval: 60000,
    refetchOnWindowFocus: true,
  });
  const inFlight = useRef(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const run = useCallback(async (label: string, action: (revision: bigint) => Promise<ReleaseDesk>) => {
    if (inFlight.current) return undefined;
    inFlight.current = true;
    setBusy(label);
    setActionError(null);
    try {
      const revision = client.getQueryData<ReleaseDesk>(key)?.revision ?? 0n;
      const next = await action(revision);
      client.setQueryData(key, next);
      void client.invalidateQueries({ queryKey: ["release-handoff", ref.repositoryId, ref.deskId] });
      return next;
    } catch (error) {
      if (isConflict(error)) {
        await client.invalidateQueries({ queryKey: key, exact: true });
        setActionError("The desk changed in another window. It has been reloaded; check it and try again.");
      } else {
        setActionError(errorMessage(error));
      }
      return undefined;
    } finally {
      inFlight.current = false;
      setBusy(null);
    }
  }, [client, key, ref.deskId, ref.repositoryId]);

  return {
    ref,
    desk: query.data,
    loading: query.isLoading,
    loadError: query.error ? errorMessage(query.error) : null,
    busy,
    actionError,
    clearError: () => setActionError(null),
    run,
    reload: () => void query.refetch(),
  };
}

export function useAreaDetail(ref: DeskRef, areaKey: string | null, revision: bigint | undefined) {
  return useQuery({
    queryKey: ["release-area", ref.repositoryId, ref.deskId, areaKey, String(revision ?? 0n)],
    placeholderData: (previous, query) => query?.queryKey[1] === ref.repositoryId && query.queryKey[2] === ref.deskId && query.queryKey[3] === areaKey ? previous : undefined,
    queryFn: () => getArea(ref, areaKey ?? ""),
    enabled: Boolean(areaKey),
    staleTime: 5000,
  });
}

export function useHandoff(ref: DeskRef, revision: bigint | undefined, enabled: boolean) {
  return useQuery({
    queryKey: ["release-handoff", ref.repositoryId, ref.deskId, String(revision ?? 0n)],
    placeholderData: (previous, query) => query?.queryKey[1] === ref.repositoryId && query.queryKey[2] === ref.deskId ? previous : undefined,
    queryFn: () => getHandoff(ref),
    enabled,
  });
}
