import { useState } from "react";
import { Trans } from "react-i18next";
import { useLocation, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useScheduleWork, useSlotSuggestions, type Slot, type SlotChoice } from "../data/calendar";
import { DEFAULT_MINUTES, needsEstimate, useInboxEntry, useSetSourceEstimate } from "../data/inbox";
import { useDraftGuard } from "../data/liveChanges";
import { reasonOf } from "../data/rpcErrors";
import { useWorkspaceNow } from "../data/today";
import type { Undo } from "../data/work";
import { useWorkDetail } from "../data/work";
import type { InboxEntry, InboxItemKind } from "../model/inbox";
import { useDecide } from "./inboxActions";
import { dayName, dur, monthDay } from "../model/format";
import { dayOfMonth, hm, type IsoDate } from "../model/time";
import { useAppearance } from "../state/appearance";
import { useOverlays, type GhostBlock, type GhostState } from "../state/overlays";
import { usePreferences } from "../state/preferences";
import { useToast } from "../state/toast";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";

const copy = strings.observatory.calendar.place;
const CALENDAR_PATH = "/calendar";
/** Inbox kinds the server books through Source Intake (`reserveSource`), which always needs a clock time. */
const NEEDS_A_TIME: ReadonlySet<InboxItemKind> = new Set(["source", "owner"]);

const sameBlocks = (a: readonly GhostBlock[], b: readonly GhostBlock[]) => JSON.stringify(a) === JSON.stringify(b);
const blocksOf = (c: SlotChoice): GhostBlock[] => c.blocks.map((s) => ({ date: s.date, start: s.start, minutes: s.minutes }));

/**
 * What gets a time: Planner work (placed as allocations) or an app's waiting
 * request (decided through Inbox triage, so it keeps its origin). `schedule`
 * returns the undo, or null when it already told the owner why it failed.
 */
type PlaceTarget = {
  id: string; workItemId: string; title: string; estimate: number; dueDate?: IsoDate;
  /** Whether it can be split into sessions and set for a day without a time. */
  split: boolean; dateOnly: boolean;
  /** Set when the owner must say how long it takes before it can be placed. */
  needsLength: boolean;
  schedule: (blocks: readonly GhostBlock[], dated: boolean, minutes: number) => Promise<{ toasted: true } | { toasted: false; undo: Undo } | null>;
};

/** v4 `placeDrawer`: times that fit (from the slot engine), a preview on the calendar, and Accept. */
export function PlaceDrawer({ id, inbox, closing, onClose }: { id: string; inbox?: InboxItemKind; closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <Drawer closing={closing} onClose={onClose} label={t(copy.kicker)}>
      <div className="kicker">{t(copy.kicker)}</div>
      {inbox ? <InboxPlace kind={inbox} id={id} onClose={onClose} /> : <WorkPlace id={id} onClose={onClose} />}
    </Drawer>
  );
}

