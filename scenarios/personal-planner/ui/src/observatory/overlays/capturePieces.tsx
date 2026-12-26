import type { CSSProperties } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { CaptureGoal, CaptureHit, DayFit, RecentCapture } from "../data/capture";
import {
  ADDABLE_CHIPS, CHIP_ORDER, LENGTH_CHOICES, TIME_CHOICES, captureCommand, dayChoices, fitVerdict,
  type CaptureState, type ChipKind, type ChipOverrides, type ChipValue, type Token,
} from "../model/capture";
import { dayName, dayShort, dur, monthDay } from "../model/format";
import { addDays, dayOfMonth, hm, type IsoDate } from "../model/time";
import { PAGES, type PageKey } from "../shell/nav";
import { Icon, type IconName } from "../ui/Icon";
import { Rich } from "./Rich";

/** Each chip's icon and colour, as drawn in v4 (`PK`). */
const CHIP_LOOK: Record<ChipKind, { icon: IconName; color: string }> = {
  day: { icon: "cal", color: "--src-work" },
  time: { icon: "clock", color: "--src-health" },
  len: { icon: "timer", color: "--src-tasks" },
  goal: { icon: "goals", color: "--src-routine" },
  due: { icon: "hourglass", color: "--src-portfolio" },
  rep: { icon: "repeat", color: "--src-nooch" },
};

const mc = (kind: ChipKind) => ({ ["--mc" as string]: `var(${CHIP_LOOK[kind].color})` }) as CSSProperties;

/** "Today", "Tomorrow", else "Tue, Dec 22". */
export function useDayLabel(today: IsoDate): (date: IsoDate) => string {
  const { t } = useTranslation();
  const words = { today: t(strings.observatory.capture.today), tomorrow: t(strings.observatory.capture.tomorrow) };
  return (date) => (date === today ? words.today : date === addDays(today, 1) ? words.tomorrow : dayShort(date));
}

function chipText(kind: ChipKind, value: ChipValue[ChipKind], ctx: { dayLabel: (d: IsoDate) => string; goals: readonly CaptureGoal[] }): string {
  switch (kind) {
    case "day": return ctx.dayLabel(value as IsoDate);
    case "time": return hm(value as number);
    case "len": return dur(value as number);
    case "goal": return ctx.goals.find((g) => g.id === value)?.title ?? "";
    case "due": return monthDay(value as IsoDate);
    case "rep": return String(value);
  }
}

/** The typed text with every recognised phrase highlighted in its chip's colour. */
export function Mirror({ text, tokens, overrides }: { text: string; tokens: readonly Token[]; overrides: ChipOverrides }) {
  const parts: React.ReactNode[] = [];
  let at = 0;
  for (const token of tokens) {
    parts.push(text.slice(at, token.start));
    parts.push(<mark key={token.start} className={overrides[token.kind] === "dismissed" ? "struck" : ""} style={mc(token.kind)}>{text.slice(token.start, token.end)}</mark>);
    at = token.end;
  }
  parts.push(text.slice(at));
  return <>{parts}</>;
}

type ChipActions = {
  editing: ChipKind | null;
  onEdit: (kind: ChipKind) => void;
  onRemove: (kind: ChipKind) => void;
  onPick: <K extends ChipKind>(kind: K, value: ChipValue[K]) => void;
};

/** Chips for what was understood, then "+ Day / Time / Length / Goal" for what wasn't. */
export function Chips({ state, today, goals, ...actions }: { state: CaptureState; today: IsoDate; goals: readonly CaptureGoal[] } & ChipActions) {
  const { t } = useTranslation();
  const { chips } = state;
  const have = CHIP_ORDER.filter((k) => chips[k]);
  const missing = ADDABLE_CHIPS.filter((k) => !chips[k]);
  const name = (k: ChipKind) => t(strings.observatory.capture.chip[k]);
  const dayLabel = useDayLabel(today);
  return (
    <>
      {have.map((k, i) => {
        const chip = chips[k];
        if (!chip) return null;
        return (
          <span key={k} className={`pc ${chip.auto ? "auto" : ""} ${actions.editing === k ? "on" : ""}`} style={{ ...mc(k), animationDelay: `${i * 40}ms` }}>
            <button type="button" className="pv" title={t(strings.observatory.capture.change, { what: name(k).toLowerCase() })} onClick={() => actions.onEdit(k)}>
              <Icon name={CHIP_LOOK[k].icon} />{chipText(k, chip.value, { dayLabel, goals })}
            </button>
            <button type="button" className="px" aria-label={t(strings.observatory.capture.remove, { what: name(k) })} onClick={() => actions.onRemove(k)}><Icon name="x" /></button>
            {actions.editing === k ? <ChipEditor kind={k} value={chip.value} today={today} goals={goals} onPick={actions.onPick} /> : null}
          </span>
        );
      })}
      {missing.map((k) => (
        <span key={k} style={{ position: "relative" }}>
          <button type="button" className="padd" onClick={() => actions.onEdit(k)}><Icon name="plus" size={12} />{name(k)}</button>
          {actions.editing === k ? <ChipEditor kind={k} value={null} today={today} goals={goals} onPick={actions.onPick} /> : null}
        </span>
      ))}
    </>
  );
}

