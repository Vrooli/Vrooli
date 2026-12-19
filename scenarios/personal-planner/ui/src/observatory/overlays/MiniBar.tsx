import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useFocusClock, useFocusSession } from "../data/focus";
import { clockFace } from "../model/focus";
import { clock } from "../model/time";
import type { PageKey } from "../shell/nav";
import { useAppearance } from "../state/appearance";
import { useOverlays } from "../state/overlays";
import { Ring } from "../ui/bits";
import { Icon } from "../ui/Icon";

/**
 * While a session runs and the telescope is closed, the bar keeps the clock in
 * view. Tapping it opens the task; the ring pauses or resumes; expand opens
 * the scope. On the phone's Today the Now card already shows the session.
 */
export function MiniBar({ page }: { page: PageKey }) {
  const { t } = useTranslation();
  const { device } = useAppearance();
  const { focusOpen, setFocusOpen, openDrawer } = useOverlays();
  const session = useFocusSession();
  const { focus } = session;
  const figures = useFocusClock(focus);
  if (!focus || !figures || focusOpen) return null;
  if (device === "phone" && page === "today") return null;
  const s = strings.observatory.focus;
  const running = focus.snapshot.working;
  const face = clockFace(figures, focus.countsDown);
  const open = () => (focus.workItemId ? openDrawer({ kind: "task", id: focus.workItemId }) : setFocusOpen(true));
  return (
    // The whole bar is a mouse/touch shortcut to the task; its two buttons are the keyboard path.
    <div className="minibar glass strong" role="presentation" title={t(s.openTask)} onClick={open}>
      <button
        type="button"
        className="ringw"
        aria-label={t(running ? s.pause : s.resume)}
        style={{ border: 0, background: "none", padding: 0, cursor: "pointer" }}
        onClick={(e) => { e.stopPropagation(); void session.toggle(); }}
      >
        <Ring progress={figures.progress} size={40} stroke={3.5}><Icon name={running ? "pause" : "play"} /></Ring>
      </button>
      <div className="mt"><b>{focus.title}</b><small>{t(running ? s.barRunning : s.barPaused)}</small></div>
      <span className="clock lclock" style={face.over ? { color: "var(--warning)" } : undefined}>{face.plus ? "+" : ""}{clock(face.seconds)}</span>
      <button type="button" className="iconbtn sm" aria-label={t(s.openScope)} title={t(s.scopeTip)} onClick={(e) => { e.stopPropagation(); setFocusOpen(true); }}>
        <Icon name="expand" />
      </button>
    </div>
  );
}
