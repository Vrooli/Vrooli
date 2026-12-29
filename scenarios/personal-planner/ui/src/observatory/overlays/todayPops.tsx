import { useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useCaptureGoals } from "../data/capture";
import { useInbox } from "../data/inbox";
import { useCalendarSources, useUpdateSource } from "../data/sources";
import { reservationOf, useTodayView } from "../data/today";
import { useEstimatePadding, useWorkCommands, useWorkDetail } from "../data/work";
import { dur } from "../model/format";
import { decisionsOf, TRIAGE, type InboxEntry } from "../model/inbox";
import { useDecisionLabel } from "../pages/inbox/pieces";
import { hm } from "../model/time";
import type { FitKey } from "../model/today";
import { useOverlays } from "../state/overlays";
import { useToast } from "../state/toast";
import { Icon } from "../ui/Icon";
import { MenuItem } from "../ui/Popover";
import { useDecide } from "./inboxActions";
import { SNOOZE_CHOICES, useWorkActions } from "./workActions";

/**
 * Today's and the Inbox's popovers (v4 `popHTML`): fit parts, Not now, Fill a
 * gap, Decide, an app's options and the goal picker. Each is keyed
 * `<kind>:<arg>` in the overlay state.
 */

/** The registry's popover contract: `id` is everything after the key's first ":". */
export type PopProps = { id: string; onClose: () => void };

const today = strings.observatory.today;
const inbox = strings.observatory.inbox;
const FIT_KEYS: readonly FitKey[] = ["ev", "pl", "bu", "fr"];
const SUM: ReadonlyArray<readonly [FitKey | "hours", "hours" | "meetings" | "planned" | "buffer"]> = [["hours", "hours"], ["ev", "meetings"], ["pl", "planned"], ["bu", "buffer"]];
const SETTINGS_PLANNING = "/settings/planning";

/* ------------------------------------------------------------------- fit */

export function FitPop({ id: arg, onClose: closePop }: PopProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const view = useTodayView();
  const { data: padding } = useEstimatePadding();
  const { openDrawer, togglePop } = useOverlays();
  const key = FIT_KEYS.includes(arg as FitKey) ? (arg as FitKey) : "fr";
  const fit = view.fit;
  if (!fit) return null;
  const minutes = Object.fromEntries(fit.parts.map((p) => [p.key, p.minutes])) as Record<FitKey, number>;
  const inHours = (s: number, e: number) => e > fit.dayStart && s < fit.dayEnd;
  const slipped = view.groups.slipped;
  const deep = padding?.get("deep");

  let rows: React.ReactNode[] = [];
  let foot = "";
  if (key === "ev") {
    rows = view.meetings.filter((m) => inHours(m.start, m.end)).map((m) => (
      <MenuItem key={m.id} className="fitrow" onSelect={() => openDrawer({ kind: "event", id: m.id })}>
        <span className="sd" style={{ background: m.source?.color }} />
        <span className="ft">{m.title}<small>{m.source?.name ?? ""}</small></span>
        <span className="fv">{hm(m.start)}–{hm(m.end)}</span>
      </MenuItem>
    ));
    foot = t(today.pop.meetingsFoot);
  }
  if (key === "pl") {
    rows = view.groups.scheduled.map((e) => (
      <MenuItem key={e.key} className="fitrow" onSelect={() => openDrawer({ kind: "task", id: e.row.id })}>
        <span className="sd" style={{ background: "var(--primary)" }} />
        <span className="ft">{e.row.title}<small>{hm(e.placement?.start ?? 0)}–{hm((e.placement?.start ?? 0) + (e.placement?.minutes ?? 0))}</small></span>
        <span className="fv">{dur(e.placement?.minutes || e.row.estimateMinutes)}</span>
      </MenuItem>
    ));
    foot = slipped.length ? t(today.pop.plannedFoot, { n: slipped.length, d: dur(slipped.reduce((a, e) => a + e.row.estimateMinutes, 0)) }) : "";
  }
  if (key === "bu") {
    rows = [
      <div key="note" className="fitnote">{t(today.pop.bufferNote)}{deep ? t(today.pop.bufferPadding, { x: deep.toFixed(1), d: dur(minutes.bu) }) : ""}</div>,
      <MenuItem key="change" className="fitrow" onSelect={() => { closePop(); void navigate(SETTINGS_PLANNING); }}>
        <span className="sd" style={{ background: "var(--muted)" }} />
        <span className="ft">{t(today.pop.changeBuffer)}<small>{t(today.pop.changeBufferWhere)}</small></span>
        <Icon name="chev" size={14} />
      </MenuItem>,
    ];
  }
  if (key === "fr") {
    rows = (view.day?.freeIntervals ?? []).map(([a, b]) => (
      <button type="button" role="menuitem" key={a} className="mi fitrow" data-pop-anchor onClick={(e) => togglePop(`fill:${a}`, e.currentTarget, { range: [a, b] })}>
        <span className="sd free" />
        <span className="ft">{hm(a)}–{hm(b)}<small>{t(a < view.now ? today.pop.earlier : today.pop.open)}</small></span>
        <span className="fv">{dur(b - a)}</span>
        <span className="fill">{t(today.agenda.fill)}</span>
      </button>
    ));
    foot = t(today.pop.freeFoot);
  }
  const head = t(today.pop.head, { part: t(today.fit.part[key]), d: dur(minutes[key]) });
  return (
    <>
      <div className="fitpop">
        <div className="pl" style={{ padding: "2px 10px 6px" }}>{head}</div>
        {rows.length ? rows : <div className="fitnote">{t(today.pop.nothing)}</div>}
        <div className="fitsum">
          {SUM.map(([k, word]) => (
            <span key={k} className={k === key ? "on" : ""}>{t(today.pop.sum[word], { d: dur(k === "hours" ? fit.hours : minutes[k]) })} </span>
          ))}
          <span className={key === "fr" ? "on" : ""}>{t(today.pop.sum.free, { d: dur(fit.free) })}</span>
        </div>
        {foot ? <div className="fitfoot">{foot}</div> : null}
      </div>
    </>
  );
}

