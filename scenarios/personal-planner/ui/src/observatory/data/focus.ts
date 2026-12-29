import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { fetchTodayAllocations } from "../../api/calendar";
import { endFocus, fetchCurrentFocus, fetchPauseReasons, pauseFocus, recordPauseReason, resumeFocus, startBreak, startFocus, type FocusSession } from "../../api/focus";
import { workClient } from "../../api/work";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { focusElapsed, focusFigures, type FocusFigures, type FocusSnapshot } from "../model/focus";
import { dur } from "../model/format";
import { isoOf, type IsoDate } from "../model/time";
import { usePreferences } from "../state/preferences";
import { useToast } from "../state/toast";
import { commandKey } from "./commandKey";
import { refetchSharedOnMount } from "./queryKeys";
import { undoLapsed } from "./undo";

/**
 * Focus sessions over FocusService. One session runs or pauses per workspace;
 * the mini-bar, the focus scope and Today's Now card all read it here, so a
 * change made in one place shows everywhere at once.
 */

export type FocusStep = { id: string; title: string; done: boolean };

export type FocusView = {
  sessionId: string;
  workItemId: string;
  title: string;
  state: "running" | "paused";
  snapshot: FocusSnapshot;
  /** What the clock counts down from; null for an open session without an estimate. */
  targetMinutes: number | null;
  /** When today's reserved block for this work ends (minutes after midnight). */
  blockEnd: number | null;
  steps: FocusStep[];
  interruptions: number;
  /** Settings · Planning: count down from the estimate, or up from zero. */
  countsDown: boolean;
};

/** Something the owner can focus on. */
export type FocusWork = { id: string; title: string };

const ROOT = ["observatory", "focus"] as const;
const CURRENT = [...ROOT, "current"] as const;
/** The server is the clock; re-read it now and then to pick up changes made elsewhere. */
const RESYNC_MS = 60_000;

type Reply = { session: FocusSession; receivedAtMs: number };

function snapshotOf({ session, receivedAtMs }: Reply): FocusSnapshot {
  const running = session.state === "running";
  const segmentStartedAt = Number(session.activeStartedAtUnixSeconds);
  const workSeconds = Number(session.workSeconds);
  const bounded = workSeconds > 0 && session.mode !== "open" && session.mode !== "untimed";
  return {
    state: running ? "running" : "paused",
    working: running && segmentStartedAt > 0,
    activeSeconds: Number(session.activeSeconds),
    segmentStartedAt,
    serverNow: Number(session.serverNowUnixSeconds),
    receivedAtMs,
    // The server stops a countdown phase at its length; so does the display.
    capSeconds: bounded ? Number(session.activeSeconds) + Math.max(0, workSeconds - Number(session.phaseElapsedSeconds)) : 0,
  };
}

const today = (): IsoDate => isoOf(new Date());

function useCurrentReply() {
  return useQuery({
    queryKey: CURRENT,
    refetchOnMount: refetchSharedOnMount,
    queryFn: async (): Promise<Reply | null> => {
      const session = await fetchCurrentFocus();
      return session && session.state !== "ended" ? { session, receivedAtMs: Date.now() } : null;
    },
    refetchInterval: RESYNC_MS,
  });
}

function useFocusWork(workItemId: string) {
  return useQuery({
    queryKey: [...ROOT, "work", workItemId],
    enabled: !!workItemId,
    queryFn: async () => {
      const { workItem, steps } = await workClient.getWorkItem({ id: workItemId });
      return {
        remainingMinutes: workItem?.remainingMinutes ?? 0,
        steps: steps.map((s): FocusStep => ({ id: s.id, title: s.title, done: s.done })),
      };
    },
  });
}

function useBlockEnd(workItemId: string) {
  const date = today();
  return useQuery({
    queryKey: [...ROOT, "block", workItemId, date],
    enabled: !!workItemId,
    queryFn: async () => {
      const { allocations } = await fetchTodayAllocations(date);
      const block = allocations.find((a) => a.workItemId === workItemId && !a.dated && a.state === "accepted");
      return block ? block.startMinutes + block.durationMinutes : null;
    },
  });
}

