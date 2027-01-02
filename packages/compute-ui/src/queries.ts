import { create, toJsonString } from '@bufbuild/protobuf';
import type { Timestamp } from '@bufbuild/protobuf/wkt';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { Query, QueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import type { Computer, GetComputerResponse } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState, GetComputerResponseSchema } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Change, ListOffersRequest, Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ChangeSchema, Gate, ListOffersRequestSchema, OperationState } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { WatchState } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';
import type { FindPlacesRequest, Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { FindPlacesRequestSchema, FindRentalChangeRequestSchema, TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import type { MessageInitShape } from '@bufbuild/protobuf';
import { useCompute } from './context.js';
import { toDate } from './format.js';
import { isOver } from './task.js';
import { isUnserved } from './unserved.js';

const ROOT = 'compute';
export const keys = {
  all: [ROOT] as const,
  computers: [ROOT, 'computers'] as const,
  computer: (id: string) => [ROOT, 'computer', id] as const,
  tasks: (computerId: string) => [ROOT, 'tasks', computerId] as const,
  task: (id: string) => [ROOT, 'task', id] as const,
  kinds: [ROOT, 'kinds'] as const,
  places: (request: string) => [ROOT, 'places', request] as const,
  offers: (request: string) => [ROOT, 'offers', request] as const,
  review: (change: string) => [ROOT, 'review', change] as const,
  operations: [ROOT, 'operations'] as const,
  ended: [ROOT, 'ended'] as const,
  receipt: (id: string) => [ROOT, 'receipt', id] as const,
  accounts: [ROOT, 'accounts'] as const,
  limit: [ROOT, 'limit'] as const,
  agents: [ROOT, 'agents'] as const,
  watcher: [ROOT, 'watcher'] as const,
  candidates: [ROOT, 'candidates'] as const,
  month: [ROOT, 'month'] as const,
  activity: [ROOT, 'activity'] as const,
  notices: [ROOT, 'notices'] as const,
  session: [ROOT, 'session'] as const,
};

const SECOND = 1000;

const changing = (c: Computer): boolean =>
  [ComputerState.STARTING, ComputerState.ENDING, ComputerState.PARKING, ComputerState.RETURNING].includes(c.state)
  || c.setup?.state === 'working' || c.setup?.state === 'needs_you';

/** A time counts for a minute either way, so a task that overruns isn't asked about every few seconds for hours. */
const isNear = (task: Task, now: number): boolean =>
  [task.createdAt, task.startsAt, task.startedAt, task.endsAt].some(at => at !== undefined && Math.abs(toDate(at).getTime() - now) < 60 * SECOND);
/** It starts as soon as it can, and nothing is said to hold it back. */
const isDue = (task: Task): boolean =>
  (task.state === TaskState.PLANNED || task.state === TaskState.WAITING_FOR_COMPUTER) && !task.startsAt && !task.hold && !task.stale;
/** Most start within seconds. One on a parked computer, or with a big folder on its way, looks the same for hours. */
const DUE_FOR = 5 * 60 * SECOND;

/**
 * Whether a task is about to start or end, or just did. A short one would otherwise come and go between two looks.
 * It remembers since when each task has been due, so every open page keeps its own.
 */
export function turningWatch(): (tasks: readonly Task[], now: Date) => boolean {
  const dueSince = new Map<string, number>();
  return (tasks, now) => {
    const at = now.getTime();
    const due = new Set(tasks.filter(isDue).map(task => task.id));
    for (const id of dueSince.keys()) if (!due.has(id)) dueSince.delete(id);
    for (const id of due) if (!dueSince.has(id)) dueSince.set(id, at);
    return tasks.some(task => !isOver(task) && (isNear(task, at) || at - (dueSince.get(task.id) ?? -Infinity) < DUE_FOR));
  };
}

/** A price someone is about to agree to. One that is stopped, by a limit or a key, has nothing to agree to. */
export const canAgree = (review: Review | undefined): boolean => review?.gate === Gate.UNSPECIFIED && review.digest !== '';
/** A price that is only for looking at. The one to agree to comes after the sign-in. */
export const isUnsigned = (review: Review | undefined): boolean => review?.gate === Gate.UNSPECIFIED && review.digest === '';
/** What a sign-in changes: what was refused, and prices that were only for looking at. */
export const waitsForSignIn = (query: Query): boolean =>
  query.state.status === 'error' || (query.queryKey[1] === 'review' && isUnsigned(query.state.data as Review | undefined));
const isAgreeable = (query: Query): boolean => query.queryKey[1] === 'review' && canAgree(query.state.data as Review | undefined);

/**
 * Everything on screen is asked for again after a change, apart from a price
 * someone is about to agree to. It could move under their finger, and a review
 * used in another tab would quietly become a new one, good for a second rental.
 */
export const refresh = (client: QueryClient): Promise<void> =>
  client.invalidateQueries({ queryKey: keys.all, predicate: query => !isAgreeable(query) });

export const useRefresh = (): (() => Promise<void>) => {
  const client = useQueryClient();
  return () => refresh(client);
};

export function useComputers() {
  const { clients } = useCompute();
  return useQuery({
    queryKey: keys.computers,
    queryFn: ({ signal }) => clients.computers.listComputers({}, { signal }),
    refetchInterval: query => (query.state.data?.computers.some(changing) ? 3 : 15) * SECOND,
  });
}

export function useComputer(id: string) {
  const { clients } = useCompute();
  const client = useQueryClient();
  return useQuery<GetComputerResponse>({
    queryKey: keys.computer(id),
    queryFn: ({ signal }) => clients.computers.getComputer({ id }, { signal }),
    // The list already has it, so the page opens with its name and picture in place.
    placeholderData: (): GetComputerResponse | undefined => {
      const listed = client.getQueryData<{ computers: Computer[] }>(keys.computers)?.computers.find(c => c.id === id);
      return listed && create(GetComputerResponseSchema, { computer: listed });
    },
    refetchInterval: query => (query.state.data?.computer && changing(query.state.data.computer) ? 3 : 10) * SECOND,
    enabled: id !== '',
    retry: askTwice,
  });
}

export const isMissing = (error: unknown): boolean => error instanceof ConnectError && error.code === Code.NotFound;
/** The server wants to know who is asking before it shows this. */
export const isLocked = (error: unknown): boolean =>
  error instanceof ConnectError && (error.code === Code.Unauthenticated || error.code === Code.PermissionDenied);
/** Once more after a hiccup. What isn't there, or is locked, will be the same a second later. */
export const askTwice = (count: number, error: unknown): boolean => !isMissing(error) && !isLocked(error) && !isUnserved(error) && count < 1;

/** Tasks from a little before now, for a day and more ahead. Empty id means every computer. */
export function useTasks(computerId = '', enabled = true) {
  const { clients, clock } = useCompute();
  const [isTurning] = useState(turningWatch);
  return useQuery({
    queryKey: keys.tasks(computerId),
    queryFn: ({ signal }) => {
      const now = clock().getTime();
      return clients.tasks.listTasks({
        computerId,
        from: timestampFromDate(new Date(now - 24 * 3600 * SECOND)),
        to: timestampFromDate(new Date(now + 7 * 24 * 3600 * SECOND)),
      }, { signal });
    },
    refetchInterval: query => (isTurning(query.state.data?.tasks ?? [], clock()) ? 3 : 15) * SECOND,
    enabled,
  });
}

export function useTask(id: string) {
  const { clients, clock } = useCompute();
  const [isTurning] = useState(turningWatch);
  return useQuery({
    queryKey: keys.task(id),
    queryFn: ({ signal }) => clients.tasks.getTask({ id }, { signal }),
    refetchInterval: query => (isTurning(query.state.data?.task ? [query.state.data.task] : [], clock()) ? 3 : 10) * SECOND,
    enabled: id !== '',
    retry: askTwice,
  });
}

export function useTaskKinds() {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.kinds, queryFn: ({ signal }) => clients.tasks.listKinds({}, { signal }), staleTime: 60 * SECOND, retry: askTwice });
}

