import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";

import {
  createCalendarEvent, getCalendarEvent, lookupCalendarEventByIdempotencyKey, updateCalendarEvent,
  CalendarEventRequestError, type CalendarEvent, type CalendarEventInput,
} from "../../api/calendar";
import { useWorkspaceSession } from "../../features/access/workspaceSession";
import { sameCalendarEventInput } from "../model/calendarEvent";
import {
  pendingCalendarCreates, removePendingCalendarCreate, tryQueuePendingCalendarCreate, usePendingCalendarCreates,
  type PendingCalendarCreate,
} from "./calendarPending";
import { calendarKeys } from "./queryKeys";
import { refreshPlan } from "./work";

/** The outcomes the event editor can act on: an expired workspace, changed state, bad fields, an unknown reply, or local storage denial. */
export type CalendarEventFailure = "access" | "conflict" | "invalid" | "storage" | "uncertain";

export type CalendarEventSaveResult =
  | { status: "created"; event: CalendarEvent }
  | { status: "pending"; pending: PendingCalendarCreate }
  | { status: "failed"; failure: CalendarEventFailure; event?: CalendarEvent };

export type PendingCheckState = "checking" | "done" | CalendarEventFailure;

export function calendarEventFailure(error: unknown): CalendarEventFailure {
  if (error instanceof CalendarEventRequestError) {
    if (error.status === 401 || error.status === 403) return "access";
    if (error.status === 404 || error.status === 409) return "conflict";
    if (error.status >= 400 && error.status < 500) return "invalid";
  }
  return "uncertain";
}

const offline = () => typeof navigator !== "undefined" && !navigator.onLine;

function queueCreate(workspace: string, entry: Omit<PendingCalendarCreate, "workspace">): CalendarEventSaveResult {
  const result = tryQueuePendingCalendarCreate(workspace, entry);
  if (result.status === "pending") return { status: "pending", pending: result.entry };
  if (result.status === "conflict") return { status: "failed", failure: "conflict" };
  return { status: "failed", failure: result.reason };
}

function discardStored(workspace: string, key: string): void {
  try {
    removePendingCalendarCreate(workspace, key);
  } catch {
    // The server already settled the create; the idempotent exact-key check can retire it later.
  }
}

async function settleCreated(client: QueryClient, key: string, event: CalendarEvent): Promise<void> {
  client.setQueryData(calendarKeys.event(event.id), event);
  client.setQueryData(calendarKeys.eventCommand(key), event);
  await refreshPlan(client);
}

async function lookupAccepted(key: string, input: CalendarEventInput): Promise<{ event?: CalendarEvent; catalogue?: CalendarEvent; failure?: CalendarEventFailure }> {
  const found = await lookupCalendarEventByIdempotencyKey(key);
  if (!found) return {};
  if (!sameCalendarEventInput(found, input)) return { failure: "conflict", catalogue: found };
  return { event: found };
}

const inFlight = new Map<string, Promise<CalendarEventSaveResult>>();

/**
 * Exact-key reconciliation after a disconnect: read the command key first,
 * and send the reviewed payload only when the server confirms no event exists
 * for it. Any uncertain lookup leaves the pending reviewed draft untouched.
 */
export function reconcilePendingCalendarCreate(
  workspace: string, entry: PendingCalendarCreate, client: QueryClient,
): Promise<CalendarEventSaveResult> {
  if (!workspace || entry.workspace !== workspace) {
    return Promise.resolve({ status: "failed", failure: "access" });
  }
  const id = `${workspace}\u0000${entry.key}`;
  const running = inFlight.get(id);
  if (running) return running;
  const work = (async (): Promise<CalendarEventSaveResult> => {
    try {
      const found = await lookupAccepted(entry.key, entry.input);
      if (found.failure) return { status: "failed", failure: found.failure, event: found.catalogue };
      if (found.event) {
        discardStored(workspace, entry.key);
        await settleCreated(client, entry.key, found.event);
        return { status: "created", event: found.event };
      }
      const event = await createCalendarEvent(entry.input, entry.key);
      discardStored(workspace, entry.key);
      await settleCreated(client, entry.key, event);
      return { status: "created", event };
    } catch (error) {
      const failure = calendarEventFailure(error);
      if (failure === "conflict") {
        // A racing retry may have committed between our lookup and create; check the exact key once.
        try {
          const found = await lookupAccepted(entry.key, entry.input);
          if (found.event) {
            discardStored(workspace, entry.key);
            await settleCreated(client, entry.key, found.event);
            return { status: "created", event: found.event };
          }
          if (found.failure) return { status: "failed", failure: found.failure, event: found.catalogue };
        } catch (again) {
          return { status: "failed", failure: calendarEventFailure(again) };
        }
      }
      return { status: "failed", failure };
    }
  })().finally(() => { inFlight.delete(id); });
  inFlight.set(id, work);
  return work;
}