/* --------------------------------------------------------------- not now */

export function SnoozePop({ id: workId, onClose: closePop }: PopProps) {
  const { t } = useTranslation();
  const view = useTodayView();
  const { data } = useWorkDetail(workId);
  const actions = useWorkActions();
  const { scheduled, anyTime, slipped } = view.groups;
  const booked = [...scheduled, ...anyTime, ...slipped].find((e) => e.row.id === workId)?.placement ?? null;
  // A miss is history, not a live reservation: snoozing must place it anew.
  const reservation = booked && !booked.missed ? reservationOf(booked) : null;
  const record = data?.record ?? view.records.get(workId);
  return (
    <>
      <div className="pl">{t(today.snooze.title)}</div>
      {SNOOZE_CHOICES.map((c) => (
        <MenuItem key={c} onSelect={() => {
          closePop();
          if (record) void actions.snooze({ id: record.id, title: record.title, revision: record.revision, estimate: record.estimate }, c, reservation);
        }}>
          <Icon name="later" size={15} />{t(today.snooze[c])}
        </MenuItem>
      ))}
    </>
  );
}

/* ------------------------------------------------------------------ fill */

export function FillPop({ onClose: closePop }: PopProps) {
  const { t } = useTranslation();
  const { pop } = useOverlays();
  const view = useTodayView();
  const actions = useWorkActions();
  const [a, b] = pop?.range ?? [0, 0];
  const fits = view.fillable.filter(({ record }) => record.estimate > 0 && record.estimate <= b - a);
  return (
    <>
      <div className="pl">{t(today.fill.title, { d: dur(b - a), time: hm(a) })}</div>
      {fits.length ? fits.map(({ record, anyTime }) => (
        <MenuItem key={record.id} onSelect={() => {
          closePop();
          void actions.placeAt({ id: record.id, title: record.title, revision: record.revision, estimate: record.estimate }, a, reservationOf(anyTime));
        }}>
          <Icon name="plus" size={15} /><span style={{ flex: 1 }}>{record.title}</span><span className="faint">{dur(record.estimate)}</span>
        </MenuItem>
      )) : <div className="fitnote">{t(today.fill.none)}</div>}
    </>
  );
}

/* ---------------------------------------------------------------- triage */

/** An Inbox item by key, waiting or put off to Someday. */
function useEntry(key: string): InboxEntry | undefined {
  const { data } = useInbox();
  const someday = useInbox("someday");
  return data?.find((e) => e.key === key) ?? someday.data?.find((e) => e.key === key);
}

