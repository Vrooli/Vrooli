import { useCallback, useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { Navigate, useNavigate, useParams } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useAppearance } from "../../state/appearance";
import { SETTINGS_PANES, usePreferences, type SettingsPane } from "../../state/preferences";
import { Icon } from "../../ui/Icon";
import { AboutPane, Diagnostics } from "./AboutPane";
import { AppearancePane } from "./AppearancePane";
import { CalendarsPane } from "./CalendarsPane";
import { ArchiveFlow, CalendarExportFlow, DataPane, RestoreFlow } from "./DataPane";
import { HoursPane, TimeOffFlow } from "./HoursPane";
import { PlanningPane } from "./PlanningPane";
import { RemindersPane } from "./RemindersPane";
import { SettingsDrawer, type SettingsFlow } from "./SettingsDrawer";
import { ShareFlow, SharedWithYouFlow, SharingPane } from "./SharingPane";

const copy = strings.observatory.settings;
/** Height of one pane button in the desktop list; the indicator slides by it. */
const NAV_ROW = 38;

const isPane = (v: string | undefined): v is SettingsPane => SETTINGS_PANES.some((p) => p === v);

export type PaneProps = { open: (flow: SettingsFlow) => void };

const PANE_BODY: Record<SettingsPane, (p: PaneProps) => ReactNode> = {
  appearance: () => <AppearancePane />,
  hours: (p) => <HoursPane {...p} />,
  planning: () => <PlanningPane />,
  reminders: () => <RemindersPane />,
  calendars: () => <CalendarsPane />,
  sharing: (p) => <SharingPane {...p} />,
  data: (p) => <DataPane {...p} />,
  about: (p) => <AboutPane {...p} />,
};

const FLOW_BODY: Record<SettingsFlow, (close: () => void) => ReactNode> = {
  timeOff: (close) => <TimeOffFlow onDone={close} />,
  share: () => <ShareFlow />,
  shared: () => <SharedWithYouFlow />,
  calendarExport: () => <CalendarExportFlow />,
  restore: () => <RestoreFlow />,
  archive: () => <ArchiveFlow />,
  diagnostics: () => <Diagnostics />,
};

const stagger = (i: number) => ({ ["--i" as string]: i }) as CSSProperties;

/**
 * Settings: "the instrument". Desktop shows the pane list beside the open
 * pane; phone shows the list, then one pane at a time. `/settings/:pane`
 * addresses a pane; `/settings` opens the last one used (desktop) or the list.
 */
export default function SettingsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { pane: param } = useParams();
  const { device } = useAppearance();
  const { prefs, update } = usePreferences();
  const [flow, setFlow] = useState<SettingsFlow | null>(null);
  // Entrance animations play when the page arrives, not when panes switch.
  const [fresh, setFresh] = useState(true);
  const phone = device === "phone";
  const pane: SettingsPane = isPane(param) ? param : prefs.settingsPane;

  useEffect(() => { if (isPane(param) && param !== prefs.settingsPane) update({ settingsPane: param }); }, [param, prefs.settingsPane, update]);
  const closeFlow = useCallback(() => setFlow(null), []);

  if (param !== undefined && !isPane(param)) return <Navigate to="/settings" replace />;

  const go = (next: SettingsPane | null) => {
    setFresh(false);
    void navigate(next ? `/settings/${next}` : "/settings");
  };
  const rise = (cls = "") => `${cls}${fresh ? `${cls ? " " : ""}rise` : ""}`;
  const label = (p: SettingsPane) => t(copy.panes[p]);
  const body = PANE_BODY[pane]({ open: setFlow });
  const heading = (
    <div className={rise()}>
      <div className="kicker">{t(copy.kicker)}</div>
      <h1 className="h-page">{t(copy.title)}</h1>
    </div>
  );

  const drawer = <SettingsDrawer flow={flow} title={(f) => t(copy.flows[f])} onClose={closeFlow} render={(f) => FLOW_BODY[f](closeFlow)} />;

  if (phone && !isPane(param)) {
    return (
      <>
        {heading}
        <nav className={rise("glass")} style={{ ...stagger(1), padding: "4px 16px", marginTop: 12 }} aria-label={t(copy.sections)}>
          {SETTINGS_PANES.map((p) => (
            <button
              key={p}
              type="button"
              className="set-row"
              style={{ width: "100%", borderLeft: 0, borderRight: 0, borderBottom: 0, background: "none", textAlign: "left" }}
              onClick={() => go(p)}
            >
              <span className="lab">{label(p)}</span>
              <Icon name="chev" size={16} />
            </button>
          ))}
        </nav>
        {drawer}
      </>
    );
  }

  if (phone) {
    return (
      <>
        <button type="button" className="btn ghost sm" onClick={() => go(null)}><Icon name="chevl" size={14} />{t(copy.title)}</button>
        <h1 className={rise("h-page")} style={{ marginTop: 6 }}>{label(pane)}</h1>
        <div className={rise("glass")} style={{ ...stagger(1), padding: "14px 16px", marginTop: 12 }}>{body}</div>
        {drawer}
      </>
    );
  }

  const index = SETTINGS_PANES.indexOf(pane);
  return (
    <>
      {heading}
      <div className="set-grid">
        <nav className={rise("glass set-nav")} style={{ ...stagger(1), alignSelf: "start" }} aria-label={t(copy.sections)}>
          <span className="navind" style={{ left: 6, right: 6, top: 6, transform: `translateY(${index * NAV_ROW}px)` }} />
          {SETTINGS_PANES.map((p) => (
            <button key={p} type="button" className={p === pane ? "on" : ""} aria-current={p === pane ? "page" : undefined} onClick={() => go(p)}>
              {label(p)}
            </button>
          ))}
        </nav>
        <div className={rise("glass")} style={{ ...stagger(2), padding: "20px 22px" }}>
          <div className="stepbody" key={pane}>{body}</div>
        </div>
      </div>
      {drawer}
    </>
  );
}
