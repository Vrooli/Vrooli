import type { TerminalTarget } from "../api/targets";

/** Match live session metadata to the machine that hosts it. */
export function sessionsOnMachine<T extends { target?: TerminalTarget }>(sessions: readonly T[], machine: TerminalTarget): T[] {
  if (machine.kind === "local") {
    // The sessions contract omits `target` for locally-created sessions.
    return sessions.filter((session) => !session.target || session.target.kind === "local");
  }

  return sessions.filter((session) => {
    const target = session.target;
    if (!target || target.kind === "local") return false;
    return target.id === machine.id || (!!machine.node_id && target.node_id === machine.node_id);
  });
}
