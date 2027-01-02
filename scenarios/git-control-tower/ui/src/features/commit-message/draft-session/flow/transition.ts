import type { DraftSessionPhaseEvent, DraftSessionPhaseState } from "./generated/runtime";
import { isDraftSessionPhaseEventValid, nextDraftSessionPhaseStatus } from "./generated/runtime";

export { draftSessionEvents, draftSessionPhases } from "./generated/runtime";
export type { DraftSessionPhaseEvent, DraftSessionPhaseEventType, DraftSessionPhase, DraftSessionPhaseState } from "./generated/runtime";

/**
 * Production owner for DraftSession phase transitions. The same function is
 * replayed by Flow Verifier, so the verified contract exercises the UI's
 * transition implementation directly.
 */
export const transitionDraftSession = (state: DraftSessionPhaseState, event: DraftSessionPhaseEvent): DraftSessionPhaseState => {
  if (!isDraftSessionPhaseEventValid(state.status, event.type)) return state;
  return { status: nextDraftSessionPhaseStatus(state.status, event.type) } as DraftSessionPhaseState;
};
