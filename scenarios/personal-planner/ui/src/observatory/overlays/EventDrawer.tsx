import type { ReactNode } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { isUnderway, useActivity, useAddPrep, useCalendarItem, useWatchActivity } from "../data/calendar";
import { useFocusSession } from "../data/focus";
import { reasonOf } from "../data/rpcErrors";
import { OWN_SOURCE_LABELS, useCalendarSources, useUpdateSource, type SourceRow } from "../data/sources";
import { colorOf, inboxRefOf, type CalItem } from "../model/calendar";
import { dayLong, dur } from "../model/format";
import { hm, MINUTES_PER_DAY } from "../model/time";
import { useSources } from "../pages/calendar/useCalendar";
import { useOverlays } from "../state/overlays";
import { usePreferences } from "../state/preferences";
import { useToast } from "../state/toast";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";
import { changeFilter, toggleHidden } from "../model/calendar";
import { useInboxEntry } from "../data/inbox";

const copy = strings.observatory.calendar.event;
const editorCopy = strings.observatory.calendar.eventEditor;
const groupCopy = strings.observatory.settings.calendars;
const GROUP_LABEL = { planner: groupCopy.planner, app: groupCopy.apps, machine: groupCopy.machine } as const;
/** v4's "Add prep time" block length. */
const PREP_MINUTES = 15;

