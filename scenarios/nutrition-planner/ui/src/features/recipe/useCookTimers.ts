import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { getCookingSession, saveCookingSession, syncCookingTimers, type CookingSession, type Timer } from "../../api/cooking";
import { connectionFailed, isOnline } from "../offline/actualDrafts";
import { cookSessionIdentity, matchesCookSession } from "./cookYieldDraft";
import { createTimerClock, timerClockNow, timerClockUncertain } from "./cookTimerClock";
import {
  applyTimerIntents, claimCookExpiry, cookExpiryIdentity, isCookSessionNotice, publishCookSession,
  readCookTimerDraft, sameTimerBase, saveCookTimerDraft, sessionNoticeKey, timerDraftKey, timerSecondsElapsed,
  withCookTimerLock, type TimerDraft, type TimerIntent,
} from "./cookTimerIntents";

type TimerIssue = "changed" | "unavailable" | "refreshFailed" | "cannotApply" | "storage";
type TimerOptions = {
  session?: CookingSession;
  online: boolean;
  onSession: (session: CookingSession, base: CookingSession) => void;
};

function sameSession(a: CookingSession, b: CookingSession) {
  return a.workspaceId === b.workspaceId && a.id === b.id &&
    matchesCookSession(cookSessionIdentity(a), b);
}

function saveTimers(base: CookingSession, eventId: string, timers: Timer[]) {
  return saveCookingSession({
    workspaceId: base.workspaceId, sessionId: base.id, eventId, expectedVersion: base.version,
    currentStepIndex: base.currentStepIndex, completedSteps: base.completedSteps, timers, finish: false, actualYield: "", yieldUnit: "",
  });
}

function isRevisionConflict(error: unknown) {
  return error instanceof ConnectError && error.code === Code.Aborted;
}

