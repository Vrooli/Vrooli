import { useEffect, useRef, useState } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useFocusSession } from "../../data/focus";
import { reservationOf } from "../../data/today";
import type { Reservation, Undo } from "../../data/work";
import { dur } from "../../model/format";
import type { WorkRow } from "../../model/items";
import { totalMinutes, type TodayEntry, type TodayGroups } from "../../model/today";
import { useWorkActions } from "../../overlays/workActions";
import { useAppearance } from "../../state/appearance";
import { useToast } from "../../state/toast";
import { useOverlays } from "../../state/overlays";
import { Icon } from "../../ui/Icon";
import { ItemRow } from "../../ui/ItemRow";

const copy = strings.observatory.today;
/** How long a checked row keeps its place while the check and burst play (v4). */
const CHECK_HOLD_MS = 1050;

/** Focus · Schedule · Not now: the hover actions every task row shares. */
export function RowActions({ row }: { row: WorkRow }) {
  const { t } = useTranslation();
  const { start } = useFocusSession();
  const { openDrawer, togglePop, setFocusOpen } = useOverlays();
  return (
    <>
      <button type="button" className="tbtn" onClick={() => void start({ id: row.id, title: row.title }).then((ok) => ok && setFocusOpen(true))}>
        <Icon name="play" size={12} />{t(copy.row.focus)}
      </button>
      <button type="button" className="tbtn" onClick={() => openDrawer({ kind: "place", id: row.id })}><Icon name="sched" size={13} />{t(copy.row.schedule)}</button>
      <button type="button" className="tbtn" data-pop-anchor aria-label={t(copy.row.notNow)} onClick={(e) => togglePop(`snooze:${row.id}`, e.currentTarget)}>
        <Icon name="later" size={13} />
      </button>
    </>
  );
}

/**
 * Slipped, Scheduled, Any time and Done. Checking a row plays the check and
 * burst in place, then the row moves to Done when the server agrees.
 */
export function TodayList({ groups, revisionOf, now }: { groups: TodayGroups; revisionOf: (id: string) => bigint; now: number }) {
  const { t } = useTranslation();
  const { device, still } = useAppearance();
  const { openDrawer } = useOverlays();
  const actions = useWorkActions();
  const [held, setHeld] = useState<{ groups: TodayGroups; id: string } | null>(null);
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const shown = held?.groups ?? groups;
  const mark = (e: TodayEntry): TodayEntry => (held && e.row.id === held.id ? { ...e, row: { ...e.row, done: true } } : e);

  const toggle = (e: TodayEntry) => {
    const ref = { id: e.row.id, title: e.row.title, revision: revisionOf(e.row.id), estimate: e.row.estimateMinutes };
    if (e.row.done) {
      void actions.reopen(ref);
      return;
    }
    if (!still) {
      setHeld({ groups, id: e.row.id });
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setHeld(null), CHECK_HOLD_MS);
    }
    void actions.complete(ref);
  };

  let index = 3;
  const row = (e: TodayEntry, opts: { time?: boolean; slipped?: boolean; rise?: boolean }) => {
    const entry = mark(e);
    return (
      <ItemRow
        key={e.key}
        row={entry.row}
        time={opts.time}
        slipped={opts.slipped}
        rise={opts.rise}
        index={opts.rise ? index++ : 0}
        popping={held?.id === e.row.id}
        onOpen={() => openDrawer({ kind: "task", id: e.row.id })}
        onToggle={() => toggle(e)}
        actions={entry.row.done ? undefined : <RowActions row={entry.row} />}
      />
    );
  };

  const { slipped, scheduled, anyTime, done } = shown;
  return (
    <>
      {slipped.length ? (
        <>
          <div className="group-h">
            <span className="label" style={{ color: "var(--warning)" }}>{t(device === "phone" ? copy.group.slippedShort : copy.group.slipped, { n: slipped.length })}</span>
            <span className="ln" />
            <SlippedActions slipped={slipped} revisionOf={revisionOf} now={now} />
          </div>
          <div className="slipped rise" style={{ ["--i" as string]: index++ }}>{slipped.map((e) => row(e, { slipped: true }))}</div>
        </>
      ) : null}
      <div className="group-h"><span className="label">{t(copy.group.scheduled, { n: scheduled.length })}</span><span className="ln" /></div>
      <div>{scheduled.map((e) => row(e, { time: true, rise: true }))}</div>
      <div className="group-h">
        <span className="label">{t(copy.group.anyTime, { n: anyTime.length })}</span><span className="ln" />
        <span className="faint" style={{ fontSize: 12 }}>{dur(totalMinutes(anyTime))}</span>
      </div>
      <div>{anyTime.map((e) => row(e, { rise: true }))}</div>
      {done.length ? (
        <>
          <div className="group-h"><span className="label" style={{ color: "var(--success)" }}>{t(copy.group.done, { n: done.length })}</span><span className="ln" /></div>
          <div>{done.map((e) => row(e, { time: true }))}</div>
        </>
      ) : null}
    </>
  );
}

/** "Put into today's gaps" and "Let go" for everything that slipped. */
function SlippedActions({ slipped, revisionOf, now }: { slipped: TodayEntry[]; revisionOf: (id: string) => bigint; now: number }) {
  const { t } = useTranslation();
  const actions = useWorkActions();
  const show = useToast();
  const ref = (e: TodayEntry) => ({ id: e.row.id, title: e.row.title, revision: revisionOf(e.row.id), estimate: e.row.estimateMinutes });

  const putInGaps = async () => {
    try {
      const slots = await actions.placement.suggestToday(slipped.map((e) => ({ workItemId: e.row.id, minutes: e.placement?.minutes || e.row.estimateMinutes })), actions.today, now);
      const undos: Undo[] = [];
      const moves: { from: Reservation; to: { date: string; start: number } }[] = [];
      for (const [i, e] of slipped.entries()) {
        const slot = slots[i];
        // A miss is history, not a live reservation: place it anew instead of moving it.
        const from = e.placement && !e.placement.missed ? reservationOf(e.placement) : null;
        if (!slot) continue;
        const to = { date: actions.today, start: slot.startMinutes };
        if (from && from.start !== undefined) moves.push({ from, to });
        else undos.push(await actions.placement.placeAt(ref(e), to, from));
      }
      const moved = moves.length + undos.length;
      if (moves.length) undos.push(await actions.placement.moveAll(moves));
      if (!moved) {
        show(t(copy.toast.slippedNone));
        return;
      }
      show(t(copy.toast.slippedMoved, { n: moved }), { undo: () => { void (async () => { for (const u of undos.reverse()) await u(); })().catch(actions.failed); } });
    } catch (error) {
      actions.failed(error);
    }
  };

  const letGo = async () => {
    try {
      const undos = (await Promise.all(slipped.map((e) => actions.commands.drop(ref(e))))).filter((u): u is Undo => u !== null);
      show(t(copy.toast.letGo, { n: slipped.length }), { undo: () => { void Promise.all(undos.map((u) => u())).catch(actions.failed); } });
    } catch (error) {
      actions.failed(error);
    }
  };

  return (
    <>
      <button type="button" className="link" onClick={() => void putInGaps()}>{t(copy.group.putInGaps)}</button>
      <button type="button" className="link" style={{ color: "var(--muted)" }} onClick={() => void letGo()}>{t(copy.group.letGo)}</button>
    </>
  );
}