function ChipEditor({ kind, value, today, goals, onPick }: { kind: ChipKind; value: ChipValue[ChipKind] | null; today: IsoDate; goals: readonly CaptureGoal[]; onPick: ChipActions["onPick"] }) {
  const { t } = useTranslation();
  const choice = (key: string | number, on: boolean, label: React.ReactNode, pick: () => void) => (
    <button type="button" key={key} className={on ? "on" : ""} onClick={pick}>{label}</button>
  );
  let inner: React.ReactNode;
  switch (kind) {
    case "day":
      inner = <div className="grid">{dayChoices(today).map((d, i) => choice(d, value === d, i === 0 ? t(strings.observatory.capture.today) : i === 1 ? t(strings.observatory.capture.tmrw) : `${dayName(d)} ${dayOfMonth(d)}`, () => onPick("day", d)))}</div>;
      break;
    case "time":
      inner = <div className="grid">{TIME_CHOICES.map((m) => choice(m, value === m, hm(m), () => onPick("time", m)))}</div>;
      break;
    case "len":
      inner = <div className="grid">{LENGTH_CHOICES.map((m) => choice(m, value === m, dur(m), () => onPick("len", m)))}</div>;
      break;
    case "goal":
      inner = (
        <div className="opts">
          {goals.map((g) => choice(g.id, value === g.id, <><span style={{ width: 8, height: 8, borderRadius: "50%", background: g.color }} />{g.title}</>, () => onPick("goal", g.id)))}
        </div>
      );
      break;
    case "due":
    case "rep":
      inner = <div className="faint" style={{ fontSize: 12.5, padding: 4 }}>{t(strings.observatory.capture.typeIt)}</div>;
  }
  return (
    <div className="glass strong ped" role="presentation" onClick={(e) => e.stopPropagation()}>
      <div className="label" style={{ margin: "0 0 8px" }}>{t(strings.observatory.capture.chip[kind])}</div>
      {inner}
    </div>
  );
}

/** "Goes to your Inbox" / "Adds to Tue at 13:00 for 1 h · Fits?" */
export function Destination({ state, today, goals, fit }: { state: CaptureState; today: IsoDate; goals: readonly CaptureGoal[]; fit: DayFit | null | undefined }) {
  const { t } = useTranslation();
  const dayLabel = useDayLabel(today);
  const command = captureCommand(state, today);
  if (command === "empty") return null;
  const s = strings.observatory.capture;
  const enter = <kbd>{t(s.keys.enter)}</kbd>;
  const { chips } = state;
  const rep = chips.rep?.value ?? "";
  const repeatLine = (body: React.ReactNode) => (
    <div className="pdest">
      <Icon name="repeat" size={18} />
      <div style={{ flex: 1 }}>{body}</div>
      {enter}
    </div>
  );
  if (command === "repeatNeedsTime") {
    return repeatLine(<><Rich k={s.dest.repeatNeedsTime} values={{ rep }} /><div><span className="fitwarn">{t(s.dest.repeatNeedsTimeHint)}</span></div></>);
  }
  if (command.repeat) {
    return repeatLine(<Rich k={s.dest.repeats} values={{ rep, time: hm(command.repeat.start), len: dur(command.minutes) }} />);
  }
  if (!command.placement) {
    const goal = goals.find((g) => g.id === command.goalId)?.title;
    return (
      <div className="pdest">
        <Icon name="inbox" size={18} />
        <div style={{ flex: 1 }}>
          {goal ? <Rich k={s.dest.inboxGoal} values={{ goal }} /> : <Rich k={s.dest.inbox} />}
          <div className="faint" style={{ fontSize: 12.5 }}>{t(s.dest.inboxHint)}</div>
        </div>
        {enter}
      </div>
    );
  }
  const { date, start } = command.placement;
  const values = { day: dayLabel(date), time: start === undefined ? "" : hm(start), len: chips.len ? dur(chips.len.value) : "" };
  const key = start === undefined ? (chips.len ? s.dest.anyFor : s.dest.any) : (chips.len ? s.dest.atFor : s.dest.at);
  return (
    <div className="pdest">
      <Icon name="cal" size={18} />
      <div style={{ flex: 1 }}>
        <Rich k={key} values={values} />
        <div>{fit ? <FitLine fit={fit} date={date} start={start} minutes={command.minutes} /> : null}</div>
      </div>
      {enter}
    </div>
  );
}