export function TriagePop({ id: key, onClose: closePop }: PopProps) {
  const { t } = useTranslation();
  const { togglePop } = useOverlays();
  const entry = useEntry(key);
  const decide = useDecide();
  const label = useDecisionLabel();
  if (!entry) return null;
  return (
    <>
      <div className="pl">{t(inbox.menu.decide)}</div>
      {decisionsOf(entry, "menu").map((k) => {
        const allowed = entry.allowed.includes(k);
        return (
          <button
            type="button"
            role="menuitem"
            key={k}
            className="mi"
            disabled={!allowed}
            title={allowed ? undefined : t(inbox.notAllowed)}
            data-pop-anchor={k === "goal" ? true : undefined}
            onClick={(e) => {
              if (k === "goal") togglePop(`goalpick:inbox|${entry.key}`, e.currentTarget);
              else { closePop(); void decide(entry, k); }
            }}
          >
            <Icon name={TRIAGE[k].icon} />{label(entry, k)}
          </button>
        );
      })}
    </>
  );
}

/* --------------------------------------------------------- an app's menu */

export function SourceMenuPop({ id: sourceId, onClose: closePop }: PopProps) {
  const { t } = useTranslation();
  const toast = useToast();
  const { data: entries } = useInbox();
  const { data: sources } = useCalendarSources();
  const update = useUpdateSource();
  const decide = useDecide();
  const source = sources?.find((s) => s.id === sourceId);
  const mine = (entries ?? []).filter((e) => e.source.id === sourceId);
  const name = source?.name ?? mine[0]?.source.name ?? "";
  const dated = mine.filter((e) => e.date && e.allowed.includes("sched"));
  const route = mine.find((e) => e.openUrl)?.openUrl;
  const acceptAll = async () => {
    closePop();
    let n = 0;
    for (const e of dated) if (await decide(e, "sched", { dateOnly: true })) n++;
    if (n) toast(t(inbox.toast.acceptedAll, { n }));
  };
  const change = (patch: { kind?: "fyi"; muted?: boolean }, done: string) => {
    closePop();
    if (!source) return;
    update.mutate({ source, ...patch }, { onSuccess: () => toast(done) });
  };
  return (
    <>
      <div className="pl">{name}</div>
      <MenuItem onSelect={() => void acceptAll()}><Icon name="check" size={15} />{t(inbox.menu.acceptAll)}</MenuItem>
      <button type="button" role="menuitem" className="mi" disabled={!source} onClick={() => change({ kind: "fyi" }, t(inbox.toast.fyi, { name }))}>
        <Icon name="eye" size={15} />{t(inbox.menu.fyi)}
      </button>
      <button type="button" role="menuitem" className="mi" disabled={!source} onClick={() => change({ muted: true }, t(inbox.toast.muted, { name }))}>
        <Icon name="bell" size={15} />{t(inbox.menu.mute)}
      </button>
      {route ? (
        <MenuItem onSelect={() => { closePop(); window.open(route, "_blank", "noopener"); }}><Icon name="arrowr" size={15} />{t(inbox.menu.open, { name })}</MenuItem>
      ) : null}
    </>
  );
}

/* ------------------------------------------------------------- goal pick */

/**
 * Files work (`goalpick:<workId>`) or an Inbox item (`goalpick:inbox|<key>`)
 * under a goal.
 */
export function GoalPickPop({ id: arg, onClose: closePop }: PopProps) {
  const { t } = useTranslation();
  const goals = useCaptureGoals();
  const forInbox = arg.startsWith("inbox|");
  const entry = useEntry(forInbox ? arg.slice(6) : "");
  const { data } = useWorkDetail(forInbox ? null : arg);
  const commands = useWorkCommands();
  const actions = useWorkActions();
  const decide = useDecide();
  const choose = (goalId: string) => {
    closePop();
    if (forInbox) {
      if (entry && goalId) void decide(entry, "goal", { goalId });
      return;
    }
    const r = data?.record;
    if (r) commands.update({ id: r.id, title: r.title, revision: r.revision, estimate: r.estimate }, { goalId }).catch(actions.failed);
  };
  return (
    <>
      <div className="pl">{t(inbox.goalpick.title)}</div>
      {goals.map((g) => (
        <MenuItem key={g.id} onSelect={() => choose(g.id)}>
          <span style={{ width: 9, height: 9, borderRadius: "50%", background: g.color }} />{g.title}
        </MenuItem>
      ))}
      {forInbox ? null : <MenuItem onSelect={() => choose("")}>{t(inbox.goalpick.none)}</MenuItem>}
    </>
  );
}

