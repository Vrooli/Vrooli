import { addDays, weekdayIndex, type IsoDate } from "./time";

/**
 * Close the day (v4 Review, three steps): what got done, where what's left
 * goes, one line about today. Nothing moves until the owner closes the day;
 * this model turns their choices into the commands to send.
 */

export type Destination = "tomorrow" | "monday" | "pick" | "inbox" | "drop";
export const DESTINATIONS: readonly Destination[] = ["tomorrow", "monday", "pick", "inbox", "drop"];
/** Carry-forward reason codes the calendar engine records (they teach estimates). */
export type Reason = "interrupted" | "underestimated" | "blocked" | "deprioritized";
export const REASONS: readonly Reason[] = ["interrupted", "underestimated", "blocked", "deprioritized"];
export const STEPS = 3;

/** A piece of today's planned work that is still open. */
export type LeftItem = { workItemId: string; allocationId: string; revision: bigint; minutes: number; title: string; workRevision: bigint };

export type CloseDayState = {
  step: number;
  dest: Record<string, Destination>;
  /** The chosen day for "Pick a day". */
  picked: Record<string, IsoDate>;
  reason: Record<string, Reason>;
  note: string;
};

export const INITIAL: CloseDayState = { step: 0, dest: {}, picked: {}, reason: {}, note: "" };
/** Unchosen work goes to tomorrow, as v4 preselects. */
export const DEFAULT_DESTINATION: Destination = "tomorrow";

export type CloseDayAction =
  | { type: "step"; step: number }
  | { type: "dest"; id: string; dest: Destination }
  | { type: "pick"; id: string; date: IsoDate }
  | { type: "reason"; id: string; reason: Reason }
  | { type: "note"; note: string }
  | { type: "reset" };

export function closeDayReducer(s: CloseDayState, a: CloseDayAction): CloseDayState {
  switch (a.type) {
    case "step":
      return { ...s, step: Math.max(0, Math.min(STEPS - 1, a.step)) };
    case "dest":
      return { ...s, dest: { ...s.dest, [a.id]: a.dest } };
    case "pick":
      return { ...s, dest: { ...s.dest, [a.id]: "pick" }, picked: { ...s.picked, [a.id]: a.date } };
    case "reason": {
      // A second press on the same reason clears it (v4).
      const rest = Object.fromEntries(Object.entries(s.reason).filter(([id]) => id !== a.id));
      return { ...s, reason: s.reason[a.id] === a.reason ? rest : { ...rest, [a.id]: a.reason } };
    }
    case "note":
      return { ...s, note: a.note };
    case "reset":
      return INITIAL;
  }
}

/** The next Monday strictly after `date`. */
export const mondayAfter = (date: IsoDate) => addDays(date, 7 - weekdayIndex(date));

export const destinationOf = (s: CloseDayState, id: string): Destination => s.dest[id] ?? DEFAULT_DESTINATION;

/** The day a choice lands on; null for Inbox, Let it go, or a pick not made yet. */
export function targetDate(s: CloseDayState, id: string, today: IsoDate): IsoDate | null {
  switch (destinationOf(s, id)) {
    case "tomorrow": return addDays(today, 1);
    case "monday": return mondayAfter(today);
    case "pick": return s.picked[id] ?? null;
    default: return null;
  }
}

export type Move =
  | { kind: "carry"; item: LeftItem; date: IsoDate; reason: Reason }
  | { kind: "inbox"; item: LeftItem }
  | { kind: "drop"; item: LeftItem };

/** Unset reasons are recorded as "not important now", the engine's default. */
const DEFAULT_REASON: Reason = "deprioritized";

/** The commands closing the day sends, in list order. A pick with no day yet is skipped. */
export function movesOf(s: CloseDayState, left: readonly LeftItem[], today: IsoDate): Move[] {
  return left.flatMap((item): Move[] => {
    const dest = destinationOf(s, item.workItemId);
    if (dest === "inbox") return [{ kind: "inbox", item }];
    if (dest === "drop") return [{ kind: "drop", item }];
    const date = targetDate(s, item.workItemId, today);
    return date ? [{ kind: "carry", item, date, reason: s.reason[item.workItemId] ?? DEFAULT_REASON }] : [];
  });
}

/** Tomorrow's free time if these moves were made: the engine's figure less what lands there. */
export function tomorrowFreeAfter(tomorrowFree: number, moves: readonly Move[], today: IsoDate): number {
  const tomorrow = addDays(today, 1);
  return tomorrowFree - moves.reduce((a, m) => a + (m.kind === "carry" && m.date === tomorrow ? m.item.minutes : 0), 0);
}
