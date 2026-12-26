import { SESSION_ACTIVITY_CONFIDENCE_FLOOR, type ActivitySource, type PendingPromptView, type SessionActivityView } from "../../api/sessionActivity";

// DOC: docs/internal/MESSAGES-VIEW-PROJECTION-UX.md#the-state-slot

interface WaitingSlotBase {
  harness: string;
  source: ActivitySource;
  since: string;
}

/** The one presentation Messages shows under its last row. */
export type StateSlot =
  | { kind: "working"; elapsedFrom: string; lastOutputAt?: string }
  | ({ kind: "interruption" } & WaitingSlotBase & { prompt: PendingPromptView })
  | ({ kind: "waiting-detected" } & WaitingSlotBase)
  | ({ kind: "waiting-rendered"; prompt: PendingPromptView } & WaitingSlotBase)
  | ({ kind: "waiting-answerable"; prompt: PendingPromptView } & WaitingSlotBase);

/** The prompt kinds that can accept an inline response. */
export function inlineAnswerPrompt(slot: StateSlot | null): PendingPromptView | undefined {
  if (slot?.kind === "waiting-answerable") return slot.prompt;
  if (slot?.kind === "interruption" && slot.prompt.kind === "resumable_interruption" && slot.prompt.answerable) {
    return slot.prompt;
  }
  return undefined;
}

/**
 * Maps a session's activity to the slot: a working strip, a waiting card at
 * the level the prompt could be read, or nothing (idle, unknown, a reading
 * below the confidence floor, or no activity).
 */
export function resolveStateSlot(activity: SessionActivityView | undefined): StateSlot | null {
  if (!activity || activity.confidence < SESSION_ACTIVITY_CONFIDENCE_FLOOR) return null;
  // Output alone is not proof the agent is working: a terminal redraw at a
  // prompt or a background write would make the strip flash in and out.
  if (activity.state === "working" && activity.source === "output_clock") return null;
  if (activity.state === "working") {
    return {
      kind: "working",
      elapsedFrom: activity.since,
      ...(activity.lastOutputAt ? { lastOutputAt: activity.lastOutputAt } : {}),
    };
  }
  if (activity.state !== "waiting") return null;
  const base: WaitingSlotBase = { harness: activity.harness, source: activity.source, since: activity.since };
  const prompt = activity.prompt;
  if (!prompt || prompt.text.trim() === "") return { kind: "waiting-detected", ...base };
  if (prompt.kind === "resumable_interruption" || prompt.kind === "agent_terminated") return { kind: "interruption", ...base, prompt };
  if (prompt.answerable) return { kind: "waiting-answerable", ...base, prompt };
  return { kind: "waiting-rendered", ...base, prompt };
}