export function usePlaces(request: MessageInitShape<typeof FindPlacesRequestSchema> | undefined) {
  const { clients } = useCompute();
  const message: FindPlacesRequest | undefined = request && create(FindPlacesRequestSchema, request);
  return useQuery({
    queryKey: keys.places(message ? toJsonString(FindPlacesRequestSchema, message) : ''),
    queryFn: ({ signal }) => clients.tasks.findPlaces(message ?? {}, { signal }),
    enabled: message !== undefined,
    // The last answer stays in place while the next one is worked out, so nothing jumps.
    placeholderData: previous => previous,
    refetchInterval: 30 * SECOND,
  });
}

/** The rental change a longer run or another time would need. None when its computer has the time. */
export function useRentalChange(taskId: string, wish: MessageInitShape<typeof FindRentalChangeRequestSchema>['wish']) {
  const { clients } = useCompute();
  const message = create(FindRentalChangeRequestSchema, { taskId, wish });
  return useQuery({
    queryKey: [ROOT, 'rental-change', toJsonString(FindRentalChangeRequestSchema, message)],
    queryFn: ({ signal }) => clients.tasks.findRentalChange(message, { signal }),
    enabled: message.wish.case !== undefined,
  });
}

export function useOffers(request: MessageInitShape<typeof ListOffersRequestSchema>) {
  const { clients } = useCompute();
  const message: ListOffersRequest = create(ListOffersRequestSchema, request);
  return useQuery({
    queryKey: keys.offers(toJsonString(ListOffersRequestSchema, message)),
    queryFn: ({ signal }) => clients.rental.listOffers(message, { signal }),
    placeholderData: previous => previous,
    refetchInterval: 60 * SECOND,
  });
}

