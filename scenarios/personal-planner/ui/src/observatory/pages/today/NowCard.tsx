import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useFocusClock, useFocusSession } from "../../data/focus";
import { clockFace } from "../../model/focus";
import { dur } from "../../model/format";
import { clock, hm } from "../../model/time";
import type { TodayEntry } from "../../model/today";
import { useOverlays } from "../../state/overlays";
import { Ring } from "../../ui/bits";
import { Icon } from "../../ui/Icon";

const copy = strings.observatory.today.now;
const RING = 86;

/** The session in progress, or the next block when nothing is running. */
export function NowCard({ next, now }: { next: TodayEntry | null; now: number }) {
  const { t } = useTranslation();
  const session = useFocusSession();
  const { focus } = session;
  const figures = useFocusClock(focus);
  const { openDrawer, setFocusOpen } = useOverlays();

  if (focus && figures) {
    const face = clockFace(figures, focus.countsDown);
    const running = focus.snapshot.working;
    const doneSteps = focus.steps.filter((s) => s.done).length;
    return (
      <div className="glass nowcard rise" style={{ ["--i" as string]: 2 }} role="presentation" onClick={() => focus.workItemId && openDrawer({ kind: "task", id: focus.workItemId })}>
        <div className="ringw">
          <Ring progress={figures.progress} size={RING}>
            <span className={`lclock${face.over ? " over" : ""}`}>{face.plus ? "+" : ""}{clock(face.seconds)}</span>
          </Ring>
        </div>
        <div style={{ minWidth: 0 }}>
          <div className="kicker">{running ? t(copy.focusing) : t(copy.pausedAt, { m: Math.round(figures.elapsed / 60), t: focus.targetMinutes ?? 0 })}</div>
          <div className="t">{focus.title}</div>
          <div className="row" style={{ gap: 8, marginTop: 10, flexWrap: "wrap" }}>
            <button type="button" className="btn primary sm" onClick={(e) => { e.stopPropagation(); void session.toggle(); }}>
              <Icon name={running ? "pause" : "play"} size={13} />{t(running ? copy.pause : copy.resume)}
            </button>
            <button type="button" className="btn sm" onClick={(e) => { e.stopPropagation(); setFocusOpen(true); }}>
              <Icon name="expand" size={13} />{t(copy.focusView)}
            </button>
            <span className="faint" style={{ fontSize: 12.5 }}>{focus.steps.length ? t(copy.steps, { done: doneSteps, total: focus.steps.length }) : ""}</span>
          </div>
        </div>
      </div>
    );
  }

  const start = next?.placement?.start;
  if (!next || start === undefined) return null;
  const begin = async () => {
    if (await session.start({ id: next.row.id, title: next.row.title })) setFocusOpen(true);
  };
  return (
    <div className="glass nowcard rise" style={{ ["--i" as string]: 2 }} role="presentation" onClick={() => openDrawer({ kind: "task", id: next.row.id })}>
      <div className="ringw"><Ring progress={0} size={RING}>{hm(start)}<small>{t(copy.next)}</small></Ring></div>
      <div>
        <div className="kicker">{t(copy.upNext)}</div>
        <div className="t">{next.row.title}</div>
        <div className="row" style={{ gap: 8, marginTop: 10 }}>
          <button type="button" className="btn primary sm" onClick={(e) => { e.stopPropagation(); void begin(); }}><Icon name="play" size={13} />{t(copy.startNow)}</button>
          <span className="faint" style={{ fontSize: 13 }}>{t(copy.startsIn, { d: dur(next.row.estimateMinutes), in: dur(start - now) })}</span>
        </div>
      </div>
    </div>
  );
}