function FitLine({ fit, date, start, minutes }: { fit: DayFit; date: IsoDate; start?: number; minutes: number }) {
  const { t } = useTranslation();
  const s = strings.observatory.capture.fit;
  const day = dayName(date);
  const v = fitVerdict({ free: fit.free, busy: fit.busy, start, minutes });
  switch (v.kind) {
    case "overlap": return <span className="fitwarn">{t(s.overlap, { title: v.title, start: hm(v.start), end: hm(v.end) })}</span>;
    case "freeThen": return <span className="fitok">{t(s.freeThen, { day, free: dur(v.keeps) })}</span>;
    case "fits": return <span className="fitok">{t(s.fits, { day, free: dur(v.free) })}</span>;
    case "full": return <span className="fitwarn">{t(s.full, { day, over: dur(v.over) })}</span>;
  }
}

const TRIES = ["a", "b", "c"] as const;

/** Empty palette: three examples, then the newest captures still in the Inbox. */
export function Suggestions({ recent, onTry, onOpen, capturedWhen }: { recent: readonly RecentCapture[]; onTry: (text: string) => void; onOpen: (id: string) => void; capturedWhen: (ms: number) => string }) {
  const { t } = useTranslation();
  const s = strings.observatory.capture;
  return (
    <>
      <div className="psect" style={{ borderTop: 0 }}>
        <div className="label" style={{ padding: "6px 10px 8px" }}>{t(s.try)}</div>
        <div className="tries">
          {TRIES.map((k) => {
            const q = t(s.tries[k].q);
            return <button type="button" key={k} className="try" onClick={() => onTry(q)}>“{q}”<em>{t(s.tries[k].hint)}</em></button>;
          })}
        </div>
      </div>
      {recent.length ? (
        <div className="psect">
          <div className="label" style={{ padding: "6px 10px 4px" }}>{t(s.recent)}</div>
          {recent.map((r) => (
            <div key={r.id} className="pres" role="button" tabIndex={0} onClick={() => onOpen(r.id)} onKeyDown={(e) => { if (e.key === "Enter") onOpen(r.id); }}>
              <span className="ic"><Icon name="inbox" /></span>
              <span style={{ flex: 1 }}>{r.title}</span>
              <small>{r.capturedAtMs ? capturedWhen(r.capturedAtMs) : ""}</small>
            </div>
          ))}
        </div>
      ) : null}
    </>
  );
}

export type PageMatch = { key: PageKey; label: string };

const HIT_ICON: Record<CaptureHit["kind"], IconName> = { work: "today", goal: "goals", event: "cal" };

/** Typed palette: "Go to" pages, then tasks, goals and events whose titles match. */
export function Matches({ pages, hits, onPage, onHit }: { pages: readonly PageMatch[]; hits: readonly CaptureHit[]; onPage: (key: PageKey) => void; onHit: (hit: CaptureHit) => void }) {
  const { t } = useTranslation();
  const s = strings.observatory.capture;
  if (!pages.length && !hits.length) return null;
  const row = (key: string, icon: IconName, label: string, meta: string | null, act: () => void) => (
    <div key={key} className="pres" role="button" tabIndex={0} onClick={act} onKeyDown={(e) => { if (e.key === "Enter") act(); }}>
      <span className="ic"><Icon name={icon} /></span>
      <span style={{ flex: 1 }}>{label}</span>
      {meta === null ? null : <small>{meta}</small>}
    </div>
  );
  return (
    <div className="psect">
      <div className="label" style={{ padding: "6px 10px 4px" }}>{t(s.matches)}</div>
      {pages.map((p) => row(`page:${p.key}`, PAGES[p.key].icon, t(s.goTo, { page: p.label }), null, () => onPage(p.key)))}
      {hits.map((h) => row(`${h.kind}:${h.id}`, HIT_ICON[h.kind], h.title, h.kind === "goal" ? t(s.goal) : h.kind === "event" ? dayShort(h.date) : "", () => onHit(h)))}
    </div>
  );
}