function useInterruptions(sessionId: string) {
  const date = today();
  return useQuery({
    queryKey: [...ROOT, "interruptions", sessionId, date],
    enabled: !!sessionId,
    queryFn: async () => (await fetchPauseReasons(date)).filter((e) => e.sessionId === sessionId && e.reason === "interrupted").length,
  });
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export type FocusSessionApi = {
  focus: FocusView | null;
  loading: boolean;
  /** Starts focusing on `work`, ending any other session first. */
  start: (work: FocusWork) => Promise<boolean>;
  /** Pause when running, resume when paused. */
  toggle: () => Promise<void>;
  takeBreak: () => Promise<void>;
  logInterruption: () => Promise<void>;
  /** Ends the session and marks the work done, with Undo. */
  finish: () => Promise<void>;
};

export function useFocusSession(): FocusSessionApi {
  const { t } = useTranslation();
  const toast = useToast();
  const client = useQueryClient();
  const { focusCountsDown } = usePreferences().prefs.planning;
  const current = useCurrentReply();
  const reply = current.data ?? null;
  const session = reply?.session ?? null;
  const workItemId = session?.workItemId ?? "";
  const work = useFocusWork(workItemId);
  const blockEnd = useBlockEnd(workItemId);
  const interruptions = useInterruptions(session?.id ?? "");
  // One command at a time: a double click must not send a stale revision.
  const busy = useRef(false);

  const focus = useMemo<FocusView | null>(() => {
    if (!reply || !session) return null;
    const timed = session.mode === "timed" && session.workSeconds > 0n;
    const estimate = work.data?.remainingMinutes ?? 0;
    return {
      sessionId: session.id,
      workItemId: session.workItemId,
      title: session.title,
      state: session.state === "running" ? "running" : "paused",
      snapshot: snapshotOf(reply),
      targetMinutes: timed ? Number(session.workSeconds) / 60 : estimate > 0 ? estimate : null,
      blockEnd: blockEnd.data ?? null,
      steps: work.data?.steps ?? [],
      interruptions: interruptions.data ?? 0,
      countsDown: focusCountsDown,
    };
  }, [reply, session, work.data, blockEnd.data, interruptions.data, focusCountsDown]);

  const store = useCallback((next: FocusSession | null) => {
    client.setQueryData(CURRENT, next && next.state !== "ended" ? { session: next, receivedAtMs: Date.now() } : null);
  }, [client]);

  const run = useCallback(async (command: (s: FocusSession) => Promise<void>) => {
    const latest = client.getQueryData<Reply | null>(CURRENT)?.session;
    if (!latest || busy.current) return;
    busy.current = true;
    try {
      await command(latest);
    } catch (error) {
      toast(t(strings.observatory.focus.failed, { message: errorText(error) }));
      void client.invalidateQueries({ queryKey: CURRENT });
    } finally {
      busy.current = false;
    }
  }, [client, toast, t]);

  const start = useCallback(async (target: FocusWork) => {
    if (busy.current) return false;
    busy.current = true;
    try {
      const existing = client.getQueryData<Reply | null>(CURRENT)?.session;
      if (existing && existing.workItemId === target.id) return true;
      if (existing) await endFocus(existing, commandKey("focus-end"));
      store(await startFocus({ workItemId: target.id, title: target.title, mode: "open", idempotencyKey: commandKey("focus-start") }));
      return true;
    } catch (error) {
      toast(t(strings.observatory.focus.failed, { message: errorText(error) }));
      void client.invalidateQueries({ queryKey: CURRENT });
      return false;
    } finally {
      busy.current = false;
    }
  }, [client, store, toast, t]);

  const toggle = useCallback(() => run(async (s) => {
    const working = s.state === "running" && s.activeStartedAtUnixSeconds > 0n;
    store(working ? await pauseFocus(s, { idempotencyKey: commandKey("focus-pause") }) : await resumeFocus(s, commandKey("focus-resume")));
  }), [run, store]);

  const takeBreak = useCallback(() => run(async (s) => {
    // Pomodoro sessions have a real break phase; any other session pauses with "rest".
    const pomodoro = s.mode === "pomodoro" && s.cycleIndex < s.cycleCount;
    store(pomodoro ? await startBreak(s, commandKey("focus-break")) : await pauseFocus(s, { idempotencyKey: commandKey("focus-break"), pauseReason: "rest" }));
    toast(pomodoro
      ? t(strings.observatory.focus.breakFor, { d: dur(Number(s.breakSeconds) / 60) })
      : t(strings.observatory.focus.breakOpen), { ms: 3000 });
  }), [run, store, toast, t]);

  const logInterruption = useCallback(() => run(async (s) => {
    if (s.state === "paused") {
      await recordPauseReason({ sessionId: s.id, reason: "interrupted" });
    } else {
      // Recorded as a zero-length interrupted pause, so the clock keeps running.
      const paused = await pauseFocus(s, { idempotencyKey: commandKey("focus-int"), pauseReason: "interrupted" });
      store(await resumeFocus(paused, commandKey("focus-int-resume")));
    }
    void client.invalidateQueries({ queryKey: [...ROOT, "interruptions", s.id] });
    toast(t(strings.observatory.focus.interruptionLogged), { ms: 2200 });
  }), [run, store, client, toast, t]);

  const finish = useCallback(() => run(async (s) => {
    const ended = await endFocus(s, commandKey("focus-end"));
    store(null);
    const minutes = Math.round(Number(ended.activeSeconds) / 60);
    const title = ended.title;
    if (!s.workItemId) {
      toast(t(strings.observatory.focus.ended, { m: minutes, title }));
      return;
    }
    const { undoToken } = await workClient.completeWork({ id: s.workItemId, expectedRevision: 0n });
    void client.invalidateQueries();
    toast(t(strings.observatory.focus.endedDone, { m: minutes, title }), {
      undo: undoToken ? () => {
        workClient.undoWorkCommand({ undoToken })
          .then(() => client.invalidateQueries())
          .catch((error: unknown) => toast(undoLapsed(error) ? t(strings.observatory.focus.undoExpired) : t(strings.observatory.focus.failed, { message: errorText(error) })));
      } : undefined,
    });
  }), [run, store, client, toast, t]);

  return { focus, loading: current.isLoading, start, toggle, takeBreak, logInterruption, finish };
}

/** The live clock for a session: re-renders its caller once a second while it runs. */
export function useFocusClock(focus: FocusView | null): FocusFigures | null {
  const [now, setNow] = useState(() => Date.now());
  const ticking = !!focus && focus.snapshot.working;
  useEffect(() => {
    if (!ticking) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [ticking]);
  if (!focus) return null;
  const elapsed = focusElapsed(focus.snapshot, Math.max(now, focus.snapshot.receivedAtMs));
  return focusFigures(elapsed, focus.targetMinutes === null ? null : focus.targetMinutes * 60);
}
