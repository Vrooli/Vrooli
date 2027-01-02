import { useEffect, useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useFocusClock, useFocusSession, type FocusSessionApi, type FocusView } from "../data/focus";
import { SCOPE_RING_C, clockFace } from "../model/focus";
import { dur } from "../model/format";
import { clock, hm } from "../model/time";
import { useAppearance } from "../state/appearance";
import { useOverlays } from "../state/overlays";
import { Icon } from "../ui/Icon";
import { Presence } from "../ui/Presence";
import { StarCanvas } from "../world/World";
import { sceneUrl } from "../world/scenes";

/**
 * Where the telescope's aperture sits on each frame plate, in percent of the
 * viewport. The star field, the progress ring and the clock all align to it.
 */
const APERTURE = {
  desktop: { left: 24.2, top: 1.2, width: 51.4, ringNudge: 8, plate: "scope-desktop" },
  phone: { left: 7, top: 23, width: 86, ringNudge: 3, plate: "scope-mobile" },
} as const;

/** The full-screen telescope. Stays mounted through its exit animation. */
export function FocusLayer() {
  const { focusOpen, setFocusOpen } = useOverlays();
  const session = useFocusSession();
  const ended = !session.loading && !session.focus;
  // A session that ends (here or elsewhere) takes the scope down with it.
  useEffect(() => { if (focusOpen && ended) setFocusOpen(false); }, [focusOpen, ended, setFocusOpen]);
  return (
    <div id="foc">
      <Presence value={focusOpen ? session.focus : null} render={(focus, closing) => <FocusScope focus={focus} session={session} closing={closing} />} />
    </div>
  );
}

function FocusScope({ focus, session, closing }: { focus: FocusView; session: FocusSessionApi; closing: boolean }) {
  const { t } = useTranslation();
  const { device } = useAppearance();
  const { setFocusOpen, openDrawer } = useOverlays();
  const [showDetails, setShowDetails] = useState(false);
  const figures = useFocusClock(focus);
  if (!figures) return null;
  const s = strings.observatory.focus;
  const ap = APERTURE[device];
  const running = focus.snapshot.working;
  const { over, progress, elapsed } = figures;
  const face = clockFace(figures, focus.countsDown);
  const box = { left: `${ap.left}%`, top: `${ap.top}%`, width: `${ap.width}%`, aspectRatio: "1" } as const;
  const mode = over ? t(s.overtime) : focus.countsDown && focus.targetMinutes !== null ? t(s.countingDown, { m: Math.round(focus.targetMinutes) }) : t(s.countingUp);
  const head = `${t(running ? s.running : s.paused)} · ${mode}`;
  const tail = focus.blockEnd !== null ? t(s.blockEnds, { time: hm(focus.blockEnd) }) : focus.targetMinutes !== null ? t(s.target, { d: dur(focus.targetMinutes) }) : null;
  const done = focus.steps.filter((x) => x.done).length;
  // The title is the way back into the item: opening it minimises the scope to
  // the bar and shows the task drawer again, so the notes stay one press away.
  const openItem = () => { setFocusOpen(false); if (focus.workItemId) openDrawer({ kind: "task", id: focus.workItemId }); };
  const canOpenItem = !!focus.workItemId;
  return (
    <div className={`focus${closing ? " closing" : ""}`}>
      <div className="ap" style={{ ...box, background: "radial-gradient(circle at 50% 60%,#2a2650,#0b0a17 70%)" }}><StarCanvas kind="aperture" id="focussky" /></div>
      <div className="frame" style={{ backgroundImage: `url(${sceneUrl(ap.plate)})` }} />
      <div className="ringo" style={{ left: `${ap.left + 1}%`, top: `calc(${ap.top}% + ${ap.ringNudge}px)`, width: `${ap.width - 2}%`, aspectRatio: "1" }}>
        <svg viewBox="0 0 100 100">
          <circle cx="50" cy="50" r="49" fill="none" stroke="rgba(255,255,255,.08)" strokeWidth=".6" />
          <circle className="val" id="fring" cx="50" cy="50" r="49" fill="none" strokeWidth="1" strokeDasharray={SCOPE_RING_C.toFixed(1)} strokeDashoffset={(SCOPE_RING_C * (1 - progress)).toFixed(1)} />
        </svg>
      </div>
      <div className="inner" style={box}>
        <div className="fhead">{head}</div>
        {canOpenItem ? (
          <button type="button" className="ft" title={t(s.openTask)} onClick={openItem}>{focus.title}</button>
        ) : (
          <div className="ft">{focus.title}</div>
        )}
        <div className={`big lclock${over ? " over" : ""}`}>{face.plus ? "+" : ""}{clock(face.seconds)}</div>
        <div className="fsub">{t(s.soFar, { m: Math.round(elapsed / 60) })}{tail ? ` · ${tail}` : ""}</div>
        <div className="ctl">
          <button type="button" className="btn primary lg" onClick={() => void session.toggle()}>
            <Icon name={running ? "pause" : "play"} size={16} />{t(running ? s.pause : s.resume)}
          </button>
          <button type="button" className="btn lg" onClick={() => void session.takeBreak()}>{t(s.break)}</button>
          <button type="button" className="btn lg" onClick={() => void session.finish()}><Icon name="check" size={16} />{t(s.done)}</button>
        </div>
      </div>
      <button type="button" className="iconbtn close" title={t(s.minimiseTip)} aria-label={t(s.minimise)} onClick={() => setFocusOpen(false)}><Icon name="x" /></button>
      {device === "phone" ? null : (
        <>
          <button type="button" className="btn sm details-tab" aria-expanded={showDetails} onClick={() => setShowDetails((v) => !v)}>
            <Icon name={showDetails ? "chev" : "chevl"} size={13} />{t(showDetails ? s.detailsHide : s.details)}
          </button>
          {showDetails ? (
            <div className="side" role="complementary">
              <section className="side-sec">
                <div className="side-h">{t(s.steps, { done, total: focus.steps.length })}</div>
                {focus.steps.length ? focus.steps.map((step) => (
                  <div key={step.id} className={`side-step${step.done ? " done" : ""}`}>{step.title}</div>
                )) : <div className="side-empty">{t(s.noSteps)}</div>}
              </section>
              <section className="side-sec">
                <div className="side-h">{t(s.interruptions, { n: focus.interruptions })}</div>
                <button type="button" className="btn sm" onClick={() => void session.logInterruption()}>{t(s.logOne)}</button>
              </section>
            </div>
          ) : null}
        </>
      )}
    </div>
  );
}
