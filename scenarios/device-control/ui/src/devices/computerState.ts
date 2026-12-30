import type { LinkedComputer } from "../api/surfaces";
import { strings } from "../consts/strings";

// Backend control.FleetHost readiness and screen states. Only `ready` may be
// presented as a connected desktop; missing or unrecognized facts never imply
// permission or control. Older rosters only report Bridge reachability.
export type ComputerState = "ready" | "view" | "setup" | "offline" | "stale" | "unknown" | "online";

export function computerState(computer: LinkedComputer, stale = false): ComputerState {
  if (stale || typeof computer.online !== "boolean") return "unknown";
  if (computer.readiness === "stale") return "stale";
  if (!computer.online) return "offline";
  if (computer.readiness === undefined) return "online";
  if (computer.readiness === "ready") {
    if (computer.can_view !== true) return "unknown";
    if (!computer.screen || !computer.screen.available || computer.screen.state !== "ready") return "unknown";
    return computer.can_control === true ? "ready" : "view";
  }
  if (computer.readiness === "setup_needed") return "setup";
  if (computer.readiness === "offline") return "offline";
  return "unknown";
}

export function computerAvailable(state: ComputerState) {
  return state === "ready" || state === "view" || state === "online";
}

// The exact fresh managed-inventory denial: the host is currently online but
// the authenticated profile declines every desktop inspection command. Any
// stale, expired, permissive or contradictory fact keeps the ordinary path.
export function computerManagedInventoryOnly(computer: LinkedComputer, stale = false) {
  if (stale) return false;
  if (!computer.online) return false;
  if (computer.readiness !== "setup_needed") return false;
  if (computer.can_view !== false || computer.can_control !== false) return false;
  if (computer.reason !== "managed_inventory_only") return false;
  if (computer.screen) {
    if (computer.screen.available || computer.screen.state !== "setup_needed") return false;
    if (computer.screen.reason && computer.screen.reason !== "managed_inventory_only") return false;
  }
  return true;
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