async function saveNewCreate(workspace: string, entry: Omit<PendingCalendarCreate, "workspace">, client: QueryClient): Promise<CalendarEventSaveResult> {
  if (!workspace) return { status: "failed", failure: "access" };
  if (offline()) {
    return queueCreate(workspace, entry);
  }
  try {
    const event = await createCalendarEvent(entry.input, entry.key);
    discardStored(workspace, entry.key);
    await settleCreated(client, entry.key, event);
    return { status: "created", event };
  } catch (error) {
    const failure = calendarEventFailure(error);
    if (failure === "uncertain") {
      return queueCreate(workspace, entry);
    }
    if (failure === "conflict") {
      try {
        const found = await lookupAccepted(entry.key, entry.input);
        if (found.event) {
          discardStored(workspace, entry.key);
          await settleCreated(client, entry.key, found.event);
          return { status: "created", event: found.event };
        }
        return { status: "failed", failure: "conflict", event: found.catalogue };
      } catch (lookupError) {
        return { status: "failed", failure: calendarEventFailure(lookupError) };
      }
    }
    return { status: "failed", failure };
  }
}

async function saveUpdate(workspace: string, event: CalendarEvent, input: CalendarEventInput, client: QueryClient): Promise<CalendarEventSaveResult> {
  if (!workspace) return { status: "failed", failure: "access" };
  try {
    const saved = await updateCalendarEvent(event.id, input, event.revision);
    client.setQueryData(calendarKeys.event(saved.id), saved);
    await refreshPlan(client);
    return { status: "created", event: saved };
  } catch (error) {
    return { status: "failed", failure: calendarEventFailure(error) };
  }
}

/** One event's current durable fields and revision; the editor freezes the revision it reviewed. */
export function useCalendarEvent(id: string | null) {
  return useQuery({
    queryKey: calendarKeys.event(id ?? ""),
    enabled: !!id,
    queryFn: () => getCalendarEvent(id ?? ""),
    retry: false, refetchOnWindowFocus: true, staleTime: 0,
  });
}

/**
 * Manual calendar event commands scoped to the verified workspace. A reviewed
 * offline create is persisted under that workspace's key, and every reconnect
 * check uses the same idempotency key before any write is attempted.
 */
export function useManualCalendarEvents(autoSync = false) {
  const client = useQueryClient();
  const workspace = useWorkspaceSession()?.workspace ?? null;
  const pending = usePendingCalendarCreates(workspace);
  const [states, setStates] = useState<Record<string, PendingCheckState>>({});
  const [syncing, setSyncing] = useState(false);
  const initialWorkspace = useRef<string | null>(null);

  const saveCreate = useCallback((entry: Omit<PendingCalendarCreate, "workspace">) =>
    saveNewCreate(workspace ?? "", entry, client), [client, workspace]);

  const updateEvent = useCallback((event: CalendarEvent, input: CalendarEventInput) =>
    saveUpdate(workspace ?? "", event, input, client), [client, workspace]);

  const checkPending = useCallback(async (entry: PendingCalendarCreate): Promise<CalendarEventSaveResult> => {
    if (!workspace || entry.workspace !== workspace) return { status: "failed", failure: "access" };
    setStates((current) => ({ ...current, [entry.key]: "checking" }));
    const result = await reconcilePendingCalendarCreate(workspace, entry, client);
    setStates((current) => ({
      ...current,
      [entry.key]: result.status === "created" ? "done" : result.status === "pending" ? "uncertain" : result.failure,
    }));
    return result;
  }, [client, workspace]);

  const checkAll = useCallback(async (): Promise<CalendarEventSaveResult[]> => {
    if (!workspace) return [];
    setSyncing(true);
    const results: CalendarEventSaveResult[] = [];
    try {
      for (const entry of pendingCalendarCreates(workspace)) results.push(await checkPending(entry));
    } finally {
      setSyncing(false);
    }
    return results;
  }, [checkPending, workspace]);

  const discardPending = useCallback((key: string) => {
    if (!workspace) return;
    try {
      removePendingCalendarCreate(workspace, key);
    } catch {
      setStates((current) => ({ ...current, [key]: "storage" }));
      return;
    }
    setStates((current) => Object.fromEntries(Object.entries(current).filter(([entryKey]) => entryKey !== key)));
  }, [workspace]);

  useEffect(() => {
    if (!autoSync || !workspace) return;
    const onOnline = () => { void checkAll(); };
    window.addEventListener("online", onOnline);
    return () => window.removeEventListener("online", onOnline);
  }, [autoSync, checkAll, workspace]);

  useEffect(() => {
    if (!autoSync || !workspace || initialWorkspace.current === workspace) return;
    initialWorkspace.current = workspace;
    if (!offline() && pendingCalendarCreates(workspace).length) void checkAll();
  }, [autoSync, checkAll, workspace]);

  return { workspace, pending, states, syncing, saveCreate, updateEvent, checkPending, checkAll, discardPending };
}
