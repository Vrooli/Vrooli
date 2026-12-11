import type { FocusSession } from "../api/focus";

export function readFocusTiming(session: FocusSession, browserNow: number, receivedAt: number, legacyTarget: number) {
  const serverNow = Number(session.serverNowUnixSeconds);
  const now = serverNow > 0 && receivedAt > 0
    ? serverNow + Math.max(0, browserNow - Math.floor(receivedAt / 1000))
    : browserNow;
  const target = Number(session.workSeconds);
  const phaseSeconds = Number(session.phaseElapsedSeconds);
  const activeStart = Number(session.activeStartedAtUnixSeconds);
  const pendingWork = session.state === "running" && activeStart > 0 ? Math.max(0, now - activeStart) : 0;
  const active = Number(session.activeSeconds) + (target > 0 ? Math.min(pendingWork, Math.max(0, target - phaseSeconds)) : pendingWork);
  const breakSeconds = Number(session.breakSeconds);
  const phaseStart = Number(session.phaseStartedAtUnixSeconds);
  const breakRemaining = session.phase === "break" ? Math.max(0, breakSeconds - Math.max(0, now - phaseStart)) : 0;
  const awaitingResume = session.phase === "awaiting_resume" || (session.phase === "break" && breakRemaining === 0);
  const workRemaining = target > 0
    ? Math.max(0, target - phaseSeconds - pendingWork)
    : Math.max(0, legacyTarget - active);
  const readyForBreak = target > 0 && workRemaining === 0 && session.mode === "pomodoro"
    && session.phase === "work" && session.cycleIndex < session.cycleCount;

  return { active, awaitingResume, breakRemaining, readyForBreak, target, workRemaining };
}
