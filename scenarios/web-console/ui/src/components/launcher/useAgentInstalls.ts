import { useCallback, useEffect, useRef, useState } from "react";
import type { InstallOutcome } from "../../api/capabilities";
import { logActionFailure } from "../../lib/errors";
import { setFor, type ByAgent } from "./agentState";

const CONFIRMATION_MS = 6000;
type Install = "installing" | InstallOutcome;
const EMPTY: ByAgent<Install> = {};

/** A machine's verdict follows the install even if the operator switches targets. */
export function useAgentInstalls(targetId: string, onInstall: ((agentId: string) => Promise<InstallOutcome>) | undefined, readyAgentKey: string) {
  const [byTarget, setByTarget] = useState<Record<string, ByAgent<Install>>>({});
  const installs = byTarget[targetId] ?? EMPTY;
  const pending = useRef(new Set<string>());
  const timers = useRef(new Set<number>());
  useEffect(() => () => {
    pending.current.clear();
    timers.current.forEach((timer) => window.clearTimeout(timer));
    timers.current.clear();
  }, []);

  const startInstall = useCallback(async (agentId: string) => {
    const key = JSON.stringify([targetId, agentId]);
    if (!onInstall || pending.current.has(key)) return;
    pending.current.add(key);
    setFor<Install>(setByTarget, targetId, (current) => ({ ...current, [agentId]: "installing" }));
    let outcome: InstallOutcome;
    try {
      outcome = await onInstall(agentId);
    } catch (error) {
      logActionFailure("launcher.agent.install", error, { agent_id: agentId });
      outcome = { status: "failed" };
    }
    if (!pending.current.delete(key)) return;
    const verdict = { ...outcome };
    setFor(setByTarget, targetId, (current) => ({ ...current, [agentId]: verdict }));
    if (verdict.status === "installed") {
      const timer = window.setTimeout(() => {
        timers.current.delete(timer);
        setFor(setByTarget, targetId, (current) => {
          if (current[agentId] !== verdict) return current;
          const next = { ...current };
          delete next[agentId];
          return next;
        });
      }, CONFIRMATION_MS);
      timers.current.add(timer);
    }
  }, [onInstall, targetId]);

  // A readiness report can arrive before the install response.
  useEffect(() => {
    const stale = readyAgentKey.split(",").filter((id) => {
      const value = installs[id];
      return value && value !== "installing" && value.status !== "installed";
    });
    if (stale.length) setFor(setByTarget, targetId, (current) => {
      const next = { ...current };
      for (const id of stale) if (current[id] === installs[id]) delete next[id];
      return next;
    });
  }, [installs, readyAgentKey, targetId]);

  const installing: string[] = [];
  const outcomes: ByAgent<InstallOutcome> = {};
  for (const [id, value] of Object.entries(installs)) {
    if (value === "installing") installing.push(id);
    else outcomes[id] = value;
  }
  return { installing, outcomes, startInstall };
}

export type AgentInstallsController = ReturnType<typeof useAgentInstalls>;
