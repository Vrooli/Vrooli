import { useNavigate } from "react-router-dom";
import { LinkedText } from "../../ui/LinkedText";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { dayShort, dur, monthDay } from "../../model/format";
import { capturedPhrase, dayChipOf, decisionsOf, TRIAGE, type InboxEntry, type Suggestion, type TriageKey } from "../../model/inbox";
import { hm, type IsoDate } from "../../model/time";
import { PAGES } from "../../shell/nav";
import { useOverlays } from "../../state/overlays";
import { Icon } from "../../ui/Icon";

const copy = strings.observatory.inbox;

/** "captured yesterday" for your own captures. */
export function useCapturedText() {
  const { t } = useTranslation();
  return (e: InboxEntry, today: IsoDate) => {
    if (!e.capturedOn) return "";
    const phrase = capturedPhrase(e.capturedOn, today);
    return phrase === "date" ? t(copy.captured.date, { date: monthDay(e.capturedOn) }) : t(copy.captured[phrase]);
  };
}

type DecisionCopy = (typeof copy.action)[TriageKey] | (typeof copy.answer.review)[keyof typeof copy.answer.review] | (typeof copy.answer.change)[keyof typeof copy.answer.change];

/** A decision's name on this item: answers say what they do ("Free the time", "Keep my dates"). */
export function useDecisionLabel() {
  const { t } = useTranslation();
  return (e: InboxEntry, k: TriageKey): string => {
    const answers: Partial<Record<TriageKey, DecisionCopy>> | undefined =
      e.kind === "review" ? copy.answer.review : e.kind === "change" ? copy.answer.change : undefined;
    return t(answers?.[k] ?? copy.action[k]);
  };
}

/**
 * The line under an item's title: your note (or when you captured it), what
 * changed for an answer, otherwise who sent it — with its line when asked.
 */
export function useLeadText() {
  const { t } = useTranslation();
  const captured = useCapturedText();
  return (e: InboxEntry, today: IsoDate, withLine = true) => {
    const name = e.source.name;
    if (e.mine) return e.note || captured(e, today);
    if (e.review) return t(copy.review.lead[e.review.reason], { name });
    if (e.change) {
      const { before, after } = e.change;
      return t(copy.change.lead[e.change.kind], { name, before: before ? monthDay(before) : "", after: after ? monthDay(after) : "" });
    }
    return `${t(copy.stack.sentBy, { name })}${withLine && e.line ? ` · ${e.line}` : ""}`;
  };
}

/** What an answer is about, as chips: why the held time needs a look, or what Portfolio changed and what follows it. */
export function AnswerChips({ e }: { e: InboxEntry }) {
  const { t } = useTranslation();
  if (e.review) return <span className="chip warn">{t(copy.review.chip[e.review.reason])}</span>;
  const c = e.change;
  if (!c) return null;
  const moved = c.kind === "changed" && c.before && c.after;
  return (
    <>
      <span className="chip warn">{moved ? t(copy.change.chip.changed, { before: monthDay(c.before ?? ""), after: monthDay(c.after ?? "") }) : t(copy.change.chip[c.kind])}</span>
      {c.promises.length ? <span className="chip">{t(copy.change.chip.promises, { n: c.promises.length })}</span> : null}
      {c.affected.length ? <span className="chip">{t(copy.change.chip.blocks, { n: c.affected.length })}</span> : null}
    </>
  );
}

/** The day chip: "was due Dec 9", "date only · Dec 19" or "due Jan 4". */
export function DateChip({ e, today }: { e: InboxEntry; today: IsoDate }) {
  const { t } = useTranslation();
  const chip = dayChipOf(e, today);
  if (!chip) return null;
  return <span className={`chip${chip.warn ? " warn" : ""}`}>{t(copy.chip[chip.kind], { date: monthDay(chip.date) })}</span>;
}

/** "Tue, Dec 22 · 13:00 · 1 h": the time an item asked for. */
export function whenOf(e: InboxEntry): string {
  if (!e.date || e.start === undefined) return "";
  return [dayShort(e.date), hm(e.start), e.estimate ? dur(e.estimate) : ""].filter(Boolean).join(" · ");
}

