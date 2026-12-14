import type { DraftSessionPhaseFormalReplayFixtures } from "./generated/replay.helper";

export const draftSessionPhaseFormalFixtures = {
  stateFor: {
    idle: () => ({ status: "idle" }),
    collecting: () => ({ status: "collecting" }),
    collected: () => ({ status: "collected" }),
    admitting: () => ({ status: "admitting" }),
    cancelled: () => ({ status: "cancelled" }),
  },
  eventFor: {
    begin_collection: () => ({ type: "begin_collection" }),
    collection_complete: () => ({ type: "collection_complete" }),
    collection_failed: () => ({ type: "collection_failed" }),
    cancel_collection: () => ({ type: "cancel_collection" }),
    direct_quick_admit: () => ({ type: "direct_quick_admit" }),
    reset: () => ({ type: "reset" }),
  },
} satisfies DraftSessionPhaseFormalReplayFixtures;
