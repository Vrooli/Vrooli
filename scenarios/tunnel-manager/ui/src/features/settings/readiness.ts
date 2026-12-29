import { Mode } from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import type { StatusTone as BadgeTone } from "@vrooli/react-component-library/StatusBadge/1";
import { strings } from "../../consts/strings";

export function modeLabelKey(mode: Mode) {
  if (mode === Mode.REMOTE) return strings.config.mode.remote;
  if (mode === Mode.LOCAL) return strings.config.mode.local;
  return strings.config.mode.unspecified;
}

export function readinessTone(remoteAvailable: boolean, syncReady: boolean): BadgeTone {
  if (syncReady && remoteAvailable) return "success";
  if (syncReady) return "info";
  return "warning";
}