/** One waiting item: source dot, title, what it carries, and quick decisions on hover. */
export function InboxRow({ e, index, today, leaving, onDecide }: {
  e: InboxEntry;
  index: number;
  today: IsoDate;
  leaving?: "collapse" | "gone";
  onDecide: (e: InboxEntry, action: TriageKey) => void;
}) {
  const { t } = useTranslation();
  const { openDrawer, togglePop } = useOverlays();
  const captured = useCapturedText();
  const label = useDecisionLabel();
  const when = whenOf(e);
  const c = e.source.color;
  const note = e.mine ? e.note || captured(e, today) : "";
  return (
    <div className={`wrapc${leaving === "gone" ? " gone" : ""}`} data-row={e.key}>
      <div>
        <div
          className={`item ibx-item rise${leaving ? " collapse" : ""}`}
          style={{ ["--i" as string]: index }}
          role="button"
          tabIndex={0}
          onClick={() => openDrawer({ kind: "inbox", id: e.key })}
          onKeyDown={(ev) => { if (ev.key === "Enter" && ev.target === ev.currentTarget) openDrawer({ kind: "inbox", id: e.key }); }}
        >
          <span className="dot" style={{ width: 10, height: 10, borderRadius: "50%", background: c, boxShadow: `0 0 10px ${c}`, margin: "0 6px" }} />
          <div className="tt">
            <span className="ti">{e.title}</span>
            <div className="meta">
              <AnswerChips e={e} />
              {when ? null : <DateChip e={e} today={today} />}
              {when ? <span className="chip ok"><Icon name="clock" size={11} /> {when}</span> : null}
              {e.estimate && !when ? <span className="chip">{dur(e.estimate)}</span> : null}
              {e.line ? <span className="chip">{e.line}</span> : null}
              {note ? <span className="faint" style={{ fontSize: 12, alignSelf: "center" }}><LinkedText text={note} /></span> : null}
            </div>
          </div>
          <span className="tm" />
          <div className="acts" role="presentation" onClick={(ev) => ev.stopPropagation()}>
            {decisionsOf(e, "row").map((k) => (
              <button type="button" key={k} className="tbtn" disabled={!e.allowed.includes(k)} title={e.allowed.includes(k) ? undefined : t(copy.notAllowed)} onClick={() => onDecide(e, k)}>
                <Icon name={TRIAGE[k].icon} size={13} />{label(e, k)}
              </button>
            ))}
            <button type="button" className="tbtn" data-pop-anchor aria-label={t(copy.more)} onClick={(ev) => togglePop(`triage:${e.key}`, ev.currentTarget)}>
              <Icon name="more" size={13} />
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

/** "Inbox clear". */
export function Zero() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  return (
    <div className="zero rise">
      <div style={{ fontSize: 42 }}>
        <Icon name="star" size={46} style={{ color: "var(--primary)", filter: "drop-shadow(0 0 14px var(--primary))" }} />
      </div>
      <div className="big">{t(copy.zero.title)}</div>
      <div className="muted" style={{ marginTop: 6 }}>{t(copy.zero.body)}</div>
      <button type="button" className="btn" style={{ marginTop: 16 }} onClick={() => void navigate(PAGES.today.path)}>{t(copy.zero.back)}</button>
    </div>
  );
}

/** The reason a decision is suggested, in words. */
export function WhyText({ s }: { s: Suggestion }) {
  const { t } = useTranslation();
  const v = s.why.values;
  switch (s.why.key) {
    case "late": return <>{t(copy.why.late, { n: v.n ?? 0 })}</>;
    case "askedTime": return <>{t(copy.why.askedTime, { day: dayShort(String(v.date)), time: hm(Number(v.start)) })}</>;
    case "wantedBy": return <>{t(copy.why.wantedBy, { date: dayShort(String(v.date)) })}</>;
    case "fitsToday": return <>{t(copy.why.fitsToday, { d: dur(Number(v.minutes)) })}</>;
    case "notNeeded": return <>{t(copy.why.notNeeded, { name: String(v.name) })}</>;
    default: return <>{t(copy.why[s.why.key])}</>;
  }
}
