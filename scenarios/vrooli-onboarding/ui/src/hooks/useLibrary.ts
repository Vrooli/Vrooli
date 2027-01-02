import { create } from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { onlineManager, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AppState, Shelf, GetAppResponseSchema, type GetOverviewResponse, ListPartsResponseSchema, PartState, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useEffect, useMemo, useSyncExternalStore } from "react";
import { LOCAL, WrongComputerError } from "../api/answer";
import { AppListChanged, AppPages } from "../api/appPages";
import { useApi } from "../api/context";
import type { AppFilter, AppList } from "../api/library";
import { packWishes } from "../api/wishes";
import { HERE_SHELVES } from "../lib/apps";
import { follow } from "../lib/follow";

const LIBRARY = "library";
/** How long one question may wait: less than the 15 seconds after which the server in front of the library gives up. */
const WAIT_SECONDS = 10;
/** Memory moves without a new revision, and is not measured yet in the first seconds. */
const MEASURE_MS = 60_000;
const FIRST_MEASURE_MS = 5_000;
const PLAN_MARGIN_MS = 15_000;

const measureAgain = (measured: boolean | undefined): number | false => (measured === undefined ? false : measured ? MEASURE_MS : FIRST_MEASURE_MS);
/** Nothing that runs has a number yet. */
const isMeasured = (some: { memoryBytes?: bigint }[]): boolean => !some.length || some.some((one) => one.memoryBytes !== undefined);

export const useKey = (...rest: unknown[]): unknown[] => [LIBRARY, useApi().target, ...rest];

// A response requested before the connection dropped can still finish
// after reconnect. Keep its display data but never revive its permissions.
let connection = 0;
let connected = onlineManager.isOnline();
const currentConnection = () => onlineManager.isOnline() ? connection : undefined;
const subscribeConnection = (notify: () => void) => onlineManager.subscribe((online) => {
  if (!online && connected) connection++;
  connected = online;
  notify();
});

type CurrentOverview = GetOverviewResponse & { tunnelState?: "offline" | "checking" };

// Query shares an unfinished request across a reconnect. Discard both
// late answers and late failures. Each new attempt requires a new link.
async function readOverview(signal: AbortSignal, ask: () => Promise<GetOverviewResponse>) {
  for (;;) {
    const requestedOn = currentConnection();
    const reconnected = () => !signal.aborted && currentConnection() !== undefined && requestedOn !== currentConnection();
    try {
      const answer = await ask();
      if (!answer.computer?.viaTunnel || !reconnected()) return { requestedOn, answer };
    } catch (error) {
      if (!reconnected()) throw error;
    }
  }
}

function useComputerOverview(here: boolean) {
  const api = useApi();
  const link = useSyncExternalStore(subscribeConnection, currentConnection);
  return useQuery({
    queryKey: [LIBRARY, here ? LOCAL : api.target, "overview"],
    queryFn: ({ signal }) => readOverview(signal, () => here ? api.overviewHere({ signal }) : api.overview({ signal })),
    select: ({ requestedOn, answer }): CurrentOverview => {
      const computer = answer.computer;
      // A local installation can answer while the browser has no internet.
      if (!computer?.viaTunnel || (link !== undefined && requestedOn === link)) return answer;
      return { ...answer, computer: { ...computer, canChange: false }, tunnelState: link === undefined ? "offline" : "checking" };
    },
    refetchOnReconnect: ({ state: { data } }) => data?.answer.computer?.viaTunnel ? "always" : true,
    refetchInterval: here ? false : ({ state: { data } }) => measureAgain(data && data.answer.memory !== undefined),
  });
}

export function useOverview() {
  return useComputerOverview(false);
}

/** What a computer that sleeps said when it was last awake. Nothing else can be asked of it. */
export function usePast(): GetOverviewResponse | undefined {
  const { data } = useOverview();
  return data?.seenAt ? data : undefined;
}

/** Another computer may sleep, and its overview says so first. Until then nothing else is asked of it. */
function useAnswers(): boolean {
  const { target } = useApi();
  const { isFetched } = useOverview();
  return target === LOCAL || isFetched;
}

/** Everything that is set up on this computer: yours, helpers, the attic and the core. */
export function useAppsHere() {
  const api = useApi();
  const past = usePast();
  const query = useQuery({ enabled: useAnswers(), queryKey: useKey("here", past !== undefined), queryFn: ({ signal }): Promise<AppList> => (past ? Promise.resolve({ apps: past.rooms, kinds: [], unreadable: [], kept: [] }) : api.all({ shelves: HERE_SHELVES }, { signal })), refetchInterval: ({ state: { data } }) => measureAgain(data && isMeasured(data.apps.filter((app) => app.state === AppState.ON))) });
  return query.error instanceof AppListChanged || query.error instanceof WrongComputerError ? { ...query, data: undefined } : query;
}

/** Removed apps that still have local data or copies. The front door asks only
 * when the local overview and setup do not already say what this computer is. */
export function useRetainedHere(enabled: boolean) {
  const api = useApi();
  return useQuery({
    queryKey: useKey("retained here"),
    queryFn: async ({ signal }) => (await api.page({ shelves: HERE_SHELVES }, 1, "", { signal })).keptApps,
    enabled,
    retry: false,
  });
}

/** A deliberate retry reaches the signed list owner and waits for its
 * answer. Normal search and invalidation only read the current snapshot. */
export function useCheckCatalog() {
  const api = useApi();
  const refresh = useRefresh();
  return useMutation({
    mutationFn: () => api.page({ shelves: [Shelf.AVAILABLE] }, 1, "", undefined, true),
    onSuccess: refresh,
    retry: false,
  });
}

