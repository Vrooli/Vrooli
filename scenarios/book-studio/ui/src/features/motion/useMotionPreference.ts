import { useSyncExternalStore } from "react";

import { readMotionPreference, subscribeMotionPreference, type MotionPreference } from "./policy";

/** The operator's motion setting, live: changing it in Settings applies without a reload. */
export function useMotionPreference(): MotionPreference {
  return useSyncExternalStore(subscribeMotionPreference, readMotionPreference, () => "rive");
}
