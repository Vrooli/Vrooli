/**
 * The focus clock. The server owns the session: it reports the active seconds
 * banked so far, when the current work segment started, and its own "now".
 * The client only adds the time that has passed on its own clock since that
 * reply, so the display never drifts from the record and survives reloads.
 */

export type FocusSnapshot = {
  state: "running" | "paused";
  /** True while a work segment is open (not paused, not on a break). */
  working: boolean;
  /** Active seconds banked by the server before the open segment. */
  activeSeconds: number;
  /** Server time (unix seconds) the open work segment started; 0 when none. */
  segmentStartedAt: number;
  /** Server time (unix seconds) of the reply. */
  serverNow: number;
  /** Client time (ms) the reply arrived. */
  receivedAtMs: number;
  /** A countdown session stops counting at this many seconds; 0 = no cap. */
  capSeconds: number;
};

/** Seconds of focused work at client time `nowMs`. */
export function focusElapsed(s: FocusSnapshot, nowMs: number): number {
  let elapsed = s.activeSeconds;
  if (s.working && s.segmentStartedAt > 0) {
    const sinceReply = Math.max(0, (nowMs - s.receivedAtMs) / 1000);
    elapsed += Math.max(0, s.serverNow - s.segmentStartedAt) + sinceReply;
  }
  elapsed = Math.floor(elapsed);
  return s.capSeconds > 0 ? Math.min(elapsed, s.capSeconds) : elapsed;
}

export type FocusFigures = {
  elapsed: number;
  /** Seconds left of the target; negative in overtime. Null without a target. */
  remaining: number | null;
  over: boolean;
  /** 0…1 of the target (1 in overtime); 0 without a target. */
  progress: number;
};

export function focusFigures(elapsed: number, targetSeconds: number | null): FocusFigures {
  if (!targetSeconds || targetSeconds <= 0) return { elapsed, remaining: null, over: false, progress: 0 };
  const remaining = targetSeconds - elapsed;
  return { elapsed, remaining, over: remaining < 0, progress: Math.min(1, elapsed / targetSeconds) };
}

/**
 * The number the clock shows: time left (then "+" overtime) when focus counts
 * down, otherwise time so far. Overtime is flagged either way.
 */
export function clockFace(f: FocusFigures, countsDown: boolean): { seconds: number; plus: boolean; over: boolean } {
  if (countsDown && f.remaining !== null) return { seconds: Math.abs(f.remaining), plus: f.over, over: f.over };
  return { seconds: f.elapsed, plus: false, over: f.over };
}

/** Circumference of the scope's progress ring (r = 49 in a 100-unit box). */
export const SCOPE_RING_C = 2 * Math.PI * 49;