/** v4 `eventDrawer`: what an item is, whether it counts, and what can be done with it. */
export function EventDrawer({ id, closing, onClose }: { id: string; closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const hit = useCalendarItem(id);
  const { data: sources } = useCalendarSources();
  const source = hit ? sources?.find((s) => s.id === hit.item.sourceId) : undefined;
  if (!hit) {
    return <Drawer closing={closing} onClose={onClose} label={t(copy.label)}><p className="muted" style={{ marginTop: 12 }}>{t(copy.missing)}</p></Drawer>;
  }
  return <EventBody item={hit.item} timezone={hit.timezone} source={source} closing={closing} onClose={onClose} />;
}

function EventBody({ item, timezone, source, closing, onClose }: { item: CalItem; timezone: string; source: SourceRow | undefined; closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { prefs, updateCalendar } = usePreferences();
  const { openDrawer, togglePop, setFocusOpen } = useOverlays();
  const focus = useFocusSession();
  const updateSource = useUpdateSource();
  const addPrep = useAddPrep();
  const own = source ? OWN_SOURCE_LABELS[source.id] : undefined;
  const name = own ? t(own.name) : source?.name ?? "";
  const group = source ? (source.group === "calendar" ? source.groupLabel : t(GROUP_LABEL[source.group])) : "";
  const kind = source?.kind ?? (item.kind === "activity" ? "fyi" : "me");
  const color = colorOf(item, useSources().sourceOf);
  const activity = useActivity(item.kind === "activity" ? item.refId : null).data;
  const watch = useWatchActivity();
  // A date tag gets a time by deciding the app's waiting request, which keeps its origin.
  const origin = inboxRefOf(item);
  const waiting = useInboxEntry(origin).entry;
  // v4's status line: "Running · 64% · finishes about 05:40"; `end` is the feed's display end in the workspace zone.
  const ends = hm(item.end % MINUTES_PER_DAY);
  const status = activity ? [
    t(copy.state[activity.state]),
    activity.state === "running" && activity.progress !== null ? `${activity.progress}%` : "",
    activity.detail,
    t(isUnderway(activity) ? copy.finishesAbout : copy.endedAt, { time: ends }),
  ].filter(Boolean).join(" · ") : "";
  const failed = (error: unknown) => toast(t(copy.failed, { message: reasonOf(error) }));
  const toggleKind = () => source && updateSource.mutate({ source, kind: kind === "me" ? "fyi" : "me" }, { onError: failed });
  const when = item.dateOnly
    ? ` · ${t(copy.dateOnly)}`
    : ` · ${hm(item.start)}–${hm(item.end)}${item.end > MINUTES_PER_DAY ? ` ${t(copy.nextDay)}` : ""}`;

  // The server resolves where an item opens; a job's live read is fresher than the feed's.
  const openUrl = activity?.openUrl || item.openUrl;
  const link = (label: ReactNode) => openUrl
    ? <a className="btn" href={openUrl} target="_blank" rel="noreferrer"><Icon name={item.kind === "imported" ? "link" : "arrowr"} size={14} />{label}</a>
    : null;

  const startFocus = async () => {
    if (await focus.start({ id: item.workItemId, title: item.title })) { onClose(); setFocusOpen(true); }
  };
  const prep = async () => {
    try {
      const undo = await addPrep(item, timezone, PREP_MINUTES, t(copy.prepTitle, { title: item.title }));
      toast(t(copy.prepToast, { d: dur(PREP_MINUTES), title: item.title }), { undo: () => void undo().catch(failed) });
    } catch (error) { failed(error); }
  };

  let actions: ReactNode;
  if (item.kind === "dateTag") {
    actions = (
      <>
        <div className="dacts">
          {waiting ? <button type="button" className="btn primary" onClick={() => openDrawer({ kind: "place", id: waiting.id, inbox: waiting.kind })}><Icon name="sched" size={15} />{t(copy.giveTime)}</button> : null}
          {link(t(copy.openIn, { name }))}
        </div>
        <div className="faint" style={{ fontSize: 12.5 }}>{t(copy.dateNote, { name })}</div>
      </>
    );
  } else if (item.kind === "activity") {
    const watching = activity?.notifyWhenDone ?? false;
    const toggleWatch = () => watch.mutate({ id: item.refId, notify: !watching }, {
      onSuccess: (a) => toast(t(a.notifyWhenDone ? copy.watchOn : copy.watchOff, { title: item.title })),
      onError: failed,
    });
    const opens = link(t(copy.openIn, { name }));
    actions = opens || (activity && isUnderway(activity)) ? (
      <div className="dacts">
        {opens}
        {activity && isUnderway(activity) ? (
          <button type="button" className="btn" aria-pressed={watching} onClick={toggleWatch}>
            <Icon name={watching ? "check" : "bell"} size={14} />{t(watching ? copy.watching : copy.watch)}
          </button>
        ) : null}
      </div>
    ) : null;
  } else if (item.kind === "imported") {
    actions = (
      <>
        <div className="dacts">
          <button type="button" className="btn" onClick={() => void prep()}><Icon name="plus" size={14} />{t(copy.addPrep)}</button>
          {link(t(copy.openIn, { name: group || name }))}
        </div>
        <div className="faint" style={{ fontSize: 12.5 }}>{t(copy.readOnly, { name: group || name })}</div>
      </>
    );
  } else {
    actions = (
      <div className="dacts">
        <button type="button" className="btn primary" onClick={() => void startFocus()}><Icon name="play" size={14} />{t(copy.startFocus)}</button>
        {item.kind === "event" && item.sourceId === "planner.tasks" ? <button type="button" className="btn" onClick={() => openDrawer({ kind: "eventEditor", id: item.refId })}><Icon name="cal" size={14} />{t(editorCopy.edit)}</button> : null}
        {item.kind === "routine" ? <button type="button" className="btn" onClick={() => openDrawer({ kind: "routines" })}><Icon name="repeat" size={14} />{t(copy.editRoutine)}</button> : null}
      </div>
    );
  }

  const head = (
    <>
      <span className="chip"><span className="dot" style={{ background: color, color }} />{name}</span>
      {source && !source.locked ? <button type="button" className={`kind k-${kind}`} onClick={toggleKind}>{t(kind === "me" ? copy.needsMe : copy.fyi)}</button> : null}
    </>
  );

  return (
    <Drawer head={head} closing={closing} onClose={onClose} label={item.title}>
      <div className="dt">{item.title}</div>
      <div className="muted" style={{ fontSize: 15 }}>{dayLong(item.date)}{when}</div>
      {item.kind === "activity" && activity ? (
        <div className="focusbox" style={{ gridTemplateColumns: "1fr" }}>
          <div>
            <div className="row">
              <span className="kicker">{t(copy.onMachine)}</span>
              <span className="spacer" />
              <span className="faint" style={{ fontSize: 12 }}>{name}</span>
            </div>
            <div style={{ marginTop: 6, fontSize: 15 }}>{status}</div>
            {activity.progress !== null && activity.state === "running"
              ? <div className="oat-prog" style={{ marginTop: 10, height: 8 }}><span style={{ width: `${activity.progress}%` }} /></div> : null}
          </div>
        </div>
      ) : null}
      {name ? <div className="field-row"><span>{t(copy.calendar)}</span><span>{name}{group ? <span className="faint"> · {group}</span> : null}</span></div> : null}
      {item.location ? <div className="field-row"><span>{t(copy.where)}</span><span>{item.location}</span></div> : null}
      <div className="field-row"><span>{t(copy.counts)}</span><span>{t(item.counts ? copy.countsMe : copy.countsFyi)}</span></div>
      {actions}
      {source && !source.locked ? (
        <>
          <div className="sect-h"><span className="label">{t(copy.thisCalendar)}</span></div>
          <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
            <button type="button" className="tbtn" onClick={toggleKind}>{t(kind === "me" ? copy.treatFyi : copy.treatMe)}</button>
            <button type="button" className="tbtn" onClick={() => { updateCalendar(changeFilter({ hidden: toggleHidden(prefs.calendar.hidden, source.id) })); onClose(); }}>{t(copy.hide, { name })}</button>
            <button type="button" className="tbtn" data-pop-anchor onClick={(e) => togglePop("calpanel", e.currentTarget, { wide: true })}>{t(copy.allCalendars)}</button>
          </div>
        </>
      ) : null}
    </Drawer>
  );
}

