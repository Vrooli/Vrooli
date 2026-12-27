import { create } from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { type App, AppState, GetAppResponseSchema, type GetOverviewResponse, ListPartsResponseSchema, PartState, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useEffect, useMemo } from "react";
import { LOCAL } from "../api/answer";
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

export function useOverview() {
  const api = useApi();
  return useQuery({ queryKey: useKey("overview"), queryFn: ({ signal }) => api.overview({ signal }), refetchInterval: ({ state: { data } }) => measureAgain(data && data.memory !== undefined) });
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
  return useQuery({ enabled: useAnswers(), queryKey: useKey("here", past !== undefined), queryFn: ({ signal }): Promise<AppList> => (past ? Promise.resolve({ apps: past.rooms, kinds: [], unreadable: [], kept: [] }) : api.all({ shelves: HERE_SHELVES }, { signal })), refetchInterval: ({ state: { data } }) => measureAgain(data && isMeasured(data.apps.filter((app) => app.state === AppState.ON))) });
}

export function useAppPages(filter: AppFilter, pageSize: number, enabled = true) {
  const api = useApi();
  const query = useInfiniteQuery({
    queryKey: useKey("pages", pageSize, filter),
    queryFn: ({ signal, pageParam }) => api.page(filter, pageSize, pageParam, { signal }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextPageToken || undefined,
    placeholderData: keepPreviousData,
    enabled,
  });
  const apps = useMemo<App[]>(() => query.data?.pages.flatMap((page) => page.apps) ?? [], [query.data]);
  return { ...query, apps, first: query.data?.pages[0] };
}

export function useApp(appId: string) {
  const api = useApi();
  const past = usePast();
  const kept = past?.rooms.find((app) => app.id === appId);
  return useQuery({ enabled: useAnswers(), queryKey: useKey("app", appId, kept !== undefined), queryFn: ({ signal }) => (kept ? Promise.resolve(create(GetAppResponseSchema, { detail: { app: kept } })) : api.app(appId, { signal })), refetchInterval: ({ state: { data } }) => measureAgain(data && isMeasured(data.detail?.app?.state === AppState.ON ? [data.detail.app] : [])) });
}

export function useParts() {
  const api = useApi();
  const past = usePast();
  return useQuery({ enabled: useAnswers(), queryKey: useKey("parts", past !== undefined), queryFn: ({ signal }) => (past ? Promise.resolve(create(ListPartsResponseSchema, { parts: past.parts })) : api.parts({ signal })), refetchInterval: ({ state: { data } }) => measureAgain(data && isMeasured(data.parts.filter((part) => part.state === PartState.AWAKE))) });
}

/** A plan runs out. Somebody who reads slowly still gets a yes that counts. */
export const planAgain = (plan: PlanChangeResponse | undefined): number | false => (plan?.expiresAt ? Math.max(timestampMs(plan.expiresAt) - Date.now() - PLAN_MARGIN_MS, PLAN_MARGIN_MS) : false);

/** What a wish would do. Asked again whenever the library moves, so a yes is never for an old plan. */
export function usePlan(wishes: Wish[], enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: useKey("plan", packWishes(wishes)),
    queryFn: ({ signal }) => api.plan(wishes, { signal }),
    enabled: enabled && wishes.length > 0,
    refetchInterval: ({ state: { data } }) => planAgain(data),
    staleTime: 0,
    gcTime: 0,
  });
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
export const useMayChange = (): boolean => useOverview().data?.computer?.canChange ?? false;

/**
 * This computer asks, limits and lets go of the others, so it decides about that wherever we are.
 * When it cannot be asked, the button stays, and a refusal says why.
 */
export function useMayChangeHere(): boolean {
  const api = useApi();
  const { data, isError } = useQuery({ queryKey: [LIBRARY, LOCAL, "overview"], queryFn: ({ signal }) => api.overviewHere({ signal }) });
  return data?.computer?.canChange ?? isError;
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