/** Who is asking. Read once there is something to agree to, never just for looking. */
export function useSession(enabled: boolean) {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.session, queryFn: async () => await clients.door.session() ?? null, enabled, staleTime: 60 * SECOND });
}

/**
 * What a change costs and touches, asked again before it runs out. There is
 * no answer for a changed choice until the server has given one.
 */
export function useReview(change: MessageInitShape<typeof ChangeSchema> | undefined) {
  const { clients, clock } = useCompute();
  const message: Change | undefined = change && create(ChangeSchema, change);
  useSession(message !== undefined);
  return useQuery({
    queryKey: keys.review(message ? toJsonString(ChangeSchema, message) : ''),
    queryFn: async ({ signal }) => {
      const { review } = await clients.rental.reviewChange({ change: message }, { signal });
      if (!review) throw new ConnectError('The review came back empty', Code.Internal);
      return review;
    },
    enabled: message !== undefined,
    gcTime: 0,
    staleTime: 0,
    refetchOnWindowFocus: query => !canAgree(query.state.data),
    refetchOnReconnect: query => !canAgree(query.state.data),
    // Every review is one of a kind, also when it says the same.
    structuralSharing: false,
    refetchInterval: query => {
      const expires: Timestamp | undefined = query.state.data?.expiresAt;
      return expires && !canAgree(query.state.data) ? Math.max(SECOND, toDate(expires).getTime() - clock().getTime() - 10 * SECOND) : false;
    },
  });
}

export function useOperations(enabled = true) {
  const { clients } = useCompute();
  return useQuery({
    enabled,
    queryKey: keys.operations,
    queryFn: ({ signal }) => clients.rental.listOperations({ open: true }, { signal }),
    // An agent's question can wait a day. Only what is under way changes by the second.
    refetchInterval: query => (query.state.data?.operations.some(one => one.state !== OperationState.WAITING_FOR_ANSWER) ? 2 : 30) * SECOND,
  });
}

/** Every change asked for about one computer, finished ones too. */
export function useComputerOperations(computerId: string) {
  const { clients } = useCompute();
  return useQuery({
    // Under the same key, so whatever refreshes operations refreshes these.
    queryKey: [...keys.operations, computerId],
    queryFn: ({ signal }) => clients.rental.listOperations({ computerId }, { signal }),
  });
}

export function useEnded(enabled = true) {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.ended, queryFn: ({ signal }) => clients.rental.listEnded({ limit: 200 }, { signal }), enabled });
}

export function useReceipt(rentalId: string) {
  const { clients } = useCompute();
  return useQuery({
    queryKey: keys.receipt(rentalId),
    queryFn: ({ signal }) => clients.rental.getReceipt({ rentalId }, { signal }),
    refetchInterval: query => (query.state.data?.receipt?.reallyGone === false ? 5 * SECOND : false),
    retry: askTwice,
  });
}

export function useAccounts(enabled = true) {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.accounts, queryFn: ({ signal }) => clients.accounts.listAccounts({}, { signal }), enabled });
}

export function useLimit() {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.limit, queryFn: ({ signal }) => clients.accounts.getLimit({}, { signal }) });
}

export function useAgents(enabled = true) {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.agents, queryFn: ({ signal }) => clients.accounts.listAgentAllowances({}, { signal }), enabled });
}

export function useWatcher() {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.watcher, queryFn: ({ signal }) => clients.watch.getWatcher({}, { signal }),
    // Setting one up takes seconds, and its key follows on its own.
    refetchInterval: query => (query.state.data?.watcher?.state === WatchState.INSTALLING ? 3 : 60) * SECOND });
}

export function useCandidates() {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.candidates, queryFn: ({ signal }) => clients.watch.listCandidates({}, { signal }) });
}

export function useMonth(enabled = true) {
  const { clients } = useCompute();
  return useQuery({
    queryKey: keys.month,
    queryFn: ({ signal }) => clients.costs.getMonth({}, { signal }),
    refetchInterval: 60 * SECOND,
    enabled,
  });
}

export function useActivity() {
  const { clients } = useCompute();
  return useQuery({
    queryKey: keys.activity,
    queryFn: ({ signal }) => clients.activity.listActivity({ limit: 50 }, { signal }),
    refetchInterval: 15 * SECOND,
  });
}

export function useNotices() {
  const { clients } = useCompute();
  return useQuery({ queryKey: keys.notices, queryFn: ({ signal }) => clients.activity.getNotices({}, { signal }) });
}
