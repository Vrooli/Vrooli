import { useEffect } from "react";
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
  const { setFocusOpen } = useOverlays();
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
        <div style={{ fontSize: 12, letterSpacing: ".16em", textTransform: "uppercase", color: "#c0b9cb" }}>{head}</div>
        <div className="ft">{focus.title}</div>
        <div className={`big lclock${over ? " over" : ""}`}>{face.plus ? "+" : ""}{clock(face.seconds)}</div>
        <div style={{ color: "#c0b9cb", fontSize: 13, marginTop: 6 }}>{t(s.soFar, { m: Math.round(elapsed / 60) })}{tail ? ` · ${tail}` : ""}</div>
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
        <div className="side">
          <div style={{ fontSize: 11, letterSpacing: ".12em", textTransform: "uppercase", color: "#a49cb5" }}>{t(s.steps, { done, total: focus.steps.length })}</div>
          {focus.steps.map((step) => (
            <div key={step.id} style={{ marginTop: 5, ...(step.done ? { textDecoration: "line-through", color: "#8e879f" } : null) }}>{step.title}</div>
          ))}
          <div style={{ fontSize: 11, letterSpacing: ".12em", textTransform: "uppercase", color: "#a49cb5", marginTop: 12 }}>{t(s.interruptions, { n: focus.interruptions })}</div>
          <div className="row" style={{ marginTop: 8, gap: 6 }}>
            <button type="button" className="btn sm" onClick={() => void session.logInterruption()}>{t(s.logOne)}</button>
          </div>
        </div>
      )}
    </div>
  );
}
