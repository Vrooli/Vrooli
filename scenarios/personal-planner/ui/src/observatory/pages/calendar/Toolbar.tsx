import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { allViews, filterCount, type CalView } from "../../model/calendar";
import type { IsoDate } from "../../model/time";
import { useOverlays } from "../../state/overlays";
import { usePreferences, type SavedView } from "../../state/preferences";
import { Icon } from "../../ui/Icon";
import { ISeg } from "../../ui/ISeg";
import { PendingEventNotice } from "./PendingEventNotice";
import { useSources } from "./useCalendar";

const copy = strings.observatory.calendar;
const LENS_SWATCHES = 5;
const VIEW_ICONS = [["day", "day"], ["week", "week"], ["month", "month"]] as const;
type BuiltInId = keyof typeof copy.builtInViews;

/** A saved view's name: built-ins in the UI's words, custom ones as the owner named them. */
export function useViewName() {
  const { t } = useTranslation();
  return (v: SavedView) => (v.id in copy.builtInViews ? t(copy.builtInViews[v.id as BuiltInId]) : v.name);
}

/** The pop keys this page opens. */
export const CAL_POPS = { panel: "calpanel", display: "display" } as const;

/** v4 `calToolbar`. */
export function Toolbar({ view, phone, today, onStep, onToday, onView }: {
  view: CalView;
  phone: boolean;
  today: IsoDate;
  onStep: (direction: 1 | -1) => void;
  onToday: (today: IsoDate) => void;
  onView: (view: CalView) => void;
}) {
  const { t } = useTranslation();
  const { prefs } = usePreferences();
  const { togglePop, openDrawer } = useOverlays();
  const { rows } = useSources();
  const viewName = useViewName();
  const cal = prefs.calendar;
  const hiddenCount = filterCount(cal);
  const saved = allViews(cal.views).find((v) => v.id === cal.savedView);
  const shown = rows.filter((r) => r.locked || !cal.hidden.includes(r.id)).slice(0, LENS_SWATCHES);
  const panel = (key: string) => (e: React.MouseEvent<HTMLElement>) => togglePop(key, e.currentTarget, { wide: true });

  return (
    <div className="cal-toolbar rise" style={{ ["--i" as string]: 1 }}>
      <span className="navpair">
        {phone ? null : <button type="button" aria-label={t(copy.previous)} onClick={() => onStep(-1)}><Icon name="chevl" /></button>}
        <button type="button" className="tdy" onClick={() => onToday(today)}>{t(copy.today)}</button>
        {phone ? null : <button type="button" aria-label={t(copy.next)} onClick={() => onStep(1)}><Icon name="chev" /></button>}
      </span>
      {phone ? null : (
        <button type="button" className="lens" data-pop-anchor onClick={panel(CAL_POPS.panel)}>
          <span className="lsw">{shown.map((r) => <i key={r.id} style={{ background: r.color }} />)}</span>
          {saved ? viewName(saved) : t(copy.customView)}
          <Icon name="chev" size={12} style={{ transform: "rotate(90deg)", opacity: 0.6 }} />
        </button>
      )}
      <PendingEventNotice />
      <span className="spacer" />
      <button type="button" className="btn sm" onClick={() => openDrawer({ kind: "eventEditor" })}>
        <Icon name="plus" size={14} />{t(copy.eventEditor.new)}
      </button>
      <ISeg
        name="calv"
        label={t(copy.viewsLabel)}
        value={view}
        onChange={onView}
        options={VIEW_ICONS.map(([k, icon]) => ({ value: k, content: <Icon name={icon} />, tip: t(copy.views[k]), label: t(copy.viewLabel, { name: t(copy.views[k]) }) }))}
      />
      <button type="button" className="iconbtn tip" data-pop-anchor data-tip={t(copy.filters)} aria-label={t(copy.filtersLabel)} onClick={panel(CAL_POPS.panel)}>
        <Icon name="filter" />
        {hiddenCount ? <span className="fbadge">{hiddenCount}</span> : null}
      </button>
      <button type="button" className="iconbtn tip" data-pop-anchor data-tip={t(copy.display)} aria-label={t(copy.display)} onClick={panel(CAL_POPS.display)}>
        <Icon name="sliders" />
      </button>
      {phone ? null : (
        <>
          <button type="button" className="iconbtn tip" data-tip={t(copy.routines.kicker)} aria-label={t(copy.routines.kicker)} onClick={() => openDrawer({ kind: "routines" })}><Icon name="repeat" /></button>
          <button type="button" className="iconbtn tip" data-tip={t(copy.whatIf.kicker)} aria-label={t(copy.whatIf.kicker)} onClick={() => openDrawer({ kind: "whatif" })}><Icon name="spark" /></button>
        </>
      )}
    </div>
  );
}