function WorkPlace({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation();
  const detail = useWorkDetail(id);
  const schedule = useScheduleWork();
  const work = detail.data?.record;
  if (!work) return <p className="muted">{detail.isError ? reasonOf(detail.error) : t(strings.observatory.common.loading)}</p>;
  const target: PlaceTarget = {
    id: work.id, workItemId: work.id, title: work.title, estimate: work.estimate, dueDate: work.dueDate, split: true, dateOnly: true, needsLength: false,
    schedule: async (blocks, dated) => ({ undo: await schedule(work.id, blocks, dated), toasted: false }),
  };
  return <PlaceBody target={target} onClose={onClose} />;
}

/** An app's request: the slot it is given is the Inbox's schedule decision on that request. */
function InboxPlace({ kind, id, onClose }: { kind: InboxItemKind; id: string; onClose: () => void }) {
  const { t } = useTranslation();
  const { entry, pending } = useInboxEntry({ kind, id });
  const decide = useDecide();
  const setEstimate = useSetSourceEstimate();
  if (!entry) return <p className="muted">{t(pending ? strings.observatory.common.loading : copy.decided)}</p>;
  const schedule = async (e: InboxEntry, blocks: readonly GhostBlock[], dated: boolean, minutes: number) => {
    const [first] = blocks;
    if (!first) return null;
    if (needsEstimate(e)) await setEstimate.mutateAsync({ e, minutes });
    const done = await decide(e, "sched", { at: { date: first.date, start: dated ? undefined : first.start }, estimate: minutes });
    return done ? { toasted: true as const } : null;
  };
  const target: PlaceTarget = {
    id: `${kind}:${id}`, workItemId: "", title: entry.title, estimate: entry.estimate ?? DEFAULT_MINUTES, dueDate: entry.date,
    // Triage decides one slot; work booked through Source Intake always needs a time.
    split: false, dateOnly: !NEEDS_A_TIME.has(kind), needsLength: needsEstimate(entry),
    schedule: (blocks, dated, minutes) => schedule(entry, blocks, dated, minutes),
  };
  return <PlaceBody target={target} onClose={onClose} />;
}

function PlaceBody({ target: work, onClose }: { target: PlaceTarget; onClose: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const location = useLocation();
  const { device } = useAppearance();
  const { updateCalendar } = usePreferences();
  const { ghost, setGhost, previewOnCalendar, closeDrawer } = useOverlays();
  const [sessions, setSessions] = useState(1);
  const [length, setLength] = useState(work.estimate);
  const estimate = work.needsLength ? length : work.estimate;
  const [busy, setBusy] = useState(false);
  useDraftGuard((work.needsLength && length !== work.estimate) || busy);
  const { today, now } = useWorkspaceNow();
  const slots = useSlotSuggestions({ key: work.id, workItemId: work.workItemId, estimate, dueDate: work.dueDate }, sessions, today, now);
  const choices = slots.data?.choices ?? [];
  const mine = ghost?.taskId === work.id ? ghost : null;
  const chosen = mine ? choices.find((c) => sameBlocks(blocksOf(c), mine.blocks)) : undefined;

  const dayLabel = (d: IsoDate) => (d === today ? t(copy.today) : `${dayName(d)} ${dayOfMonth(d)}`);
  const reasonText = (s: Slot) => (s.reason ? t(copy.reasons[s.reason], { block: s.after }) : "");

  /** Shows the preview on Calendar at its first day, travelling there when needed (v4 `data-slot`). */
  const show = (next: GhostState) => {
    const day = next.blocks[0]?.date ?? today;
    const params = new URLSearchParams(location.pathname === CALENDAR_PATH ? location.search : "");
    params.set("day", day);
    if (device === "phone") params.set("pv", "day");
    if (location.pathname === CALENDAR_PATH) {
      setGhost(next);
    } else {
      if (device !== "phone") updateCalendar({ view: "week" });
      previewOnCalendar(next);
    }
    void navigate({ pathname: CALENDAR_PATH, search: `?${params.toString()}` }, { replace: location.pathname === CALENDAR_PATH });
  };

  const accept = async (blocks: readonly GhostBlock[], dated = false) => {
    const [first] = blocks;
    if (busy || !first) return;
    setBusy(true);
    try {
      const done = await work.schedule(blocks, dated, estimate);
      if (!done) return;
      closeDrawer();
      if (done.toasted) return;
      const { undo } = done;
      toast(dated
        ? t(copy.scheduledDate, { title: work.title, day: dayLabel(first.date) })
        : t(copy.scheduled, { title: work.title, day: dayName(first.date), time: hm(first.start) }), { undo: () => void undo().catch((e: unknown) => toast(t(copy.failed, { message: reasonOf(e) }))) });
    } catch (error) {
      toast(t(copy.failed, { message: reasonOf(error) }));
    } finally {
      setBusy(false);
    }
  };

  const best = choices[0];
  return (
    <>
      <div className="dt">{work.title}</div>
      <div className="muted">{dur(estimate)}{work.dueDate ? ` · ${t(copy.due, { date: monthDay(work.dueDate) })}` : ""}</div>
      {work.needsLength ? (
        <div className="field-row"><span>{t(copy.length)}</span>
          <input className="field" type="number" aria-label={t(copy.length)} min={5} max={1440} step={5} style={{ width: 96 }} value={length || ""}
            onChange={(e) => { setLength(Number(e.target.value)); setGhost(null); }} /></div>
      ) : null}
      <div className="label" style={{ marginTop: 18 }}>{t(copy.timesThatFit)}</div>
      {estimate <= 0 ? <p className="faint" style={{ fontSize: 13 }}>{t(copy.noEstimate)}</p> : null}
      {slots.isError ? <p className="faint" style={{ fontSize: 13 }}>{t(copy.failed, { message: reasonOf(slots.error) })}</p> : null}
      {slots.isSuccess && !choices.length ? <p className="faint" style={{ fontSize: 13 }}>{slots.data.blocked || t(copy.nothingFits)}</p> : null}
      {choices.map((c) => {
        const blocks = blocksOf(c);
        const { lead } = c;
        const on = !!mine && sameBlocks(blocks, mine.blocks);
        return (
          <div key={blocks.map((b) => `${b.date}${b.start}`).join("|")} className={`slot${lead.best ? " best" : ""}${on ? " on" : ""}`} role="button" tabIndex={0}
            onClick={() => show({ taskId: work.id, title: work.title, blocks })} onKeyDown={(e) => { if (e.key === "Enter") show({ taskId: work.id, title: work.title, blocks }); }}>
            <div style={{ flex: 1 }}>
              <div className="when">{c.blocks.map((s) => `${dayLabel(s.date)} · ${hm(s.start)}–${hm(s.start + s.minutes)}`).join(" + ")}</div>
              <div className="faint" style={{ fontSize: 12.5 }}>{reasonText(lead)}</div>
            </div>
            {lead.best ? <span className="chip ok">{t(copy.best)}</span> : null}
          </div>
        );
      })}
      <div className="row" style={{ marginTop: 12, gap: 8, flexWrap: "wrap" }}>
        <button type="button" className="btn sm" disabled={estimate <= 0}
          onClick={() => show({ taskId: work.id, title: work.title, picking: true, blocks: mine?.blocks.length ? mine.blocks : best ? blocksOf(best) : [{ date: today, start: now, minutes: estimate }] })}>
          {t(copy.pick)}
        </button>
        {work.split ? <button type="button" className="btn sm" disabled={estimate < 10} onClick={() => { setSessions(sessions === 1 ? 2 : 1); setGhost(null); }}>{t(sessions === 1 ? copy.split : copy.unsplit)}</button> : null}
        {work.dateOnly ? <button type="button" className="btn sm" disabled={!best || busy} onClick={() => best && void accept([{ ...best.lead, minutes: estimate }], true)}>{t(copy.dateOnly)}</button> : null}
      </div>
      {mine ? (
        <div className="focusbox" style={{ gridTemplateColumns: "1fr" }}>
          <div>
            {mine.picking ? t(copy.picking) : (
              <>
                {t(copy.previewOn)}
                {chosen ? <> <Trans i18nKey={copy.freeAfter} values={{ day: dayName(chosen.last.date), free: dur(chosen.last.freeAfter) }} components={{ b: <b /> }} /></> : null}
              </>
            )}
            <div className="row" style={{ marginTop: 10, gap: 8 }}>
              <button type="button" className="btn primary" disabled={busy || !!mine.picking} onClick={() => void accept(mine.blocks)}>{t(copy.accept)}</button>
              <button type="button" className="btn" onClick={onClose}>{t(copy.cancel)}</button>
            </div>
          </div>
        </div>
      ) : null}
      <details className="rules">
        <summary><Icon name="chev" />{t(copy.rules)}</summary>
        <div className="faint" style={{ fontSize: 13, paddingBottom: 8 }}>{t(copy.rulesHint)}</div>
      </details>
    </>
  );
}
