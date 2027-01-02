import type { ReactNode } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { dayShort, dur, monthDay } from "../model/format";
import type { WorkRow } from "../model/items";
import { hm } from "../model/time";
import { PAGES } from "../shell/nav";
import { Chk } from "./bits";
import { Icon } from "./Icon";

export type ItemRowProps = {
  row: WorkRow;
  /** Show the start time on the right. */
  time?: boolean;
  /** Slipped styling: "from Dec 9" chip. */
  slipped?: boolean;
  /** Entry animation index (staggered rise). */
  index?: number;
  rise?: boolean;
  popping?: boolean;
  onOpen: () => void;
  onToggle: () => void;
  /** Hover actions; defaults are supplied by the caller (Focus, Schedule, Not now). */
  actions?: ReactNode;
};

/**
 * A task row. Hover never changes geometry: the outline is a pseudo-element
 * and the actions overlay the right edge.
 */
export function ItemRow({ row, time, slipped, index = 0, rise, popping, onOpen, onToggle, actions }: ItemRowProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const sourceLabel = row.source ? (row.sourceLine ? `${row.source.name} · ${row.sourceLine}` : row.source.name) : null;
  const movedTo = row.slippedTo;
  const movedWhen = movedTo ? `${dayShort(movedTo.date)}${movedTo.start !== undefined ? ` · ${hm(movedTo.start)}` : ""}` : "";
  return (
    <div className="wrapc" data-row={row.id}>
      <div>
        <div
          className={`item${row.done ? " is-done" : ""}${rise ? " rise" : ""}`}
          style={{ ["--i" as string]: index }}
          role="button"
          tabIndex={0}
          onClick={onOpen}
          onKeyDown={(e) => { if (e.key === "Enter" && e.target === e.currentTarget) onOpen(); }}
        >
          <Chk label={t(row.done ? strings.observatory.item.markNotDone : strings.observatory.item.markDone)} popping={popping} onToggle={onToggle} />
          <div className="tt">
            <span className="ti"><span className="strike">{row.title}</span></span>
            <div className="meta">
              {slipped && row.slippedFrom ? <span className="chip warn">{t(strings.observatory.item.slippedFrom, { date: monthDay(row.slippedFrom) })}</span> : null}
              {slipped && movedTo ? (
                <button type="button" className="chip warn chipbtn" title={t(strings.observatory.item.movedTo, { when: movedWhen })}
                  onClick={(e) => { e.stopPropagation(); void navigate(`${PAGES.calendar.path}?day=${movedTo.date}`); }}>
                  {t(strings.observatory.item.movedTo, { when: movedWhen })} <Icon name="arrowr" size={11} />
                </button>
              ) : null}
              {row.estimateMinutes ? <span className="chip">{dur(row.estimateMinutes)}</span> : null}
              {row.source && sourceLabel ? (
                <span className="chip"><span className="dot" style={{ background: row.source.color, color: row.source.color }} />{sourceLabel}</span>
              ) : null}
              {row.goal ? <span className="chip"><Icon name="goals" size={11} /> {row.goal.title}</span> : null}
              {row.promiseTo ? <span className="chip pri">{t(strings.observatory.item.promiseTo, { to: row.promiseTo })}</span> : null}
              {row.due ? <span className="chip">{t(strings.observatory.item.due, { date: monthDay(row.due) })}</span> : null}
            </div>
          </div>
          <span className="tm">{time && row.start !== undefined ? hm(row.start) : ""}</span>
          {actions ? <div className="acts" onClick={(e) => e.stopPropagation()} role="presentation">{actions}</div> : null}
        </div>
      </div>
    </div>
  );
}
