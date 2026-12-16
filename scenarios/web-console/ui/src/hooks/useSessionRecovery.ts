import { useEffect, useRef, useState } from "react";
import { useLiveStreamStore } from "../stores/useLiveStreamStore";
import { listSessionsWithRecovery, type SessionInfo } from "../api/sessions";
import { createFailureSequenceReporter } from "../lib/errors";

/**
 * Live view of startup persistent-session recovery. Recovery runs
 * asynchronously on the API (so the server is reachable immediately); this hook
 * polls the session list's recovery snapshot while recovery is in progress so
 * the UI can honestly show "sessions still recovering" instead of implying an
 * empty workspace. Polling stops as soon as recovery finishes.
 */
export interface SessionRecoveryState {
  inProgress: boolean;
  total: number;
  recovered: number;
  awaitingRecovery: number;
  adopted: number;
  /** Recovery status could not be read on the most recent poll. */
  statusUnavailable: boolean;
  /**
   * True once recovery has gone from in-progress to done during this mount AND
   * at least one session was recovered/adopted — i.e. the list the user is
   * looking at is now stale and worth refreshing.
   */
  justCompleted: boolean;
}

const POLL_MS = 1500;

const INITIAL: SessionRecoveryState = {
  inProgress: false,
  total: 0,
  recovered: 0,
  awaitingRecovery: 0,
  adopted: 0,
  justCompleted: false,
  statusUnavailable: false,
};

export function useSessionRecovery(onSnapshot?: (sessions: SessionInfo[]) => void): SessionRecoveryState {
  const [state, setState] = useState<SessionRecoveryState>(INITIAL);
  // An open workspace can outlive the API. Reuse the recovery poll for
  // sessions whose creation events fell in the reconnect gap.
  const reconnect = useLiveStreamStore(state => Math.max(1, state.connectedGeneration));
  const failureReporter = useRef(createFailureSequenceReporter("sessions.recovery.poll"));

  useEffect(() => {
    let cancelled = false;
    let sawInProgress = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let failureAttempt = 0;

    const poll = async () => {
      try {
        const { sessions, recovery } = await listSessionsWithRecovery();
        if (cancelled) return;
        failureReporter.current.reset();
        failureAttempt = 0;
        if (recovery.in_progress) sawInProgress = true;
        const justCompleted =
          sawInProgress &&
          !recovery.in_progress &&
          recovery.recovered + recovery.adopted > 0;
        if (!recovery.in_progress && (sawInProgress || reconnect > 1)) {
          onSnapshot?.(sessions);
          window.dispatchEvent(new CustomEvent("web-console:recoverable-changed"));
          window.dispatchEvent(new CustomEvent("web-console:archive-changed"));
        }
        setState({
          inProgress: recovery.in_progress,
          total: recovery.total,
          recovered: recovery.recovered,
          awaitingRecovery: recovery.awaiting_recovery,
          adopted: recovery.adopted,
          justCompleted,
          statusUnavailable: false,
        });
        if (recovery.in_progress) {
          timer = setTimeout(() => void poll(), POLL_MS);
        }
      } catch (error) {
        if (cancelled) return;
        // This is a background status poll, so keep the workspace usable while
        // still recording an outage. Report once per consecutive failure run
        // instead of emitting an event every polling interval.
        failureReporter.current.report(error);
        setState((current) => ({ ...current, statusUnavailable: true }));
        // Best-effort — a transient list failure must not wedge the banner.
        // The initial read can fail before we know whether recovery is running.
        const retryDelay = POLL_MS * 2 ** Math.min(failureAttempt, 4);
        failureAttempt += 1;
        timer = setTimeout(() => void poll(), retryDelay);
      }
    };

    void poll();
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
    };
  }, [reconnect, onSnapshot]);

  return state;
}