export function useCookTimers({ session, online, onSession }: TimerOptions) {
  const key = session ? timerDraftKey(session.workspaceId, session.id) : "";
  const [draft, setDraft] = useState<TimerDraft>();
  const [issue, setIssue] = useState<TimerIssue>();
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(Date.now);
  const [clockUncertain, setClockUncertain] = useState(true);
  const [announcementsReady, setAnnouncementsReady] = useState(false);
  const [announcements, setAnnouncements] = useState<{ key: string; stepId: string }[]>([]);
  const clock = useRef(createTimerClock());
  const active = useRef({ key, session, onSession });
  active.current = { key, session, onSession };
  const refreshFlight = useRef<{ key: string; repeat: boolean; request: Promise<void> }>();
  const actionFlight = useRef("");
  const lastDeadlineCheck = useRef(-Infinity);
  const considered = useRef(new Set<string>());

  const rememberDraft = useCallback((scope: string, next?: TimerDraft) => {
    const saved = saveCookTimerDraft(scope, next);
    if (active.current.key === scope) {
      if (saved) setDraft(next);
      else setIssue("storage");
    }
    return saved;
  }, []);

  const accept = useCallback((scope: string, next: CookingSession, base: CookingSession, notify: boolean) => {
    const current = active.current;
    if (current.key !== scope || !current.session || !sameSession(current.session, base)) return false;
    if (sameSession(base, next) && next.version < current.session.version && current.session.version > base.version) return false;
    current.onSession(next, base);
    active.current = { ...current, session: next };
    if (notify && next.version !== current.session.version) publishCookSession(next);
    return true;
  }, []);

  const refresh = useCallback(function reconcile(): Promise<void> {
    const scope = key;
    const base = active.current.session;
    if (!scope || !base || active.current.key !== scope || !isOnline()) return Promise.resolve();
    const existing = refreshFlight.current;
    if (existing?.key === scope) {
      existing.repeat = true;
      return existing.request;
    }
    const flight = { key: scope, repeat: false, request: Promise.resolve() };
    refreshFlight.current = flight;
    setAnnouncementsReady(false);
    flight.request = (async () => {
      try {
        if (readCookTimerDraft(scope)) {
          await withCookTimerLock(scope, async () => {
            const pending = readCookTimerDraft(scope);
            if (!pending || active.current.key !== scope || !isOnline()) return;
            const latest = await getCookingSession(base.workspaceId, base.id, { fresh: true });
            if (!accept(scope, latest, base, false)) return;
            if (!pending.uncertainClock && sameTimerBase(pending, latest)) {
              const timers = applyTimerIntents(latest.timers, pending.intents);
              if (timers) {
                try {
                  const saved = await saveTimers(latest, pending.eventId, timers);
                  accept(scope, saved, latest, true);
                  rememberDraft(scope);
                } catch (reason) {
                  if (!isRevisionConflict(reason)) throw reason;
                }
              } else setIssue("cannotApply");
            }
          });
        }
        const basis = active.current.session;
        if (!basis || active.current.key !== scope || !isOnline()) return;
        const sample = await syncCookingTimers(base.workspaceId, base.id);
        if (!accept(scope, sample.session, basis, true)) return;
        clock.current = createTimerClock(sample.serverNow);
        setNow(timerClockNow(clock.current));
        setClockUncertain(false);
        setAnnouncementsReady(true);
        setIssue((current) => current === "refreshFailed" ? undefined : current);
      } catch {
        if (active.current.key === scope && isOnline()) setIssue((current) => current ?? "refreshFailed");
      } finally {
        if (refreshFlight.current === flight) {
          refreshFlight.current = undefined;
          if (flight.repeat && active.current.key === scope) void reconcile();
        }
      }
    })();
    return flight.request;
  }, [accept, key, rememberDraft]);

  useEffect(() => {
    setDraft(key ? readCookTimerDraft(key) : undefined);
    setIssue(undefined);
    setBusy(false);
    clock.current = createTimerClock();
    setClockUncertain(true);
    setAnnouncementsReady(false);
    setNow(timerClockNow(clock.current));
    lastDeadlineCheck.current = -Infinity;
    considered.current.clear();
    setAnnouncements([]);
    if (!key) return;
    const onStorage = (event: StorageEvent) => {
      if (event.key === key || event.key === null) setDraft(readCookTimerDraft(key));
      if (event.key === key || event.key === null || event.key === sessionNoticeKey && isCookSessionNotice(event.newValue, key)) {
        void refresh();
      }
    };
    const checkForeground = () => {
      if (document.visibilityState === "visible") void refresh();
    };
    window.addEventListener("storage", onStorage);
    window.addEventListener("focus", checkForeground);
    document.addEventListener("visibilitychange", checkForeground);
    const interval = window.setInterval(() => {
      setNow(timerClockNow(clock.current));
      setClockUncertain(timerClockUncertain(clock.current));
    }, 1000);
    return () => {
      window.removeEventListener("storage", onStorage);
      window.removeEventListener("focus", checkForeground);
      document.removeEventListener("visibilitychange", checkForeground);
      window.clearInterval(interval);
    };
  }, [key, refresh]);

  useEffect(() => {
    if (key && online) void refresh();
    else setAnnouncementsReady(false);
  }, [key, online, refresh]);

  useEffect(() => {
    if (!session || session.status !== "active" || !online) return;
    const due = session.timers.some((timer) =>
      !timer.pausedAt && !timer.expiredAt && timerSecondsElapsed(timer, now) >= Number(timer.durationSeconds));
    if ((due || clockUncertain) && performance.now() - lastDeadlineCheck.current >= 2500) {
      lastDeadlineCheck.current = performance.now();
      if (!refreshFlight.current) void refresh();
    }
  }, [clockUncertain, now, online, refresh, session]);

  useEffect(() => {
    if (!session || session.status !== "active" || !online || !announcementsReady || document.visibilityState !== "visible") return;
    for (const timer of session.timers) {
      if (!timer.expiredAt) continue;
      const identity = cookExpiryIdentity(session, timer);
      if (considered.current.has(identity)) continue;
      considered.current.add(identity);
      void claimCookExpiry(identity).then((claimed) => {
        const current = active.current;
        if (claimed && current.key === key && current.session?.timers.some((item) => cookExpiryIdentity(session, item) === identity)) {
          setAnnouncements((list) => [...list, { key: identity, stepId: timer.stepId }]);
        }
      });
    }
  }, [announcementsReady, key, now, online, session]);

  const pendingMatches = Boolean(draft && session && sameTimerBase(draft, session));
  const pendingTimers = useMemo(() => draft && session && pendingMatches ? applyTimerIntents(session.timers, draft.intents) : undefined,
    [draft, pendingMatches, session]);
  const conflict = Boolean(draft && (!pendingMatches || !pendingTimers || online && draft.uncertainClock));
  const timers = !conflict && pendingTimers ? pendingTimers : session?.timers;

  async function run(intent: TimerIntent): Promise<boolean> {
    const base = active.current.session;
    if (!base || !key || base.status !== "active" || actionFlight.current === key) return false;
    actionFlight.current = key;
    setBusy(true);
    setIssue(undefined);
    try {
      return await withCookTimerLock(key, async () => {
        if (active.current.key !== key) return false;
        const pending = readCookTimerDraft(key);
        const eventId = crypto.randomUUID();
        const intents = [...(pending?.intents ?? []), intent];
        if (pending && !sameTimerBase(pending, base)) {
          setIssue("changed");
          return false;
        }
        const proposed = applyTimerIntents(base.timers, intents);
        if (!proposed) {
          setIssue("cannotApply");
          return false;
        }
        const staged = { startedAt: base.startedAt, baseVersion: base.version.toString(), eventId,
          uncertainClock: pending?.uncertainClock || timerClockUncertain(clock.current), intents };
        if (!isOnline()) return rememberDraft(key, staged);
        // A stored offline action is reviewed by reconnect or the explicit
        // reapply control, never silently combined with a later online click.
        if (pending) return false;
        try {
          const next = await saveTimers(base, eventId, proposed);
          return accept(key, next, base, true);
        } catch (reason) {
          if (isRevisionConflict(reason)) setIssue("changed");
          else if (connectionFailed(reason)) return rememberDraft(key, staged);
          else setIssue("unavailable");
          return false;
        }
      });
    } finally {
      if (actionFlight.current === key) actionFlight.current = "";
      if (active.current.key === key) {
        setBusy(false);
        if (isOnline()) void refresh();
      }
    }
  }

  async function retryDraft(): Promise<void> {
    const base = active.current.session;
    if (!base || !key || !draft || !isOnline() || timerClockUncertain(clock.current) || actionFlight.current === key) return;
    actionFlight.current = key;
    setBusy(true);
    setIssue(undefined);
    try {
      await withCookTimerLock(key, async () => {
        if (active.current.key !== key || readCookTimerDraft(key)?.eventId !== draft.eventId) return;
        const latest = await getCookingSession(base.workspaceId, base.id, { fresh: true });
        if (!accept(key, latest, base, false)) return;
        if (latest.status !== "active" || !sameSession(latest, base) || latest.version !== base.version || latest.startedAt !== draft.startedAt) {
          setIssue("changed");
          return;
        }
        const at = timerClockNow(clock.current);
        const intents = draft.intents.map((intent) => ({ ...intent, at }));
        const proposed = applyTimerIntents(latest.timers, intents);
        if (!proposed) {
          setIssue("cannotApply");
          return;
        }
        const next = await saveTimers(latest, crypto.randomUUID(), proposed);
        accept(key, next, latest, true);
        rememberDraft(key);
      });
    } catch (reason) {
      setIssue(isRevisionConflict(reason) ? "changed" : "unavailable");
    } finally {
      if (actionFlight.current === key) actionFlight.current = "";
      if (active.current.key === key) {
        setBusy(false);
        if (isOnline()) void refresh();
      }
    }
  }

  async function discardDraft(): Promise<void> {
    if (!key || !draft) return;
    await withCookTimerLock(key, () => {
      if (readCookTimerDraft(key)?.eventId === draft.eventId) rememberDraft(key);
    });
  }

  return {
    now, at: () => timerClockNow(clock.current), clockUncertain, timers, busy, draft, conflict, issue, run, retryDraft, discardDraft, refresh,
    announcements: announcements.filter((entry) => session?.timers.some((timer) => cookExpiryIdentity(session, timer) === entry.key)),
  };
}