export function useAppPages(filter: AppFilter, pageSize: number, enabled = true) {
  const api = useApi();
  const query = useInfiniteQuery({
    queryKey: useKey("pages", pageSize, filter),
    queryFn: ({ signal, pageParam }) => api.page(filter, pageSize, pageParam, { signal }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextPageToken || undefined,
    refetchInterval: ({ state }) => state.data?.pages[0]?.site?.refreshing ? 1_000 : false,
    enabled,
  });
  const list = useMemo(() => {
    if (query.error && (!query.isFetchNextPageError || query.error instanceof WrongComputerError)) return query.error;
    const pages = new AppPages(pageSize);
    try {
      for (const page of query.data?.pages ?? []) pages.add(page);
      return pages;
    } catch (error) {
      if (error instanceof WrongComputerError || error instanceof AppListChanged) return error;
      throw error;
    }
  }, [pageSize, query.data, query.error, query.isFetchNextPageError]);
  // A transient failure loading the next page can keep the earlier cards.
  // On a mixed list, retry from page one before offering any of them.
  return {
    ...query,
    apps: list instanceof AppPages ? list.apps : [],
    first: list instanceof AppPages ? list.first : undefined,
    error: list instanceof AppPages ? query.error : list,
  };
}

export function useApp(appId: string) {
  const api = useApi();
  const past = usePast();
  const kept = past?.rooms.find((app) => app.id === appId);
  const query = useQuery({ enabled: useAnswers(), queryKey: useKey("app", appId, kept !== undefined), queryFn: ({ signal }) => (kept ? Promise.resolve(create(GetAppResponseSchema, { detail: { app: kept } })) : api.app(appId, { signal })), refetchInterval: ({ state: { data } }) => measureAgain(data && isMeasured(data.detail?.app?.state === AppState.ON ? [data.detail.app] : [])) });
  return query.error ? { ...query, data: undefined } : query;
}

export function useParts() {
  const api = useApi();
  const past = usePast();
  return useQuery({ enabled: useAnswers(), queryKey: useKey("parts", past !== undefined), queryFn: ({ signal }) => (past ? Promise.resolve(create(ListPartsResponseSchema, { parts: past.parts })) : api.parts({ signal })), refetchInterval: ({ state: { data } }) => measureAgain(data && isMeasured(data.parts.filter((part) => part.state === PartState.AWAKE))) });
}

/** A plan runs out. Somebody who reads slowly still gets a yes that counts. */
const planAgain = (plan: PlanChangeResponse | undefined): number | false => (plan?.expiresAt ? Math.max(timestampMs(plan.expiresAt) - Date.now() - PLAN_MARGIN_MS, PLAN_MARGIN_MS) : false);

/** Where an installed package came from. Only asked for an app that came as a package. */
export function usePackageProvenance(appId: string, enabled: boolean) {
  const api = useApi();
  return useQuery({
    queryKey: useKey("provenance", appId),
    queryFn: ({ signal }) => api.provenance(appId, { signal }),
    enabled,
    staleTime: 60_000,
  });
}

/** A failed recheck leaves React Query's last good data in cache. That
 * result is no longer a price or a change the person can approve. */
export function useReview(queryKey: unknown[], read: (signal: AbortSignal) => Promise<PlanChangeResponse>, enabled = true) {
  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => read(signal),
    enabled,
    refetchInterval: ({ state: { data } }) => planAgain(data),
    staleTime: 0,
    gcTime: 0,
  });
  return { ...query, data: enabled && !query.error ? query.data : undefined };
}

/** What a wish would do. Asked again whenever the library moves. */
export function usePlan(wishes: Wish[], enabled = true) {
  const api = useApi();
  return useReview(useKey("plan", packWishes(wishes)), (signal) => api.plan(wishes, { signal }), enabled && wishes.length > 0);
}

/** Replan the exact wishes behind a short-lived server review handle. */
export function usePlanReview(handle: string, enabled = true) {
  const api = useApi();
  return useReview(useKey("review", handle), (signal) => api.planReview(handle, [], { signal }), enabled && Boolean(handle));
}

/** How a change is going. Asked quickly while it runs, and never again once it is finished. */
export function useRun(changeId: string) {
  const api = useApi();
  return useQuery({
    queryKey: ["change", api.target, changeId],
    queryFn: ({ signal }) => api.change(changeId, { signal }),
    refetchInterval: (query) => (query.state.data?.finished ? false : 800),
    staleTime: 0,
  });
}

/** The computer we are on decides, and says so with every answer. */
export function useMayChange(): boolean {
  const { data, isError } = useOverview();
  return !isError && Boolean(data?.computer?.canChange);
}

/**
 * This computer asks, limits and lets go of the others, so it decides about that wherever we are.
 * A failed read cannot establish or renew permission.
 */
export function useMayChangeHere(): boolean {
  const { data, isError } = useComputerOverview(true);
  return !isError && !data?.seenAt && Boolean(data?.computer?.canChange);
}

export function useRefresh(): () => Promise<void> {
  const client = useQueryClient();
  return useMemo(() => async () => {
    // The house may have grown a floor for a new room.
    await Promise.all([client.invalidateQueries({ queryKey: [LIBRARY] }), client.invalidateQueries({ queryKey: ["house"] })]);
  }, [client]);
}

/** Keeps every answer above fresh for as long as somebody looks. */
export function useLiveLibrary(revision: string | undefined): void {
  const api = useApi();
  const refresh = useRefresh();
  const known = revision !== undefined;
  useEffect(() => {
    if (!known) return;
    const ended = new AbortController();
    const { signal } = ended;
    void follow(revision, (last) => api.awaitChange(last, WAIT_SECONDS, { signal }), refresh, signal);
    return () => { ended.abort(); };
    // The loop carries the revision on by itself, so a new one must not start a second loop.
  }, [api, refresh, known]);
}

