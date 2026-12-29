import type { LinkedComputer } from "../api/surfaces";
import { strings } from "../consts/strings";

// Backend control.FleetHost readiness and screen states. Only `ready` may be
// presented as a connected desktop; missing or unrecognized facts never imply
// permission or control. Older rosters only report Bridge reachability.
export type ComputerState = "ready" | "view" | "setup" | "offline" | "stale" | "unknown" | "online";

export function computerState(computer: LinkedComputer, stale = false): ComputerState {
  if (stale) return "unknown";
  if (computer.online === false && computer.readiness !== "stale") return "offline";
  if (computer.readiness === undefined) return computer.online ? "online" : "offline";
  if (computer.readiness === "ready") {
    if (computer.online !== true) return "unknown";
    if (computer.can_view !== true) return "unknown";
    if (!computer.screen || !computer.screen.available || computer.screen.state !== "ready") return "unknown";
    return computer.can_control === true ? "ready" : "view";
  }
  if (computer.readiness === "setup_needed") return "setup";
  if (computer.readiness === "offline") return "offline";
  if (computer.readiness === "stale") return "stale";
  return "unknown";
}

export function computerAvailable(state: ComputerState) {
  return state === "ready" || state === "view" || state === "online";
}

export function computerStateLabel(state: ComputerState) {
  switch (state) {
    case "ready":
      return strings.computers.readyControl;
    case "view":
      return strings.computers.viewOnly;
    case "online":
      return strings.computers.online;
    case "setup":
      return strings.computers.needsSetup;
    case "offline":
      return strings.computers.offline;
    default:
      return strings.computers.unknown;
  }
}
