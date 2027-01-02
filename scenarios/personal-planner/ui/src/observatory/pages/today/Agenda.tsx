import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { dur } from "../../model/format";
import { hm } from "../../model/time";
import { layoutAgenda, type AgendaBlock, type Span } from "../../model/today";
import { useOverlays } from "../../state/overlays";

const copy = strings.observatory.today.agenda;

/** Today on a time line: hours, your blocks and meetings, free gaps you can fill, and now. */
export function Agenda({ startHour, endHour, blocks, freeIntervals, now }: {
  startHour: number;
  endHour: number;
  blocks: readonly AgendaBlock[];
  freeIntervals: readonly Span[];
  now: number | null;
}) {
  const { t } = useTranslation();
  const { openDrawer, togglePop } = useOverlays();
  const layout = layoutAgenda({ startHour, endHour, blocks, freeIntervals, now });
  return (
    <div className="agenda">
      <div style={{ position: "relative", height: layout.height }}>
        {layout.hours.map((h) => (
          <div key={h.hour} className="hl" style={{ top: h.top }}><span>{hm(h.hour * 60)}</span></div>
        ))}
        {layout.gaps.map((g) => (
          <div key={g.start} className="gap" style={{ top: g.top, height: g.height }}>
            <span>{t(copy.free, { d: dur(g.end - g.start) })}</span>
            <button type="button" data-pop-anchor onClick={(e) => togglePop(`fill:${g.start}`, e.currentTarget, { range: [g.start, g.end] })}>{t(copy.fill)}</button>
          </div>
        ))}
        {layout.blocks.map((b) => (b.kind === "event" ? (
          <div
            key={b.key}
            role="button"
            tabIndex={0}
            className={`blk ev${b.oneLine ? " one" : ""}`}
            style={{ top: b.top, height: b.height, ["--c" as string]: b.color }}
            onClick={() => openDrawer({ kind: "event", id: b.ref })}
            onKeyDown={(e) => { if (e.key === "Enter") openDrawer({ kind: "event", id: b.ref }); }}
          >
            <span className="bt">{b.title}</span><small>{hm(b.start)}–{hm(b.end)}</small>
          </div>
        ) : (
          <div
            key={b.key}
            role="button"
            tabIndex={0}
            className={`blk pl${b.done ? " done" : ""}${b.missed ? " missed" : ""}${b.inFocus ? " infocus" : ""}${b.oneLine ? " one" : ""}`}
            style={{ top: b.top, height: b.height }}
            onClick={() => openDrawer({ kind: "task", id: b.ref })}
            onKeyDown={(e) => { if (e.key === "Enter") openDrawer({ kind: "task", id: b.ref }); }}
          >
            <span className="bt">{b.title}</span><small>{hm(b.start)}–{hm(b.end)}{b.missed ? t(copy.missed) : b.inFocus ? t(copy.inFocus) : ""}</small>
          </div>
        )))}
        {layout.now ? <div className="nowline" style={{ top: layout.now.top }}><span>{hm(layout.now.minute)}</span></div> : null}
      </div>
    </div>
  );
}
