import { useCallback, useMemo } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { reasonOf } from "../data/rpcErrors";
import { useWorkspaceNow } from "../data/today";
import { usePlacementCommands, useWorkCommands, type Reservation, type Undo, type WorkRef } from "../data/work";
import { dur } from "../model/format";
import { addDays, hm, weekdayIndex, type IsoDate } from "../model/time";
import { useToast } from "../state/toast";
import { Rich } from "./Rich";

/** "Not now" destinations (v4 snooze popover). */
export type SnoozeChoice = "laterToday" | "tomorrow" | "monday" | "someday";
export const SNOOZE_CHOICES: readonly SnoozeChoice[] = ["laterToday", "tomorrow", "monday", "someday"];

/** "It took about": minutes added to the plan for each chip. */
const TOOK: ReadonlyArray<readonly ["onTime" | "plus15" | "plus30", number]> = [["onTime", 0], ["plus15", 15], ["plus30", 30]];

/** The next Monday after `date`. */
export const nextMonday = (date: IsoDate) => addDays(date, 7 - weekdayIndex(date));

/**
 * Work commands as the owner experiences them: each one confirms itself in a
 * toast with Undo, and a failure says why without losing anything.
 */
export function useWorkActions() {
  const { t } = useTranslation();
  const toast = useToast();
  const commands = useWorkCommands();
  const placement = usePlacementCommands();
  const { today, now } = useWorkspaceNow();
  const s = strings.observatory.today.toast;

  const failed = useCallback((error: unknown) => toast(t(s.failed, { message: reasonOf(error) })), [toast, t, s]);
  const offerUndo = useCallback((undo: Undo | null) => (undo ? () => { undo().catch(failed); } : undefined), [failed]);

  const took = useCallback((w: WorkRef, minutes: number) => {
    commands.recordTook(w, minutes, today)
      .then(() => toast(t(s.logged, { d: dur(minutes) }), { ms: 2600 }))
      .catch(failed);
  }, [commands, today, toast, t, s, failed]);

  const complete = useCallback(async (w: WorkRef) => {
    try {
      const undo = await commands.complete(w);
      toast(
        <>
          <Rich k={s.done} values={{ d: dur(w.estimate) }} />
          <span className="choice" style={{ display: "inline-flex", marginInlineStart: 6 }}>
            {TOOK.map(([key, extra]) => (
              <button type="button" key={key} style={{ height: 26 }} onClick={() => took(w, w.estimate + extra)}>{t(s.took[key])}</button>
            ))}
          </span>
        </>,
        { ms: 6500, undo: offerUndo(undo) },
      );
    } catch (error) {
      failed(error);
    }
  }, [commands, toast, t, s, took, offerUndo, failed]);

  const reopen = useCallback(async (w: WorkRef) => {
    try {
      const undo = await commands.reopen(w);
      toast(t(s.reopened, { title: w.title }), { undo: offerUndo(undo), ms: 3000 });
    } catch (error) {
      failed(error);
    }
  }, [commands, toast, t, s, offerUndo, failed]);

  const snooze = useCallback(async (w: WorkRef, choice: SnoozeChoice, booked: Reservation | null) => {
    const where = t(strings.observatory.today.snooze[choice]);
    const confirm = (undo: Undo | null) => toast(<Rich k={s.movedTo} values={{ title: w.title, where }} />, { undo: offerUndo(undo) });
    try {
      if (choice === "laterToday") {
        const [slot] = await placement.suggestToday([{ workItemId: w.id, minutes: booked?.minutes || w.estimate }], today, now);
        if (!slot) {
          toast(t(s.nothingLater));
          return;
        }
        const at = { date: today, start: slot.startMinutes };
        confirm(booked && booked.start !== undefined
          ? await placement.moveAll([{ from: booked, to: at }])
          : await placement.placeAt(w, at, booked));
        return;
      }
      const target = choice === "someday" ? { someday: true as const } : { until: choice === "tomorrow" ? addDays(today, 1) : nextMonday(today) };
      confirm(await commands.snooze(w, target));
    } catch (error) {
      failed(error);
    }
  }, [commands, placement, today, now, toast, t, s, offerUndo, failed]);

  const placeAt = useCallback(async (w: WorkRef, start: number, anyTime: Reservation | null) => {
    try {
      const undo = await placement.placeAt(w, { date: today, start }, anyTime);
      toast(t(s.putAt, { title: w.title, time: hm(start) }), { undo: offerUndo(undo) });
    } catch (error) {
      failed(error);
    }
  }, [placement, today, toast, t, s, offerUndo, failed]);

  return useMemo(() => ({ complete, reopen, snooze, placeAt, failed, offerUndo, commands, placement, today, now }),
    [complete, reopen, snooze, placeAt, failed, offerUndo, commands, placement, today, now]);
}

